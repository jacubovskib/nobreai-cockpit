-- Sincronização de subida: dispositivos (nobred) e retrato dos cards.
-- Só o hash SHA-256 dos tokens fica no banco.

CREATE TABLE devices (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  member_id    INTEGER NOT NULL REFERENCES members(id),
  name         TEXT NOT NULL,
  token_hash   TEXT NOT NULL UNIQUE,
  created_at   TEXT NOT NULL,
  last_seen_at TEXT,
  revoked_at   TEXT
);
CREATE INDEX idx_devices_member ON devices(member_id);

-- Códigos de login de dispositivo: o nobred guarda o device_code (aqui só o
-- hash) e mostra o user_code; um membro aprova pela web. Uso único.
CREATE TABLE device_codes (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  device_code_hash TEXT NOT NULL UNIQUE,
  user_code        TEXT NOT NULL UNIQUE,
  name             TEXT NOT NULL,
  created_at       TEXT NOT NULL,
  expires_at       TEXT NOT NULL,
  member_id        INTEGER REFERENCES members(id),
  approved_at      TEXT,
  consumed_at      TEXT
);

-- Cards que vieram de um dispositivo: dono, id local e marcas da sincronização.
-- server_move_from guarda a coluna de onde o servidor moveu o card (aprovar,
-- devolver); enquanto o retrato ainda traz essa coluna, o servidor mantém a dele.
ALTER TABLE cards ADD COLUMN owner_device_id INTEGER REFERENCES devices(id);
ALTER TABLE cards ADD COLUMN local_card_id INTEGER;
ALTER TABLE cards ADD COLUMN live INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cards ADD COLUMN synced_at TEXT;
ALTER TABLE cards ADD COLUMN sync_stopped_at TEXT;
ALTER TABLE cards ADD COLUMN server_move_from TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX idx_cards_device_local ON cards(owner_device_id, local_card_id)
  WHERE owner_device_id IS NOT NULL;

-- Perguntas que vieram de um dispositivo (id local para não duplicar).
ALTER TABLE questions ADD COLUMN device_id INTEGER REFERENCES devices(id);
ALTER TABLE questions ADD COLUMN local_id INTEGER;
CREATE UNIQUE INDEX idx_questions_device_local ON questions(device_id, local_id)
  WHERE device_id IS NOT NULL;
