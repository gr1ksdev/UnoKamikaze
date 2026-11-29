-- X1 (head-to-head) duels reuse the normal game engine and the same result
-- pipeline, but their points live in a global per-player duel ledger and never
-- feed the group's monthly ranking.

ALTER TABLE completed_games DROP CONSTRAINT IF EXISTS completed_games_origin_check;
ALTER TABLE completed_games ADD CONSTRAINT completed_games_origin_check CHECK (origin IN ('inline','webapp','x1'));

ALTER TABLE completed_games DROP CONSTRAINT IF EXISTS completed_games_room_type_check;
ALTER TABLE completed_games ADD CONSTRAINT completed_games_room_type_check CHECK (room_type IN ('group','free','duel'));

ALTER TABLE completed_games DROP CONSTRAINT IF EXISTS completed_games_room_chat_check;
ALTER TABLE completed_games ADD CONSTRAINT completed_games_room_chat_check CHECK (
 (room_type='group' AND chat_id IS NOT NULL)
 OR (room_type='free' AND chat_id IS NULL)
 OR (room_type='duel' AND chat_id IS NOT NULL)
);

-- One row per concluded duel. game_id makes a retried commit idempotent.
CREATE TABLE x1_matches (
 game_id text PRIMARY KEY,
 chat_id bigint NOT NULL REFERENCES group_configs(chat_id),
 user_a bigint NOT NULL CHECK (user_a > 0),
 user_b bigint NOT NULL CHECK (user_b > 0 AND user_b <> user_a),
 winner_id bigint NOT NULL CHECK (winner_id > 0),
 finished_at timestamptz NOT NULL
);

-- Global head-to-head totals, independent of the group where each duel happened.
CREATE TABLE x1_duel_stats (
 user_a bigint NOT NULL CHECK (user_a > 0),
 user_b bigint NOT NULL CHECK (user_b > user_a),
 name_a text NOT NULL,
 name_b text NOT NULL,
 wins_a bigint NOT NULL DEFAULT 0 CHECK (wins_a >= 0),
 wins_b bigint NOT NULL DEFAULT 0 CHECK (wins_b >= 0),
 last_finished_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (user_a, user_b)
);

CREATE INDEX x1_duel_stats_lookup ON x1_duel_stats(user_b);
