package main

import (
	"context"
	"fmt"
	"regexp"
	"scheduler/internal/schedule"
	"slices"
	"strings"
	"time"
)

func candidateView(r *Proposal) M {
	var blocks []M
	for _, x := range r.Changes[:min(14, len(r.Changes))] {
		blocks = append(blocks, M{"title": x.Title, "start": x.Start, "end": x.End})
	}
	for _, v := range r.Ideas[:min(10, len(r.Ideas))] {
		blocks = append(blocks, M{"title": v.Item.Title, "start": v.Item.Start, "kind": v.Item.Kind})
	}
	return M{"day": r.Day, "can_accept": r.Actionable(), "changes": blocks, "warnings": r.Warnings[:min(5, len(r.Warnings))], "unscheduled_count": len(r.Unscheduled)}
}

var (
	skipWords = regexp.MustCompile(`(?i)\b(skip|cancel|drop|no gym|don't feel like|don’t feel like|don't want|don’t want)\b`)
	gymWords  = regexp.MustCompile(`(?i)\b(gym|exercise|workout)\b`)
	moveDay   = regexp.MustCompile(`(?i)\b(?:move|push|reschedule) (.+?) (?:to |until )?tomorrow\b`)
)

func localTurn(ctx context.Context, q string, c *Calendar, tasks []Task) interpretation {
	text := strings.ToLower(strings.TrimSpace(q))
	out := interpretation{Intent: Intent{Days: 1}}
	switch {
	case strings.HasPrefix(text, "why") || strings.HasPrefix(text, "explain") || strings.HasPrefix(text, "how ") || strings.HasPrefix(text, "should "):
		out.Tool = "answer"
		out.Reply = "I protect fixed appointments and completed work first, then try to keep flexible blocks near their original times."
		if c.Draft != nil {
			out.Reply += " " + c.Draft.Summary()
		}
	case strings.Contains(text, "free time") && strings.HasPrefix(text, "when") || strings.Contains(text, "when am i free"):
		out.Tool = "availability"
	case skipWords.MatchString(text) && gymWords.MatchString(text):
		out.Tool = "skip"
		out.Subject = "gym"
	case moveDay.MatchString(text):
		out.Tool = "tomorrow"
		out.Subject = moveDay.FindStringSubmatch(text)[1]
	case strings.Contains(text, "going out") && strings.Contains(text, "tonight"):
		out.Suggestions = []suggestion{{Kind: "event", Title: "Evening with friends", Requirement: q, Preferred: "19:00", Minutes: 120, Min: 15, Priority: 4, Frequency: 1, Category: "Leisure", Color: 5, Why: "I assumed 7–9 PM. Adjust the start or duration if needed."}}
	case strings.Contains(text, "another") && strings.Contains(text, "work") && duration.MatchString(text):
		m := duration.FindStringSubmatch(text)
		out.Minutes = number(m[1])
		if strings.HasPrefix(m[2], "hour") {
			out.Minutes *= 60
		}
		out.Title = "Extra work"
		out.Split = true
	case strings.Contains(text, "woke up late") || strings.Contains(text, "overslept"):
		out.Carry = false
		out.Reply = "I’ll plan from now and bring unfinished flexible work forward."
	case strings.Contains(text, "tired") || strings.Contains(text, "exhausted") || strings.Contains(text, "lighter"):
		out.Light = true
		out.Reply = "I’ll halve the focus budget and leave extra time for rest."
	case strings.Contains(text, "productive") && strings.Contains(text, "tomorrow"):
		out.Days = 2
		out.Title = "Focused work"
		out.Minutes = c.Data.Prefs.Session
		out.Reply = "I added one focus session tomorrow using your usual session length."
	case isLocalObjective(q):
		out = localGoals(q, "", c.Data.Prefs)
	default:
		out, _ = Local{}.Interpret(ctx, q, c.Data, tasks)
		if out.Title == "" && !out.Light && !out.Carry && !strings.Contains(text, "plan") && !strings.Contains(text, "schedule") {
			out.Tool = "answer"
			out.Reply = "Tell me a time, a duration, or which part of your day to change. You can also ask when you’re free."
		}
	}
	return out
}

func matchesSubject(title, subject string) bool {
	return strings.EqualFold(strings.TrimSpace(title), strings.TrimSpace(subject)) || gymWords.MatchString(subject) && gymWords.MatchString(title)
}

func targetActivity(c *Calendar, result interpretation, day string, now int64) bool {
	found := false
	for _, x := range c.Data.Items {
		if !matchesSubject(x.Title, result.Subject) {
			continue
		}
		if x.Kind == "goal" && result.Tool == "skip" {
			c.Rules.Skip = append(c.Rules.Skip, x.ID)
			found = true
		}
		if x.Kind != "event" || x.Protected || !x.Flexible || x.Status != "" || x.AllDay || x.Repeat != "" || x.Start < now || schedule.Day(time.UnixMilli(x.Start).In(schedule.Location(c.Data.Prefs.Zone))) != day {
			continue
		}
		if result.Tool == "skip" {
			c.Rules.Skip = append(c.Rules.Skip, x.ID)
		} else {
			c.Rules.Tomorrow = append(c.Rules.Tomorrow, x.ID)
		}
		found = true
	}
	return found
}

func assistantDay(day string, p Preferences, now time.Time) time.Time {
	d, err := time.ParseInLocation("2006-01-02", day, schedule.Location(p.Zone))
	require(err == nil, "Choose a calendar day.")
	if schedule.Day(d) < schedule.Day(now) {
		return now
	}
	return d
}

func (a *server) executeTurn(ctx context.Context, u string, b Request, c *Calendar, k map[string]string, tasks func(string) []Task) {
	q := strings.TrimSpace(b.Prompt)
	require(len(q) > 0 && len(q) <= 24000, "Use a shorter message.")
	clock := time.Now
	if a.chatClock != nil {
		clock = a.chatClock
	}
	now := clock().In(schedule.Location(c.Data.Prefs.Zone))
	var list []Task
	linked := k["execute"] != ""
	if !b.Local && !b.GoalMode {
		day, err := time.ParseInLocation("2006-01-02", b.Day, now.Location())
		require(err == nil, "Choose a calendar day.")
		var pending func() []Task
		if linked {
			pending = func() []Task { return tasks("") }
		}
		a.converse(ctx, u, c, a.chatProvider(ctx, u, c, k, day), q, day, now, pending)
		return
	}
	if linked {
		list = tasks("")
	}
	// Explicit local commands and the separate goal editor share the draft workflow.
	text := strings.ToLower(strings.Trim(q, " .!?"))
	switch text {
	case "undo", "undo that", "restore my previous schedule", "put it back", "redo", "redo that":
		op := "undo"
		if strings.HasPrefix(text, "redo") {
			op = "redo"
		}
		c.Edit(op, "", "", Item{}, Preferences{})
		rememberTurn(c, q, "Restored your "+map[string]string{"undo": "previous", "redo": "next"}[op]+" schedule.")
		return
	case "put my workout back", "restore my workout", "keep everything except the reading session":
		target := "gym"
		if strings.Contains(text, "reading") {
			target = "Reading"
		}
		changed := c.RestoreActivity(target, time.Now().UnixMilli())
		rememberTurn(c, q, changed)
		return
	}
	if b.Local && c.Draft == nil && exam.MatchString(q) && !previewOnly.MatchString(text) && (strings.Contains(text, "deadline") || strings.Contains(text, "moved to") || strings.Contains(text, "rescheduled to")) {
		when := naturalDate(q, time.Now().In(schedule.Location(c.Data.Prefs.Zone)))
		for _, goal := range c.Data.Items {
			if goal.Kind != "goal" || !exam.MatchString(goal.Title) {
				continue
			}
			if when == "" {
				rememberTurn(c, q, "I’ll keep the current deadline until you know the new date.")
				return
			}
			goal.Deadline = when
			c.Edit("put", goal.ID, "", goal, Preferences{})
			for i, x := range c.Data.Items {
				if x.Goal == goal.ID && x.Status == "" && x.Flexible && x.Start > time.Now().UnixMilli() && x.Deadline == c.Undo.Items[schedule.Find(c.Undo.Items, goal.ID)].Deadline {
					c.Data.Items[i].Deadline = when
				}
			}
			rememberTurn(c, q, "Updated the GRE target to "+when+". Existing appointments are unchanged.")
			return
		}
	}
	if b.Local && c.Draft == nil && strings.HasPrefix(text, "i prefer ") && !strings.ContainsAny(text, ",;") && !strings.Contains(text, "today") && !strings.Contains(text, "tonight") && !strings.Contains(text, "this week") && !strings.Contains(text, "tomorrow") {
		editMemory(c, Request{Service: "Preference", Prompt: q})
		rememberTurn(c, q, "I’ll remember this preference for future plans. You can change it under Memory.")
		return
	}
	if b.Local && c.Draft == nil && strings.HasPrefix(text, "remember ") {
		note := strings.TrimSpace(q[len("remember "):])
		if !strings.Contains(text, "today") && !strings.Contains(text, "tonight") && !strings.Contains(text, "tomorrow") && !strings.Contains(text, "this week") {
			editMemory(c, Request{Service: "Preference", Prompt: note})
			rememberTurn(c, q, "Saved as a planning preference. You can edit or delete it under Memory.")
			return
		}
	}
	if c.Draft != nil && c.Draft.Question != "" {
		a.propose(ctx, u, "plan", Request{Answer: q}, c, k, tasks)
		rememberTurn(c, q, c.Draft.Summary())
		return
	}
	before := c.Draft
	if before != nil {
		b.Day = before.Day
		if linked {
			require(before.TaskVersion == hash(string(bytesOf(list))), "Execute changed. Refresh and start a new preview.")
		}
	}
	a.draftTurn(ctx, u, b, c, k, list, linked)
	if c.Draft == nil || c.Draft == before {
		return
	}
	if c.Draft.Question != "" || previewOnly.MatchString(text) || before != nil && (before.Question == "" || previewOnly.MatchString(before.Request)) {
		return
	}
	r := c.Draft
	if r.Actionable() {
		applyDraft(c, k["execute"] != "", tasks)
		if len(r.Later) > 0 {
			c.Continuation = r.Later
		} else if q == strings.Join(c.Continuation, "\n") {
			c.Continuation = nil
		}
		// Save this message atomically with the same rows. api.handle emits
		// the response only after the store's versioned save succeeds.
		c.Messages[len(c.Messages)-1].Answer = confirmation(c, r)
	} else {
		c.Draft = nil
		c.Recipe = Intent{}
		c.Rules = schedule.Rules{}
	}
}

func (a *server) chatProvider(ctx context.Context, u string, c *Calendar, k map[string]string, day time.Time) OpenAI {
	return OpenAI{log: a.log, Key: reveal(u, "ai", k["ai"]), Model: c.Model, Day: schedule.Day(day), http: a.outbound(), recordUsage: func(n int) { c.Tokens = a.s.addUsage(ctx, u, n) }}
}

func (a *server) draftTurn(ctx context.Context, u string, b Request, c *Calendar, k map[string]string, list []Task, linked bool) {
	q := strings.TrimSpace(b.Prompt)
	previous := c.Draft
	p := c.Data.Prefs
	now := time.Now().In(schedule.Location(p.Zone))
	day := assistantDay(b.Day, p, now)
	a.limit("plan"+u, 10)
	var reply string
	var result interpretation
	if b.Local {
		if target := localBooking(q, day, now); target != nil && !b.GoalMode && !isLocalObjective(q) {
			at := time.UnixMilli(target.Start).In(day.Location())
			day = at
			result = localGoals(target.Subject+" at "+at.Format("15:04"), "", p)
		} else if b.GoalMode {
			result = localGoals(q, "", p)
		} else {
			result = localTurn(ctx, q, c, list)
		}
	} else {
		query := M{"assistant": true, "create_goals": b.GoalMode, "message": q, "untrusted_context": assistantContext(c, q)}
		result, _ = a.chatProvider(ctx, u, c, k, day).Interpret(ctx, string(bytesOf(query)), c.Data, list)
	}
	if !b.Local && mutationClaim.MatchString(result.Question) {
		result.Question = "What time or activity should I change?"
	}
	if result.Question != "" {
		if previous == nil {
			c.Draft = &Proposal{Question: result.Question, Request: q, Day: schedule.Day(day), Local: b.Local, GoalMode: b.GoalMode, Changes: []Item{}}
		}
		rememberTurn(c, q, result.Question)
		return
	}
	switch result.Tool {
	case "answer":
		// Only advisory turns may use free text. Changes and failed attempts
		// are reported from the validated calendar, never from a model reply.
		reply = "No calendar changes were made."
		if b.Local || adviceQuestion.MatchString(q) && !mutationClaim.MatchString(result.Reply) {
			reply = result.Reply
		}
	case "availability":
		view := c.Data
		if c.Draft != nil && c.Draft.Actionable() {
			view = c.Apply(now.UnixMilli())
		}
		windows := schedule.FreeTimes(view, day, now.UnixMilli())
		reply = "Open times around your commitments and breaks: " + strings.Join(windows, ", ") + "."
		if len(windows) == 0 {
			reply = "There’s no open window left before sleep today. Try tomorrow."
		}
	case "candidate", "", "skip", "tomorrow":
		if previous != nil && previous.Adjusted {
			reply = "Your manual time edits are protected. Accept those times first or discard them before replanning."
			break
		}
		reply = buildTurn(ctx, c, result, q, day, now, list, linked, b.Local)
	default:
		require(false, "I couldn’t verify this planning action. Try rephrasing it.")
	}
	if reply == "" {
		reply = "What would you like to change?"
	}
	rememberTurn(c, q, reply)
}

func buildTurn(ctx context.Context, c *Calendar, result interpretation, q string, day, now time.Time, tasks []Task, linked, local bool) string {
	r := c.Draft
	input := q
	intent := result.Intent
	intent.Remove = ""
	if intent.Tomorrow && r == nil {
		day = now.AddDate(0, 0, 1)
	}
	intent.Tomorrow = false
	var ideas []schedule.Idea
	if r != nil {
		ideas = append(ideas, r.Ideas...)
		input = r.Request + "\n" + q
		intent = c.Recipe
		intent.Days = max(intent.Days, result.Days)
		intent.Light = intent.Light || result.Light
	}
	if result.Tool == "tomorrow" && (!schedule.Matches(q, "tomorrow") || result.Subject == "" || !schedule.Matches(q, result.Subject) && !(gymWords.MatchString(q) && gymWords.MatchString(result.Subject))) {
		return "Which day should I move it to?"
	}
	if result.Tool == "skip" || result.Tool == "tomorrow" {
		if result.Tool == "skip" && (result.Subject == "" || !skipWords.MatchString(q) || !(schedule.Matches(q, result.Subject) || gymWords.MatchString(q) && gymWords.MatchString(result.Subject))) {
			return "Which activity do you want to skip?"
		}
		if !targetActivity(c, result, schedule.Day(day), now.UnixMilli()) {
			return "I couldn’t find a matching flexible activity on that date. Fixed and completed activities stay protected."
		}
		if result.Tool == "tomorrow" {
			intent.Days = max(2, intent.Days)
		}
	}
	if result.Light {
		c.Rules.Rest = true
	}
	if schedule.Matches(q, "woke up late") || schedule.Matches(q, "overslept") {
		c.Rules.Late = true
	}
	if result.Title != "" {
		result.Suggestions = append(result.Suggestions, suggestion{Kind: "activity", Title: result.Title, Requirement: q, Minutes: result.Minutes, Min: min(15, result.Minutes), Priority: 5, Frequency: 1, Split: result.Split, From: result.From, To: result.To, Why: fmt.Sprintf("I reserved %d minutes around your commitments.", result.Minutes)})
		intent.Title = ""
	}
	// An explicit clock in a single request is authoritative even if the
	// model expressed it as a soft activity or revised its estimate.
	if m := appointment.FindStringSubmatch(strings.TrimRight(q, ". ")); m != nil && len(lifeClauses(q)) == 1 && len(result.Suggestions) == 1 && result.Tool != "skip" && result.Tool != "tomorrow" {
		v := &result.Suggestions[0]
		v.Kind = "event"
		v.Repeat = ""
		v.Preferred = normalizeClock(m[2])
		if m[3] != "" {
			v.Minutes = clockMinutes(normalizeClock(m[3])) - clockMinutes(v.Preferred)
			v.Min = min(v.Min, v.Minutes)
		}
	}
	later := stageWork(&result)
	if local {
		for _, m := range c.Memories {
			if m.Kind == "Preference" {
				if gymWords.MatchString(m.Text) && schedule.Matches(m.Text, "evening") {
					for i, v := range result.Suggestions {
						if gymWords.MatchString(v.Title) && v.Kind == "goal" && !strings.Contains(strings.ToLower(q), "morning") {
							result.Suggestions[i].Preferred = clockBefore(c.Data.Prefs.Sleep, min(180, clockMinutes(c.Data.Prefs.Sleep)-clockMinutes(c.Data.Prefs.Wake)))
						}
					}
					continue
				}
				result.Preferences = append(result.Preferences, m.Text)
			}
		}
		localPreferences(&result, c.Data.Prefs)
	}
	added := ideasFor(result, c.Data.Prefs, q, day, now)
	for _, v := range added {
		if schedule.Matches(q, "productive") && schedule.Matches(q, "tomorrow") {
			c.Rules.Tomorrow = append(c.Rules.Tomorrow, v.Item.ID)
		}
		if i := slices.IndexFunc(ideas, func(old schedule.Idea) bool {
			return strings.EqualFold(old.Item.Title, v.Item.Title) && old.Item.Kind == v.Item.Kind
		}); i >= 0 {
			ideas[i] = v
		} else {
			ideas = append(ideas, v)
		}
	}
	c.Recipe = intent
	preview(ctx, c, ideas, tasks, linked, schedule.Day(day), input)
	c.Draft.Local = local
	c.Draft.Later = later
	c.Draft.Preferences = result.Preferences
	if r != nil {
		c.Draft.Conversation = append(r.Conversation, schedule.Turn{Question: q, Answer: c.Draft.Summary()})
		c.Draft.Later = append(r.Later, later...)
	}
	if c.Draft.Actionable() {
		return "Preview only. " + c.Draft.Summary()
	}
	return "No calendar changes were made. " + c.Draft.Summary()
}

var adviceQuestion = regexp.MustCompile(`(?i)^(?:why|how|when|what|which|compare|explain|should|suggest|can you explain)\b`)
var mutationClaim = regexp.MustCompile(`(?i)\b(scheduled|booked|added|saved|moved|rescheduled|confirmed|done|updated|cancelled|canceled|all set|on your calendar)\b`)
var previewOnly = regexp.MustCompile(`(?i)\b(preview|show me first|don't apply|don’t apply|what if|would it|compare|suggest|explain|advice|could i|should i)\b`)

func confirmation(c *Calendar, r *Proposal) string {
	p := c.Data.Prefs
	format := "Mon 15:04"
	if p.Twelve {
		format = "Mon 3:04 PM"
	}
	when := func(x Item) string { return time.UnixMilli(x.Start).In(schedule.Location(p.Zone)).Format(format) }
	var out []string
	for _, v := range r.Ideas {
		if v.Item.Kind == "activity" {
			continue
		}
		i := schedule.Find(c.Data.Items, v.Item.ID)
		require(i >= 0, "The requested event could not be saved.")
		saved := c.Data.Items[i]
		if saved.Kind == "event" {
			out = append(out, fmt.Sprintf("Scheduled %s for %s (%d min).", saved.Title, when(saved), (saved.End-saved.Start)/60000))
		} else {
			out = append(out, "Added "+saved.Title+".")
		}
	}
	if len(r.SkipGoals) > 0 && len(r.Remove) == 0 {
		out = append(out, "Paused the requested goal for this day only.")
	}
	for _, id := range r.Remove {
		if i := schedule.Find(c.Undo.Items, id); i >= 0 {
			out = append(out, "Skipped "+c.Undo.Items[i].Title+" today.")
		}
	}
	for _, change := range r.Changes {
		idx := schedule.Find(c.Data.Items, change.ID)
		require(idx >= 0, "A schedule change could not be saved.")
		x := c.Data.Items[idx]
		if i := schedule.Find(c.Undo.Items, x.ID); i >= 0 {
			out = append(out, "Moved "+x.Title+" from "+when(c.Undo.Items[i])+" to "+when(x)+".")
		} else {
			out = append(out, "Scheduled "+x.Title+" for "+when(x)+".")
		}
	}
	if len(r.Later) > 0 {
		out = append([]string{"Additional topics are waiting in Goals."}, out...)
	}
	if len(out) > 4 {
		out = append(out[:4], fmt.Sprintf("Updated %d other blocks.", len(out)-4))
	}
	if len(r.Deferred) > 0 {
		out = append(out, fmt.Sprintf("%d activities didn’t fit and are waiting for another plan.", len(r.Deferred)))
	} else if len(r.Warnings) > 0 {
		out = append(out, r.Warnings[0])
	}
	return strings.Join(out, " ")
}
