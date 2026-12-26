package main

import (
	"encoding/json"
	"fmt"

	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"scheduler/internal/schedule"
	"strings"
	"sync"
	"time"
)

type problem string

func require(ok bool, message string) {
	if !ok {
		panic(problem(message))
	}
}

type Request struct {
	Answer                                                                                   string
	Account, Updated, Username, Password, Invite, Zone, Key, Service, Model, ID, Prompt, Day string
	Version                                                                                  int
	Item                                                                                     Item
	Prefs                                                                                    Preferences
	Local, GoalMode                                                                          bool
}
type server struct {
	chatClock func() time.Time
	client    *http.Client
	log       *slog.Logger
	s         *store
	origin    string
	mu        sync.Mutex
	window    time.Time
	hits      map[string]int
	planning  sync.Map
}

func (a *server) limit(key string, n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.window) > time.Minute {
		a.window = time.Now()
		a.hits = map[string]int{}
	}
	a.hits[key]++
	if a.hits[key] > n {
		fail(429, "rate_limit", "Too many requests. Retry in one minute.")
	}
}

func (a *server) handle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	op := strings.TrimPrefix(r.URL.Path, "/api/")
	b := decodeRequest(w, r, op)
	s := a.s
	cookie := func(t string, age int) {
		http.SetCookie(w, &http.Cookie{Name: "scheduler", Value: t, MaxAge: age, HttpOnly: true, Secure: strings.HasPrefix(a.origin, "https"), Path: "/", SameSite: http.SameSiteStrictMode})
	}
	if op == "login" {
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		a.limit("login"+ip, 15)
		t := s.login(ctx, strings.TrimSpace(b.Username), b.Password, b.Invite, b.Zone)
		cookie(t, 2592000)
		fmt.Fprint(w, "true")
		return
	}
	ck, e := r.Cookie("scheduler")
	u := ""
	if e == nil {
		u = s.owner(ctx, ck.Value, op == "logout")
	}
	if op == "logout" {
		cookie("", -1)
		fmt.Fprint(w, "true")
		return
	}
	if u == "" {
		fail(401, "unauthenticated", "Sign in required")
	}
	if b.Account != "" && b.Account != u {
		fail(403, "account_changed", "Account changed. Reload this tab.")
	}
	if op == "chat" || op == "test" || op == "plan" || op == "revise" {
		if _, loaded := a.planning.LoadOrStore(u, struct{}{}); loaded {
			fail(409, "planning_busy", "A planning request is already running.")
		}
		defer a.planning.Delete(u)
	}
	if op == "complete" || op == "tasks" || op == "credentials" {
		a.limit("integration"+u, 60)
	}
	var receiptKey receipt
	if key := r.Header.Get("Idempotency-Key"); key != "" && (changesData(op) || op == "discard" || op == "adjust" || op == "revise") {
		require(validKey.MatchString(key), "Invalid idempotency key")
		b.Password = ""
		b.Key = ""
		b.Invite = ""
		receiptKey = receipt{key, hash(op + string(bytesOf(b)))}
	}
	loadStart := time.Now()
	c, k := s.load(ctx, u)
	if op == "chat" && a.log != nil {
		a.log.Info("load calendar", "request_id", requestID(ctx), "duration_us", time.Since(loadStart).Microseconds())
	}
	if receiptKey.Key != "" && s.replay(ctx, u, receiptKey) {
		c, k = s.load(ctx, u)
		respond(w, u, c, k)
		return
	}
	if op != "read" && op != "tasks" && c.Version != b.Version {
		stale()
	}
	now := time.Now().UnixMilli()
	tasks := func(id string) []Task { return a.execute(ctx, reveal(u, "execute", k["execute"]), id, b.Updated) }
	switch op {
	case "read":
	case "tasks", "complete":
		if op == "complete" {
			require(b.ID != "" && b.Updated != "", "Refresh the task first")
		} else {
			require(b.ID == "", "Use explicit completion")
		}
		json.NewEncoder(w).Encode(tasks(b.ID))
		return
	case "credentials":
		require(c.Draft == nil, "Finish the schedule preview first")
		require(b.Service == "ai" || b.Service == "execute", "Invalid service")
		if b.Key == "" {
			delete(k, b.Service)
		} else {
			require(len(b.Key) >= 12 && len(b.Key) <= 512 && !strings.ContainsAny(b.Key, " \n\r"), "Invalid credential")
			if b.Service == "execute" {
				a.execute(ctx, b.Key, "", "")
			} else {
				require(regexp.MustCompile("^[a-zA-Z0-9._:-]{1,100}$").MatchString(b.Model), "Invalid model")
				c.Model = b.Model
			}
			k[b.Service] = seal(u, b.Service, b.Key)
		}
		c.Draft = nil
	case "occurrence", "put", "delete", "prefs", "undo", "redo":
		c.Edit(op, b.ID, b.Day, b.Item, b.Prefs)
	case "plan", "test":
		a.propose(ctx, u, op, b, &c, k, tasks)
	case "revise":
		a.revise(ctx, &c, b, tasks, k["execute"] != "")
	case "adjust":
		require(c.Draft != nil, "Missing proposal")
		i := schedule.Find(c.Draft.Changes, b.Item.ID)
		require(i >= 0, "Unknown proposal item")
		v := &c.Draft.Changes[i]
		require(b.Item.End-b.Item.Start == v.End-v.Start, "Keep proposed duration")
		c.Draft.Adjusted = true
		v.Start = b.Item.Start
		v.End = b.Item.End
		c.Apply(now)
	case "accept":
		applyDraft(&c, k["execute"] != "", tasks)
	case "memory":
		editMemory(&c, b)
	case "chat":
		undo := c.Undo
		a.executeTurn(ctx, u, b, &c, k, tasks)
		if c.Undo == undo {
			op = "conversation"
		}
	case "discard":
		c.Draft = nil
		c.Recipe = Intent{}
		c.Rules = schedule.Rules{}
	default:
		require(false, "Unknown operation")
	}
	commitStart := time.Now()
	if op != "read" {
		if !s.save(ctx, u, op, &c, k, receiptKey) {
			if !s.replay(ctx, u, receiptKey) {
				stale()
			}
			c, k = s.load(ctx, u)
		}
	}
	if r.Header.Get("Accept") == "text/event-stream" && (op == "chat" || op == "conversation" || op == "undo" || op == "redo") {
		w.Header().Add("Server-Timing", fmt.Sprintf("commit;dur=%.3f", float64(time.Since(commitStart).Microseconds())/1000))
		published := time.Now()
		streamResult(w, op, calendarState(u, c, k))
		if a.log != nil {
			a.log.Info("publish response", "request_id", requestID(ctx), "commit_us", published.Sub(commitStart).Microseconds(), "publish_us", time.Since(published).Microseconds(), "calendar", op != "conversation")
		}
		return
	}
	respond(w, u, c, k)
}

var validKey = regexp.MustCompile("^[a-zA-Z0-9_-]{16,96}$")

func stale() { fail(409, "stale_revision", "Schedule changed. Reload before editing.") }

type State struct {
	Threads           map[string]string
	Continuation      []string
	Messages          []schedule.Turn
	Memories          []schedule.Memory
	Redo              bool
	User              string
	Data              Data
	Version           int
	Draft             *Proposal
	Undo, AI, Execute bool
	Origin            string
	Tokens            int
	Model             string
}

func respond(w http.ResponseWriter, u string, c Calendar, k map[string]string) {
	json.NewEncoder(w).Encode(calendarState(u, c, k))
}

// No response bytes are sent until the conditional save has succeeded.
// Deliver the authoritative state first, including recurrence exceptions and
// deletions. The transcript follows separately, without a second calendar copy.
func streamResult(w http.ResponseWriter, op string, state State) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	emit := func(name string, payload any) bool {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, bytesOf(payload)); err != nil {
			return false
		}
		return http.NewResponseController(w).Flush() == nil
	}
	if op == "conversation" {
		emit("assistant.completed", M{"state": state})
		return
	}
	kind := "calendar.updated"
	if op == "undo" || op == "chat" && !state.Undo && state.Redo {
		kind = "calendar.undo.completed"
	}
	if op == "redo" {
		kind = "calendar.redo.completed"
	}
	turns := state.Messages
	state.Messages = nil
	if !emit(kind, M{"state": state, "sent": time.Now().UnixMilli()}) {
		return
	}
	emit("assistant.completed", M{"revision": state.Version, "messages": turns})
}
func calendarState(u string, c Calendar, k map[string]string) State {
	threads := map[string]string{}
	for id, turns := range c.Archives {
		if len(turns) > 0 {
			title := []rune(turns[0].Question)
			threads[id] = string(title[:min(60, len(title))])
		}
	}
	return State{Threads: threads, Continuation: c.Continuation, Messages: c.Messages, Memories: c.Memories, Redo: c.Redo != nil, User: u, Data: c.Data, Version: c.Version, Draft: c.Draft, Undo: c.Undo != nil, AI: k["ai"] != "", Execute: k["execute"] != "", Origin: os.Getenv("EXECUTE_ORIGIN"), Tokens: c.Tokens, Model: c.Model}
}

func applyDraft(c *Calendar, linked bool, tasks func(string) []Task) {
	require(c.Draft.Actionable(), "There are no changes to accept. Resolve any conflicts or try a different time.")
	require(c.Draft != nil, "No active proposal")
	if linked {
		active := map[string]bool{}
		current := tasks("")
		if c.Draft.TaskVersion != hash(string(bytesOf(current))) {
			fail(409, "execute_changed", "Execute changed. Discard and refresh.")
		}
		for _, t := range current {
			active[t.ID] = t.Completed == ""
		}
		for _, x := range c.Draft.Changes {
			require(x.Task == "" || active[x.Task], "Execute task changed. Discard and refresh.")
		}
	}
	next := c.Apply(time.Now().UnixMilli())
	c.Backup()
	c.Data = next
	c.Recipe = Intent{}
	c.Rules = schedule.Rules{}
	c.Draft = nil
}
