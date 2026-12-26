package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Endpoint fields are also used by the OpenAPI generator. Account is only a
// session consistency check and never selects the authenticated principal.
var operations = map[string][]string{
	"memory": {"Version", "Service", "ID", "Prompt"}, "redo": {"Version"}, "chat": {"Version", "Day", "Prompt", "Local", "GoalMode"},
	"read": {}, "login": {"Username", "Password", "Invite", "Zone"}, "logout": {}, "tasks": {}, "complete": {"Version", "ID", "Updated"},
	"credentials": {"Version", "Service", "Key", "Model"}, "put": {"Version", "Item", "ID"}, "occurrence": {"Version", "Item", "ID", "Day"}, "delete": {"Version", "ID"},
	"prefs": {"Version", "Prefs"}, "undo": {"Version"}, "plan": {"Version", "Prompt", "Day", "Local", "GoalMode", "Answer"}, "revise": {"Version", "ID", "Item"}, "test": {"Version"}, "accept": {"Version"}, "discard": {"Version"}, "adjust": {"Version", "Item", "ID"},
}

func requiredFields(op string) []string {
	fields := []string{}
	for _, f := range operations[op] {
		if f == "GoalMode" || f == "Answer" || f == "Item" && op == "revise" || f == "Model" || f == "Invite" || f == "Zone" || f == "Prompt" || f == "Local" || f == "ID" && (op == "put" || op == "adjust") {
			continue
		}
		fields = append(fields, f)
	}
	return fields
}
func decodeRequest(w http.ResponseWriter, r *http.Request, op string) Request {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if _, tooLarge := err.(*http.MaxBytesError); tooLarge {
		fail(413, "request_size", "Maximum body size is 64 KiB")
	}
	check(err)
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil || raw == nil {
		fail(400, "invalid_json", "Expected one JSON object")
	}
	for k, v := range raw {
		if k != "Account" && !slices.Contains(operations[op], k) || strings.TrimSpace(string(v)) == "null" {
			fail(400, "invalid_field", "Unexpected or null field")
		}
	}
	for _, k := range requiredFields(op) {
		if raw[k] == nil {
			fail(400, "missing_field", "Missing "+k)
		}
	}
	var b Request
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&b) != nil {
		fail(400, "invalid_json", "Incorrect field type or name")
	}
	return b
}
