package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func postJSON(t *testing.T, s *service, path string, fields al.Inputs, code int) al.Inputs {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)))
	v, err := al.Decode(w.Body.Bytes())
	if err != nil || w.Code != code {
		t.Fatalf("HTTP %d: %s (%v)", w.Code, w.Body.String(), err)
	}
	return v.(al.Inputs)
}

func TestBridgeV2ChecksIdentityAndPinBeforeDispatch(t *testing.T) {
	s := newService()
	f := al.New("source", al.Ports{})
	f.Outputs["rows"] = f.Add("read", "assistant.statuses@1.0.0", al.Args{})
	q := al.Inputs{"protocol": 2, "request_id": "validation", "action": "validate", "document": f}
	got := postJSON(t, s, "/v2", q, 200)
	if got["state"] != "completed" || got["protocol"] != int64(2) || got["request_id"] != "validation" {
		t.Fatal(got)
	}
	hash := got["result"].(al.Inputs)["hash"].(string)
	q["action"], q["request_id"], q["run"], q["input"] = "run", "run-1", "task", al.Inputs{}
	failure := func(want string) {
		t.Helper()
		reply := postJSON(t, s, "/v2", q, 422)
		if reply["state"] != "failed" || reply["request_id"] != q["request_id"] || reply["result"] != nil ||
			reply["error"].(al.Inputs)["code"] != want {
			t.Fatal(reply)
		}
	}
	failure("invalid_input")
	for _, invalid := range []any{nil, "", strings.ToUpper(hash), 5, hash + "0"} {
		q["expect_plan"] = invalid
		failure("invalid_input")
	}
	q["expect_plan"] = strings.Repeat("0", 64)
	// An occupied run ID would normally return conflict. The pin check must
	// win even earlier, for fresh requests, simulation and checkpoint resume.
	s.runs["task"] = &active{}
	for _, kind := range []string{"run", "simulate"} {
		q["action"] = kind
		failure("version_drift")
	}
	q["action"], q["checkpoint"] = "run", al.Inputs{}
	failure("version_drift")
	q["expect_plan"] = hash
	failure("conflict")
	delete(s.runs, "task")
	delete(q, "checkpoint")
	failure("source_unavailable")
	q["statuses"] = []taskStatus{{ID: "fixture", Status: "open"}}
	q["Expect_Plan"] = strings.Repeat("0", 64)
	failure("invalid_input")
	delete(q, "Expect_Plan")
	q["request_id"] = "run-2"
	r := postJSON(t, s, "/v2", q, 200)
	result := r["result"].(al.Inputs)
	if r["request_id"] != "run-2" || result["status"] != "succeeded" || result["hash"] != hash {
		t.Fatal(r)
	}
	q["protocol"] = 1
	failure("invalid_version")
	q["protocol"], q["request_id"] = 2, "not valid"
	if postJSON(t, s, "/v2", q, 422)["request_id"] != "" {
		t.Fatal("invalid request id echoed")
	}
}

func TestBridgeV1RetainsOriginalReplyShape(t *testing.T) {
	s := newService()
	q := al.Inputs{"protocol": 1, "action": "status", "run": "absent"}
	result := postJSON(t, s, "/v1", q, 200)
	if len(result) != 1 || result["status"] != "inactive" {
		t.Fatal(result)
	}
	q["protocol"] = 2
	if postJSON(t, s, "/v1", q, 422)["code"] != "invalid_version" {
		t.Fatal("v2 escaped onto the legacy route")
	}
}
