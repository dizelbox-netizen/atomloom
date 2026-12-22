package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestWorkerRequestAndReplyPreserveInt64(t *testing.T) {
	work := process.Work{
		Binding: strings.Repeat("a", 64), PlanHash: strings.Repeat("b", 64),
		Formula: json.RawMessage(`{"schema":1,"name":"exact","inputs":{"n":"int64"},"steps":[],"outputs":{"n":{"ref":"inputs.n"}}}`),
		Inputs:  json.RawMessage(`{"n":9223372036854775807}`),
	}
	request, err := workerRequest(work)
	if err != nil || !bytes.Contains(request, []byte("9223372036854775807")) {
		t.Fatalf("request lost precision: %s (%v)", request, err)
	}
	v, err := al.Decode(request)
	if err != nil {
		t.Fatal(err)
	}
	req := v.(al.Inputs)
	if req["request_id"] != work.Binding || req["protocol"] != int64(1) || req["op"] != "run" {
		t.Fatalf("wrong envelope %v", req)
	}
	raw, err := json.Marshal(al.Inputs{
		"protocol": protocolVersion, "request_id": work.Binding, "state": "completed",
		"plan_hash": work.PlanHash, "outputs": work.Inputs,
	})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := workerReply(raw, work)
	if err != nil || reply.Binding != work.Binding || reply.PlanHash != work.PlanHash || !bytes.Equal(reply.Outputs, work.Inputs) {
		t.Fatalf("invalid reply %s (%v)", reply.Outputs, err)
	}
}

func TestWorkerReplyRejectsMismatchesAndSanitizesErrors(t *testing.T) {
	work := process.Work{Binding: strings.Repeat("a", 64), PlanHash: strings.Repeat("b", 64)}
	reply := func() al.Inputs {
		return al.Inputs{"protocol": protocolVersion, "request_id": work.Binding, "state": "completed", "plan_hash": work.PlanHash, "outputs": al.Inputs{"n": int64(2)}}
	}
	tests := []struct {
		name string
		edit func(al.Inputs)
		code al.Code
	}{
		{"wrong protocol", func(m al.Inputs) { m["protocol"] = 7 }, al.Version},
		{"different binding", func(m al.Inputs) { m["request_id"] = "other" }, al.Conflict},
		{"different plan", func(m al.Inputs) { m["plan_hash"] = "other" }, al.Conflict},
		{"not a terminal response", func(m al.Inputs) { m["state"] = "running" }, al.Invalid},
		{"missing outputs", func(m al.Inputs) { delete(m, "outputs") }, al.Invalid},
		{"typed output envelope wrong", func(m al.Inputs) { m["outputs"] = []any{} }, al.Invalid},
		{"unexpected response field", func(m al.Inputs) { m["secret"] = "do not emit" }, al.Invalid},
		{"safe failed reply", func(m al.Inputs) {
			delete(m, "plan_hash")
			delete(m, "outputs")
			m["state"] = "failed"
			m["error"] = al.Inputs{"code": al.Denied, "message": "do not emit", "stage": "validation", "node": "example"}
		}, al.Denied},
		{"sanitize unknown failed reply code", func(m al.Inputs) {
			delete(m, "plan_hash")
			delete(m, "outputs")
			m["state"] = "failed"
			m["error"] = al.Inputs{"code": "do not emit", "message": "do not emit"}
		}, al.Failed},
		{"missing failure message", func(m al.Inputs) {
			delete(m, "plan_hash")
			delete(m, "outputs")
			m["state"] = "failed"
			m["error"] = al.Inputs{"code": al.Denied}
		}, al.Invalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := reply()
			tc.edit(m)
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := workerReply(b, work); !al.Is(err, tc.code) || strings.Contains(err.Error(), "do not emit") {
				t.Fatalf("wanted sanitized %s, got %v", tc.code, err)
			}
		})
	}
	malformed := []byte(`{"request_id":"one","request_id":"two"}`)
	if _, err := workerReply(malformed, work); !al.Is(err, al.Invalid) {
		t.Fatalf("duplicate response keys accepted: %v", err)
	}
}

func TestWorkerStreamIsBounded(t *testing.T) {
	for _, retain := range []bool{true, false} {
		w := workerStream{left: 4, retain: retain}
		if n, err := w.Write([]byte("abc")); n != 3 || err != nil {
			t.Fatalf("first write: %d, %v", n, err)
		}
		if n, err := w.Write([]byte("def")); n != 1 || !al.Is(err, al.Limit) || !w.exceeded {
			t.Fatalf("overflow write: %d, %v", n, err)
		}
		if (retain && w.buf.String() != "abcd") || (!retain && w.buf.Len() != 0) {
			t.Fatalf("captured %q (retain=%v)", w.buf.Bytes(), retain)
		}
	}
}
