package uno

import (
	"slices"
	"testing"
)

func blockScenario(t *testing.T) *Game {
	t.Helper()
	return scenario(t, CaseiroRules(), [][]Card{
		{card(NoColor, SwapHands), card(Blue, One)},
		{card(Red, Five)},
		{card(Red, Skip), card(Yellow, Three)},
	}, card(Red, Nine), nil)
}

func reachBlockWindow(t *testing.T, g *Game) {
	t.Helper()
	apply(t, g, Action{Type: PlayCard, PlayerID: 1, CardID: g.Snapshot().Players[0].Hand[0]})
	apply(t, g, Action{Type: ChoosePlayer, PlayerID: 1, TargetID: 3})
	r := apply(t, g, Action{Type: ChooseColor, PlayerID: 1, Color: Red})
	if s := g.Snapshot(); s.Phase != BlockingSwap || s.Pending == nil || s.Pending.ChosenColor != Red {
		t.Fatalf("block window not open: %+v", s)
	}
	if !hasEvent(r, SwapBlockRequired, 3) {
		t.Fatalf("missing block offer: %+v", r)
	}
}

func TestSwapBlockCancelsTransferAndSkipsVictimLater(t *testing.T) {
	g := blockScenario(t)
	before := g.Snapshot()
	reachBlockWindow(t, g)

	// Only the target may decide, and only with the Skip of the chosen colour.
	rev := g.Snapshot().Revision
	rejected(t, g, Action{Type: BlockSwap, PlayerID: 2, Revision: rev}, ErrNotYourTurn)
	rejected(t, g, Action{Type: DrawCard, PlayerID: 3, Revision: rev}, ErrSwapBlockRequired)

	r := apply(t, g, Action{Type: BlockSwap, PlayerID: 3})
	after := g.Snapshot()
	if after.Phase != TakingTurn || after.Pending != nil || after.ActiveColor != Red {
		t.Fatalf("bad resolved state: %+v", after)
	}
	if !slices.Equal(after.Players[0].Hand, before.Players[0].Hand[1:]) || !slices.Equal(after.Players[2].Hand, before.Players[2].Hand[1:]) {
		t.Fatalf("hands should stay with their owners: %+v", after.Players)
	}
	if after.CurrentPlayerID != 2 || !slices.Equal(after.SkipNextFor, []PlayerID{3}) {
		t.Fatalf("wrong turn or banked skip: %+v", after)
	}
	catalog := make(map[CardID]Card, len(after.Cards))
	for _, c := range after.Cards {
		catalog[c.ID] = c
	}
	top := catalog[after.DiscardPile[len(after.DiscardPile)-1]]
	if top.Rank != Skip || top.Color != Red {
		t.Fatalf("Skip was not discarded on top: %+v", top)
	}
	if !hasEvent(r, SwapBlocked, 3) || !hasEvent(r, TurnChanged, 2) {
		t.Fatalf("missing block events: %+v", r)
	}

	// The turn returns to the swapper's successor; when it would reach the
	// victim again, the banked skip consumes that turn.
	apply(t, g, Action{Type: PlayCard, PlayerID: 2, CardID: g.Snapshot().Players[1].Hand[0]})
	final := g.Snapshot()
	if final.CurrentPlayerID != 1 || len(final.SkipNextFor) != 0 || !slices.ContainsFunc(g.Snapshot().Players, func(p Player) bool { return p.ID == 3 && p.Status == Playing }) {
		t.Fatalf("banked self-skip not consumed: %+v", final)
	}
}

func TestSwapPassHandTransfersHands(t *testing.T) {
	g := blockScenario(t)
	before := g.Snapshot()
	reachBlockWindow(t, g)

	rev := g.Snapshot().Revision
	rejected(t, g, Action{Type: PassHand, PlayerID: 2, Revision: rev}, ErrNotYourTurn)

	r := apply(t, g, Action{Type: PassHand, PlayerID: 3})
	after := g.Snapshot()
	if !slices.Equal(after.Players[0].Hand, before.Players[2].Hand) || !slices.Equal(after.Players[2].Hand, before.Players[0].Hand[1:]) {
		t.Fatalf("pass hand did not transfer: %+v", after.Players)
	}
	if len(after.SkipNextFor) != 0 || after.CurrentPlayerID != 2 || !hasEvent(r, HandsSwapped, 1) || !hasEvent(r, HandsPassed, 3) {
		t.Fatalf("bad pass outcome: %+v, %+v", after, r)
	}
}

func TestSwapAllowOnTimeoutStillTransfersHands(t *testing.T) {
	g := blockScenario(t)
	before := g.Snapshot()
	reachBlockWindow(t, g)

	r := apply(t, g, Action{Type: AllowSwap, PlayerID: 3})
	after := g.Snapshot()
	if !slices.Equal(after.Players[0].Hand, before.Players[2].Hand) || !slices.Equal(after.Players[2].Hand, before.Players[0].Hand[1:]) {
		t.Fatalf("allow did not transfer: %+v", after.Players)
	}
	if len(after.SkipNextFor) != 0 || after.CurrentPlayerID != 2 || !hasEvent(r, HandsSwapped, 1) {
		t.Fatalf("bad allow outcome: %+v, %+v", after, r)
	}
}

func TestSwapWithoutBlockCardStillWaitsForTheTarget(t *testing.T) {
	g := scenario(t, CaseiroRules(), [][]Card{
		{card(NoColor, SwapHands), card(Blue, One)},
		{card(Red, Five)},
		{card(Yellow, Skip), card(Yellow, Three)},
	}, card(Red, Nine), nil)
	before := g.Snapshot()
	apply(t, g, Action{Type: PlayCard, PlayerID: 1, CardID: before.Players[0].Hand[0]})
	apply(t, g, Action{Type: ChoosePlayer, PlayerID: 1, TargetID: 3})
	r := apply(t, g, Action{Type: ChooseColor, PlayerID: 1, Color: Red})
	if s := g.Snapshot(); s.Phase != BlockingSwap || !hasEvent(r, SwapBlockRequired, 3) {
		t.Fatalf("target should decide even without the Skip: %+v, %+v", s, r)
	}

	r = apply(t, g, Action{Type: PassHand, PlayerID: 3})
	after := g.Snapshot()
	if after.Phase != TakingTurn || after.Pending != nil || !hasEvent(r, HandsSwapped, 1) {
		t.Fatalf("hand-off did not resolve: %+v, %+v", after, r)
	}
}

func TestBankedSkipsAccumulateAndConsumeInOrder(t *testing.T) {
	g := scenario(t, CaseiroRules(), [][]Card{
		{card(NoColor, SwapHands), card(Blue, One), card(Green, Two)},
		{card(NoColor, SwapHands), card(Yellow, Three), card(Red, Four)},
		{card(Red, Skip), card(Blue, Five)},
		{card(Green, Skip), card(Blue, Six)},
	}, card(Red, Nine), nil)

	// Player 1 swaps with 3; 3 blocks with the red Skip and banks a self-skip.
	apply(t, g, Action{Type: PlayCard, PlayerID: 1, CardID: g.Snapshot().Players[0].Hand[0]})
	apply(t, g, Action{Type: ChoosePlayer, PlayerID: 1, TargetID: 3})
	apply(t, g, Action{Type: ChooseColor, PlayerID: 1, Color: Red})
	apply(t, g, Action{Type: BlockSwap, PlayerID: 3})
	if s := g.Snapshot(); !slices.Equal(s.SkipNextFor, []PlayerID{3}) || s.CurrentPlayerID != 2 {
		t.Fatalf("first bank wrong: %+v", s)
	}

	// Player 2 swaps with 4; 4 blocks too, before 3's turn ever arrives.
	apply(t, g, Action{Type: PlayCard, PlayerID: 2, CardID: g.Snapshot().Players[1].Hand[0]})
	apply(t, g, Action{Type: ChoosePlayer, PlayerID: 2, TargetID: 4})
	apply(t, g, Action{Type: ChooseColor, PlayerID: 2, Color: Green})
	r := apply(t, g, Action{Type: BlockSwap, PlayerID: 4})

	// Both banked skips are consumed in turn order: 3 first, then 4.
	if s := g.Snapshot(); s.CurrentPlayerID != 1 || len(s.SkipNextFor) != 0 {
		t.Fatalf("banked skips not consumed in order: %+v", s)
	}
	for _, id := range []PlayerID{3, 4} {
		if !slices.ContainsFunc(r.Events, func(e Event) bool { return e.Type == PlayerSkipped && e.PlayerID == id && e.Reason == "block" }) {
			t.Fatalf("missing block-skip event for %d: %+v", id, r.Events)
		}
	}
}

func TestBankedSkipClearsWhenVictimLeaves(t *testing.T) {
	g := blockScenario(t)
	reachBlockWindow(t, g)
	apply(t, g, Action{Type: BlockSwap, PlayerID: 3})
	if s := g.Snapshot(); !slices.Equal(s.SkipNextFor, []PlayerID{3}) {
		t.Fatalf("expected banked skip for 3: %+v", s)
	}

	// Leaving with a banked skip must succeed and drop the pending penalty.
	apply(t, g, Action{Type: LeaveGame, PlayerID: 3})
	s := g.Snapshot()
	if s.Phase != TakingTurn || len(s.SkipNextFor) != 0 || !slices.Equal(s.Order, []PlayerID{1, 2}) || s.CurrentPlayerID != 2 {
		t.Fatalf("leave with banked skip mishandled: %+v", s)
	}
}

func TestPendingActorLeaveOrKickCancelsChoice(t *testing.T) {
	t.Run("choosing color leaves", func(t *testing.T) {
		g := scenario(t, CaseiroRules(), [][]Card{
			{card(NoColor, Wild), card(Red, One)},
			{card(Blue, One)},
			{card(Green, One)},
		}, card(Red, Five), nil)
		apply(t, g, Action{Type: PlayCard, PlayerID: 1, CardID: g.Snapshot().Players[0].Hand[0]})
		apply(t, g, Action{Type: LeaveGame, PlayerID: 1})
		if s := g.Snapshot(); s.Phase != TakingTurn || s.Pending != nil || s.CurrentPlayerID != 2 || s.ActiveColor != Red {
			t.Fatalf("leave during color choice not cancelled cleanly: %+v", s)
		}
	})
	t.Run("choosing player leaves", func(t *testing.T) {
		g := swapScenario(t)
		apply(t, g, Action{Type: PlayCard, PlayerID: 1, CardID: g.Snapshot().Players[0].Hand[0]})
		apply(t, g, Action{Type: LeaveGame, PlayerID: 1})
		if s := g.Snapshot(); s.Phase != TakingTurn || s.Pending != nil || s.CurrentPlayerID != 2 {
			t.Fatalf("leave during player choice not cancelled cleanly: %+v", s)
		}
	})
	t.Run("swapper leaves during block window", func(t *testing.T) {
		g := blockScenario(t)
		reachBlockWindow(t, g)
		before := g.Snapshot()
		apply(t, g, Action{Type: LeaveGame, PlayerID: 1})
		s := g.Snapshot()
		if s.Phase != TakingTurn || s.Pending != nil || s.ActiveColor != Red || s.CurrentPlayerID != 2 {
			t.Fatalf("swapper leave mishandled: %+v", s)
		}
		if !slices.Equal(s.Players[2].Hand, before.Players[2].Hand) {
			t.Fatalf("cancelled swap moved the victim's hand: %+v", s.Players[2])
		}
	})
	t.Run("pending actor kicked", func(t *testing.T) {
		g := scenario(t, CaseiroRules(), [][]Card{
			{card(NoColor, Wild), card(Red, One)},
			{card(Blue, One)},
			{card(Green, One)},
		}, card(Red, Five), nil)
		apply(t, g, Action{Type: PlayCard, PlayerID: 1, CardID: g.Snapshot().Players[0].Hand[0]})
		apply(t, g, Action{Type: KickPlayer, PlayerID: 99, TargetID: 1})
		if s := g.Snapshot(); s.Phase != TakingTurn || s.Pending != nil || s.CurrentPlayerID != 2 || s.Players[0].Status != Left {
			t.Fatalf("kick during color choice mishandled: %+v", s)
		}
	})
}

func TestSwapBlockAsLastCardWins(t *testing.T) {
	g := scenario(t, CaseiroRules(), [][]Card{
		{card(NoColor, SwapHands), card(Blue, One)},
		{card(Red, Five)},
		{card(Red, Skip)},
	}, card(Red, Nine), nil)
	reachBlockWindow(t, g)
	r := apply(t, g, Action{Type: BlockSwap, PlayerID: 3})
	if !hasEvent(r, PlayerWon, 3) || !hasEvent(r, CardPlayed, 3) {
		t.Fatalf("last Skip should win: %+v", r)
	}
	if s := g.Snapshot(); len(s.SkipNextFor) != 0 || s.CurrentPlayerID != 2 {
		t.Fatalf("winner should not be banked for a skip: %+v", s)
	}
}
