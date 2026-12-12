package game

import (
	"slices"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

type ChatID int64

type PublicPlayer struct {
	Name      string
	ID        uno.PlayerID
	Status    uno.PlayerStatus
	CardCount int
	Active    bool
}

type CloseReason string

const (
	Completed CloseReason = "completed"
	Departure CloseReason = "departure"
	Cancelled CloseReason = "cancelled"
)

// PublicGameView has no hands, draw pile or full inventory. OwnerID is metadata,
// not a participant; Players contains only users explicitly registered via Join.
type ConfirmedEvent struct {
	ID       string
	Revision uint64
	Event    uno.Event
}

type PublicGameView struct {
	Events          []ConfirmedEvent
	Kind            GameKind
	TurnStarted     time.Time
	GroupConfig     groups.Snapshot
	GameID          uno.GameID
	ChatID          ChatID
	ChatName        string
	CreatorID       uno.PlayerID
	OwnerID         uno.PlayerID
	Locked          bool
	Revision        uint64
	Phase           uno.Phase
	Rules           uno.Rules
	CurrentTurn     uno.PlayerID
	Direction       int
	ActiveColor     uno.Color
	TopCard         *uno.Card
	PlayerChooserID uno.PlayerID
	ColorChooserID  uno.PlayerID
	BlockTargetID   uno.PlayerID
	BlockTurnID     uno.PlayerID
	BlockColor      uno.Color
	SwapPending     bool
	// DrawCounter is the total penalty currently owed. While a stacked
	// WildDrawFour waits for its colour choice it already includes that
	// card's pending draw (see publicView); the engine counter reaches the
	// same total only when the colour is resolved.
	DrawCounter  int
	Players      []PublicPlayer
	Order        []uno.PlayerID
	Placements   []uno.Placement
	Closed       bool
	CloseReason  CloseReason
	CanCallBluff bool
}

type CardView struct {
	Card     uno.Card
	Playable bool
}

type PlayerGameView struct {
	Public      PublicGameView
	PlayerID    uno.PlayerID
	Hand        []CardView
	DrawnCardID uno.CardID
}

// GameSummary is an index projection published atomically with membership.
type GameSummary struct {
	GameID    uno.GameID
	ChatID    ChatID
	ChatName  string
	CreatorID uno.PlayerID
	OwnerID   uno.PlayerID
	Locked    bool
	Revision  uint64
	Phase     uno.Phase
}

func (v PublicGameView) clone() PublicGameView {
	v.Events = slices.Clone(v.Events)
	v.Players = slices.Clone(v.Players)
	v.Order = slices.Clone(v.Order)
	v.Placements = slices.Clone(v.Placements)
	if v.TopCard != nil {
		card := *v.TopCard
		v.TopCard = &card
	}
	return v
}

func (v PublicGameView) summary() GameSummary {
	return GameSummary{GameID: v.GameID, ChatID: v.ChatID, ChatName: v.ChatName, CreatorID: v.CreatorID, OwnerID: v.OwnerID, Locked: v.Locked, Revision: v.Revision, Phase: v.Phase}
}

func publicView(entry *managedGame, state uno.State) PublicGameView {
	// A played WildDrawFour does not enter the engine counter until its
	// colour is chosen (resolveChoice is where stacking is applied), so a
	// stacked +4 would otherwise keep showing the previous counter (e.g. 2
	// instead of 6) for the whole ChoosingColor window. Mirror that
	// deferred addition here, but only under rules that resolve the pending
	// draw into the counter; non-stacking rules pay it immediately instead.
	// Deriving it from Pending keeps the cancellation on leave automatic:
	// once the choice is cancelled, the pending draw is gone again.
	drawCounter := state.DrawCounter
	if pending := state.Pending; pending != nil && pending.DrawCount > 0 &&
		(state.Rules.StackWildDrawFour || state.Rules.StackWildDrawFourOnTwo || state.Rules.StackDrawTwoOnWildFour) {
		drawCounter += pending.DrawCount
	}
	v := PublicGameView{Events: slices.Clone(entry.events), Kind: entry.kind, TurnStarted: entry.turnStarted, GroupConfig: entry.groupConfig,
		GameID: state.ID, ChatID: entry.chatID, ChatName: entry.chatName,
		CreatorID: entry.creatorID, OwnerID: entry.ownerID, Locked: entry.locked, Revision: state.Revision,
		Phase: state.Phase, Rules: state.Rules, CurrentTurn: state.CurrentPlayerID,
		Direction: state.Direction, ActiveColor: state.ActiveColor,
		DrawCounter: drawCounter,
		Order:       slices.Clone(state.Order), Placements: slices.Clone(state.Placements),
		Closed: state.Phase == uno.Finished, CloseReason: CloseReason(state.FinishReason),
		Players: make([]PublicPlayer, 0, len(state.Players)),
	}
	for _, p := range state.Players {
		v.Players = append(v.Players, PublicPlayer{Name: entry.participants[p.ID].DisplayName, ID: p.ID, Status: p.Status, CardCount: len(p.Hand), Active: !v.Closed && p.Status == uno.Playing})
	}
	if len(state.DiscardPile) > 0 {
		top := state.DiscardPile[len(state.DiscardPile)-1]
		for _, c := range state.Cards {
			if c.ID == top {
				card := c
				v.TopCard = &card
				break
			}
		}
	}
	if state.Phase == uno.ChoosingPlayer {
		v.PlayerChooserID = state.CurrentPlayerID
	}
	if state.Pending != nil {
		v.ColorChooserID = state.Pending.Actor
		v.SwapPending = state.Pending.SwapHands && state.Pending.SwapTarget != 0
		if state.Phase == uno.BlockingSwap {
			v.BlockTargetID = state.Pending.SwapTarget
			v.BlockTurnID = state.Pending.Target
			v.BlockColor = state.Pending.ChosenColor
		}
	}
	if state.PendingBluff != nil && state.DrawFourChallengeable && state.CurrentPlayerID == state.PendingBluff.Target && state.DrawCounter > 0 {
		v.CanCallBluff = true
	}
	return v
}

// Called only with entry.mu held, so snapshot and CanPlay describe one revision.
func playerView(entry *managedGame, state uno.State, id uno.PlayerID) (PlayerGameView, error) {
	var player *uno.Player
	for i := range state.Players {
		if state.Players[i].ID == id {
			player = &state.Players[i]
			break
		}
	}
	if player == nil || player.Status != uno.Playing {
		return PlayerGameView{}, ErrNotParticipant
	}
	// Hand views never expose another participant's cards, not even during a
	// pending swap. The target decides with its own hand only.
	handOwner := player
	v := PlayerGameView{Public: publicView(entry, state), PlayerID: id, Hand: make([]CardView, 0, len(handOwner.Hand))}
	catalog := make(map[uno.CardID]uno.Card, len(state.Cards))
	for _, c := range state.Cards {
		catalog[c.ID] = c
	}
	for _, cardID := range handOwner.Hand {
		v.Hand = append(v.Hand, CardView{Card: catalog[cardID], Playable: entry.engine.CanPlay(handOwner.ID, cardID) == nil})
	}
	if state.CurrentPlayerID == id {
		v.DrawnCardID = state.DrawnCardID
	}
	return v, nil
}
