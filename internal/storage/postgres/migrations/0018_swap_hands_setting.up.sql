-- Carta 🔀 Trocar cartas ligável/desligável: o padrão global vive em
-- global_settings (ligado, preservando o comportamento atual) e cada grupo
-- pode herdar do global ou fugir dele ('on'/'off').
ALTER TABLE group_configs
 ADD COLUMN swap_hands text NOT NULL DEFAULT 'inherit'
 CHECK (swap_hands IN ('inherit', 'on', 'off'));

CREATE TABLE global_settings (
 id boolean PRIMARY KEY DEFAULT true CHECK (id),
 swap_hands_enabled boolean NOT NULL DEFAULT true,
 updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO global_settings(id, swap_hands_enabled) VALUES (true, true)
 ON CONFLICT(id) DO NOTHING;
