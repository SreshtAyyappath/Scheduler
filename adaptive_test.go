package main

import (
	"encoding/json"
	"net/http"
	"scheduler/internal/schedule"
	"strings"
	"testing"
	"time"
)

const movieRequest = "I want to watch Doomsday at 5 PM."
const testDay = "2032-05-03"

func block(title, clock string, n int) Item {
	d, _ := time.Parse("2006-01-02", testDay)
	x := schedule.NewItem(title, title, initial("UTC").Data.Prefs, n)
	x.Start = schedule.At(d, clock)
	x.End = x.Start + int64(n)*60000
	return x
}
func chatFixture(t *testing.T) (*server, string, *State, func(string, Request)) {
	return chatFixtureFor(t, fixture(t), "planner")
}
func chatFixtureFor(t *testing.T, a *server, user string) (*server, string, *State, func(string, Request)) {
	id := signup(t, a, user)
	s := new(State)
	return a, id, s, func(op string, b Request) {
		t.Helper()
		b.Version = s.Version
		if op == "chat" {
			b.Day = testDay
			b.Local = true
		}
		w := call(a, id, op, b)
		if w.Code != 200 {
			t.Fatalf("%s: %s", op, w.Body)
		}
		*s = State{}
		check(json.Unmarshal(w.Body.Bytes(), s))
	}
}
func TestAutonomousMovie(t *testing.T) {
	a, id, s, send := chatFixture(t)
	exercise := block("Exercise", "17:00", 45)
	reading := block("Reading", "18:00", 30)
	for _, x := range []Item{exercise, reading, block("Breakfast", "08:00", 30)} {
		send("put", Request{Item: x})
	}
	before := s.Version
	send("chat", Request{Prompt: movieRequest})
	if s.Draft != nil || len(s.Data.Items) != 4 || !s.Undo {
		t.Fatal("expected automatic commit", s.Messages)
	}
	count := 0
	for _, x := range s.Data.Items {
		if x.Title == "Watch Doomsday" {
			count++
			if x.Start != exercise.Start || x.Minutes != 120 {
				t.Fatal("lost explicit time")
			}
		} else if x.Start < exercise.Start+120*60000 && x.End > exercise.Start {
			t.Fatal("unresolved overlap")
		}
		if x.Title == "Breakfast" && x.Start != block("Breakfast", "08:00", 30).Start {
			t.Fatal("unrelated change")
		}
	}
	if count != 1 || call(a, id, "chat", Request{Local: true, Day: testDay, Prompt: movieRequest, Version: before}).Code != 409 {
		t.Fatal("stale request")
	}
	send("chat", Request{Prompt: "Undo that."})
	if !s.Redo || len(s.Data.Items) != 3 || s.Data.Items[0].Start != exercise.Start {
		t.Fatal("undo")
	}
	send("chat", Request{Prompt: "redo"})
	if len(s.Data.Items) != 4 {
		t.Fatal("redo")
	}
	send("chat", Request{Prompt: movieRequest})
	if len(s.Data.Items) != 4 {
		t.Fatal("duplicate")
	}
	send("chat", Request{Prompt: "Actually, skip gym today."})
	if schedule.Find(s.Data.Items, "Exercise") >= 0 {
		t.Fatal("skip")
	}
	send("chat", Request{Prompt: "Put my workout back."})
	if schedule.Find(s.Data.Items, "Exercise") < 0 {
		t.Fatal("restore workout")
	}
	send("chat", Request{Prompt: "Move reading to tomorrow."})
	if schedule.Day(time.UnixMilli(s.Data.Items[schedule.Find(s.Data.Items, "Reading")].Start).UTC()) != "2032-05-04" {
		t.Fatal("tomorrow")
	}
	send("chat", Request{Prompt: "Make tomorrow a little more productive."})
	for _, x := range s.Data.Items {
		if x.Title == "Focused work" && schedule.Day(time.UnixMilli(x.Start).UTC()) == "2032-05-04" {
			return
		}
	}
	t.Fatal("missing additional focus")
}

func TestProtectedConflictAndEmpty(t *testing.T) {
	for _, mode := range []string{"meeting", "locked", "completed", "sleep"} {
		t.Run(mode, func(t *testing.T) {
			a, id, s, send := chatFixture(t)
			x := block(mode, "17:00", 45)
			if mode == "completed" {
				x.Status = "done"
			} else {
				x.Flexible = false
			}
			send("put", Request{Item: x})
			q := movieRequest
			if mode == "sleep" {
				q = "I want to watch Doomsday at 10 PM."
			}
			send("chat", Request{Prompt: q})
			if len(s.Data.Items) != 1 || s.Data.Items[0].Start != x.Start || s.Draft != nil || !strings.Contains(s.Messages[0].Answer, "couldn’t") {
				t.Fatal(s.Messages)
			}
			send("plan", Request{Local: true, Day: testDay, Prompt: q})
			if s.Draft.Actionable() || call(a, id, "accept", Request{Version: s.Version}).Code == 200 {
				t.Fatal("accepted empty preview")
			}
		})
	}
}
func TestRepairRepackAndNoRoom(t *testing.T) {
	for _, room := range []bool{true, false} {
		_, _, s, send := chatFixture(t)
		exercise := block("Exercise", "17:00", 45)
		exercise.From = "16:00"
		exercise.To = "18:00"
		blocker := block("Reading", "16:00", 55)
		blocker.Flexible = room
		send("put", Request{Item: exercise})
		send("put", Request{Item: blocker})
		send("chat", Request{Prompt: movieRequest})
		if room {
			if len(s.Data.Items) != 3 || len(s.Data.Pending) > 0 {
				t.Fatal("required second move", s.Messages)
			}
		} else if len(s.Data.Pending) != 1 || s.Data.Pending[0].ID != "Exercise" {
			t.Fatal("lost unplaced activity")
		}
	}
}
func TestScopedAssistantTools(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("memory", Request{Service: "Preference", Prompt: "I prefer mornings"})
	send("put", Request{Item: block("Exercise", "17:00", 45)})
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		switch calls {
		case 1:
			return nativeTool("availability", M{})
		case 2:
			var payload struct{ Messages []struct{ Content string } }
			check(json.NewDecoder(r.Body).Decode(&payload))
			gaps := payload.Messages[len(payload.Messages)-1].Content
			if !strings.Contains(gaps, "2032-05-03T17:45:00") || !strings.Contains(gaps, "2032-05-05T00:00:00") {
				t.Fatal("availability truncated overnight gap", gaps)
			}
			return nativeTool("read_day", M{"Date": testDay})
		default:
			edits := movieEdits()
			edits[1].ID = "Exercise"
			return nativeEdit(edits...)
		}
	})
	w := call(a, id, "chat", Request{Day: testDay, Version: s.Version, Prompt: "Find room for Doomsday this evening."})
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	send("read", Request{})
	if calls != 3 || len(s.Data.Items) != 2 || s.Tokens != 60 || len(s.Memories) != 1 {
		t.Fatal("tool loop")
	}
	other := signup(t, a, "friend")
	if strings.Contains(call(a, other, "read", M{}).Body.String(), "mornings") || call(a, other, "memory", Request{Service: "delete", ID: s.Memories[0].ID}).Code == 200 {
		t.Fatal("cross-user memory")
	}
	send("chat", Request{Prompt: "I don't feel like going to the gym today."})
	if len(s.Memories) != 1 || len(s.Messages) < 2 {
		t.Fatal("temporary exception changed memory")
	}
}

func TestTemporarySkipAndMemory(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("chat", Request{Prompt: "I prefer going to the gym in the evenings."})
	send("chat", Request{Prompt: "I want to exercise five times a week"})
	if len(s.Memories) != 1 || len(s.Data.Items) != 6 {
		t.Fatal("missing memory or goal", s.Messages)
	}
	send("chat", Request{Prompt: "Actually, skip gym today."})
	send("chat", Request{Prompt: "Plan my day"})
	future := 0
	for _, x := range s.Data.Items {
		if x.Kind != "event" {
			continue
		}
		if schedule.Day(time.UnixMilli(x.Start).UTC()) == testDay {
			t.Fatal("gym came back")
		}
		future++
	}
	if future != 4 {
		t.Fatal("other sessions changed")
	}
	reopened := openStore(a.s.File)
	calendar, _ := reopened.load(t.Context(), reopened.owner(t.Context(), id, false))
	if len(calendar.Memories) != 1 || len(calendar.Messages) != 4 {
		t.Fatal("lost context")
	}
	send("memory", Request{ID: s.Memories[0].ID, Service: "Routine", Prompt: "Morning exercise"})
	send("memory", Request{ID: s.Memories[0].ID, Service: "delete"})
	if len(s.Memories) != 0 {
		t.Fatal("delete")
	}
}

func TestPreviewConversation(t *testing.T) {
	_, _, s, send := chatFixture(t)
	send("put", Request{Item: block("Exercise", "17:00", 45)})
	send("chat", Request{Prompt: "Preview a movie at 5 PM."})
	if s.Draft == nil || !s.Draft.Actionable() || len(s.Data.Items) != 1 {
		t.Fatal("preview")
	}
	send("chat", Request{Prompt: "Actually, skip gym today."})
	if s.Draft == nil || len(s.Draft.Remove) != 1 || len(s.Draft.Ideas) != 1 || len(s.Data.Items) != 1 {
		t.Fatal("lost pending edit")
	}
	send("accept", Request{})
	if len(s.Data.Items) != 1 || s.Data.Items[0].ID == "Exercise" {
		t.Fatal("atomic changes")
	}
}
func TestAdaptiveIntentEvaluation(t *testing.T) {
	for _, q := range []string{"I have an unexpected meeting at 3 PM.", "I'm going out with friends tonight.", "I need another two hours for work."} {
		t.Run(q, func(t *testing.T) {
			_, _, s, send := chatFixture(t)
			send("chat", Request{Prompt: q})
			if len(s.Data.Items) == 0 || s.Draft != nil {
				t.Fatal("no activity", s.Messages)
			}
		})
	}
	_, _, s, send := chatFixture(t)
	for _, h := range []string{"08:00", "11:00", "15:00", "18:00"} {
		send("put", Request{Item: block(h, h, 60)})
	}
	send("chat", Request{Prompt: "I'm tired. Make today lighter."})
	if len(s.Data.Items) > 3 || len(s.Data.Pending) == 0 {
		t.Fatal("no rest")
	}
	send("chat", Request{Prompt: "When am I free?"})
	if len(s.Data.Pending) == 0 || !strings.Contains(s.Messages[len(s.Messages)-1].Answer, "Open times") {
		t.Fatal("read changed schedule")
	}
	send("chat", Request{Prompt: "Undo that."})
	if len(s.Data.Items) != 4 {
		t.Fatal("advice changed undo")
	}
}
func TestExamRevisionAndPartialUndo(t *testing.T) {
	_, _, s, send := chatFixture(t)
	goal := schedule.NewItem("exam", "GRE preparation", initial("UTC").Data.Prefs, 30)
	goal.Kind = "goal"
	goal.Repeat = "daily"
	send("put", Request{Item: goal})
	send("chat", Request{Prompt: "My GRE deadline moved to 2032-06-10"})
	if s.Data.Items[0].Deadline != "2032-06-10" {
		t.Fatal("exam update")
	}
	send("chat", Request{Prompt: "Schedule 45 minutes of Reading"})
	send("chat", Request{Prompt: "Keep everything except the reading session"})
	if schedule.Find(s.Data.Items, "exam") < 0 {
		t.Fatal("lost goal")
	}
	for _, x := range s.Data.Items {
		if x.Title == "Reading" {
			t.Fatal("reading retained")
		}
	}
}

func TestLateStartPreservesOriginal(t *testing.T) {
	c := initial("UTC")
	d, _ := time.Parse("2006-01-02", testDay)
	past := block("Missed reading", "08:00", 30)
	c.Data.Items = []Item{past}
	now := schedule.At(d, "10:00")
	c.Rules.Late = true
	c.Draft = c.BuildPreview(t.Context(), nil, nil, Intent{Days: 1}, testDay, now)
	next := c.Apply(now)
	if len(next.Items) != 2 || next.Items[0].Start != past.Start || next.Items[1].Start <= now || next.Items[1].Source != past.ID {
		t.Fatal("missed session")
	}
	c.Data = next
	c.Draft = c.BuildPreview(t.Context(), nil, nil, Intent{Days: 1}, testDay, now)
	if len(c.Apply(now).Items) != 2 {
		t.Fatal("duplicate carry")
	}
}
func BenchmarkMovieRepair(b *testing.B) {
	c := initial("UTC")
	d, _ := time.Parse("2006-01-02", testDay)
	c.Data.Items = []Item{block("Exercise", "17:00", 45), block("Reading", "18:00", 45), block("Breakfast", "08:00", 30)}
	result := localGoals(movieRequest, "", c.Data.Prefs)
	ideas := ideasFor(result, c.Data.Prefs, movieRequest, d, d)
	b.ReportAllocs()
	for b.Loop() {
		c.Draft = c.BuildPreview(b.Context(), ideas, nil, result.Intent, testDay, d.UnixMilli())
		c.Apply(d.UnixMilli())
	}
}

const trailingMovie = "I have a movie at 5 PM Doomsday I am watching."

func TestMovieWithTitleAfterTime(t *testing.T) {
	for _, mode := range []string{"local", "configured", "evening_only"} {
		t.Run(mode, func(t *testing.T) {
			a, id, s, send := chatFixture(t)
			p := initial("Asia/Kolkata").Data.Prefs
			if mode == "evening_only" {
				p.Wake = "17:00"
			}
			send("prefs", Request{Prefs: p})
			day, _ := time.ParseInLocation("2006-01-02", testDay, schedule.Location(p.Zone))
			exercise := schedule.NewItem("exercise", "Exercise", p, 45)
			exercise.Start = schedule.At(day, "17:00")
			exercise.End = schedule.At(day, "17:45")
			exercise.Preferred = "17:00"
			send("put", Request{Item: exercise})
			calls := 0
			if mode != "local" {
				send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
				mock(a, func(r *http.Request) *http.Response {
					calls++
					var payload struct{ Messages []struct{ Content string } }
					check(json.NewDecoder(r.Body).Decode(&payload))
					if payload.Messages[2].Content != trailingMovie || !strings.Contains(payload.Messages[1].Content, "exercise") {
						t.Fatal("missing message or calendar")
					}
					edits := movieEdits()
					for i := range edits {
						edits[i].Start = strings.ReplaceAll(edits[i].Start, "Z", "+05:30")
						edits[i].End = strings.ReplaceAll(edits[i].End, "Z", "+05:30")
					}
					if calls == 1 {
						return nativeEdit(edits[0])
					}
					if !strings.Contains(payload.Messages[len(payload.Messages)-1].Content, "conflicts with Exercise") {
						t.Fatal("missing repair feedback")
					}
					return nativeEdit(edits...)
				})
			}
			before := s.Version
			w := call(a, id, "chat", Request{Day: testDay, Prompt: trailingMovie, Local: mode == "local", Version: before})
			if w.Code != 200 {
				t.Fatal(w.Body)
			}
			if mode != "local" && calls != 2 {
				t.Fatal(calls)
			}
			t.Log("provider calls", calls)
			var got State
			check(json.Unmarshal(w.Body.Bytes(), &got))
			db := openStore(a.s.File)
			owner := db.owner(t.Context(), id, false)
			saved, _ := db.load(t.Context(), owner)
			t.Logf("revision %d -> %d action=%s response=%q", before, saved.Version, db.Users[owner].Records[len(db.Users[owner].Records)-1].Action, got.Messages[len(got.Messages)-1].Answer)
			for _, x := range saved.Data.Items {
				t.Logf("disk: %s %s–%s flexible=%v", x.Title, time.UnixMilli(x.Start).In(day.Location()).Format("15:04"), time.UnixMilli(x.End).In(day.Location()).Format("15:04"), x.Flexible)
			}
			if saved.Version != before+1 || saved.Draft != nil || len(saved.Data.Items) != 2 || string(bytesOf(got.Data)) != string(bytesOf(saved.Data)) {
				t.Fatal("expected both records committed and returned")
			}
			moved := saved.Data.Items[schedule.Find(saved.Data.Items, "exercise")]
			if mode == "evening_only" && moved.Start < schedule.At(day, "19:05") {
				t.Fatal("expected evening relocation")
			}
			if moved.Start == exercise.Start || moved.End-moved.Start != 45*60000 || !moved.Flexible {
				t.Fatal("exercise unchanged or damaged")
			}
			for _, x := range saved.Data.Items {
				if x.ID != "exercise" && (!strings.Contains(x.Title, "Doomsday") || x.Start != exercise.Start || x.Start < moved.End && moved.Start < x.End) {
					t.Fatal("incorrect movie slot")
				}
			}
			if !strings.Contains(got.Messages[len(got.Messages)-1].Answer, "Doomsday") {
				t.Fatal("missing confirmation")
			}
		})
	}
}

func TestUncommittedModelText(t *testing.T) {
	for _, tool := range []string{"answer", "candidate"} {
		t.Run(tool, func(t *testing.T) {
			a, id, s, send := chatFixture(t)
			send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
			mock(a, func(*http.Request) *http.Response {
				if tool == "answer" {
					return nativeAnswer("I scheduled the movie.")
				}
				return nativeTool("submit_timetable", M{"reply": "I scheduled the movie."})
			})
			w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: "Please put Doomsday on my calendar this evening"})
			if w.Code != 422 || strings.Contains(w.Body.String(), "scheduled the movie") {
				t.Fatal(w.Body)
			}
			send("read", Request{})
			if len(s.Messages) != 0 || len(s.Data.Items) != 0 {
				t.Fatal("persisted invalid turn")
			}

		})
	}
}

func TestMovieFailedSave(t *testing.T) {
	a, id, s, send := chatFixture(t)
	exercise := block("Exercise", "17:00", 45)
	send("put", Request{Item: exercise})
	path := a.s.File
	a.s.File = t.TempDir() + "/missing/calendar"
	w := call(a, id, "chat", Request{Local: true, Day: testDay, Prompt: trailingMovie, Version: s.Version})
	a.s.File = path
	if w.Code != 500 || strings.Contains(w.Body.String(), "Doomsday") {
		t.Fatal(w.Code, w.Body)
	}
	for _, db := range []*store{a.s, openStore(path)} {
		saved, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
		if saved.Version != s.Version || len(saved.Messages) != 0 || len(saved.Data.Items) != 1 || saved.Data.Items[0].Start != exercise.Start {
			t.Fatal("failed save leaked calendar or confirmation")
		}
	}
}
