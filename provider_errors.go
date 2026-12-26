package main

import (
	"context"
	"math"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type providerKind string

const (
	authError       providerKind = "openai_auth"
	quotaError      providerKind = "openai_quota"
	creditError     providerKind = "openai_credits"
	spendError      providerKind = "openai_spending"
	requestLimit    providerKind = "openai_rpm"
	tokenLimit      providerKind = "openai_tpm"
	temporaryLimit  providerKind = "openai_rate"
	unknownLimit    providerKind = "openai_unknown_limit"
	modelError      providerKind = "openai_model"
	accessError     providerKind = "openai_access"
	outageError     providerKind = "openai_outage"
	connectionError providerKind = "openai_connection"
	billingError    providerKind = "openai_billing"
	responseError   providerKind = "openai_response"
)

var guidance = map[providerKind]string{
	authError:       "OpenAI rejected the API key. Replace it with an active key for your project.",
	quotaError:      "OpenAI reports exhausted API quota. Check the project’s billing, available credits and usage limits before trying again.",
	creditError:     "OpenAI reports no available API credits. Check the billing balance for the organization that owns this key.",
	spendError:      "OpenAI reports a spending limit. Check your organization’s usage limits or ask its administrator to review the budget.",
	billingError:    "OpenAI reported a billing issue. Review the API organization’s billing settings before trying again.",
	requestLimit:    "OpenAI’s requests-per-minute limit was reached. Pause other requests on this project before trying again.",
	tokenLimit:      "OpenAI’s tokens-per-minute limit was reached. Try a shorter request or a smaller planning window.",
	temporaryLimit:  "OpenAI confirmed a temporary rate limit. Wait before trying again.",
	unknownLimit:    "OpenAI declined the request without identifying the limit. Check billing and model limits in the API dashboard.",
	modelError:      "This model is unavailable to your key. Verify the model name and your project’s model access, or choose another available model.",
	accessError:     "OpenAI denied access. Check your key’s permissions and project membership.",
	outageError:     "The request failed because OpenAI is temporarily unavailable. Check provider status or use Local planning.",
	connectionError: "Couldn’t reach OpenAI. Check the server connection before trying again.",
	responseError:   "OpenAI couldn’t complete this request. Check the model’s support for structured responses or use Local planning.",
}

// The wire error is deliberately short-lived. Provider text can echo a key,
// organization ID, or user input. Only normalized fields cross this boundary.
type upstreamError struct{ Type, Code, Message string }
type providerError struct {
	kind       providerKind
	details    map[string]string
	retryAfter time.Duration
	transient  bool
}

func (e *providerError) Error() string {
	message := guidance[e.kind]
	if e.transient && e.retryAfter > 0 {
		message += " Wait at least " + e.retryAfter.Round(time.Millisecond).String() + " before retrying."
	}
	return message
}
func (e *providerError) fault() fault {
	status := 502
	switch e.kind {
	case requestLimit, tokenLimit, temporaryLimit, unknownLimit:
		status = 429
	case outageError:
		status = 503
	}
	return fault{status, string(e.kind), e.Error()}
}

func identify(status int, wire upstreamError, h http.Header) providerKind {
	s := strings.ToLower(wire.Code + " " + wire.Type + " " + wire.Message)
	s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
	has := func(terms ...string) bool {
		for _, t := range terms {
			if strings.Contains(s, t) {
				return true
			}
		}
		return false
	}
	switch {
	case status == 401 || has("invalid api key", "incorrect api key", "authentication error", "invalid authentication", "revoked api key"):
		return authError
	case has("billing hard limit", "spending limit", "spend limit", "monthly budget", "monthly spending", "usage limit reached", "spend cap", "budget limit", "hard limit reached", "budget exceeded", "maximum monthly"):
		return spendError
	case has("insufficient credits", "insufficient credit", "credits depleted", "credits are exhausted", "credits used up", "credit limit reached", "credit expired", "credits exhausted", "credit balance", "out of credits", "no remaining credits", "no credits", "credits have expired", "ran out of credits", "exhausted credits"):
		return creditError
	case has("quota"):
		return quotaError
	case has("billing", "payment", "credit", "budget", "spending") || status == 402:
		return billingError
	case has("model not found", "model access", "unsupported model", "model permission", "does not have access to model", "does not have access to the model") || status == 404 || status == 403 && has("model"):
		return modelError
	case status == 403:
		return accessError
	case status == 429:
		switch {
		case has("per day", "daily", "rpd", "tpd"):
			return unknownLimit
		case has("tokens per min", "tokens/min", "tpm", "token rate limit") || strings.EqualFold(wire.Type, "tokens"):
			return tokenLimit
		case has("requests per min", "requests/min", "rpm", "request rate limit") || strings.EqualFold(wire.Type, "requests"):
			return requestLimit
		case has("too large"):
			return unknownLimit
		case h.Get("X-Ratelimit-Remaining-Tokens") == "0" && h.Get("X-Ratelimit-Remaining-Requests") != "0":
			return tokenLimit
		case h.Get("X-Ratelimit-Remaining-Requests") == "0" && h.Get("X-Ratelimit-Remaining-Tokens") != "0":
			return requestLimit
		case has("rate limit exceeded", "rate limit reached") && h.Get("Retry-After") != "":
			return temporaryLimit
		default:
			return unknownLimit
		}
	case status == 500 || status == 502 || status == 503 || status == 504 || status == 529:
		return outageError
	default:
		return responseError
	}
}

var (
	safeID        = regexp.MustCompile(`^(req[-_][A-Za-z0-9_-]{1,96}|[a-fA-F0-9-]{16,64})$`)
	safeField     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	numericHeader = regexp.MustCompile(`^[0-9]{1,16}$`)
)

func retryDuration(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if t, err := http.ParseTime(value); err == nil {
		return max(0, t.Sub(now))
	}
	if seconds, err := strconv.ParseFloat(value, 64); err == nil && seconds >= 0 && seconds <= 1e9 {
		return time.Duration(math.Ceil(seconds * float64(time.Second)))
	}
	// A malformed delay must never trigger an immediate retry.
	return -1
}
func upstreamFailure(status int, wire upstreamError, h http.Header, key string, now time.Time) *providerError {
	kind := identify(status, wire, h)
	d := map[string]string{"HTTP status": strconv.Itoa(status), "Category": string(kind), "error.message (summary)": guidance[kind]}
	safe := func(v string) bool {
		return !strings.Contains(strings.ToLower(v), "sk-") && !strings.Contains(strings.ToLower(v), "sk_") && (key == "" || !strings.Contains(v, key))
	}
	for k, v := range map[string]string{"error.type": wire.Type, "error.code": wire.Code} {
		if safeField.MatchString(v) && safe(v) {
			d[k] = v
		}
	}
	if id := h.Get("X-Request-ID"); safeID.MatchString(id) && safe(id) {
		d["x-request-id"] = id
	}
	delay := retryDuration(h.Get("Retry-After"), now)
	if raw := h.Get("Retry-After"); raw != "" && delay >= 0 && safe(raw) {
		d["retry-after"] = delay.String()
	}
	for _, unit := range []string{"requests", "tokens"} {
		for _, metric := range []string{"limit", "remaining", "reset"} {
			name := "x-ratelimit-" + metric + "-" + unit
			raw := h.Get(name)
			if raw == "" || !safe(raw) {
				continue
			}
			if metric == "reset" {
				if t, err := time.ParseDuration(raw); err == nil && t >= 0 {
					d[name] = t.String()
					if h.Get("Retry-After") == "" && (unit == "tokens" && kind == tokenLimit || unit == "requests" && kind == requestLimit) {
						delay = t
					}
				}
			} else if numericHeader.MatchString(raw) {
				d[name] = raw
			}
		}
	}
	transient := kind == outageError || kind == requestLimit || kind == tokenLimit || kind == temporaryLimit
	if strings.Contains(strings.ToLower(wire.Message), "too large") {
		transient = false
	}
	return &providerError{kind, d, delay, transient}
}

// Long provider delays are returned to the user rather than shortened.
func (e *providerError) wait(ctx context.Context, attempt int) bool {
	if !e.transient || attempt >= 2 || e.retryAfter < 0 || e.retryAfter > 5*time.Second {
		return false
	}
	base := 200 * time.Millisecond << attempt
	delay := max(base, e.retryAfter) + rand.N(base/2)
	if end, ok := ctx.Deadline(); ok && time.Until(end) <= delay {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		panic(ctx.Err())
	case <-timer.C:
		return true
	}
}
