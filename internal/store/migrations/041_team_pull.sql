-- Sincronização de descida (Produto -> Engenharia): identifica perguntas que
-- nasceram no servidor do time para evitar duplicidade e permitir que a
-- resposta local do dev volte para a pergunta certa no servidor.
ALTER TABLE questions ADD COLUMN server_question_id INTEGER;
CREATE UNIQUE INDEX idx_questions_server_id ON questions(server_question_id) WHERE server_question_id IS NOT NULL;
