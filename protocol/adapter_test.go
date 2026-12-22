package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAdapterExposesOnlyPureCatalogAndSanitizesFailures(t *testing.T) {
	var registry al.Registry
	executedRead := false
	for _, atom := range []al.Func{
		{
			Descriptor: al.Spec{Name: "fixture.reject", Version: "1.0.0", Inputs: al.Ports{}, Effect: al.Pure, Output: al.Int},
			Apply: func(context.Context, al.Inputs) (any, error) {
				return nil, errors.New("private-message-not-for-wire")
			},
		},
		{
			Descriptor: al.Spec{Name: "fixture.typed_nil", Version: "1.0.0", Inputs: al.Ports{}, Effect: al.Pure, Output: al.Int},
			Apply: func(context.Context, al.Inputs) (any, error) {
				var accidental *al.Error
				return nil, accidental
			},
		},
		{
			Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{}, Effect: al.Read, Output: al.Int, Capabilities: []string{"fixture.local"}},
			Apply: func(context.Context, al.Inputs) (any, error) {
				executedRead = true
				return int64(7), nil
			},
		},
	} {
		if err := registry.Register(atom); err != nil {
			t.Fatal(err)
		}
	}
	adapter := Adapter{Atoms: registry.Snapshot(), Build: "fixture-build"}
	call := func(msg string) al.Inputs {
		t.Helper()
		var out, stderr bytes.Buffer
		code := adapter.Invoke(context.Background(), bytes.NewBufferString(msg), &out, &stderr)
		if code != 0 || stderr.Len() != 0 || bytes.Contains(out.Bytes(), []byte("private-message-not-for-wire")) {
			t.Fatalf("unexpected protocol response code=%d stdout=%s stderr=%s", code, &out, &stderr)
		}
		v, err := al.Decode(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}

	res := call(`{"protocol":1,"request_id":"list","op":"capabilities","payload":{}}`)
	caps := res["capabilities"].(al.Inputs)
	atoms := caps["atoms"].([]any)
	if len(atoms) != 2 || atoms[0].(al.Inputs)["name"] != "fixture.reject" || atoms[1].(al.Inputs)["name"] != "fixture.typed_nil" || caps["build"] != "fixture-build" {
		t.Fatalf("unexpected capability listing: %#v", caps)
	}
	for _, tc := range []struct{ atom, want string }{{"fixture.reject@1.0.0", "failed"}, {"fixture.typed_nil@1.0.0", "failed"}, {"fixture.read@1.0.0", "policy_denied"}} {
		f := al.Inputs{
			"schema": 1, "name": "adapter_test", "inputs": al.Inputs{},
			"steps":   []al.Inputs{{"id": "operation", "use": tc.atom, "with": al.Inputs{}}},
			"outputs": al.Inputs{"result": al.Inputs{"ref": "steps.operation"}},
		}
		b, err := json.Marshal(al.Inputs{"protocol": 1, "request_id": "run", "op": "run", "payload": al.Inputs{"formula": f, "inputs": al.Inputs{}}})
		if err != nil {
			t.Fatal(err)
		}
		got := call(string(b))
		if got["state"] != "failed" || got["error"].(al.Inputs)["code"] != tc.want || executedRead {
			t.Fatalf("%s violated pure profile: %#v, read executed=%t", tc.atom, got, executedRead)
		}
	}
}

func TestCompileTextOnlyCompilesPurePlan(t *testing.T) {
	var r al.Registry
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Read} {
		spec := al.Spec{Name: "fixture." + string(effect), Version: "1.0.0", Effect: effect, Inputs: al.Ports{"n": al.Int}, Output: al.Int}
		if effect == al.Read {
			spec.Capabilities = []string{"fixture.read"}
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(1), nil }}); err != nil {
			t.Fatal(err)
		}
	}
	invoke := func(op string, p al.Inputs) al.Inputs {
		msg, _ := json.Marshal(al.Inputs{"protocol": 1, "request_id": "compile", "op": op, "payload": p})
		var out, stderr bytes.Buffer
		if (Adapter{Atoms: r.Snapshot()}).Invoke(context.Background(), bytes.NewReader(msg), &out, &stderr) != 0 || stderr.Len() != 0 {
			t.Fatal(stderr.String())
		}
		val, err := al.Decode(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return val.(al.Inputs)
	}
	src := "loom 1;\nformula only;\nlet v = fixture.pure@1.0.0(n = 9223372036854775807);\noutput value = $steps.v;"
	got := invoke("compile_text", al.Inputs{"source": src})
	if got["state"] != "completed" || calls != 0 {
		t.Fatal(got, calls)
	}
	canon, err := json.Marshal(got["formula"])
	if err != nil {
		t.Fatal(err)
	}
	plan, err := (al.Compiler{Atoms: r.Snapshot()}).CompileJSON(canon)
	if err != nil || got["plan_hash"] != plan.Hash() || !bytes.Contains(canon, []byte("9223372036854775807")) {
		t.Fatal(got, err)
	}
	rendered := invoke("render_text", al.Inputs{"formula": got["formula"]})
	if rendered["state"] != "completed" || rendered["plan_hash"] != plan.Hash() ||
		!bytes.Contains([]byte(rendered["source"].(string)), []byte("9223372036854775807")) || calls != 0 {
		t.Fatal(rendered, calls)
	}
	driftRaw, err := al.Decode(bytes.ReplaceAll(canon, []byte("fixture.pure"), []byte("fixture.read")))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		payload al.Inputs
		code    al.Code
	}{
		{al.Inputs{"formula": driftRaw}, al.Denied},
		{al.Inputs{"formula": got["formula"], "inputs": al.Inputs{}}, al.Invalid},
	} {
		failure := invoke("render_text", tc.payload)
		if failure["state"] != "failed" || failure["error"].(al.Inputs)["code"] != string(tc.code) || calls != 0 {
			t.Fatal(failure, calls)
		}
	}
	for _, tc := range []struct {
		payload al.Inputs
		code    al.Code
	}{
		{al.Inputs{"source": src, "inputs": al.Inputs{}}, al.Invalid},
		{al.Inputs{"source": "loom 1;"}, al.Invalid},
		{al.Inputs{"source": string(bytes.ReplaceAll([]byte(src), []byte("fixture.pure"), []byte("fixture.read")))}, al.Denied},
	} {
		failure := invoke("compile_text", tc.payload)
		if failure["state"] != "failed" || failure["error"].(al.Inputs)["code"] != string(tc.code) || calls != 0 {
			t.Fatal(failure, calls)
		}
	}
}
