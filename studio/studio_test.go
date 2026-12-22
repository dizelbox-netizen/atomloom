package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/studio"
)

func TestStudioOnLoopback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	l, err := apphost.OpenLoopback(ctx, "127.0.0.1:0")
	if err != nil {
		cancel()
		t.Skipf("loopback unavailable: %v", err)
	}
	r := std.Registry()
	var calls atomic.Int32
	if err = r.Register(al.Func{Descriptor: al.Spec{Name: "studio.read", Version: "1.0.0", Inputs: al.Ports{"value": al.String},
		Output: al.String, Effect: al.Read, Capabilities: []string{"test.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { calls.Add(1); return "unreachable", nil }}); err != nil {
		cancel()
		l.Close()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- studio.Serve(ctx, l, r.Snapshot()) }()
	t.Cleanup(func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
		l.Close()
	})
	base := "http://" + l.Addr().String()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}
	request := func(method, path, content, host, origin, site string, body []byte) (int, http.Header, []byte) {
		t.Helper()
		q, e := http.NewRequest(method, base+path, bytes.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		if content != "" {
			q.Header.Set("Content-Type", content)
		}
		if host != "" {
			q.Host = host
		}
		if origin != "" {
			q.Header.Set("Origin", origin)
		}
		if site != "" {
			q.Header.Set("Sec-Fetch-Site", site)
		}
		response, e := client.Do(q)
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		b, e := io.ReadAll(response.Body)
		if e != nil {
			t.Fatal(e)
		}
		return response.StatusCode, response.Header, b
	}
	bfile := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile("../examples/data-quality/" + name + ".json")
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	run := func(f, in string, exec bool, expected int) al.Inputs {
		t.Helper()
		req, _ := json.Marshal(al.Inputs{"formula": f, "inputs": in, "execute": exec})
		code, _, body := request("POST", "/api/preview", "application/json", "", base, "same-origin", req)
		if code != expected {
			t.Fatalf("want %d got %d: %s", expected, code, body)
		}
		v, e := al.Decode(body)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	jsonEq := func(a, b []byte) bool {
		aa, ea := al.Decode(a)
		bb, eb := al.Decode(b)
		if ea != nil || eb != nil {
			t.Fatal(ea, eb)
		}
		aj, _ := json.Marshal(aa)
		bj, _ := json.Marshal(bb)
		return bytes.Equal(aj, bj)
	}
	status, header, body := request("GET", "/", "", "", "", "", nil)
	if status != 200 || !strings.Contains(string(body), "AtomLoom Studio") || !strings.Contains(header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || header.Get("Cache-Control") != "no-store" {
		t.Fatal(status, header)
	}
	for _, path := range []string{"/studio.js", "/studio.css"} {
		if code, _, b := request("GET", path, "", "", "", "", nil); code != 200 || len(b) == 0 {
			t.Fatal(path, code)
		}
	}
	for _, tc := range []struct{ host, origin, site string }{
		{"not-local.example", "", ""}, {"", "https://example.org", ""}, {"", "", "cross-site"},
	} {
		code, _, _ := request("POST", "/api/preview", "application/json", tc.host, tc.origin, tc.site, []byte("{}"))
		if code != 403 {
			t.Fatal(tc, code)
		}
	}
	code, _, _ := request("POST", "/api/preview", "text/plain", "", "", "", []byte("{}"))
	if code != 415 {
		t.Fatal(code)
	}
	code, _, _ = request("POST", "/api/preview", "application/json", "", "", "", []byte(`{"formula":"x","formula":"y","inputs":"{}","execute":true}`))
	if code != 400 {
		t.Fatal(code)
	}
	code, _, _ = request("POST", "/api/preview", "application/json", "", "", "", []byte(`{"formula":"x","inputs":"{}","execute":true,"checkpoint":{}}`))
	if code != 400 {
		t.Fatal(code)
	}
	file, inputs := string(bfile("flow.loom")), string(bfile("input"))
	inspected := run(file, "", false, 200)
	if inspected["outputs"] != nil || len(inspected["graph"].(al.Inputs)["steps"].([]any)) != 6 {
		t.Fatal(inspected)
	}
	if _, extra := inspected["contract_json"]; extra {
		t.Fatal("contract appeared without opt-in")
	}
	overflow := `{"schema":1,"name":"never-run","inputs":{},"steps":[{"id":"add","use":"integer.add@1.0.0","with":{"left":{"value":9223372036854775807},"right":{"value":1}}}],"outputs":{"result":{"ref":"steps.add"}}}`
	req, _ := json.Marshal(al.Inputs{"formula": overflow, "inputs": "", "execute": false, "contract": true})
	code, _, body = request("POST", "/api/preview", "application/json", "", base, "same-origin", req)
	if code != 200 {
		t.Fatalf("contract inspect ran or rejected: %d: %s", code, body)
	}
	var wire struct {
		Hash    string          `json:"hash"`
		Raw     string          `json:"contract_json"`
		Outputs json.RawMessage `json:"outputs"`
	}
	if e := json.Unmarshal(body, &wire); e != nil || wire.Outputs != nil || wire.Raw == "" {
		t.Fatal(wire, e)
	}
	compiled, err := (al.Compiler{Atoms: r.Snapshot()}).CompileJSON([]byte(overflow))
	if err != nil {
		t.Fatal(err)
	}
	expectedContract, _ := json.Marshal(compiled.Contract())
	if wire.Hash != compiled.Hash() || !jsonEq([]byte(wire.Raw), expectedContract) ||
		!strings.Contains(wire.Raw, "9223372036854775807") || !strings.Contains(wire.Raw, "-9223372036854775808") {
		t.Fatal(wire)
	}
	for _, flags := range []al.Inputs{
		{"inputs": "{}", "execute": false, "contract": true},
		{"inputs": "{}", "execute": true, "contract": true},
		{"inputs": "", "execute": false, "contract": false},
	} {
		flags["formula"] = overflow
		req, _ := json.Marshal(flags)
		code, _, _ := request("POST", "/api/preview", "application/json", "", base, "same-origin", req)
		if code != 400 {
			t.Fatal(flags, code)
		}
	}
	housePath := "../examples/house-polygon-registry/"
	houseFormula, err := os.ReadFile(housePath + "flow.loom.json")
	if err != nil {
		t.Fatal(err)
	}
	houseSchema, err := os.ReadFile(housePath + "normalized-input.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, specimen := range []struct {
		source, expected string
	}{
		{string(houseFormula), string(houseSchema)},
		{"\n " + string(houseFormula), string(houseSchema)},
		{strings.Replace(string(houseFormula), "house_polygon_registry", "unreviewed-house", 1), ""},
		{strings.Replace(string(houseFormula), "steps.combined", "steps.cian_report", 1), ""},
	} {
		req, _ := json.Marshal(al.Inputs{"formula": specimen.source, "inputs": "", "execute": false, "contract": true})
		code, _, body := request("POST", "/api/preview", "application/json", "", base, "same-origin", req)
		var reply struct {
			Authored string          `json:"authored_input_schema_json"`
			Outputs  json.RawMessage `json:"outputs"`
		}
		if err := json.Unmarshal(body, &reply); code != 200 || err != nil || reply.Outputs != nil || reply.Authored != specimen.expected {
			t.Fatalf("authored schema binding: status=%d bytes=%d want=%d err=%v", code, len(reply.Authored), len(specimen.expected), err)
		}
	}
	houseInput := `{"previous":{},"polygon":[{"lon_e6":0,"lat_e6":0},{"lon_e6":5,"lat_e6":0},{"lon_e6":0,"lat_e6":5}],"avito":{"availability":"not_obtained","reason":"access_unconfirmed","candidates":[]},"cian":{"availability":"not_obtained","reason":"captcha","candidates":[{"title":"Local fixture","listing_ref":"fixture:candidate","price_minor":100}]}}`
	houseOutput := run(string(houseFormula), houseInput, true, 200)
	report, _ := json.Marshal(houseOutput["house_run_summary"])
	if !jsonEq(report, []byte(`{"sources":{"avito":"not_obtained","cian":"not_obtained"},"observed_sources":0,"listing_count":0,"event_count":0,"unverified_candidates":1}`)) {
		t.Fatal(string(report))
	}
	req, _ = json.Marshal(al.Inputs{"formula": string(houseFormula), "inputs": houseInput, "execute": true})
	code, _, body = request("POST", "/api/preview-stream", "application/json", "", base, "same-origin", req)
	lines := bytes.Split(bytes.TrimSpace(body), []byte{10})
	var terminal struct {
		Type   string `json:"type"`
		Result struct {
			Summary json.RawMessage `json:"house_run_summary"`
		} `json:"result"`
	}
	if e := json.Unmarshal(lines[len(lines)-1], &terminal); code != 200 || e != nil || terminal.Type != "result" ||
		!jsonEq(terminal.Result.Summary, report) {
		t.Fatal(code, e, string(body))
	}
	supplied, _ := al.Decode([]byte(houseInput))
	in := supplied.(al.Inputs)
	in["avito"] = al.Inputs{"captured_at": int64(1), "rows": []any{}}
	raw, _ := json.Marshal(in)
	given := run(string(houseFormula), string(raw), true, 200)["house_run_summary"].(al.Inputs)
	if given["observed_sources"] != int64(1) || given["sources"].(al.Inputs)["avito"] != "provided" ||
		given["event_count"] != int64(0) {
		t.Fatal(given)
	}
	preview := run(inspected["canonical"].(string), inputs, true, 200)
	if preview["hash"] != inspected["hash"] || !jsonEq([]byte(preview["outputs"].(string)), bfile("expected")) {
		t.Fatal(preview)
	}
	bundleSource := `loom bundle 1;
entry {
loom 1;
formula inventory;
input n: int64;
let verified = local.echo@1.0.0(n = $inputs.n);
output result = $steps.verified;
}
def local.echo@1.0.0 {
loom 1;
formula echo;
input n: int64;
output accepted = $inputs.n;
}`
	bundleInspection := run(bundleSource, "", false, 200)
	export, exportOK := bundleInspection["portable"].(string)
	if bundleInspection["bundle"] != true || !exportOK || !strings.Contains(export, "definitions") {
		t.Fatal("bundle export unavailable", bundleInspection)
	}
	nInput := `{"n":-9223372036854775808}`
	exported := run(export, nInput, true, 200)
	original := run(bundleSource, nInput, true, 200)
	if exported["hash"] != bundleInspection["hash"] || exported["outputs"] != original["outputs"] ||
		!jsonEq([]byte(exported["outputs"].(string)), []byte(`{"result":{"accepted":-9223372036854775808}}`)) {
		t.Fatal("portable Studio document changed behavior", exported, original)
	}
	large := run(strings.Repeat(" ", 256<<10+1), "", false, 413)
	if large["error"].(al.Inputs)["code"] != "limit" {
		t.Fatal(large)
	}
	bad := run(file, `{"rows":"private-value"}`, true, 422)
	if bad["error"].(al.Inputs)["code"] != "invalid_input" {
		t.Fatal(bad)
	}
	encoded, _ := json.Marshal(bad)
	if bytes.Contains(encoded, []byte("private-value")) {
		t.Fatal(bad)
	}
	run(`{"schema":1,"schema":1}`, "", false, 422)
	integer := run(`{"schema":1,"name":"identity","inputs":{"n":"int64"},"steps":[],"outputs":{"n":{"ref":"inputs.n"}}}`,
		`{"n":9007199254740993}`, true, 200)
	if !strings.Contains(integer["outputs"].(string), "9007199254740993") {
		t.Fatal(integer)
	}
	provenance := run(`{"schema":1,"name":"trace","inputs":{"visible":"string","ordered":"string"},"steps":[{"id":"first","use":"text.trim@1.0.0","with":{"text":{"ref":"inputs.ordered"}}},{"id":"second","use":"text.trim@1.0.0","with":{"text":{"ref":"inputs.visible"}},"depends_on":["first"]}],"outputs":{"literal":{"value":{"ref":"steps.first"}},"direct":{"ref":"inputs.visible"},"derived":{"ref":"steps.second"}}}`, "", false, 200)["graph"].(al.Inputs)
	expected := `{"direct":"inputs.visible","derived":"steps.second","literal":""}`
	refs, _ := json.Marshal(provenance["output_refs"])
	if !jsonEq(refs, []byte(expected)) {
		t.Fatal(provenance)
	}
	steps := provenance["steps"].([]any)
	if len(steps) != 2 || !reflect.DeepEqual(steps[0].(al.Inputs)["direct_inputs"], []any{"ordered"}) ||
		!reflect.DeepEqual(steps[1].(al.Inputs)["direct_inputs"], []any{"visible"}) ||
		!reflect.DeepEqual(steps[1].(al.Inputs)["dependencies"], []any{"first"}) {
		t.Fatal(steps)
	}
	tableDoc, err := os.ReadFile("testdata/record-preview.json")
	if err != nil {
		t.Fatal(err)
	}
	recordInspect := run(string(tableDoc), "", false, 200)
	if recordInspect["record_tables"] != nil {
		t.Fatal("Inspect returned preview-only values")
	}
	recordPreview := run(string(tableDoc), "{}", true, 200)
	tables, ok := recordPreview["record_tables"].([]any)
	if !ok || len(tables) != 1 {
		t.Fatal(recordPreview)
	}
	table := tables[0].(al.Inputs)
	if table["output"] != "ledger" ||
		!reflect.DeepEqual(table["columns"], []any{"count", "note", "ready", "record"}) ||
		!reflect.DeepEqual(table["rows"], []any{
			[]any{"9223372036854775807", "null", "true", "<em>North</em> «Склад»"},
			[]any{"-9223372036854775808", "ok", "false", "South & Dock"},
		}) ||
		!strings.Contains(recordPreview["outputs"].(string), `"count": 9223372036854775807`) {
		t.Fatal(recordPreview)
	}
	timelineDoc, err := os.ReadFile("testdata/interval-preview.json")
	if err != nil {
		t.Fatal(err)
	}
	timelinePreview := run(string(timelineDoc), "{}", true, 200)
	timelineTables := timelinePreview["record_tables"].([]any)
	if len(timelineTables) != 4 {
		t.Fatal(timelineTables)
	}
	for _, value := range timelineTables {
		table := value.(al.Inputs)
		name := table["output"].(string)
		if has := table["timeline"] == true; has != (name == "edges" || name == "full") {
			t.Fatal(table)
		}
	}
	controlDoc, err := os.ReadFile("testdata/control-targets.json")
	if err != nil {
		t.Fatal(err)
	}
	controlInspect := run(string(controlDoc), "", false, 200)
	controlGraph := controlInspect["graph"].(al.Inputs)
	targets, err := json.Marshal(controlGraph["control_targets"])
	if err != nil || !jsonEq(targets, []byte(`{
		"numbers":[{"role":"main","operation":"integer.add@1.0.0"},{"role":"product","operation":"integer.multiply@1.0.0"}],
		"shape":[{"role":"main","operation":"text.trim@1.0.0"},{"role":"else","operation":"text.collapse_space@1.0.0"}]
	}`)) {
		t.Fatal(controlGraph, err)
	}
	for _, choice := range []struct {
		value bool
		want  string
	}{{true, "a   b"}, {false, "a b"}} {
		sample, _ := json.Marshal(al.Inputs{"text": " a   b ", "choose": choice.value, "left": 7, "right": 6})
		result := run(string(controlDoc), string(sample), true, 200)
		want, _ := json.Marshal(al.Inputs{"text": choice.want, "numbers": al.Inputs{"main": 13, "product": 42}})
		if result["hash"] != controlInspect["hash"] || !jsonEq([]byte(result["outputs"].(string)), want) {
			t.Fatal(result)
		}
	}
	rejected := run(`{"schema":1,"name":"denied","inputs":{"value":"string"},"steps":[{"id":"r","use":"studio.read@1.0.0","with":{"value":{"ref":"inputs.value"}}}],"outputs":{"n":{"ref":"steps.r"}}}`,
		`{"value":"x"}`, true, 422)
	if rejected["error"].(al.Inputs)["code"] != "policy_denied" || calls.Load() != 0 {
		t.Fatal(rejected, calls.Load())
	}
}
