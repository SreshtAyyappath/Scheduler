package schedule

import (
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestEndpointsAndLeapDay(t *testing.T) {
	if (Interval{0, 10}).Conflicts(Interval{10, 20}) {
		t.Fatal("adjacency is not overlap")
	}
	got := Interval{0, 20}.Subtract(Merge([]Interval{{12, 13}, {-1, 2}, {1, 4}, {8, 12}, {19, 30}}))
	if !reflect.DeepEqual(got, []Interval{{4, 8}, {13, 19}}) {
		t.Fatal(got)
	}
	d := time.Date(2032, 2, 28, 23, 30, 0, 0, time.UTC)
	x := Item{Start: d.UnixMilli(), End: d.Add(time.Hour).UnixMilli(), Kind: "event", Repeat: "daily", Zone: "UTC", Except: []string{"2032-02-29"}}
	occ := Occurrences(x, At(d.AddDate(0, 0, 1), "00:00"), At(d.AddDate(0, 0, 2), "00:00"))
	if len(occ) != 1 || occ[0].Start != x.Start {
		t.Fatalf("midnight carry %v", occ)
	}
}
func FuzzSubtract(f *testing.F) {
	f.Add([]byte{1, 4, 2, 9, 3, 4, 18, 20})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > 512 {
			return
		}
		var spans []Interval
		var busy [64]bool
		for i := 1; i < len(input); i += 2 {
			a, b := int64(input[i-1]%65), int64(input[i]%65)
			spans = append(spans, Interval{a, b})
			for i := a; i < b; i++ {
				busy[i] = true
			}
		}
		free := Interval{0, 64}.Subtract(Merge(spans))
		for i, occupied := range busy {
			n := 0
			for _, w := range free {
				if w.Start <= int64(i) && int64(i) < w.End {
					n++
				}
			}
			if occupied && n != 0 || !occupied && n != 1 {
				t.Fatalf("minute %d gaps %v", i, free)
			}
		}
	})
}
func TestRandomScheduleInvariants(t *testing.T) {
	rand := rand.New(rand.NewPCG(17, 42))
	for trial := 0; trial < 300; trial++ {
		zone := []string{"Asia/Kolkata", "America/New_York", "Europe/Berlin"}[trial%3]
		c := Initial(zone, "test")
		d := time.Date(2032, 3, 13, 0, 0, 0, 0, Location(zone))
		now := d.UnixMilli() + int64(rand.IntN(600))*minute
		for i := 0; i < 15; i++ {
			x := NewItem(strconv.Itoa(i), "Activity", c.Data.Prefs, 15+rand.IntN(120))
			x.Start = At(d, "06:00") + int64(rand.IntN(920))*minute
			x.End = x.Start + int64(x.Minutes)*minute
			x.Flexible = i%2 == 0
			x.Split = i%3 == 0
			if i%7 == 0 {
				x.Status = "done"
			}
			if i%5 == 0 {
				x.Repeat = "daily"
			}
			c.Data.Items = append(c.Data.Items, x)
		}
		in := Intent{Days: 2, Title: "Study", Minutes: rand.IntN(300) + 1, Split: true}
		c.Draft = Plan(t.Context(), c.Data, nil, in, Day(d), now)
		if !reflect.DeepEqual(c.Draft, Plan(t.Context(), c.Data, nil, in, Day(d), now)) {
			t.Fatalf("trial %d not repeatable", trial)
		}
		result := c.Apply(now)
		for _, x := range c.Data.Items {
			if x.Flexible && x.Status == "" && x.Repeat == "" && x.Start >= now {
				continue
			}
			idx := Find(result.Items, x.ID)
			if idx < 0 || !reflect.DeepEqual(x, result.Items[idx]) {
				t.Fatalf("protected item changed trial %d", trial)
			}
		}
		for _, x := range c.Draft.Changes {
			if x.Start < now || x.End <= x.Start || x.End-x.Start < int64(x.Min)*minute {
				t.Fatal("invalid duration")
			}
			for _, y := range result.Items {
				if x.ID != y.ID && len(Occurrences(y, x.Start, x.End)) > 0 {
					t.Fatalf("trial %d new overlap %s %s", trial, x.ID, y.ID)
				}
			}
		}
	}
}
