package studio

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioPrepareDefinitionImport(t *testing.T) {
	const target = "loom bundle 1;\n" +
		"def local.copy@1.0.0 { loom 1; formula previous; input n:int64; output value=$inputs.n; }\n" +
		"entry { loom 1; formula example; input n:int64; let copied=local.copy@1.0.0(n=$inputs.n); output x=$steps.copied; }\n"
	const source = "loom 1; formula new_definition; input n:int64; let same=fixture.identity@1.0.0(n=$inputs.n); output value=$steps.same;\n"
	var reg al.Registry
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "fixture.identity", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture"}},
	} {
		if err := reg.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["n"], nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	entry, _, err := wb.compilePreviewDocument(target)
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	const key = "local.copy@2.0.0"
	req := al.Inputs{"action": "prepare_definition_import", "bundle": target, "definition": source,
		"expected_bundle": studioOutputDraftPin(target), "expected_entry": entry.Hash(),
		"expected_source": studioOutputDraftPin(source), "expected_definition": child.Hash(), "operation": key}
	origin := []string{"http://127.0.0.1:7071"}
	good := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, req)
	var got textdsl.DefinitionImport
	if good.Code != 200 || json.Unmarshal(good.Body.Bytes(), &got) != nil || calls != 0 ||
		got.Formula != target+"\ndef "+key+" {\n"+source+"\n}\n" ||
		got.DefinitionPlan != child.Hash() || got.EntryPlan != entry.Hash() {
		t.Fatalf("unexpected compile-only preparation: status=%d callbacks=%d", good.Code, calls)
	}
	bad := func(m al.Inputs, o []string, status int, code al.Code) {
		t.Helper()
		w := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", o, m)
		studioOutputDraftRefused(t, w, status, code)
		if calls != 0 {
			t.Fatal("unexpected dispatch")
		}
	}
	bad(req, nil, 403, al.Denied)
	bad(req, []string{origin[0], origin[0]}, 403, al.Denied)
	for _, name := range []string{"expected_bundle", "expected_entry", "expected_source", "expected_definition"} {
		m := maps.Clone(req)
		m[name] = strings.Repeat("0", 64)
		bad(m, origin, 422, al.Conflict)
	}
	for _, name := range []string{"local.copy@1.0.0", "fixture.identity@1.0.0"} {
		m := maps.Clone(req)
		m["operation"] = name
		bad(m, origin, 422, al.Conflict)
	}
	m := maps.Clone(req)
	m["operation"] = "local.copy@02.0.0"
	bad(m, origin, 400, al.Invalid)
	m = maps.Clone(req)
	m["inputs"] = ""
	bad(m, origin, 400, al.Invalid)
	for _, tc := range []struct {
		source string
		code   al.Code
	}{
		{target, al.Denied},
		{strings.Replace(source, "fixture.identity", "fixture.read", 1), al.Denied},
		{strings.ReplaceAll(source, "\n", "\r\n"), al.Invalid},
	} {
		m = maps.Clone(req)
		m["definition"], m["expected_source"] = tc.source, studioOutputDraftPin(tc.source)
		bad(m, origin, 422, tc.code)
	}
}
