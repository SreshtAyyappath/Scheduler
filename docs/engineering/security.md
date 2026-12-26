# Threat model

Assets are personal schedules, account sessions, invitation links, API keys and Execute grants. The browser, Scheduler, each external provider and the database are different trust zones. The administrator controls DNS, the reverse proxy, approved provider endpoints, secret storage and database access. A compromised application host can use decrypted keys. Encryption at rest primarily limits a database-only leak.

|Threat|Control in this repository|Residual risk or check|
|---|---|---|
|Foreign account access|Principal from hashed session, owner predicates, composite item keys, optional Account mismatch rejection|TestIsolationAndApproval and TestCredentials exercise guessed object IDs and other people's keys|
|Stolen invitations|Random 32-byte secrets, only digests stored, 24-hour expiry, atomic consume with registration|A leaked unused link is a bearer capability. Send privately|
|Password guessing|Salted PBKDF2-SHA256 with 600,000 iterations, constant-time comparison, 15 login attempts per peer IP per minute|Behind Caddy callers may share a peer bucket. Configure trusted edge limits before wider rollout|
|Session theft and CSRF|Secure in HTTPS mode, HttpOnly, SameSite Strict and host-only cookie. All JSON operations require the exact Origin and X-Scheduler header|A successful same-origin script injection could act through the session|
|Script injection|React text rendering, CSP self-only scripts, frame restrictions, no HTML rendering of task descriptions|Inline styles are allowed for positioned blocks. Review any HTML import feature|
|SQL injection|Parameterized values and static migration SQL. Compose separates migration and runtime roles|The server still has authority over all accounts. There is no row-level security|
|Credential theft|AES-256-GCM with a fresh nonce and authenticated account, service and version. Execute grants also bind the configured origin. Only encrypted JSON persists|Back up master versions separately. See TestKeyVersionAndTamper|
|SSRF and redirects|Execute origin is administrator-controlled. Only loopback HTTP in development. Production requires HTTPS. Redirects refused|Administrator DNS and reverse-proxy setup remain trusted|
|Prompt injection|Context minimization, constrained intent, deterministic checks and explicit approval|A hostile title may still distort a suggestion|
|Resource abuse|64 KiB API bodies, header and server deadlines, planner limits, capped provider output and per-account throttles|Process-local rate limits reset on restart and do not coordinate replicas|
|Log leakage|Allowlisted JSON log attributes and aggregate metric names. No bodies, key identifiers, raw SQL errors or task labels|Also inspect proxy logs and any external collector|

## Incident exercises

For suspected account compromise, invalidate sessions by owner from a privileged database console, revoke Execute access on Execute, replace the OpenAI key at the provider and inspect revision metadata. The MVP has no self-service password reset. Restrict access until the operator has reprovisioned the affected identity. For master-key exposure, rotate the underlying provider secrets too. Re-encryption alone cannot recover confidentiality of leaked material.

For erasure, use a privileged, verified account deletion workflow. The foreign keys cascade from users into calendars, items, sessions, credentials and revisions. This is irreversible on live data. The HTTP API has no administrative delete endpoint. Apply an explicit backup retention policy and reapply erasure decisions after restoring old backups. Never use customer data in fixtures.
