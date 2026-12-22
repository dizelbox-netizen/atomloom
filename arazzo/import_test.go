package arazzo

import (
	"bytes"
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const workflow = `{"arazzo":"1.0.1","info":{"title":"Local arithmetic","version":"1"},"sourceDescriptions":[{"name":"fixture","type":"openapi","url":"./fixture.json"}],"workflows":[{"workflowId":"arithmetic","inputs":{"type":"object","properties":{"a":{"type":"integer","format":"int64"}},"required":["a"]},"steps":[{"stepId":"sum","operationId":"sum","parameters":[{"name":"left","in":"query","value":"$inputs.a"},{"name":"right","in":"query","value":3}],"outputs":{"value":"$response.body"}},{"stepId":"product","operationId":"double","parameters":[{"name":"left","in":"query","value":"$steps.sum.outputs.value"},{"name":"right","in":"query","value":2}],"outputs":{"value":"$response.body"}}],"outputs":{"total":"$steps.product.outputs.value"}}]}`
const operationShape = `"parameters":[{"name":"left","in":"query","required":true,"schema":{"type":"integer","format":"int64"}},{"name":"right","in":"query","required":true,"schema":{"type":"integer","format":"int64"}}],"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"type":"integer","format":"int64"}}}}}`
const source = `{"openapi":"3.1.0","info":{"title":"Local declarations","version":"1"},"paths":{"/sum":{"get":{"operationId":"sum",` + operationShape + `}},"/double":{"get":{"operationId":"double",` + operationShape + `}}}}`
const mapper = `{"sum":"fixture.add@1.0.0","double":"fixture.multiply@1.0.0"}`

func TestOfflineArazzoImport(t *testing.T) {
	ctx := context.Background()
	var registry al.Registry
	var calls []string
	for _, name := range []string{"add", "multiply", "blocked"} {
		spec := al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure}
		if name == "blocked" {
			spec.Effect, spec.Capabilities = al.Read, []string{"fixture.read"}
		}
		err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls = append(calls, name)
			a, b := in["left"].(int64), in["right"].(int64)
			if name == "multiply" {
				return a * b, nil
			}
			return a + b, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	s := registry.Snapshot()
	run := func(w, o, m string) (ImportReport, error) {
		return Import(ctx, s, []byte(w), []byte(o), []byte(m), "./fixture.json", "arithmetic")
	}
	report, err := run(workflow, source, mapper)
	if err != nil || report.Status != "import_review_only" || len(calls) != 0 || report.SourceSHA256 != fingerprint([]byte(source)) || report.ArazzoSHA256 != fingerprint([]byte(workflow)) || report.MappingSHA256 != fingerprint([]byte(mapper)) {
		t.Fatal(report, err, calls)
	}
	if bytes.Contains(report.Document, []byte("./fixture.json")) {
		t.Fatal("locator leaked")
	}
	f, err := al.Parse(report.Document)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Steps[1].Depends) != 1 || f.Steps[1].Depends[0] != "sum" {
		t.Fatal("sequential edge missing")
	}
	p, err := al.Compile(s, f)
	if err != nil || p.Hash() != report.PlanHash {
		t.Fatal(err)
	}
	out, err := p.Execute(ctx, al.Inputs{"a": int64(2)}, al.Limits{})
	if err != nil || out["total"] != int64(10) || strings.Join(calls, ",") != "add,multiply" {
		t.Fatal(out, err, calls)
	}
	calls = nil
	independent := strings.Replace(workflow, `"$steps.sum.outputs.value"`, `4`, 1)
	alternate, err := run(independent, source, mapper)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(alternate.Document, []byte(`"depends_on":["sum"]`)) {
		t.Fatal("missing explicit edge for independent steps")
	}
	for _, tc := range []struct {
		w, o, m string
		code    al.Code
	}{
		{strings.Replace(workflow, "./fixture.json", "https://example.invalid/source.json", 1), source, mapper, al.Invalid},
		{strings.Replace(workflow, "1.0.1", "1.1.0", 1), source, mapper, al.Invalid},
		{strings.Replace(workflow, `"operationId":"sum"`, `"operationId":"sum","onSuccess":[]`, 1), source, mapper, al.Invalid},
		{strings.Replace(workflow, `"$inputs.a"`, `"$steps.product.outputs.value"`, 1), source, mapper, al.Invalid},
		{strings.Replace(workflow, `"operationId":"sum"`, `"operationId":"unmapped"`, 1), source, mapper, al.Denied},
		{workflow, strings.Replace(source, `"required":true`, `"required":false`, 1), mapper, al.Invalid},
		{workflow, strings.Replace(source, `"schema":{"type":"integer","format":"int64"}`, `"schema":{"type":"boolean"}`, 1), mapper, al.Conflict},
		{workflow, strings.Replace(source, `"operationId":"double"`, `"operationId":"sum"`, 1), mapper, al.Conflict},
		{workflow, source, strings.Replace(mapper, "fixture.add", "fixture.blocked", 1), al.Denied},
		{workflow, source, `{"sum":"fixture.add@1.0.0","sum":"fixture.multiply@1.0.0"}`, al.Invalid},
	} {
		got, e := run(tc.w, tc.o, tc.m)
		if !al.Is(e, tc.code) || got.Document != nil || len(calls) != 0 {
			t.Fatal(got, e, calls)
		}
	}
	cancel, stop := context.WithCancel(ctx)
	stop()
	if got, e := Import(cancel, s, []byte(workflow), []byte(source), []byte(mapper), "./fixture.json", "arithmetic"); !al.Is(e, al.Canceled) || got.Document != nil {
		t.Fatal(got, e)
	}
}
