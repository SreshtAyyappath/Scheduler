package main

import (
	"scheduler/internal/schedule"
	"slices"
	"strings"
	"unicode/utf8"
)

func editMemory(c *Calendar, b Request) {
	if b.Service == "new_chat" || b.Service == "resume_chat" {
		require(c.Draft == nil, "Finish the pending preview before switching conversations.")
		if c.Archives == nil {
			c.Archives = map[string][]schedule.Turn{}
		}
		var next []schedule.Turn
		if b.Service == "resume_chat" {
			next = c.Archives[b.ID]
			require(len(next) > 0, "Conversation unavailable.")
			delete(c.Archives, b.ID)
		}
		if len(c.Messages) > 0 {
			require(len(c.Archives) < 20, "Clear an old conversation before starting another.")
			c.Archives[token()] = c.Messages
		}
		c.Messages = next
		return
	}
	if b.Service == "clear_history" {
		c.Messages = nil
		return
	}
	i := slices.IndexFunc(c.Memories, func(m schedule.Memory) bool { return m.ID == b.ID })
	if b.ID != "" {
		require(i >= 0, "That memory is no longer available.")
	}
	if b.Service == "delete" {
		require(i >= 0, "Select a memory.")
		c.Memories = slices.Delete(c.Memories, i, i+1)
		return
	}
	require(b.Service == "Preference" || b.Service == "Routine" || b.Service == "Observation", "Choose a memory type.")
	text := strings.TrimSpace(b.Prompt)
	require(len(text) > 0 && len(text) <= 500, "Use a brief note without secrets.")
	require(!strings.Contains(text, "sk-") && !strings.Contains(strings.ToLower(text), "bearer "), "Keep credentials in AI configuration.")
	if i >= 0 {
		c.Memories[i] = schedule.Memory{ID: b.ID, Kind: b.Service, Text: text}
		return
	}
	require(len(c.Memories) < 100, "Remove an old note before saving another.")
	c.Memories = append(c.Memories, schedule.Memory{ID: token(), Kind: b.Service, Text: text})
}

func rememberTurn(c *Calendar, q, answer string) {
	c.Messages = append(c.Messages, schedule.Turn{Question: q, Answer: answer})
	if len(c.Messages) > 80 {
		c.Messages = c.Messages[len(c.Messages)-80:]
	}
}

// Bound UTF-8 excerpts without losing a correction at the end of a long message.
func excerpt(s string, budget int) string {
	if len(s) <= budget {
		return s
	}
	cut := budget * 2 / 3
	tail := len(s) - budget/3 + 9
	for !utf8.RuneStart(s[cut]) {
		cut--
	}
	for tail < len(s) && !utf8.RuneStart(s[tail]) {
		tail++
	}
	return s[:cut] + " […] " + s[tail:]
}

// Estimate three UTF-8 bytes per token for mixed text and JSON. The separate
// serialized context limit still bounds requests with unusually dense input.
func assistantContext(c *Calendar, query string) M {
	terms := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if len(word) >= 3 {
			terms[strings.Trim(word, ".,!?")] = true
		}
	}
	memories := slices.Clone(c.Memories)
	slices.Reverse(memories)
	score := func(m schedule.Memory) int {
		hits := 0
		for _, word := range strings.Fields(strings.ToLower(m.Text)) {
			if terms[strings.Trim(word, ".,!?")] {
				hits++
			}
		}
		return hits
	}
	slices.SortStableFunc(memories, func(a, b schedule.Memory) int { return score(b) - score(a) })
	var notes []string
	remaining := 1500 * 3
	for _, m := range memories {
		text := m.Kind + " · " + m.Text
		if len(text) > remaining {
			continue
		}
		notes = append(notes, text)
		remaining -= len(text) + 4
	}
	var turns []M
	remaining = 10000 * 3
	for i := len(c.Messages) - 1; i >= 0 && remaining >= 800; i-- {
		t := c.Messages[i]
		question := excerpt(t.Question, remaining*4/5)
		answer := excerpt(t.Answer, remaining-len(question)-100)
		turn := M{"Question": question, "Answer": answer}
		if len(t.Changes) > 0 && len(bytesOf(t.Changes))+len(bytesOf(turn))+20 <= remaining {
			turn["Changes"] = t.Changes
		}
		remaining -= len(bytesOf(turn))
		turns = append(turns, turn)
	}
	slices.Reverse(turns)
	out := M{"recent": turns, "notes": notes}
	if len(turns) < len(c.Messages) {
		out["earlier_turns_omitted"] = len(c.Messages) - len(turns)
	}
	if r := c.Draft; r != nil {
		out["pending"] = candidateView(r)
		out["question"] = r.Question
	}
	return out
}
