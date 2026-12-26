package main

import (
	"context"
	"regexp"
	"scheduler/internal/schedule"
	"strconv"
	"strings"
	"time"
)

var explicitRemoval = regexp.MustCompile(`(?i)\b(remove|delete|cancel|cancelled|canceled)\b`)

func (a *server) propose(ctx context.Context, u, op string, b Request, c *Calendar, k map[string]string, tasks func(string) []Task) {
	question := ""
	var history []schedule.Turn
	if r := c.Draft; r != nil {
		require(op == "plan" && r.Question != "" && strings.TrimSpace(b.Answer) != "", "Preview already open")
		b.Prompt, b.Day, b.Local, b.GoalMode = r.Request, r.Day, r.Local, r.GoalMode
		question = r.Question
		history = append(r.Conversation, schedule.Turn{Question: question, Answer: strings.TrimSpace(b.Answer)})
	} else {
		require(b.Answer == "", "No question pending")
	}
	a.limit("plan"+u, 10)
	require(len(b.Prompt) <= 24000 && len(b.Answer) <= 2000, "This description is too long to process in one pass. Keep the first part here and save the rest for another preview.")
	var provider Provider = Local{}
	var list []Task
	d := c.Data
	if op == "test" {
		b.Prompt = "Plan today"
		d = initial(d.Prefs.Zone).Data
	} else if k["execute"] != "" {
		list = tasks("")
	}
	if !b.Local || op == "test" {
		provider = OpenAI{Key: reveal(u, "ai", k["ai"]), Model: c.Model, Day: b.Day, http: a.outbound(), recordUsage: func(tokens int) { c.Tokens = a.s.addUsage(ctx, u, tokens) }}
	}
	query := b.Prompt
	var remaining []string
	if !b.Local && op == "plan" && (b.GoalMode || isLocalObjective(b.Prompt)) {
		limit, _ := strconv.Atoi(env("MAX_TOKENS", "800"))
		query, remaining = providerPart(b.Prompt, limit)
	}
	if b.GoalMode || question != "" || len(remaining) > 0 {
		query = string(bytesOf(M{"create_goals": b.GoalMode, "request": query, "conversation": history, "final_turn": len(history) >= 3 || b.Answer == "Skip"}))
	}
	var result interpretation
	if b.Local && op == "plan" && (b.GoalMode || isLocalObjective(b.Prompt)) {
		result = localGoals(b.Prompt, b.Answer, d.Prefs)
		if result.Question != "" {
			for _, v := range d.Items {
				upcoming := v.Kind == "event" && v.End > time.Now().UnixMilli() && !v.Flexible
				if exam.MatchString(v.Title) && !v.Paused && (v.Kind == "goal" || upcoming) {
					result.Question = ""
					break
				}
			}
		}
	} else {
		result, _ = provider.Interpret(ctx, query, d, list)
	}
	if op != "plan" {
		return
	}
	if result.Question != "" && len(history) < 3 && b.Answer != "Skip" && !asked(history, result.Question) {
		c.Draft = &Proposal{Day: b.Day, Question: result.Question, Conversation: history, Request: b.Prompt, Local: b.Local, GoalMode: b.GoalMode, Changes: []Item{}}
		return
	}
	later := append(stageWork(&result), remaining...)
	if b.Local {
		localPreferences(&result, d.Prefs)
	}
	require(!b.GoalMode || len(result.Suggestions)+len(result.Preferences) > 0, "No new goal identified. Try describing the outcome or add it manually.")
	intent := result.Intent
	if b.GoalMode || !explicitRemoval.MatchString(b.Prompt) {
		intent.Remove = ""
	}
	now := time.Now().In(schedule.Location(d.Prefs.Zone))
	start, err := time.ParseInLocation("2006-01-02", b.Day, now.Location())
	require(err == nil, "Invalid preview date")
	if schedule.Day(start) < schedule.Day(now) {
		start = now
	}
	if intent.Tomorrow {
		start = now.AddDate(0, 0, 1)
	}
	ideas := ideasFor(result, d.Prefs, b.Prompt, start, now)
	applyTiming(ideas, history, now)
	c.Recipe = intent
	c.Recipe.Tomorrow = false
	preview(ctx, c, ideas, list, k["execute"] != "", schedule.Day(start), b.Prompt)
	c.Draft.Conversation = history
	c.Draft.Later = later
	c.Draft.Preferences = result.Preferences
	c.Draft.GoalMode = b.GoalMode
	c.Draft.Local = b.Local
}

func preview(ctx context.Context, c *Calendar, ideas []schedule.Idea, list []Task, linked bool, day, request string) {
	started := time.Now()
	ok := false
	defer func() { measurements.planner.observe(started, !ok) }()
	c.Draft = c.BuildPreview(ctx, ideas, list, c.Recipe, day, started.UnixMilli())
	c.Draft.Request = request
	if linked {
		c.Draft.TaskVersion = hash(string(bytesOf(list)))
	}
	c.Apply(time.Now().UnixMilli())
	ok = true
}

func (a *server) revise(ctx context.Context, c *Calendar, b Request, tasks func(string) []Task, linked bool) {
	r := c.Draft
	require(r != nil && !r.Adjusted, "Finish this preview first. Replanning would reset your adjusted times.")
	var list []Task
	if linked {
		list = tasks("")
		require(hash(string(bytesOf(list))) == r.TaskVersion, "Execute changed. Discard and replan.")
	}
	ideas := append(append([]schedule.Idea{}, r.Ideas...), r.Blocked...)
	for i, v := range ideas {
		if v.Item.ID != b.ID {
			continue
		}
		x := b.Item
		if x.ID == "" {
			ideas = append(ideas[:i], ideas[i+1:]...)
		} else {
			require(x.ID == b.ID && x.Kind == v.Item.Kind && x.Flexible == v.Item.Flexible && x.Actual == 0 && len(x.Except) == 0, "Cannot change proposal identity")
			if x.Kind != "event" {
				require(x.Start == 0 && x.End == 0 && !x.AllDay && x.Min <= x.Minutes, "Check duration and minimum session")
			}
			ideas[i].Item = x
			ideas[i].Why = "Adjusted by you."
		}
		preview(ctx, c, ideas, list, linked, r.Day, r.Request)
		c.Draft.Conversation, c.Draft.Later, c.Draft.Preferences = r.Conversation, r.Later, r.Preferences
		c.Draft.Local, c.Draft.GoalMode = r.Local, r.GoalMode
		require(len(c.Draft.Ideas)+len(c.Draft.Blocked) == len(ideas), "This edit creates a duplicate or conflict. Choose another time or title.")
		return
	}
	require(false, "Unknown suggestion")
}

func asked(history []schedule.Turn, question string) bool {
	for _, turn := range history {
		if strings.EqualFold(strings.TrimSpace(turn.Question), strings.TrimSpace(question)) {
			return true
		}
	}
	return false
}
