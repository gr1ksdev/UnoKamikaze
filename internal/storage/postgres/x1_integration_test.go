//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
)

func sampleDuelResult(id string, winner, loser int64) ranking.Result {
	now := time.Now().UTC().Truncate(time.Microsecond)
	first, _ := ranking.Score(groups.Updated, 2, 1)
	second, _ := ranking.Score(groups.Updated, 2, 2)
	return ranking.Result{
		GameID: id, ChatID: 42, RoomType: ranking.RoomDuel, Origin: "x1",
		GameMode: ranking.GameModeHouse, RankingSystem: groups.Updated,
		ConfigRevision: 1, StartedAt: now.Add(-time.Minute), FinishedAt: now,
		FinalRevision: 12, FinishReason: "completed", PolicyVersion: ranking.PlacementPolicyV1,
		Players: []ranking.Player{
			{UserID: winner, DisplayName: "Ana", Position: 1, FinalStatus: "went_out", WentOut: true, Score: first},
			{UserID: loser, DisplayName: "Bia", Position: 2, FinalStatus: "playing", WentOut: false, Score: second},
		},
	}
}

func TestX1DuelIsIdempotentGlobalAndOutsideMonthlyRanking(t *testing.T) {
	s := prepareRanking(t, groups.Updated)
	ctx := t.Context()

	first := sampleDuelResult("duel-1", 1, 2)
	commit, err := s.RecordCompletedGame(ctx, first)
	if err != nil || !commit.Scored {
		t.Fatalf("first duel: %+v %v", commit, err)
	}
	commit, err = s.RecordCompletedGame(ctx, first)
	if err != nil || !commit.AlreadyPersisted {
		t.Fatalf("duel retry: %+v %v", commit, err)
	}
	second := sampleDuelResult("duel-2", 2, 1)
	if _, err := s.RecordCompletedGame(ctx, second); err != nil {
		t.Fatal(err)
	}

	opponents, err := s.ListOpponents(ctx, 1)
	if err != nil || len(opponents) != 1 {
		t.Fatalf("opponents = %+v, err = %v", opponents, err)
	}
	if opponents[0].UserID != 2 || opponents[0].Wins != 1 || opponents[0].Losses != 1 {
		t.Fatalf("wrong global tally: %+v", opponents[0])
	}
	pair, err := s.GetPair(ctx, 1, 2)
	if err != nil || pair.WinsA != 1 || pair.WinsB != 1 {
		t.Fatalf("wrong head-to-head: %+v, err = %v", pair, err)
	}
	var monthly int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM player_group_monthly_stats WHERE chat_id=42`).Scan(&monthly); err != nil {
		t.Fatal(err)
	}
	if monthly != 0 {
		t.Fatalf("duel contaminated monthly ranking: %d rows", monthly)
	}
	var completed int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM completed_games WHERE room_type='duel'`).Scan(&completed); err != nil {
		t.Fatal(err)
	}
	if completed != 2 {
		t.Fatalf("completed duels = %d, want 2", completed)
	}
}
