package main

import (
	"regexp"
	"scheduler/internal/schedule"
	"strconv"
	"strings"
	"time"
)

// A title can follow the clock in a spoken movie booking. Normalize it
// before clause splitting so the planner sees the same timed appointment.
var movieAfterTime = regexp.MustCompile(`(?i)^(?:i have|i've got|i’ve got) (?:a |the )?(?:movie|film) at (\d{1,2}(?::[0-5]\d)?\s*[ap]m|[0-2]?\d:[0-5]\d)[,: ]+(.+?)\s+(?:i am|i'm|i’m) watching[.!]?$`)

var (
	exam        = regexp.MustCompile(`(?i)\bGRE\b`)
	appointment = regexp.MustCompile(`(?i)^(.+?)\s+(?:at|from)\s+(\d{1,2}(?::[0-5]\d)?\s*[ap]m|[0-2]?\d:[0-5]\d)(?:\s+(?:to|until)\s+(\d{1,2}(?::[0-5]\d)?\s*[ap]m|[0-2]?\d:[0-5]\d))?[.!]?$`)
	objective   = regexp.MustCompile(`(?i)\b(want|goal|my GRE|gym|exercise|build muscle|read more|applications|distributed systems|work on weekdays|free time)\b`)
	clauses     = regexp.MustCompile(`(?i)(?:[,;\n]+|\s+and\s+|\s*&\s*)\s*`)
	duration    = regexp.MustCompile(`(?i)\b(\d+|one|two|three|four|five|six|seven)\s*(hours?|minutes?|mins?|times)\b`)
	isoDate     = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
)

func isLocalObjective(q string) bool {
	if appointment.MatchString(q) || movieAfterTime.MatchString(q) {
		return true
	}
	if strings.HasPrefix(strings.ToLower(q), "schedule ") && !clauses.MatchString(q) {
		return false
	}
	return objective.MatchString(q)
}

func number(s string) int {
	for i, n := range strings.Fields("zero one two three four five six seven eight nine ten eleven twelve") {
		if n == s {
			return i
		}
	}
	v, _ := strconv.Atoi(s)
	return v
}

// The offline path uses editable starting points, never model credentials.
func localGoals(q, answer string, p Preferences) interpretation {
	out := interpretation{Intent: Intent{Days: 7}}
	parts := lifeClauses(q)
	if m := movieAfterTime.FindStringSubmatch(strings.TrimSpace(q)); m != nil {
		parts = []string{"Watch " + strings.TrimSpace(m[2]) + " at " + m[1]}
	}
	for _, part := range parts {
		part = strings.Trim(strings.TrimSpace(part), ". ")
		lower := strings.ToLower(part)
		has := func(s string) bool { return strings.Contains(lower, s) }
		if part == "" || lower == "and" || strings.HasPrefix(lower, "plan my ") || has("pending tasks") || has("execute tasks") {
			continue
		}
		v := suggestion{Kind: "goal", Requirement: part, Title: part, Minutes: p.Session, Repeat: "weekly", Frequency: 3, Priority: 3, Color: 1, Category: "Personal", Why: "Start with your usual session length and leave room for existing commitments.", Milestone: "Review progress after the first week.", Focus: part, Split: true}
		meeting := appointment.FindStringSubmatch(part)
		switch {
		case meeting != nil:
			v.Kind = "event"
			v.Title = strings.TrimPrefix(strings.TrimPrefix(meeting[1], "I want to "), "I have an ")
			if len(v.Title) > 0 && v.Title[0] >= 'a' && v.Title[0] <= 'z' {
				v.Title = strings.ToUpper(v.Title[:1]) + v.Title[1:]
			}
			v.Repeat = ""
			v.Preferred = normalizeClock(meeting[2])
			v.Milestone = ""
			v.Focus = ""
			v.Why = "Uses your stated start and usual session length."
			if has("watch") || has("movie") {
				v.Minutes = 120
				v.Category = "Leisure"
				v.Color = 5
				v.Why = "I assumed two hours for the movie."
			}
			if meeting[3] != "" {
				v.Minutes = clockMinutes(normalizeClock(meeting[3])) - clockMinutes(v.Preferred)
				v.Why = "Uses your stated time range."
			}
		case exam.MatchString(part):
			v.Title = "GRE preparation"
			v.Category = "Study"
			v.Preferred = p.Study
			v.Priority = 4
			v.Repeat = "daily"
			v.Frequency = 1
			v.Focus = "Alternate verbal and quantitative practice."
			v.Milestone = "Take a diagnostic test and review missed questions."
			v.Why = "Short daily practice uses your preferred study time."
			if answer == "" && isoDate.FindString(part) == "" && !has("by ") && !has("end of") && !uncertain.MatchString(part) && !relative.MatchString(part) && !named.MatchString(part) {
				out.Question = "When are you thinking of taking the GRE? A rough idea is fine, even if you haven’t booked it yet."
			}
		case preference.MatchString(part):
			out.Preferences = append(out.Preferences, part)
			continue
		case has("office") && has("work") && !has("weekday"):
			v.Title = "Focused office work"
			v.Category = "Work"
			v.Priority = 4
			v.Preferred = p.Office
			v.Focus = "Choose one important deliverable and protect time for it."
			v.Milestone = "Identify this week’s most important outcome."
			v.Why = "Try focus sessions during your usual office hours, around meetings."
		case relationship.MatchString(part):
			v.Title = "Time together"
			v.Category = "Relationships"
			v.Color = 4
			v.Minutes = 30
			v.Split = false
			v.Focus = part
			v.Why = "Keep calls uninterrupted and flexible until you agree on a time together."
			v.Milestone = ""
		case gaming.MatchString(part):
			v.Title = "Gaming"
			v.Category = "Leisure"
			v.Color = 5
			v.Frequency = 2
			v.Priority = 2
			v.Split = false
			v.Focus = part
			v.Why = "Share leisure time between playing with friends and your backlog."
			v.Milestone = ""
		case fitness.MatchString(part):
			v.Title = "Exercise"
			v.Category = "Fitness"
			v.Color = 2
			v.Preferred = p.Exercise
			v.Split = false
			v.Minutes = 45
			v.Focus = "Build a consistent training routine."
			v.Milestone = "Complete the first week of training."
			v.Why = "Keep workouts together near your preferred exercise time."
		case reading.MatchString(part):
			v.Title = "Reading"
			v.Milestone = ""
			v.Category = "Leisure"
			v.Minutes = 20
			v.Repeat = "daily"
			v.Frequency = 1
			v.Color = 3
			v.Priority = 2
			v.Why = "A brief daily session fits around commitments and preserves sleep."
		case has("distributed systems"):
			v.Title = "Distributed systems"
			v.Category = "Study"
			v.Preferred = p.Study
			v.Color = 5
			v.Focus = "Combine reading with implementation practice."
			v.Milestone = "Build a small replicated service."
		case has("application"):
			v.Title = "University applications"
			v.Color = 6
			v.Category = "Education"
			v.Priority = 4
			v.Preferred = p.Study
			v.Milestone = "List deadlines and missing documents."
			v.Focus = "Collect documents and draft statements."
		case has("work") && has("weekday"):
			v.Kind = "event"
			v.Title = "Work"
			v.Repeat = "weekdays"
			v.Preferred = p.Office
			v.Minutes = clockMinutes(p.Close) - clockMinutes(p.Office)
			v.Why = "Uses your configured work hours for this preview week."
		case has("free time") && has("evening"):
			v.Kind = "event"
			v.Title = "Free evening"
			v.Repeat = "daily"
			v.Minutes = min(60, clockMinutes(p.Sleep)-clockMinutes(p.Wake))
			v.Preferred = clockBefore(p.Sleep, v.Minutes)
			v.Why = "Reserve time just before your usual bedtime this week."
		case has("schedule ") || has("finish "):
			v.Kind = "activity"
			v.Repeat = ""
		}
		if v.Kind == "event" {
			v.Milestone = ""
			v.Split = false
			v.Frequency = 1
		} else {
			for _, m := range duration.FindAllStringSubmatch(lower, -1) {
				n := number(m[1])
				switch m[2][0] {
				case 't':
					v.Frequency = n
					v.Repeat = "weekly"
				case 'h':
					v.Minutes = 60 * n
				default:
					v.Minutes = n
				}
			}
			if has("daily") || has("every day") || has("per day") {
				v.Repeat = "daily"
				v.Frequency = 1
			}
			if date := isoDate.FindString(part); date != "" && !uncertain.MatchString(part) && (has("by ") || has("deadline") || has("gre")) {
				v.Deadline = date
			}
		}
		v.Min = min(v.Minutes, 15)
		if n := len(out.Suggestions); n > 0 && out.Suggestions[n-1].Title == v.Title && v.Kind == "goal" {
			v.Requirement = out.Suggestions[n-1].Requirement + " and " + part
			out.Suggestions[n-1] = v
		} else {
			out.Suggestions = append(out.Suggestions, v)
		}
	}
	if len(out.Suggestions) == 1 && out.Suggestions[0].Kind == "event" && out.Suggestions[0].Repeat == "" {
		out.Days = 1
	}
	return out
}
func normalizeClock(h string) string {
	h = strings.ToUpper(strings.ReplaceAll(h, " ", ""))
	for _, layout := range []string{"3PM", "3:04PM"} {
		if t, e := time.Parse(layout, h); e == nil {
			return t.Format("15:04")
		}
	}
	if len(h) == 4 {
		h = "0" + h
	}
	require(schedule.ClockRE.MatchString(h), "Use a valid 24-hour time")
	return h
}
func clockMinutes(h string) int { t, _ := time.Parse("15:04", h); return t.Hour()*60 + t.Minute() }
func clockBefore(h string, n int) string {
	t, _ := time.Parse("15:04", h)
	return t.Add(-time.Duration(n) * time.Minute).Format("15:04")
}

func ideasFor(result interpretation, p Preferences, request string, start, now time.Time) []schedule.Idea {

	var ideas []schedule.Idea
	for _, v := range result.Suggestions {
		x := schedule.NewItem(token(), v.Title, p, v.Minutes)
		x.Kind, x.Repeat, x.Notes, x.Category, x.Color = v.Kind, v.Repeat, v.Focus, v.Category, v.Color

		if color, ok := p.Categories[x.Category]; ok {
			x.Color = color
		}
		x.Priority, x.Frequency, x.Split, x.Min, x.Preferred = v.Priority, v.Frequency, v.Split, v.Min, v.Preferred
		require(x.Min <= x.Minutes, "Minimum exceeds duration")
		if strings.Contains(request, v.Requirement) {
			if deadline := naturalDate(v.Requirement, now); deadline != "" && (exam.MatchString(v.Requirement) || strings.Contains(strings.ToLower(v.Requirement), "by ")) {
				x.Deadline = deadline
			}
		}
		if v.Deadline != "" && !uncertain.MatchString(v.Requirement) && strings.Contains(request, v.Deadline) && (strings.Contains(v.Requirement, v.Deadline) || strings.HasSuffix(request, " · "+v.Deadline)) {
			x.Deadline = v.Deadline
		}
		if strings.Contains(request, v.From) && strings.Contains(v.Requirement, v.From) {
			x.From = v.From
		}
		if strings.Contains(request, v.To) && strings.Contains(v.Requirement, v.To) {
			x.To = v.To
		}
		if x.Category == "Work" && x.Kind == "goal" && x.Title == "Focused office work" {
			x.Work = true
		}
		if x.Kind == "event" {
			x.Flexible = false
			day := start
			if v.Date != "" {
				var err error
				day, err = time.ParseInLocation("2006-01-02", v.Date, start.Location())
				require(err == nil, "Invalid commitment date")
			}
			require(schedule.ClockRE.MatchString(v.Preferred), "Specify a start time for "+x.Title)
			if x.Repeat != "" {
				x.Until = schedule.Day(start.AddDate(0, 0, result.Days-1))
				for schedule.Day(day) <= x.Until && (schedule.At(day, v.Preferred) < now.UnixMilli() || x.Repeat == "weekdays" && (day.Weekday() == 0 || day.Weekday() == 6)) {
					day = day.AddDate(0, 0, 1)
				}
			}
			x.Start = schedule.At(day, v.Preferred)
			x.End = x.Start + int64(x.Minutes)*60000
		}
		ideas = append(ideas, schedule.Idea{Purpose: purpose(v), Item: x, Requirement: v.Requirement, Why: v.Why, Milestone: v.Milestone})
	}
	return ideas
}

// Only translate an explicitly requested month end. A vague "next month"
// remains a target in the user's words until there is a precise date.
func monthEnd(text string, now time.Time) string {
	for m := time.January; m <= time.December; m++ {
		suffix := "end of " + strings.ToLower(m.String())
		if strings.HasSuffix(strings.TrimRight(strings.ToLower(text), " ."), suffix) {
			year := now.Year()
			if m < now.Month() {
				year++
			}
			return schedule.Day(time.Date(year, m+1, 0, 0, 0, 0, 0, now.Location()))
		}
	}
	return ""
}

// Only the explicitly selected offline planner parses appointment text.
type bookingTarget struct {
	Subject string
	Start   int64
}

var bookingFillers = regexp.MustCompile(`(?i)\b(today|tomorrow|watch|attend|go to)\b`)
var timedBooking = regexp.MustCompile(`(?i)^(?:bro[, ]+)?(?:(?:i (?:have|got|want to)|i['’]ve got|please|add|schedule|book)\s+)*(?:(?:a|an|the|my)\s+)?(.+?)\s+(?:at|from)\s+(\d{1,2}(?::[0-5]\d)?\s*[ap]m|[0-2]?\d:[0-5]\d)\b(.*)$`)
var changesExisting = regexp.MustCompile(`(?i)\b(cancel|skip|drop|remove|delete|move|reschedule|postpone|instead|don't|don’t|not|why|how|when|what|if|could i|should i)\b`)

func localBooking(q string, day, now time.Time) *bookingTarget {
	m := timedBooking.FindStringSubmatch(strings.TrimSpace(q))
	if m == nil || changesExisting.MatchString(m[1]) {
		return nil
	}
	subject := strings.TrimSpace(m[1])
	if tail := movieAfterTime.FindStringSubmatch(q); tail != nil {
		subject = tail[2]
	}
	lower := strings.ToLower(q)
	if strings.Contains(lower, "tomorrow") {
		day = now.AddDate(0, 0, 1)
	} else if strings.Contains(lower, "today") {
		day = now
	}
	if date := isoDate.FindString(q); date != "" {
		if d, e := time.ParseInLocation("2006-01-02", date, day.Location()); e == nil {
			day = d
		}
	}
	subject = strings.TrimSpace(bookingFillers.ReplaceAllString(subject, ""))
	if subject == "" {
		return nil
	}
	return &bookingTarget{subject, schedule.At(day, normalizeClock(m[2]))}
}
