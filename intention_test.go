package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"scheduler/internal/schedule"
	"strings"
	"testing"
	"time"
)

const informalBooking = "i have movie at 5 pm bro"

// Shift the six observed slots to a future day. Keep the same local times,
// goal links, durations, and planner ID pattern without copying private data.
func TestPopulatedBooking(t *testing.T) {
	for _, repair := range []bool{false, true} {
		t.Run(map[bool]string{false: "exhausted", true: "repaired"}[repair], func(t *testing.T) {
			a, id, s, send := chatFixture(t)
			var timings strings.Builder
			a.log = slog.New(slog.NewTextHandler(&timings, nil))
			p := initial("Asia/Kolkata").Data.Prefs
			send("prefs", Request{Prefs: p})
			day, _ := time.ParseInLocation("2006-01-02", testDay, schedule.Location(p.Zone))
			for _, slot := range []struct {
				name, start, n string
				minutes        int
			}{
				{"Study", "12:00", "1", 60}, {"Office", "13:30", "8", 60}, {"Exercise", "17:00", "11", 45}, {"Personal", "14:40", "14", 30}, {"Gaming", "15:20", "17", 60}, {"Reading", "16:30", "19", 20}} {
				g := schedule.NewItem("goal-"+slot.n, slot.name, p, slot.minutes)
				g.Kind = "goal"
				g.Repeat = "weekly"
				g.Work = slot.name == "Office"
				if slot.name == "Reading" || slot.name == "Study" {
					g.Repeat = "daily"
				}
				send("put", Request{Item: g})
				x := g
				x.ID = "plan-" + testDay + "-" + slot.n
				x.Goal = g.ID
				x.Kind = "event"
				x.Repeat = ""
				x.Start = schedule.At(day, slot.start)
				x.End = x.Start + int64(slot.minutes)*60000
				send("put", Request{Item: x})
			}
			send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
			before := s.Data
			version := s.Version
			calls := 0
			mock(a, func(r *http.Request) *http.Response {
				calls++
				var payload struct{ Messages []struct{ Content string } }
				check(json.NewDecoder(r.Body).Decode(&payload))
				if calls > 1 {
					t.Log("repair feedback", payload.Messages[len(payload.Messages)-1].Content)
				}
				add := schedule.Edit{Op: "create", Title: "Movie", Start: testDay + "T17:00:00+05:30", End: testDay + "T19:00:00+05:30"}
				if calls == 1 {
					return nativeEdit(add)
				}
				if calls == 2 && repair {
					return nativeEdit(add, schedule.Edit{Op: "update", ID: "plan-" + testDay + "-11", Title: "Exercise", Start: testDay + "T19:05:00+05:30", End: testDay + "T19:50:00+05:30"})
				}
				return nativeEdit(schedule.Edit{Op: "unschedule", ID: "plan-" + testDay + "-17"}, schedule.Edit{Op: "update", ID: "plan-" + testDay + "-19", Title: "Reading", Start: testDay + "T15:30:00+05:30", End: testDay + "T16:20:00+05:30"})
			})
			w := callAccept(a, id, "chat", Request{Version: version, Day: testDay, Prompt: informalBooking}, "text/event-stream")
			t.Log(w.Header().Get("Server-Timing"), timings.String())
			db := openStore(a.s.File)
			owner := db.owner(t.Context(), id, false)
			saved, _ := db.load(t.Context(), owner)
			if !repair {
				if w.Code != 422 || strings.Contains(w.Body.String(), "event:") || calls != 2 || saved.Version != version || string(bytesOf(before)) != string(bytesOf(saved.Data)) {
					t.Fatal("failed repair changed state", w.Code)
				}
				return
			}
			if w.Code != 200 || !strings.Contains(w.Body.String(), "event: calendar.updated") || !strings.Contains(w.Body.String(), "event: assistant.completed") {
				t.Fatal("incorrect stream events")
			}
			records := db.Users[owner].Records
			last := records[len(records)-1]
			reply := saved.Messages[len(saved.Messages)-1].Answer
			t.Logf("revision %d -> %d %s %q", version, saved.Version, last.Action, reply)
			if saved.Version != version+1 || calls != 2 {
				t.Fatal("accepted secondary changes or incorrect revision")
			}
			if last.Action != "chat" || len(saved.Data.Items) != len(before.Items)+1 || !strings.Contains(reply, "Movie") || !strings.Contains(reply, "Exercise") {
				t.Fatal("missing changes")
			}
			for _, old := range before.Items {
				i := schedule.Find(saved.Data.Items, old.ID)
				if i < 0 {
					t.Fatal("missing", old.Title)
				}
				x := saved.Data.Items[i]
				if old.Kind == "event" && old.Title == "Exercise" {
					if x.Start != schedule.At(day, "19:05") || x.End-x.Start != 45*60000 {
						t.Fatal(x)
					}
					continue
				}
				if string(bytesOf(x)) != string(bytesOf(old)) {
					t.Fatal("unrelated edit", x.Title)
				}
			}
			for _, x := range saved.Data.Items {
				if x.Title == "Movie" && x.Start == schedule.At(day, "17:00") {
					return
				}
			}
			t.Fatal("missing movie")
		})
	}
}

func TestLocalBookingStream(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("put", Request{Item: block("Exercise", "17:00", 45)})
	w := callAccept(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: informalBooking, Local: true}, "text/event-stream")
	if !strings.HasPrefix(w.Body.String(), "event: calendar.updated") {
		t.Fatal(w.Body)
	}
	send("read", Request{})
	if len(s.Data.Items) != 2 {
		t.Fatal(s.Messages)
	}
	for _, op := range []string{"undo", "redo", "undo"} {
		w = callAccept(a, id, op, Request{Version: s.Version}, "text/event-stream")
		if !strings.HasPrefix(w.Body.String(), "event: calendar."+op+".completed") {
			t.Fatal(w.Body)
		}
		send("read", Request{})
	}
	w = callAccept(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: "I have a movie at 11 PM", Local: true}, "text/event-stream")
	if strings.Contains(w.Body.String(), "event: calendar.") {
		t.Fatal("sleep conflict sent calendar change")
	}
}

func TestPopulatedLocalAndFailedStream(t *testing.T) {
	a, id, s, send := chatFixture(t)
	for _, x := range []Item{block("Exercise", "17:00", 45), block("Planning", "09:00", 60), block("Deep work", "10:00", 90), block("Team sync", "11:00", 45), block("Lunch", "12:15", 60), block("Gaming", "15:20", 60), block("Reading", "16:30", 20)} {
		x.Flexible = x.Title == "Exercise" || x.Title == "Gaming" || x.Title == "Reading"
		send("put", Request{Item: x})
	}
	before := s.Data
	send("chat", Request{Prompt: informalBooking})
	t.Log(s.Messages[0].Answer)
	if len(s.Data.Items) != 8 {
		t.Fatal("no movie")
	}
	for _, old := range before.Items[1:] {
		i := schedule.Find(s.Data.Items, old.ID)
		if i < 0 || string(bytesOf(old)) != string(bytesOf(s.Data.Items[i])) {
			t.Fatal("unrelated edit", old.Title)
		}
	}
	send("chat", Request{Prompt: "Undo that."})
	w := callAccept(a, id, "chat", Request{Version: s.Version, Local: true, Day: testDay, Prompt: "I have a movie at 11 AM"}, "text/event-stream")
	if strings.Contains(w.Body.String(), "event: calendar.") {
		t.Fatal("conflict emitted update")
	}
	send("read", Request{})
	if string(bytesOf(s.Data)) != string(bytesOf(before)) {
		t.Fatal("conflict mutated calendar")
	}
	a.s.File = t.TempDir() + "/missing/store"
	w = callAccept(a, id, "chat", Request{Version: s.Version, Local: true, Day: testDay, Prompt: informalBooking}, "text/event-stream")
	if w.Code != 500 || strings.Contains(w.Body.String(), "event:") {
		t.Fatal("write failure emitted update")
	}
}

const observedBooking = "dude i had to watch a movie at 5 pm"

func TestModelOwnsBookingTitle(t *testing.T) {
	for _, q := range []string{observedBooking, "i have a moivie at 5 pm bro", "I have a movie at 5 PM Doomsday I am watching."} {
		t.Run(q, func(t *testing.T) {
			a, id, s, send := chatFixture(t)
			send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
			send("put", Request{Item: block("Exercise", "17:00", 45)})
			calls := 0
			mock(a, func(r *http.Request) *http.Response {
				calls++
				var p struct{ Messages []struct{ Content string } }
				check(json.NewDecoder(r.Body).Decode(&p))
				if p.Messages[2].Content != q || strings.Contains(p.Messages[1].Content, "required_booking") {
					t.Error("server imposed its own interpretation")
				}
				edits := movieEdits()
				edits[1].ID = "Exercise"
				return nativeEdit(edits...)
			})
			w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: q})
			db := openStore(a.s.File)
			saved, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
			starts := map[string]int64{}
			for _, x := range saved.Data.Items {
				starts[x.Title] = x.Start
			}
			if w.Code != 200 || calls != 1 || len(saved.Data.Items) != 2 || starts["Doomsday"] != block("Movie", "17:00", 120).Start || starts["Exercise"] != block("Exercise", "19:05", 45).Start {
				t.Fatalf("HTTP %d, calls %d, persisted events %d", w.Code, calls, len(saved.Data.Items))
			}
		})
	}
}
