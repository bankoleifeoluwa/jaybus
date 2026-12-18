UPDATE system_settings SET value = '"Your Company Ltd"'::jsonb, updated_at = now()
WHERE key = 'company_name' AND value = '"Jaybus"'::jsonb;
