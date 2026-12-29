-- Base 5 no modo Colocação (Gabriel, 2026-12-29): vencedor 5, último 0.
-- Converte os acumulados existentes pela metade, uma única vez: o ledger
-- de migrations garante que este arquivo roda só na primeira subida, e os
-- jogos convertidos ganham a policy v2. Vitória (legacy) e duelo x1
-- (room_type='duel', placar próprio de vitórias) ficam intocados.
-- Arredondamento meio para cima nos centésimos: (x + 1) / 2.
UPDATE completed_game_players p
SET score_units = (p.score_units + 1) / 2
FROM completed_games g
WHERE g.game_id = p.game_id
  AND g.ranking_system = 'updated'
  AND g.room_type <> 'duel'
  AND g.policy_version = 'completed-placements-v1'
  AND p.score_units IS NOT NULL;

UPDATE completed_games
SET policy_version = 'completed-placements-v2'
WHERE ranking_system = 'updated'
  AND room_type <> 'duel'
  AND policy_version = 'completed-placements-v1';

UPDATE player_group_stats
SET score_units = (score_units + 1) / 2
WHERE ranking_system = 'updated';

UPDATE player_group_monthly_stats
SET score_units = (score_units + 1) / 2
WHERE ranking_system = 'updated';

UPDATE player_individual_stats
SET score_units = (score_units + 1) / 2
WHERE ranking_system = 'updated';
