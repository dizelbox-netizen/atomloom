package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func invokeTraceFixture(t *testing.T, adapter Adapter, ctx context.Context, op string, payload al.Inputs) (al.Inputs, []byte) {
	t.Helper()
	req, err := json.Marshal(al.Inputs{"protocol": 1, "request_id": "fixture", "op": op, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if status := adapter.Invoke(ctx, bytes.NewReader(req), &out, &stderr); status != 0 || stderr.Len() != 0 {
		t.Fatalf("invoke status=%d stdout=%q stderr=%q", status, out.String(), stderr.String())
	}
	value, err := al.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return value.(al.Inputs), out.Bytes()
}

func assertTrace(t *testing.T, got al.Inputs, want string) {
	t.Helper()
	raw, err := json.Marshal(got["trace"])
	if err != nil || string(raw) != want {
		t.Fatalf("trace=%s want=%s err=%v", raw, want, err)
	}
}

func TestTopLevelTraceStockExecutionAndFailurePrefix(t *testing.T) {
	adapter := Adapter{Atoms: std.Registry().Snapshot()}
	ctx := context.Background()
	f := al.New("demo", al.Ports{"n": al.Int})
	// The document is not in execution order. Branch/dispatch details are
	// deliberately not reported as top-level completions.
	f.Add("finish", "integer.multiply@1.0.0", al.Args{"left": al.Ref("steps.compute"), "right": al.Value(1)})
	f.Add("compute", "integer.add@1.0.0", al.Args{"left": al.Ref("steps.prepare"), "right": al.Value(1)})
	f.Add("prepare", "integer.add@1.0.0", al.Args{"left": al.Ref("inputs.n"), "right": al.Value(0)})
	f.Outputs = al.Args{"result": al.Ref("steps.finish")}
	const n = int64(9007199254740993)
	payload := al.Inputs{"formula": f, "inputs": al.Inputs{"n": n}}
	plain, plainWire := invokeTraceFixture(t, adapter, ctx, "run", payload)
	const plainShape = "{\"outputs\":{\"result\":9007199254740994},\"plan_hash\":\"%s\",\"protocol\":1,\"request_id\":\"fixture\",\"state\":\"completed\"}\n"
	if hash, ok := plain["plan_hash"].(string); !ok || len(hash) != 64 || string(plainWire) != fmt.Sprintf(plainShape, hash) {
		t.Fatalf("legacy successful reply changed: %s", plainWire)
	}

	explained, _ := invokeTraceFixture(t, adapter, ctx, "explain", payload)
	if nodes := explained["plan"].(al.Inputs)["nodes"].([]any); len(nodes) != 3 || explained["trace"] != nil {
		t.Fatalf("expected a static plan only, got %#v", explained)
	}

	payload["trace"] = "top_level"
	got, _ := invokeTraceFixture(t, adapter, ctx, "run", payload)
	for _, key := range []string{"plan_hash", "protocol", "request_id", "state"} {
		if got[key] != plain[key] {
			t.Fatalf("%s changed on trace request: %#v", key, got)
		}
	}
	if got["outputs"].(al.Inputs)["result"] != n+1 {
		t.Fatalf("traced result lost precision: %#v", got)
	}
	assertTrace(t, got, `{"scope":"top_level","steps":[{"id":"prepare","output_kind":"int64","state":"completed"},{"id":"compute","output_kind":"int64","state":"completed"},{"id":"finish","output_kind":"int64","state":"completed"}]}`)

	payload["inputs"] = al.Inputs{"n": int64(math.MaxInt64)}
	got, gotWire := invokeTraceFixture(t, adapter, ctx, "run", payload)
	if got["state"] != "failed" || got["outputs"] != nil || bytes.Contains(gotWire, []byte("9223372036854775807")) {
		t.Fatalf("unstructured overflow or trace leaked values: %s", gotWire)
	}
	detail := got["error"].(al.Inputs)
	if detail["stage"] != "run" || detail["node"] != "compute" || detail["code"] != string(al.Invalid) {
		t.Fatalf("lost sanitized overflow: %#v", got)
	}
	assertTrace(t, got, `{"scope":"top_level","steps":[{"id":"prepare","output_kind":"int64","state":"completed"}]}`)
	delete(payload, "trace")
	_, gotWire = invokeTraceFixture(t, adapter, ctx, "run", payload)
	if string(gotWire) != "{\"error\":{\"code\":\"invalid_input\",\"message\":\"formula rejected or failed\",\"node\":\"compute\",\"stage\":\"run\"},\"protocol\":1,\"request_id\":\"fixture\",\"state\":\"failed\"}\n" {
		t.Fatalf("legacy failure reply changed: %s", gotWire)
	}
}

func TestTopLevelTraceStrictRequestAndLogicalCacheCompletions(t *testing.T) {
	var r al.Registry
	calls := 0
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.echo", Version: "1.0.0", Inputs: al.Ports{"secret": al.String}, Effect: al.Pure, Output: al.String},
		Apply: func(_ context.Context, args al.Inputs) (any, error) {
			calls++
			return args["secret"], nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	adapter := Adapter{Atoms: r.Snapshot()}
	ctx := context.Background()
	f := al.New("cache_demo", al.Ports{"secret": al.String})
	for _, id := range []string{"cached_first", "cached_second"} {
		f.Block(id, "fixture.echo@1.0.0", al.Args{"secret": al.Ref("inputs.secret")}, al.Control{Op: "cache"})
	}
	f.Outputs = al.Args{"result": al.Value(7)}
	payload := al.Inputs{"formula": f, "inputs": al.Inputs{"secret": "value-only-not-for-trace"}}
	for _, tc := range []struct {
		op    string
		trace any
	}{
		{"run", nil}, {"run", true}, {"run", "full"}, {"run", []string{"top_level"}},
		{"run", al.Inputs{"scope": "top_level"}}, {"validate", "top_level"}, {"explain", "top_level"},
	} {
		payload["trace"] = tc.trace
		got, _ := invokeTraceFixture(t, adapter, ctx, tc.op, payload)
		if got["state"] != "failed" || got["error"].(al.Inputs)["code"] != string(al.Invalid) || got["trace"] != nil || calls != 0 {
			t.Fatalf("traced rejected request had side effects: %#v calls=%d", got, calls)
		}
	}
	payload["trace"] = "top_level"
	original := payload["inputs"]
	payload["inputs"] = al.Inputs{"secret": int64(123)}
	got, _ := invokeTraceFixture(t, adapter, ctx, "run", payload)
	if got["state"] != "failed" || got["trace"] != nil || calls != 0 {
		t.Fatalf("bad inputs started execution: %#v calls=%d", got, calls)
	}
	payload["inputs"] = original
	got, wire := invokeTraceFixture(t, adapter, ctx, "run", payload)
	if got["state"] != "completed" || calls != 1 || bytes.Contains(wire, []byte("value-only-not-for-trace")) {
		t.Fatalf("trace changed cache dispatch or leaked value: %s calls=%d", wire, calls)
	}
	assertTrace(t, got, `{"scope":"top_level","steps":[{"id":"cached_first","output_kind":"string","state":"completed"},{"id":"cached_second","output_kind":"string","state":"completed"}]}`)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	got, _ = invokeTraceFixture(t, adapter, canceled, "run", payload)
	if got["state"] != "failed" || got["error"].(al.Inputs)["code"] != string(al.Canceled) || calls != 1 {
		t.Fatalf("canceled invoke executed: %#v calls=%d", got, calls)
	}
	assertTrace(t, got, `{"scope":"top_level","steps":[]}`)
}

func TestTopLevelTraceMaximumRows(t *testing.T) {
	var r al.Registry
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.rows", Version: "1.0.0", Inputs: al.Ports{}, Effect: al.Pure, Output: al.Records},
		Apply:      func(context.Context, al.Inputs) (any, error) { return []any{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	f := al.New("max_trace", al.Ports{})
	for i := range 1024 {
		id := fmt.Sprintf("s%04d%s", i, strings.Repeat("x", 59)) // max 64-byte identifier
		f.Add(id, "fixture.rows@1.0.0", al.Args{})
	}
	f.Outputs = al.Args{"result": al.Value(7)}
	got, _ := invokeTraceFixture(t, Adapter{Atoms: r.Snapshot()}, context.Background(), "run", al.Inputs{"formula": f, "inputs": al.Inputs{}, "trace": "top_level"})
	trace, ok := got["trace"].(al.Inputs)
	if !ok || len(trace["steps"].([]any)) != 1024 {
		t.Fatalf("missing or truncated maximum trace")
	}
	raw, err := json.Marshal(trace)
	if err != nil || len(raw) != 120863 {
		t.Fatalf("maximum compact trace size=%d err=%v", len(raw), err)
	}
}
