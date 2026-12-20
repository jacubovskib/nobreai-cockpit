CREATE TABLE orch_plans (
 card_id INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
 hash TEXT NOT NULL,
 snapshot TEXT NOT NULL,
 PRIMARY KEY(card_id,hash)
);
