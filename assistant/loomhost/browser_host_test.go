package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestBrowserHostRequiresExactDriverScopeAndGrant(t *testing.T) {
	f := newHostReadFixture(t, nil)
	doc := al.New("read_status", al.Ports{"target": al.String})
	page := doc.Add("page", "browser.open_page@1.0.0", al.Args{"url": al.Ref("inputs.target")})
	doc.Outputs["verified"] = doc.Add("checked", "browser.text_matches@1.0.0", al.Args{"url": page, "selector": al.Value("#status"), "text": al.Value("Ready")})
	bp := postJSON(t, f.s, "/v2", al.Inputs{"action": "browser_plan", "protocol": 2, "request_id": "plan", "document": doc, "input": al.Inputs{"input": f.scope["input"]}}, 200)["result"].(al.Inputs)
	hash := bp["plan"].(al.Inputs)["hash"]
	f.scope["hash"] = hash
	f.query["document"], f.query["action"], f.query["expect_plan"] = doc, "browser_check", hash
	grant := al.Inputs{"scope": f.scope, "actions": bp["actions"], "browser_scope": bp["scope_sha256"], "expires": f.grant["expires"]}
	writeHostFixture(t, f.grantFile, grant)
	f.reject(t, f.query) // no driver
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires Python 3")
	}
	script := filepath.Join(f.root, "offline.py")
	writeHostFixture(t, script, `import sys, json
for op in ("open", "matches"):
    line = json.loads(sys.stdin.readline())
    assert line["op"] == op
    print(json.dumps({"ok": True, "value": True}), flush=True)
`)
	f.s.httpHost.browser, err = webdata.LoadBrowserProgram(python, script)
	if err != nil {
		t.Fatal(err)
	}
	inspect := func() string {
		t.Helper()
		got := postJSON(t, f.s, "/v2", f.query, 200)["result"].(al.Inputs)
		if got["mode"] != "browser_check" || got["write"] != false || got["scope_sha256"] != bp["scope_sha256"] || len(got) != 7 {
			t.Fatal(got)
		}
		return got["revision"].(string)
	}
	rev := inspect()
	q := f.execute(rev)
	q["action"] = "browser_execute"
	for _, base := range []al.Inputs{q, f.query} {
		for _, field := range []string{"driver", "python", "replay", "config", "checkpoint", "answers", "credentials", "actions", "scope"} {
			other := maps.Clone(base)
			other[field] = nil
			f.reject(t, other)
		}
		other := maps.Clone(base)
		other["action"] = strings.Replace(base["action"].(string), "browser", "http", 1)
		f.reject(t, other)
		other = maps.Clone(base)
		other["protocol"] = 1
		postJSON(t, f.s, "/v1", other, 422)
	}
	for key, value := range (al.Inputs{"browser_scope": strings.Repeat("0", 64), "actions": []any{}, "operation": "new", "credential": "sample", "gets": []any{}, "driver": script}) {
		bad := maps.Clone(grant)
		bad[key] = value
		writeHostFixture(t, f.grantFile, bad)
		f.reject(t, f.query)
		f.reject(t, q)
	}
	list := grant["actions"].([]any)
	action := list[1].(al.Inputs)
	action["selector"] = "#wrong"
	writeHostFixture(t, f.grantFile, grant)
	f.reject(t, f.query)
	action["selector"] = "#status"
	grant["expires"] = grant["expires"].(int64) + 10
	writeHostFixture(t, f.grantFile, grant)
	f.reject(t, q)
	q["input"] = al.Inputs{"scope": f.scope, "revision": inspect()}
	early := maps.Clone(q)
	early["run"] = "canceled-early"
	postJSON(t, f.s, "/v2", al.Inputs{"protocol": 2, "action": "cancel", "request_id": "cancel", "run": early["run"]}, 200)
	f.reject(t, early)
	ans := postJSON(t, f.s, "/v2", q, 200)["result"].(al.Inputs)
	if ans["mode"] != "browser_execute" || ans["recheck"] != false || ans["outputs"].(al.Inputs)["verified"] != true || ans["delivery"] != nil || f.calls.Load() != 0 {
		t.Fatal(ans)
	}
	if err = os.Remove(f.grantFile); err != nil {
		t.Fatal(err)
	}
	f.reject(t, q)
}
