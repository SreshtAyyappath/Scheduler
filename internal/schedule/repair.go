package schedule

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Rules belong to one draft. They are never global preferences.
type Rules struct {
	Skip, Tomorrow []string
	Rest, Late     bool
}
type repair struct {
	rules   Rules
	release map[string]bool
	direct  map[string]bool
}

func movable(x Item, active map[string]bool, intent Intent, lo, hi, now int64) bool {
	return x.Kind == "event" && !x.Protected && x.Flexible && !x.AllDay && x.Repeat == "" && x.Status == "" && x.Start >= max(lo, now) && x.End <= hi && (x.Task == "" || active[x.Task]) && !Matches(x.Title, intent.Protect)
}

func clockLabel(ms int64, p Preferences) string {
	if p.Twelve {
		return local(ms, Location(p.Zone)).Format("3:04 PM")
	}
	return local(ms, Location(p.Zone)).Format("15:04")
}

// Rebuild the candidate against the original records. Existing IDs remain
// present for goal and task accounting even when their slots are released.
func repairPlan(ctx context.Context, data Data, tasks []Task, intent Intent, start string, now int64, extras, eligible []Item, anchors []Item, rules Rules) *Proposal {
	p := data.Prefs
	direct := map[string]bool{}
	var others []Item
	gap := int64(p.Buffer) * minute
	for _, x := range eligible {
		for _, a := range anchors {
			if len(Occurrences(a, x.Start-gap, x.End+gap)) > 0 {
				direct[x.ID] = true
				break
			}
		}
		if slices.Contains(rules.Tomorrow, x.ID) || slices.Contains(rules.Skip, x.ID) || rules.Rest || rules.Late {
			direct[x.ID] = true
		}
		if !direct[x.ID] {
			others = append(others, x)
		}
	}
	run := func(release map[string]bool) *Proposal {
		return plan(ctx, data, tasks, intent, start, now, extras, &repair{rules, release, direct})
	}
	best := run(direct)
	// Prefer preserving every unaffected block. If that fails, free one
	// additional slot at a time, then allow a full horizon repack.
	if len(best.Deferred) > 0 || len(best.Unscheduled) > 0 && len(extras) > 0 {
		score := func(r *Proposal) [4]int {
			lost := 0
			for _, id := range r.Deferred {
				if i := Find(data.Items, id); i >= 0 {
					lost += data.Items[i].Priority
				}
			}
			moves, dist := 0, 0
			for _, x := range r.Changes {
				if i := Find(data.Items, x.ID); i >= 0 {
					moves++
					delta := int((x.Start - data.Items[i].Start) / minute)
					dist += max(delta, -delta)
				}
			}
			return [4]int{lost, len(r.Unscheduled), moves, dist}
		}
		for i := 0; i <= min(len(others), 8) && len(others) > 0; i++ {
			check := map[string]bool{}
			for id := range direct {
				check[id] = true
			}
			if i < min(len(others), 8) {
				check[others[i].ID] = true
			} else {
				for _, x := range others {
					check[x.ID] = true
				}
			}
			candidate := run(check)
			a, b := score(candidate), score(best)
			if slices.Compare(a[:], b[:]) < 0 {
				best = candidate
			}
		}
	}
	for _, x := range best.Changes {
		if i := Find(data.Items, x.ID); i >= 0 {
			best.Reasons = append(best.Reasons, fmt.Sprintf("Move %s from %s to %s on %s.", x.Title, clockLabel(data.Items[i].Start, p), clockLabel(x.Start, p), local(x.Start, Location(p.Zone)).Format("Mon 2 Jan")))
		}
	}
	return best
}

func (r *Proposal) Actionable() bool {
	if r == nil || r.Question != "" || len(r.Blocked) > 0 {
		return false
	}
	if len(r.SkipGoals)+len(r.Changes)+len(r.Remove)+len(r.Deferred) > 0 {
		return true
	}
	for _, v := range r.Ideas {
		if v.Item.Kind != "activity" {
			return true
		}
	}
	return false
}

func (r *Proposal) Summary() string {
	if r.Question != "" {
		return r.Question
	}
	var lines []string
	for _, v := range r.Ideas {
		if v.Item.Kind == "event" {
			lines = append(lines, v.Item.Title+" · "+v.Why)
		}
	}
	for _, line := range r.Reasons {
		if strings.HasPrefix(line, "Move ") {
			lines = append(lines, line)
		}
	}
	lines = append(lines, r.Warnings...)
	if len(lines) == 0 {
		if !r.Actionable() {
			return "I couldn’t find a change that fits. Try another time or a shorter session."
		}
		return fmt.Sprintf("I’ve prepared a preview with %d calendar changes. Review it before accepting.", len(r.Changes)+len(r.Ideas))
	}
	return strings.Join(lines[:min(len(lines), 6)], " ")
}

func goalSkipped(x Item, rules Rules, day, start time.Time) bool {
	return Day(day) == Day(start) && slices.Contains(rules.Skip, x.ID)
}

func FreeTimes(data Data, d time.Time, now int64) []string { return freeTimes(data, d, now, 5) }
func freeTimes(data Data, d time.Time, now int64, n int) []string {
	p := data.Prefs
	var busy []Item
	for _, x := range data.Items {
		busy = append(busy, Occurrences(x, At(d, "00:00")-86400000, At(d, "00:00")+172800000)...)
	}
	var out []string
	for _, w := range available(p, Item{}, d, busy, now).windows {
		if w.End-ceilGrid(w.Start) >= int64(n)*minute {
			out = append(out, clockLabel(ceilGrid(w.Start), p)+"–"+clockLabel(w.End, p))
		}
	}
	return out
}

// A selective undo only restores changed, future flexible blocks. It cannot
// dislodge an unrelated booking or rewind a completed activity.
func (c *Calendar) RestoreActivity(target string, now int64) string {
	require(c.Undo != nil && c.Draft == nil, "There’s no matching change to restore.")
	matches := func(x Item) bool {
		return x.Kind == "event" && x.Start >= now && x.Status == "" && !x.Protected && x.Flexible && x.Repeat == "" && !x.AllDay && (Matches(x.Title, target) || target == "gym" && (Matches(x.Title, "exercise") || Matches(x.Title, "workout")))
	}
	next := c.Data
	next.Items = slices.Clone(next.Items)
	changed := false
	for _, x := range c.Data.Items {
		if x.Kind == "goal" && target == "gym" && (Matches(x.Title, "gym") || Matches(x.Title, "exercise") || Matches(x.Title, "workout")) {
			if i := Find(c.Undo.Items, x.ID); i >= 0 && !slices.Equal(x.Except, c.Undo.Items[i].Except) {
				x.Except = c.Undo.Items[i].Except
				next.Items = Put(next.Items, x)
				changed = true
			}
		}
		if !matches(x) {
			continue
		}
		idx := Find(c.Undo.Items, x.ID)
		if idx >= 0 && c.Undo.Items[idx].Start == x.Start && c.Undo.Items[idx].End == x.End {
			continue
		}
		if idx >= 0 && !matches(c.Undo.Items[idx]) {
			continue
		}
		next.Items = Without(next.Items, x.ID)
		changed = true
	}
	for _, x := range c.Undo.Items {
		if !matches(x) || Find(next.Items, x.ID) >= 0 {
			continue
		}
		var busy []Item
		for _, v := range next.Items {
			busy = append(busy, Occurrences(v, x.Start-86400000, x.End+86400000)...)
		}
		require(fits(next.Prefs, x, busy, now), "That time is now occupied. Pick a new time or undo the entire change.")
		next.Pending = Without(next.Pending, x.ID)
		next.Items = append(next.Items, x)
		changed = true
	}
	require(changed, "That activity didn’t change in the last revision.")
	c.Backup()
	c.Data = next
	return "Reversed just that activity and kept the other changes."
}
