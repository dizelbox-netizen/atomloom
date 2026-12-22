package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestInvokeContract(t *testing.T) {
	load := func(name string) json.RawMessage {
		t.Helper()
		data, e := os.ReadFile("../../examples/new-open-items/" + name + ".json")
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	f := load("flow.loom")
	in := load("input")
	tests := []struct {
		op      string
		payload al.Inputs
		state   string
		code    string
	}{
		{"capabilities", al.Inputs{}, "completed", ""},
		{"validate", al.Inputs{"formula": f, "inputs": in}, "completed", ""},
		{"explain", al.Inputs{"formula": f}, "completed", ""},
		{"contract", al.Inputs{"formula": f}, "completed", ""},
		{"contract", al.Inputs{"formula": f, "inputs": in}, "failed", "invalid_input"},
		{"contract", al.Inputs{"formula": f, "trace": "top_level"}, "failed", "invalid_input"},
		{"run", al.Inputs{"formula": f, "inputs": in}, "completed", ""},
		{"run", al.Inputs{"formula": f}, "failed", "invalid_input"},
		{"run", al.Inputs{"formula": f, "inputs": al.Inputs{"private": "private-value"}}, "failed", "invalid_input"},
		{"run", al.Inputs{"formula": json.RawMessage(strings.ReplaceAll(string(f), "records.count", "unknown.missing")), "inputs": in}, "failed", "invalid_version"},
		{"resume", al.Inputs{"checkpoint": "never trusted"}, "failed", "policy_denied"},
	}
	for _, tc := range tests {
		t.Run(tc.op+"-"+tc.code, func(t *testing.T) {
			b, _ := json.Marshal(al.Inputs{"protocol": 1, "request_id": "smoke-1", "op": tc.op, "payload": tc.payload})
			var out, stderr bytes.Buffer
			rc := invoke(context.Background(), bytes.NewReader(b), &out, &stderr)
			if rc != 0 || stderr.Len() != 0 || bytes.Count(out.Bytes(), []byte{'\n'}) != 1 {
				t.Fatal(rc, out.String(), stderr.String())
			}
			v, e := al.Decode(out.Bytes())
			if e != nil {
				t.Fatal(e)
			}
			m := v.(al.Inputs)
			if m["protocol"] != int64(1) || m["request_id"] != "smoke-1" || m["state"] != tc.state {
				t.Fatal(m)
			}
			if tc.state == "failed" {
				if m["error"].(al.Inputs)["code"] != tc.code || strings.Contains(out.String(), "private-value") {
					t.Fatal(m)
				}
			}
			if tc.op == "contract" && tc.state == "completed" {
				c, ok := m["contract"].(al.Inputs)
				if !ok || c["plan_hash"] != m["plan_hash"] || c["contract_version"] != int64(1) || len(m) != 5 {
					t.Fatal(m)
				}
			}
			if tc.op == "run" && tc.state == "completed" {
				b, _ := json.Marshal(m["outputs"])
				expected, _ := al.Decode(load("expected"))
				want, _ := json.Marshal(expected)
				if !bytes.Equal(b, want) {
					t.Fatal(string(b), string(want))
				}
			}
		})
	}
	for _, bad := range []string{"{}{ }", "{\"protocol\":1,\"protocol\":1}"} {
		var out, stderr bytes.Buffer
		if rc := invoke(context.Background(), strings.NewReader(bad), &out, &stderr); rc == 0 || out.Len() != 0 {
			t.Fatal(rc, out.String())
		}
	}
}
