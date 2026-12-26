package schedule

func fits(p Preferences, x Item, busy []Item, now int64) bool {
	d := local(x.Start, Location(p.Zone))
	a, b := bounds(p, x, d)
	if x.Start < max(a, now) || x.End > b || x.End-x.Start < int64(x.Min)*minute {
		return false
	}
	lunch := At(d, p.Lunch)
	if p.Meal > 0 && x.Start < lunch+int64(p.Meal)*minute && x.End > lunch {
		return false
	}
	used := x.End - x.Start
	for _, y := range busy {
		gap := int64(p.Buffer) * minute
		if y.Flexible {
			gap = max(gap, int64(p.Break)*minute)
			used += dailyMinutes(y, d) * minute
		}
		if x.Start < y.End+gap && x.End+gap > y.Start {
			return false
		}
	}
	return used <= int64(p.Max)*minute
}

func (c *Calendar) Apply(now int64) Data {
	r := c.Draft
	require(r != nil, "No active proposal")
	require(r.Question == "", "Answer or skip the question first")
	d := c.Data
	d.Items = append([]Item{}, d.Items...)
	for _, id := range r.SkipGoals {
		i := Find(d.Items, id)
		require(i >= 0 && d.Items[i].Kind == "goal", "Missing goal")
		d.Items[i].Except = append(append([]string{}, d.Items[i].Except...), r.Day)
	}
	d.Pending = append([]Item{}, d.Pending...)
	p := d.Prefs
	if r.FocusLimit > 0 {
		p.Max = min(p.Max, r.FocusLimit)
	}
	seen := map[string]bool{}

	for _, id := range r.Deferred {
		idx := Find(d.Items, id)
		require(idx >= 0, "Missing deferred item")
		v := d.Items[idx]
		require(v.Kind == "event" && !v.Protected && v.Flexible && !v.AllDay && v.Start >= now && v.Status == "" && v.Repeat == "", "Protected activity")
		d.Items = Without(d.Items, id)
		if v.Goal == "" && v.Task == "" {
			v.Start = 0
			v.End = 0
			d.Pending = Put(d.Pending, v)
		}
	}
	for _, id := range r.Remove {
		idx := Find(d.Items, id)
		require(idx >= 0, "Missing event")
		v := d.Items[idx]
		require(v.Kind == "event" && !v.AllDay && !v.Protected && v.Flexible && v.Start >= now && v.Status == "" && v.Repeat == "", "Protected event")
		d.Items = Without(d.Items, id)
	}
	for _, x := range r.Changes {
		x.Validate()
		require(x.Kind == "event" && x.Status == "" && x.Flexible && !x.AllDay && x.Repeat == "" && !seen[x.ID] && x.End-x.Start == minute*int64(x.Minutes), "Invalid proposed activity")
		require(r.WindowEnd == 0 || x.Start >= r.WindowStart && x.End <= r.WindowEnd, "Outside proposal horizon")
		seen[x.ID] = true
		if i := Find(d.Items, x.ID); i >= 0 {
			v := d.Items[i]
			require(v.Kind == "event" && !v.AllDay && v.Start >= now && !v.Protected && v.Flexible && v.Status == "" && v.Repeat == "", "Protected event")
			d.Items = Without(d.Items, x.ID)
		}
	}
	// Detach every old slot first. Validate the reservation against the
	// surviving commitments, then validate every replacement against it.
	scratch := Calendar{Data: d}
	d = scratch.WithIdeas(r.Ideas, now, r.WindowStart, r.WindowEnd)
	for _, x := range r.Changes {
		if Find(d.Pending, x.ID) >= 0 {
			d.Pending = Without(d.Pending, x.ID)
		}
		var busy []Item
		for _, v := range d.Items {
			busy = append(busy, Occurrences(v, x.Start-86400000, x.End+86400000)...)
		}
		require(fits(p, x, busy, now), "Conflict, elapsed time or preference limit · "+x.Title)
		d.Items = append(d.Items, x)
	}
	return d
}
