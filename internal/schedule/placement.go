package schedule

import "time"

func activityID(x Item) string {
	if x.Goal != "" {
		return "goal:" + x.Goal
	}
	if x.Task != "" {
		return "task:" + x.Task
	}
	return x.ID
}
func midnight(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, d.Location())
}
func dailyMinutes(x Item, d time.Time) int64 {
	start := midnight(d)
	return overlapMinutes(x, Interval{start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli()})
}
func overlapMinutes(x Item, day Interval) int64 {
	if i, ok := day.Intersect(Interval{x.Start, x.End}); ok {
		return (i.End - i.Start) / minute
	}
	return 0
}

type availability struct {
	windows []Interval
	used    int
}

func available(p Preferences, x Item, d time.Time, busy []Item, now int64) availability {
	a, b := bounds(p, x, d)
	w := Interval{max(a, now+minute), b}
	var taken []Interval
	start := midnight(d)
	day := Interval{start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli()}
	used := 0
	if p.Meal > 0 {
		meal := At(d, p.Lunch)
		taken = append(taken, Interval{meal, meal + int64(p.Meal)*minute})
	}
	for i := range busy {
		y := &busy[i]
		gap := p.Buffer
		if y.Flexible {
			gap = max(gap, p.Break)
			used += int(overlapMinutes(*y, day))
		}
		span := Interval{y.Start - int64(gap)*minute, y.End + int64(gap)*minute}
		if w.Conflicts(span) {
			taken = append(taken, span)
		}
	}
	return availability{w.Subtract(Merge(taken)), used}
}

// Never strand a remainder below the smallest useful session.
func sessionSize(x Item, left, capacity, preferred int) int {
	if left < x.Min || capacity < x.Min {
		return 0
	}
	if !x.Split {
		if left <= capacity {
			return left
		}
		return 0
	}
	n := min(left, capacity, max(x.Min, preferred))
	if left-n > 0 && left-n < x.Min {
		if left <= capacity {
			return left
		}
		n = left - x.Min
	}
	if n < x.Min {
		return 0
	}
	return n
}

const grid = 5 * minute

func ceilGrid(n int64) int64 { return (n + grid - 1) / grid * grid }
func preference(p Preferences, x Item, d time.Time) int64 {
	if x.Preferred != "" {
		return At(d, x.Preferred)
	}
	if Matches(x.Title, "study") {
		return At(d, p.Study)
	}
	if Matches(x.Title, "gym") {
		return At(d, p.Exercise)
	}
	return At(d, p.Wake)
}

// Penalties are expressed in equivalent minutes. Hard feasibility has already
// been established before these context and fragmentation costs are considered.
func penalty(candidate Item, w Interval, pref int64, dayOffset, used int, busy []Item) int64 {
	dist := max(candidate.Start-pref, pref-candidate.Start) / minute
	cost := dist + int64(180*dayOffset+used/2-2*candidate.Minutes)
	for _, gap := range []int64{candidate.Start - w.Start, w.End - candidate.End} {
		if gap > 0 && gap < 15*minute {
			cost += 10
		}
	}
	for i := range busy {
		y := &busy[i]
		if y.End <= candidate.Start && candidate.Start-y.End <= 20*minute {
			if candidate.Category != "" && candidate.Category != y.Category {
				cost += 10
			}
			if candidate.Source == y.ID || candidate.Goal != "" && candidate.Goal == y.Goal || candidate.Task != "" && candidate.Task == y.Task {
				cost -= 15
			}
		}
	}
	return cost
}
func choose(p Preferences, x Item, busy []Item, d time.Time, first, last int, now int64, left int) (Item, string) {
	reason := "NO_WINDOW"
	if left < x.Min {
		return Item{}, "BELOW_MINIMUM"
	}
	var best Item
	bestCost := int64(1 << 62)
	for i := first; i <= last; i++ {
		date := d.AddDate(0, 0, i)
		if x.Deadline != "" && Day(date) > x.Deadline {
			if i == first {
				reason = "DEADLINE"
			}
			break
		}
		free := available(p, x, date, busy, now)
		if p.Max-free.used < x.Min {
			reason = "FOCUS_LIMIT"
			continue
		}
		pref := preference(p, x, date)
		for _, w := range free.windows {
			lo := ceilGrid(w.Start)
			cap := min(p.Max-free.used, int((w.End-lo)/minute))
			n := sessionSize(x, left, cap, p.Session)
			if n == 0 {
				reason = "INSUFFICIENT_CONTIGUOUS_TIME"
				continue
			}
			duration := int64(n) * minute
			hi := (w.End - duration) / grid * grid
			nearest := min(hi, max(lo, (pref+grid/2)/grid*grid))
			for _, t := range [3]int64{lo, nearest, hi} {
				v := x
				v.Start = t
				v.End = t + duration
				v.Minutes = n
				cost := penalty(v, w, pref, i, free.used, busy)
				if cost < bestCost || cost == bestCost && v.Start < best.Start {
					best = v
					bestCost = cost
				}
			}
		}
	}
	return best, reason
}
