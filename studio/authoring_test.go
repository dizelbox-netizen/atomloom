package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/studio"
)

func TestStudioAuthoringOnLoopback(t *testing.T) {
	var registry al.Registry
	var calls atomic.Int32
	for _, def := range []struct {
		name   string
		effect al.Effect
		caps   []string
	}{
		{"test.trim", al.Pure, nil},
		{"test.write", al.Write, []string{"test.write"}},
	} {
		err := registry.Register(al.Func{
			Descriptor: al.Spec{Name: def.name, Version: "1.0.0", Effect: def.effect, Capabilities: def.caps, Inputs: al.Ports{"text": al.String}, Output: al.String},
			Apply:      func(context.Context, al.Inputs) (any, error) { calls.Add(1); return "unexpected", nil },
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, e := apphost.OpenLoopback(ctx, "127.0.0.1:0")
	if e != nil {
		t.Skipf("loopback unavailable: %v", e)
	}
	done := make(chan error, 1)
	go func() { done <- studio.Serve(ctx, l, registry.Snapshot()) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		l.Close()
	}()
	base := "http://" + l.Addr().String()
	c := &http.Client{Timeout: 5 * time.Second}
	request := func(method, host, origin, site, media string, b []byte, want int) al.Inputs {
		t.Helper()
		r, e := http.NewRequest(method, base+"/api/authoring", bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		if host != "" {
			r.Host = host
		}
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		r.Header.Set("Content-Type", media)
		res, e := c.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		p, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != want {
			t.Fatalf("status %d; want %d: %s (%v)", res.StatusCode, want, p, e)
		}
		if want != 200 {
			return nil
		}
		v, e := al.Decode(p)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	post := func(m al.Inputs, want int) al.Inputs {
		t.Helper()
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return request("POST", "", base, "same-origin", "application/json", b, want)
	}
	const formula = `{"schema":1,"name":"editor","inputs":{"s":"string","num":"int64"},"steps":[{"id":"previous","use":"test.trim@1.0.0","with":{"text":{"ref":"inputs.s"}}}],"outputs":{"n":{"value":9223372036854775807}}}`
	desc := post(al.Inputs{"action": "describe", "formula": formula}, 200)
	atoms := desc["atoms"].([]any)
	sources := desc["sources"].(al.Inputs)
	if len(atoms) != 1 || atoms[0].(al.Inputs)["key"] != "test.trim@1.0.0" || atoms[0].(al.Inputs)["inputs"].(al.Inputs)["text"] != "string" ||
		sources["inputs.s"] != "string" || sources["inputs.num"] != "int64" || sources["steps.previous"] != "string" {
		t.Fatal(desc)
	}
	makeAppend := func() al.Inputs {
		return al.Inputs{"action": "append", "formula": formula, "operation": "test.trim@1.0.0", "step": "next", "output": "answer", "bindings": al.Inputs{"text": "steps.previous"}}
	}
	result := post(makeAppend(), 200)
	document := result["formula"].(string)
	f, e := al.Parse([]byte(document))
	if e != nil || len(f.Steps) != 2 || f.Steps[1].ID != "next" || f.Steps[1].Use != "test.trim@1.0.0" || len(f.Outputs) != 2 || !strings.Contains(document, "9223372036854775807") {
		t.Fatal(document, e)
	}
	plainPlan, e := al.Compile(registry.Snapshot(), f)
	if e != nil || f.Steps[1].Control != nil {
		t.Fatal("legacy append unexpectedly added a control", e)
	}
	for _, ms := range []int{1, al.MaxStepTimeoutMS} {
		request := makeAppend()
		request["timeout_ms"] = strconv.Itoa(ms)
		if ms == al.MaxStepTimeoutMS {
			request["bindings"] = al.Inputs{"text": al.Inputs{"literal": `"literal text"`}}
		}
		timed := post(request, 200)["formula"].(string)
		tf, err := al.Parse([]byte(timed))
		if err != nil || len(tf.Steps) != 2 || tf.Steps[1].Control == nil ||
			tf.Steps[1].Control.Op != "timeout" || tf.Steps[1].Control.TimeoutMS != ms ||
			!strings.Contains(timed, `"timeout_ms":`+strconv.Itoa(ms)) ||
			!strings.Contains(timed, "9223372036854775807") {
			t.Fatal(timed, err)
		}
		plan, err := al.Compile(registry.Snapshot(), tf)
		if err != nil || plan.Hash() == plainPlan.Hash() {
			t.Fatal("timeout must be part of the plan identity", err)
		}
	}
	for _, value := range []any{"", "0", "01", "+1", "-1", "1.0", "1e2", "30001",
		"9999999999999999999999999999", int64(12), nil, al.Inputs{"op": "timeout"}} {
		request := makeAppend()
		request["timeout_ms"] = value
		post(request, 422)
	}
	arbitrary := makeAppend()
	arbitrary["control"] = al.Inputs{"op": "timeout", "timeout_ms": int64(1)}
	post(arbitrary, 400)
	literal := makeAppend()
	literal["bindings"] = al.Inputs{"text": al.Inputs{"literal": `""`}}
	fixed := post(literal, 200)["formula"].(string)
	if !strings.Contains(fixed, `"text":{"value":""}`) || !strings.Contains(fixed, "9223372036854775807") {
		t.Fatal("empty string was not stored as an exact literal", fixed)
	}
	literal["bindings"] = al.Inputs{"text": al.Inputs{"literal": "false"}}
	post(literal, 422)
	literal["bindings"] = al.Inputs{"text": al.Inputs{"literal": `""`, "ref": "inputs.s"}}
	post(literal, 422)
	literal["bindings"] = al.Inputs{"text": al.Inputs{"literal": `"` + strings.Repeat("x", 8192) + `"`}}
	post(literal, 422)
	mapOutput := func(doc, name, ref string, status int) al.Inputs {
		t.Helper()
		return post(al.Inputs{"action": "map_output", "formula": doc, "output": name, "source": ref}, status)
	}
	updatedDesc := post(al.Inputs{"action": "describe", "formula": document}, 200)
	outputSources := updatedDesc["output_sources"].(al.Inputs)
	if _, internal := outputSources["steps.previous"]; internal || outputSources["steps.next"] != "string" || outputSources["inputs.num"] != "int64" {
		t.Fatal(outputSources)
	}
	if updatedDesc["outputs"].(al.Inputs)["n"] != "int64" {
		t.Fatal(updatedDesc["outputs"])
	}
	mapOutput(document, "n", "inputs.num", 422)
	mapOutput(document, "carry", "steps.previous", 422)
	mapOutput(document, "carry", "inputs.absent", 422)
	withInput := mapOutput(document, "carry", "inputs.num", 200)["formula"].(string)
	withTerminal := mapOutput(withInput, "terminal", "steps.next", 200)["formula"].(string)
	mapped, err := al.Parse([]byte(withTerminal))
	if err != nil || len(mapped.Steps) != 2 || len(mapped.Outputs) != 4 ||
		!strings.Contains(withTerminal, "9223372036854775807") ||
		!strings.Contains(withTerminal, `"carry":{"ref":"inputs.num"}`) ||
		!strings.Contains(withTerminal, `"terminal":{"ref":"steps.next"}`) {
		t.Fatal(withTerminal, err)
	}
	for _, tc := range []struct {
		field  string
		value  any
		status int
	}{
		{"bindings", al.Inputs{"text": "inputs.num"}, 422},
		{"bindings", al.Inputs{"text": "steps.next"}, 422},
		{"bindings", al.Inputs{"text": "inputs.absent"}, 422},
		{"bindings", al.Inputs{"text": al.Inputs{"value": "literal"}}, 422},
		{"bindings", al.Inputs{"wrong": "inputs.s"}, 422},
		{"operation", "test.unknown@1.0.0", 422},
		{"operation", "test.write@1.0.0", 422},
		{"formula", strings.Replace(formula, "test.trim", "test.write", 1), 422},
		{"formula", "loom 1; formula text;", 422},
		{"formula", strings.Repeat(" ", 256<<10+1), 413},
		{"step", "previous", 422}, {"output", "n", 422}, {"step", "ю", 400},
		{"extraneous", true, 400},
	} {
		m := makeAppend()
		m[tc.field] = tc.value
		post(m, tc.status)
	}
	for _, tc := range []struct{ host, origin, site string }{
		{"not-local.example", base, "same-origin"},
		{"", "https://not-local.example", "same-origin"},
		{"", base, "cross-site"},
	} {
		request("POST", tc.host, tc.origin, tc.site, "application/json", nil, 403)
	}
	request("GET", "", base, "same-origin", "application/json", nil, 405)
	request("POST", "", base, "same-origin", "text/plain", nil, 415)
	request("POST", "", base, "same-origin", "application/json", []byte(`{"action":"describe","action":"append","formula":""}`), 400)
	request("POST", "", base, "same-origin", "application/json", bytes.Repeat([]byte(" "), (1<<20)+1), 413)
	if calls.Load() != 0 {
		t.Fatal("unexpected execution", calls.Load())
	}
}
