package apphost

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const responseObjectBase = `{"schema":1,"name":"snapshot","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"echo","inputs":{"doc":"object","rows":"records"},"steps":[],"outputs":{"result":{"ref":"inputs.doc"}}}},"routes":[{"method":"POST","path":"/report","use":"fixture.echo@1.0.0","format":"json","output":"result"}]}`
const responseObjectClause = `"response_object":{"fields":{"as_of":{"kind":"int64","nullable":false},"decision":{"kind":"string","nullable":false},"rank":{"kind":"int64","nullable":true},"trusted":{"kind":"bool","nullable":true},"rows":{"kind":"records","max_items":2,"fields":{"tag":"string","effective":"int64"}}}}`

func objectResponseManifest(base, clause string) string {
	return strings.Replace(strings.Replace(base, `"schema":1`, `"schema":4`, 1), `"output":"result"}`, `"output":"result",`+clause+`}`, 1)
}

func postObjectFixture(a *Application, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/report", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	return w
}

func TestResponseObjectClosedContractAndBothDeliveries(t *testing.T) {
	var atoms al.Registry
	old, err := Compile([]byte(responseObjectBase), atoms.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	raw := objectResponseManifest(responseObjectBase, responseObjectClause+`,"request_records":{"rows":{"max_items":1,"fields":{"note":"string"}}}`)
	a, err := Compile([]byte(raw), atoms.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	c := a.Contract().Routes[0]
	if c.PlanHash != old.Contract().Routes[0].PlanHash {
		t.Fatal("transport must not change plan hash")
	}
	b, _ := json.Marshal(c.OutputSchema)
	const schema = `{"additionalProperties":false,"properties":{"as_of":{"maximum":9223372036854775807,"minimum":-9223372036854775808,"type":"integer"},"decision":{"type":"string"},"rank":{"maximum":9223372036854775807,"minimum":-9223372036854775808,"type":["integer","null"]},"rows":{"items":{"additionalProperties":false,"properties":{"effective":{"maximum":9223372036854775807,"minimum":-9223372036854775808,"type":"integer"},"tag":{"type":"string"}},"required":["effective","tag"],"type":"object"},"maxItems":2,"type":"array"},"trusted":{"type":["boolean","null"]}},"required":["as_of","decision","rank","rows","trusted"],"type":"object"}`
	if string(b) != schema {
		t.Fatal(string(b))
	}
	c.OutputSchema["properties"].(al.Inputs)["rank"].(al.Inputs)["type"].([]string)[0] = "number"
	newSchema, _ := json.Marshal(a.Contract().Routes[0].OutputSchema)
	if string(newSchema) != schema {
		t.Fatal("caller changed generated contract state", string(newSchema))
	}
	if _, err = a.PortablePOSTRoute(t.Context(), "/report", c.PlanHash); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	withoutRequestGuard, err := Compile([]byte(objectResponseManifest(responseObjectBase, responseObjectClause)), atoms.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = withoutRequestGuard.PortablePOSTRoute(t.Context(), "/report", c.PlanHash); !al.Is(err, al.Denied) {
		t.Fatal("response object guard alone must prevent transport removal", err)
	}
	const wide = `{"as_of":9223372036854775807,"decision":"known","rank":-9223372036854775808,"rows":[{"effective":-9223372036854775808,"tag":"earliest"},{"effective":9223372036854775807,"tag":"latest"}],"trusted":true}`
	const unknown = `{"as_of":0,"decision":"unknown","rank":null,"rows":[],"trusted":null}`
	for _, tc := range []struct {
		name, report string
		ok           bool
	}{
		{"signed", wide, true},
		{"unknown", unknown, true},
		{"root-extra", strings.TrimSuffix(unknown, "}") + `,"extra":"private-root"}`, false},
		{"root-missing-null-field", strings.Replace(unknown, `"rank":null,`, "", 1), false},
		{"root-same-count-missing-key", strings.Replace(unknown, `"rank":null`, `"private-extra-key":null`, 1), false},
		{"root-null-unapproved", strings.Replace(unknown, `"decision":"unknown"`, `"decision":null`, 1), false},
		{"root-wrong-scalar", strings.Replace(unknown, `"trusted":null`, `"trusted":"private-bool"`, 1), false},
		{"array-null", strings.Replace(unknown, `"rows":[]`, `"rows":null`, 1), false},
		{"row-null", strings.Replace(unknown, `"rows":[]`, `"rows":[null]`, 1), false},
		{"rows-over-count", strings.Replace(unknown, `"rows":[]`, `"rows":[{"effective":0,"tag":"a"},{"effective":1,"tag":"b"},{"effective":2,"tag":"private-too-many"}]`, 1), false},
		{"row-field-extra", strings.Replace(unknown, `"rows":[]`, `"rows":[{"effective":0,"tag":"a","extra":"private-nested"}]`, 1), false},
		{"row-field-missing", strings.Replace(unknown, `"rows":[]`, `"rows":[{"tag":"private-missing"}]`, 1), false},
		{"row-field-null", strings.Replace(unknown, `"rows":[]`, `"rows":[{"effective":null,"tag":"private-kind"}]`, 1), false},
		{"row-field-mistyped", strings.Replace(unknown, `"rows":[]`, `"rows":[{"effective":"0","tag":"private-int"}]`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"doc":` + tc.report + `,"rows":[]}`
			got, err := al.Decode([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			if err = a.CheckPOSTRequest(t.Context(), "/report", c.PlanHash, got.(al.Inputs)); err != nil {
				t.Fatal("compile-only preflight incorrectly runs response guard", err)
			}
			result, err := a.InvokeRoute(t.Context(), "POST", "/report", c.PlanHash, got.(al.Inputs))
			http := postObjectFixture(a, input)
			if tc.ok {
				p, e := json.Marshal(result["result"])
				if err != nil || e != nil || string(p) != tc.report || http.Code != 200 || http.Body.String() != tc.report {
					t.Fatal(result, err, e, http.Code, http.Body.String())
				}
			} else if result != nil || !al.Is(err, al.Failed) || http.Code != 500 || http.Body.String() != `{"error":"failed"}`+"\n" {
				t.Fatal(result, err, http.Code, http.Body.String())
			}
		})
	}
	withBadRequest := `{"doc":` + unknown + `,"rows":[{"note":"test","extra":"private-ingress"}]}`
	w := postObjectFixture(a, withBadRequest)
	if w.Code != 422 || w.Body.String() != `{"error":"invalid_input"}`+"\n" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestResponseObjectManifestRequiresExplicitBoundedOptIn(t *testing.T) {
	var atoms al.Registry
	good := objectResponseManifest(responseObjectBase, responseObjectClause)
	for _, bad := range []string{
		strings.Replace(good, `"schema":4`, `"schema":1`, 1),
		strings.Replace(good, `"schema":4`, `"schema":2`, 1),
		strings.Replace(good, `"schema":4`, `"schema":3`, 1),
		strings.Replace(responseObjectBase, `"schema":1`, `"schema":4`, 1),
		strings.Replace(good, `"method":"POST"`, `"method":"GET"`, 1),
		strings.Replace(good, `"format":"json"`, `"format":"text"`, 1),
		strings.Replace(good, `"ref":"inputs.doc"`, `"ref":"inputs.rows"`, 1),
		objectResponseManifest(responseObjectBase, responseObjectClause+`,"response_records":{"max_items":2,"fields":{"n":"int64"}}`),
		objectResponseManifest(responseObjectBase, `"response_object":null`),
		objectResponseManifest(responseObjectBase, `"response_object":{"fields":{}}`),
		strings.Replace(good, `"nullable":false`, `"nullable":0`, 1),
		strings.Replace(good, `,"nullable":false`, "", 1),
		strings.Replace(good, `"kind":"int64"`, `"kind":"object"`, 1),
		strings.Replace(good, `"max_items":2`, `"max_items":0`, 1),
		strings.Replace(good, `"max_items":2`, `"max_items":257`, 1),
		strings.Replace(good, `"kind":"records"`, `"kind":"records","nullable":true`, 1),
		strings.Replace(good, `"effective":"int64"`, `"effective":{"kind":"int64","nullable":true}`, 1),
		strings.Replace(good, `"as_of":{"kind"`, `"as_of":{},"as_of":{"kind"`, 1),
		strings.Replace(good, `"trusted":{"kind"`, `"two words":{"kind"`, 1),
	} {
		if a, e := Compile([]byte(bad), atoms.Snapshot()); a != nil || !al.Is(e, al.Invalid) {
			t.Fatal(a, e, bad)
		}
	}
	for _, field := range []struct {
		n    int
		spec string
	}{{17, `{"kind":"bool","nullable":false}`}, {5, `{"kind":"records","max_items":2,"fields":{"n":"int64"}}`}} {
		names := al.Inputs{}
		for i := 0; i < field.n; i++ {
			names[string(rune('a'+i))] = json.RawMessage(field.spec)
		}
		raw, _ := json.Marshal(al.Inputs{"fields": names})
		bad := objectResponseManifest(responseObjectBase, `"response_object":`+string(raw))
		if a, e := Compile([]byte(bad), atoms.Snapshot()); a != nil || !al.Is(e, al.Invalid) {
			t.Fatal(a, e, bad)
		}
	}
	// A malformed shape is rejected before expanding the formula, even if
	// that formula would fail compile at an unknown operation.
	broken := strings.Replace(good, `"steps":[]`, `"steps":[{"id":"missing","use":"fixture.not_installed@1.0.0","with":{}}]`, 1)
	if a, e := Compile([]byte(strings.Replace(broken, `"nullable":true`, `"nullable":"no"`, 1)), atoms.Snapshot()); a != nil || !al.Is(e, al.Invalid) || strings.Contains(e.Error(), "fixture.not_installed") {
		t.Fatal(a, e)
	}
}

func TestResponseObjectDoesNotRelaxGlobalResponseBudget(t *testing.T) {
	var atoms al.Registry
	var calls atomic.Int64
	if err := atoms.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.large_object", Version: "1.0.0", Inputs: al.Ports{"large": al.Bool}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			s := "ok"
			if in["large"] == true {
				s = strings.Repeat("s", maxResponse) + "private-large"
			}
			return al.Inputs{"tag": s}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	const base = `{"schema":1,"name":"snapshot","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"echo","inputs":{"large":"bool"},"steps":[{"id":"checked","use":"fixture.large_object@1.0.0","with":{"large":{"ref":"inputs.large"}}}],"outputs":{"result":{"ref":"steps.checked"}}}},"routes":[{"method":"POST","path":"/report","use":"fixture.echo@1.0.0","format":"json","output":"result"}]}`
	for _, raw := range []string{base, objectResponseManifest(base, `"response_object":{"fields":{"tag":{"kind":"string","nullable":false}}}`)} {
		a, e := Compile([]byte(raw), atoms.Snapshot())
		if e != nil {
			t.Fatal(e)
		}
		w := postObjectFixture(a, `{"large":false}`)
		if w.Code != 200 || w.Body.String() != `{"tag":"ok"}` {
			t.Fatal(w.Code, w.Body.String())
		}
		w = postObjectFixture(a, `{"large":true}`)
		if w.Code != 500 || w.Body.String() != `{"error":"response_limit"}`+"\n" {
			t.Fatal(w.Code, w.Body.String())
		}
		result, err := a.InvokeRoute(t.Context(), "POST", "/report", a.Contract().Routes[0].PlanHash, al.Inputs{"large": true})
		if result != nil || !al.Is(err, al.Limit) {
			t.Fatal(result, err)
		}
	}
	if calls.Load() != 6 {
		t.Fatal(calls.Load())
	}
}

func TestResponseObjectRejectsLastRowOfValidNativeObject(t *testing.T) {
	var atoms al.Registry
	var calls atomic.Int64
	err := atoms.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.object_rows", Version: "1.0.0", Inputs: al.Ports{"bad_last": al.Bool}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			var last any = int64(99)
			if in["bad_last"] == true {
				last = "private-last-row-value"
			}
			// Both results are valid native objects with ordinary JSON fields.
			return al.Inputs{"rows": []any{al.Inputs{"n": int64(3)}, al.Inputs{"n": int64(4)}, al.Inputs{"n": last}}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const baseline = `{"schema":1,"name":"receipt","operations":{"fixture.route@1.0.0":{"schema":1,"name":"route","inputs":{"bad_last":"bool"},"steps":[{"id":"out","use":"fixture.object_rows@1.0.0","with":{"bad_last":{"ref":"inputs.bad_last"}}}],"outputs":{"result":{"ref":"steps.out"}}}},"routes":[{"method":"POST","path":"/report","use":"fixture.route@1.0.0","format":"json","output":"result"}]}`
	plain, e := Compile([]byte(baseline), atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	unguarded := postObjectFixture(plain, `{"bad_last":true}`)
	if unguarded.Code != 200 || !strings.Contains(unguarded.Body.String(), "private-last-row-value") || calls.Load() != 1 {
		t.Fatal("fixture output is not a valid native object", unguarded.Code, unguarded.Body.String())
	}
	raw := objectResponseManifest(baseline, `"response_object":{"fields":{"rows":{"kind":"records","max_items":3,"fields":{"n":"int64"}}}}`)
	a, e := Compile([]byte(raw), atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	yes := postObjectFixture(a, `{"bad_last":false}`)
	if yes.Code != 200 || yes.Body.String() != `{"rows":[{"n":3},{"n":4},{"n":99}]}` || calls.Load() != 2 {
		t.Fatal(yes.Code, yes.Body.String(), calls.Load())
	}
	bad := postObjectFixture(a, `{"bad_last":true}`)
	if bad.Code != 500 || bad.Body.String() != `{"error":"failed"}`+"\n" || calls.Load() != 3 {
		t.Fatal(bad.Code, bad.Body.String(), calls.Load())
	}
	out, e := a.InvokeRoute(t.Context(), "POST", "/report", a.Contract().Routes[0].PlanHash, al.Inputs{"bad_last": true})
	if out != nil || !al.Is(e, al.Failed) || calls.Load() != 4 {
		t.Fatal(out, e, calls.Load())
	}
}

func TestResponseObjectRecordsAtMaximumProfileBoundary(t *testing.T) {
	var atoms al.Registry
	raw := strings.Replace(responseObjectClause, `"max_items":2`, `"max_items":256`, 1)
	a, err := Compile([]byte(objectResponseManifest(responseObjectBase, raw)), atoms.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	const row = `{"effective":9,"tag":"safe"}`
	head := `{"as_of":9,"decision":"known","rank":9,"rows":[`
	tail := `],"trusted":true}`
	for _, n := range []int{responseObjectMaxItems, responseObjectMaxItems + 1} {
		value := head + strings.TrimSuffix(strings.Repeat(row+",", n), ",") + tail
		body := `{"doc":` + value + `,"rows":[]}`
		decoded, err := al.Decode([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		out, err := a.InvokeRoute(t.Context(), "POST", "/report", a.Contract().Routes[0].PlanHash, decoded.(al.Inputs))
		w := postObjectFixture(a, body)
		if n == responseObjectMaxItems {
			encoded, encodeErr := json.Marshal(out["result"])
			if err != nil || encodeErr != nil || string(encoded) != value || w.Code != 200 || w.Body.String() != value {
				t.Fatal(err, encodeErr, w.Code)
			}
		} else if out != nil || !al.Is(err, al.Failed) || w.Code != 500 || w.Body.String() != `{"error":"failed"}`+"\n" {
			t.Fatal(err, w.Code, w.Body.String())
		}
	}
}
