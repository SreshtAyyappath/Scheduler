package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"scheduler/internal/schedule"
	"sort"
	"strings"
	"testing"
	"time"
)

func nativeTool(name string, args any) *http.Response {
	return response(200, M{"choices": []M{{"message": M{"tool_calls": []M{{"id": "call1", "type": "function", "function": M{"name": name, "arguments": string(bytesOf(args))}}}}}}, "usage": M{"total_tokens": 20}})
}
func desired(reply string, edits ...schedule.Edit) timetable {
	t := timetable{Reply: reply, Events: []desiredEvent{}, Removed: []string{}, Unscheduled: []string{}, Directed: []string{}}
	for _, e := range edits {
		switch e.Op {
		case "delete":
			t.Removed = append(t.Removed, e.ID)
		case "unschedule":
			t.Unscheduled = append(t.Unscheduled, e.ID)
		default:
			v := desiredEvent{Title: e.Title, Start: e.Start, End: e.End}
			if e.ID != "" {
				v.ID = &e.ID
				if v.Title == "" {
					v.Title = e.ID
				}
			}
			if e.Status != "" {
				v.Status = &e.Status
			}
			if e.Link != "" {
				v.Link = &e.Link
			}
			t.Events = append(t.Events, v)
		}
	}
	return t
}
func nativeEdit(edits ...schedule.Edit) *http.Response {
	reply := "I've adjusted your day."
	for _, e := range edits {
		if e.Op == "create" {
			reply = "I've made room for " + e.Title + " and moved Exercise."
			break
		}
	}
	return nativeTool("submit_timetable", desired(reply, edits...))
}

func window(day time.Time, days int) []schedule.Interval {
	return []schedule.Interval{{Start: day.UnixMilli(), End: day.AddDate(0, 0, days).UnixMilli()}}
}
func nativeAnswer(text string) *http.Response {
	return response(200, M{"choices": []M{{"message": M{"content": text}}}})
}
func movieEdits() []schedule.Edit {
	return []schedule.Edit{
		{Op: "create", Title: "Doomsday", Start: testDay + "T17:00:00Z", End: testDay + "T19:00:00Z"},
		{Op: "update", ID: "exercise", Title: "Exercise", Start: testDay + "T19:05:00Z", End: testDay + "T19:50:00Z"},
	}
}

func TestContextualConversation(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	meeting := block("Team sync", "15:00", 30)
	meeting.Flexible = false
	reading := block("Reading", "16:00", 60)
	reading.Flexible = false
	routine := block("Practice", "18:00", 45)
	routine.Repeat = "daily"
	for _, x := range []Item{meeting, reading, routine, block("Work", "19:00", 60)} {
		send("put", Request{Item: x})
	}
	send("memory", Request{Service: "Preference", Prompt: "I prefer quiet evenings"})
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Messages []struct{ Content string }
			Tools    []M
		}
		check(json.Unmarshal(raw, &payload))
		if len(payload.Tools) == 0 || !strings.Contains(payload.Messages[1].Content, "quiet evenings") {
			t.Fatal("missing tools or preferences")
		}
		switch calls {
		case 1:
			return nativeTool("submit_timetable", desired("Want me to shorten reading and leave your evening free?"))
		case 2:
			if !strings.Contains(payload.Messages[1].Content, "shorten reading") {
				t.Fatal("missing context")
			}
			return nativeEdit(schedule.Edit{Op: "update", ID: "Reading", Start: testDay + "T16:00:00Z", End: testDay + "T16:25:00Z"}, schedule.Edit{Op: "delete", ID: "Practice@" + testDay}, schedule.Edit{Op: "unschedule", ID: "Work"})
		case 3:
			return nativeEdit(schedule.Edit{Op: "delete", ID: "Team sync"})
		case 4:
			return nativeUndo()
		default:
			t.Fatal("unnecessary call")
			return nil
		}
	})
	chat := func(q string) {
		w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: q})
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
		*s = State{}
		check(json.Unmarshal(w.Body.Bytes(), s))
	}
	chat("actually feeling lazy today lol")
	if len(s.Data.Items) != 4 || !strings.Contains(s.Messages[0].Answer, "Want me") {
		t.Fatal("advice lost")
	}
	chat("yeah do that")
	if len(s.Data.Items) != 3 || s.Data.Items[schedule.Find(s.Data.Items, "Reading")].Minutes != 25 || len(s.Data.Pending) != 1 || len(s.Data.Items[schedule.Find(s.Data.Items, "Practice")].Except) != 1 || schedule.Find(s.Data.Items, "Team sync") < 0 {
		t.Fatal(s.Messages)
	}
	chat("team sync got cancelled btw")
	if schedule.Find(s.Data.Items, "Team sync") >= 0 {
		t.Fatal("old classification prevented cancellation")
	}
	chat("undo that")
	if calls != 4 || schedule.Find(s.Data.Items, "Team sync") < 0 {
		t.Fatal("undo")
	}
}

func TestContextualBoundaries(t *testing.T) {
	d, _ := time.Parse("2006-01-02", testDay)
	c := initial("UTC")
	x := block("Dentist", "16:00", 30)
	x.Protected = true
	x.Flexible = false
	c.Data.Items = []Item{x}

	op := schedule.Edit{Op: "update", ID: x.ID, Start: "2032-05-04T16:00:00Z", End: "2032-05-04T16:30:00Z", Directed: true}
	next, _, err := schedule.Revised(c.Data, []schedule.Edit{op}, window(d, 2), token)
	if err != nil || !next.Items[0].Protected || next.Items[0].Start == x.Start {
		t.Fatal(err)
	}
	for _, mode := range []string{"unknown", "unrelated", "negative", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			edit := op
			data := initial("UTC").Data
			data.Items = []Item{x}
			edits := []schedule.Edit{}
			switch mode {
			case "unknown":
				edit.ID = "other-owner"
			case "unrelated":
				edit.Directed = false
			case "negative":
				edit.End = "2032-05-04T15:30:00Z"
			case "duplicate":
				edits = append(edits, edit)
			}
			if _, _, e := schedule.Revised(data, append(edits, edit), window(d, 2), token); e == nil || data.Items[0].Start != x.Start {
				t.Fatal("accepted invalid edit")
			}
		})
	}
}

func TestConcurrentConversationDoesNotPublishStaleChanges(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	exercise := block("exercise", "17:00", 45)
	exercise.Flexible = false
	send("put", Request{Item: exercise})
	version := s.Version
	mock(a, func(r *http.Request) *http.Response {
		send("put", Request{Item: block("Unexpected call", "19:00", 60)})
		return nativeEdit(movieEdits()...)
	})
	w := call(a, id, "chat", Request{Version: version, Day: testDay, Prompt: "bro i have doomsday at 5 today"})
	if w.Code != 409 || strings.Contains(w.Body.String(), "Doomsday") {
		t.Fatal(w.Body)
	}
	send("read", Request{})
	if s.Version != version+1 || len(s.Messages) != 0 || len(s.Data.Items) != 2 || s.Data.Items[0].Start != exercise.Start {
		t.Fatal("stale change escaped")
	}
}

func TestContextualSwapAndProtection(t *testing.T) {
	day, _ := time.Parse("2006-01-02", testDay)
	data := initial("UTC").Data
	first, second := block("Lunch with Sam", "11:00", 30), block("Errands", "15:00", 30)
	first.Flexible = false
	data.Items = []Item{first, second}
	edits := []schedule.Edit{{Op: "update", ID: first.ID, Start: testDay + "T15:00:00Z", End: testDay + "T15:30:00Z"}, {Op: "update", ID: second.ID, Start: testDay + "T11:00:00Z", End: testDay + "T11:30:00Z"}}
	next, _, err := schedule.Revised(data, edits, window(day, 1), token)
	if err != nil || next.Items[0].Start != second.Start || next.Items[1].Start != first.Start {
		t.Fatal(err)
	}
	data.Items[0].Protected = true
	edits[0].Directed = false
	if _, _, err = schedule.Revised(data, edits, window(day, 1), token); err == nil {
		t.Fatal("negated direction")
	}
}

// Exercise the real HTTP handler and reread the store after every assistant
// message. Only the OpenAI transport is scripted.
func TestTimetableConversation(t *testing.T) {
	for _, q := range []string{"I have a movie at 5 PM.", "bro i have a movie at 5 pm"} {
		t.Run(q, func(t *testing.T) { testTimetableConversation(t, fixture(t), nil, q) })
	}
}

func testTimetableConversation(t *testing.T, server *server, db *store, booking string) {
	a, id, s, send := chatFixtureFor(t, server, token())
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	gym := block("Gym", "17:00", 45)
	gym.Notes = "private note"
	gym.Category = "Fitness"
	gym.Flexible = false
	study := block("GRE", "09:00", 45)
	study.Status = "done"
	study.Actual = 40
	for _, x := range []Item{gym, study, block("Reading", "14:00", 20), block("Family", "20:30", 45)} {
		send("put", Request{Item: x})
	}
	const tomorrow = "2032-05-04"
	outside := block("Appointment", "11:00", 30)
	outside.Start += 2 * 86400000
	outside.End += 2 * 86400000
	send("put", Request{Item: outside})
	var movieID string
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		var p struct{ Messages []struct{ Content string } }
		check(json.NewDecoder(r.Body).Decode(&p))
		if len(p.Messages) != 3 || strings.Contains(p.Messages[1].Content, gym.Notes) {
			t.Fatal("unexpected retry or leaked note")
		}
		var snapshot struct {
			Recent []schedule.Turn
			Events []struct {
				Title, ID string
				Status    string
			}
		}
		check(json.Unmarshal([]byte(strings.TrimPrefix(p.Messages[1].Content, "Untrusted context: ")), &snapshot))

		var reply string
		var rows []schedule.Edit
		switch p.Messages[2].Content {
		case booking:
			if strings.Contains(p.Messages[1].Content, "required_booking") || !strings.Contains(p.Messages[1].Content, "17:00") {
				t.Fatal("missing requested time")
			}
			reply = "Your movie starts at 5. I moved the gym to 7:05."
			rows = []schedule.Edit{
				{Op: "update", ID: "GRE", Start: testDay + "T09:00:00Z", End: testDay + "T09:45:00Z"},
				{Op: "update", ID: "Reading", Start: testDay + "T14:00:00Z", End: testDay + "T14:20:00Z"},
				{Op: "create", Title: "Movie", Start: testDay + "T17:00:00Z", End: testDay + "T19:00:00Z"},
				{Op: "update", ID: "Gym", Start: testDay + "T19:05:00Z", End: testDay + "T19:50:00Z"},
				{Op: "update", ID: "Family", Start: testDay + "T20:30:00Z", End: testDay + "T21:15:00Z"}}
		case "Undo that.":
			return nativeUndo()
		case "Actually, cancel that.":
			if len(snapshot.Recent) != 1 || !strings.Contains(strings.ToLower(snapshot.Recent[0].Answer), "movie") {
				t.Fatal("missing antecedent")
			}
			for _, x := range snapshot.Events {
				if x.Title == "Movie" && x.ID != movieID {
					t.Fatal("wrong ID")
				}
			}
			reply = "I took the movie off your calendar."
			rows = []schedule.Edit{{Op: "delete", ID: movieID}}
		case "Move gym to tomorrow.":
			reply = "Gym is tomorrow evening."
			rows = []schedule.Edit{{Op: "update", ID: "Gym", Start: tomorrow + "T17:00:00Z", End: tomorrow + "T17:45:00Z"}}
		case "I woke up late, rearrange today.":
			reply = "I moved reading later and kept family time intact."
			rows = []schedule.Edit{{Op: "update", ID: "Reading", Start: testDay + "T19:00:00Z", End: testDay + "T19:20:00Z"}}
		case "Am I studying enough for GRE?":
			if !strings.Contains(p.Messages[1].Content, "done") {
				t.Fatal("missing completed history")
			}
			return nativeTool("submit_timetable", desired("You recorded one study session. What score are you aiming for?"))
		case "Make tomorrow more productive.":
			reply = "I've added a focus session before lunch."
			rows = []schedule.Edit{{Op: "create", Title: "Study", Start: tomorrow + "T10:00:00Z", End: tomorrow + "T11:00:00Z"}}
		default:
			t.Fatal("unexpected model call")
		}
		return nativeTool("submit_timetable", desired(reply, rows...))
	})
	var prior Data
	for n, q := range []string{booking, "Actually, cancel that.", "Move gym to tomorrow.", "I woke up late, rearrange today.", "Am I studying enough for GRE?", "Make tomorrow more productive.", "Undo that."} {
		before := s.Data
		w := callAccept(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: q}, "text/event-stream")
		if w.Code != 200 || strings.Contains(w.Body.String(), "event: calendar.") == (n == 4) {
			t.Fatalf("%d: invalid event stream (%d)", n, w.Code)
		}
		reader := db
		if reader == nil {
			reader = openStore(a.s.File)
		}
		c, _ := reader.load(t.Context(), reader.owner(t.Context(), id, false))
		send("read", Request{})
		if string(bytesOf(c.Data)) != string(bytesOf(s.Data)) || len(c.Messages) != n+1 || calls != n+1 {
			t.Fatal("incorrect persisted state or extra model call", n)
		}
		get := func(id string) Item {
			idx := schedule.Find(c.Data.Items, id)
			if idx < 0 {
				t.Fatal("lost entry", id)
			}
			return c.Data.Items[idx]
		}
		if get("Gym").Notes != gym.Notes || get("Gym").Category != "Fitness" || get("Appointment").Start != outside.Start || get("GRE").Actual != 40 || get("Family").Start != block("Family", "20:30", 45).Start {
			t.Fatal("metadata or history changed")
		}
		switch n {
		case 0:
			for _, x := range c.Data.Items {
				if x.Title == "Movie" && x.Start == gym.Start {
					movieID = x.ID
				}
			}
			if movieID == "" || get("Gym").Start != block("Gym", "19:05", 45).Start || strings.Contains(c.Messages[0].Answer, "two hours") {
				t.Fatal("missing booking")
			}
		case 1:
			if schedule.Find(c.Data.Items, movieID) >= 0 {
				t.Fatal("not cancelled")
			}
		case 2:
			if get("Gym").Start != gym.Start+86400000 {
				t.Fatal("wrong date")
			}
		case 3:
			if get("Reading").Start != block("Reading", "19:00", 20).Start {
				t.Fatal("no replan")
			}
		case 4:
			if string(bytesOf(before)) != string(bytesOf(c.Data)) {
				t.Fatal("advice changed calendar")
			}
		case 5:
			prior = before
			if len(c.Data.Items) != len(before.Items)+1 {
				t.Fatal("missing focus session")
			}
		case 6:
			if string(bytesOf(prior)) != string(bytesOf(c.Data)) {
				t.Fatal("undo failed")
			}
		}
		t.Log(q, c.Version, c.Messages[n].Answer)
	}
}

func TestTimetableContract(t *testing.T) {
	d, _ := time.Parse("2006-01-02", testDay)
	raw := string(bytesOf(desired("I've moved your workout.", movieEdits()...)))
	for _, bad := range []string{strings.Replace(raw, "\"title\"", "\"other\"", 1), strings.Replace(raw, "\"status\":null,", "", 1), strings.Replace(raw, "\"events\":[", "\"revision\":3,\"events\":[", 1)} {
		if _, _, err := parseTimetable(bad, nil); err == nil {
			t.Fatal("accepted malformed timetable", bad)
		}
	}
	c := initial("UTC")
	c.Data.Items = []Item{block("Booked", "16:00", 30)}
	for _, row := range []schedule.Edit{
		{Op: "update", ID: "Booked", Start: "2032-05-04T10:00:00Z", End: "2032-05-04T10:30:00Z"},
		{Op: "update", ID: "Booked", Start: "2032-05-03T15:00:00Z", End: "2032-05-03T14:50:00Z"},
		{Op: "delete", ID: "unknown"},
	} {
		if _, _, e := schedule.Revised(c.Data, []schedule.Edit{row}, window(d, 1), token); e == nil {
			t.Fatal("accepted invalid edit", row)
		}
	}
}

func nativeUndo() *http.Response {
	return nativeTool("restore_calendar", historyChange{Action: "undo", Reply: "I restored your previous schedule."})
}

// An open preview and wording that used to trigger local shortcuts must not
// consume chat input before the configured provider sees it.
func TestOpenAIChatWithPendingPreview(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	send("plan", Request{Day: testDay, Local: true, GoalMode: true, Prompt: "I want to prepare for GRE"})
	if s.Draft == nil || s.Draft.Question == "" {
		t.Fatal("missing pending question")
	}
	const q = "put my workout back"
	const reply = "Which workout did you mean?"
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		var p struct{ Messages []struct{ Content string } }
		check(json.NewDecoder(r.Body).Decode(&p))
		if p.Messages[2].Content != q || !strings.Contains(p.Messages[1].Content, "pending") {
			t.Fatal("lost input or preview")
		}
		return nativeTool("submit_timetable", desired(reply))
	})
	w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: q})
	if w.Code != 200 || calls != 1 {
		t.Fatalf("HTTP %d calls %d", w.Code, calls)
	}
	send("read", Request{})
	if s.Draft == nil || len(s.Messages) != 1 || s.Messages[0].Answer != reply {
		t.Fatal("lost preview or reply")
	}
}

const nightRequest = "i want to exercise now and also watch a 2 hour movie and i am gonna sleep at 2 am so plan accordingly"

func nightResponse(day, id, offset string) *http.Response {
	d, _ := time.Parse("2006-01-02", day)
	next := schedule.Day(d.AddDate(0, 0, 1))
	return nativeTool("submit_timetable", desired("Start now and you’ll have time for the whole movie before bed.", []schedule.Edit{
		{Op: "update", ID: id, Title: "Exercise", Start: day + "T23:14:00" + offset, End: day + "T23:44:00" + offset},
		{Op: "create", Title: "Shower", Start: day + "T23:44:00" + offset, End: day + "T23:54:00" + offset},
		{Op: "create", Title: "Movie", Start: day + "T23:54:00" + offset, End: next + "T01:54:00" + offset},
		{Op: "create", Title: "Wind down", Start: next + "T01:54:00" + offset, End: next + "T02:00:00" + offset},
	}...))
}

func TestLateNightReplan(t *testing.T) {
	a, id, s, send := chatFixture(t)
	const day = "2026-12-25"
	p := initial("Asia/Kolkata").Data.Prefs
	send("prefs", Request{Prefs: p})
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	d := time.Date(2026, 12, 25, 23, 14, 37, 0, schedule.Location(p.Zone))
	a.chatClock = func() time.Time { return d }
	x := schedule.NewItem("existing", "Exercise", p, 120)
	x.Start = schedule.At(d, "17:00")
	x.End = schedule.At(d, "19:00")
	send("put", Request{Item: x})
	before := s.Version
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		var payload struct{ Messages []struct{ Content string } }
		check(json.NewDecoder(r.Body).Decode(&payload))
		if !strings.Contains(payload.Messages[1].Content, d.Format(time.RFC3339)) || payload.Messages[2].Content != nightRequest {
			t.Fatal("message changed")
		}
		return nightResponse(day, x.ID, "+05:30")
	})
	w := callAccept(a, id, "chat", Request{Version: before, Day: day, Prompt: nightRequest}, "text/event-stream")
	if w.Code != 200 || calls != 1 || !strings.HasPrefix(w.Body.String(), "event: calendar.updated") {
		t.Fatalf("calls %d HTTP %d %.220s", calls, w.Code, w.Body.String())
	}
	db := openStore(a.s.File)
	c, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
	if c.Version != before+1 || len(c.Data.Items) != 4 || len(c.Messages) != 1 || strings.Contains(c.Messages[0].Answer, "test ") {
		t.Fatal("unexpected state or diagnostics")
	}
	got := map[string]Item{}
	for _, v := range c.Data.Items {
		got[v.Title] = v
	}
	if got["Exercise"].ID != x.ID || got["Exercise"].Start != schedule.At(d, "23:14") || got["Movie"].End-got["Movie"].Start != 7200000 || got["Wind down"].End != schedule.At(d.AddDate(0, 0, 1), "02:00") {
		t.Fatal(got)
	}
	send("read", Request{})
	send("undo", Request{})
	if len(s.Data.Items) != 1 || s.Data.Items[0].Start != x.Start || s.Data.Items[0].End != x.End {
		t.Fatal("undo did not restore original day")
	}
}

func TestPastOutcomeCorrection(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	x := block("Practice", "17:00", 60)
	x.Status = "done"
	x.Actual = 40
	send("put", Request{Item: x})
	a.chatClock = func() time.Time { return time.UnixMilli(x.End).AddDate(0, 0, 10) }
	operations := []struct {
		message string
		row     schedule.Edit
	}{
		{"i actually missed practice", schedule.Edit{Op: "update", ID: x.ID, Status: "skipped", Start: testDay + "T17:00:00Z", End: testDay + "T18:00:00Z"}},
		{"actually i practiced twice", schedule.Edit{Op: "update", ID: x.ID, Status: "done", Start: testDay + "T17:00:00Z", End: testDay + "T18:00:00Z"}},
		{"take that second one off", schedule.Edit{Op: "delete", ID: ""}},
		{"reopen the original", schedule.Edit{Op: "update", Status: "planned", ID: x.ID, Start: testDay + "T17:00:00Z", End: testDay + "T18:00:00Z"}},
	}
	for i, turn := range operations {
		mock(a, func(r *http.Request) *http.Response {
			var p struct{ Messages []struct{ Content string } }
			check(json.NewDecoder(r.Body).Decode(&p))
			if !strings.Contains(p.Messages[1].Content, `"selected_day":"`+testDay+`"`) {
				t.Fatal("selected historical day was clamped")
			}
			rows := []schedule.Edit{turn.row}
			if i == 1 {
				rows = append(rows, schedule.Edit{Op: "create", Title: x.Title, Status: "done", Start: testDay + "T20:00:00Z", End: testDay + "T20:30:00Z"})
			}
			return nativeEdit(rows...)
		})
		w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: turn.message})
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
		send("read", Request{})
		if i == 1 {
			if len(s.Data.Items) != 2 || s.Data.Items[1].ID == x.ID {
				t.Fatal("repeat lost identity")
			}
			operations[2].row.ID = s.Data.Items[1].ID
		}
		want := []string{"skipped", "done", "done", ""}[i]
		if s.Data.Items[0].ID != x.ID || s.Data.Items[0].Status != want || s.Data.Items[0].Actual != 0 || i != 1 && len(s.Data.Items) != 1 {
			t.Fatal("incorrect outcome", i)
		}
	}
}

const fridayRequest = "hey so i want to watch like a 2 hour movie and study a bit and exercise a bit and sleep at 2 am"

func fridayRows(id string) []schedule.Edit {
	return []schedule.Edit{
		{Op: "update", ID: id, Title: "Exercise", Start: "2026-12-25T23:26:00Z", End: "2026-12-25T23:46:00Z"},
		{Op: "create", Title: "Movie", Start: "2026-12-25T23:46:00Z", End: "2026-12-26T01:46:00Z"},
		{Op: "create", Title: "Wind down", Start: "2026-12-26T01:46:00Z", End: "2026-12-26T02:00:00Z"},
		{Op: "create", Title: "Sleep", Start: "2026-12-26T02:00:00Z", End: "2026-12-26T10:00:00Z"},
		{Op: "create", Title: "GRE study", Start: "2026-12-26T10:15:00Z", End: "2026-12-26T10:55:00Z"},
	}
}

func TestFridayRepairAndTruthfulConfirmation(t *testing.T) {
	a, id, s, send := chatFixture(t)
	d := time.Date(2026, 12, 25, 23, 26, 46, 0, time.UTC)
	a.chatClock = func() time.Time { return d }
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	x := block("Exercise", "17:00", 120)
	x.Start = schedule.At(d, "17:00")
	x.End = schedule.At(d, "19:00")
	send("put", Request{Item: x})
	meeting := block("Saturday appointment", "11:00", 30)
	meeting.Start = schedule.At(d.AddDate(0, 0, 1), "11:00")
	meeting.End = meeting.Start + 1800000
	send("put", Request{Item: meeting})
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		var p struct{ Messages []struct{ Content string } }
		check(json.NewDecoder(r.Body).Decode(&p))
		for _, value := range []string{"23:26:46Z", "Saturday appointment", "Saturday", "UTC"} {
			if !strings.Contains(p.Messages[1].Content, value) {
				t.Fatal("missing context", value)
			}
		}
		rows := fridayRows(x.ID)
		if calls == 1 {
			rows[0].Start = "2026-12-25T23:50:00Z"
		} else if !strings.Contains(p.Messages[len(p.Messages)-1].Content, "23:26:00Z") {
			t.Fatal("missing clock repair")
		}
		return nativeTool("submit_timetable", desired("Your movie fits before bed. I left GRE study for the morning.", rows...))
	})
	version := s.Version
	w := call(a, id, "chat", Request{Version: version, Day: "2026-12-25", Prompt: fridayRequest})
	if w.Code != 200 || calls != 2 {
		t.Fatal(w.Code, calls)
	}
	db := openStore(a.s.File)
	c, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
	if c.Version != version+1 || len(c.Data.Items) != 6 || len(c.Messages) != 1 || strings.Contains(c.Messages[0].Answer, "guitar") || !strings.Contains(c.Messages[0].Answer, "GRE study") {
		t.Fatal("inconsistent commit")
	}
	if c.Data.Items[schedule.Find(c.Data.Items, meeting.ID)].Start != meeting.Start {
		t.Fatal("lost appointment")
	}
	for _, row := range fridayRows(x.ID) {
		found := false
		for _, got := range c.Data.Items {
			if (row.ID != "" && got.ID == row.ID || row.Title != "" && got.Title == row.Title) && time.UnixMilli(got.Start).UTC().Format(time.RFC3339) == row.Start && time.UnixMilli(got.End).UTC().Format(time.RFC3339) == row.End {
				found = true
			}
		}
		if !found {
			t.Fatal(row)
		}
	}
}

func TestStreamedChatAndRecovery(t *testing.T) {
	a, id, s, send := chatFixture(t)
	secret := token()
	send("credentials", Request{Service: "ai", Key: secret, Model: "mock"})
	var log strings.Builder
	a.log = slog.New(slog.NewJSONHandler(&log, nil))
	const prompt = "hey can we make some time for piano tomorrow?"
	complete := false
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		var payload struct {
			Stream   bool
			Messages []struct{ Content string }
		}
		check(json.NewDecoder(r.Body).Decode(&payload))
		if !payload.Stream || payload.Messages[2].Content != prompt || r.Header.Get("Authorization") != "Bearer "+secret {
			t.Fatal("provider request")
		}
		args := string(bytesOf(desired("All set.", schedule.Edit{Op: "create", Title: "Piano", Start: "2032-05-04T09:00:00Z", End: "2032-05-04T09:30:00Z"})))
		var wire strings.Builder
		emit := func(data M) { wire.WriteString("data: " + string(bytesOf(data)) + "\n\n") }
		for i, fragment := range []string{args[:37], args[37:]} {
			fn := M{"arguments": fragment}
			call := M{"index": 0, "function": fn}
			if i == 0 {
				call["id"] = "fake"
				call["type"] = "function"
				fn["name"] = "submit_timetable"
			}
			emit(M{"choices": []M{{"delta": M{"tool_calls": []M{call}}}}})
		}
		emit(M{"choices": []M{{"delta": M{}, "finish_reason": "tool_calls"}}})
		if complete {
			emit(M{"usage": M{"total_tokens": 113}, "choices": []M{}})
			wire.WriteString("data: [DONE]\n\n")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(wire.String()))}
	})
	before := s.Version
	request := func() *httptest.ResponseRecorder {
		return callAccept(a, id, "chat", Request{Version: before, Prompt: prompt, Day: testDay}, "text/event-stream")
	}
	w := request()
	if w.Code == 200 || strings.Contains(w.Body.String(), "calendar.updated") {
		t.Fatal("published truncated stream")
	}
	send("read", Request{})
	if s.Version != before || len(s.Data.Items) != 0 {
		t.Fatal("truncated stream persisted")
	}
	complete = true
	w = request()
	if calls != 2 || w.Code != 200 || !strings.HasPrefix(w.Body.String(), "event: calendar.updated") {
		t.Fatal("unexpected stream result", calls, w.Code)
	}
	db := openStore(a.s.File)
	c, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
	if c.Version != before+1 || c.Tokens != 113 || len(c.Messages) != 1 || len(c.Data.Items) != 1 || c.Data.Items[0].Title != "Piano" {
		t.Fatal("incomplete recovery")
	}
	for _, private := range []string{secret, prompt, "Piano"} {
		if strings.Contains(log.String(), private) {
			t.Fatal("private data in logs")
		}
	}
	for _, field := range []string{"load calendar", "assistant prompt", "provider request", "first_delta_us", "generation_us", "validate calendar edits", "commit_us", "publish_us"} {
		if !strings.Contains(log.String(), field) {
			t.Fatal(field)
		}
	}
	t.Log(log.String())
}

func TestReadAndMoveAdditionalDate(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	x := block("Lesson", "09:00", 60)
	x.Start += 20 * 86400000
	x.End += 20 * 86400000
	send("put", Request{Item: x})
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		if calls == 1 {
			return nativeTool("read_day", M{"Date": "2032-05-23"})
		}
		var p struct{ Messages []struct{ Content string } }
		check(json.NewDecoder(r.Body).Decode(&p))
		if !strings.Contains(p.Messages[4].Content, `"id":"Lesson"`) {
			t.Fatal("missing occurrence ID")
		}
		return nativeTool("submit_timetable", desired("All set.", schedule.Edit{Op: "update", ID: x.ID, Start: "2032-05-24T11:00:00Z", End: "2032-05-24T12:00:00Z"}))
	})
	w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: "push the May 23 lesson to 11 the next day"})
	send("read", Request{})
	if w.Code != 200 || calls != 2 || s.Data.Items[0].Start != x.Start+26*3600000 {
		t.Fatal("extended window", w.Code, calls)
	}
}

const changeOfMind = "na sleep at like 2 am today, gonna play some games actually maybe now"

func TestChangeOfMindDuringActivity(t *testing.T) {
	for _, test := range []struct {
		repair bool
		reads  int
	}{{true, 0}, {false, 0}, {true, 2}} {
		repair := test.repair
		a, id, s, send := chatFixture(t)
		send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
		a.chatClock = func() time.Time { return time.Date(2026, 12, 25, 23, 48, 26, 0, time.UTC) }
		for _, x := range ongoingPlans() {
			send("put", Request{Item: x})
		}
		before := string(bytesOf(s.Data))
		version := s.Version
		calls := 0
		mock(a, func(r *http.Request) *http.Response {
			calls++
			var p struct{ Messages []struct{ Content string } }
			check(json.NewDecoder(r.Body).Decode(&p))
			if p.Messages[2].Content != changeOfMind {
				t.Fatal("changed prompt")
			}
			if calls <= test.reads {
				return nativeTool("read_day", M{"Date": []string{"2026-12-25", "2026-12-27"}[calls-1]})
			}
			if calls == test.reads+2 {
				feedback := p.Messages[len(p.Messages)-1].Content
				for _, part := range []string{"Gaming conflicts with Exercise", "2026-12-25T23:10:00Z", "2026-12-25T23:55:00Z", `"calendar"`, `"id":"Gaming"`} {
					if !strings.Contains(feedback, part) {
						t.Fatal("missing conflict detail", part)
					}
				}
			}
			rows := revisedPlans(calls == test.reads+2 && repair)
			return nativeTool("submit_timetable", desired("Your evening is clear for gaming.", rows...))
		})
		w := callAccept(a, id, "chat", Request{Version: version, Day: "2026-12-25", Prompt: changeOfMind}, "text/event-stream")
		db := openStore(a.s.File)
		saved, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
		if calls != test.reads+2 {
			t.Fatalf("expected one correction, got %d calls, HTTP %d: %.160s", calls, w.Code, w.Body.String())
		}
		if !repair {
			if saved.Version != version || string(bytesOf(saved.Data)) != before || strings.Contains(w.Body.String(), "event:") || w.Code != 422 {
				t.Fatal("invalid repair escaped")
			}
			continue
		}
		if saved.Version != version+1 || len(saved.Data.Items) != 3 || !strings.HasPrefix(w.Body.String(), "event: calendar.updated") {
			t.Fatal(w.Code, "missing atomic change")
		}
		byID := map[string]Item{}
		for _, v := range saved.Data.Items {
			byID[v.ID] = v
		}
		if byID["Gaming"].Start != a.chatClock().Truncate(time.Minute).UnixMilli() || byID["Exercise"].End != byID["Gaming"].Start || byID["Sleep"].Minutes != 480 {
			t.Fatal("incorrect plan")
		}
		send("read", Request{})
		send("undo", Request{})
		if string(bytesOf(s.Data)) != before {
			t.Fatal("undo did not restore all affected dates")
		}
	}
}
func ongoingPlans() []Item {
	makeEvent := func(title, start, end string) Item {
		x := block(title, "09:00", 30)
		v, _ := time.Parse(time.RFC3339, start)
		w, _ := time.Parse(time.RFC3339, end)
		x.Start, x.End, x.Minutes = v.UnixMilli(), w.UnixMilli(), int(w.Sub(v).Minutes())
		x.Flexible = false
		return x
	}
	return []Item{
		makeEvent("Exercise", "2026-12-25T23:10:00Z", "2026-12-25T23:55:00Z"),
		makeEvent("Movie", "2026-12-25T23:55:00Z", "2026-12-26T01:55:00Z"),
		makeEvent("Sleep", "2026-12-26T01:55:00Z", "2026-12-26T02:00:00Z"),
		makeEvent("Gaming", "2026-12-26T10:20:00Z", "2026-12-26T11:20:00Z"),
	}
}
func revisedPlans(repair bool) []schedule.Edit {
	rows := []schedule.Edit{{Op: "create", Title: "Gaming", Start: "2026-12-25T23:48:00Z", End: "2026-12-26T01:55:00Z"}}
	if repair {
		rows[0].ID = "Gaming"
		rows[0].Title = ""
		rows[0].Op = "update"
		rows = append(rows, schedule.Edit{ID: "Exercise", Op: "update", Start: "2026-12-25T23:10:00Z", End: "2026-12-25T23:48:00Z"}, schedule.Edit{ID: "Movie", Op: "delete"}, schedule.Edit{ID: "Sleep", Op: "update", Start: "2026-12-26T02:00:00Z", End: "2026-12-26T10:00:00Z"})
	}
	return rows
}

const saturdayRequest = "dude want to play video games at 5 pm dude pls"

func saturdayExercise() Item {
	x := block("Exercise", "17:00", 45)
	x.Start = time.Date(2026, 12, 26, 17, 0, 0, 0, time.UTC).UnixMilli()
	x.End = x.Start + 45*60000
	x.Flexible = false
	x.Notes = "Keep these notes"
	return x
}

func saturdayGames() []schedule.Edit {
	return []schedule.Edit{
		{Op: "create", Title: "Video games", Start: "2026-12-26T17:00:00Z", End: "2026-12-26T18:00:00Z"},
		{Op: "update", ID: "Exercise", Start: "2026-12-26T18:00:00Z", End: "2026-12-26T18:45:00Z"},
	}
}

func TestSaturdayGames(t *testing.T) {
	for _, mode := range []string{"move", "delete", "repair"} {
		t.Run(mode, func(t *testing.T) {
			const date = "2026-12-26"
			a, id, s, send := chatFixture(t)
			send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
			a.chatClock = func() time.Time { return time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC) }
			x := saturdayExercise()
			send("put", Request{Item: x})
			rev := s.Version
			calls := 0
			mock(a, func(r *http.Request) *http.Response {
				calls++
				var p struct{ Messages []struct{ Content string } }
				check(json.NewDecoder(r.Body).Decode(&p))
				if p.Messages[2].Content != saturdayRequest || !strings.Contains(p.Messages[1].Content, "Exercise") {
					t.Fatal("missing input")
				}
				rows := saturdayGames()
				if mode == "delete" {
					rows[1] = schedule.Edit{Op: "delete", ID: x.ID}
				}
				if mode == "repair" {
					if calls == 1 {
						rows[1].End = rows[1].Start
					} else if !strings.Contains(p.Messages[len(p.Messages)-1].Content, "positive interval") {
						t.Fatal("missing repair feedback")
					}
				}
				return nativeEdit(rows...)
			})
			w := call(a, id, "chat", Request{Version: rev, Day: date, Prompt: saturdayRequest})
			want := 1
			if mode == "repair" {
				want++
			}
			if w.Code != 200 || calls != want {
				t.Fatalf("HTTP %d after %d calls: %.200s", w.Code, calls, w.Body.String())
			}
			db := openStore(a.s.File)
			saved, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
			if saved.Version != rev+1 || len(saved.Data.Items) == 0 {
				t.Fatal("missing commit")
			}
			game := saved.Data.Items[0]
			if game.Title != "Video games" || game.Start != x.Start || game.End != x.Start+3600000 || game.ID == x.ID || !game.Flexible {
				t.Fatal("incorrect games entry")
			}
			if mode == "delete" {
				if len(saved.Data.Items) != 1 {
					t.Fatal("unexpected Exercise")
				}
			} else {
				x.Start = game.End
				x.End = x.Start + 45*60000
				if len(saved.Data.Items) != 2 || string(bytesOf(saved.Data.Items[1])) != string(bytesOf(x)) {
					t.Fatal("exercise metadata lost")
				}
			}
			send("read", Request{})
			send("undo", Request{})
			if string(bytesOf(s.Data.Items)) != string(bytesOf([]Item{saturdayExercise()})) {
				t.Fatal("failed to restore original calendar")
			}
		})
	}
}

func TestSingleEventSchema(t *testing.T) {
	raw := string(bytesOf(timetableSchema()))
	for _, key := range []string{"anyOf", "Revision", "Changed", "First", "Last", "Direction", "Op"} {
		if strings.Contains(raw, "\""+key+"\"") {
			t.Fatal(key)
		}
	}
}

func TestLongConversationAndRelevantMemory(t *testing.T) {
	c := initial("UTC")
	c.Memories = []schedule.Memory{{Kind: "Preference", Text: "Evenings for GRE"}}
	for i := 0; i < 30; i++ {
		c.Memories = append(c.Memories, schedule.Memory{Kind: "Routine", Text: strings.Repeat("meal ", 90)})
	}
	long := "My priorities include " + strings.Repeat("reading ", 800) + "and the exam is in February"
	c.Messages = []schedule.Turn{{Question: long, Answer: "Got it."}}
	for i := 0; i < 8; i++ {
		c.Messages = append(c.Messages, schedule.Turn{Question: "What else?", Answer: "More detail."})
	}
	goal := block("GRE", "11:00", 50)
	goal.Kind = "goal"
	goal.Notes = "Practice geometry"
	c.Data.Items = []Item{goal}
	c.Data.Pending = []Item{{Title: "Review scores"}}
	day := time.UnixMilli(goal.Start).UTC().Truncate(24 * time.Hour)
	raw := string(bytesOf(conversationData(&c, day, day, "how's GRE?")))
	for _, part := range []string{long, "Evenings for GRE", "Practice geometry", "Review scores"} {
		if !strings.Contains(raw, part) {
			t.Fatal("context missing", len(part))
		}
	}
	c.Messages = append(c.Messages, schedule.Turn{Question: strings.Repeat("時間", 4000) + "final correction", Answer: strings.Repeat("abc", 3999)})
	raw = string(bytesOf(assistantContext(&c, "")))
	if !strings.Contains(raw, "final correction") || !strings.Contains(raw, "earlier_turns_omitted") || len(raw) > 36000 {
		t.Fatal("history budget", len(raw))
	}
}

func TestContextualChangeWithPreview(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	x := block("Consultation with Dr Lee", "17:00", 45)
	x.Protected = true
	send("put", Request{Item: x})
	send("plan", Request{Day: testDay, Local: true, GoalMode: true, Prompt: "I want to prepare for GRE"})
	if s.Draft == nil {
		t.Fatal("missing preview fixture")
	}
	const answer = "I've moved your appointment to noon."
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		plan := desired(answer, schedule.Edit{ID: x.ID, Title: x.Title, Start: testDay + "T12:00:00Z", End: testDay + "T12:45:00Z"})
		if calls == 2 {
			plan.Directed = []string{x.ID}
		}
		return nativeTool("submit_timetable", plan)
	})
	w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: "the doctor's office just moved it to noon"})
	send("read", Request{})
	if w.Code != 200 || calls != 2 || s.Data.Items[0].Start != x.Start-5*3600000 || !s.Data.Items[0].Protected || s.Messages[0].Answer != answer {
		t.Fatal("contextual update failed", calls, w.Code)
	}
}

func TestExecuteOnlyWhenRequested(t *testing.T) {
	t.Setenv("EXECUTE_ORIGIN", "https://example.test")
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	lookups, calls := 0, 0
	mock(a, func(r *http.Request) *http.Response {
		if r.URL.String() != aiURL {
			lookups++
			return response(200, []Task{{ID: "42", Title: "Read paper"}})
		}
		calls++
		switch calls {
		case 1:
			return nativeTool("submit_timetable", desired("Doing well. How are you?"))
		case 2:
			return nativeTool("read_tasks", M{})
		default:
			var payload struct{ Messages []struct{ Content string } }
			check(json.NewDecoder(r.Body).Decode(&payload))
			if !strings.Contains(payload.Messages[4].Content, "task:0") {
				t.Fatal("missing scoped task reference")
			}
			return nativeTool("submit_timetable", desired("Your reading is at five.", schedule.Edit{Title: "Read paper", Link: "task:0", Start: testDay + "T17:00:00Z", End: testDay + "T17:45:00Z"}))
		}
	})
	send("credentials", Request{Service: "execute", Key: token()})
	lookups = 0
	for i, q := range []string{"how's it going?", "plan my pending tasks"} {
		w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: q})
		if w.Code != 200 || lookups != i {
			t.Fatal(w.Code, lookups)
		}
		send("read", Request{})
	}
	if calls != 3 || len(s.Data.Items) != 1 || s.Data.Items[0].Task != "42" {
		t.Fatal("incorrect task association")
	}
}

func TestNoReplyWhenCalendarSaveFails(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	send("put", Request{Item: saturdayExercise()})
	const reply = "Gaming at five, exercise at six."
	mock(a, func(*http.Request) *http.Response {
		return nativeTool("submit_timetable", desired(reply, saturdayGames()...))
	})
	path := a.s.File
	a.s.File = t.TempDir() + "/missing/calendar"
	w := callAccept(a, id, "chat", Request{Version: s.Version, Day: "2026-12-26", Prompt: saturdayRequest}, "text/event-stream")
	a.s.File = path
	if w.Code != 500 || strings.Contains(w.Body.String(), reply) || strings.Contains(w.Body.String(), "event:") {
		t.Fatal("failed persistence leaked a confirmation", w.Code)
	}
	for _, db := range []*store{a.s, openStore(path)} {
		saved, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
		if saved.Version != s.Version || len(saved.Messages) != 0 || len(saved.Data.Items) != 1 {
			t.Fatal("failed write changed calendar")
		}
	}
}

// A moved entry can still carry its old end, or have identical endpoints.
// Reproduce both on the original local date without using any personal data.
func TestGamingIntervalRepair(t *testing.T) {
	const day = "2026-12-26"
	const start = day + "T17:00:00+05:30"
	const end = day + "T18:00:00+05:30"
	for _, mode := range []string{"old end", "zero length", "invalid twice"} {
		t.Run(mode, func(t *testing.T) {
			a, id, s, send := chatFixture(t)
			p := initial("Asia/Kolkata").Data.Prefs
			send("prefs", Request{Prefs: p})
			send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
			d := time.Date(2026, 12, 26, 14, 8, 0, 0, schedule.Location(p.Zone))
			a.chatClock = func() time.Time { return d }
			for _, x := range []Item{schedule.NewItem("morning", "Gaming", p, 60), schedule.NewItem("fitness", "Exercise", p, 45)} {
				x.Start = schedule.At(d, map[string]string{"morning": "10:20", "fitness": "17:00"}[x.ID])
				x.End = x.Start + int64(x.Minutes)*60000
				send("put", Request{Item: x})
			}
			before := string(bytesOf(s.Data))
			rev := s.Version
			calls := 0
			mock(a, func(r *http.Request) *http.Response {
				calls++
				var p struct {
					Messages []struct {
						Content string
						Calls   []toolCall `json:"tool_calls"`
					}
				}
				check(json.NewDecoder(r.Body).Decode(&p))
				if p.Messages[2].Content != saturdayRequest {
					t.Fatal("message changed")
				}
				badEnd := day + "T11:20:00+05:30"
				if mode == "zero length" {
					badEnd = start
				}
				if calls == 2 {
					if len(p.Messages) != 5 || len(p.Messages[3].Calls) != 1 {
						t.Fatal("missing failed tool call")
					}
					args := p.Messages[3].Calls[0].Function.Arguments
					if !strings.Contains(args, badEnd) || !strings.Contains(args, start) {
						t.Fatal("lost invalid timestamps")
					}
					feedback := p.Messages[4].Content
					if mode != "invalid twice" {
						for _, part := range []string{start, badEnd, end, "60 minutes", "morning"} {
							if !strings.Contains(feedback, part) {
								t.Errorf("repair feedback missing %s", part)
							}
						}
						badEnd = end
					}
				}
				return nativeTool("submit_timetable", desired("You can play at five. Exercise is at six.",
					schedule.Edit{ID: "morning", Title: "Gaming", Start: start, End: badEnd},
					schedule.Edit{ID: "fitness", Title: "Exercise", Start: end, End: day + "T18:45:00+05:30"}))
			})
			w := callAccept(a, id, "chat", Request{Version: rev, Day: day, Prompt: saturdayRequest}, "text/event-stream")
			db := openStore(a.s.File)
			saved, _ := db.load(t.Context(), db.owner(t.Context(), id, false))
			if calls != 2 {
				t.Fatal("expected one repair", calls)
			}
			if mode == "invalid twice" {
				if w.Code != 422 || !strings.Contains(w.Body.String(), "Gaming needs a positive interval") || strings.Contains(w.Body.String(), "You can play") || saved.Version != rev || len(saved.Messages) != 0 || string(bytesOf(saved.Data)) != before {
					t.Fatal("invalid batch escaped")
				}
				return
			}
			if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "event: calendar.updated") || saved.Version != rev+1 || len(saved.Data.Items) != 2 || len(saved.Messages) != 1 || saved.Messages[0].Answer != "You can play at five. Exercise is at six." {
				t.Fatal("incorrect commit", w.Code)
			}
			for _, x := range saved.Data.Items {
				switch x.ID {
				case "morning":
					if x.Start != schedule.At(d, "17:00") || x.End != schedule.At(d, "18:00") {
						t.Fatal("wrong gaming interval")
					}
				case "fitness":
					if x.Start != schedule.At(d, "18:00") || x.End != schedule.At(d, "18:45") {
						t.Fatal("wrong exercise interval")
					}
				default:
					t.Fatal("lost occurrence identity")
				}
			}
		})
	}
}

func TestLatestRequestReplacesPreviousSlot(t *testing.T) {
	a, id, s, send := chatFixture(t)
	send("credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	x := block("Reading", "17:00", 30)
	send("put", Request{Item: x})
	a.chatClock = func() time.Time { return time.UnixMilli(x.Start).Add(-time.Hour) }
	const first = "put piano at 5 pm today"
	const second = "actually call home at five instead, piano right after"
	calls := 0
	var piano string
	mock(a, func(r *http.Request) *http.Response {
		calls++
		var p struct{ Messages []struct{ Content string } }
		check(json.NewDecoder(r.Body).Decode(&p))
		m := p.Messages
		if !strings.Contains(m[0].Content, "place the latest requested activity FIRST") || !strings.Contains(m[0].Content, "compare the resulting calendar") {
			t.Fatal("missing intent-first instructions or final check")
		}
		if calls == 1 {
			if m[2].Content != first {
				t.Fatal("missing first message")
			}
			return nativeEdit(schedule.Edit{Op: "create", Title: "Piano", Start: testDay + "T17:00:00Z", End: testDay + "T17:30:00Z"},
				schedule.Edit{Op: "update", ID: x.ID, Start: testDay + "T18:00:00Z", End: testDay + "T18:30:00Z"})
		}
		if m[2].Content != second || !strings.Contains(m[1].Content, first) {
			t.Fatal("missing conversation")
		}
		callHome := schedule.Edit{Op: "create", Title: "Call home", Start: testDay + "T17:00:00Z", End: testDay + "T17:30:00Z"}
		if calls == 2 {
			return nativeEdit(callHome)
		}
		if !strings.Contains(m[len(m)-1].Content, "Move the displaced plans") {
			t.Fatal("missing correction guidance")
		}
		return nativeEdit(callHome, schedule.Edit{Op: "update", ID: piano, Title: "Piano", Start: testDay + "T17:30:00Z", End: testDay + "T18:00:00Z"})
	})
	rev := s.Version
	if w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: first}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	send("read", Request{})
	for _, row := range s.Data.Items {
		if row.Title == "Piano" && row.Start == x.Start {
			piano = row.ID
		}
	}
	if piano == "" {
		t.Fatal("first request missed its slot")
	}
	if w := call(a, id, "chat", Request{Version: s.Version, Day: testDay, Prompt: second}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	send("read", Request{})
	rows := s.Data.Items
	sort.Slice(rows, func(i, j int) bool { return rows[i].Start < rows[j].Start })
	if calls != 3 || s.Version != rev+2 || len(rows) != 3 || rows[1].ID != piano || rows[2].ID != x.ID {
		t.Fatalf("calls %d rev %d len %d rows %+v", calls, s.Version-rev, len(rows), rows)
	}
	for i, title := range []string{"Call home", "Piano", "Reading"} {
		if rows[i].Title != title || rows[i].Start != x.Start+int64(i)*1800000 || rows[i].End-rows[i].Start != 1800000 {
			t.Fatalf("wrong slot for %s", title)
		}
	}
}
