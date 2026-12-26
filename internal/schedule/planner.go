package schedule

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type job struct {
	x           Item
	first, last int
}

func Plan(ctx context.Context, data Data, tasks []Task, intent Intent, start string, now int64) *Proposal {
	return plan(ctx, data, tasks, intent, start, now, nil, nil)
}
func plan(ctx context.Context, data Data, tasks []Task, intent Intent, start string, now int64, extras []Item, repairing *repair) *Proposal {
	p := data.Prefs
	require(intent.Days >= 1 && intent.Days <= 7, "Invalid horizon")
	// Sequence numbers are local to a proposal. Skip existing IDs on replanning.
	ids := make(map[string]bool)
	for i := range data.Items {
		if id := data.Items[i].ID; strings.HasPrefix(id, "plan-") {
			ids[id] = true
		}
	}
	for _, x := range data.Pending {
		ids[x.ID] = true
	}
	seq := 0
	nextID := func() string {
		for {
			seq++
			id := "plan-" + start + "-" + strconv.Itoa(seq)
			if !ids[id] {
				ids[id] = true
				return id
			}
		}
	}

	l := Location(p.Zone)
	d, e := time.ParseInLocation("2006-01-02", start, l)
	require(e == nil, "Invalid date")
	if Day(d) < Day(local(now, l)) {
		d = local(now, l)
	}
	if intent.Tomorrow {
		d = local(now, l).AddDate(0, 0, 1)
	}
	days := intent.Days
	r := &Proposal{Day: Day(d), Changes: []Item{}, Reasons: []string{"Fixed commitments and completed blocks stay in place. Higher priority and earlier deadlines go first."}}
	var rules Rules
	if repairing != nil {
		rules = repairing.rules
	}
	if intent.Light {
		p.Max = max(1, p.Max/2)
		r.Reasons = append(r.Reasons, "Reduced the focus budget by half.")
	}
	lo := At(d, "00:00")
	hi := At(d.AddDate(0, 0, days), "00:00")
	r.FocusLimit = p.Max
	r.WindowStart = lo
	r.WindowEnd = hi
	var busy []Item
	var jobs []job
	active := map[string]bool{}
	for _, t := range tasks {
		active[t.ID] = t.Completed == ""
	}
	for i := range data.Items {
		x := data.Items[i]
		if x.Kind == "goal" && slices.Contains(rules.Skip, x.ID) && !contains(x.Except, r.Day) {
			r.SkipGoals = append(r.SkipGoals, x.ID)
		}
		if x.Kind != "event" {
			continue
		}
		if movable(x, active, intent, lo, hi, now) && (repairing == nil || repairing.release[x.ID]) {
			if slices.Contains(rules.Skip, x.ID) {
				r.Remove = append(r.Remove, x.ID)
				continue
			}
			if strings.EqualFold(x.Title, intent.Remove) {
				r.Remove = append(r.Remove, x.ID)
				continue
			}
			x.Minutes = int((x.End - x.Start) / minute)
			j := job{x, 0, days - 1}
			// Keep a previously counted session in its original goal day.
			if x.Goal != "" {
				for i := 0; i < days; i++ {
					if Day(d.AddDate(0, 0, i)) == Day(local(x.Start, l)) {
						j.first = i
						j.last = i
						break
					}
				}
			}
			if slices.Contains(rules.Tomorrow, x.ID) {
				j.first = 1
				j.last = 1
			}
			jobs = append(jobs, j)
			continue
		}
		busy = append(busy, Occurrences(x, lo-86400000, hi+86400000)...)
		carryYesterday := intent.Carry && x.End <= lo && x.Start >= At(d.AddDate(0, 0, -1), "00:00")
		missed := rules.Late && x.Start >= lo && x.End <= now
		if (carryYesterday && x.Goal == "" || missed) && !x.AllDay && x.Flexible && x.Repeat == "" && x.Status == "" && x.Task == "" {
			already := false
			for _, existing := range data.Items {
				if existing.Source == x.ID {
					already = true
					break
				}
			}
			if already {
				continue
			}
			x.Source = x.ID
			x.ID = nextID()
			x.Minutes = int((x.End - x.Start) / minute)
			x.Start = 0
			jobs = append(jobs, job{x, 0, days - 1})
		}
	}
	sort.SliceStable(busy, func(i, j int) bool { return busy[i].Start < busy[j].Start })
	for i, x := range busy {
		if i == 0 {
			continue
		}
		if x.Start < hi && x.End > lo && x.Start < busy[i-1].End && len(r.Warnings) < 32 {
			r.Warnings = append(r.Warnings, "Existing overlap · "+busy[i-1].Title+" / "+x.Title)
		}
	}
	counts := data
	if len(rules.Tomorrow) > 0 {
		counts.Items = slices.Clone(data.Items)
		for i, x := range counts.Items {
			if x.Kind == "event" && x.Goal != "" && slices.Contains(rules.Tomorrow, x.ID) {
				counts.Items[i].Start = At(d.AddDate(0, 0, 1), "00:00")
				counts.Items[i].End = counts.Items[i].Start + x.End - x.Start
				if Day(local(x.Start, l)) == Day(d) {
					rules.Skip = append(rules.Skip, x.Goal)
					r.SkipGoals = append(r.SkipGoals, x.Goal)
				}
			}
		}
	}
	jobs = append(jobs, goalJobs(counts, d, days, r, nextID, rules)...)
	jobs = append(jobs, taskJobs(data, tasks, now, days, nextID)...)
	for _, x := range data.Pending {
		if Find(data.Items, x.ID) < 0 {
			jobs = append(jobs, job{x, 0, days - 1})
		}
	}
	for _, x := range extras {
		first := 0
		if slices.Contains(rules.Tomorrow, x.ID) {
			first = 1
		}
		jobs = append(jobs, job{x, first, days - 1})
	}
	if intent.Title != "" {
		x := NewItem(nextID(), intent.Title, p, intent.Minutes)
		x.Priority = 5
		x.From = intent.From
		x.To = intent.To
		x.Split = intent.Split
		jobs = append(jobs, job{x, 0, days - 1})
	}
	require(len(jobs) <= 1000, "Planning limit reached. Narrow the horizon.")
	sort.SliceStable(jobs, func(i, j int) bool {
		x, y := jobs[i].x, jobs[j].x
		if repairing != nil {
			if repairing.direct[x.ID] != repairing.direct[y.ID] {
				return repairing.direct[x.ID]
			}
			if (x.Start > 0) != (y.Start > 0) {
				return x.Start > 0
			}
		}
		if x.Priority != y.Priority {
			return x.Priority > y.Priority
		}
		if x.Deadline != y.Deadline {
			return x.Deadline+"~" < y.Deadline+"~"
		}
		return x.ID < y.ID
	})
	// Reserve original slots until each move succeeds, preventing failed moves from causing overlaps.
	for _, j := range jobs {
		if repairing == nil && j.x.Start > 0 {
			busy = append(busy, j.x)
		}
	}
	for _, j := range jobs {
		x := j.x
		old := busy
		if repairing == nil && x.Start > 0 {
			busy = Without(busy, x.ID)
		}
		x.Kind = "event"
		x.Flexible = true
		x.Repeat = ""
		x.Until = ""
		x.Except = nil
		remaining := x.Minutes
		var pieces []Item
		reason := "NO_WINDOW"
		for remaining > 0 {
			if ctx.Err() != nil {
				panic(ctx.Err())
			}
			candidate := x
			if repairing != nil && x.Start > 0 && (!repairing.direct[x.ID] || x.Preferred == "") {
				candidate.Preferred = local(x.Start, l).Format("15:04")
			}
			chosen, why := choose(p, candidate, busy, d, j.first, j.last, now, remaining)
			chosen.Preferred = x.Preferred
			reason = why
			if chosen.ID == "" {
				break
			}
			if len(pieces) > 0 {
				chosen.ID = nextID()
			}
			pieces = append(pieces, chosen)
			busy = append(busy, chosen)
			remaining -= chosen.Minutes
		}
		if remaining > 0 {
			busy = old
			r.Unscheduled = append(r.Unscheduled, Unscheduled{activityID(x), x.Title, reason, x.Minutes})
			if repairing != nil && x.Start > 0 {
				r.Deferred = append(r.Deferred, x.ID)
				r.Warnings = append(r.Warnings, fmt.Sprintf("I couldn’t fit %s (%d min) around your commitments and rest. Accepting takes it off this schedule and leaves it for a later plan.", x.Title, x.Minutes))
			} else {
				r.Warnings = append(r.Warnings, fmt.Sprintf("I couldn’t fit %s (%d min). Try a shorter session or another day.", x.Title, x.Minutes))
			}
			continue
		}
		if len(pieces) == 1 && pieces[0].Start == j.x.Start && pieces[0].End == j.x.End {
			continue
		}
		if len(pieces) > 1 {
			r.Reasons = append(r.Reasons, fmt.Sprintf("%s split into %d sessions to fit available time.", x.Title, len(pieces)))
		}
		r.Changes = append(r.Changes, pieces...)
	}
	if len(r.Changes) == 0 && len(r.Remove) == 0 && len(jobs) == 0 {
		r.Reasons = append(r.Reasons, "No changes to suggest. Add a goal, a flexible event or a pending task.")
	}
	return r
}
func Matches(a, b string) bool {
	return b != "" && strings.Contains(strings.ToLower(a), strings.ToLower(b))
}
func NewItem(id, title string, p Preferences, n int) Item {
	return Item{ID: id, Title: title, Zone: p.Zone, Color: 1, Minutes: n, Min: min(n, 15), Flexible: true, Priority: 3, Frequency: 1, Kind: "event"}
}
