package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProviderCategories(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		wire      upstreamError
		want      providerKind
		transient bool
	}{
		{"quota by type", 429, upstreamError{Type: "insufficient_quota", Message: "Check billing details"}, quotaError, false},
		{"credits before quota", 429, upstreamError{Code: "insufficient_quota", Message: "Your API credits are exhausted"}, creditError, false},
		{"budget before retry", 503, upstreamError{Code: "billing_hard_limit_reached"}, spendError, false},
		{"payment", 429, upstreamError{Message: "Payment required"}, billingError, false},
		{"requests", 429, upstreamError{Code: "rate_limit_exceeded", Message: "Rate limit reached on requests per min (RPM)"}, requestLimit, true},
		{"tokens", 429, upstreamError{Type: "tokens", Code: "rate_limit_exceeded"}, tokenLimit, true},
		{"daily", 429, upstreamError{Type: "tokens", Message: "tokens per day"}, unknownLimit, false},
		{"oversized", 429, upstreamError{Type: "tokens", Message: "Request too large"}, tokenLimit, false},
		{"unknown", 429, upstreamError{}, unknownLimit, false},
		{"credentials", 401, upstreamError{Code: "invalid_api_key"}, authError, false},
		{"model", 404, upstreamError{Code: "model_not_found"}, modelError, false},
		{"model permissions", 403, upstreamError{Message: "project does not have access to model"}, modelError, false},
		{"access", 403, upstreamError{Type: "permission_error"}, accessError, false},
		{"outage", 503, upstreamError{Type: "server_error"}, outageError, true},
		{"bad input", 400, upstreamError{Type: "invalid_request_error"}, responseError, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := upstreamFailure(tc.status, tc.wire, http.Header{}, "", time.Now())
			if err.kind != tc.want || err.transient != tc.transient || err.Error() == "" {
				t.Fatalf("unexpected classification %s transient %t", err.kind, err.transient)
			}
			if !tc.transient && err.wait(t.Context(), 0) {
				t.Fatal("permanent failure retried")
			}
		})
	}
}

func TestProviderDiagnostics(t *testing.T) {
	a := fixture(t)
	id := signup(t, a, "diagnostics")
	key := "sk-proj-" + token()
	var logs bytes.Buffer
	a.log = slog.New(slog.NewJSONHandler(&logs, nil))
	if call(a, id, "credentials", Request{Service: "ai", Key: key, Model: "mock"}).Code != 200 {
		t.Fatal("save key")
	}
	attempts := 0
	mock(a, func(r *http.Request) *http.Response {
		attempts++
		res := response(429, M{"error": M{"type": "requests", "code": "rate_limit_exceeded", "message": "requests per minute for private-user " + key}})
		res.Header.Set("X-Request-ID", "req_test123")
		res.Header.Set("Retry-After", "60")
		res.Header.Set("X-RateLimit-Remaining-Requests", "0")
		res.Header.Set("X-RateLimit-Reset-Requests", "20s")
		res.Header.Set("Set-Cookie", key)
		return res
	})
	w := call(a, id, "test", Request{Version: 1})
	var out struct {
		Code     string
		Provider map[string]string
	}
	check(json.Unmarshal(w.Body.Bytes(), &out))
	if attempts != 1 || w.Code != 429 || w.Header().Get("Retry-After") != "60" || out.Code != "openai_rpm" || out.Provider["x-request-id"] != "req_test123" || out.Provider["error.type"] != "requests" || out.Provider["error.code"] != "rate_limit_exceeded" || out.Provider["x-ratelimit-reset-requests"] != "20s" || out.Provider["x-ratelimit-remaining-requests"] != "0" {
		t.Fatal("diagnostic or retry mismatch")
	}
	for _, v := range []string{key, "private-user", "Set-Cookie"} {
		if strings.Contains(w.Body.String()+logs.String(), v) {
			t.Fatal("sensitive diagnostic")
		}
	}
}

func TestProviderRetriesAndUsage(t *testing.T) {
	a := fixture(t)
	id := signup(t, a, "usage")
	call(a, id, "credentials", Request{Service: "ai", Key: token(), Model: "mock"})
	original, keys := a.s.load(t.Context(), "usage")
	calls := 0
	mock(a, func(r *http.Request) *http.Response {
		calls++
		switch calls {
		case 1:
			res := response(429, M{"error": M{"type": "tokens", "code": "rate_limit_exceeded"}})
			res.Header.Set("Retry-After", "0.3")
			return res
		case 2:
			return response(503, M{"error": M{"type": "server_error"}})
		case 3:
			return response(200, M{"choices": []M{{"message": M{"content": string(bytesOf(interpretation{Intent: Intent{Days: 1}, Suggestions: []suggestion{}}))}}}, "usage": M{"prompt_tokens": 21, "completion_tokens": 3}})
		case 4:
			return response(200, M{"choices": []M{{"message": M{"content": "{}"}}}, "usage": M{"total_tokens": 12, "prompt_tokens": 9, "completion_tokens": 3}})
		default:
			return response(429, M{"error": M{"code": "insufficient_quota"}})
		}
	})
	start := time.Now()
	w := call(a, id, "test", Request{Version: 1})
	if calls != 3 || time.Since(start) < 700*time.Millisecond || w.Code != 200 || !strings.Contains(w.Body.String(), `"Tokens":24`) {
		t.Fatal("transient retry accounting")
	}
	if call(a, id, "plan", Request{Version: 2, Day: "2032-01-01", Prompt: "Plan today"}).Code == 200 {
		t.Fatal("invalid plan succeeded")
	}
	if call(a, id, "test", Request{Version: 2}).Code == 200 || calls != 5 {
		t.Fatal("quota retried")
	}
	original.Version = 2
	if !a.s.save(t.Context(), "usage", "test", &original, keys, receipt{}) {
		t.Fatal("save")
	}
	saved, _ := openStore(a.s.File).load(t.Context(), "usage")
	if saved.Tokens != 36 {
		t.Fatalf("usage lost or double counted: %d", saved.Tokens)
	}
}

func TestProviderRetryBounds(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	if retryDuration(now.Add(time.Minute).Format(http.TimeFormat), now) != time.Minute {
		t.Fatal("HTTP date")
	}
	e := upstreamFailure(429, upstreamError{}, http.Header{"X-Ratelimit-Remaining-Tokens": {"0"}, "X-Ratelimit-Reset-Tokens": {"1m30s"}}, "", now)
	if e.kind != tokenLimit || e.retryAfter != 90*time.Second || e.wait(t.Context(), 0) {
		t.Fatal("reset")
	}
	if upstreamFailure(503, upstreamError{}, nil, "", now).wait(t.Context(), 2) {
		t.Fatal("attempt limit")
	}
}
