-- Empresas passam a ter uma lista ordenada de contas do Claude (a primeira é a principal).
ALTER TABLE companies ADD COLUMN claude_accounts TEXT NOT NULL DEFAULT '[]';
UPDATE companies SET claude_accounts = json_array(claude_account) WHERE claude_account <> '';
