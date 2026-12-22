package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func studioMaterializationSHA(raw string) string {
	digest := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(digest[:])
}

func studioMaterializationRequest(formula, inputs, cases, plan string) al.Inputs {
	return al.Inputs{"action": "lab_verify_case_materialization", "formula": formula,
		"inputs": inputs, "cases": cases, "expected_plan": plan,
		"expected_inputs": studioMaterializationSHA(inputs), "expected_cases": studioMaterializationSHA(cases)}
}

func studioMaterializationPost(t *testing.T, wb *local, ctx context.Context, method, path, site string, origins []string, raw []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", site)
	for _, origin := range origins {
		req.Header.Add("Origin", origin)
	}
	w := httptest.NewRecorder()
	wb.ServeHTTP(w, req)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("materialization responses must not be cached")
	}
	return w
}

func studioMaterializationJSON(t *testing.T, m al.Inputs) []byte {
	t.Helper()
	raw, e := json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}

func studioMaterializationDenied(t *testing.T, w *httptest.ResponseRecorder, status int, code al.Code) {
	t.Helper()
	want := fmt.Sprintf("{\"error\":{\"code\":%q}}\n", code)
	if w.Code != status || w.Body.String() != want {
		t.Fatalf("wanted redacted %d %s, got %d %s", status, want, w.Code, w.Body.String())
	}
}

func TestStudioLabCaseMaterializationHTTP(t *testing.T) {
	const fixture = "../examples/case-materialization/"
	files := make([]string, 3)
	for i, name := range []string{"materialize.loom", "equipment.json", "expected-cases.json"} {
		raw, e := os.ReadFile(fixture + name)
		if e != nil {
			t.Fatal(e)
		}
		files[i] = string(raw)
	}
	atoms := std.Registry().Snapshot()
	p, e := textdsl.CompileWorkflowDocument([]byte(files[0]), al.Compiler{Atoms: atoms})
	if e != nil {
		t.Fatal(e)
	}
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(ctx context.Context, body al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, body))
	}
	body := studioMaterializationRequest(files[0], files[1], files[2], p.Hash())
	want := `{"schema":1,"status":"reproduced","case_count":3}`
	if w := post(t.Context(), body); w.Code != http.StatusOK || w.Body.String() != want ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("not the count-only stock receipt: %d", w.Code)
	}
	portable, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	if w := post(t.Context(), studioMaterializationRequest(string(portable), files[1], files[2], p.Hash())); w.Code != http.StatusOK || w.Body.String() != want {
		t.Fatal("portable does not reproduce reviewed cases", w.Code)
	}
	// Outer CRLF is part of each exact file's pin, independent of JSON comparison.
	crlf := strings.ReplaceAll(files[1], "\n", "\r\n")
	if w := post(t.Context(), studioMaterializationRequest(files[0], crlf, files[2], p.Hash())); w.Code != http.StatusOK || w.Body.String() != want {
		t.Fatal("exact CRLF fixture did not produce the same semantics", w.Code)
	}
	for _, name := range []string{"expected_plan", "expected_inputs", "expected_cases"} {
		t.Run(name, func(t *testing.T) {
			q := studioMaterializationRequest(files[0], files[1], files[2], p.Hash())
			q[name] = strings.Repeat("0", 64)
			studioMaterializationDenied(t, post(t.Context(), q), 409, al.Conflict)
		})
	}
	for _, name := range []string{"formula", "inputs", "cases"} {
		t.Run(name+"_cap", func(t *testing.T) {
			q := studioMaterializationRequest(files[0], files[1], files[2], p.Hash())
			q[name] = strings.Repeat("x", maxStudioMaterializationFile+1)
			studioMaterializationDenied(t, post(t.Context(), q), 413, al.Limit)
		})
	}
	for _, extra := range []string{"path", "execute", "expected_source"} {
		q := studioMaterializationRequest(files[0], files[1], files[2], p.Hash())
		q[extra] = "no extra behavior"
		studioMaterializationDenied(t, post(t.Context(), q), 400, al.Invalid)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	studioMaterializationDenied(t, post(ctx, body), 422, al.Canceled)
	raw := studioMaterializationJSON(t, body)
	for _, origins := range [][]string{nil, {"http://127.0.0.1:7072"}, {origin[0], origin[0]}} {
		studioMaterializationDenied(t, studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origins, raw), 403, al.Denied)
	}
	for _, tc := range []struct {
		method, path, site string
		status             int
	}{
		{http.MethodGet, "/api/authoring", "same-origin", 405},
		{http.MethodPost, "/api/authoring", "cross-site", 403},
		{http.MethodPost, "/api/authoring?", "same-origin", 400},
		{http.MethodPost, "/api/authoring?x=1", "same-origin", 404},
		{http.MethodPost, "/api/%61uthoring", "same-origin", 404},
	} {
		if w := studioMaterializationPost(t, wb, t.Context(), tc.method, tc.path, tc.site, origin, raw); w.Code != tc.status {
			t.Fatalf("%s %s returned %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	// Shared body cap includes JSON escaping; each decoded field is ≤256 KiB.
	escaped := strings.Repeat("\n", maxStudioMaterializationFile)
	if w := post(t.Context(), studioMaterializationRequest(escaped, escaped, escaped, p.Hash())); w.Code != 413 {
		t.Fatal("escaped body cap was not enforced", w.Code)
	}
}

func TestStudioLabCaseMaterializationOneNativeRun(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Write} {
		name, caps := "fixture.cases", []string(nil)
		if effect == al.Write {
			name, caps = "fixture.write", []string{"fixture.write"}
		}
		if err := r.Register(al.Func{
			Descriptor: al.Spec{Name: name, Version: "1.0.0", Effect: effect, Capabilities: caps, Inputs: al.Ports{"amount": al.Int}, Output: al.Records},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls++
				if in["amount"] == int64(-1) {
					return nil, fmt.Errorf("PRIVATE_FAILURE_ID: %w", al.Reject(al.Invalid))
				}
				return []any{al.Inputs{"case_id": "known-private-case", "input": al.Inputs{"amount": in["amount"]}, "expected": al.Inputs{"good": true}}}, nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	atoms := r.Snapshot()
	const src = `loom 1; formula authored; input amount:int64; let rows=fixture.cases@1.0.0(amount=$inputs.amount); output cases=$steps.rows;`
	const inputs = `{"amount":9223372036854775807}`
	const cases = `[{"case_id":"known-private-case","input":{"amount":9223372036854775807},"expected":{"good":true}}]`
	compile := func(s string) string {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument([]byte(s), al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		return p.Hash()
	}
	pin := compile(src)
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(body al.Inputs, wantCalls int) *httptest.ResponseRecorder {
		t.Helper()
		before := calls
		w := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, body))
		if calls-before != wantCalls {
			t.Fatalf("wanted %d native calls, got %d", wantCalls, calls-before)
		}
		return w
	}
	if w := post(studioMaterializationRequest(src, inputs, cases, pin), 1); w.Code != 200 || w.Body.String() != `{"schema":1,"status":"reproduced","case_count":1}` {
		t.Fatal("wanted an exact one-call receipt without fixture details", w.Code)
	}
	different := strings.Replace(cases, "9223372036854775807", "9223372036854775806", 1)
	studioMaterializationDenied(t, post(studioMaterializationRequest(src, inputs, different, pin), 1), 409, al.Conflict)
	studioMaterializationDenied(t, post(studioMaterializationRequest(src, `{"amount":-1}`, cases, pin), 1), 422, al.Invalid)
	for _, key := range []string{"expected_plan", "expected_inputs", "expected_cases"} {
		q := studioMaterializationRequest(src, inputs, cases, pin)
		q[key] = strings.Repeat("0", 64)
		studioMaterializationDenied(t, post(q, 0), 409, al.Conflict)
	}
	for _, q := range []al.Inputs{
		studioMaterializationRequest(src, `{"amount":"not a number"}`, cases, pin),
		studioMaterializationRequest(src, inputs, `[{"case_id":"id","input":{},"expected":[]}]`, pin),
		studioMaterializationRequest(src, inputs, "["+strings.Trim(cases, "[]")+","+strings.Trim(cases, "[]")+"]", pin),
	} {
		studioMaterializationDenied(t, post(q, 0), 422, al.Invalid)
	}
	badLiteral := strings.Replace(src, "output cases=$steps.rows;", "output cases=42;", 1)
	studioMaterializationDenied(t, post(studioMaterializationRequest(badLiteral, inputs, cases, compile(badLiteral)), 0), 422, al.Invalid)
	badEffect := strings.Replace(src, "fixture.cases@", "fixture.write@", 1)
	studioMaterializationDenied(t, post(studioMaterializationRequest(badEffect, inputs, cases, pin), 0), 422, al.Denied)
	hiddenEffect := "loom bundle 1; def local.unused@1.0.0 {" + badEffect + "} entry {" + src + "}"
	studioMaterializationDenied(t, post(studioMaterializationRequest(hiddenEffect, inputs, cases, pin), 0), 422, al.Denied)
}
