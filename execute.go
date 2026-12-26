package main

import (
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"regexp"
	"time"
)

func backoff(ctx context.Context, attempt int) {
	base := 100 * time.Millisecond << attempt
	timer := time.NewTimer(base + rand.N(base/2))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		panic(ctx.Err())
	case <-timer.C:
	}
}

type executeClient struct {
	http        *http.Client
	origin, key string
}

var externalID = regexp.MustCompile("^[1-9][0-9]{0,18}$")

func (a *server) execute(ctx context.Context, key, id, updated string) []Task {
	started := time.Now()
	ok := false
	defer func() { measurements.execute.observe(started, !ok) }()
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	remote := executeClient{a.outbound(), os.Getenv("EXECUTE_ORIGIN"), key}
	require(validOrigin(remote.origin), "Set EXECUTE_ORIGIN on the server")
	if id != "" {
		require(externalID.MatchString(id), "Invalid task")
		// Only the user can initiate a write. A lost reply must trigger a read
		// before deciding whether another confirmation is necessary.
		res, err := remote.send(ctx, id, updated)
		if err == nil {
			res.Body.Close()
			if res.StatusCode < 500 {
				checkExecute(res.StatusCode)
			}
		}
	}
	tasks := remote.list(ctx)
	if id != "" {
		for _, task := range tasks {
			if task.ID == id && task.Completed != "" {
				ok = true
				return tasks
			}
		}
		fail(409, "execute_unconfirmed", "Completion unconfirmed. Refresh Execute before retrying.")
	}
	ok = true
	return tasks
}
func checkExecute(code int) {
	switch code {
	case 401, 403:
		fail(502, "execute_auth", "Execute token expired or invalid. Reconnect.")
	case 409:
		fail(409, "execute_changed", "Task changed. Refresh before completing.")
	case 404:
		fail(502, "execute_missing", "Task or integration route missing. Refresh Execute.")
	}
	if code/100 != 2 {
		fail(503, "execute_unavailable", "Execute unavailable. Refresh to verify.")
	}
}
func (c executeClient) send(ctx context.Context, id, updated string) (*http.Response, error) {
	method, path := "GET", "/api/scheduler/tasks"
	if id != "" {
		method = "PATCH"
		path += "/" + id + "/complete"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, nil)
	check(err)
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("X-Request-ID", requestID(ctx))
	req.Header.Set("Origin", c.origin)
	req.Header.Set("X-Execute", "1")
	if id != "" {
		req.Header.Set("X-Task-Updated", updated)
	}
	return c.http.Do(req)
}
func (c executeClient) list(ctx context.Context) []Task {
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			backoff(ctx, attempt-1)
		}
		res, e := c.send(ctx, "", "")
		if e != nil {
			check(ctx.Err())
			continue
		}
		if res.StatusCode >= 500 {
			res.Body.Close()
			continue
		}
		defer res.Body.Close()
		checkExecute(res.StatusCode)
		var tasks []Task
		const limit = 8 << 20
		raw, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if e != nil {
			continue
		}
		if len(raw) > limit || json.Unmarshal(raw, &tasks) != nil || tasks == nil {
			fail(502, "execute_format", "Invalid Execute response")
		}
		seen := make(map[string]bool, len(tasks))
		for _, t := range tasks {
			if seen[t.ID] || !externalID.MatchString(t.ID) || t.Title == "" || len(t.Title) > 9000 {
				fail(502, "execute_format", "Invalid or duplicate task")
			}
			seen[t.ID] = true
		}
		return tasks
	}
	fail(503, "execute_unavailable", "Execute unreachable. Refresh to confirm task status.")
	return nil
}
