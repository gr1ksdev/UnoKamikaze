package telegram

import (
	"strings"
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

// Same player up again right after acting: "Ainda é sua Vez:" instead of
// repeating "Vez de:". A different next player keeps the plain line, and
// decision prompts are untouched.
func TestNarratorStillYourTurn(t *testing.T) {
	r, v := polishFixture() // CurrentTurn = Mezi (22)
	text := plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if text != "Ainda é sua Vez: Mezi" {
		t.Fatalf("repeat turn narration: %q", text)
	}
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 11, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if text != "Vez de: Mezi" {
		t.Fatalf("normal turn narration changed: %q", text)
	}
	for lang, want := range map[i18n.Lang]string{
		i18n.EN: "Still your turn: Mezi",
		i18n.ES: "Sigue siendo tu turno: Mezi",
		i18n.RU: "Снова ваш ход: Mezi",
	} {
		got := plainGameplay(r.RenderActionConfirmation(lang, 22, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
		if got != want {
			t.Fatalf("%s repeat turn: %q want %q", lang, got, want)
		}
	}
	// Colour choice by the same player stays a decision prompt.
	v.Phase = uno.ChoosingColor
	v.ColorChooserID = 22
	text = plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if !strings.Contains(text, "escolha uma cor") || strings.Contains(text, "Ainda") {
		t.Fatalf("decision prompt changed: %q", text)
	}
}

// Whoever went out first keeps their name bold until the match ends:
// narrator, /state order and placements, and the final classification.
// Other names stay plain, and nobody is bold before first place exists.
func TestFirstPlaceNameBoldUntilEnd(t *testing.T) {
	r, v := polishFixture()
	if strings.Contains(r.RenderTurn(i18n.PT, v), "<b>") {
		t.Fatal("bold before anyone went out")
	}
	v.Placements = []uno.Placement{{PlayerID: 11, Position: 1, WentOut: true}}
	v.Order = []uno.PlayerID{22, 33}
	v.Players[0].Active = false
	state := r.RenderPublicState(i18n.PT, v)
	if !strings.Contains(state, "🥇 <a href=\"tg://user?id=999\"><b>Freddy</b></a>") {
		t.Fatalf("winner not bold in state placements: %s", state)
	}
	if strings.Contains(state, "<b>Mezi</b>") || strings.Contains(state, "<b>Jeesttin</b>") {
		t.Fatalf("non-winner bold: %s", state)
	}
	// Announcement naming the winner (e.g. bluff) bolds them too.
	ann := r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.CallBluff},
		game.Outcome{View: v, Events: []uno.Event{{Type: uno.BluffCalled, TargetID: 11, Success: true, Count: 4}}})
	if !strings.Contains(ann, "<b>Freddy</b>") {
		t.Fatalf("winner not bold in announcement: %s", ann)
	}
	// Final classification keeps the winner bold.
	v.Closed = true
	v.Phase = uno.Finished
	v.Placements = []uno.Placement{{PlayerID: 11, Position: 1}, {PlayerID: 22, Position: 2}, {PlayerID: 33, Position: 3}}
	final := r.RenderActionConfirmation(i18n.PT, 33, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v})
	if !strings.Contains(final, "🥇 <a href=\"tg://user?id=999\"><b>Freddy</b></a>") ||
		strings.Contains(final, "<b>Mezi</b>") {
		t.Fatalf("final classification highlight wrong: %s", final)
	}
}

// The username must never leak into bot messages: only the display name,
// clickable, in narrator lines and announcements (Gabriel, 2026-12-29).
func TestNarratorNeverShowsUsername(t *testing.T) {
	r, v := polishFixture()
	r.userCache.Put(22, "Senzu", "superintendente")
	turn := r.RenderTurn(i18n.PT, v)
	if got := plainGameplay(turn); got != "Vez de: Senzu" {
		t.Fatalf("turn line leaks username: %q", got)
	}
	if !strings.Contains(turn, `<a href="tg://user?id=22">Senzu</a>`) {
		t.Fatalf("mention link broken: %s", turn)
	}
	still := plainGameplay(r.RenderActionConfirmation(i18n.PT, 22, uno.Action{Type: uno.PlayCard}, game.Outcome{View: v}))
	if still != "Ainda é sua Vez: Senzu" {
		t.Fatalf("repeat turn leaks username: %q", still)
	}
	unoAnn := plainGameplay(i18n.T(i18n.PT, i18n.UnoAnnouncement, r.PlayerLink(i18n.PT, 22, v)))
	if unoAnn != "🚨 UNO!!! Senzu tem só UMA carta! 🚨" {
		t.Fatalf("UNO announcement leaks username: %q", unoAnn)
	}
	// First-place bold still applies, without the username.
	v.Placements = []uno.Placement{{PlayerID: 22, Position: 1, WentOut: true}}
	if link := r.PlayerLink(i18n.PT, 22, v); !strings.Contains(link, "<b>Senzu</b>") || strings.Contains(link, "superintendente") {
		t.Fatalf("winner link wrong: %s", link)
	}
}
