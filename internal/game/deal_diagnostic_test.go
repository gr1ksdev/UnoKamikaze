package game

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

// TEMPORARY DIAGNOSTIC (2026-12-29): remove together with deal_diagnostic.go.
func TestInitialDealDiagnosticLog(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	s := testService(t)
	v := create(t, s, -100123, 1, uno.BotRules())
	join(t, s, v, 1)
	join(t, s, v, 2)
	join(t, s, v, 3)
	// Player 2 presses start; dealer defaults to the first to join (1).
	started := act(t, s, v.GameID, Actor{PlayerID: 2, ChatID: -100123}, uno.Action{Type: uno.StartGame}).View

	// The diagnostic must not disturb the deal itself.
	for _, p := range started.Players {
		if p.CardCount != 7 {
			t.Fatalf("player %d has %d cards, want 7", p.ID, p.CardCount)
		}
	}

	line := buf.String()
	for _, want := range []string{
		`msg="diagnostic: initial deal wild counts"`,
		"chat_id=-100123",
		"kind=group",
		"players_count=3",
		"dealer_id=1",
		"starter_id=2",
		fmt.Sprintf("opener_id=%d", started.CurrentTurn),
		"1:1:wild=",
		"2:2:wild=",
		"3:3:wild=",
		"draw_four=",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("diagnostic log missing %q in %q", want, line)
		}
	}
	if strings.Count(line, "diagnostic: initial deal") != 1 {
		t.Fatalf("expected exactly one diagnostic line, got %q", line)
	}
}
