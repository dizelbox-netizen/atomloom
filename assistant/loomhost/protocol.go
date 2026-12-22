package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
)

// A separate URL prevents an older host from executing a request while
// silently ignoring its plan pin. The legacy API and catalog stay at v1.
const protocolV2 = 2

var requestID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$")
var planPin = regexp.MustCompile("^[0-9a-f]{64}$")

func parseV2(raw []byte, q *request) error {
	value, err := al.Decode(raw)
	if err != nil {
		// A syntactically valid request can still contain an unsupported
		// value (for instance a decimal). Correlate the rejection only.
		var header struct {
			ID string `json:"request_id"`
		}
		if json.Unmarshal(raw, &header) == nil && requestID.MatchString(header.ID) {
			q.RequestID = header.ID
		}
		return err
	}
	fields, ok := value.(al.Inputs)
	id, _ := fields["request_id"].(string)
	if !ok || !requestID.MatchString(id) {
		return al.Reject(al.Invalid)
	}
	q.RequestID = id
	if fields["protocol"] != int64(protocolV2) {
		return al.Reject(al.Version)
	}
	// encoding/json also matches field names case-insensitively. Check
	// exact wire names first so aliases cannot override an inspected pin.
	for field := range fields {
		switch field {
		case "protocol", "request_id", "action", "key", "document", "input", "run",
			"statuses", "checkpoint", "answers", "expect_plan", "config", "connectors":
		default:
			return al.Reject(al.Invalid)
		}
	}
	if json.Unmarshal(raw, q) != nil {
		return al.Reject(al.Invalid)
	}
	// Offline inspection only. A sequence cannot supply live authority.
	if q.Action == "action_sequence_plan" || q.Action == "action_sequence_replay" {
		_, input := fields["input"]
		replay := q.Action == "action_sequence_replay"
		if fields["document"] == nil || input != replay || replay && (len(fields) != 5 || fields["input"] == nil) || !replay && len(fields) != 4 {
			return al.Reject(al.Invalid)
		}
		return nil
	}
	check := q.Action == "http_check" || q.Action == "browser_check"
	execute := q.Action == "http_execute" || q.Action == "browser_execute"
	if check || execute {
		_, hasRun := fields["run"]
		if !planPin.MatchString(q.Key) || !planPin.MatchString(q.ExpectPlan) ||
			fields["document"] == nil || fields["input"] == nil ||
			(check && (hasRun || len(fields) != 7)) ||
			(execute && (!hasRun || !requestID.MatchString(q.Run) || len(fields) != 8)) {
			return al.Reject(al.Invalid)
		}
		return nil
	}
	if (q.Action == "browser_plan" || q.Action == "browser_replay" || q.Action == "http_plan" || q.Action == "http_replay" || q.Action == "http_sequence_replay" || q.Action == "http_action_replay") &&
		(len(fields) != 5 || fields["input"] == nil || fields["document"] == nil) {
		return al.Reject(al.Invalid)
	}
	if (q.Action == "http_profiles" || q.Action == "browser_profiles") && len(fields) != 3 {
		return al.Reject(al.Invalid)
	}
	_, pinned := fields["expect_plan"]
	if (pinned || q.Action == "run" || q.Action == "simulate" || q.Action == "connector_put") && !planPin.MatchString(q.ExpectPlan) {
		return &al.Error{Code: al.Invalid, Stage: "compile", Node: "expect_plan",
			Message: "expected a lowercase SHA-256 plan hash"}
	}
	if pinned && q.Action != "run" && q.Action != "simulate" && q.Action != "validate" && q.Action != "connector_put" {
		return al.Reject(al.Invalid)
	}
	return q.checkConnectorFields(fields)
}

func (s *service) serveV2(w http.ResponseWriter, r *http.Request) {
	var q request
	var result any
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, al.MaxBytes))
	if err != nil {
		err = al.Reject(al.Limit)
	} else {
		err = parseV2(raw, &q)
	}
	if err == nil {
		result, err = s.handle(r.Context(), q)
	}
	envelope := al.Inputs{"protocol": protocolV2, "request_id": q.RequestID}
	if err == nil {
		envelope["state"], envelope["result"] = "completed", result
		b, e := json.Marshal(envelope)
		if e == nil && len(b) <= al.MaxBytes {
			_, _ = w.Write(b)
			return
		}
		delete(envelope, "result")
		err = al.Reject(al.Limit)
	}
	var detail *al.Error
	if !errors.As(err, &detail) {
		detail = &al.Error{Code: al.CodeOf(err), Stage: "host", Message: "formula rejected or failed"}
	}
	envelope["state"], envelope["error"] = "failed", detail
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(envelope)
}
