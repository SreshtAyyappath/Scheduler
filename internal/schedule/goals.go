package schedule

import (
	"time"
)

func goalJobs(data Data, d time.Time, days int, r *Proposal, nextID func() string, rules Rules) []job {
	var jobs []job
	p := data.Prefs
	sessions := map[string][]*Item{}
	for i := range data.Items {
		v := &data.Items[i]
		if v.Kind == "event" && v.Goal != "" && v.Status != "skipped" {
			sessions[v.Goal] = append(sessions[v.Goal], v)
		}
	}
	for idx := range data.Items {
		x := data.Items[idx]
		if x.Kind != "goal" || x.Paused {
			continue
		}
		// A rolling preview can cross two calendar weeks. Limit newly proposed
		// work to one weekly allowance across the whole preview.
		allowance := x.Frequency * x.Minutes
		for i := 0; i < days; i++ {
			date := d.AddDate(0, 0, i)
			if contains(x.Except, Day(date)) || goalSkipped(x, rules, date, d) {
				continue
			}
			a, b := date, date.AddDate(0, 0, 1)
			target := x.Minutes
			if x.Repeat == "weekly" {
				a = date.AddDate(0, 0, -((int(date.Weekday()) - p.First + 7) % 7))
				b = a.AddDate(0, 0, 7)
				target *= x.Frequency
			}
			lo, hi := midnight(a).UnixMilli(), midnight(b).UnixMilli()
			for _, v := range sessions[x.ID] {
				if v.Start >= lo && v.Start < hi {
					target -= int((v.End - v.Start) / minute)
				}
			}
			n := 1
			if x.Repeat == "weekly" {
				target = min(target, allowance)
				n = min(days-i, 7-((int(date.Weekday())-p.First+7)%7))
			}
			for j := 0; target > 0 && j < n; j++ {
				if contains(x.Except, Day(date.AddDate(0, 0, j))) {
					continue
				}
				v := x
				v.Goal = x.ID
				v.ID = nextID()
				v.Minutes = min(target, x.Minutes)
				jobs = append(jobs, job{v, i + j, i + j})
				target -= v.Minutes
				allowance -= v.Minutes
			}
			if target > 0 && days-i == n && Day(date.AddDate(0, 0, n)) == Day(b) {
				r.Unscheduled = append(r.Unscheduled, Unscheduled{"goal:" + x.ID, x.Title, "FREQUENCY", target})
				r.Warnings = append(r.Warnings, x.Title+" · weekly frequency exceeds remaining days")
			}
			i += n - 1
		}
	}
	return jobs
}
