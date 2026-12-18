-- Rebrand the default company name. Only replaces the original placeholder, so a name an administrator has
-- already set in Settings is never overwritten.
UPDATE system_settings SET value = '"Jaybus"'::jsonb, updated_at = now()
WHERE key = 'company_name' AND value = '"Your Company Ltd"'::jsonb;
