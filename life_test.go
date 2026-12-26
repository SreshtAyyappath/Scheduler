package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"scheduler/internal/schedule"
	"strings"
	"testing"
	"time"
)

func lifeText(t *testing.T) string {
	b, e := os.ReadFile("testdata/life.txt")
	if e != nil {
		t.Fatal(e)
	}
	return strings.TrimSpace(string(b))
}
func TestLifeRequest(t *testing.T) {
	q := lifeText(t)
	a := fixture(t)
	id := signup(t, a, "life")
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
	send("plan", Request{Prompt: q, GoalMode: true, Local: true, Day: "2032-05-03"})
	if s.Draft.Question == "" || s.Draft.Request != q {
		t.Fatal("missing question or original")
	}
	send("plan", Request{Day: s.Draft.Day, Answer: "probably late January"})
	if len(s.Draft.Ideas) != 6 {
		t.Fatal("unexpected group count", len(s.Draft.Ideas))
	}
	for i, title := range []string{"GRE preparation", "Focused office work", "Exercise", "Time together", "Gaming", "Reading"} {
		if s.Draft.Ideas[i].Item.Title != title {
			t.Fatal("wrong group", i)
		}
	}
	if s.Draft.Request != q || len(s.Draft.Conversation) != 1 || s.Draft.Ideas[0].Item.Deadline != "" || len(s.Data.Items) > 0 {
		t.Fatal("unsafe preview")
	}
	if !strings.Contains(s.Draft.Ideas[5].Requirement, "operating systems") {
		t.Fatal("missing topic")
	}
	send("accept", Request{})
	if len(s.Data.Items) <= 6 {
		t.Fatal("missing scheduled sessions")
	}
	send("undo", Request{})
	if len(s.Data.Items) != 0 {
		t.Fatal("undo failed")
	}

}

func TestNaturalTiming(t *testing.T) {
	now := time.Date(2032, 1, 31, 22, 0, 0, 0, schedule.Location("Asia/Kolkata"))
	for text, want := range map[string]string{
		"It’s booked for February 29th, 2032": "2032-02-29", "in six weeks": "2032-03-13", "in a month": "2032-02-29",
		"probably late January": "", "around February 28": "", "not sure yet": "", "I haven't booked it": "", "tomorrow": "2032-02-01", "February 31": "",
	} {
		if got := naturalDate(text, now); got != want {
			t.Errorf("%s got %s want %s", text, got, want)
		}
	}
	if softTiming("probably next month", now) != "February 2032" {
		t.Fatal("soft month")
	}
}
func TestLifeBatches(t *testing.T) {
	p := initial("UTC").Data.Prefs
	var topics []string
	for i := 0; i < 80; i++ {
		topics = append(topics, fmt.Sprintf("Study topic %d", i))
	}
	q := strings.Join(topics, ", ")
	result := localGoals(q, "", p)
	later := stageWork(&result)
	if len(result.Suggestions) <= 10 || len(later) == 0 || len(result.Suggestions)+len(later) != 80 {
		t.Fatal("lost or rejected topics")
	}
	part, tail := providerPart(q, 800)
	if len(tail) == 0 || strings.Join(append([]string{part}, tail...), "\n") != strings.Join(topics, "\n") {
		t.Fatal("lost provider topics")
	}
	r := localGoals("Practice drawing, I prefer mornings", "", p)
	localPreferences(&r, p)
	if len(r.Suggestions) != 1 || r.Suggestions[0].Preferred != p.Study || len(r.Preferences) != 1 {
		t.Fatal("preference became a job")
	}
}
func TestConversationContext(t *testing.T) {
	a := fixture(t)
	c := initial("UTC")
	q := "I want to prepare for GRE and read books"
	answers := []string{"", "in six weeks", "evenings"}
	questions := []string{"When is the GRE?", "When would you like to read?", ""}
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		raw, _ := io.ReadAll(r.Body)
		for _, want := range []string{q, answers[calls], answers[min(calls, 1)]} {
			if !strings.Contains(string(raw), want) {
				t.Fatalf("lost context on turn %d", calls)
			}
		}
		result := localGoals(q, "Skip", c.Data.Prefs)
		result.Question = questions[calls]
		calls++
		return response(200, M{"choices": []M{{"message": M{"content": string(bytesOf(result))}}}})
	})
	keys := map[string]string{"ai": seal("a", "ai", token())}
	for i, answer := range answers {
		b := Request{GoalMode: true, Day: schedule.Day(time.Now().UTC()), Prompt: q, Answer: answer}
		if i > 0 {
			b.Prompt = "dropped"
			b.Local = true
		}
		a.propose(t.Context(), "a", "plan", b, &c, keys, nil)
	}
	if c.Draft.Request != q || len(c.Draft.Conversation) != 2 || len(c.Draft.Ideas) != 2 || c.Draft.Ideas[0].Item.Deadline == "" {
		t.Fatal("lost clarification")
	}
}
