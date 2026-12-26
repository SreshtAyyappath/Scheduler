package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"scheduler/internal/schedule"
	"strings"
	"testing"
	"time"
)

const site = "https://scheduler.test"

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func mock(a *server, f transport)                                     { a.client = &http.Client{Transport: f} }
func response(status int, data any) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(bytesOf(data))), Header: http.Header{}}
}
func call(a *server, ck, op string, b any) *httptest.ResponseRecorder {
	return callAccept(a, ck, op, b, "application/json")
}
func callAccept(a *server, ck, op string, b any, accept string) *httptest.ResponseRecorder {
	if q, ok := b.(Request); ok {
		var fields M
		check(json.Unmarshal(bytesOf(q), &fields))
		body := M{"Account": q.Account}
		for _, field := range operations[op] {
			body[field] = fields[field]
		}
		b = body
	}
	r := httptest.NewRequest("POST", site+"/api/"+op, bytes.NewReader(bytesOf(b)))
	r.Header.Set("Accept", accept)
	r.Header.Set("Origin", site)
	r.Header.Set("X-Scheduler", "1")
	r.AddCookie(&http.Cookie{Name: "scheduler", Value: ck})
	w := httptest.NewRecorder()
	a.api(w, r)
	return w
}
func fixture(t *testing.T) *server {
	t.Setenv("MASTER_KEY_1", token())
	t.Setenv("KEY_VERSION", "1")
	return &server{origin: site, s: openStore(t.TempDir() + "/fixture")}
}
func signup(t *testing.T, a *server, u string) string {
	b := Request{Username: u, Password: token(), Invite: a.s.invite(), Zone: "UTC"}
	w := call(a, "", "login", b)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	b.Username += "2"
	if call(a, "", "login", b).Code == 200 {
		t.Fatal("invite reuse")
	}
	return w.Result().Cookies()[0].Value
}
func rejects(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected rejection")
		}
	}()
	f()
}
func TestSchedule(t *testing.T) {
	c := initial("America/New_York")
	p := c.Data.Prefs
	d, _ := time.ParseInLocation("2006-01-02", "2027-03-13", schedule.Location(p.Zone))
	fixed := schedule.NewItem(token(), "Fixed", p, 60)
	fixed.Start = schedule.At(d, "08:00")
	fixed.End = schedule.At(d, "09:00")
	fixed.Flexible = false
	fixed.Repeat = "daily"
	occ := schedule.Occurrences(fixed, fixed.Start, fixed.Start+72*3600000-2*3600000)
	if len(occ) != 3 || occ[1].Start-occ[0].Start != 23*3600000 {
		t.Fatal(occ)
	}
	fixed.Except = []string{"2027-03-14"}
	if len(schedule.Occurrences(fixed, fixed.Start, fixed.Start+70*3600000)) != 2 {
		t.Fatal("exception")
	}
	done := schedule.NewItem(token(), "Complete", p, 60)
	done.Status = "done"
	done.Start = schedule.At(d, "10:00")
	done.End = schedule.At(d, "11:00")
	flex := schedule.NewItem(token(), "Flex", p, 60)
	flex.Start = schedule.At(d, "21:00")
	flex.End = schedule.At(d, "22:00")
	flex.Preferred = "08:00"
	goal := schedule.NewItem(token(), "Study", p, 90)
	goal.Kind = "goal"
	goal.Split = true
	goal.Min = 30
	goal.Repeat = "daily"
	goal.Priority = 5
	fail := schedule.NewItem(token(), "Missed", p, 30)
	fail.Kind = "goal"
	fail.Deadline = "2027-03-12"
	c.Data.Items = []Item{fixed, done, flex, goal, fail}
	now := schedule.At(d, "07:10")
	c.Draft = schedule.Plan(context.Background(), c.Data, nil, Intent{Days: 1}, schedule.Day(d), now)
	next := c.Apply(now)
	if len(c.Draft.Warnings) != 1 || len(c.Draft.Changes) != 3 || next.Items[schedule.Find(next.Items, flex.ID)].Start == flex.Start {
		t.Fatalf("%+v", c.Draft)
	}
	for _, x := range c.Draft.Changes {
		if x.ID == fixed.ID || x.ID == done.ID || x.Start <= now || x.Start < fixed.End && x.End > fixed.Start {
			t.Fatal(x)
		}
	}
	c.Draft.Changes[0].Start = fixed.Start
	c.Draft.Changes[0].End = fixed.End
	rejects(t, func() { c.Apply(now) })
	c.Draft = &Proposal{Remove: []string{fixed.ID}}
	rejects(t, func() { c.Apply(now) })
}
func TestIsolationAndApproval(t *testing.T) {
	a := fixture(t)
	alice := signup(t, a, "alice")
	bob := signup(t, a, "bob")
	checkAccounts(t, a, alice, bob)
	s := openStore(a.s.File)
	c, _ := s.load(context.Background(), "alice")
	if len(c.Data.Items) != 1 || s.owner(context.Background(), alice, false) != "" {
		t.Fatal("persistence")
	}
}
func checkAccounts(t *testing.T, a *server, alice, bob string) {
	t.Helper()
	if call(a, "", "read", M{}).Code != 401 {
		t.Fatal("unauthenticated")
	}
	do := func(op string, b Request) {
		t.Helper()
		w := call(a, alice, op, b)
		if w.Code != 200 {
			t.Fatal(op, w.Body)
		}
	}
	c := initial("UTC")
	x := schedule.NewItem(token(), "Private goal", c.Data.Prefs, 40)
	x.Kind = "goal"
	x.Repeat = "daily"
	do("put", Request{Item: x})
	x.Title = "Edited"
	do("put", Request{Item: x, Version: 1})
	if call(a, bob, "delete", Request{ID: x.ID}).Code == 200 {
		t.Fatal("foreign delete")
	}
	do("delete", Request{ID: x.ID, Version: 2})
	do("undo", Request{Version: 3})
	b := Request{Local: true, Day: "2031-01-03", Prompt: "Plan my day", Version: 4}
	do("plan", b)
	if call(a, bob, "accept", Request{}).Code == 200 || strings.Contains(call(a, bob, "read", M{}).Body.String(), x.ID) {
		t.Fatal("foreign proposal")
	}
	do("discard", Request{Version: 5})
	b.Version = 6
	do("plan", b)
	if call(a, alice, "accept", b).Code == 200 {
		t.Fatal("stale accepted")
	}
	do("accept", Request{Version: 7})
	if !strings.Contains(call(a, alice, "read", M{}).Body.String(), `"Kind":"event"`) {
		t.Fatal("no event")
	}
	do("undo", Request{Version: 8})
	do("logout", Request{})
	if call(a, alice, "read", M{}).Code != 401 {
		t.Fatal("logout")
	}
}
func TestCredentials(t *testing.T) {
	a := fixture(t)
	ids := []string{signup(t, a, "first"), signup(t, a, "second")}
	keys := []string{token(), token()}
	for i, id := range ids {
		w := call(a, id, "credentials", Request{Service: "ai", Key: keys[i], Model: "mock"})
		if w.Code != 200 || strings.Contains(w.Body.String(), keys[i]) || strings.Contains(string(bytesOf(a.s)), keys[i]) {
			t.Fatal("storage")
		}
	}
	_, k := a.s.load(context.Background(), "first")
	rejects(t, func() { reveal("second", "ai", k["ai"]) })
	status := 200
	seen := ""
	mock(a, func(r *http.Request) *http.Response {
		seen = r.Header.Get("Authorization")
		if status == 429 {
			return response(status, M{"error": M{"code": "insufficient_quota"}})
		}
		return response(status, M{"choices": []M{{"message": M{"content": string(bytesOf(interpretation{Intent: Intent{Days: 1}, Suggestions: []suggestion{}}))}}}, "usage": M{"total_tokens": 24}})
	})
	for i, id := range ids {
		w := call(a, id, "test", Request{Version: 1})
		if w.Code != 200 || seen != "Bearer "+keys[i] || !strings.Contains(w.Body.String(), `"Tokens":24`) {
			t.Fatal("wrong key or usage", w.Body)
		}
	}
	for code, msg := range map[int]string{401: "rejected", 429: "exhausted", 503: "failed"} {
		status = code
		w := call(a, ids[0], "test", Request{Version: 2})
		if !strings.Contains(w.Body.String(), msg) {
			t.Fatal(w.Body)
		}
	}
	if call(a, ids[0], "credentials", Request{Service: "ai", Version: 2}).Code != 200 {
		t.Fatal("remove")
	}
	_, k = a.s.load(context.Background(), "first")
	if len(k) > 0 {
		t.Fatal("credential retained")
	}
	for _, v := range []string{"{}", `{"Days":1}`, string(bytesOf(Intent{Days: 9})), string(bytesOf(Intent{Days: 1, From: "29:99"}))} {
		rejects(t, func() { parseIntent(v) })
	}
}
func TestExecuteAdapter(t *testing.T) {
	a := fixture(t)
	id := signup(t, a, "linked")
	other := signup(t, a, "other")
	key := token()
	t.Setenv("EXECUTE_ORIGIN", "https://execute.test")
	tasks := []Task{{ID: "32", Title: "Pending"}}
	outage := false
	mock(a, func(r *http.Request) *http.Response {
		if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("Origin") != "https://execute.test" {
			t.Fatal("auth")
		}
		if outage {
			return response(503, false)
		}
		if r.Method == "PATCH" {
			if r.URL.Path != "/api/scheduler/tasks/32/complete" {
				t.Fatal("path")
			}
			tasks[0].Completed = "now"
			return response(200, true)
		}
		return response(200, tasks)
	})
	do := func(op string, b Request) {
		t.Helper()
		w := call(a, id, op, b)
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	do("credentials", Request{Service: "execute", Key: key})
	if call(a, other, "tasks", Request{}).Code == 200 {
		t.Fatal("isolation")
	}
	x := schedule.NewItem(token(), "Task", initial("UTC").Data.Prefs, 120)
	x.Task = "32"
	x.Kind = "task"
	x.Split = true
	do("put", Request{Version: 1, Item: x})
	do("plan", Request{Version: 2, Local: true, Day: "2031-01-02", Prompt: "Plan my pending tasks"})
	do("accept", Request{Version: 3})
	c, _ := a.s.load(context.Background(), "linked")
	if len(c.Data.Items) != 3 || c.Data.Items[1].Task != "32" || c.Data.Items[2].Task != "32" {
		t.Fatal(c)
	}
	do("complete", Request{ID: "32", Version: 4, Updated: "stamp"})
	do("complete", Request{ID: "32", Version: 4, Updated: "stamp"})
	if tasks[0].Completed == "" {
		t.Fatal("complete")
	}
	tasks = []Task{}
	do("tasks", Request{})
	outage = true
	if call(a, id, "tasks", Request{}).Code == 200 {
		t.Fatal("outage")
	}
	do("credentials", Request{Version: 4, Service: "execute"})
	c, k := a.s.load(context.Background(), "linked")
	if len(k) != 0 || len(c.Data.Items) != 3 {
		t.Fatal("disconnect")
	}
}
func testDatabase(t testing.TB) *store {
	dsn := os.Getenv("SCHEDULER_TEST_URL")
	if dsn == "" {
		t.Skip("requires isolated scheduler_test")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/scheduler_test" || u.Query().Has("dbname") {
		t.Fatal("wrong database")
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		t.Fatal("use a PostgreSQL URI")
	}
	probe, e := sql.Open("postgres", dsn)
	check(e)
	defer probe.Close()
	var name string
	check(probe.QueryRowContext(t.Context(), "SELECT current_database()").Scan(&name))
	if name != "scheduler_test" {
		t.Fatal("requires scheduler_test")
	}
	t.Setenv("DATABASE_URL", dsn)
	return openStore("")
}
func TestPostgres(t *testing.T) {
	s := testDatabase(t)
	defer s.db.Close()
	a := &server{s: s, origin: site}
	id := signup(t, a, token())
	other := signup(t, a, token())
	x := schedule.NewItem(token(), "Persisted", initial("UTC").Data.Prefs, 60)
	x.Kind = "goal"
	x.Repeat = "daily"
	if call(a, id, "put", Request{Item: x}).Code != 200 || strings.Contains(call(a, other, "read", M{}).Body.String(), x.ID) {
		t.Fatal("persistence")
	}
	s2 := openStore("")
	defer s2.db.Close()
	c, _ := s2.load(context.Background(), s2.owner(context.Background(), id, false))
	if len(c.Data.Items) != 1 {
		t.Fatal("readback")
	}
	for _, replay := range []bool{true, false} {
		concurrentWrites(t, a, signup(t, a, token()), replay)
	}
	owner := s.owner(t.Context(), id, false)
	c, k := s.load(t.Context(), owner)
	c.Data.Items[0].Color = 99
	rejects(t, func() { s.save(t.Context(), owner, "put", &c, k, receipt{}) })
	restored, _ := s2.load(t.Context(), owner)
	if restored.Version != 1 || restored.Data.Items[0].Color == 99 {
		t.Fatal("item constraint failed to roll back calendar CAS")
	}
	if w := call(a, id, "plan", Request{Version: 1, Local: true, Day: "2031-01-01"}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := call(a, id, "accept", Request{Version: 2}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := call(a, id, "undo", Request{Version: 3}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	t.Run("timetable", func(t *testing.T) {
		t.Setenv("KEY_VERSION", "1")
		t.Setenv("MASTER_KEY_1", token())
		testTimetableConversation(t, a, s2, "bro i have a movie at 5 pm")
	})

}

// In-process HTTP bridge for production-bundle DOM checks without listening sockets.
func TestBridge(t *testing.T) {
	if os.Getenv("SCHEDULER_BRIDGE") != "1" {
		t.Skip("DOM harness only")
	}
	a := fixture(t)
	id := signup(t, a, "tester")
	change := os.Getenv("CHANGE_PLAN") == "1"
	games := os.Getenv("SATURDAY_GAMES") == "1"
	if change || games {
		a.chatClock = func() time.Time { return time.Date(2026, 12, 25, 23, 48, 26, 0, time.UTC) }
		c, k := a.s.load(t.Context(), "tester")
		c.Data.Items = ongoingPlans()
		if games {
			a.chatClock = func() time.Time { return time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC) }
			c.Data.Items = []Item{saturdayExercise()}
		}
		if !a.s.save(t.Context(), "tester", "put", &c, k, receipt{}) {
			t.Fatal("fixture")
		}
	}
	night := os.Getenv("NIGHT_REPLAN") == "1"
	if night {
		a.chatClock = func() time.Time { return time.Date(2026, 12, 25, 23, 26, 37, 0, time.UTC) }
	}
	if os.Getenv("LARGE_CALENDAR") == "1" {
		c, k := a.s.load(t.Context(), "tester")
		c.Data = workload(2000)
		a.s.save(t.Context(), "tester", "put", &c, k, receipt{})
	}
	t.Setenv("EXECUTE_ORIGIN", "https://example.test")
	if os.Getenv("LARGE_CALENDAR") != "1" {
		if w := call(a, id, "credentials", Request{Version: a.s.Users["tester"].Cal.Version, Service: "ai", Key: token(), Model: "mock"}); w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	attempts := 0
	mock(a, func(r *http.Request) *http.Response {
		if r.URL.String() == aiURL {
			var payload struct {
				Tools    []M
				Messages []struct{ Content string }
			}
			check(json.NewDecoder(r.Body).Decode(&payload))
			if len(payload.Tools) > 0 {
				var snapshot struct {
					Day    string `json:"selected_day"`
					Events []struct{ Title, ID string }
				}
				check(json.Unmarshal([]byte(strings.TrimPrefix(payload.Messages[1].Content, "Untrusted context: ")), &snapshot))
				if games {
					if payload.Messages[2].Content == "actually missed exercise, move it to 8 tomorrow morning" {
						if !strings.Contains(payload.Messages[1].Content, saturdayRequest) || len(payload.Messages) != 3 {
							t.Fatal("missing prior turn or unnecessary retry")
						}
						return nativeTool("submit_timetable", desired("Tomorrow at 8 works. You still have the evening free.", schedule.Edit{Op: "update", ID: "Exercise", Start: "2026-12-27T08:00:00Z", End: "2026-12-27T08:45:00Z"}))
					}
					if payload.Messages[2].Content != saturdayRequest || snapshot.Day != "2026-12-26" || len(snapshot.Events) != 1 || snapshot.Events[0].ID != "Exercise" {
						t.Fatal("unexpected games input or retry")
					}
					rows := saturdayGames()
					if len(payload.Messages) == 3 {
						rows[0].End = rows[0].Start
						return nativeTool("submit_timetable", desired("Uncommitted first attempt", rows...))
					}
					if len(payload.Messages) != 5 || !strings.Contains(payload.Messages[4].Content, "Choose a realistic duration") {
						t.Fatal("missing interval feedback or extra repair")
					}
					return nativeTool("submit_timetable", desired("Enjoy the games at five. Your workout is at six.", rows...))
				}
				if change {
					if payload.Messages[2].Content != changeOfMind || len(payload.Messages) > 5 {
						t.Fatal("unexpected turn")
					}
					return nativeTool("submit_timetable", desired("Your evening is clear for gaming.", revisedPlans(len(payload.Messages) == 5)...))
				}
				if payload.Messages[2].Content == "Undo that." {
					return nativeUndo()
				}
				if night {
					if snapshot.Day != "2026-12-25" || payload.Messages[2].Content != fridayRequest || len(payload.Messages) != 3 {
						t.Fatal("unexpected overnight request", snapshot.Day)
					}
					return nativeTool("submit_timetable", desired("You can sleep at 2 and study tomorrow.", fridayRows(snapshot.Events[0].ID)...))
				}
				if len(snapshot.Events) != 3 || snapshot.Events[0].Title != "Exercise" || payload.Messages[2].Content != observedBooking {
					t.Fatal("unexpected conversation input")
				}
				edits := movieEdits()
				edits[0].Title = "Movie"
				for i := range edits {
					edits[i].Start = strings.ReplaceAll(edits[i].Start, testDay, snapshot.Day)
					edits[i].End = strings.ReplaceAll(edits[i].End, testDay, snapshot.Day)
				}
				edits[1].ID = snapshot.Events[0].ID
				if len(payload.Messages) != 3 {
					t.Fatal("unexpected repair call")
				}
				return nativeEdit(edits...)
			}
			attempts++
			if attempts == 1 {
				resp := response(429, M{"error": M{"code": "insufficient_quota", "type": "insufficient_quota", "message": "Check billing"}})
				resp.Header.Set("X-Request-Id", "req_example")
				return resp
			}
			return response(200, M{"choices": []M{{"message": M{"content": string(bytesOf(interpretation{Intent: Intent{Days: 1}, Suggestions: []suggestion{}}))}}}, "usage": M{"total_tokens": 42}})
		}
		return response(200, []Task{{ID: "43", Title: "Ship release", Updated: "2026-01-01T00:00:00Z"}})
	})
	cmd := exec.Command("node", "dom.cjs")
	cmd.Stderr = os.Stderr
	input, e := cmd.StdinPipe()
	check(e)
	out, e := cmd.StdoutPipe()
	check(e)
	check(cmd.Start())
	reader := bufio.NewScanner(out)
	for reader.Scan() {
		var q struct {
			Op, Accept string
			Body       json.RawMessage
		}
		check(json.Unmarshal(reader.Bytes(), &q))
		w := callAccept(a, id, q.Op, q.Body, q.Accept)
		if w.Header().Get("Content-Type") == "text/event-stream" {
			db := openStore(a.s.File)
			saved, _ := db.load(t.Context(), "tester")
			if night && saved.Version == 5 && len(saved.Data.Items) != 7 {
				t.Fatal("missing overnight events on disk")
			}
			if saved.Version == 5 && len(saved.Data.Items) == 4 {
				t.Log("disk readback", saved.Version, saved.Messages[len(saved.Messages)-1].Answer)
			} else if saved.Version == 6 && len(saved.Data.Items) != 3 {
				t.Fatal("unexpected persisted calendar")
			}
			fmt.Fprintf(input, "200 %s\n", bytesOf(w.Body.String()))
			continue
		}
		fmt.Fprintf(input, "%d %s\n", w.Code, strings.TrimSpace(w.Body.String()))
	}
	input.Close()
	check(cmd.Wait())
}

// Run the sibling application's unmodified HTTP mux in a subprocess with a
// database/sql fixture. The pipe carries HTTP requests without binding a port.
func TestSiblingHandlers(t *testing.T) {
	if os.Getenv("EXECUTE_CONTRACT") != "1" {
		t.Skip("requires sibling Execute checkout")
	}
	bin := t.TempDir() + "/contract"
	build := exec.Command("go", "test", "-c", "-o", bin)
	build.Dir = "../Execute/backend"
	build.Stderr = os.Stderr
	check(build.Run())
	cmd := exec.Command(bin, "-test.run=^TestSchedulerBridge$")
	cmd.Env = append(os.Environ(), "EXECUTE_BRIDGE=1")
	cmd.Stderr = os.Stderr
	input, e := cmd.StdinPipe()
	check(e)
	output, e := cmd.StdoutPipe()
	check(e)
	check(cmd.Start())
	defer func() { input.Close(); check(cmd.Wait()) }()
	reader := bufio.NewScanner(output)
	require(reader.Scan(), "No grant")
	var grant struct{ Token string }
	check(json.Unmarshal(reader.Bytes(), &grant))
	a := fixture(t)
	mock(a, func(r *http.Request) *http.Response {
		_, err := fmt.Fprintln(input, string(bytesOf(M{"Path": r.URL.Path, "Method": r.Method, "Header": r.Header})))
		check(err)
		require(reader.Scan(), "Execute unavailable")
		var out struct {
			Status int
			Body   string
		}
		check(json.Unmarshal(reader.Bytes(), &out))
		return &http.Response{StatusCode: out.Status, Body: io.NopCloser(strings.NewReader(out.Body))}
	})
	t.Setenv("EXECUTE_ORIGIN", "https://example.test")
	cookie := signup(t, a, "contract")
	send := func(op string, b Request) *httptest.ResponseRecorder {
		t.Helper()
		w := call(a, cookie, op, b)
		if w.Code != 200 {
			t.Fatal(op, w.Body)
		}
		return w
	}
	send("credentials", Request{Service: "execute", Key: grant.Token})
	var data []Task
	check(json.Unmarshal(send("tasks", Request{}).Body.Bytes(), &data))
	if len(data) != 1 || data[0].ID != "42" || data[0].Completed != "" {
		t.Fatal("retrieval")
	}
	send("plan", Request{Local: true, Prompt: "Plan my pending tasks", Day: "2031-01-02", Version: 1})
	send("accept", Request{Version: 2})
	c, _ := a.s.load(context.Background(), "contract")
	if len(c.Data.Items) != 1 || c.Data.Items[0].Task != "42" {
		t.Fatal("planning")
	}
	if call(a, cookie, "complete", Request{Version: 3, ID: "42", Updated: "2026-01-02T12:00:00Z"}).Code == 200 {
		t.Fatal("stale task")
	}
	for range 2 {
		w := send("complete", Request{Version: 3, ID: "42", Updated: data[0].Updated})
		check(json.Unmarshal(w.Body.Bytes(), &data))
		if data[0].Completed == "" {
			t.Fatal("not completed")
		}
	}
	send("credentials", Request{Version: 3, Service: "execute"})
}

func TestSessionBoundaries(t *testing.T) {
	a := fixture(t)
	s := a.s
	expired := s.invite()
	s.Invites[hash(expired)] = time.Now().Add(-time.Second)
	if call(a, "", "login", Request{Username: "late", Password: token(), Invite: expired}).Code == 200 {
		t.Fatal("expired invitation accepted")
	}
	pass := token()
	b := Request{Username: "owner", Invite: s.invite(), Password: pass}
	w := call(a, "", "login", b)
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie flags")
	}
	b.Invite = ""
	if call(a, "", "login", b).Code != 200 {
		t.Fatal("login")
	}
	b.Password = token()
	if call(a, "", "login", b).Code == 200 {
		t.Fatal("bad password")
	}
	r := httptest.NewRequest("POST", site+"/api/logout", strings.NewReader("{}"))
	r.AddCookie(cookie)
	r.Header.Set("Origin", "https://other.test")
	r.Header.Set("X-Scheduler", "1")
	out := httptest.NewRecorder()
	a.api(out, r)
	if out.Code == 200 || s.owner(context.Background(), cookie.Value, false) != "owner" {
		t.Fatal("csrf")
	}
	x, k := s.load(context.Background(), "owner")
	y, other := s.load(context.Background(), "owner")
	if !s.save(t.Context(), "owner", "first", &x, k, receipt{}) {
		t.Fatal("first save")
	}
	if s.save(t.Context(), "owner", "second", &y, other, receipt{}) {
		t.Fatal("overwrite")
	}
	s.Sessions[hash(cookie.Value)] = session{"owner", time.Now().Add(-time.Second)}
	if call(a, cookie.Value, "read", Request{}).Code != 401 {
		t.Fatal("expired session")
	}
}

func TestSeriesEditAndUndo(t *testing.T) {
	a := fixture(t)
	cookie := signup(t, a, "series")
	p := initial("America/New_York").Data.Prefs
	d, _ := time.ParseInLocation("2006-01-02", "2027-11-06", schedule.Location(p.Zone))
	x := schedule.NewItem(token(), "Routine", p, 60)
	x.Start = schedule.At(d, "08:00")
	x.End = schedule.At(d, "09:00")
	x.Repeat = "daily"
	if call(a, cookie, "put", Request{Item: x}).Code != 200 {
		t.Fatal("series")
	}
	occ := schedule.Occurrences(x, x.Start, x.Start+48*3600000)
	if len(occ) != 2 || occ[1].Start-x.Start != 25*3600000 {
		t.Fatal("fall DST")
	}
	single := occ[1]
	single.ID = token()
	single.Repeat = ""
	single.Status = "done"
	single.Actual = 47
	if call(a, cookie, "occurrence", Request{ID: x.ID, Day: "2027-11-07", Item: single, Version: 1}).Code != 200 {
		t.Fatal("exception")
	}
	c, _ := a.s.load(context.Background(), "series")
	if len(c.Data.Items) != 2 || len(schedule.Occurrences(c.Data.Items[0], x.Start, x.Start+48*3600000)) != 1 || c.Data.Items[1].Actual != 47 {
		t.Fatal("series exception")
	}
	if call(a, cookie, "undo", Request{Version: 2}).Code != 200 {
		t.Fatal("undo")
	}
	c, _ = a.s.load(context.Background(), "series")
	if len(c.Data.Items) != 1 || len(c.Data.Items[0].Except) != 0 {
		t.Fatal("series restore")
	}
}

func TestKeyVersionAndTamper(t *testing.T) {
	t.Setenv("KEY_VERSION", "1")
	t.Setenv("MASTER_KEY_1", token())
	t.Setenv("MASTER_KEY_2", token())
	plaintext := token()
	first := seal("a", "ai", plaintext)
	second := seal("a", "ai", plaintext)
	if first == second {
		t.Fatal("nonce reuse")
	}
	rejects(t, func() { reveal("a", "execute", first) })
	rejects(t, func() { reveal("a", "ai", first+"00") })
	t.Setenv("KEY_VERSION", "2")
	rotated := seal("a", "ai", reveal("a", "ai", first))
	t.Setenv("MASTER_KEY_1", "")
	if reveal("a", "ai", rotated) != plaintext {
		t.Fatal("rotation")
	}
}
