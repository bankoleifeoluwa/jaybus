ALTER TABLE clients
    ADD COLUMN contact_name  text NOT NULL DEFAULT '',
    ADD COLUMN contact_email text NOT NULL DEFAULT '',
    ADD COLUMN contact_phone text NOT NULL DEFAULT '';

-- Only the primary contact can be represented in the old single-contact columns.
UPDATE clients c SET contact_name = k.name, contact_email = k.email, contact_phone = k.phone
FROM client_contacts k WHERE k.client_id = c.id AND k.is_primary;

DROP TABLE client_contacts;
