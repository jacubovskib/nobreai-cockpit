-- Arquivar é reversível e local: a coluna do card não muda. archived_via guarda
-- o id do épico que levou a filha junto (NULL: arquivada sozinha). Nenhuma das
-- duas sobe para o servidor do time, então os gatilhos da fila não as olham.
ALTER TABLE cards ADD COLUMN archived_at TEXT;
ALTER TABLE cards ADD COLUMN archived_via INTEGER;
