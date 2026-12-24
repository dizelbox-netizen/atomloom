package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Prepare one authentic synthetic capsule first. Only the explicitly invoked
// preparation runs its tiny pure atom; every later HTTP inspection and
// refusal must leave the spy unchanged. Keep fresh cases entirely in memory.
func TestInspectReferenceProcedure(t *testing.T) {
	var registry al.Registry
	calls := 0
	spec := al.Spec{Name: "fixture.studio_reference_procedure", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if e := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		return in["n"], nil
	}}); e != nil {
		t.Fatal(e)
	}
	atoms := registry.Snapshot()
	op := spec.Key()
	contract := lab.DraftContract{Description: "synthetic exact identity", Inputs: al.Ports{"n": al.Int}, Outputs: al.Ports{"n": al.Int}, Allow: []string{op}}
	scenario := func(id, family string, n int64) lab.Scenario {
		return lab.Scenario{Schema: 1, ID: id, Family: family, Input: al.Inputs{"n": n}, Expected: al.Inputs{"n": n}}
	}
	sources := []lab.Scenario{scenario("trace-a", "family-a", 1), scenario("trace-b", "family-b", 2), scenario("trace-c", "family-c", 3)}
	checks := []lab.Scenario{scenario("cal-a", "cal-family-a", 4)}
	traces := []lab.ReferenceTrace{}
	for _, x := range sources {
		traces = append(traces, lab.ReferenceTrace{ID: x.ID, Family: x.Family, Steps: []lab.ReferenceStep{{ID: "observation", Use: op, Bindings: map[string]string{"n": "inputs.n"}}}, Outputs: map[string]string{"n": "steps.observation"}})
	}
	reference, referencePin, e := lab.FreezeReferenceDraftWithSourceCases(t.Context(), atoms, contract, traces, sources, checks)
	if e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
	refValue, e := al.Decode(reference)
	if e != nil {
		t.Fatal(e)
	}
	planPin := refValue.(al.Inputs)["plan_sha256"].(string)
	frozen, e := lab.OpenReferenceDraft(atoms, reference, referencePin)
	if e != nil {
		t.Fatal(e)
	}
	fresh := []byte(`[{"case_id":"fresh-a","family":"fresh-family-a","input":{"n":-9223372036854775808},"expected":{"n":-9223372036854775808}},{"case_id":"fresh-b","family":"fresh-family-b","input":{"n":9223372036854775807},"expected":{"n":9223372036854775807}}]`)
	freshPin := studioExperimentDigest(fresh)
	raw, pin, e := frozen.PrepareProcedure(t.Context(), referencePin, planPin, "archive", "1.0.0", fresh, freshPin)
	if e != nil || calls != 3 {
		t.Fatal(e, calls)
	}
	if bytes.Contains(raw, fresh) || bytes.Contains(raw, []byte("-9223372036854775808")) || bytes.Contains(raw, []byte("9223372036854775807")) {
		t.Fatal("raw fresh evidence retained")
	}
	clear(fresh)
	fresh = nil
	// Also construct a genuine old reference without source-bound inputs.
	legacy, legacyPin, e := lab.FreezeReferenceDraft(t.Context(), atoms, contract, traces, checks)
	if e != nil || calls != 4 {
		t.Fatal(e, calls)
	}
	// Re-pin a capsule containing that legacy reference. Admission must
	// reject it even though its pin, plan and descriptors all match.
	legacyCapsule := bytes.Replace(raw, reference, legacy, 1)
	legacyCapsule = bytes.Replace(legacyCapsule, []byte(referencePin), []byte(legacyPin), 1)
	if bytes.Equal(legacyCapsule, raw) || !bytes.Contains(legacyCapsule, legacy) {
		t.Fatal("test did not substitute nested legacy artifact")
	}
	calls = 0
	admitted, e := lab.OpenReferenceProcedure(t.Context(), atoms, raw, pin, planPin)
	if e != nil {
		t.Fatal(e)
	}
	id, e := admitted.Identity()
	if e != nil {
		t.Fatal(e)
	}
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	body := al.Inputs{
		"action": "reference_procedure_inspect", "expected_procedure": pin, "expected_plan": planPin,
		"capsule_base64": base64.StdEncoding.EncodeToString(raw),
	}
	post := func(ctx context.Context, m al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, m))
	}
	want := al.Inputs{
		"schema": 1, "status": "pinned_reference_procedure", "id": "archive", "version": "1.0.0",
		"procedure_sha256": pin, "reference_sha256": referencePin, "plan_sha256": planPin,
		"catalog_sha256": id.CatalogSHA256, "fresh_sha256": freshPin, "fresh_cases": 2,
		"inputs": al.Ports{"n": al.Int}, "outputs": al.Ports{"n": al.Int},
		"document_sha256": studioExperimentDigest(id.Document), "document_base64": base64.StdEncoding.EncodeToString(id.Document),
	}
	for i := 0; i < 2; i++ {
		w := post(t.Context(), body)
		if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), studioMaterializationJSON(t, want)) || w.Header().Get("Content-Type") != "application/json" || calls != 0 {
			t.Fatalf("inspection %d: status %d, calls %d", i, w.Code, calls)
		}
		decoded, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		exact, e := base64.StdEncoding.Strict().DecodeString(decoded.(al.Inputs)["document_base64"].(string))
		if e != nil || !bytes.Equal(exact, id.Document) || studioExperimentDigest(exact) != decoded.(al.Inputs)["document_sha256"] {
			t.Fatal("canonical document bytes not preserved", e)
		}
	}
	expect := func(w *httptest.ResponseRecorder, status int, code al.Code) {
		t.Helper()
		studioMaterializationDenied(t, w, status, code)
		if calls != 0 {
			t.Fatal("inspection executed a handler", calls)
		}
	}
	zero := strings.Repeat("0", 64)
	for _, field := range []string{"expected_procedure", "expected_plan"} {
		t.Run("wrong "+field, func(t *testing.T) {
			m := maps.Clone(body)
			m[field] = zero
			expect(post(t.Context(), m), 409, al.Conflict)
		})
	}
	for _, field := range []string{"capsule_base64", "expected_procedure", "expected_plan"} {
		t.Run("missing "+field, func(t *testing.T) {
			m := maps.Clone(body)
			delete(m, field)
			expect(post(t.Context(), m), 400, al.Invalid)
			m[field] = int64(7)
			expect(post(t.Context(), m), 400, al.Invalid)
		})
	}
	for _, field := range []string{"path", "fresh", "sample", "execute", "store"} {
		m := maps.Clone(body)
		m[field] = "must-not-read"
		expect(post(t.Context(), m), 400, al.Invalid)
	}
	// Canonical pinned byte transport, not equality of a reserialized JSON value.
	encoded := body["capsule_base64"].(string)
	m := maps.Clone(body)
	m["capsule_base64"] = encoded[:4] + "\n" + encoded[4:]
	expect(post(t.Context(), m), 422, al.Invalid)
	m["capsule_base64"] = "AA" // not canonical padding
	expect(post(t.Context(), m), 422, al.Invalid)
	m["capsule_base64"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), lab.MaxReferenceProcedureBytes+1))
	expect(post(t.Context(), m), 413, al.Limit)
	mutate := func(data []byte, status int, code al.Code) {
		t.Helper()
		if bytes.Equal(data, raw) {
			t.Fatal("test mutation changed nothing")
		}
		m := maps.Clone(body)
		m["capsule_base64"] = base64.StdEncoding.EncodeToString(data)
		m["expected_procedure"] = studioExperimentDigest(data)
		expect(post(t.Context(), m), status, code)
	}
	mutate(append(bytes.Clone(raw), ' '), 422, al.Invalid)
	mutate(append(bytes.Clone(raw[:len(raw)-1]), []byte(`,"schema":1}`)...), 422, al.Invalid)
	mutate(append(bytes.Clone(raw[:len(raw)-1]), []byte(`,"path":"must-not-read"}`)...), 422, al.Invalid)
	mutate(bytes.Replace(raw, []byte(`"id":"archive"`), []byte(`"id":"\ud800"`), 1), 422, al.Invalid)
	mutate(append(bytes.Clone(raw[:len(raw)-1]), 0xff, '}'), 422, al.Invalid)
	mutate(bytes.Replace(raw, []byte(`"fresh_cases":2`), []byte(`"fresh_cases":1`), 1), 422, al.Invalid)
	mutate(bytes.Replace(raw, []byte(id.CatalogSHA256), []byte(zero), 1), 409, al.Conflict)
	mutate(legacyCapsule, 422, al.Denied)

	for _, o := range [][]string{nil, {"https://example.invalid"}, {origin[0], origin[0]}} {
		expect(studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", o, studioMaterializationJSON(t, body)), 403, al.Denied)
	}
	// ServeHTTP rejects query-bearing paths before dispatch, using its stock 404.
	query := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring?x=1", "same-origin", origin, studioMaterializationJSON(t, body))
	if query.Code != http.StatusNotFound || query.Body.String() != "404 page not found\n" || calls != 0 {
		t.Fatal("outer query guard", query.Code, calls)
	}
	// The handler's redundant direct origin/path guard must also refuse it
	// before opening the capsule, with its own stable redacted response.
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:7071/api/authoring?x=1", nil)
	request.Header.Add("Origin", origin[0])
	recorder := httptest.NewRecorder()
	wb.inspectReferenceProcedure(recorder, request, body)
	expect(recorder, http.StatusBadRequest, al.Invalid)
	// Duplicate outer names are rejected before dispatch by the shared strict
	// decoder. Its generic error envelope can include empty stage/node fields.
	outer := studioMaterializationJSON(t, body)
	outer = append(bytes.Clone(outer[:len(outer)-1]), []byte(`,"expected_plan":"would-be-duplicate"}`)...)
	outerReply := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, outer)
	outerValue, e := al.Decode(outerReply.Body.Bytes())
	if e != nil || outerReply.Code != 400 || outerValue.(al.Inputs)["error"].(al.Inputs)["code"] != string(al.Invalid) || calls != 0 {
		t.Fatal("outer duplicate name was not refused", outerReply.Code, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	expect(post(ctx, body), 422, al.Canceled)

	// Reopening against a changed live descriptor may not silently compile an
	// old plan or dispatch a replacement handler.
	var changed al.Registry
	spec.Output = al.String
	if e = changed.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) {
		t.Fatal("changed snapshot executed a handler")
		return nil, nil
	}}); e != nil {
		t.Fatal(e)
	}
	wb.snapshot = changed.Snapshot()
	expect(post(t.Context(), body), 409, al.Conflict)
}
