-- Papéis de aprovação do orquestrador por membro (NAC-158). Conjunto fechado e
-- separado de admin/membro: diz em nome de qual área a pessoa pode decidir um
-- gate. Um membro pode ter mais de um. Só admin atribui.

CREATE TABLE member_approval_roles (
  member_id  INTEGER NOT NULL REFERENCES members(id),
  role       TEXT NOT NULL CHECK (role IN ('negocio', 'produto', 'tecnologia')),
  granted_by INTEGER NOT NULL REFERENCES members(id),
  granted_at TEXT NOT NULL,
  PRIMARY KEY (member_id, role)
);
