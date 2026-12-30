package telegram

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
	"github.com/mymmrac/telego"
)

type mockImportRepo struct {
	mu        sync.Mutex
	groupRepo *mockGroupRepo
	userRepo  *mockUserRepo
	imports   map[string]rankingimport.Import
	order     []string
	scores    map[int64]ranking.Units
	hadData   map[int64]bool
}

func newMockImportRepo(groupRepo *mockGroupRepo, userRepo *mockUserRepo) *mockImportRepo {
	return &mockImportRepo{
		groupRepo: groupRepo,
		userRepo:  userRepo,
		imports:   make(map[string]rankingimport.Import),
		scores:    make(map[int64]ranking.Units),
		hadData:   make(map[int64]bool),
	}
}

func cloneImport(imp rankingimport.Import) rankingimport.Import {
	out := imp
	out.Entries = make([]rankingimport.Entry, len(imp.Entries))
	copy(out.Entries, imp.Entries)
	return out
}

func (m *mockImportRepo) StageImport(ctx context.Context, imp rankingimport.Import) (rankingimport.Import, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.imports {
		if existing.ChatID == imp.ChatID && existing.Hash == imp.Hash {
			return cloneImport(existing), nil
		}
	}
	if _, err := m.groupRepo.GetOrCreateGroupConfig(ctx, imp.ChatID); err != nil {
		return rankingimport.Import{}, err
	}
	stored := cloneImport(imp)
	m.imports[stored.ID] = stored
	m.order = append(m.order, stored.ID)
	return cloneImport(stored), nil
}

func (m *mockImportRepo) LatestImport(ctx context.Context, chatID int64) (rankingimport.Import, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.order) - 1; i >= 0; i-- {
		if imp, ok := m.imports[m.order[i]]; ok && imp.ChatID == chatID {
			return cloneImport(imp), nil
		}
	}
	return rankingimport.Import{}, rankingimport.ErrNotFound
}

func (m *mockImportRepo) DiscardStagedImport(ctx context.Context, chatID int64, importID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	imp, ok := m.imports[importID]
	if !ok || imp.ChatID != chatID {
		return rankingimport.ErrNotFound
	}
	for _, e := range imp.Entries {
		if e.AppliedAt != nil {
			return rankingimport.ErrAlreadyApplied
		}
	}
	delete(m.imports, importID)
	return nil
}

func (m *mockImportRepo) ApplyImport(ctx context.Context, req rankingimport.ApplyRequest) (rankingimport.ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	imp, ok := m.imports[req.ImportID]
	if !ok || imp.ChatID != req.ChatID {
		return rankingimport.ApplyResult{}, rankingimport.ErrNotFound
	}
	cfg, err := m.groupRepo.GetOrCreateGroupConfig(ctx, req.ChatID)
	if err != nil {
		return rankingimport.ApplyResult{}, err
	}
	converted := false
	deletedExisting := false
	if cfg.RankingSystem == groups.Updated {
		if !req.ResetUpdatedToLegacy {
			return rankingimport.ApplyResult{}, rankingimport.ErrConfirmationRequired
		}
		deletedExisting = m.hadData[req.ChatID]
		m.hadData[req.ChatID] = false
		m.scores = make(map[int64]ranking.Units)
		m.groupRepo.mu.Lock()
		c := m.groupRepo.configs[req.ChatID]
		c.RankingSystem = groups.Legacy
		c.Revision++
		m.groupRepo.configs[req.ChatID] = c
		m.groupRepo.mu.Unlock()
		converted = true
	}

	users, err := m.userRepo.KnownGroupUsers(ctx, req.ChatID)
	if err != nil {
		return rankingimport.ApplyResult{}, err
	}
	reconciled := rankingimport.Reconcile(imp.Entries, users)
	now := req.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var newlyApplied []rankingimport.Entry
	allApplied := true
	for i := range reconciled {
		e := &reconciled[i]
		if e.Status == rankingimport.Invalid {
			continue
		}
		if e.AppliedAt != nil {
			continue
		}
		if e.Status == rankingimport.Linked && e.LinkedUserID != nil {
			m.scores[*e.LinkedUserID] += e.Score
			appliedAt := now
			e.AppliedAt = &appliedAt
			newlyApplied = append(newlyApplied, *e)
		} else {
			allApplied = false
		}
	}
	imp.Entries = reconciled
	if allApplied {
		imp.Status = rankingimport.ImportApplied
		t := now
		imp.AppliedAt = &t
	}
	m.imports[imp.ID] = cloneImport(imp)
	return rankingimport.Summarize(imp, newlyApplied, converted, deletedExisting), nil
}

func (m *mockImportRepo) ReconcileImport(ctx context.Context, chatID int64, importID string, now time.Time) (rankingimport.ApplyResult, error) {
	return m.ApplyImport(ctx, rankingimport.ApplyRequest{ChatID: chatID, ImportID: importID, Now: now})
}

func (m *mockImportRepo) LinkEntry(ctx context.Context, chatID int64, importID string, line int, user groups.KnownUser, now time.Time) (rankingimport.ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	imp, ok := m.imports[importID]
	if !ok || imp.ChatID != chatID {
		return rankingimport.ApplyResult{}, rankingimport.ErrNotFound
	}
	cfg, err := m.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if err != nil {
		return rankingimport.ApplyResult{}, err
	}
	if cfg.RankingSystem == groups.Updated {
		return rankingimport.ApplyResult{}, rankingimport.ErrConfirmationRequired
	}
	_ = m.userRepo.ObserveGroupUser(ctx, user)
	idx := -1
	for i := range imp.Entries {
		if imp.Entries[i].Line == line {
			idx = i
			break
		}
	}
	if idx < 0 {
		return rankingimport.ApplyResult{}, rankingimport.ErrEntryNotFound
	}
	e := &imp.Entries[idx]
	if e.Status == rankingimport.Invalid {
		return rankingimport.ApplyResult{}, rankingimport.ErrInvalid
	}
	if e.AppliedAt != nil {
		return rankingimport.ApplyResult{}, rankingimport.ErrAlreadyApplied
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	uid := user.UserID
	e.LinkedUserID = &uid
	e.Status = rankingimport.Linked
	e.AppliedAt = &now
	m.scores[uid] += e.Score
	allApplied := true
	for _, entry := range imp.Entries {
		if entry.Status != rankingimport.Invalid && entry.AppliedAt == nil {
			allApplied = false
			break
		}
	}
	if allApplied {
		imp.Status = rankingimport.ImportApplied
		imp.AppliedAt = &now
	}
	m.imports[imp.ID] = cloneImport(imp)
	return rankingimport.Summarize(imp, []rankingimport.Entry{*e}, false, false), nil
}

func newImportTestHarness(t *testing.T) (*testHarness, *mockImportRepo) {
	t.Helper()
	h := newTestHarness()
	h.cmdHandler.botUsername = "unokamikaze"
	h.cbHandler.botUsername = "unokamikaze"
	impRepo := newMockImportRepo(h.groupRepo, h.userRepo)
	h.bot.SetRankingImports(impRepo)
	return h, impRepo
}

func TestImportRanking_PermissionsAndPrivateChat(t *testing.T) {
	h, _ := newImportTestHarness(t)
	ctx := t.Context()
	chatID := int64(-10099)

	// Private chat rejected
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: 55, Type: "private"},
		From: &telego.User{ID: 55, FirstName: "Alice", LanguageCode: "pt-br"},
		Text: "/importranking",
	})
	if !strings.Contains(h.api.LastSentMessage(), "só pode ser utilizado em grupos") {
		t.Fatalf("expected group-only error, got: %s", h.api.LastSentMessage())
	}

	// Non-admin rejected in group
	h.api.ChatMembers[20] = &telego.ChatMemberMember{Status: telego.MemberStatusMember}
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 20, FirstName: "Bob"},
		Text: "/importranking@unokamikaze\nVolin - 10",
	})
	if !strings.Contains(h.api.LastSentMessage(), "Apenas administradores") {
		t.Fatalf("expected admin-only warning, got: %s", h.api.LastSentMessage())
	}
}

func TestImportRanking_UpdatedAlertConfirmPassiveObserveResyncAndManualLink(t *testing.T) {
	h, impRepo := newImportTestHarness(t)
	ctx := t.Context()
	chatID := int64(-10077)
	adminID := int64(1)
	h.api.ChatMembers[adminID] = &telego.ChatMemberOwner{Status: telego.MemberStatusCreator}
	impRepo.hadData[chatID] = true

	// Pre-register Volin in known_group_users; Melinda and RenamedPlayer are unknown yet.
	_, _ = h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	_ = h.userRepo.ObserveGroupUser(ctx, groups.KnownUser{
		ChatID:      chatID,
		UserID:      101,
		DisplayName: "Volin",
		LastSeenAt:  time.Now().UTC(),
	})

	rankingMsg := &telego.Message{
		MessageID: 10,
		Chat:      telego.Chat{ID: chatID, Type: "supergroup"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 999, FirstName: "OldBot", IsBot: true},
		Text:      "Ranking del mes \nVolin - 10\n❀ೃ ⩜⃝ Melinda ⩜⃝ೃ❀ೃ - 3\nOldName - 2",
	}

	// 1. Admin replies with /importranking@unokamikaze while group is in Colocação (Updated)
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		MessageID:      11,
		Chat:           telego.Chat{ID: chatID, Type: "supergroup"},
		From:           &telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		ReplyToMessage: rankingMsg,
		Text:           "/importranking@unokamikaze",
	})
	last := h.api.SentMessages[len(h.api.SentMessages)-1]
	if !strings.Contains(last.Text, "Grupo em modo Colocação") || !strings.Contains(last.Text, "serão excluídos") {
		t.Fatalf("expected Colocação deletion warning, got: %s", last.Text)
	}
	markup, ok := last.ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if !ok || len(markup.InlineKeyboard) != 2 {
		t.Fatalf("expected 2 button rows (confirm/cancel), got: %#v", last.ReplyMarkup)
	}
	confirmData := markup.InlineKeyboard[0][0].CallbackData
	cancelData := markup.InlineKeyboard[1][0].CallbackData

	// 2. Cancel first -> group stays Updated and stage is discarded.
	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_cancel",
		From:    telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		Message: &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, MessageID: 12},
		Data:    cancelData,
	})
	cfg, _ := h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if cfg.RankingSystem != groups.Updated {
		t.Fatalf("expected group to stay Updated after cancel, got %s", cfg.RankingSystem)
	}

	// 3. Run /importranking again and confirm conversion.
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		MessageID:      13,
		Chat:           telego.Chat{ID: chatID, Type: "supergroup"},
		From:           &telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		ReplyToMessage: rankingMsg,
		Text:           "/importranking@unokamikaze",
	})
	last = h.api.SentMessages[len(h.api.SentMessages)-1]
	confirmData = last.ReplyMarkup.(*telego.InlineKeyboardMarkup).InlineKeyboard[0][0].CallbackData

	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_confirm",
		From:    telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		Message: &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, MessageID: 14},
		Data:    confirmData,
	})

	cfg, _ = h.groupRepo.GetOrCreateGroupConfig(ctx, chatID)
	if cfg.RankingSystem != groups.Legacy {
		t.Fatalf("expected group converted to Legacy, got %s", cfg.RankingSystem)
	}
	if impRepo.scores[101] != 1000 {
		t.Fatalf("expected Volin credited 1000 units, got %d", impRepo.scores[101])
	}
	edited := h.api.EditedMessages[len(h.api.EditedMessages)-1]
	if !strings.Contains(edited.Text, "Volin") || !strings.Contains(edited.Text, "Pendentes de vínculo (2)") {
		t.Fatalf("unexpected confirmation summary: %s", edited.Text)
	}
	resyncData := edited.ReplyMarkup.InlineKeyboard[0][0].CallbackData

	// 4. Melinda sends a normal message in the group -> passively captured in known_group_users!
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		MessageID: 15,
		Chat:      telego.Chat{ID: chatID, Type: "supergroup"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 102, FirstName: "❀ೃ ⩜⃝ Melinda ⩜⃝ೃ❀ೃ"},
		Text:      "oi gente!",
	})

	// 5. Admin clicks 🔄 Reconciliar pendentes -> Melinda is linked & credited, Volin is NOT doubled.
	h.cbHandler.HandleCallback(ctx, &telego.CallbackQuery{
		ID:      "cb_resync",
		From:    telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		Message: &telego.Message{Chat: telego.Chat{ID: chatID, Type: "supergroup"}, MessageID: 14},
		Data:    resyncData,
	})
	if impRepo.scores[101] != 1000 {
		t.Fatalf("Volin was double-credited on resync: %d", impRepo.scores[101])
	}
	if impRepo.scores[102] != 300 {
		t.Fatalf("expected Melinda credited 300 units, got %d", impRepo.scores[102])
	}

	// 6. Player 103 changed name to "NewName" -> admin replies to their message with /importranking@unokamikaze link 3.
	playerMsg := &telego.Message{
		MessageID: 16,
		Chat:      telego.Chat{ID: chatID, Type: "supergroup"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 103, FirstName: "NewName"},
		Text:      "mudei de nick!",
	}
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		MessageID:      17,
		Chat:           telego.Chat{ID: chatID, Type: "supergroup"},
		From:           &telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		ReplyToMessage: playerMsg,
		Text:           "/importranking@unokamikaze link 3",
	})
	if impRepo.scores[103] != 200 {
		t.Fatalf("expected player 103 credited 200 units, got %d", impRepo.scores[103])
	}
	if !strings.Contains(h.api.LastSentMessage(), "Todos os registros válidos") {
		t.Fatalf("expected completion summary after final link, got: %s", h.api.LastSentMessage())
	}
}

func TestImportRanking_BlocksWhenGameActive(t *testing.T) {
	h, _ := newImportTestHarness(t)
	ctx := t.Context()
	chatID := int64(-10088)
	adminID := int64(1)
	h.api.ChatMembers[adminID] = &telego.ChatMemberAdministrator{Status: telego.MemberStatusAdministrator}

	// Start a lobby in the group
	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		Text: "/newgame@unokamikaze",
	})

	h.cmdHandler.HandleMessage(ctx, &telego.Message{
		Chat: telego.Chat{ID: chatID, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: adminID, FirstName: "Admin"},
		Text: fmt.Sprintf("/importranking@unokamikaze\nVolin - 10"),
	})
	if !strings.Contains(h.api.LastSentMessage(), "partida em andamento") {
		t.Fatalf("expected active game warning, got: %s", h.api.LastSentMessage())
	}
}
