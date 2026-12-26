package schedule

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Occurrence IDs address only one local date, never the recurrence definition.
func OccurrenceID(x Item) string {
	if x.Repeat == "" {
		return x.ID
	}
	return x.ID + "@" + Day(local(x.Start, Location(x.Zone)))
}

// Edit is an internal difference, never the provider's wire format.
type Edit struct {
	Op, ID, Title, Start, End, Status, Link, TaskID string
	Directed                                        bool
}

// Overlap describes the final candidate, after all removals and moves.
// IDs of provisional placements must not be reused as calendar IDs on retry.
type Overlap struct {
	Message         string
	Proposed, Other Item
}

func (e *Overlap) Error() string { return e.Message }

// Revised detaches the complete write set before checking placements. This
// allows swaps and chains without exposing an invalid intermediate calendar.
func Revised(data Data, edits []Edit, windows []Interval, newID func() string) (next Data, changes []string, err error) {
	defer func() {
		if r := recover(); r != nil {
			if v, ok := r.(Violation); ok {
				err = v
				return
			}
			panic(r)
		}
	}()
	require(len(edits) > 0 && len(edits) <= 64, "Provide between 1 and 64 calendar edits.")
	p := data.Prefs
	zone := Location(p.Zone)
	// Check the union, not the envelope: a distant lookup must not
	// authorize edits on the unseen days between the two windows.
	windows = Merge(slices.Clone(windows))
	covered := func(start, end int64) bool {
		for _, w := range windows {
			if start >= w.Start && end <= w.End {
				return true
			}
		}
		return false
	}
	next = data
	next.Items = slices.Clone(data.Items)
	next.Pending = slices.Clone(data.Pending)
	visible := map[string]Item{}
	for _, x := range data.Items {
		for _, w := range windows {
			for _, v := range Occurrences(x, w.Start, w.End) {
				id := OccurrenceID(v)
				if _, exists := visible[id]; exists {
					return Data{}, nil, Violation("Ambiguous occurrence identifier")
				}
				visible[id] = v
			}
		}
	}
	var placements []Item
	parse := func(value string) int64 {
		t, e := time.Parse(time.RFC3339, value)
		_, offset := t.Zone()
		_, expected := t.In(zone).Zone()
		require(e == nil && offset == expected && t.Equal(t.Truncate(time.Minute)), "Use a whole-minute RFC3339 timestamp with the correct offset for "+p.Zone+".")
		return t.UnixMilli()
	}
	format := func(x Item) string {
		start, end := local(x.Start, zone), local(x.End, zone)
		clock := "15:04"
		if p.Twelve {
			clock = "3:04 PM"
		}
		endFormat := clock
		if Day(start) != Day(end) {
			endFormat = "Mon " + clock
		}
		return start.Format("Mon "+clock) + "–" + end.Format(endFormat)
	}
	for _, op := range edits {
		remove := op.Op == "delete" || op.Op == "unschedule"
		require(remove || op.Op == "create" || op.Op == "update", "Use create, update, delete or unschedule.")
		require(op.Status == "" || op.Status == "planned" || op.Status == "done" || op.Status == "skipped", "Unknown event status.")
		require(!remove || op.Status == "" && op.Title == "" && op.Start == "" && op.End == "", "For removal supply only the operation and occurrence ID. Use update to record an outcome.")
		require((op.Start == "") == (op.End == ""), "Supply both Start and End when changing times.")
		if op.Title != "" {
			require(strings.TrimSpace(op.Title) != "" && len(op.Title) <= 200, "Supply a nonblank title up to 200 bytes.")
		}
		var x Item
		var before string
		if op.Op == "create" {
			require(op.ID == "" && op.Title != "" && op.Start != "", "Create needs Title, Start and End without an ID.")
			x = NewItem(newID(), op.Title, p, 1)
			if op.TaskID != "" {
				require(externalID.MatchString(op.TaskID), "Invalid Execute task")
				x.Task = op.TaskID
			}
			if strings.HasPrefix(op.Link, "goal:") {
				i := Find(data.Items, strings.TrimPrefix(op.Link, "goal:"))
				require(i >= 0 && data.Items[i].Kind == "goal" && !data.Items[i].Paused, "Unknown or paused goal.")
				goal := data.Items[i]
				x.Goal, x.Min, x.Work = goal.ID, goal.Min, goal.Work
				x.From, x.To, x.Deadline = goal.From, goal.To, goal.Deadline
			}
		} else {
			var ok bool
			x, ok = visible[op.ID]
			require(ok, "Unknown or repeated occurrence ID "+op.ID)
			delete(visible, op.ID)
			require(op.Link == "" && op.TaskID == "", "Existing entries keep their associations.")
			if op.Op == "update" {
				require(op.Start != "" || op.Status != "" || op.Title != "", "Supply a changed time, title or status.")
				sameTime := op.Start == "" || parse(op.Start) == x.Start && parse(op.End) == x.End
				sameStatus := op.Status == "" || op.Status == x.Status || op.Status == "planned" && x.Status == "" && x.Actual == 0
				if sameTime && sameStatus && (op.Title == "" || op.Title == x.Title) {
					continue
				}
			}
			require(covered(x.Start, x.End), "Read the dates covering the original entry first.")
			if x.Protected {
				require(op.Directed, x.Title+" is protected. Preserve it unless the user specifically directed this change. If so, include its ID in directed_ids.")
			}
			before = format(x)
			if x.Repeat != "" {
				i := Find(next.Items, x.ID)
				series := next.Items[i]
				series.Except = append(slices.Clone(series.Except), Day(local(x.Start, Location(x.Zone))))
				series.Validate()
				next.Items[i] = series
				x.Source, x.ID = x.ID, newID()
				x.Repeat, x.Until, x.Except = "", "", nil
			} else {
				next.Items = Without(next.Items, x.ID)
			}
			if remove {
				if op.Op == "unschedule" {
					x.Start, x.End = 0, 0
					if x.Goal == "" && x.Task == "" {
						next.Pending = Put(next.Pending, x)
					}
					changes = append(changes, "Left "+x.Title+" unscheduled ("+before+").")
				} else {
					if x.Goal != "" {
						if i := Find(next.Items, x.Goal); i >= 0 && next.Items[i].Kind == "goal" {
							goal := next.Items[i]
							goal.Except = append(slices.Clone(goal.Except), Day(local(x.Start, zone)))
							goal.Validate()
							next.Items[i] = goal
						}
					}
					changes = append(changes, "Removed "+x.Title+" ("+before+").")
				}
				continue
			}
		}
		start, end := x.Start, x.End
		if op.Start != "" {
			start, end = parse(op.Start), parse(op.End)
		}
		if end <= start {
			detail := fmt.Sprintf("%s needs a positive interval. Received start %s and end %s. ", x.Title, op.Start, op.End)
			if op.ID != "" {
				duration := time.Duration(x.End-x.Start) * time.Millisecond
				finish := local(start, zone).Add(duration)
				detail += fmt.Sprintf("Moving ID %s with its original %d minutes gives end %s.", op.ID, int(duration.Minutes()), finish.Format(time.RFC3339))
			} else {
				detail += "Choose a realistic duration and add it to start. Advance the date if the event crosses midnight."
			}
			return Data{}, nil, Violation(detail + " Resubmit all affected entries, moving any conflicts as well.")
		}
		require(covered(start, end), "Read the dates covering "+x.Title+" first.")
		originalTitle := x.Title
		if op.Title != "" {
			x.Title = op.Title
		}
		wasSkipped := x.Status == "skipped"
		if op.Status != "" && op.Status != x.Status {
			x.Status = op.Status
			if op.Status == "planned" {
				x.Status = ""
			}
			if op.Status != "done" {
				x.Actual = 0
			}
		}
		// Status corrections do not introduce overlaps, even for an already
		// overlapping pair. Preserve its original timing and metadata.
		if start == x.Start && end == x.End {
			if originalTitle != x.Title {
				changes = append(changes, "Renamed "+originalTitle+" to "+x.Title+".")
			}
			x.Validate()
			if wasSkipped && x.Status != "skipped" {
				placements = append(placements, x)
			} else {
				next.Items = append(next.Items, x)
			}
			if op.Status != "" {
				changes = append(changes, "Marked "+x.Title+" "+op.Status+".")
			}
			continue
		}
		x.Start, x.End, x.Minutes = start, end, int((end-start)/minute)
		if op.ID == "" && x.Goal == "" {
			x.Min = min(15, x.Minutes)
		}
		x.Validate()
		if x.AllDay {
			loc := Location(x.Zone)
			require(start == At(local(start, loc), "00:00") && end == At(local(end, loc), "00:00"), "Keep all-day boundaries at midnight.")
		}
		placements = append(placements, x)
		if before == "" {
			changes = append(changes, "Added "+x.Title+" for "+format(x)+".")
		} else {
			changes = append(changes, "Moved "+x.Title+" from "+before+" to "+format(x)+".")
		}
	}
	// Check the final arrangement. Existing overlaps between untouched rows
	// need no repair. Adjacent half-open intervals are valid.
	for _, x := range placements {
		if x.Status == "skipped" {
			next.Items = append(next.Items, x)
			continue
		}
		for _, y := range next.Items {
			if y.Status == "skipped" {
				continue
			}
			for _, v := range Occurrences(y, x.Start, x.End) {
				return Data{}, nil, &Overlap{Message: fmt.Sprintf("%s conflicts with %s (%s).", x.Title, v.Title, format(v)), Proposed: x, Other: v}
			}
		}
		next.Items = append(next.Items, x)
	}
	require(len(changes) > 0, "No timetable differences. Answer without changes or supply the intended update.")
	return next, changes, nil
}

// A repair must change the conflicting entries or place something in the
// disputed interval. A syntactically valid but unrelated edit is not a repair.
// Compare actual differences so echoing an unchanged day cannot satisfy this.
func (o *Overlap) Addressed(before, after Data) bool {
	original := make(map[string]Item, len(before.Items))
	for _, x := range before.Items {
		original[x.ID] = x
	}
	for _, x := range after.Items {
		old, exists := original[x.ID]
		delete(original, x.ID)
		if x.Kind != "event" || exists && old.Start == x.Start && old.End == x.End && old.Status == x.Status && len(old.Except) == len(x.Except) {
			continue
		}
		if x.ID == o.Proposed.ID || x.ID == o.Other.ID || x.Status != "skipped" && x.Start < o.Proposed.End && o.Proposed.Start < x.End {
			return true
		}
	}
	_, removed := original[o.Proposed.ID]
	_, otherRemoved := original[o.Other.ID]
	return removed || otherRemoved
}
