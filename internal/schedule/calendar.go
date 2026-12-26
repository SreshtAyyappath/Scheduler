package schedule

import (
	"strings"
	"time"
)

const minute int64 = 60000

type Task struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Completed string `json:"completed_at"`
	Updated   string `json:"updated_at"`
}

type Intent struct {
	Days, Minutes                    int
	Title, From, To, Protect, Remove string
	Tomorrow, Light, Carry, Split    bool
}
type Item struct {
	Source, ID, Title, Notes, Kind, Category, Zone, Repeat, Until, Status, Task, Goal, From, To, Preferred, Deadline string
	Except                                                                                                           []string
	Start, End                                                                                                       int64
	Color, Priority, Min, Minutes, Actual, Frequency                                                                 int
	Protected, Flexible, Split, AllDay, Paused, Work                                                                 bool
}
type Preferences struct {
	Zone, Wake, Sleep, Office, Close, Study, Exercise, Lunch string
	Meal, Break, Buffer, Max, Session, First                 int
	Twelve                                                   bool
	Categories                                               map[string]int
}
type Data struct {
	Pending []Item
	Items   []Item
	Prefs   Preferences
}
type Unscheduled struct {
	ActivityID, Title, Code string
	Minutes                 int
}
type Turn struct {
	Question, Answer string
	Tools, Changes   []string
	Revision         int
}
type Proposal struct {
	SkipGoals                 []string
	Blocked                   []Idea
	Deferred                  []string
	Conversation              []Turn
	Preferences               []string
	Later                     []string
	Ideas                     []Idea
	Question, Request         string
	GoalMode, Local, Adjusted bool

	Unscheduled               []Unscheduled
	FocusLimit                int
	WindowStart, WindowEnd    int64
	TaskVersion               string
	Changes                   []Item
	Remove, Reasons, Warnings []string
	Day                       string
}
type Memory struct{ ID, Kind, Text string }
type Calendar struct {
	Archives     map[string][]Turn
	Continuation []string
	Redo         *Data
	Messages     []Turn
	Memories     []Memory
	Rules        Rules
	Recipe       Intent
	Data         Data
	Undo         *Data
	Draft        *Proposal
	Version      int
	Model        string
	Tokens       int
}

func Initial(z, model string) Calendar {
	if z == "" {
		z = "UTC"
	}
	Location(z)
	return Calendar{Model: model, Data: Data{nil, []Item{}, Preferences{z, "07:00", "23:00", "09:00", "18:00", "08:00", "17:00", "13:00", 30, 10, 5, 360, 60, 1, false, map[string]int{}}}}
}

func (x Item) Validate() {
	require(x.ID != "" && len(x.ID) <= 100 && len(strings.TrimSpace(x.Title)) > 0 && len(x.Title) <= 9000 && x.Color >= 0 && x.Color < 9 && x.Priority >= 1 && x.Priority <= 5 && x.Actual >= 0, "Check title, priority and colour")
	Location(x.Zone)
	require(x.Kind == "event" || x.Kind == "goal" || x.Kind == "task", "Unknown item")
	require(x.Status == "" || x.Status == "done" || x.Status == "skipped", "Invalid status")
	require(x.Actual <= 10080, "Invalid actual duration")
	require(len(x.Except) < 2000, "Too many exceptions")
	if x.Kind == "goal" {
		require(x.Repeat == "daily" || x.Repeat == "weekly", "Select a goal frequency")
	}
	require(x.Repeat == "" || x.Repeat == "daily" || x.Repeat == "weekly" || x.Repeat == "weekdays", "Unknown recurrence")
	for _, v := range []string{x.Until, x.Deadline} {
		if v != "" {
			_, e := time.Parse("2006-01-02", v)
			require(e == nil, "Invalid date")
		}
	}
	for _, h := range []string{x.From, x.To, x.Preferred} {
		require(h == "" || ClockRE.MatchString(h), "Invalid window")
	}
	require(x.From == "" || x.To == "" || x.From < x.To, "Check scheduling window")
	require(x.Min >= 1 && x.Min <= 1440 && x.Minutes >= 1 && x.Minutes <= 10080 && x.Frequency >= 1 && x.Frequency <= 7, "Invalid duration or frequency")
	if x.Kind == "event" {
		require(x.Start%minute == 0 && x.End%minute == 0, "Use whole minutes")
		require(x.End <= x.Start+10080*minute, "Events can span up to seven days")
		require(x.Start > 0 && x.End > x.Start && x.End < 253402300800000, "End must follow start")
	}
}
func Find(a []Item, id string) int {
	for i, v := range a {
		if v.ID == id {
			return i
		}
	}
	return -1
}
func Put(a []Item, x Item) []Item {
	if i := Find(a, x.ID); i >= 0 {
		a[i] = x
		return a
	}
	return append(a, x)
}
func Without(a []Item, id string) []Item {
	b := make([]Item, 0, len(a))
	for _, v := range a {
		if v.ID != id {
			b = append(b, v)
		}
	}
	return b
}

// The immutable preference map and exception lists are shared until replaced.
func (c *Calendar) Backup() {
	c.Redo = nil
	d := c.Data
	d.Items = append([]Item{}, d.Items...)
	c.Undo = &d
}

type Violation string

func (e Violation) Error() string { return string(e) }
func require(ok bool, detail string) {
	if !ok {
		panic(Violation(detail))
	}
}
