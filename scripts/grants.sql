GRANT USAGE ON SCHEMA public TO scheduler_runtime;
GRANT SELECT, INSERT ON users TO scheduler_runtime;
GRANT SELECT, INSERT, DELETE ON invitations, sessions TO scheduler_runtime;
GRANT SELECT, INSERT, UPDATE ON calendars, credentials TO scheduler_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON calendar_items TO scheduler_runtime;
GRANT INSERT ON revisions TO scheduler_runtime;
GRANT SELECT(owner,request_key,fingerprint) ON revisions TO scheduler_runtime;
