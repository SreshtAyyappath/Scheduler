package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"scheduler/internal/schedule"
	"strings"
	"sync/atomic"
	"time"
)

type fault struct {
	status        int
	code, message string
}

func fail(status int, code, message string) { panic(fault{status, code, message}) }
func classify(e any) fault {
	switch err := e.(type) {
	case *providerError:
		return err.fault()
	case fault:
		return err
	case problem:
		return fault{400, "invalid_request", string(err)}
	case schedule.Violation:
		return fault{422, "constraint_violation", err.Error()}
	case error:
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return fault{504, "deadline", "Request cancelled or timed out."}
		}
	}
	return fault{500, "internal", "Storage or service error"}
}

type metric struct{ calls, errors, nanos atomic.Uint64 }

func (m *metric) observe(start time.Time, bad bool) {
	m.calls.Add(1)
	m.nanos.Add(uint64(time.Since(start)))
	if bad {
		m.errors.Add(1)
	}
}

var measurements struct {
	http, execute, provider, planner metric
	tokens                           atomic.Uint64
}

type correlation struct{}

func requestID(ctx context.Context) string { id, _ := ctx.Value(correlation{}).(string); return id }

// Logs contain only fixed route names and server-generated identifiers.
func (a *server) api(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	id := token()[:32]
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), correlation{}, id), 75*time.Second)
	defer cancel()
	w.Header().Set("X-Request-ID", id)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	op := strings.TrimPrefix(r.URL.Path, "/api/")
	if op == "chat" && a.log != nil {
		a.log.Info("chat received", "request_id", id)
	}
	if _, exists := operations[op]; !exists {
		op = "unknown"
	}
	defer func() {
		status, code := 200, "ok"
		if err := recover(); err != nil {
			f := classify(err)
			status, code = f.status, f.code
			body := M{"error": f.message, "code": code, "request_id": id}
			if provider, ok := err.(*providerError); ok {
				if provider.details != nil {
					body["provider"] = provider.details
				}
				if provider.transient && provider.retryAfter > 0 {
					w.Header().Set("Retry-After", fmt.Sprint(int64(1+(provider.retryAfter-1)/time.Second)))
				}
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(body)
		}
		measurements.http.observe(start, status >= 400)
		if a.log != nil {
			a.log.Info("request", "route", op, "request_id", id, "status", status, "code", code, "duration_us", time.Since(start).Microseconds())
		}
	}()
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		fail(405, "method", "POST required")
	}
	if op == "unknown" {
		fail(404, "unknown_operation", "Unknown operation")
	}
	if r.Header.Get("Origin") != a.origin || r.Header.Get("X-Scheduler") != "1" {
		fail(403, "origin", "Origin rejected")
	}
	a.handle(w, r.WithContext(ctx))
}
func (a *server) metrics(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("METRICS_TOKEN")
	if len(secret) < 32 || subtle.ConstantTimeCompare([]byte("Bearer "+secret), []byte(r.Header.Get("Authorization"))) != 1 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	w.Header().Set("Cache-Control", "no-store")
	for name, m := range map[string]*metric{"http": &measurements.http, "openai": &measurements.provider, "planner": &measurements.planner, "execute": &measurements.execute} {
		fmt.Fprintf(w, "scheduler_%s_calls_total %d\nscheduler_%s_errors_total %d\nscheduler_%s_duration_seconds_sum %f\n", name, m.calls.Load(), name, m.errors.Load(), name, float64(m.nanos.Load())/1e9)
	}
	fmt.Fprintf(w, "scheduler_ai_tokens_total %d\n", measurements.tokens.Load())
	if a.s.db != nil {
		p := a.s.db.Stats()
		fmt.Fprintf(w, "scheduler_db_in_use %d\nscheduler_db_idle %d\nscheduler_db_wait_total %d\nscheduler_db_wait_seconds_total %f\n", p.InUse, p.Idle, p.WaitCount, p.WaitDuration.Seconds())
	}
}
func (a *server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if a.s.db != nil {
		if _, e := a.s.db.ExecContext(ctx, "SELECT 1 FROM calendar_items LIMIT 0"); e != nil {
			http.Error(w, "unavailable", 503)
			return
		}
	}
	fmt.Fprint(w, "ok")
}
func logger() *slog.Logger { return slog.New(slog.NewJSONHandler(os.Stdout, nil)) }
