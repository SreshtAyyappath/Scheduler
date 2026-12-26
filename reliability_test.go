package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"scheduler/internal/schedule"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeRequest(a *server, session, key string, item Item) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/put", bytes.NewReader(bytesOf(M{"Version": 0, "Item": item})))
	r.Header.Set("Origin", site)
	r.Header.Set("X-Scheduler", "1")
	r.Header.Set("Idempotency-Key", key)
	r.AddCookie(&http.Cookie{Name: "scheduler", Value: session})
	w := httptest.NewRecorder()
	a.api(w, r)
	return w
}
func goalFixture(id string) Item {
	x := schedule.NewItem(id, "Review", initial("UTC").Data.Prefs, 30)
	x.Kind = "goal"
	x.Repeat = "daily"
	return x
}
func concurrentWrites(t *testing.T, a *server, session string, replay bool) {
	const n = 16
	out := make(chan int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			<-start
			key, id := "request_0123456789", "one"
			if !replay {
				key = token()
				id = token()
			}
			out <- writeRequest(a, session, key, goalFixture(id)).Code
		})
	}
	close(start)
	wg.Wait()
	close(out)
	wins := 0
	for code := range out {
		if code == 200 {
			wins++
		} else if code != 409 {
			t.Fatalf("unexpected %d", code)
		}
	}
	if replay && wins != n || !replay && wins != 1 {
		t.Fatalf("wins %d replay %v", wins, replay)
	}
	c, _ := a.s.load(t.Context(), a.s.owner(t.Context(), session, false))
	if c.Version != 1 || len(c.Data.Items) != 1 {
		t.Fatal("lost or duplicate write")
	}
}
func TestConcurrentReplayAndIsolation(t *testing.T) {
	a := fixture(t)
	u := signup(t, a, "alice")
	v := signup(t, a, "bob")
	concurrentWrites(t, a, u, true)
	if writeRequest(a, u, "request_0123456789", goalFixture("different")).Code != 409 {
		t.Fatal("key reused for different body")
	}
	if writeRequest(a, v, "request_0123456789", goalFixture("bob")).Code != 200 {
		t.Fatal("cross-account key collision")
	}
	concurrentWrites(t, a, signup(t, a, "carol"), false)
}
func TestFailedCommitAndCancellation(t *testing.T) {
	a := fixture(t)
	session := signup(t, a, "owner")
	saved := a.s.File
	a.s.File = t.TempDir() + "/missing/invalid"
	if writeRequest(a, session, "", goalFixture("failed")).Code != 500 {
		t.Fatal("write should fail")
	}
	a.s.File = saved
	c, k := a.s.load(t.Context(), "owner")
	if c.Version != 0 || len(c.Data.Items) != 0 {
		t.Fatal("failure leaked into live state")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	rejects(t, func() { a.s.save(cancelled, "owner", "undo", &c, k, receipt{}) })
	if writeRequest(a, session, "", goalFixture("retry")).Code != 200 {
		t.Fatal("failed retry")
	}
}

type failingTransport func(*http.Request) (*http.Response, error)

func (f failingTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRemoteAmbiguity(t *testing.T) {
	a := fixture(t)
	t.Setenv("EXECUTE_ORIGIN", "https://example.test")
	var writes, reads int
	a.client = &http.Client{Transport: failingTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Request-ID") != "test" {
			t.Fatal("request correlation")
		}
		if r.Method == "PATCH" {
			writes++
			return nil, io.ErrUnexpectedEOF
		}
		reads++
		if reads == 1 {
			return response(503, false), nil
		}
		return response(200, []Task{{ID: "1", Title: "Done", Completed: "2027-01-01T00:00:00Z"}}), nil
	})}
	ctx := context.WithValue(t.Context(), correlation{}, "test")
	tasks := a.execute(ctx, "fixture", "1", "stamp")
	if writes != 1 || reads != 2 || tasks[0].Completed == "" {
		t.Fatal("ambiguous write replayed")
	}
}
func TestSafeDiagnostics(t *testing.T) {
	a := fixture(t)
	var log bytes.Buffer
	a.log = slog.New(slog.NewJSONHandler(&log, nil))
	secret := token()
	w := call(a, "", "login", Request{Username: secret, Password: secret})
	if w.Header().Get("X-Request-ID") == "" || strings.Contains(log.String()+w.Body.String(), secret) {
		t.Fatal("unsafe telemetry")
	}
	r := httptest.NewRequest("POST", "/api/put", strings.NewReader(strings.Repeat("a", 65537)))
	r.Header.Set("Origin", site)
	r.Header.Set("X-Scheduler", "1")
	w = httptest.NewRecorder()
	a.api(w, r)
	if w.Code != 413 || !strings.Contains(w.Body.String(), "request_size") {
		t.Fatal(w.Code)
	}
	t.Setenv("METRICS_TOKEN", "")
	w = httptest.NewRecorder()
	a.metrics(w, r)
	if w.Code != 404 {
		t.Fatal("metrics exposed")
	}
	t.Setenv("METRICS_TOKEN", secret)
	r.Header.Set("Authorization", "Bearer "+secret)
	w = httptest.NewRecorder()
	a.metrics(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "scheduler_http") || strings.Contains(w.Body.String(), secret) {
		t.Fatal("metrics")
	}
}
func TestProviderTimeout(t *testing.T) {
	a := fixture(t)
	a.client = &http.Client{Transport: failingTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, errors.New("unavailable")
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	rejects(t, func() {
		OpenAI{Key: "fixture", Model: "mock", http: a.client}.Interpret(ctx, "Plan today", initial("UTC").Data, nil)
	})
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("missing cancellation")
	}
}
func TestGrantBoundToOrigin(t *testing.T) {
	fixture(t)
	t.Setenv("EXECUTE_ORIGIN", "https://first.test")
	encrypted := seal("one", "execute", token())
	t.Setenv("EXECUTE_ORIGIN", "https://second.test")
	rejects(t, func() { reveal("one", "execute", encrypted) })
}
