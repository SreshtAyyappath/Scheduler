-- Run with v1 writers stopped. The application checks the advisory lock in migrate.
CREATE TABLE calendar_items (
 owner text NOT NULL REFERENCES calendars(owner) ON DELETE CASCADE,
 item_id text NOT NULL CHECK (length(item_id) BETWEEN 1 AND 100),
 ordinal integer NOT NULL CHECK (ordinal > 0),
 payload jsonb NOT NULL,
 kind text GENERATED ALWAYS AS (payload->>'Kind') STORED NOT NULL,
 starts_ms bigint GENERATED ALWAYS AS ((payload->>'Start')::bigint) STORED,
 ends_ms bigint GENERATED ALWAYS AS ((payload->>'End')::bigint) STORED,
 PRIMARY KEY(owner,item_id),
 CHECK ((payload->>'ID') IS NOT DISTINCT FROM item_id),
 CHECK (kind IN ('event','goal','task')),
 CHECK (kind <> 'event' OR (starts_ms IS NOT NULL AND ends_ms IS NOT NULL AND ends_ms>starts_ms)),
 CHECK (length(btrim(payload->>'Title'))>0),
 CHECK ((payload->>'Color')::integer BETWEEN 0 AND 8),
 CHECK ((payload->>'Priority')::integer BETWEEN 1 AND 5)
);
CREATE UNIQUE INDEX one_task_estimate ON calendar_items (owner,(payload->>'Task')) WHERE kind='task';
INSERT INTO calendar_items(owner,item_id,ordinal,payload)
 SELECT owner,v->>'ID',n,v FROM calendars
 CROSS JOIN LATERAL jsonb_array_elements(body#>'{Data,Items}') WITH ORDINALITY AS src(v,n);
UPDATE calendars SET body=body #- '{Data,Items}';
ALTER TABLE calendars ADD CONSTRAINT matching_version CHECK ((body->>'Version')::bigint IS NOT DISTINCT FROM version);
ALTER TABLE credentials ADD CONSTRAINT credential_shape CHECK (jsonb_typeof(encrypted)='object' AND encrypted - 'ai' - 'execute'='{}'::jsonb);
CREATE INDEX sessions_owner ON sessions(owner);
CREATE INDEX invitations_expiry ON invitations(expires);
ALTER TABLE revisions ADD COLUMN request_key text, ADD COLUMN fingerprint text;
CREATE UNIQUE INDEX request_once ON revisions(owner,request_key) WHERE request_key IS NOT NULL;
