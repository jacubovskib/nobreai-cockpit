-- Tipo, épico (parent_id), prioridade, pontos e labels sobem no retrato do
-- time: mudar qualquer um suja a fila. Mesmo corpo de team_sujo_cards (024).
CREATE TRIGGER team_sujo_cards_classe AFTER UPDATE ON cards
WHEN OLD.key <> '' AND (
     OLD.type IS NOT NEW.type OR OLD.parent_id IS NOT NEW.parent_id
  OR OLD.priority IS NOT NEW.priority OR OLD.points IS NOT NEW.points)
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_labels_i AFTER INSERT ON card_labels
BEGIN
  INSERT INTO team_outbox(card_id) SELECT NEW.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = NEW.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER team_sujo_labels_d AFTER DELETE ON card_labels
BEGIN
  INSERT INTO team_outbox(card_id) SELECT OLD.card_id WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = OLD.card_id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;

-- Épico que ganha chave do time: as filhas já enviadas mandaram EpicKey vazio
-- e precisam subir de novo.
CREATE TRIGGER team_sujo_filhas AFTER UPDATE OF team_key ON team_cards
WHEN OLD.team_key = '' AND NEW.team_key <> ''
BEGIN
  INSERT INTO team_outbox(card_id)
    SELECT c.id FROM cards c WHERE c.parent_id = NEW.card_id
      AND EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = c.id)
  ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1;
END;
