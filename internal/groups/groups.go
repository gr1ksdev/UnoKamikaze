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

var (
	ErrForbidden            = errors.New("groups: configuration permission denied")
	ErrInvalid              = errors.New("groups: invalid configuration")
	ErrNeedsProductDecision = errors.New("groups: cannot switch ranking system with existing accumulated scores")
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
