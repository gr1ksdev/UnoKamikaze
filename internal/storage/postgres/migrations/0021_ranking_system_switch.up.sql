-- Troca de sistema de ranking com confirmação (Gabriel, 2026-12-31):
-- os acumulados de Colocação e Vitória passam a coexistir no mesmo grupo.
-- Trocar o sistema não apaga nada: os pontos do sistema anterior ficam
-- guardados e voltam a valer se o grupo trocar de volta. Para isso a
-- chave primária dos acumulados inclui o sistema de ranking.
ALTER TABLE player_group_stats
  DROP CONSTRAINT player_group_stats_pkey,
  ADD PRIMARY KEY (chat_id, user_id, ranking_system);

ALTER TABLE player_group_monthly_stats
  DROP CONSTRAINT player_group_monthly_stats_pkey,
  ADD PRIMARY KEY (chat_id, user_id, month_start, ranking_system);
