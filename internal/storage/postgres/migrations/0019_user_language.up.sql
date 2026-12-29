-- Idioma escolhido pelo usuário no botão Idioma do /start privado.
-- Sem linha aqui, vale a detecção pelo language_code do Telegram,
-- com inglês como padrão. Mensagens de grupo não usam esta tabela.
CREATE TABLE user_preferences (
 user_id bigint PRIMARY KEY CHECK(user_id>0),
 language text NOT NULL CHECK(language IN ('en','pt','es','ru')),
 updated_at timestamptz NOT NULL DEFAULT now()
);
