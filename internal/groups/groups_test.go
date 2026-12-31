package groups

import (
	"context"
	"errors"
	"testing"
)

type memoryRepo struct {
	c      Config
	writes int
}

func (r *memoryRepo) GetOrCreateGroupConfig(context.Context, int64) (Config, error) { return r.c, nil }
func (r *memoryRepo) SetRankingSystem(_ context.Context, _ int64, s RankingSystem) (Config, error) {
	r.writes++
	r.c.RankingSystem = s
	return r.c, nil
}
func (r *memoryRepo) SetSwapHands(_ context.Context, _ int64, setting SwapHandsSetting) (Config, error) {
	r.writes++
	r.c.SwapHands = setting
	return r.c, nil
}
func (r *memoryRepo) SetInstalledBy(_ context.Context, _ int64, installerID int64) (Config, error) {
	r.writes++
	r.c.InstalledByUserID = &installerID
	return r.c, nil
}
func (r *memoryRepo) ObserveGroupTitle(_ context.Context, _ int64, title string) error {
	r.writes++
	r.c.Title = title
	return nil
}

func TestPermission(t *testing.T) {
	installer := int64(7)
	for _, tt := range []struct {
		name      string
		id        int64
		role      Membership
		lookupErr error
		allow     bool
	}{
		{"admin", 8, Membership{Admin: true, Member: true}, nil, true},
		{"installer member", 7, Membership{Member: true}, nil, true},
		{"installer left", 7, Membership{}, nil, false},
		{"ordinary member", 8, Membership{Member: true}, nil, false},
		{"failed lookup", 7, Membership{Member: true}, errors.New("offline"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := &memoryRepo{c: Defaults(42)}
			r.c.InstalledByUserID = &installer
			s := Service{Repository: r, LookupMembership: func(context.Context, int64, int64) (Membership, error) { return tt.role, tt.lookupErr }}

			_, allowed, err := s.CanConfigureUser(t.Context(), 42, tt.id)
			if (err == nil && allowed) != tt.allow {
				t.Fatalf("canConfigureUser allow %t allowed %t err %v", tt.allow, allowed, err)
			}

			_, err = s.SetRankingSystem(t.Context(), 42, tt.id, Updated)
			if (err == nil) != tt.allow {
				t.Fatalf("ranking allow %t error %v", tt.allow, err)
			}
			if !tt.allow && r.writes != 0 {
				t.Fatal("unauthorized write")
			}
		})
	}
}

func TestRecordInstallation(t *testing.T) {
	r := &memoryRepo{c: Defaults(42)}
	s := Service{Repository: r}
	c, err := s.RecordInstallation(t.Context(), 42, 99)
	if err != nil {
		t.Fatal(err)
	}
	if c.InstalledByUserID == nil || *c.InstalledByUserID != 99 {
		t.Fatalf("unexpected installed by: %v", c.InstalledByUserID)
	}
}

func TestNewGroupsDefaultToUpdated(t *testing.T) {
	c := Defaults(123)
	if c.RankingSystem != Updated || c.Revision != 1 {
		t.Fatalf("incorrect new group defaults: %+v", c)
	}
}

func TestSwapHandsResolvePrecedence(t *testing.T) {
	for _, tt := range []struct {
		setting SwapHandsSetting
		global  bool
		want    bool
	}{
		{SwapInherit, true, true},
		{SwapInherit, false, false},
		{SwapOn, false, true},
		{SwapOff, true, false},
		{"", false, false}, // unset behaves as inherit
		{"", true, true},
	} {
		if got := tt.setting.Resolve(tt.global); got != tt.want {
			t.Fatalf("%q.Resolve(%v)=%v, want %v", tt.setting, tt.global, got, tt.want)
		}
	}
	if Defaults(1).SwapHands != SwapInherit {
		t.Fatal("new groups must inherit the global swap setting")
	}
}

type fakeGlobal struct {
	on  bool
	err error
}

func (f *fakeGlobal) GetGlobalSwapHands(context.Context) (bool, error) { return f.on, f.err }
func (f *fakeGlobal) SetGlobalSwapHands(_ context.Context, on bool) (bool, error) {
	f.on = on
	return on, f.err
}

func TestEffectiveSwapHandsFallbacks(t *testing.T) {
	inherit := Defaults(42)
	if !(Service{}).EffectiveSwapHands(t.Context(), inherit) {
		t.Fatal("no global repository must default to on")
	}
	offline := Service{Global: &fakeGlobal{on: false, err: errors.New("offline")}}
	if !offline.EffectiveSwapHands(t.Context(), inherit) {
		t.Fatal("unavailable global value must fall back to on")
	}
	off := Service{Global: &fakeGlobal{on: false}}
	if off.EffectiveSwapHands(t.Context(), inherit) {
		t.Fatal("inherit must follow global off")
	}
	explicit := Defaults(42)
	explicit.SwapHands = SwapOn
	if !off.EffectiveSwapHands(t.Context(), explicit) {
		t.Fatal("explicit group on must beat global off")
	}
}

func TestSetSwapHandsPermission(t *testing.T) {
	r := &memoryRepo{c: Defaults(42)}
	admin := Service{Repository: r, LookupMembership: func(context.Context, int64, int64) (Membership, error) {
		return Membership{Admin: true, Member: true}, nil
	}}
	c, err := admin.SetSwapHands(t.Context(), 42, 8, SwapOff)
	if err != nil || c.SwapHands != SwapOff {
		t.Fatalf("admin set swap: %+v %v", c, err)
	}
	member := Service{Repository: r, LookupMembership: func(context.Context, int64, int64) (Membership, error) {
		return Membership{Member: true}, nil
	}}
	if _, err := member.SetSwapHands(t.Context(), 42, 9, SwapOn); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member set swap err=%v, want ErrForbidden", err)
	}
	if _, err := admin.SetSwapHands(t.Context(), 42, 8, "bogus"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid setting err=%v, want ErrInvalid", err)
	}
}

// The bot owner (OWNER_ID) configures any group as if they were a group
// admin, even as a plain member and even if the membership lookup would
// fail; everyone else keeps the admin/installer rule.
func TestOwnerCanConfigure(t *testing.T) {
	r := &memoryRepo{c: Defaults(42)}
	owner := Service{Repository: r, OwnerID: 777, LookupMembership: func(context.Context, int64, int64) (Membership, error) {
		return Membership{Member: true}, nil
	}}
	if _, allowed, err := owner.CanConfigureUser(t.Context(), 42, 777); err != nil || !allowed {
		t.Fatalf("owner CanConfigureUser allowed=%t err=%v", allowed, err)
	}
	if _, err := owner.SetRankingSystem(t.Context(), 42, 777, Legacy); err != nil {
		t.Fatalf("owner SetRankingSystem: %v", err)
	}
	if _, err := owner.SetSwapHands(t.Context(), 42, 777, SwapOff); err != nil {
		t.Fatalf("owner SetSwapHands: %v", err)
	}
	if _, allowed, _ := owner.CanConfigureUser(t.Context(), 42, 888); allowed {
		t.Fatal("plain member must not configure")
	}
	if _, err := owner.SetRankingSystem(t.Context(), 42, 888, Updated); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member SetRankingSystem err=%v, want ErrForbidden", err)
	}
	// Without OWNER_ID the same user is an ordinary member.
	unset := Service{Repository: r, LookupMembership: owner.LookupMembership}
	if _, allowed, _ := unset.CanConfigureUser(t.Context(), 42, 777); allowed {
		t.Fatal("without OwnerID the user must not configure")
	}
}
