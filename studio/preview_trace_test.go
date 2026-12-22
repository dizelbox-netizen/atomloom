package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPreviewTraceUsesActualPureCompletions(t *testing.T) {
	var n atomic.Int64
	r := new(al.Registry)
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "trace.echo", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			if n.Add(1) == 3 {
				return nil, al.Reject(al.Failed)
			}
			return in["text"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 2)}
	const f = `{"schema":1,"name":"trace-proof","inputs":{"text":"string"},"steps":[{"id":"first","use":"trace.echo@1.0.0","with":{"text":{"ref":"inputs.text"}}},{"id":"second","use":"trace.echo@1.0.0","with":{"text":{"ref":"steps.first"}}}],"outputs":{"result":{"ref":"steps.second"}}}`
	post := func(execute bool, scope any, want int) al.Inputs {
		t.Helper()
		data := al.Inputs{"formula": f, "inputs": `{"text":"private-example-value"}`, "execute": execute}
		if scope != nil {
			data["trace"] = scope
		}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest("POST", "http://127.0.0.1/api/preview", bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		reply := httptest.NewRecorder()
		wb.ServeHTTP(reply, request)
		if reply.Code != want {
			t.Fatalf("got HTTP %d, want %d: %s", reply.Code, want, reply.Body.String())
		}
		decoded, err := al.Decode(reply.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return decoded.(al.Inputs)
	}
	post(false, "top_level", 400)
	post(true, al.Inputs{"scope": "top_level"}, 400)
	if out := post(false, nil, 200); n.Load() != 0 || out["trace"] != nil || out["outputs"] != nil {
		t.Fatal("static inspection ran or reported a completion", out)
	}
	out := post(true, "top_level", 200)
	trace, _ := al.Decode([]byte(`{"scope":"top_level","steps":[{"id":"first","output_kind":"string","state":"completed"},{"id":"second","output_kind":"string","state":"completed"}]}`))
	if !reflect.DeepEqual(out["trace"], trace) || n.Load() != 2 ||
		!strings.Contains(out["outputs"].(string), "private-example-value") {
		t.Fatal(out, n.Load())
	}
	if out := post(true, "top_level", 422); out["trace"] != nil || out["outputs"] != nil || n.Load() != 3 {
		t.Fatal("failed execution leaked completions or result", out)
	}
	if out := post(true, nil, 200); out["trace"] != nil || n.Load() != 5 {
		t.Fatal("untraced response changed", out)
	}
}

func TestPreviewTraceDoesNotReplaceOutputAtSizeCeiling(t *testing.T) {
	const id = "first"
	trace, onStep := collectPreviewTrace([]stepView{{ID: id, Output: al.Int}})
	reply := al.Inputs{"outputs": strings.Repeat("x", maxResponse-14)}
	attachPreviewTrace(reply, trace, 1)
	if len(reply) != 1 {
		t.Fatal("incomplete trace returned")
	}
	onStep(id, 1, 1)
	attachPreviewTrace(reply, trace, 1)
	if len(reply) != 1 {
		t.Fatal("bounded metadata displaced the output")
	}
	empty, _ := collectPreviewTrace(nil)
	small := al.Inputs{"outputs": "{}"}
	attachPreviewTrace(small, empty, 0)
	encoded, err := json.Marshal(small)
	if err != nil || !strings.Contains(string(encoded), `"steps":[]`) {
		t.Fatal("zero-step success not distinguished", err, string(encoded))
	}
}
