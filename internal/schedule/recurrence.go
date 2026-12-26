package schedule

func contains(a []string, s string) bool {
	for _, v := range a {
		if s == v {
			return true
		}
	}
	return false
}
func Occurrences(x Item, lo, hi int64) []Item {
	if x.Kind != "event" || x.Start >= hi {
		return nil
	}
	if x.Repeat == "" {
		if x.End > lo {
			return []Item{x}
		}
		return nil
	}
	l := Location(x.Zone)
	first := local(x.Start, l)
	last := local(x.End, l)
	out := []Item{}
	offset := max(0, int((lo-x.End)/86400000)-2)
	for ; ; offset++ {
		t := first.AddDate(0, 0, offset)
		if t.UnixMilli() >= hi || x.Until != "" && Day(t) > x.Until {
			break
		}
		if x.Repeat == "weekly" && offset%7 != 0 || x.Repeat == "weekdays" && (t.Weekday() == 0 || t.Weekday() == 6) || contains(x.Except, Day(t)) {
			continue
		}
		v := x
		v.Start = t.UnixMilli()
		v.End = last.AddDate(0, 0, offset).UnixMilli()
		if v.End <= v.Start {
			v.End = v.Start + x.End - x.Start
		}
		if v.End > lo {
			out = append(out, v)
		}
	}
	return out
}
