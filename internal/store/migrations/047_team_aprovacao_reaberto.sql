-- Fecha dois achados da sincronização com o servidor do time (NAC-89).

-- Último movimento do servidor (aprovar ou devolver) que este Cockpit já
-- aplicou no card: é o server_move_id que desceu. Sobe no retrato como
-- confirmação; enquanto o servidor não a recebe, a coluna local não vale lá.
ALTER TABLE team_cards ADD COLUMN server_move_seen INTEGER NOT NULL DEFAULT 0;

-- Card que estava concluído quando o projeto foi ligado fica fora da
-- sincronização (LinkTeamProject só leva os abertos). Reaberto, é trabalho
-- ativo: entra como um card novo em projeto ligado (team_card_novo), tenha a
-- ligação subido os cards existentes ou não. Mudar de coluna entre abertas não
-- conta: card aberto deixado de fora na ligação segue de fora.
CREATE TRIGGER team_card_reaberto AFTER UPDATE OF col ON cards
WHEN OLD.col = 'concluido' AND NEW.col <> 'concluido' AND NEW.archived_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM team_cards WHERE card_id = NEW.id)
 AND EXISTS (SELECT 1 FROM projects p JOIN team_links l ON l.project_id = p.id OR l.project_id = p.parent_id WHERE p.id = NEW.project_id)
BEGIN
  INSERT OR IGNORE INTO team_cards(card_id, title_at, goal_at, done_when_at)
    VALUES (NEW.id, NEW.updated_at, NEW.updated_at, NEW.updated_at);
  INSERT OR IGNORE INTO team_outbox(card_id) VALUES (NEW.id);
END;
