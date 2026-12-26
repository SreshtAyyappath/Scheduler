CREATE TABLE IF NOT EXISTS invitations(hash text PRIMARY KEY, expires timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS users(name text PRIMARY KEY, password_hash text NOT NULL, salt text NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(hash text PRIMARY KEY, owner text NOT NULL REFERENCES users ON DELETE CASCADE, expires timestamptz NOT NULL);
CREATE INDEX IF NOT EXISTS session_expiry ON sessions(expires);
-- Single personal calendar aggregate, including recurrence, goals, preferences and draft.
CREATE TABLE IF NOT EXISTS calendars(owner text PRIMARY KEY REFERENCES users ON DELETE CASCADE, version bigint NOT NULL CHECK(version>=0), body jsonb NOT NULL CHECK(jsonb_typeof(body)='object'));
CREATE TABLE IF NOT EXISTS credentials(owner text PRIMARY KEY REFERENCES users ON DELETE CASCADE, encrypted jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS revisions(owner text REFERENCES users ON DELETE CASCADE, version bigint, recorded timestamptz DEFAULT now(), action text NOT NULL, snapshot jsonb NOT NULL, PRIMARY KEY(owner,version));
