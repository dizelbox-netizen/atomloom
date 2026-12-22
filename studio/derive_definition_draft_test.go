package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioDeriveDefinitionDraft(t *testing.T) {
	var reg al.Registry
	var calls atomic.Int64
	apply := func(_ context.Context, in al.Inputs) (any, error) {
		calls.Add(1)
		return in["n"], nil
	}
	spec := al.Spec{Name: "fixture.keep", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := reg.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	spec.Name, spec.Effect, spec.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if err := reg.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	const source = `loom bundle 1;
def local.a@1.0.0 { loom 1; formula lower; let p=fixture.keep@1.0.0(n=-9223372036854775808); output n=$steps.p; }
def local.b@1.0.0 { loom 1; formula upper; let p=fixture.keep@1.0.0(n=9223372036854775807); output n=$steps.p; }
def local.chosen@1.0.0 { loom 1; formula chosen; input high:bool;
  if p when $inputs.high then local.b@1.0.0 else local.a@1.0.0(); output n=$steps.p; }
def local.unused@1.0.0 { loom 1; formula unused; output private="PRIVATE_MARKER"; }
entry { loom 1; formula root; input high:bool; let p=local.chosen@1.0.0(high=$inputs.high); output n=$steps.p; }
`
	const origin = "http://127.0.0.1:7071"
	const key = "local.chosen@1.0.0"
	post := func(path string, raw []byte, status int, origins ...string) al.Inputs {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, origin+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		for _, o := range origins {
			req.Header.Add("Origin", o)
		}
		rec := httptest.NewRecorder()
		wb.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), "PRIVATE_MARKER") {
			t.Fatalf("unexpected Studio status %d (want %d) or source leakage", rec.Code, status)
		}
		if status == http.StatusNotFound {
			return nil // Exact URL policies may refuse before the JSON handler.
		}
		value, err := al.Decode(rec.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		out, ok := value.(al.Inputs)
		if !ok {
			t.Fatal("not a response object")
		}
		return out
	}
	raw := func(m al.Inputs) []byte {
		t.Helper()
		body, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	path := "/api/authoring"
	meta := post(path, raw(al.Inputs{"action": "visual_describe", "formula": source, "section": key}), 200, origin)
	entry := post(path, raw(al.Inputs{"action": "visual_describe", "formula": source}), 200, origin)
	offer, ok := meta["definition_draft"].(al.Inputs)
	if !ok || len(offer) != 2 || offer["source_sha256"] != visualBundleIdentity(source) ||
		offer["entry_plan_sha256"] != entry["hash"] || entry["definition_draft"] != nil {
		t.Fatal("missing or incorrect named offer")
	}
	body := al.Inputs{"action": "derive_definition_draft", "formula": source, "operation": key,
		"expected_source": offer["source_sha256"], "expected_entry": entry["hash"], "expected_definition": meta["hash"]}
	draft := post(path, raw(body), 200, origin)
	text, ok := draft["formula"].(string)
	if !ok || len(draft) != 5 || draft["operation"] != key || draft["entry_plan_sha256"] != entry["hash"] ||
		draft["definition_plan_sha256"] != meta["hash"] || draft["source_sha256"] != offer["source_sha256"] ||
		!strings.Contains(text, "def local.a@1.0.0") || !strings.Contains(text, "def local.b@1.0.0") {
		t.Fatal("detachment did not return the exact reviewed helper draft")
	}
	for _, field := range []string{"expected_source", "expected_entry", "expected_definition"} {
		changed := maps.Clone(body)
		changed[field] = strings.Repeat("0", 64)
		failure := post(path, raw(changed), 422, origin)
		if !maps.Equal(failure["error"].(al.Inputs), al.Inputs{"code": "conflict"}) || len(failure) != 1 {
			t.Fatal("non-redacted stale refusal")
		}
	}
	refuse := maps.Clone(body)
	refuse["inputs"] = "PRIVATE_MARKER"
	post(path, raw(refuse), 400, origin)
	unsafe := maps.Clone(body)
	unsafeSource := strings.Replace(source, `output private="PRIVATE_MARKER";`, `let p=fixture.read@1.0.0(n=1); output private=$steps.p;`, 1)
	unsafe["formula"], unsafe["expected_source"] = unsafeSource, visualBundleIdentity(unsafeSource)
	post(path, raw(unsafe), 422, origin)
	post(path, raw(body), 403, "http://127.0.0.1:7072")
	post(path, raw(body), 403, origin, origin)
	post(path, raw(body), 403)
	post(path+"?", raw(body), 400, origin)
	post(path+"?x=1", raw(body), 404, origin)
	if calls.Load() != 0 {
		t.Fatal("inspection or detachment invoked a handler")
	}
}
