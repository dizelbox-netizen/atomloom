package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestAppOpenAPIResponseObjectV4LockAndLegacyParity(t *testing.T) {
	const legacy = `{"schema":3,"name":"review","operations":{"fixture.report@1.0.0":{"schema":1,"name":"report","inputs":{"report":"object"},"steps":[],"outputs":{"result":{"ref":"inputs.report"}}},"fixture.rows@1.0.0":{"schema":1,"name":"rows","inputs":{"rows":"records"},"steps":[],"outputs":{"result":{"ref":"inputs.rows"}}}},"routes":[{"method":"POST","path":"/report","use":"fixture.report@1.0.0","format":"json","output":"result"},{"method":"POST","path":"/rows","use":"fixture.rows@1.0.0","format":"json","output":"result","response_records":{"max_items":2,"fields":{"tick":"int64"}}}]}`
	protected := strings.Replace(strings.Replace(legacy, `"schema":3`, `"schema":4`, 1), `"output":"result"}`, `"output":"result","response_object":{"fields":{"effective":{"kind":"int64","nullable":true},"rows":{"kind":"records","max_items":2,"fields":{"tick":"int64"}}}}}`, 1)
	drifted := strings.Replace(protected, `"nullable":true`, `"nullable":false`, 1)
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, data, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	call := func(want al.Code, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		status := execute(t.Context(), args, &out, &stderr)
		if want != "" {
			v, e := al.Decode(stderr.Bytes())
			if out.Len() != 0 || status != 1 || e != nil || v.(al.Inputs)["code"] != string(want) {
				t.Fatal(status, out.String(), stderr.String(), e)
			}
			return nil
		}
		if status != 0 || stderr.Len() != 0 {
			t.Fatal(status, stderr.String())
		}
		return out.Bytes()
	}
	old, new, drift := write("v3.json", []byte(legacy)), write("v4.json", []byte(protected)), write("drift.json", []byte(drifted))
	type locked struct{ app, lock, sha string }
	load := func(p, name string) locked {
		raw := call("", "app-lock", p)
		return locked{p, write(name+".lock.json", raw), appShadowSHA(raw)}
	}
	v3, v4, v4drift := load(old, "v3"), load(new, "v4"), load(drift, "drift")
	call(al.Conflict, "app-openapi", drift, "--lock", v4.lock, "--lock-sha256", v4.sha)
	api := func(l locked) al.Inputs {
		raw := call("", "app-openapi", l.app, "--lock", l.lock, "--lock-sha256", l.sha, "--operation-ids")
		v, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		doc := v.(al.Inputs)
		if doc["openapi"] != "3.1.0" {
			t.Fatal(doc["openapi"])
		}
		return doc["paths"].(al.Inputs)
	}
	a, b, c := api(v3), api(v4), api(v4drift)
	operation := func(doc al.Inputs, path string) al.Inputs { return doc[path].(al.Inputs)["post"].(al.Inputs) }
	oldRows, newRows := operation(a, "/rows"), operation(b, "/rows")
	oldJSON, _ := json.Marshal(oldRows)
	newJSON, _ := json.Marshal(newRows)
	if !bytes.Equal(oldJSON, newJSON) {
		t.Fatal(string(oldJSON), string(newJSON))
	}
	p3, p4, pDrift := operation(a, "/report"), operation(b, "/report"), operation(c, "/report")
	if p3["x-atomloom-plan-sha256"] != p4["x-atomloom-plan-sha256"] || p4["x-atomloom-plan-sha256"] != pDrift["x-atomloom-plan-sha256"] ||
		p3["operationId"] != p4["operationId"] || p4["operationId"] != pDrift["operationId"] {
		t.Fatal("guard must not change method identity or executable plan")
	}
	outSchema := func(op al.Inputs) al.Inputs {
		return op["responses"].(al.Inputs)["200"].(al.Inputs)["content"].(al.Inputs)["application/json"].(al.Inputs)["schema"].(al.Inputs)
	}
	closed, _ := json.Marshal(outSchema(p4))
	const expected = `{"additionalProperties":false,"properties":{"effective":{"format":"int64","maximum":9223372036854775807,"minimum":-9223372036854775808,"type":["integer","null"]},"rows":{"items":{"additionalProperties":false,"properties":{"tick":{"format":"int64","maximum":9223372036854775807,"minimum":-9223372036854775808,"type":"integer"}},"required":["tick"],"type":"object"},"maxItems":2,"type":"array"}},"required":["effective","rows"],"type":"object"}`
	if string(closed) != expected {
		t.Fatal(string(closed))
	}
	open, _ := json.Marshal(outSchema(p3))
	if string(open) != `{"type":"object"}` {
		t.Fatal(string(open))
	}
	noNull := outSchema(pDrift)["properties"].(al.Inputs)["effective"].(al.Inputs)
	if noNull["type"] != "integer" || noNull["format"] != "int64" {
		t.Fatal(noNull)
	}
	atoms := std.Registry().Snapshot()

	legacyV1 := strings.Replace(strings.Replace(legacy, `"schema":3`, `"schema":1`, 1), `,"response_records":{"max_items":2,"fields":{"tick":"int64"}}`, "", 1)
	legacyV2 := strings.Replace(strings.Replace(legacy, `"schema":3`, `"schema":2`, 1), `"response_records":{"max_items":2,"fields":{"tick":"int64"}}`, `"request_records":{"rows":{"max_items":2,"fields":{"tick":"int64"}}}`, 1)
	v1 := load(write("v1.json", []byte(legacyV1)), "v1")
	v2 := load(write("v2.json", []byte(legacyV2)), "v2")
	const expectedRows = `[{"tick":-9223372036854775808},{"tick":9223372036854775807}]`
	req := `{"rows":` + expectedRows + `}`
	planPin := newRows["x-atomloom-plan-sha256"].(string)
	for _, version := range []locked{v1, v2, v3, v4} {
		// All four manifests preserve exact legacy row bytes in direct CLI
		// invocation and the inherited HTTP route (even in a mixed v4 app).
		out, e := appInvokeCommand(t.Context(), atoms, []string{"app-invoke", version.app, "POST", "/rows",
			"--lock", version.lock, "--lock-sha256", version.sha, "--expect-plan", planPin}, strings.NewReader(req))
		raw, _ := json.Marshal(out)
		if e != nil || string(raw) != `{"result":`+expectedRows+`}` {
			t.Fatal(version.app, string(raw), e)
		}
		app, _, e := compileAppCommand(t.Context(), atoms, []string{"app-contract", version.app, "--lock", version.lock})
		if e != nil {
			t.Fatal(e)
		}
		request := httptest.NewRequest("POST", "/rows", strings.NewReader(req))
		request.Header.Set("Content-Type", "application/json")
		reply := httptest.NewRecorder()
		app.ServeHTTP(reply, request)
		if reply.Code != 200 || reply.Body.String() != expectedRows {
			t.Fatal(version.app, reply.Code, reply.Body.String())
		}
	}
	l, _, e := compileAppCommand(t.Context(), atoms, []string{"app-contract", new, "--lock", v4.lock})
	if e != nil {
		t.Fatal(e)
	}
	r, _, e := compileAppCommand(t.Context(), atoms, []string{"app-contract", drift, "--lock", v4drift.lock})
	if e != nil {
		t.Fatal(e)
	}
	change := compareAppContracts(l.Contract(), r.Contract(), v4.sha, v4drift.sha)
	if !change.StructuralChanged || change.SharedRoutePlanChanged || len(change.Routes) != 1 {
		t.Fatal(change)
	}
	found := false
	for _, row := range change.Routes {
		if row.Path == "/report" && len(row.Reasons) == 1 && row.Reasons[0] == "response_schema_changed" {
			found = true
		}
	}
	if !found {
		t.Fatal(change)
	}
}
