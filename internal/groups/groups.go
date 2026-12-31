// Package groups defines persistent group configuration without a SQL dependency.
package groups

import (
	"context"
	"errors"
	"time"
)

type RankingSystem string

const (
	Legacy  RankingSystem = "legacy"
	Updated RankingSystem = "updated"
)

func (s RankingSystem) Valid() bool { return s == Legacy || s == Updated }

// SwapHandsSetting is the per-group choice for the hand-swap card. The zero
// value is treated as SwapInherit so configs built before the setting existed
// keep following the global default.
type SwapHandsSetting string

const (
	SwapInherit SwapHandsSetting = "inherit"
	SwapOn      SwapHandsSetting = "on"
	SwapOff     SwapHandsSetting = "off"
)

func (s SwapHandsSetting) Valid() bool {
	return s == SwapInherit || s == SwapOn || s == SwapOff
}

// Resolve applies the precedence rule: an explicit group choice wins over the
// global default; inheriting (or an unset value) follows the global default.
func (s SwapHandsSetting) Resolve(global bool) bool {
	switch s {
	case SwapOn:
		return true
	case SwapOff:
		return false
	default:
		return global
	}
}

type Config struct {
	ChatID               int64
	RankingSystem        RankingSystem
	SwapHands            SwapHandsSetting
	InstalledByUserID    *int64
	Revision             int64
	Title                string
	CreatedAt, UpdatedAt time.Time
}

func Defaults(chatID int64) Config {
	return Config{ChatID: chatID, RankingSystem: Updated, SwapHands: SwapInherit, Revision: 1}
}

// Snapshot is a value, frozen at creation.
type Snapshot struct {
	RankingSystem  RankingSystem
	ConfigRevision int64
}

func (c Config) Snapshot() Snapshot { return Snapshot{c.RankingSystem, c.Revision} }

type Repository interface {
	GetOrCreateGroupConfig(context.Context, int64) (Config, error)
	SetRankingSystem(context.Context, int64, RankingSystem) (Config, error)
	SetSwapHands(context.Context, int64, SwapHandsSetting) (Config, error)
	SetInstalledBy(context.Context, int64, int64) (Config, error)
	ObserveGroupTitle(context.Context, int64, string) error
}

// GlobalRepository persists bot-wide settings. The hand-swap default is on
// until the owner turns it off; groups may override it either way.
type GlobalRepository interface {
	GetGlobalSwapHands(context.Context) (bool, error)
	SetGlobalSwapHands(context.Context, bool) (bool, error)
}

// GroupDataCounts reports how many group-scoped rows a cleanup or migration
// touched, per table, so the caller can log exactly what left the database.
// Global player history (individual stats, duel ledger, global settings) is
// never part of these counts because it is never deleted or moved.
type GroupDataCounts struct {
	Configs              int64
	GroupStats           int64
	MonthlyStats         int64
	CompletedGames       int64
	CompletedGamePlayers int64
	RankingImports       int64
	RankingImportEntries int64
	X1Matches            int64
	KnownGroupUsers      int64
}

// CleanupRepository is the optional side of a Repository that can erase or
// move everything a single group owns. It is separate from Repository so
// read/write fakes do not have to grow destructive methods they never use.
type CleanupRepository interface {
	// DeleteGroupData removes the group's config, its rankings, its
	// completed-game records, its ranking imports, its duel match rows and
	// its known-user directory. It is idempotent: deleting a group that has
	// no rows left succeeds with zero counts.
	DeleteGroupData(context.Context, int64) (GroupDataCounts, error)
	// MigrateGroupData moves the same group-scoped rows from the old chat
	// id to the new one (group upgraded to supergroup). It is idempotent:
	// migrating a chat that no longer has rows succeeds with zero counts.
	MigrateGroupData(context.Context, int64, int64) (GroupDataCounts, error)
	// ClearGroupRemoval forgets that the bot was removed from the group, so
	// a group the bot rejoins starts being observed and configured again.
	ClearGroupRemoval(context.Context, int64)
}

var (
	ErrForbidden = errors.New("groups: configuration permission denied")
	ErrInvalid   = errors.New("groups: invalid configuration")
)

// Membership must be asserted by a trusted platform adapter at action time.
type Membership struct{ Admin, Member bool }

func CanConfigure(config Config, userID int64, role Membership) bool {
	return userID > 0 && (role.Admin || (config.InstalledByUserID != nil && *config.InstalledByUserID == userID && role.Member))
}

// Service validates authorization on every action, independent of buttons/UI.
type Service struct {
	Repository       Repository
	Global           GlobalRepository
	LookupMembership func(context.Context, int64, int64) (Membership, error)
	// OwnerID is the bot owner's Telegram user ID (OWNER_ID), when
	// configured. The owner may configure any group as if they were a
	// group administrator, even where they are a plain member. Zero
	// disables the bypass.
	OwnerID int64
}

func (s Service) isOwner(userID int64) bool {
	return s.OwnerID > 0 && userID == s.OwnerID
}

// GlobalSwapHands returns the bot-wide hand-swap default. Without a global
// repository the card stays on, preserving the original behaviour.
func (s Service) GlobalSwapHands(ctx context.Context) (bool, error) {
	if s.Global == nil {
		return true, nil
	}
	return s.Global.GetGlobalSwapHands(ctx)
}

// EffectiveSwapHands resolves a group's setting against the global default.
// An unavailable global value falls back to on so game creation never breaks
// because of this setting.
func (s Service) EffectiveSwapHands(ctx context.Context, config Config) bool {
	if config.SwapHands == SwapOn || config.SwapHands == SwapOff {
		return config.SwapHands.Resolve(true)
	}
	global, err := s.GlobalSwapHands(ctx)
	if err != nil {
		return true
	}
	return config.SwapHands.Resolve(global)
}

func (s Service) CanConfigureUser(ctx context.Context, chatID, userID int64) (Config, bool, error) {
	if chatID == 0 || userID <= 0 {
		return Config{}, false, ErrInvalid
	}
	c, err := s.Repository.GetOrCreateGroupConfig(ctx, chatID)
	if err != nil {
		return Config{}, false, err
	}
	if s.isOwner(userID) {
		return c, true, nil
	}
	role, err := s.LookupMembership(ctx, chatID, userID)
	if err != nil {
		return Config{}, false, ErrForbidden
	}
	return c, CanConfigure(c, userID, role), nil
}

func (s Service) authorize(ctx context.Context, chatID, userID int64) error {
	c, err := s.Repository.GetOrCreateGroupConfig(ctx, chatID)
	if err != nil {
		return err
	}
	if s.isOwner(userID) {
		return nil
	}
	role, err := s.LookupMembership(ctx, chatID, userID)
	if err != nil {
		return ErrForbidden
	}
	if !CanConfigure(c, userID, role) {
		return ErrForbidden
	}
	return nil
}

func (s Service) SetRankingSystem(ctx context.Context, chatID, userID int64, system RankingSystem) (Config, error) {
	if chatID == 0 || userID <= 0 || !system.Valid() {
		return Config{}, ErrInvalid
	}
	if err := s.authorize(ctx, chatID, userID); err != nil {
		return Config{}, err
	}
	return s.Repository.SetRankingSystem(ctx, chatID, system)
}

func (s Service) SetSwapHands(ctx context.Context, chatID, userID int64, setting SwapHandsSetting) (Config, error) {
	if chatID == 0 || userID <= 0 || !setting.Valid() {
		return Config{}, ErrInvalid
	}
	if err := s.authorize(ctx, chatID, userID); err != nil {
		return Config{}, err
	}
	return s.Repository.SetSwapHands(ctx, chatID, setting)
}

func (s Service) RecordInstallation(ctx context.Context, chatID, installerID int64) (Config, error) {
	if chatID == 0 || installerID <= 0 {
		return Config{}, ErrInvalid
	}
	return s.Repository.SetInstalledBy(ctx, chatID, installerID)
}

func (s Service) ObserveGroupTitle(ctx context.Context, chatID int64, title string) error {
	if chatID == 0 || title == "" || s.Repository == nil {
		return nil
	}
	return s.Repository.ObserveGroupTitle(ctx, chatID, title)
}

func (s Service) cleanup() (CleanupRepository, error) {
	cleanup, ok := s.Repository.(CleanupRepository)
	if !ok {
		return nil, ErrInvalid
	}
	return cleanup, nil
}

// DeleteGroupData erases everything the group owns after the bot is removed
// from it. Global player history is preserved by construction: the cleanup
// only touches group-scoped rows.
func (s Service) DeleteGroupData(ctx context.Context, chatID int64) (GroupDataCounts, error) {
	if chatID == 0 {
		return GroupDataCounts{}, ErrInvalid
	}
	cleanup, err := s.cleanup()
	if err != nil {
		return GroupDataCounts{}, err
	}
	return cleanup.DeleteGroupData(ctx, chatID)
}

// MigrateGroupData moves a group's rows to its new chat id after the group
// is upgraded to a supergroup. Nothing is deleted; the group keeps its
// config and rankings under the new id.
func (s Service) MigrateGroupData(ctx context.Context, oldChatID, newChatID int64) (GroupDataCounts, error) {
	if oldChatID == 0 || newChatID == 0 || oldChatID == newChatID {
		return GroupDataCounts{}, ErrInvalid
	}
	cleanup, err := s.cleanup()
	if err != nil {
		return GroupDataCounts{}, err
	}
	return cleanup.MigrateGroupData(ctx, oldChatID, newChatID)
}

// ClearGroupRemoval is called when the bot (re)joins a group so writes for
// that chat stop being treated as leftovers from before the removal.
func (s Service) ClearGroupRemoval(ctx context.Context, chatID int64) {
	if cleanup, err := s.cleanup(); err == nil {
		cleanup.ClearGroupRemoval(ctx, chatID)
	}
}
