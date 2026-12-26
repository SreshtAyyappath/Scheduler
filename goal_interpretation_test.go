package main

import (
	"encoding/json"
	"net/http"
	"scheduler/internal/schedule"
	"testing"
	"time"
)

func TestMixedGoalPreview(t *testing.T) {
	a := fixture(t)
	id := signup(t, a, "planner")
	var s State
	send := func(op string, b Request) {
		t.Helper()
		b.Version = s.Version
		w := call(a, id, op, b)
		if w.Code != 200 {
			t.Fatal(op, w.Body)
		}
		s = State{}
		check(json.Unmarshal(w.Body.Bytes(), &s))
	}
	send("read", Request{})
	day := "2032-03-01"
	q := "I have my GRE next month, work on weekdays, want to exercise five times a week, finish my university applications and have some free time every evening."
	send("plan", Request{Local: true, Day: day, Prompt: q})
	if s.Draft.Question == "" || call(a, id, "accept", Request{Version: s.Version}).Code == 200 {
		t.Fatal("unresolved question accepted")
	}
	send("plan", Request{Day: day, Answer: "Skip"})
	if len(s.Draft.Ideas) != 5 || len(s.Data.Items) != 0 || len(s.Data.Prefs.Categories) != 0 {
		t.Fatal("preview changed data or missed goals", s.Draft)
	}
	gym := s.Draft.Ideas[2].Item
	if gym.Frequency != 5 || gym.Split || s.Draft.Ideas[0].Item.Deadline != "" {
		t.Fatal("inferred an unsupported constraint")
	}
	gym.Minutes = 40
	old := s.Version
	send("revise", Request{ID: gym.ID, Item: gym})
	if call(a, id, "accept", Request{Version: old}).Code != 409 {
		t.Fatal("accepted outdated preview")
	}
	count := 0
	for _, x := range s.Draft.Changes {
		if x.Goal == gym.ID {
			count++
			if x.Minutes != 40 {
				t.Fatal("old duration")
			}
		}
	}
	if count != 5 {
		t.Fatal("weekly frequency", count)
	}
	send("accept", Request{})
	if len(s.Data.Items) < 10 || s.Draft != nil {
		t.Fatal("missing approved changes")
	}
	send("undo", Request{})
	if len(s.Data.Items) != 0 || len(s.Data.Prefs.Categories) != 0 {
		t.Fatal("partial undo")
	}
}

func TestModelSuggestions(t *testing.T) {
	a := fixture(t)
	c := initial("UTC")
	p := c.Data.Prefs
	q := "I want to read more and exercise daily"
	result := localGoals(q, "", p)
	result.Suggestions[0].Deadline = "2032-03-02"
	result.Suggestions[0].From = "22:00"
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		return response(200, M{"choices": []M{{"message": M{"content": string(bytesOf(result))}}}})
	})
	tasks := func(string) []Task { return []Task{{ID: "88", Title: "Ship release"}} }
	a.propose(t.Context(), "a", "plan", Request{Day: "2032-03-01", GoalMode: true, Prompt: q}, &c, map[string]string{"ai": seal("a", "ai", token()), "execute": "linked"}, tasks)
	x := c.Draft.Ideas[0].Item
	if x.Deadline != "" || x.From != "" {
		t.Fatal("invented hard constraints")
	}
	a.revise(t.Context(), &c, Request{ID: x.ID}, tasks, true)
	if len(c.Draft.Ideas) != 1 || calls != 1 {
		t.Fatal("revision should reuse intent")
	}
	found := false
	for _, v := range c.Draft.Changes {
		if v.Task == "88" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing Execute task")
	}
	var raw M
	check(json.Unmarshal(bytesOf(result), &raw))
	raw["Suggestions"].([]any)[0].(M)["ID"] = "existing-id"
	rejects(t, func() { parseIntent(string(bytesOf(raw))) })
}

func TestRoutineConflict(t *testing.T) {
	c := initial("UTC")
	p := c.Data.Prefs
	now := time.Date(2031, 12, 12, 1, 0, 0, 0, time.UTC)
	d := time.Date(2032, 1, 5, 0, 0, 0, 0, time.UTC)
	x := schedule.NewItem("existing", "Fixed", p, 60)
	x.Start = schedule.At(d, "10:00")
	x.End = schedule.At(d, "11:00")
	x.Flexible = false
	c.Data.Items = []Item{x}
	q := "I want to score 330 in GRE by the end of January and work on weekdays"
	result := localGoals(q, "", p)
	ideas := ideasFor(result, p, q, d, now)
	c.Draft = c.BuildPreview(t.Context(), ideas, nil, result.Intent, schedule.Day(d), now.UnixMilli())
	if len(c.Draft.Ideas) != 1 || c.Draft.Ideas[0].Item.Deadline != "2032-01-31" || len(c.Draft.Warnings) == 0 {
		t.Fatal("missing conflict or incorrect target", c.Draft)
	}
	if next := c.Apply(now.UnixMilli()); next.Items[0].Start != x.Start {
		t.Fatal("moved protected event")
	}
}

func TestWeekBoundaryWithAppointment(t *testing.T) {
	c := initial("UTC")
	p := c.Data.Prefs
	d := time.Date(2032, 3, 5, 0, 0, 0, 0, time.UTC)
	q := "Call at 09:00 until 09:30 and exercise five times a week"
	result := localGoals(q, "", p)
	ideas := ideasFor(result, p, q, d, d)
	c.Draft = c.BuildPreview(t.Context(), ideas, nil, result.Intent, schedule.Day(d), d.UnixMilli())
	next := c.Apply(d.UnixMilli())
	if len(c.Draft.Changes) != 5 || next.Items[0].Flexible || next.Items[0].Minutes != 30 {
		t.Fatal("unexpected mixed week", c.Draft)
	}
}
