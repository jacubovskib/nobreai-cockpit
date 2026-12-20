-- Todos os valores monetários são milionésimos de dólar.
CREATE TABLE orch_runs (
 id INTEGER PRIMARY KEY,
 card_id INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
 active INTEGER NOT NULL DEFAULT 1,
 budget INTEGER NOT NULL CHECK(budget>0)
);
CREATE UNIQUE INDEX orch_active ON orch_runs(card_id) WHERE active=1;
CREATE TABLE orch_steps (
 id INTEGER PRIMARY KEY,
 run_id INTEGER NOT NULL REFERENCES orch_runs(id) ON DELETE CASCADE,
 name TEXT NOT NULL,
 UNIQUE(run_id,name)
);
CREATE TABLE orch_attempts (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 step_id INTEGER NOT NULL REFERENCES orch_steps(id) ON DELETE CASCADE,
 attempt INTEGER NOT NULL,
 UNIQUE(step_id,attempt)
);
CREATE TABLE orch_reservations (
 attempt_id INTEGER PRIMARY KEY REFERENCES orch_attempts(id) ON DELETE CASCADE,
 remaining INTEGER NOT NULL CHECK(remaining>=0),
 settled INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE orch_cost_events (
 attempt_id INTEGER NOT NULL REFERENCES orch_attempts(id) ON DELETE CASCADE,
 source TEXT NOT NULL,
 origin_id TEXT NOT NULL,
 delta INTEGER NOT NULL CHECK(delta>=0),
 cumulative INTEGER NOT NULL,
 final INTEGER NOT NULL,
 PRIMARY KEY(attempt_id,source,origin_id)
);
CREATE TABLE orch_events (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 attempt_id INTEGER NOT NULL REFERENCES orch_attempts(id) ON DELETE CASCADE,
 kind TEXT NOT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE orch_spans (
 trace_id TEXT NOT NULL,
 span_id TEXT NOT NULL,
 parent TEXT NOT NULL,
 name TEXT NOT NULL,
 start_ns INTEGER NOT NULL,
 end_ns INTEGER NOT NULL,
 PRIMARY KEY(trace_id,span_id)
);
