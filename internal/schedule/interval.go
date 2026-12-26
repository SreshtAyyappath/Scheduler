package schedule

import "sort"

// Interval is half-open, in epoch milliseconds. Adjacent events may meet at an endpoint.
type Interval struct{ Start, End int64 }

func (i Interval) Intersect(j Interval) (Interval, bool) {
	v := Interval{max(i.Start, j.Start), min(i.End, j.End)}
	return v, v.Start < v.End
}
func (i Interval) Conflicts(j Interval) bool { _, ok := i.Intersect(j); return ok }

// Merge consumes its scratch slice, coalescing adjacent or overlapping reservations.
func Merge(spans []Interval) []Interval {
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	out := spans[:0]
	for _, s := range spans {
		if s.End <= s.Start {
			continue
		}
		if n := len(out); n > 0 && out[n-1].End >= s.Start {
			out[n-1].End = max(out[n-1].End, s.End)
		} else {
			out = append(out, s)
		}
	}
	return out
}

// Subtract returns the gaps within a window. The caller supplies merged reservations.
func (w Interval) Subtract(reserved []Interval) []Interval {
	gaps := make([]Interval, 0, len(reserved)+1)
	for _, r := range reserved {
		if p, ok := w.Intersect(r); ok {
			if w.Start < p.Start {
				gaps = append(gaps, Interval{w.Start, p.Start})
			}
			w.Start = p.End
		}
	}
	if w.Start < w.End {
		gaps = append(gaps, w)
	}
	return gaps
}
