package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestInboxBrowserTemplates(t *testing.T) {
	for _, raw := range []string{"https://code.example.invalid/group/reviews/{id}", "http://127.0.0.1:8123/{id}/read",
		"https://a.example:8443/a.-_~/{id}/details", "https://[::1]/{id}"} {
		got, ok := inboxURL(raw, math.MaxInt64)
		if !ok || got != strings.Replace(raw, "{id}", "9223372036854775807", 1) {
			t.Errorf("did not substitute exact ID: %q", raw)
		}
	}
	for _, raw := range []string{"", "/{id}", "http://example.invalid/{id}", "http://127.0.0.1/{id}",
		"http://127.0.0.1:0/{id}", "http://127.0.0.1:99999/{id}", "http://localhost:80/{id}",
		"https://user:secret@example.invalid/{id}", "https://{id}.example.invalid/1", "https://é.invalid/{id}",
		"https://x_name.invalid/{id}", "https://x!.invalid/{id}", "https://host:/{id}",
		"https://x/a\\b/{id}", "https://x/a/{id}/", "https://x/a//{id}", "https://x/a/%2F/{id}",
		"https://x/./{id}", "https://x/../{id}", "https://x/a/{id}/..", "https://x/{id}?a=1",
		"https://x/{id}?", "https://x/{id}#", "https://x/{id}#tab", "https://x/{id}/!value",
		"https://x/merge-{id}", "https://x/{id}x", "https://x/{id}/{id}", "https://x/{id}/{other}",
		"https://x/a", "https://x/задача/{id}", "https://x/" + strings.Repeat("a", 2030) + "/{id}"} {
		if _, ok := inboxURL(raw, math.MaxInt64); ok {
			t.Errorf("accepted invalid template: %q", raw)
		}
	}
}

// The driver logs each command before replying. It never contacts the page.
// Only the optional GET step below uses a test-owned loopback connection.
func inboxFixture(t *testing.T, origin string, withGET bool) (*hostReadFixture, string) {
	t.Helper()
	f := newHostReadFixture(t, nil)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires Python 3")
	}
	log := filepath.Join(f.root, "commands")
	script := filepath.Join(f.root, "driver.py")
	writeHostFixture(t, script, fmt.Sprintf("import json, sys\n"+
		"for line in sys.stdin:\n"+
		"    command = json.loads(line)\n"+
		"    with open(%q, 'a') as f: print(command['op'], command['url'], file=f)\n"+
		"    print(json.dumps(dict(ok=True, value=True)), flush=True)\n", log))
	f.s.httpHost.browser, err = webdata.LoadBrowserProgram(python, script)
	if err != nil {
		t.Fatal(err)
	}
	doc := al.New("read_status", al.Ports{"target": al.String, "label": al.String})
	page := doc.Add("page", "browser.open_page@1.0.0", al.Args{"url": al.Ref("inputs.target")})
	button := al.Args{"url": page, "selector": al.Value("#approve"), "text": al.Ref("inputs.label")}
	ready := doc.Add("ready", "browser.button_ready@1.0.0", button)
	input := al.Inputs{"target": origin + "/reviews/42", "label": "Approve"}
	templates := al.Inputs{"target": origin + "/reviews/{id}"}
	mapping := al.Inputs{"page": "target", "templates": templates}
	if withGET {
		doc.Inputs["status"], doc.Inputs["iid"] = al.String, al.Int
		input["status"], input["iid"] = origin+"/api/reviews/42/state", int64(42)
		templates["status"], mapping["number"] = origin+"/api/reviews/{id}/state", "iid"
		// The example cannot enable the click. The actual input must also
		// reach the pure gate for either of the two test resources.
		next := doc.Add("later", "logic.greater@1.0.0", al.Args{"a": al.Ref("inputs.iid"), "b": al.Value(42)})
		ready = doc.Add("allowed", "logic.and@1.0.0", al.Args{"a": ready, "b": next})
	}
	click := maps.Clone(button)
	click["enabled"] = ready
	doc.Outputs["delivery"] = doc.Add("approve", "browser.click_if@1.0.0", click)
	if withGET {
		state := doc.Add("state", "http.get@1.0.0", al.Args{"url": al.Ref("inputs.status")}, "approve")
		doc.Outputs["verified"] = doc.Add("verified", "logic.equal_string@1.0.0", al.Args{"a": state, "b": al.Value("approved")})
	} else {
		doc.Outputs["verified"] = doc.Add("verified", "browser.text_matches@1.0.0",
			al.Args{"url": page, "selector": al.Value("#status"), "text": al.Value("Approved")}, "approve")
	}
	f.scope["input"] = input
	f.scope["inbox"] = al.Inputs{"rule_id": "trigger-123", "rule_rev": int64(2), "rule_hash": strings.Repeat("b", 64),
		"example_id": int64(42), "mapping": mapping}
	f.query["action"], f.query["document"] = "browser_check", doc
	f.query["input"] = al.Inputs{"scope": f.scope, "resource_id": int64(43)}
	enrollInbox(t, f)
	return f, log
}

func enrollInbox(t *testing.T, f *hostReadFixture) {
	t.Helper()
	bp := postJSON(t, f.s, "/v2", al.Inputs{"action": "browser_plan", "protocol": 2, "request_id": "enroll",
		"document": f.query["document"], "input": al.Inputs{"input": f.scope["input"]}}, 200)["result"].(al.Inputs)
	hash := bp["plan"].(al.Inputs)["hash"]
	f.scope["hash"], f.query["expect_plan"] = hash, hash
	f.grant = al.Inputs{"scope": f.scope, "actions": bp["actions"], "browser_scope": bp["scope_sha256"],
		"operation": "approval", "expires": f.grant["expires"]}
	writeHostFixture(t, f.grantFile, f.grant)
}

func TestInboxBrowserPerResourceOperation(t *testing.T) {
	var mu sync.Mutex
	var reads []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reads = append(reads, r.Method+" "+r.RequestURI)
		mu.Unlock()
		fmt.Fprint(w, "approved")
	}))
	defer server.Close()
	f, log := inboxFixture(t, server.URL, true)
	var previous any
	for i, id := range []int64{43, 44, 43} {
		if i == 2 {
			// Neither a different run ID nor loss of the host's in-memory
			// state allows the same resource to consume another click.
			driver := f.s.httpHost.browser
			f.s.httpHost.pool.Close()
			f.s = newService()
			f.s.httpHost = newHTTPHost(f.dir, f.roots)
			f.s.httpHost.browser = driver
		}
		f.query["input"].(al.Inputs)["resource_id"] = id
		check := postJSON(t, f.s, "/v2", f.query, 200)["result"].(al.Inputs)
		actual := al.Inputs{"target": fmt.Sprintf("%s/reviews/%d", server.URL, id), "label": "Approve", "iid": id,
			"status": fmt.Sprintf("%s/api/reviews/%d/state", server.URL, id)}
		expected := postJSON(t, f.s, "/v2", al.Inputs{"action": "browser_plan", "protocol": 2, "request_id": "actual",
			"document": f.query["document"], "input": al.Inputs{"input": actual}}, 200)["result"].(al.Inputs)
		if check["scope_sha256"] != expected["scope_sha256"] || check["scope_sha256"] == f.grant["browser_scope"] ||
			check["write"] != true || check["mode"] != "browser_check" || check["revision"] == previous {
			t.Fatal("unexpected check", check)
		}
		q := f.execute(check["revision"].(string))
		q["action"], q["run"] = "browser_execute", fmt.Sprintf("delivery-%d", i)
		fields := q["input"].(al.Inputs)
		f.reject(t, q) // missing resource even with a valid preflight
		fields["resource_id"] = id + 1
		f.reject(t, q) // a check for a different page
		fields["resource_id"] = id
		previous = check["revision"]
		result := postJSON(t, f.s, "/v2", q, 200)["result"].(al.Inputs)
		if result["scope_sha256"] != check["scope_sha256"] || result["mode"] != "browser_execute" ||
			result["recheck"] != (i == 2) || result["delivery"] != "attempted" || result["outputs"].(al.Inputs)["verified"] != true {
			t.Fatal(result)
		}
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(string(raw), server.URL+"/reviews/", ""); got !=
		"open 43\nbutton 43\nclick 43\nopen 44\nbutton 44\nclick 44\nopen 43\nbutton 43\n" {
		t.Fatal(got)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(reads, []string{"GET /api/reviews/43/state", "GET /api/reviews/44/state", "GET /api/reviews/43/state"}) {
		t.Fatal(reads)
	}
}

func TestInboxBrowserGrantRejectsInvalidScopeAndOverrides(t *testing.T) {
	f, log := inboxFixture(t, "https://code.example.invalid", false)
	check := postJSON(t, f.s, "/v2", f.query, 200)["result"].(al.Inputs)
	if check["mode"] != "browser_check" || check["scope_sha256"] == f.grant["browser_scope"] {
		t.Fatal(check)
	}
	fields := f.query["input"].(al.Inputs)
	for _, v := range []any{nil, true, "43", int64(0), int64(-1), json.Number("1.25")} {
		fields["resource_id"] = v
		f.reject(t, f.query)
	}
	delete(fields, "resource_id")
	f.reject(t, f.query)
	fields["resource_id"] = int64(43)
	for _, key := range []string{"actions", "input", "url", "revision", "operation", "driver", "replay"} {
		fields[key] = "override"
		f.reject(t, f.query)
		delete(fields, key)
	}
	f.query["action"] = "http_check"
	f.reject(t, f.query)
	f.query["action"] = "browser_check"
	inbox := f.scope["inbox"].(al.Inputs)
	inbox["rule_hash"] = strings.Repeat("3", 64)
	f.reject(t, f.query) // parsing succeeds, but the rule no longer matches the grant
	inbox["rule_hash"] = strings.Repeat("b", 64)
	delete(f.scope, "inbox")
	writeHostFixture(t, f.grantFile, f.grant)
	f.reject(t, f.query) // manual grant
	delete(fields, "resource_id")
	manual := postJSON(t, f.s, "/v2", f.query, 200)["result"].(al.Inputs)
	q := f.execute(manual["revision"].(string))
	q["action"] = "browser_execute"
	q["input"].(al.Inputs)["resource_id"] = int64(43)
	f.reject(t, q)
	fields["resource_id"] = int64(43)
	f.scope["inbox"] = inbox
	mapping := inbox["mapping"].(al.Inputs)
	templates := mapping["templates"].(al.Inputs)
	reject := func(target al.Inputs, key string, value any) {
		t.Helper()
		old, found := target[key]
		target[key] = value
		writeHostFixture(t, f.grantFile, f.grant)
		f.reject(t, f.query)
		if found {
			target[key] = old
		} else {
			delete(target, key)
		}
	}
	for k, v := range (al.Inputs{"rule_id": "bad rule", "rule_rev": true, "rule_hash": "bad", "example_id": int64(43),
		"extra": nil, "mapping": nil}) {
		reject(inbox, k, v)
	}
	for k, v := range (al.Inputs{"wrong": true, "page": "label", "number": "target", "templates": al.Inputs{}}) {
		reject(mapping, k, v)
	}
	reject(f.scope, "extra", nil)
	reject(f.grant, "browser_scope", strings.Repeat("0", 64))
	reject(f.grant, "actions", []any{})
	reject(templates, "target", "https://other.example.invalid/reviews/{id}")
	reject(templates, "label", templates["target"])
	reject(f.grant["actions"].([]any)[1].(al.Inputs), "text", "Other")
	// Even the enrolled ID cannot turn a mapped URL into the button text.
	fields["resource_id"] = int64(42)
	doc := f.query["document"].(al.Formula)
	doc.Steps[1].With["text"], doc.Steps[2].With["text"] = al.Ref("inputs.target"), al.Ref("inputs.target")
	enrollInbox(t, f)
	f.reject(t, f.query)
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("a rejected request launched the browser driver")
	}
}
