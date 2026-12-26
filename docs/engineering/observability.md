# Following one failed request

1. Get X-Request-ID from the response, or use the short prefix appended to most UI errors. `telemetry.go` generates the ID. It does not trust an incoming user-provided log label.
2. Filter the app's JSON logs by request_id. The fields route, status, code and duration_us separate stale revisions from upstream failures. Unknown routes collapse into one label. Use `docker compose logs --no-log-prefix app | jq -R 'fromjson? | select(.code=="stale_revision")'` on the host. Keep collected logs private.
3. Inspect /live for process response and /ready for a two-second schema access probe. /health is a readiness alias. Neither external provider participates in readiness. Restarting a healthy calendar during a provider outage makes the incident worse.
4. Set METRICS_TOKEN to a separate random secret of at least 32 characters to enable /metrics. Otherwise it returns 404. Configure a trusted scraper to send the bearer token over HTTPS. Avoid public scraping and query-string tokens.

The plain text exporter exposes per-process call, error and total duration counters for http, planner, openai and execute, plus reported token counts. HTTP metrics cover API requests. A logical external call includes retries. Derive a rolling mean from the rate of duration_seconds_sum divided by the rate of calls_total. The exporter has no latency quantiles. Database gauges show connections in use and idle. Increasing scheduler_db_wait_seconds_total with twelve connections in use suggests investigating locks before enlarging the pool.

For database incidents inspect metadata only with a privileged account.

```sql
SELECT state, wait_event_type, count(*)
FROM pg_stat_activity WHERE datname=current_database()
GROUP BY state, wait_event_type;

SELECT action, count(*) FROM revisions
WHERE recorded > now() - interval '1 hour'
GROUP BY action ORDER BY count(*) DESC;
```

The request context reaches PostgreSQL deadlines and outbound HTTP. Execute receives X-Request-ID and OpenAI receives X-Client-Request-Id. The sibling does not yet export linked spans. No OpenTelemetry SDK, worker or monitoring cluster is required. Add distributed spans if correlated logs cannot explain cross-service latency. Do not record prompts, tokens or object IDs in span attributes.
