package postgres

import (
	"context"

	"github.com/gr1ksdev/UnoKamikaze/internal/x1"
	"github.com/jackc/pgx/v5"
)

var _ x1.Repository = (*Store)(nil)

func (s *Store) ListOpponents(ctx context.Context, userID int64) ([]x1.Opponent, error) {
	if userID <= 0 {
		return nil, operationError(ctx, "invalid x1 user")
	}
	const query = `
SELECT CASE WHEN user_a=$1 THEN user_b ELSE user_a END AS opponent_id,
       CASE WHEN user_a=$1 THEN name_b ELSE name_a END AS opponent_name,
       CASE WHEN user_a=$1 THEN wins_a ELSE wins_b END AS wins,
       CASE WHEN user_a=$1 THEN wins_b ELSE wins_a END AS losses
FROM x1_duel_stats WHERE user_a=$1 OR user_b=$1
ORDER BY wins DESC, opponent_id ASC`
	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, operationError(ctx, "read x1 history")
	}
	defer rows.Close()
	result := make([]x1.Opponent, 0)
	for rows.Next() {
		var o x1.Opponent
		if err := rows.Scan(&o.UserID, &o.Name, &o.Wins, &o.Losses); err != nil {
			return nil, operationError(ctx, "scan x1 history")
		}
		result = append(result, o)
	}
	if err := rows.Err(); err != nil {
		return nil, operationError(ctx, "read x1 history rows")
	}
	return result, nil
}

func (s *Store) GetPair(ctx context.Context, userA, userB int64) (x1.Pair, error) {
	if userA <= 0 || userB <= 0 || userA == userB {
		return x1.Pair{}, operationError(ctx, "invalid x1 pair")
	}
	a, b := userA, userB
	if a > b {
		a, b = b, a
	}
	var pair x1.Pair
	err := s.pool.QueryRow(ctx, `SELECT name_a,name_b,wins_a,wins_b FROM x1_duel_stats WHERE user_a=$1 AND user_b=$2`, a, b).
		Scan(&pair.NameA, &pair.NameB, &pair.WinsA, &pair.WinsB)
	if err != nil {
		if errorsIsNoRows(err) {
			return x1.Pair{}, nil
		}
		return x1.Pair{}, operationError(ctx, "read x1 pair")
	}
	return pair, nil
}

func errorsIsNoRows(err error) bool { return err == pgx.ErrNoRows }
