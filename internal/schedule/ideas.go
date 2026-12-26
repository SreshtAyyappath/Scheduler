package schedule

import (
	"context"
	"maps"
	"strings"
	"time"
)

// An idea is a proposed new record, never an update to an existing commitment.
// Activities are one-off jobs. Only their feasible blocks become calendar data.
type Idea struct {
	Purpose                     string
	Item                        Item
	Requirement, Why, Milestone string
}

func (c *Calendar) WithIdeas(ideas []Idea, now, lo, hi int64) Data {
	d := c.Data
	d.Items = append([]Item{}, d.Items...)
	d.Prefs.Categories = maps.Clone(d.Prefs.Categories)
	if d.Prefs.Categories == nil {
		d.Prefs.Categories = map[string]int{}
	}
	for _, idea := range ideas {
		x := idea.Item
		require(Find(d.Items, x.ID) < 0 && x.Task == "" && x.Goal == "" && x.Source == "" && x.Status == "" && !x.Paused, "Invalid proposed record")
		if x.Kind == "activity" {
			x.Kind = "goal"
			x.Repeat = "daily"
			x.Validate()
			continue
		}
		x.Validate()
		require(x.Kind == "goal" || x.Kind == "event" && !x.Flexible && !x.AllDay, "Invalid proposed commitment")
		if x.Kind == "event" {
			require(x.Start >= now && x.Start >= lo && x.Start < hi && x.End <= hi, "This commitment is outside the preview. Choose a future time.")
			require(x.Repeat == "" || x.Until != "" && x.Until <= Day(local(hi-1, Location(x.Zone))), "Routine exceeds preview")
			require(commitmentIssue(d, x, lo, hi, now) == "", "Commitment conflicts with another event or falls outside waking hours")

		}
		if x.Kind == "goal" {
			if idea.Requirement != "" && idea.Requirement != x.Notes {
				x.Notes = idea.Requirement + "\n" + x.Notes
			}
			if idea.Milestone != "" {
				x.Notes += "\nFirst step · " + idea.Milestone
			}
		}
		if x.Category != "" {
			if _, ok := d.Prefs.Categories[x.Category]; !ok {
				d.Prefs.Categories[x.Category] = x.Color
			}
		}
		d.Items = append(d.Items, x)
	}
	return d
}

// Check a complete series against retained commitments. Flexible slots
// are released separately and validated again after repair.
func commitmentIssue(d Data, x Item, lo, hi, now int64) string {
	if x.Start < lo || x.Start >= hi || x.Start < now {
		return "the requested time is in the past or outside the preview. Choose a later date"
	}
	occurrences := Occurrences(x, lo, hi)
	if len(occurrences) == 0 {
		return "no matching date"
	}
	p := d.Prefs
	for _, v := range occurrences {
		date := local(v.Start, Location(p.Zone))
		if v.Start < now || v.Start < At(date, p.Wake) || v.End > At(date, p.Sleep) || v.End > hi {
			return "it crosses your sleep or preview boundary. Try an earlier start or a shorter duration"
		}
		for _, other := range d.Items {
			gap := int64(p.Buffer) * minute
			if len(Occurrences(other, v.Start-gap, v.End+gap)) > 0 {
				if other.Status != "" || other.Start < now {
					return other.Title + " is already completed or underway. Please choose another time"
				}
				return other.Title + " is protected on " + Day(date) + ". Which should take priority? Change the requested time here, or discard this preview and explicitly edit the protected event first"
			}
		}
	}
	return ""
}

// Rebuild against a scratch calendar. A failed revision never alters saved data.
func (c *Calendar) BuildPreview(ctx context.Context, ideas []Idea, tasks []Task, intent Intent, start string, now int64) *Proposal {
	p := c.Data.Prefs
	d, e := time.ParseInLocation("2006-01-02", start, Location(p.Zone))
	require(e == nil, "Invalid date")
	today := local(now, d.Location())
	if Day(d) < Day(today) {
		d = midnight(today)
	}
	if intent.Tomorrow {
		d = midnight(today).AddDate(0, 0, 1)
	}
	lo, hi := d.UnixMilli(), d.AddDate(0, 0, intent.Days).UnixMilli()
	var extras []Item
	var accepted []Idea
	var warnings []string
	pending := Data{Prefs: p, Pending: c.Data.Pending}
	var eligible, anchors []Item
	var blocked []Idea
	active := map[string]bool{}
	for _, task := range tasks {
		active[task.ID] = task.Completed == ""
	}
	for _, x := range c.Data.Items {
		if movable(x, active, intent, lo, hi, now) {
			eligible = append(eligible, x)
		} else {
			pending.Items = append(pending.Items, x)
		}
	}
	protected := pending
	protected.Items = append([]Item{}, pending.Items...)
	for _, idea := range ideas {
		x := idea.Item
		duplicate := false
		for _, v := range pending.Items {
			if (x.Kind == "goal" || x.Kind == "event" && v.Start == x.Start) && v.Kind == x.Kind && strings.EqualFold(v.Title, x.Title) {
				duplicate = true
				break
			}
		}
		for _, t := range tasks {
			if t.Completed == "" && strings.EqualFold(t.Title, x.Title) {
				duplicate = true
			}
		}
		if duplicate {
			warnings = append(warnings, "Kept your existing "+x.Title+".")
			continue
		}
		if x.Kind == "activity" {
			extras = append(extras, x)
		} else {
			if x.Kind == "event" {
				x.Validate()
				if reason := commitmentIssue(pending, x, lo, hi, now); reason != "" {
					note := "I couldn’t place " + x.Title + " because " + reason + "."
					if x.Repeat == "" && x.Start >= now && x.Start < hi {
						date := local(x.Start, Location(p.Zone))
						for _, window := range freeTimes(c.Data, date, now, x.Minutes) {
							note += " Open time: " + window + "."
							break
						}
					}
					warnings = append(warnings, note)
					blocked = append(blocked, idea)
					continue
				}
				anchors = append(anchors, x)
			}
			pending.Items = append(pending.Items, x)
		}
		accepted = append(accepted, idea)
	}
	scratch := Calendar{Data: protected}
	data := scratch.WithIdeas(accepted, now, lo, hi)
	data.Items = append(data.Items, eligible...)
	var r *Proposal
	switch {
	case len(ideas) > 0 && len(accepted) == 0:
		r = &Proposal{WindowStart: lo, WindowEnd: hi, Day: Day(d), Changes: []Item{}}
	case len(anchors) > 0 || len(c.Rules.Skip) > 0 || len(c.Rules.Tomorrow) > 0 || c.Rules.Rest || c.Rules.Late || len(extras) > 0:
		r = repairPlan(ctx, data, tasks, intent, start, now, extras, eligible, anchors, c.Rules)
	default:
		r = plan(ctx, data, tasks, intent, start, now, extras, nil)
	}
	r.Blocked = blocked
	r.Ideas = accepted
	r.Warnings = append(warnings, r.Warnings...)
	if len(anchors) > 0 && len(r.Changes) == 0 {
		r.Reasons = nil
	}
	return r
}
