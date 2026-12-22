package studio

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestVisualLoomEdits(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	call := func(m al.Inputs, want int) al.Inputs {
		t.Helper()
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/authoring", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		wb.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatalf("status %d, want %d: %s", resp.Code, want, resp.Body.String())
		}
		v, e := al.Decode(resp.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	source := `loom 1;
formula editor;
# Ёжик ; input fake: bool;
input text: string;
let trim = text.trim@1.0.0(text = $inputs.text);
output result = $steps.trim;
output large = 9223372036854775807;
`
	d := call(al.Inputs{"action": "visual_describe", "formula": source}, 200)
	rows := d["statements"].([]any)
	if len(rows) != 4 || rows[1].(al.Inputs)["operation"] != "text.trim@1.0.0" ||
		rows[1].(al.Inputs)["args"].(al.Inputs)["text"] != "$inputs.text" ||
		rows[3].(al.Inputs)["syntax"] != "output large = 9223372036854775807;" {
		t.Fatal(rows)
	}
	edit := func(src, mode, role, name, statement string, want int) al.Inputs {
		return call(al.Inputs{"action": "visual_edit", "formula": src, "mode": mode, "role": role, "name": name, "statement": statement}, want)
	}
	changed := edit(source, "replace", "step", "trim", `let trim = text.trim@1.0.0(text = "new; # no comment");`, 200)["formula"].(string)
	if changed != strings.Replace(source, "$inputs.text", `"new; # no comment"`, 1) {
		t.Fatal(changed)
	}
	withStep := edit(changed, "append", "step", "", `let size = text.rune_count@1.0.0(text = $steps.trim);`, 200)["formula"].(string)
	withOutput := edit(withStep, "append", "output", "", `output count = $steps.size;`, 200)["formula"].(string)
	edit(withOutput, "remove", "step", "size", "", 422)
	edit(changed, "replace", "step", "trim", `let trim = text.trim@1.0.0(text = "x"); input extra: bool;`, 422)
	edit(changed, "replace", "step", "trim", `let renamed = text.trim@1.0.0(text = "x");`, 422)
	noCount := edit(withOutput, "remove", "output", "count", "", 200)["formula"].(string)
	edit(noCount, "remove", "step", "size", "", 200)
	bundle := `loom bundle 1;
def local.trim@1.0.0 {
 loom 1;
 formula trim;
 input text: string;
 let clean = text.trim@1.0.0(text = $inputs.text);
 output clean = $steps.clean;
}
entry {
 loom 1;
 formula main;
 let result = local.trim@1.0.0(text = " title ");
 output record = $steps.result;
}
`
	section := call(al.Inputs{"action": "visual_describe", "formula": bundle, "section": "local.trim@1.0.0"}, 200)
	if section["section"] != "local.trim@1.0.0" || len(section["statements"].([]any)) != 3 {
		t.Fatal(section)
	}
	revised := call(al.Inputs{"action": "visual_edit", "formula": bundle, "section": "local.trim@1.0.0", "mode": "replace", "role": "step", "name": "clean", "statement": `let clean = text.trim@1.0.0(text = "changed");`}, 200)["formula"].(string)
	if revised != strings.Replace(bundle, "$inputs.text", `"changed"`, 1) {
		t.Fatal(revised)
	}
	p, isBundle, e := wb.compilePreviewDocument(revised)
	if e != nil || !isBundle {
		t.Fatal(e)
	}
	got, e := p.Run(t.Context(), al.Inputs{})
	if e != nil || got["record"].(al.Inputs)["clean"] != "changed" {
		t.Fatal(got, e)
	}
	call(al.Inputs{"action": "visual_edit", "formula": bundle, "section": "local.trim@1.0.0", "mode": "append", "role": "input", "name": "", "statement": `input unmet: int64;`}, 422)

	live := kirov.WorkflowFormula()
	main := call(al.Inputs{"action": "visual_describe", "formula": live, "profile": "kirov-live"}, 200)
	wantSections := map[string]string{"old": "kirov.read_registry@1.0.0", "scan": "kirov.parallel_sources@1.0.0", "publication": "kirov.publish_registry@1.0.0"}
	for _, raw := range main["statements"].([]any) {
		row := raw.(al.Inputs)
		name := row["name"].(string)
		if target, check := wantSections[name]; check {
			links, ok := row["sections"].([]any)
			if !ok || len(links) != 1 || links[0] != target {
				t.Fatalf("%s has wrong subformula link: %v", name, row)
			}
			delete(wantSections, name)
		}
		if name == "candidates" && row["sections"] != nil {
			t.Fatal("native-only row linked as a subformula")
		}
	}
	if len(wantSections) != 0 {
		t.Fatal(wantSections)
	}
	profile := al.Inputs{"action": "visual_describe", "formula": live, "profile": "kirov-live", "section": "kirov.mirkvartir_card@1.0.0"}
	visible := call(profile, 200)
	if len(visible["sections"].([]any)) != 22 {
		t.Fatal("expected twenty-two visible sections")
	}
	fields := al.Inputs{"action": "visual_edit", "formula": live, "profile": "kirov-live", "section": "kirov.mirkvartir_card@1.0.0", "role": "step", "name": "description", "mode": "replace", "statement": `let description = text.truncate_runes@1.0.0(text = $steps.normalized_desc, limit = 80);`}
	revisedLive := call(fields, 200)["formula"].(string)
	if !strings.Contains(revisedLive, "limit = 80;") && !strings.Contains(revisedLive, "limit = 80);") {
		t.Fatal("wrong section not edited")
	}
	fields["name"] = "html"
	fields["statement"] = `let html = source.http_read_html@1.0.0(url = $inputs.url, origin = "https://example.test", limit_bytes = 4194304);`
	call(fields, 422)

	draft := call(al.Inputs{"action": "visual_detach_kirov"}, 200)["formula"].(string)
	if strings.Contains(draft, "kirov.group_addresses") || !strings.Contains(draft, "records.where_fields_differ") {
		t.Fatal(draft)
	}
	call(al.Inputs{"action": "visual_describe", "formula": draft}, 200)
}

func TestVisualConvertBundleThenEditKeepsDependencies(t *testing.T) {
	r := std.Registry()
	calls := 0
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.must_not_run", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
		Apply:      func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	call := func(m al.Inputs, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/authoring", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		wb.ServeHTTP(resp, req)
		if resp.Code != status {
			t.Fatalf("wanted %d got %d %s", status, resp.Code, resp.Body.String())
		}
		decoded, e := al.Decode(resp.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return decoded.(al.Inputs)
	}
	raw := `{"schema":1,"entry":{"schema":1,"name":"main","inputs":{},"steps":[{"id":"call","use":"local.trim@1.0.0","with":{}}],"outputs":{"value":{"ref":"steps.call"}}},"definitions":{"local.trim@1.0.0":{"schema":1,"name":"normalize","inputs":{},"steps":[{"id":"seed","use":"fixture.must_not_run@1.0.0","with":{}},{"id":"trim","use":"text.trim@1.0.0","with":{"text":{"value":" old "}},"depends_on":["seed"]}],"outputs":{"value":{"ref":"steps.trim"},"large":{"value":-9223372036854775808}}}}}`
	before, _, err := wb.compilePreviewDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	converted := call(al.Inputs{"action": "visual_convert", "formula": raw}, 200)
	source := converted["formula"].(string)
	if converted["plan_hash"] != before.Hash() || !strings.Contains(source, "after seed") {
		t.Fatal(converted)
	}
	d := call(al.Inputs{"action": "visual_describe", "formula": source, "section": "local.trim@1.0.0"}, 200)
	step := d["statements"].([]any)[1].(al.Inputs)
	if step["operation"] != "text.trim@1.0.0" || step["after"].([]any)[0] != "seed" {
		t.Fatal(d)
	}
	edited := call(al.Inputs{"action": "visual_edit", "formula": source, "section": "local.trim@1.0.0", "mode": "replace", "role": "step", "name": "trim", "statement": `let trim = text.trim@1.0.0(text = " new ") after seed;`}, 200)["formula"].(string)
	p, _, err := wb.compilePreviewDocument(edited)
	if err != nil || p.Hash() == before.Hash() || calls != 0 {
		t.Fatalf("edit ran or failed: %v %d", err, calls)
	}
	out, err := p.Run(context.Background(), al.Inputs{})
	if err != nil || calls != 1 || out["value"].(al.Inputs)["value"] != "new" || out["value"].(al.Inputs)["large"] != int64(-9223372036854775808) {
		t.Fatalf("edited result: %+v %v", out, err)
	}
	call(al.Inputs{"action": "visual_convert", "formula": raw, "profile": "kirov-live"}, 400)
	bad := strings.Replace(raw, "text.trim@1.0.0", "text.trim@100.0.0", 1)
	result := call(al.Inputs{"action": "visual_convert", "formula": bad}, 422)
	if result["formula"] != nil || calls != 1 {
		t.Fatal(result, calls)
	}
}

func TestVisualFilterPredicateContextAndEdits(t *testing.T) {
	registry := std.Registry()
	calls := 0
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "visual.keep", Version: "1.0.0", Inputs: al.Ports{"item": al.Object},
			Output: al.Bool, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["item"].(al.Inputs)["keep"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	const bundle = `loom bundle 1;
def local.keep@1.0.0 {
 loom 1;
 formula keep;
 input item: object;
 let checked = visual.keep@1.0.0(item = $inputs.item);
 output allow = $steps.checked;
}
entry {
 loom 1;
 formula filter_rows;
 input rows: records;
 filter selected then local.keep@1.0.0(items = $inputs.rows);
 output result = $steps.selected;
}
`
	call := func(m al.Inputs, status int) al.Inputs {
		t.Helper()
		m["formula"] = bundle
		b, _ := json.Marshal(m)
		request := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/authoring", strings.NewReader(string(b)))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		wb.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%d expected %d: %s", response.Code, status, response.Body)
		}
		v, err := al.Decode(response.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	main := call(al.Inputs{"action": "visual_describe", "section": ""}, 200)
	row := main["statements"].([]any)[1].(al.Inputs)
	graph := main["graph"].(al.Inputs)
	step := graph["steps"].([]any)[0].(al.Inputs)
	target := graph["control_targets"].(al.Inputs)["selected"].([]any)[0].(al.Inputs)
	if row["operation"] != nil || row["sections"].([]any)[0] != "local.keep@1.0.0" ||
		step["control"] != "filter" || step["output"] != "records" || target["operation"] != "local.keep@1.0.0" {
		t.Fatal(row, step, target)
	}
	section := call(al.Inputs{"action": "visual_describe", "section": "local.keep@1.0.0"}, 200)
	if section["graph"].(al.Inputs)["inputs"].(al.Inputs)["item"] != "object" ||
		section["graph"].(al.Inputs)["outputs"].(al.Inputs)["allow"] != "bool" {
		t.Fatal(section)
	}
	change := func(statement string, status int) al.Inputs {
		return call(al.Inputs{"action": "visual_edit", "section": "local.keep@1.0.0", "mode": "replace",
			"role": "output", "name": "allow", "statement": statement}, status)
	}
	changed := change("output allow = false;", 200)["formula"].(string)
	if changed != strings.Replace(bundle, "output allow = $steps.checked;", "output allow = false;", 1) {
		t.Fatal(changed)
	}
	if bad := change("output allow = 0;", 422); bad["formula"] != nil || calls != 0 {
		t.Fatal(bad, calls)
	}
	original, _, err := wb.compilePreviewDocument(bundle)
	if err != nil {
		t.Fatal(err)
	}
	edited, _, err := wb.compilePreviewDocument(changed)
	if err != nil || original.Hash() == edited.Hash() || calls != 0 {
		t.Fatal(err, calls)
	}
	input := al.Inputs{"rows": []any{al.Inputs{"keep": true}, al.Inputs{"keep": false}}}
	first, err := original.Run(t.Context(), input)
	if err != nil || len(first["result"].([]any)) != 1 {
		t.Fatal(first, err)
	}
	second, err := edited.Run(t.Context(), input)
	if err != nil || len(second["result"].([]any)) != 0 {
		t.Fatal(second, err)
	}
}
