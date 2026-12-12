package game

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

func TestPrivateViewsAndReadOnlyProjection(t *testing.T) {
	s := testService(t)
	v := position(t, s, uno.BotRules(), false)
	e := s.manager.byID[v.GameID].entry
	before := e.engine.Snapshot()
	for _, id := range []uno.PlayerID{1, 2, 3} {
		got, err := s.PlayerView(t.Context(), Actor{PlayerID: id}, v.GameID)
		if err != nil {
			t.Fatal(err)
		}
		want := before.Players[int(id)-1].Hand
		if len(got.Hand) != len(want) || got.PlayerID != id || got.Public.Revision != before.Revision {
			t.Fatal(got)
		}
		for i, c := range got.Hand {
			if c.Card.ID != want[i] || c.Playable != (e.engine.CanPlay(id, c.Card.ID) == nil) {
				t.Fatal("wrong private projection")
			}
		}
	}
	if _, err := s.PlayerView(t.Context(), Actor{PlayerID: 99}, v.GameID); !errors.Is(err, ErrNotParticipant) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, e.engine.Snapshot()) {
		t.Fatal("view mutated engine")
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{`"Hand"`, `"Cards"`, `"DrawPile"`, `"DiscardPile"`, `"Pending"`, `"State"`, `"a"`, `"b"`, `"c"`, `"draw"`} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("public leak %s: %s", secret, raw)
		}
	}
	// Check the exported API transitively, including nested slices and pointers.
	var inspect func(reflect.Type)
	inspect = func(typ reflect.Type) {
		if typ == reflect.TypeFor[uno.State]() || typ == reflect.TypeFor[uno.Game]() || typ == reflect.TypeFor[uno.Player]() {
			t.Fatalf("snapshot/runtime escaped: %v", typ)
		}
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			inspect(typ.Elem())
		case reflect.Struct:
			for i := 0; i < typ.NumField(); i++ {
				if typ.Field(i).IsExported() {
					inspect(typ.Field(i).Type)
				}
			}
		}
	}
	api := reflect.TypeFor[*Service]()
	for i := 0; i < api.NumMethod(); i++ {
		method := api.Method(i).Type
		for j := 0; j < method.NumOut(); j++ {
			inspect(method.Out(j))
		}
	}
}

func TestDrawEventsAndReturnedCopies(t *testing.T) {
	s := testService(t)
	v := position(t, s, uno.BotRules(), false)
	out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.DrawCard})
	found := false
	for _, ev := range out.Events {
		if ev.Type == uno.CardsDrawn {
			found = true
			if ev.CardID != "" || ev.Count != 1 {
				t.Fatal("private draw event", ev)
			}
		}
	}
	if !found {
		t.Fatal("missing draw event")
	}
	own, _ := s.PlayerView(t.Context(), Actor{PlayerID: 1}, v.GameID)
	other, _ := s.PlayerView(t.Context(), Actor{PlayerID: 2}, v.GameID)
	if own.DrawnCardID != "draw" || other.DrawnCardID != "" {
		t.Fatal("draw identity scope")
	}
	public, _ := s.PublicView(t.Context(), v.GameID)
	out.View.Players[0].CardCount = 999
	out.View.Order[0] = 999
	out.View.TopCard.ID = "fake"
	out.Events[0].CardID = "fake"
	own.Hand[0].Card.ID = "fake"
	own.Public.Players[0].ID = 999
	own.Public.Order[0] = 999
	own.Public.TopCard.ID = "fake"
	list, _ := s.FindPlayerGames(t.Context(), Actor{PlayerID: 1})
	list[0].GameID = "fake"
	again, _ := s.PublicView(t.Context(), v.GameID)
	if !reflect.DeepEqual(public, again) {
		t.Fatal("public alias")
	}
	private, _ := s.PlayerView(t.Context(), Actor{PlayerID: 1}, v.GameID)
	if private.Hand[0].Card.ID != "a" {
		t.Fatal("hand alias")
	}
	list, _ = s.FindPlayerGames(t.Context(), Actor{PlayerID: 1})
	if list[0].GameID != v.GameID {
		t.Fatal("summary alias")
	}
	assertIndexes(t, s)
}

func TestClosedSummaryCopies(t *testing.T) {
	s := testService(t)
	v := position(t, s, uno.ClassicRules(), false)
	out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "a"})
	expected, _ := s.PublicView(t.Context(), v.GameID)
	damage := func(v *PublicGameView) {
		v.Players[0].ID = 99
		v.Order[0] = 99
		v.Placements[0].PlayerID = 99
		v.TopCard.ID = "fake"
	}
	damage(&out.View)
	got, _ := s.PublicView(t.Context(), v.GameID)
	if !reflect.DeepEqual(expected, got) {
		t.Fatal("outcome aliases archive")
	}
	damage(&got)
	got, _ = s.PublicView(t.Context(), v.GameID)
	if !reflect.DeepEqual(expected, got) {
		t.Fatal("archive query aliases archive")
	}
	assertIndexes(t, s)
}

func drawCounterCard(id string, color uno.Color, rank uno.Rank) uno.Card {
	return uno.Card{ID: uno.CardID(id), Color: color, Rank: rank}
}

// drawCounterPosition installs an exact, validated engine position in a fresh
// service so tests can drive the real Apply -> publicView pipeline.
func drawCounterPosition(t *testing.T, rules uno.Rules, activeColor uno.Color, top uno.Card, hands [][]uno.Card) (*Service, PublicGameView) {
	t.Helper()
	s := testService(t)
	v := create(t, s, 1, 1, rules)
	cards := []uno.Card{top}
	players := make([]uno.Player, len(hands))
	order := make([]uno.PlayerID, len(hands))
	for i, hand := range hands {
		ids := make([]uno.CardID, len(hand))
		for j, c := range hand {
			cards = append(cards, c)
			ids[j] = c.ID
		}
		players[i] = uno.Player{ID: uno.PlayerID(i + 1), Status: uno.Playing, Hand: ids}
		order[i] = uno.PlayerID(i + 1)
	}
	var drawPile []uno.CardID
	for i := range 30 {
		id := uno.CardID("draw-" + strconv.Itoa(i))
		cards = append(cards, uno.Card{ID: id, Color: uno.Blue, Rank: uno.Nine})
		drawPile = append(drawPile, id)
	}
	state := uno.State{
		ID: v.GameID, Revision: 10, Rules: rules, Phase: uno.TakingTurn,
		Cards: cards, DiscardPile: []uno.CardID{top.ID}, DrawPile: drawPile,
		Players: players, Order: order, DealerID: order[len(order)-1],
		CurrentPlayerID: 1, Direction: 1, ActiveColor: activeColor,
	}
	engine, err := uno.Restore(state, func([]uno.CardID) {})
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.manager.lockGame(t.Context(), v.GameID)
	if err != nil {
		t.Fatal(err)
	}
	before := e.engine.Snapshot()
	e.engine = engine
	out := s.manager.publish(e, before, state, uno.Result{})
	e.mu.Unlock()
	assertIndexes(t, s)
	return s, out.View
}

func drawCounterEngineState(t *testing.T, s *Service, v PublicGameView) uno.State {
	t.Helper()
	entry := s.manager.byID[v.GameID].entry
	if entry == nil || entry.engine == nil {
		t.Fatal("missing engine")
	}
	return entry.engine.Snapshot()
}

func requirePublicDrawCounter(t *testing.T, view PublicGameView, want int) {
	t.Helper()
	if view.DrawCounter != want {
		t.Fatalf("public draw counter = %d, want %d (phase=%v)", view.DrawCounter, want, view.Phase)
	}
}

func TestPublicViewDrawCounterIncludesPendingStackedDrawFour(t *testing.T) {
	top := func() uno.Card { return drawCounterCard("top", uno.Red, uno.Three) }
	stackedOnTwo := func() [][]uno.Card {
		return [][]uno.Card{
			{drawCounterCard("p1-two", uno.Red, uno.DrawTwo), drawCounterCard("p1-five", uno.Red, uno.Five)},
			{drawCounterCard("p2-four", uno.NoColor, uno.WildDrawFour), drawCounterCard("p2-nine", uno.Blue, uno.Nine)},
			{drawCounterCard("p3-one", uno.Green, uno.One)},
		}
	}

	t.Run("plus two then plus four reports six while colour is pending", func(t *testing.T) {
		s, v := drawCounterPosition(t, uno.CaseiroRules(), uno.Red, top(), stackedOnTwo())
		out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-two"})
		requirePublicDrawCounter(t, out.View, 2)

		// Regression: the played +4 stayed invisible until the colour was
		// chosen, so this confirmation kept announcing the old +2.
		out = act(t, s, v.GameID, Actor{PlayerID: 2}, uno.Action{Type: uno.PlayCard, CardID: "p2-four"})
		if out.View.Phase != uno.ChoosingColor || out.View.ColorChooserID != 2 {
			t.Fatalf("expected pending colour choice by player 2, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 6)
		if engine := drawCounterEngineState(t, s, out.View); engine.DrawCounter != 2 {
			t.Fatalf("engine counter must stay deferred during ChoosingColor, got %d", engine.DrawCounter)
		}

		out = act(t, s, v.GameID, Actor{PlayerID: 2}, uno.Action{Type: uno.ChooseColor, Color: uno.Blue})
		requirePublicDrawCounter(t, out.View, 6)
		if out.View.Phase != uno.TakingTurn || out.View.CurrentTurn != 3 {
			t.Fatalf("expected player 3 turn after colour choice, got %+v", out.View)
		}
		if engine := drawCounterEngineState(t, s, out.View); engine.DrawCounter != 6 {
			t.Fatalf("engine counter after colour choice = %d, want 6 (no double count)", engine.DrawCounter)
		}
		assertIndexes(t, s)
	})

	t.Run("plus four on plus four reports eight while colour is pending", func(t *testing.T) {
		hands := [][]uno.Card{
			{drawCounterCard("p1-four", uno.NoColor, uno.WildDrawFour), drawCounterCard("p1-five", uno.Blue, uno.Five)},
			{drawCounterCard("p2-four", uno.NoColor, uno.WildDrawFour), drawCounterCard("p2-two", uno.Red, uno.DrawTwo), drawCounterCard("p2-nine", uno.Blue, uno.Nine)},
			{drawCounterCard("p3-one", uno.Green, uno.One)},
		}
		s, v := drawCounterPosition(t, uno.CaseiroRules(), uno.Red, top(), hands)
		out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-four"})
		requirePublicDrawCounter(t, out.View, 4)
		out = act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.ChooseColor, Color: uno.Red})
		requirePublicDrawCounter(t, out.View, 4)

		out = act(t, s, v.GameID, Actor{PlayerID: 2}, uno.Action{Type: uno.PlayCard, CardID: "p2-four"})
		if out.View.Phase != uno.ChoosingColor {
			t.Fatalf("expected second colour choice, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 8)
		if engine := drawCounterEngineState(t, s, out.View); engine.DrawCounter != 4 {
			t.Fatalf("engine counter during second ChoosingColor = %d, want 4", engine.DrawCounter)
		}
		out = act(t, s, v.GameID, Actor{PlayerID: 2}, uno.Action{Type: uno.ChooseColor, Color: uno.Blue})
		requirePublicDrawCounter(t, out.View, 8)
		if engine := drawCounterEngineState(t, s, out.View); engine.DrawCounter != 8 {
			t.Fatalf("engine counter after second colour choice = %d, want 8", engine.DrawCounter)
		}
		assertIndexes(t, s)
	})

	t.Run("fresh plus four reports four while colour is pending", func(t *testing.T) {
		hands := [][]uno.Card{
			{drawCounterCard("p1-four", uno.NoColor, uno.WildDrawFour), drawCounterCard("p1-five", uno.Blue, uno.Five)},
			{drawCounterCard("p2-nine", uno.Blue, uno.Nine)},
			{drawCounterCard("p3-one", uno.Green, uno.One)},
		}
		s, v := drawCounterPosition(t, uno.BotRules(), uno.Red, top(), hands)
		out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-four"})
		if out.View.Phase != uno.ChoosingColor {
			t.Fatalf("expected colour choice, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 4)
		if engine := drawCounterEngineState(t, s, out.View); engine.DrawCounter != 0 {
			t.Fatalf("engine counter during ChoosingColor = %d, want 0", engine.DrawCounter)
		}
		out = act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.ChooseColor, Color: uno.Green})
		requirePublicDrawCounter(t, out.View, 4)
		if out.View.CurrentTurn != 2 {
			t.Fatalf("expected player 2 turn, got %+v", out.View)
		}
		assertIndexes(t, s)
	})

	t.Run("plain wild carries no pending draw", func(t *testing.T) {
		hands := [][]uno.Card{
			{drawCounterCard("p1-wild", uno.NoColor, uno.Wild), drawCounterCard("p1-five", uno.Red, uno.Five)},
			{drawCounterCard("p2-nine", uno.Blue, uno.Nine)},
			{drawCounterCard("p3-one", uno.Green, uno.One)},
		}
		s, v := drawCounterPosition(t, uno.CaseiroRules(), uno.Red, top(), hands)
		out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-wild"})
		if out.View.Phase != uno.ChoosingColor {
			t.Fatalf("expected colour choice, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 0)
		out = act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.ChooseColor, Color: uno.Blue})
		requirePublicDrawCounter(t, out.View, 0)
		assertIndexes(t, s)
	})

	t.Run("swap hands carries no pending draw", func(t *testing.T) {
		hands := [][]uno.Card{
			{drawCounterCard("p1-swap", uno.NoColor, uno.SwapHands), drawCounterCard("p1-five", uno.Red, uno.Five)},
			{drawCounterCard("p2-one", uno.Green, uno.One), drawCounterCard("p2-nine", uno.Blue, uno.Nine)},
			{drawCounterCard("p3-one", uno.Green, uno.One)},
		}
		s, v := drawCounterPosition(t, uno.CaseiroRules(), uno.Red, top(), hands)
		out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-swap"})
		if out.View.Phase != uno.ChoosingPlayer {
			t.Fatalf("expected player choice, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 0)
		out = act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.ChoosePlayer, TargetID: 2})
		if out.View.Phase != uno.ChoosingColor || !out.View.SwapPending {
			t.Fatalf("expected pending swap colour choice, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 0)
		out = act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.ChooseColor, Color: uno.Red})
		if out.View.Phase != uno.BlockingSwap {
			t.Fatalf("expected swap block window, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 0)
		out = act(t, s, v.GameID, Actor{PlayerID: 2}, uno.Action{Type: uno.PassHand})
		requirePublicDrawCounter(t, out.View, 0)
		assertIndexes(t, s)
	})

	t.Run("classic rules never carry the pending draw into the counter", func(t *testing.T) {
		hands := [][]uno.Card{
			{drawCounterCard("p1-four", uno.NoColor, uno.WildDrawFour), drawCounterCard("p1-five", uno.Blue, uno.Five)},
			{drawCounterCard("p2-one", uno.Green, uno.One)},
			{drawCounterCard("p3-one", uno.Green, uno.One)},
		}
		s, v := drawCounterPosition(t, uno.ClassicRules(), uno.Red, top(), hands)
		out := act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-four"})
		if out.View.Phase != uno.ChoosingColor {
			t.Fatalf("expected colour choice, got %+v", out.View)
		}
		requirePublicDrawCounter(t, out.View, 0)

		// Without stacking the colour choice pays the +4 immediately and
		// skips the target; the counter itself must remain zero.
		out = act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.ChooseColor, Color: uno.Red})
		requirePublicDrawCounter(t, out.View, 0)
		if out.View.CurrentTurn != 3 || len(out.View.Players) != 3 || out.View.Players[1].CardCount != 5 {
			t.Fatalf("expected immediate +4 payment and skip, got %+v", out.View)
		}
		assertIndexes(t, s)
	})

	t.Run("leaving during colour choice cancels the pending draw", func(t *testing.T) {
		s, v := drawCounterPosition(t, uno.CaseiroRules(), uno.Red, top(), stackedOnTwo())
		act(t, s, v.GameID, Actor{PlayerID: 1}, uno.Action{Type: uno.PlayCard, CardID: "p1-two"})
		out := act(t, s, v.GameID, Actor{PlayerID: 2}, uno.Action{Type: uno.PlayCard, CardID: "p2-four"})
		requirePublicDrawCounter(t, out.View, 6)

		out = act(t, s, v.GameID, Actor{PlayerID: 2, ChatID: out.View.ChatID}, uno.Action{Type: uno.LeaveGame})
		if out.View.Phase != uno.TakingTurn || out.View.CurrentTurn != 3 {
			t.Fatalf("expected cancelled choice to pass the turn to player 3, got %+v", out.View)
		}
		// The cancelled +4 must not linger: only the original +2 is owed.
		requirePublicDrawCounter(t, out.View, 2)
		engine := drawCounterEngineState(t, s, out.View)
		if engine.DrawCounter != 2 || engine.Pending != nil {
			t.Fatalf("expected engine counter 2 with no pending choice, got counter=%d pending=%+v", engine.DrawCounter, engine.Pending)
		}
		if len(out.View.Players) != 3 || out.View.Players[1].Status != uno.Left {
			t.Fatalf("expected player 2 marked left, got %+v", out.View.Players)
		}

		// Player 3 still owes exactly the original +2, not a phantom 6.
		out = act(t, s, v.GameID, Actor{PlayerID: 3}, uno.Action{Type: uno.DrawCard})
		requirePublicDrawCounter(t, out.View, 0)
		engine = drawCounterEngineState(t, s, out.View)
		if engine.DrawCounter != 0 || len(engine.Players[2].Hand) != 3 {
			t.Fatalf("expected player 3 to draw only the original 2, counter=%d hand=%d", engine.DrawCounter, len(engine.Players[2].Hand))
		}
		assertIndexes(t, s)
	})
}
