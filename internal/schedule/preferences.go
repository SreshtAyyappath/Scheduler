package schedule

import (
	"regexp"
	"sync"
	"time"
	_ "time/tzdata"
)

var zones sync.Map

func Location(z string) *time.Location {
	if l, ok := zones.Load(z); ok {
		return l.(*time.Location)
	}
	l, e := time.LoadLocation(z)
	require(z != "" && e == nil && z != "Local", "Invalid time zone")
	zones.Store(z, l)
	return l
}

var ClockRE = regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$")

func Day(t time.Time) string { return t.Format("2006-01-02") }
func At(d time.Time, h string) int64 {
	t, e := time.ParseInLocation("2006-01-02 15:04", Day(d)+" "+h, d.Location())
	require(e == nil, "Invalid time")
	return t.UnixMilli()
}
func local(ms int64, l *time.Location) time.Time { return time.UnixMilli(ms).In(l) }
func (p Preferences) Validate() {
	Location(p.Zone)
	require(p.Categories != nil, "Categories must be an object")
	for _, h := range []string{p.Wake, p.Sleep, p.Office, p.Close, p.Study, p.Exercise, p.Lunch} {
		require(ClockRE.MatchString(h), "Invalid time")
	}
	require(p.Wake < p.Sleep && p.Office < p.Close && p.Session >= 5 && p.Session <= 1440 && p.Max > 0 && p.Max <= 1440 && min(p.Meal, p.Buffer, p.Break) >= 0 && max(p.Meal, p.Buffer, p.Break) <= 240 && (p.First == 0 || p.First == 1), "Check daytime hours and minute limits")
	for _, i := range p.Categories {
		require(i >= 0 && i < 9, "Invalid colour")
	}
}
func bounds(p Preferences, x Item, d time.Time) (int64, int64) {
	a, b := At(d, p.Wake), At(d, p.Sleep)
	if x.Work {
		a = max(a, At(d, p.Office))
		b = min(b, At(d, p.Close))
	}
	if x.From != "" {
		a = max(a, At(d, x.From))
	}
	if x.To != "" {
		b = min(b, At(d, x.To))
	}
	if x.Deadline != "" && Day(d) > x.Deadline {
		b = 0
	}
	return a, b
}
