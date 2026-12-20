CREATE TABLE personas (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 role TEXT NOT NULL CHECK(role IN ('lead','arch','engineer','qa')),
 archived INTEGER NOT NULL DEFAULT 0,
 UNIQUE(project_id,role,id)
);
CREATE TABLE persona_versions (
 persona_id INTEGER NOT NULL REFERENCES personas(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL CHECK(revision>0),
 profile TEXT NOT NULL,
 PRIMARY KEY(persona_id,revision)
);
CREATE TABLE project_personas (
 project_id INTEGER NOT NULL,
 role TEXT NOT NULL,
 persona_id INTEGER NOT NULL,
 revision INTEGER NOT NULL,
 PRIMARY KEY(project_id,role),
 FOREIGN KEY(project_id,role,persona_id) REFERENCES personas(project_id,role,id) ON DELETE CASCADE,
 FOREIGN KEY(persona_id,revision) REFERENCES persona_versions(persona_id,revision) ON DELETE CASCADE
);
CREATE TABLE orch_requests (
 project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 request_key TEXT NOT NULL,
 digest BLOB NOT NULL,
 result TEXT NOT NULL,
 PRIMARY KEY(project_id,request_key)
);
