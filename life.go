package main

import (
	"regexp"
	"scheduler/internal/schedule"
	"strconv"
	"strings"
	"time"
)

// Join continuations before estimating effort. A list of topics for one
// reading habit should consume one session budget.
var (
	fitness        = regexp.MustCompile(`(?i)\b(gym|fitness|exercise|muscle|jacked|workouts?|strength training|lose weight)\b`)
	relationship   = regexp.MustCompile(`(?i)\b(girlfriend|boyfriend|partner|long[- ]distance relationship)\b`)
	gaming         = regexp.MustCompile(`(?i)\b(gaming|valorant|video games|games backlog)\b`)
	reading        = regexp.MustCompile(`(?i)\b(read|reading|books?)\b`)
	separateAction = regexp.MustCompile(`(?i)^(?:and )?(?:i |my |do |learn |study |practice |build |start |play |finish |work |call |schedule |meet |spend |go |get |prepare |take |run |walk |talk |exercise|gym|sleep |train |apply |write |cook |have |prefer |avoid )`)
	preference     = regexp.MustCompile(`(?i)^(?:i )?(?:prefer |avoid |please avoid |don't schedule |no meetings |keep .* free)`)
)

func lifeClauses(q string) []string {
	var groups []string
	for _, raw := range clauses.Split(q, -1) {
		part := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "and "))
		if part == "" {
			continue
		}
		if n := len(groups); n > 0 && len(groups[n-1]) < 2000 {
			prev := groups[n-1]
			same := func(r *regexp.Regexp) bool { return r.MatchString(prev) && r.MatchString(part) }
			topic := reading.MatchString(prev) && !separateAction.MatchString(part) && !objective.MatchString(part) && !exam.MatchString(part) && !appointment.MatchString(part) && len(strings.Fields(part)) <= 5
			related := same(relationship) || same(gaming) || same(fitness) || fitness.MatchString(prev) && strings.HasPrefix(strings.ToLower(part), "lean ")
			if (topic || related) && !preference.MatchString(part) && !duration.MatchString(part) && !isoDate.MatchString(part) && !appointment.MatchString(prev) && !appointment.MatchString(part) {
				groups[n-1] += ", " + part
				continue
			}
		}
		groups = append(groups, part)
	}
	return groups
}

var (
	uncertain = regexp.MustCompile(`(?i)\b(around|roughly|approximately|maybe|probably|likely|about|early|mid|late|sometime|tentative|not sure|unsure|unknown|don't know|not booked|not decided|no deadline|not yet|no idea|haven't)\b`)
	relative  = regexp.MustCompile(`(?i)\bin (\d{1,3}|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve) (days?|weeks?|months?)\b`)
	named     = regexp.MustCompile(`(?i)\b(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:tember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?) (\d{1,2})(?:st|nd|rd|th)?(?:,? (\d{4}))?\b`)
)

// Never turn a fuzzy window into an exact constraint. Resolve calendar
// arithmetic in the account's zone, including across DST changes.
func naturalDate(text string, now time.Time) string {
	s := strings.ToLower(strings.TrimSpace(text))
	s = strings.ReplaceAll(s, "in a ", "in one ")
	if uncertain.MatchString(s) || strings.Contains(s, " or ") || strings.Contains(s, "not confirmed") || strings.Contains(s, "might") {
		return ""
	}
	if iso := isoDate.FindString(s); iso != "" {
		if _, err := time.Parse("2006-01-02", iso); err == nil {
			return iso
		}
		return ""
	}
	if strings.Contains(s, "day after tomorrow") {
		return schedule.Day(now.AddDate(0, 0, 2))
	}
	if strings.Contains(s, "tomorrow") {
		return schedule.Day(now.AddDate(0, 0, 1))
	}
	if s == "today" {
		return schedule.Day(now)
	}
	if m := relative.FindStringSubmatch(s); m != nil {
		n := number(m[1])
		switch m[2][0] {
		case 'w':
			return schedule.Day(now.AddDate(0, 0, 7*n))
		case 'd':
			return schedule.Day(now.AddDate(0, 0, n))
		case 'm':
			first := time.Date(now.Year(), now.Month()+time.Month(n), 1, 0, 0, 0, 0, now.Location())
			last := first.AddDate(0, 1, -1).Day()
			return schedule.Day(first.AddDate(0, 0, min(last, now.Day())-1))
		}
	}
	if m := named.FindStringSubmatch(s); m != nil {
		month, _ := time.Parse("Jan", m[1][:3])
		day := number(m[2])
		year := now.Year()
		if m[3] != "" {
			year = number(m[3])
		} else if month.Month() < now.Month() || month.Month() == now.Month() && day < now.Day() {
			year++
		}
		d := time.Date(year, month.Month(), day, 0, 0, 0, 0, now.Location())
		if d.Day() == day {
			return schedule.Day(d)
		}
		return ""
	}
	return monthEnd(s, now)
}

func purpose(v suggestion) string {
	if v.Kind == "event" {
		if v.Repeat != "" {
			return "Routine"
		}
		return "Appointment"
	}
	if v.Kind == "activity" {
		return "Activity"
	}
	switch strings.ToLower(v.Category) {
	case "work", "responsibility", "responsibilities":
		return "Responsibility"
	case "relationships", "routine", "fitness":
		return "Routine"
	case "leisure":
		return "Leisure"
	}
	return "Goal"
}

// Reserve capacity for existing goals, Execute tasks and flexible events.
// Budget estimated scheduling jobs instead of counting words or goal titles.
func stageWork(result *interpretation) []string {
	var later []string
	var current []suggestion
	budget := 160
	for _, v := range result.Suggestions {
		if v.Kind == "preference" {
			result.Preferences = append(result.Preferences, v.Requirement)
			continue
		}
		cost := 1
		if v.Kind == "goal" || v.Kind == "event" {
			if v.Repeat == "weekly" {
				cost = max(v.Frequency, 1)
			} else if v.Repeat != "" {
				cost = result.Days
			}
		}
		if cost > budget || len(later) > 0 {
			later = append(later, v.Requirement)
			continue
		}
		current = append(current, v)
		budget -= cost
	}
	result.Suggestions = current
	return later
}

func applyTiming(ideas []schedule.Idea, history []schedule.Turn, now time.Time) {
	for i := range ideas {
		v := &ideas[i]
		if !exam.MatchString(v.Item.Title+" "+v.Requirement) || v.Item.Kind != "goal" {
			continue
		}
		for _, turn := range history {
			if !exam.MatchString(turn.Question) || turn.Answer == "Skip" {
				continue
			}
			v.Item.Deadline = naturalDate(turn.Answer, now)
			if v.Item.Deadline == "" {
				if window := softTiming(turn.Answer, now); window != "" {
					v.Item.Notes += " Target window · " + window + " (tentative)."
				}
				v.Why += " I’ll keep the deadline open."
			}
		}
	}
}

// Limit each paid turn to one interpretation. Estimate the space required by
// the strict JSON fields and leave any remaining topics for explicit review.
func providerPart(q string, limit int) (string, []string) {
	groups := lifeClauses(q)
	if len(groups) < 2 {
		return q, nil
	}
	remaining := limit - 90
	size := 0
	for i, group := range groups {
		cost := 144 + len(group)/3
		if i > 0 && (remaining < cost || size+len(group) > 10000) {
			return strings.Join(groups[:i], "\n"), groups[i:]
		}
		remaining -= cost
		size += len(group)
	}
	return q, nil
}

func localPreferences(result *interpretation, p Preferences) {
	for _, text := range result.Preferences {
		lower := strings.ToLower(text)
		preferred := ""
		switch {
		case strings.Contains(lower, "morning"):
			preferred = p.Study
		case strings.Contains(lower, "evening"):
			preferred = clockBefore(p.Sleep, min(120, clockMinutes(p.Sleep)-clockMinutes(p.Wake)))
		default:
			continue
		}
		for i := range result.Suggestions {
			v := &result.Suggestions[i]
			if v.Kind != "goal" || v.Preferred != "" || v.Category == "Work" || !strings.Contains(lower, "prefer") {
				continue
			}
			v.Preferred = preferred
			v.Why += " I’ll aim for your preferred time when there’s room."
		}
	}
}

func softTiming(answer string, now time.Time) string {
	s := strings.ToLower(answer)
	if strings.Contains(s, "next month") {
		return now.AddDate(0, 0, 1-now.Day()).AddDate(0, 1, 0).Format("January 2006")
	}
	for m := time.January; m <= time.December; m++ {
		if strings.Contains(s, strings.ToLower(m.String())) {
			year := now.Year()
			if m < now.Month() {
				year++
			}
			if y := yearPattern.FindString(s); y != "" {
				year = number(y)
			}
			return m.String() + " " + strconv.Itoa(year)
		}
	}
	return ""
}

var yearPattern = regexp.MustCompile(`\b20\d\d\b`)
