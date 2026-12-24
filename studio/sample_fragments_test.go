package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStructuredSampleFragmentsExactInertAndPinned(t *testing.T) {
	reg := std.Registry()
	var calls atomic.Int32
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.structured_sample_spy", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["value"], nil }}); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	source := `loom 1; formula structured;
 input rows: records; input arr: array; input obj: object; input missing: null; input count: int64; input flag: bool; input note: string; input price: money;
 let copy = test.structured_sample_spy@1.0.0(value = $inputs.count);
 output result = $steps.copy; output saved_rows = $inputs.rows; output saved_arr = $inputs.arr; output saved_obj = $inputs.obj; output saved_null = $inputs.missing; output saved_note = $inputs.note; output saved_price = $inputs.price; output saved_flag = $inputs.flag;`
	sample := `{"rows":[{"n":9223372036854775807,"low":-9223372036854775808,"nil":null,"text":"\uD83D\uDE03\\\"\r\n"}],"arr":[-9223372036854775808,{"max":9223372036854775807,"nil":null},false],"obj":{"nested":{"zero":0,"str":"<>&\u0000"},"empty":[]},"missing":null,"count":7,"flag":false,"note":"\r\n\tquoted \" \\","price":{"currency":"RUB","minor":9223372036854775807}}`
	p, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	digest := func(s string) string { return studioExperimentDigest([]byte(s)) }
	load := al.Inputs{"action": "load", "expected_source": digest(source), "expected_sample": digest(sample), "expected_plan": p.Hash()}
	request := func(body al.Inputs, path string, origins []string, ctx context.Context) *httptest.ResponseRecorder {
		t.Helper()
		b, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(b)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		for _, origin := range origins {
			r.Header.Add("Origin", origin)
		}
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		return w
	}
	origin := []string{"http://127.0.0.1"}
	body := func(op al.Inputs) al.Inputs {
		return al.Inputs{"formula": source, "inputs": sample, "execute": false, "sample_fragments": op}
	}
	decode := func(w *httptest.ResponseRecorder) al.Inputs {
		t.Helper()
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e, w.Body.String())
		}
		return v.(al.Inputs)
	}
	bad := func(payload al.Inputs, status int, code al.Code) {
		t.Helper()
		w := request(payload, "/api/preview", origin, t.Context())
		if w.Code != status || !reflect.DeepEqual(decode(w), al.Inputs{"error": al.Inputs{"code": string(code)}}) {
			t.Fatal(w.Code, w.Body.String(), status, code)
		}
		if calls.Load() != 0 {
			t.Fatal("unexpected dispatch")
		}
	}
	w := request(body(load), "/api/preview", origin, t.Context())
	got := decode(w)
	if w.Code != 200 || got["status"] != "loaded" || got["plan_hash"] != p.Hash() || got["source_sha256"] != digest(source) || got["sample_sha256"] != digest(sample) || len(got) != 5 || calls.Load() != 0 {
		t.Fatal(w.Code, w.Body.String(), calls.Load())
	}
	original, e := al.Decode([]byte(sample))
	if e != nil {
		t.Fatal(e)
	}
	orig := original.(al.Inputs)
	fields := got["fields"].(al.Inputs)
	if len(fields) != 8 {
		t.Fatal(fields)
	}
	for name, row := range fields {
		v := row.(al.Inputs)
		if len(v) != 2 || v["kind"] != string(p.Inputs()[name]) {
			t.Fatal(name, v)
		}
		raw, ok := v["json"].(string)
		if !ok {
			t.Fatal(v)
		}
		x, e := al.Decode([]byte(raw))
		if e != nil || !reflect.DeepEqual(x, orig[name]) {
			t.Fatal(name, x, e)
		}
	}
	recompose := func(changes al.Inputs) al.Inputs {
		op := maps.Clone(load)
		op["action"] = "recompose"
		op["changes"] = changes
		return op
	}
	changes := al.Inputs{"count": "8", "rows": `[{"changed":-9223372036854775808,"nil":null}]`}
	w = request(body(recompose(changes)), "/api/preview", origin, t.Context())
	result := decode(w)
	if w.Code != 200 || result["status"] != "recomposed" || len(result) != 6 || result["sample_sha256"] != digest(sample) || result["source_sha256"] != digest(source) || result["plan_hash"] != p.Hash() {
		t.Fatal(w.Code, w.Body.String())
	}
	candidate := result["candidate_json"].(string)
	decoded, e := al.Decode([]byte(candidate))
	if e != nil {
		t.Fatal(e)
	}
	if result["candidate_sha256"] != digest(candidate) {
		t.Fatal(result)
	}
	expected := maps.Clone(orig)
	expected["count"] = int64(8)
	expected["rows"] = []any{al.Inputs{"changed": int64(-9223372036854775808), "nil": nil}}
	if !reflect.DeepEqual(decoded, expected) || calls.Load() != 0 {
		t.Fatal(decoded, expected, calls.Load())
	}
	// A depth-47 standalone fragment admits the extra containing object
	// depth. A depth-48 fragment alone decodes, but Plan.ValidateInputs
	// validates the entire object and must refuse the added level.
	nested := func(depth int) string {
		return strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth)
	}
	for _, depth := range []int{47, 48} {
		if _, e := al.Decode([]byte(nested(depth))); e != nil {
			t.Fatal("standalone fragment", depth, e)
		}
	}
	w = request(body(recompose(al.Inputs{"arr": nested(47)})), "/api/preview", origin, t.Context())
	if w.Code != 200 {
		t.Fatal("depth 47", w.Code, w.Body.String())
	}
	deepCandidate := decode(w)["candidate_json"].(string)
	deepValue, e := al.Decode([]byte(deepCandidate))
	if e != nil || !reflect.DeepEqual(deepValue.(al.Inputs)["obj"], orig["obj"]) || calls.Load() != 0 {
		t.Fatal("depth 47 candidate", e, calls.Load())
	}
	bad(body(recompose(al.Inputs{"arr": nested(48)})), 422, al.Limit)
	w = request(body(load), "/api/preview", origin, t.Context())
	if w.Code != 200 || !reflect.DeepEqual(decode(w), got) || calls.Load() != 0 {
		t.Fatal("original after depth refusal", w.Code, w.Body.String(), calls.Load())
	}
	// Stale raw/plan pins refuse, including semantically identical source/sample spacing.
	for _, key := range []string{"expected_source", "expected_sample", "expected_plan"} {
		op := recompose(al.Inputs{"count": "8"})
		op[key] = strings.Repeat("0", 64)
		bad(body(op), 409, al.Conflict)
	}
	b := body(recompose(al.Inputs{"count": "8"}))
	b["inputs"] = sample + " "
	bad(b, 409, al.Conflict)
	b = body(recompose(al.Inputs{"count": "8"}))
	b["formula"] = source + " "
	bad(b, 409, al.Conflict)
	for _, wrong := range []al.Inputs{{"rows": `[{"a":1,"a":2}]`}, {"arr": `[{"nested":1,"nested":2}]`}, {"obj": `{"x":"\ud800"}`}, {"count": "1e1"}, {"count": "1.0"}, {"count": "9223372036854775808"}, {"count": "true"}, {"missing": "0"}, {"rows": "[1]"}, {"price": `{"currency":"rub","minor":0}`}, {"unknown": "1"}, {"obj": "{} {}"}, {"flag": true}} {
		bad(body(recompose(wrong)), 422, al.Invalid)
	}
	bad(body(recompose(al.Inputs{})), 400, al.Invalid)
	op := maps.Clone(load)
	op["unknown"] = true
	bad(body(op), 400, al.Invalid)
	b = body(load)
	b["execute"] = true
	bad(b, 400, al.Invalid)
	b = body(load)
	b["trace"] = "top_level"
	bad(b, 400, al.Invalid)
	b = body(load)
	badSample := strings.Replace(sample, `"nested":{"zero":0`, `"nested":{"zero":0,"zero":0`, 1)
	b["inputs"] = badSample
	op = maps.Clone(load)
	op["expected_sample"] = digest(badSample)
	b["sample_fragments"] = op
	bad(b, 422, al.Invalid)
	bad(body(recompose(al.Inputs{"note": `"` + strings.Repeat("x", maxStructuredFragment) + `"`})), 413, al.Limit)
	for _, badOrigins := range [][]string{nil, {"http://example.invalid"}, {"http://127.0.0.1", "http://127.0.0.1"}} {
		w = request(body(load), "/api/preview", badOrigins, t.Context())
		if w.Code != 403 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w = request(body(load), "/api/preview?", origin, t.Context())
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w = request(body(load), "/api/preview", origin, ctx)
	if w.Code != 422 || calls.Load() != 0 {
		t.Fatal(w.Code, w.Body.String(), calls.Load())
	}
	// Outer JSON escaped surrogate validation is distinct from the inner
	// sample/fragment JSON checks. A lone outer escape would otherwise be
	// decoded to U+FFFD and match a crafted pin over the normalized string.
	rawRequest := func(raw []byte) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		return w
	}
	replacement := string(rune(0xfffd))
	backslash := string(rune(92))
	outerSample := strings.Replace(sample, "quoted", replacement, 1)
	outerOp := maps.Clone(load)
	outerOp["expected_sample"] = digest(outerSample)
	outerBody := body(outerOp)
	outerBody["inputs"] = outerSample
	wire, _ := json.Marshal(outerBody)
	if w = rawRequest(wire); w.Code != 200 {
		t.Fatal("valid replacement scalar", w.Code, w.Body.String())
	}
	for _, surrogate := range []string{backslash + "ud800", backslash + "udc00"} {
		malformed := bytes.Replace(wire, []byte(replacement), []byte(surrogate), 1)
		if bytes.Equal(malformed, wire) {
			t.Fatal("outer surrogate fixture did not change")
		}
		if w = rawRequest(malformed); w.Code != 400 || decode(w)["error"].(al.Inputs)["code"] != string(al.Invalid) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	outerSample = strings.Replace(sample, "quoted", "😃", 1)
	outerOp["expected_sample"] = digest(outerSample)
	outerBody["inputs"] = outerSample
	wire, _ = json.Marshal(outerBody)
	paired := bytes.Replace(wire, []byte("😃"), []byte(backslash+"ud83d"+backslash+"ude03"), 1)
	if bytes.Equal(paired, wire) {
		t.Fatal("outer pair fixture did not change")
	}
	if w = rawRequest(paired); w.Code != 200 || decode(w)["sample_sha256"] != digest(outerSample) {
		t.Fatal(w.Code, w.Body.String())
	}
	// The outer checker supports the existing full 1 MiB body bound rather
	// than introducing the inner 384 KiB cap on escaped transport.
	largeSample := maps.Clone(orig)
	largeSample["note"] = strings.Repeat(string(rune(34)), 90<<10)
	largeSample["obj"] = al.Inputs{"text": strings.Repeat(string(rune(34)), 90<<10)}
	largeRaw, _ := json.Marshal(largeSample)
	outerOp["expected_sample"] = digest(string(largeRaw))
	outerBody["inputs"] = string(largeRaw)
	wire, _ = json.Marshal(outerBody)
	if len(wire) <= maxStructuredSample || len(wire) > maxBody || len(largeRaw) > maxStructuredSample {
		t.Fatal("large escaped fixture", len(wire), len(largeRaw))
	}
	if w = rawRequest(wire); w.Code != 200 || calls.Load() != 0 {
		t.Fatal("outer bound", w.Code, calls.Load())
	}
	// Explicit ordinary Preview alone actually executes the synthetic atom.
	w = request(al.Inputs{"formula": source, "inputs": candidate, "execute": true}, "/api/preview", origin, t.Context())
	if w.Code != 200 || calls.Load() != 1 {
		t.Fatal(w.Code, w.Body.String(), calls.Load())
	}
	outputs, e := al.Decode([]byte(decode(w)["outputs"].(string)))
	if e != nil {
		t.Fatal(e)
	}
	o := outputs.(al.Inputs)
	if o["result"] != int64(8) || !reflect.DeepEqual(o["saved_arr"], orig["arr"]) || !reflect.DeepEqual(o["saved_obj"], orig["obj"]) || !reflect.DeepEqual(o["saved_price"], orig["price"]) || o["saved_null"] != nil || o["saved_note"] != orig["note"] || o["saved_flag"] != false {
		t.Fatal(o)
	}
}
