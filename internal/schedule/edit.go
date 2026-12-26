package schedule

import (
	"regexp"
	"time"
)

var externalID = regexp.MustCompile("^[1-9][0-9]{0,18}$")

func (c *Calendar) Edit(op, id, day string, item Item, prefs Preferences) {
	require(c.Draft == nil, "Discard or accept the preview first")
	if op == "redo" {
		require(c.Redo != nil, "Nothing to redo")
		next := *c.Redo
		c.Backup()
		c.Data = next
		return
	}
	if op == "undo" {
		require(c.Undo != nil, "Nothing to undo")
		previous := c.Data
		c.Redo = &previous
		c.Data = *c.Undo
		c.Undo = nil
		return
	}
	c.Backup()
	if op == "prefs" {
		prefs.Validate()
		c.Data.Prefs = prefs
	} else if op == "delete" {
		require(Find(c.Data.Items, id) >= 0, "Unknown item")
		c.Data.Items = Without(c.Data.Items, id)
	} else {
		item.Validate()
		if idx := Find(c.Data.Items, item.ID); idx >= 0 {
			prior := c.Data.Items[idx]
			require(prior.Kind == item.Kind && prior.Task == item.Task, "Cannot change item type or task identity")
		}
		if op == "occurrence" {
			i := Find(c.Data.Items, id)
			require(i >= 0 && c.Data.Items[i].Repeat != "" && item.Kind == "event" && item.Repeat == "" && Find(c.Data.Items, item.ID) < 0, "Missing recurring event")
			_, err := time.Parse("2006-01-02", day)
			require(err == nil, "Invalid exception")
			original := &c.Data.Items[i]
			require(original.Kind == "event" && item.Task == original.Task, "Invalid occurrence source")
			date, err := time.ParseInLocation("2006-01-02", day, Location(original.Zone))
			require(err == nil, "Invalid date")
			exists := false
			for _, v := range Occurrences(*original, date.UnixMilli(), date.AddDate(0, 0, 1).UnixMilli()) {
				if Day(local(v.Start, date.Location())) == day {
					exists = true
					break
				}
			}
			require(exists, "No matching occurrence")
			original.Except = append(append([]string{}, original.Except...), day)
		}
		if item.Kind != "event" {
			item.Start = 0
			item.End = 0
		}
		if item.Task != "" {
			require(externalID.MatchString(item.Task), "Invalid linked task")
		}
		if item.Kind == "task" {
			require(item.Task != "", "Missing task reference")
			for _, other := range c.Data.Items {
				require(other.Kind != "task" || other.Task != item.Task || other.ID == item.ID, "Duplicate task estimate")
			}
		}
		if item.Kind == "event" && item.Flexible {
			require(item.End-item.Start >= 60000, "Minimum duration is one minute")
		}
		c.Data.Items = Put(c.Data.Items, item)
	}
}
