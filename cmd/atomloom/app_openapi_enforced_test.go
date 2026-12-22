package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestAppOpenAPIEnforcedRecordsAndLocks(t *testing.T) {
	const v1 = `{"schema":1,"name":"rows","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"echo","inputs":{"rows":"records"},"steps":[],"outputs":{"result":{"ref":"inputs.rows"}}}},"routes":[{"method":"POST","path":"/rows","use":"fixture.echo@1.0.0","format":"json","output":"result"}]}`
	changed := strings.Replace(v1, `"schema":1`, `"schema":2`, 1)
	changed = strings.Replace(changed, `"output":"result"}`, `"output":"result","request_records":{"rows":{"max_items":2,"fields":{"n":"int64","good":"bool"}}}}`, 1)
	root := t.TempDir()
	write := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(root, name)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	old, newer := write("v1.json", []byte(v1)), write("v2.json", []byte(changed))
	call := func(code al.Code, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		status := execute(t.Context(), args, &out, &stderr)
		if code != "" {
			v, e := al.Decode(stderr.Bytes())
			if status != 1 || out.Len() != 0 || e != nil || v.(al.Inputs)["code"] != string(code) {
				t.Fatal(status, out.String(), stderr.String(), e)
			}
			return nil
		}
		if status != 0 || stderr.Len() != 0 {
			t.Fatal(status, stderr.String())
		}
		return out.Bytes()
	}
	lock1, lock2 := call("", "app-lock", old), call("", "app-lock", newer)
	l1, l2 := write("v1.lock.json", lock1), write("v2.lock.json", lock2)
	oldOpts := []string{"--lock", l1, "--lock-sha256", appShadowSHA(lock1)}
	newOpts := []string{"--lock", l2, "--lock-sha256", appShadowSHA(lock2)}
	toAPI := func(manifest string, opts []string, code al.Code) []byte {
		return call(code, append([]string{"app-openapi", manifest}, opts...)...)
	}
	toAPI(newer, oldOpts, al.Conflict)
	oldAPI, newAPI := toAPI(old, oldOpts, ""), toAPI(newer, newOpts, "")
	post := func(raw []byte) al.Inputs {
		d, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		return d.(al.Inputs)["paths"].(al.Inputs)["/rows"].(al.Inputs)["post"].(al.Inputs)
	}
	p1, p2 := post(oldAPI), post(newAPI)
	pin := p1["x-atomloom-plan-sha256"].(string)
	if p2["x-atomloom-plan-sha256"] != pin {
		t.Fatal("schema edit changed route plan")
	}
	rows := func(p al.Inputs) al.Inputs {
		return p["requestBody"].(al.Inputs)["content"].(al.Inputs)["application/json"].(al.Inputs)["schema"].(al.Inputs)["properties"].(al.Inputs)["rows"].(al.Inputs)
	}
	if len(rows(p1)) != 2 || rows(p2)["maxItems"] != int64(2) {
		t.Fatal(p1, p2)
	}
	fields := rows(p2)["items"].(al.Inputs)["properties"].(al.Inputs)
	n := fields["n"].(al.Inputs)
	if n["minimum"] != int64(-1<<63) || n["maximum"] != int64(1<<63-1) || n["format"] != "int64" || fields["good"].(al.Inputs)["type"] != "boolean" {
		t.Fatal(fields)
	}
	schema := []byte(`{"schema":1,"method":"POST","path":"/rows","plan_sha256":"` + pin + `","ports":{"rows":{"fields":{"n":"int64"}}}}`)
	side := write("sidecar.json", schema)
	flag := []string{"--reviewed-input-schema", side, appShadowSHA(schema)}
	toAPI(old, append(append([]string{}, oldOpts...), flag...), "")
	toAPI(newer, append(append([]string{}, newOpts...), flag...), al.Conflict)
	atoms := std.Registry().Snapshot()
	a, _, e := compileAppCommand(t.Context(), atoms, []string{"app-contract", old, "--lock", l1})
	if e != nil {
		t.Fatal(e)
	}
	b, _, e := compileAppCommand(t.Context(), atoms, []string{"app-contract", newer, "--lock", l2})
	if e != nil {
		t.Fatal(e)
	}
	change := compareAppContracts(a.Contract(), b.Contract(), appShadowSHA(lock1), appShadowSHA(lock2))
	if !change.StructuralChanged || change.SharedRoutePlanChanged || len(change.Routes) != 1 || len(change.Routes[0].Reasons) != 1 || change.Routes[0].Reasons[0] != "request_schema_changed" {
		t.Fatal(change)
	}
}
