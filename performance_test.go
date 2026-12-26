package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"scheduler/internal/schedule"
	"strconv"
	"strings"
	"testing"
	"time"
)

func workload(n int) Data {
	d := initial("Asia/Kolkata").Data
	start := time.Date(2032, 2, 28, 9, 0, 0, 0, schedule.Location(d.Prefs.Zone))
	for i := 0; i < n; i++ {
		x := schedule.NewItem(token(), "Review", d.Prefs, 30)
		x.Flexible = false
		x.Start = start.Add(-24 * time.Hour * time.Duration(i)).UnixMilli()
		x.End = x.Start + 30*60000
		d.Items = append(d.Items, x)
	}
	for i := 0; i < 4; i++ {
		x := schedule.NewItem(token(), "Study", d.Prefs, 45)
		x.Kind = "goal"
		x.Repeat = "daily"
		x.Split = true
		d.Items = append(d.Items, x)
	}
	return d
}
func BenchmarkPlan(b *testing.B) {
	for _, n := range []int{30, 2000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			d := workload(n)
			b.ReportAllocs()
			for b.Loop() {
				schedule.Plan(context.Background(), d, nil, Intent{Days: 7}, "2032-02-28", 1)
			}
		})
	}
}
func BenchmarkRecurrence(b *testing.B) {
	x := workload(1).Items[0]
	x.Repeat = "daily"
	b.ReportAllocs()
	for b.Loop() {
		schedule.Occurrences(x, x.Start, x.Start+366*86400000)
	}
}
func BenchmarkCalendarDecode(b *testing.B) {
	src := bytesOf(workload(2000))
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		var data Data
		check(json.Unmarshal(src, &data))
	}
}
func BenchmarkConcurrentRead(b *testing.B) {
	a := &server{s: openStore(b.TempDir() + "/bench"), origin: site}
	a.s.Users["fixture"] = &account{Cal: Calendar{Data: workload(100)}, Keys: map[string]string{}}
	a.s.Sessions[hash("example")] = session{"fixture", time.Now().Add(time.Hour)}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			r := httptest.NewRequest("POST", "/api/read", strings.NewReader("{}"))
			r.Header.Set("Origin", site)
			r.Header.Set("X-Scheduler", "1")
			r.AddCookie(&http.Cookie{Name: "scheduler", Value: "example"})
			w := httptest.NewRecorder()
			a.api(w, r)
			if w.Code != 200 {
				b.Error("read")
			}
		}
	})
}

func BenchmarkExecuteSync(b *testing.B) {
	b.Setenv("EXECUTE_ORIGIN", "https://execute.test")
	tasks := make([]Task, 500)
	for i := range tasks {
		tasks[i] = Task{ID: strconv.Itoa(i + 1), Title: "Pending task", Updated: "2032-01-01T00:00:00Z"}
	}
	raw := string(bytesOf(tasks))
	a := &server{client: &http.Client{Transport: transport(func(*http.Request) *http.Response {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}
	})}}
	b.ReportAllocs()
	for b.Loop() {
		a.execute(b.Context(), "fixture", "", "")
	}
}

func BenchmarkPostgresRead(b *testing.B) {
	if os.Getenv("SCHEDULER_TEST_URL") == "" {
		b.Skip("requires disposable database")
	}
	db := testDatabase(b)
	defer db.db.Close()
	owner := token()
	db.login(b.Context(), owner, token(), db.invite(), "UTC")
	c, k := db.load(b.Context(), owner)
	c.Data = workload(2000)
	if !db.save(b.Context(), owner, "put", &c, k, receipt{}) {
		b.Fatal("seed")
	}
	b.ReportAllocs()
	for b.Loop() {
		db.load(b.Context(), owner)
	}
}

// Repeat the same request against an isolated store. Only the provider
// transport is synthetic. Reset revision history outside the timed section.
func BenchmarkChatTurn(b *testing.B) {
	b.Setenv("MASTER_KEY_1", token())
	b.Setenv("KEY_VERSION", "1")
	a := &server{s: openStore(b.TempDir() + "/calendar"), origin: site}
	now := time.Date(2026, 12, 25, 23, 14, 37, 0, time.UTC)
	a.chatClock = func() time.Time { return now }
	c := initial("UTC")
	x := schedule.NewItem("workout", "Exercise", c.Data.Prefs, 120)
	x.Start = schedule.At(now, "17:00")
	x.End = schedule.At(now, "19:00")
	c.Data.Items = []Item{x}
	a.s.Sessions[hash("session")] = session{"tester", time.Now().Add(time.Hour)}
	keys := map[string]string{"ai": seal("tester", "ai", token())}
	calls := 0
	size := 0
	mock(a, func(r *http.Request) *http.Response {
		size += int(r.ContentLength)
		calls++
		return nightResponse(schedule.Day(now), x.ID, "Z")
	})
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		a.s.Users["tester"] = &account{Cal: c, Keys: keys}
		a.hits = map[string]int{}
		b.StartTimer()
		w := callAccept(a, "session", "chat", Request{Version: 0, Day: schedule.Day(now), Prompt: nightRequest}, "text/event-stream")
		if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "event: calendar.updated") {
			b.Fatal(w.Code)
		}
	}
	b.ReportMetric(float64(size)/float64(b.N), "payload-B/op")
	b.ReportMetric(float64(calls)/float64(b.N), "calls/op")
}
