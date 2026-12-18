-- A client may have no contact person, one, or several. The first (position 0) is the primary contact.
CREATE TABLE client_contacts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    name        text NOT NULL,
    role        text NOT NULL DEFAULT '',
    email       text NOT NULL DEFAULT '',
    phone       text NOT NULL DEFAULT '',
    is_primary  boolean NOT NULL DEFAULT false,
    position    int NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_contacts_client_idx ON client_contacts (client_id, position);
CREATE UNIQUE INDEX client_contacts_primary_uq ON client_contacts (client_id) WHERE is_primary;

-- Preserve existing single-contact data as each client's primary contact.
INSERT INTO client_contacts (client_id, name, email, phone, is_primary, position)
SELECT id, COALESCE(NULLIF(contact_name, ''), NULLIF(contact_email, ''), contact_phone), contact_email, contact_phone, true, 0
FROM clients
WHERE contact_name <> '' OR contact_email <> '' OR contact_phone <> '';

ALTER TABLE clients DROP COLUMN contact_name, DROP COLUMN contact_email, DROP COLUMN contact_phone;
