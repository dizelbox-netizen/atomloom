package studio

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestVisualRewireTransformItems(t *testing.T) {
	src, e := os.ReadFile("../examples/pure-transform/flow.loom")
	if e != nil {
		t.Fatal(e)
	}
	source := string(src)
	source = strings.Replace(source, "input csv:string;", "input csv:string;\n  input csv2:string;\n  input direct:records;\n  input direct_extra:records;", 1)
	previous := "  transform ready then local.normalize_row@1.0.0(items=$steps.data,batch_label=$inputs.batch_label);"
	next := `  let alternative = csv.decode_typed@1.0.0(text=$inputs.csv2,schema={"id":"int64","description":"string"});
  let earlier_cycle = records.project@1.0.0(rows=$steps.ready,columns=["id"]);
  # transform ready then local.normalize_row@1.0.0(items=$steps.data,batch_label=$inputs.batch_label);
  transform ready then local.normalize_row@1.0.0(
      items = # keep exact source span: $steps.data and $steps.data_suffix
        $steps.data, batch_label = $inputs.batch_label) after alternative;
  let later = records.project@1.0.0(rows=$steps.ready,columns=["id"]);
`
	source = strings.Replace(source, previous, next, 1)
	source = strings.ReplaceAll(source, "\n", "\r\n")
	reg := std.Registry()
	calls := 0
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Object, Effect: al.Read, Capabilities: []string{"fixture.read"}}, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return al.Inputs{}, nil }}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.spy", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["item"], nil }}); err != nil {
		t.Fatal(err)
	}
	source = strings.Replace(source, "  output row = $steps.marked;", "  let proof = fixture.spy@1.0.0(item=$steps.marked);\r\n  output row = $steps.proof;", 1)
	atoms := reg.Snapshot()
	wb := local{snapshot: atoms, slots: make(chan struct{}, 1)}
	compile := func(doc string) *al.Plan {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument([]byte(doc), al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	route := func(path string, raw string, status int, origins ...string) al.Inputs {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		for _, origin := range origins {
			r.Header.Add("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(w.Code, status, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	author := func(m al.Inputs, status int) al.Inputs {
		t.Helper()
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return route("/api/authoring", string(b), status)
	}
	describe := func(src, section string) al.Inputs {
		return author(al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	p := compile(source)
	described := describe(source, "")
	if described["hash"] != p.Hash() || described["transform_source_sha256"] != visualBundleIdentity(source) {
		t.Fatal("missing bundle provenance")
	}
	var offer al.Inputs
	for _, v := range described["statements"].([]any) {
		s := v.(al.Inputs)
		if s["name"] == "ready" {
			offer = s["transform_items"].(al.Inputs)
		}
	}
	if !reflect.DeepEqual(offer, al.Inputs{"current": "steps.data", "refs": []any{"inputs.direct", "inputs.direct_extra", "steps.alternative"}}) {
		t.Fatal(offer)
	}
	input := func(ref string) al.Inputs {
		return al.Inputs{"action": "visual_rewire_transform_items", "formula": source,
			"expected_source": visualBundleIdentity(source), "expected_plan": p.Hash(), "step": "ready", "ref": ref}
	}
	out := author(input("steps.alternative"), 200)
	want := strings.Replace(source, "        $steps.data, batch_label", "        $steps.alternative, batch_label", 1)
	if len(out) != 2 || out["formula"] != want || out["hash"] != compile(want).Hash() || out["hash"] == p.Hash() {
		t.Fatal("not one exact token splice")
	}
	direct := author(input("inputs.direct_extra"), 200)
	directSource := strings.Replace(source, "        $steps.data, batch_label", "        $inputs.direct_extra, batch_label", 1)
	if direct["formula"] != directSource || direct["hash"] != compile(directSource).Hash() {
		t.Fatal("lexical near ref")
	}
	for _, bad := range []string{"steps.earlier_cycle", "steps.later", "steps.ready", "steps.point_count", "inputs.batch_label", "steps.data", "inputs.direct_extr"} {
		if rep := author(input(bad), 422); len(rep) != 1 || rep["formula"] != nil {
			t.Fatal(rep)
		}
	}
	if rep := author(input("$inputs.direct"), 400); rep["formula"] != nil {
		t.Fatal(rep)
	}
	stale := input("inputs.direct")
	stale["formula"] = source + "\r\n# format change only\r\n"
	if compile(stale["formula"].(string)).Hash() != p.Hash() {
		t.Fatal("precondition: semantic plan should remain unchanged")
	}
	if rep := author(stale, 422); rep["formula"] != nil {
		t.Fatal(rep)
	}
	stale = input("inputs.direct")
	stale["expected_plan"] = strings.Repeat("0", 64)
	author(stale, 422)
	wrong := input("inputs.direct")
	wrong["sample"] = "not authorized"
	author(wrong, 400)
	helper := describe(source, "local.normalize_row@1.0.0")
	if helper["transform_source_sha256"] != nil {
		t.Fatal("unexpected child scope")
	}
	withRead := source + "\r\ndef local.unused_effect@1.0.0 {loom 1; formula extra; let x=fixture.read@1.0.0(); output x=$steps.x;}\r\n"
	if rep := author(al.Inputs{"action": "visual_describe", "formula": withRead, "section": ""}, 422); rep["transform_source_sha256"] != nil {
		t.Fatal("unused effect granted offer")
	}
	bad := input("inputs.direct")
	bad["formula"], bad["expected_source"], bad["expected_plan"] = withRead, visualBundleIdentity(withRead), p.Hash()
	author(bad, 422)
	b := input("inputs.direct")
	b["formula"] = "loom 1; formula flat; input rows:records; output rows=$inputs.rows;"
	author(b, 400)
	bundle, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	portable, err := json.Marshal(bundle.JSONDocument(p))
	if err != nil {
		t.Fatal(err)
	}
	b["formula"] = string(portable)
	author(b, 400)
	body, _ := json.Marshal(input("inputs.direct"))
	route("/api/authoring?", string(body), 400)
	escaped := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/%61uthoring", nil)
	rejected := httptest.NewRecorder()
	wb.visualRewireTransformItems(rejected, escaped, input("inputs.direct"))
	if rejected.Code != 400 {
		t.Fatal(rejected.Code)
	}
	route("/api/authoring", string(body), 403, "http://127.0.0.1:7071", "http://127.0.0.1:7071")
	route("/api/authoring", string(body), 403, "")
	route("/api/authoring", strings.TrimSuffix(string(body), "}")+`,"ref":"inputs.direct"}`, 400)
	if calls != 0 {
		t.Fatal("compiler/edit executed fixture", calls)
	}
	jsonInput := al.Inputs{"csv": "id,description\n1,Before\n", "csv2": "id,description\n2, After \n", "batch_label": "batch",
		"direct": []any{}, "direct_extra": []any{}}
	got, err := compile(out["formula"].(string)).Execute(t.Context(), jsonInput, al.Limits{})
	expected := al.Inputs{"rows": []any{al.Inputs{"id": int64(2), "description": "After", "batch": "batch"}}}
	if err != nil || !reflect.DeepEqual(got, expected) || calls != 1 {
		t.Fatal(got, err, calls)
	}
}
