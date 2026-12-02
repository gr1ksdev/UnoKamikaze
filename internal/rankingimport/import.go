// Package rankingimport parses legacy Python victory rankings and reconciles
// imported player names against known Telegram group users.
package rankingimport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
)

var (
	ErrInvalid              = errors.New("rankingimport: invalid import")
	ErrNotFound             = errors.New("rankingimport: import not found")
	ErrEntryNotFound        = errors.New("rankingimport: import entry not found")
	ErrAlreadyApplied       = errors.New("rankingimport: import entry already applied")
	ErrConfirmationRequired = errors.New("rankingimport: group uses Colocação and requires confirmation to reset and switch to Vitória")
)

type Status string

const (
	Unresolved Status = "unresolved"
	Linked     Status = "linked"
	Ambiguous  Status = "ambiguous"
	Invalid    Status = "invalid"
)

type ImportStatus string

const (
	ImportStaged  ImportStatus = "staged"
	ImportApplied ImportStatus = "applied"
)

type Entry struct {
	ID           string
	Line         int
	ImportedName string
	Score        ranking.Units
	LinkedUserID *int64
	Status       Status
	Error        string
	AppliedAt    *time.Time
}

// Wins returns the integer win count represented by the legacy score units.
func (e Entry) Wins() int64 {
	return int64(e.Score) / 100
}

type Import struct {
	ID         string
	ChatID     int64
	CreatedBy  int64
	CreatedAt  time.Time
	MonthStart time.Time
	Hash       string
	RawText    string
	Status     ImportStatus
	AppliedAt  *time.Time
	Entries    []Entry
}

type ApplyRequest struct {
	ChatID               int64
	ImportID             string
	ResetUpdatedToLegacy bool
	Now                  time.Time
}

type ApplyResult struct {
	Import              Import
	GroupConverted      bool
	DeletedExistingData bool
	NewlyApplied        []Entry
	AlreadyAppliedCount int
	PendingEntries      []Entry
	InvalidEntries      []Entry
}

type Repository interface {
	StageImport(ctx context.Context, imp Import) (Import, error)
	LatestImport(ctx context.Context, chatID int64) (Import, error)
	DiscardStagedImport(ctx context.Context, chatID int64, importID string) error
	ApplyImport(ctx context.Context, req ApplyRequest) (ApplyResult, error)
	ReconcileImport(ctx context.Context, chatID int64, importID string, now time.Time) (ApplyResult, error)
	LinkEntry(ctx context.Context, chatID int64, importID string, line int, user groups.KnownUser, now time.Time) (ApplyResult, error)
}

var suffix = regexp.MustCompile(`^(.*) - ([0-9]+)[\t ]*$`)

func newID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func normalizeRaw(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	return strings.TrimSpace(raw)
}

func isOptionalHeader(line string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(line))
	trimmed = strings.TrimPrefix(trimmed, "🏆")
	trimmed = strings.TrimSpace(trimmed)
	switch trimmed {
	case "ranking", "ranking del mes", "ranking do mes", "ranking do mês", "ranking mensal", "ranking geral", "ranking general":
		return true
	default:
		return false
	}
}

// Parse builds a staged Import from raw legacy ranking text.
// Blank lines and an optional leading header line (e.g. "Ranking del mes") are skipped.
func Parse(chatID, createdBy int64, raw string, now time.Time) (Import, error) {
	normalized := normalizeRaw(raw)
	if chatID == 0 || createdBy <= 0 || normalized == "" {
		return Import{}, ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	id, err := newID()
	if err != nil {
		return Import{}, err
	}
	hash := sha256.Sum256([]byte(normalized))
	result := Import{
		ID:         id,
		ChatID:     chatID,
		CreatedBy:  createdBy,
		CreatedAt:  now,
		MonthStart: ranking.MonthStart(now),
		Hash:       hex.EncodeToString(hash[:]),
		RawText:    normalized,
		Status:     ImportStaged,
	}

	lineNum := 0
	for _, rawLine := range strings.Split(normalized, "\n") {
		if strings.TrimSpace(rawLine) == "" {
			continue
		}
		if len(result.Entries) == 0 && !suffix.MatchString(rawLine) && isOptionalHeader(rawLine) {
			continue
		}
		lineNum++
		entryID, err := newID()
		if err != nil {
			return Import{}, err
		}
		entry := Entry{
			ID:           entryID,
			Line:         lineNum,
			ImportedName: rawLine,
			Status:       Invalid,
			Error:        "formato esperado: '<nome> - <número>'",
		}
		match := suffix.FindStringSubmatch(rawLine)
		if match != nil && strings.TrimSpace(match[1]) != "" {
			count, err := strconv.ParseUint(match[2], 10, 64)
			if err == nil && count <= math.MaxInt64/100 {
				entry.ImportedName = match[1]
				entry.Score = ranking.Units(count * 100)
				entry.Status = Unresolved
				entry.Error = ""
			} else {
				entry.Error = "pontuação fora do limite suportado"
			}
		}
		result.Entries = append(result.Entries, entry)
	}

	if len(result.Entries) == 0 {
		return Import{}, ErrInvalid
	}
	return result, nil
}

// Reconcile matches unapplied, non-invalid entries against known group users by
// exact display name (with outer whitespace trim fallback) or @username.
// Previously applied entries stay frozen and still count as claims so no
// second unapplied entry silently targets the same user.
func Reconcile(entries []Entry, users []groups.KnownUser) []Entry {
	result := make([]Entry, len(entries))
	copy(result, entries)

	candidates := make([][]int64, len(entries))
	claims := map[int64]int{}

	for i, e := range entries {
		if e.Status == Invalid {
			continue
		}
		if e.AppliedAt != nil {
			if e.LinkedUserID != nil {
				claims[*e.LinkedUserID]++
			}
			continue
		}
		trimmedImported := strings.TrimSpace(e.ImportedName)
		seen := map[int64]bool{}
		for _, u := range users {
			matches := e.ImportedName == u.DisplayName || trimmedImported == strings.TrimSpace(u.DisplayName)
			if strings.HasPrefix(trimmedImported, "@") && u.Username != "" {
				matches = matches || strings.EqualFold(strings.TrimPrefix(trimmedImported, "@"), u.Username)
			}
			if matches && !seen[u.UserID] {
				seen[u.UserID] = true
				candidates[i] = append(candidates[i], u.UserID)
			}
		}
		for _, id := range candidates[i] {
			claims[id]++
		}
	}

	for i := range result {
		e := &result[i]
		if e.Status == Invalid || e.AppliedAt != nil {
			continue
		}
		e.LinkedUserID = nil
		switch {
		case len(candidates[i]) == 0:
			e.Status = Unresolved
		case len(candidates[i]) == 1 && claims[candidates[i][0]] == 1:
			id := candidates[i][0]
			e.LinkedUserID = &id
			e.Status = Linked
		default:
			e.Status = Ambiguous
		}
	}
	return result
}

// Summarize classifies an import's entries after reconciliation/application.
func Summarize(imp Import, newlyApplied []Entry, groupConverted, deletedExisting bool) ApplyResult {
	res := ApplyResult{
		Import:              imp,
		GroupConverted:      groupConverted,
		DeletedExistingData: deletedExisting,
		NewlyApplied:        newlyApplied,
	}
	for _, e := range imp.Entries {
		switch {
		case e.Status == Invalid:
			res.InvalidEntries = append(res.InvalidEntries, e)
		case e.AppliedAt != nil:
			res.AlreadyAppliedCount++
		default:
			res.PendingEntries = append(res.PendingEntries, e)
		}
	}
	return res
}
