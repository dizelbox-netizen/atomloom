package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioPrepareWorkerService(t *testing.T) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	var reg al.Registry
	calls := 0
	for _, spec := range []al.Spec{{Name: "fixture.copy", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "fixture.effect", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture"}}} {
		if e := reg.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	review := func(source, sample string) al.Inputs {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: wb.snapshot})
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": source, "inputs": sample})
		if e != nil {
			t.Fatal(e)
		}
		return al.Inputs{"workspace_base64": b64(string(b)), "expected_workspace": serviceartifact.Digest(b), "expected_plan": p.Hash()}
	}
	s := review(`loom 1; formula schedule;input state:object;input config:object;input tick:int64;input scheduled_at:int64;output state=$inputs.state;output result=$inputs.state;`, `{"state":{},"config":{},"tick":1,"scheduled_at":0}`)
	w := review(`loom 1; formula worker;input n:int64;let copied=fixture.copy@1.0.0(n=$inputs.n);output n=$steps.copied;`, `{"n":-9223372036854775808}`)
	req := al.Inputs{"action": "prepare_worker_service", "schedule": s, "worker": w, "initial_base64": b64(`{"n":9223372036854775807}`), "config_base64": b64("{}"), "settings": al.Inputs{"every_seconds": 1, "max_slots": 2, "worker_attempts": 2, "node": "local-a"}}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(m al.Inputs, orig []string) *httptest.ResponseRecorder {
		return studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", orig, m)
	}
	out := post(req, origin)
	var resp struct {
		Package string                 `json:"package"`
		Report  serviceartifact.Report `json:"report"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &resp) != nil || calls != 0 {
		t.Fatal(out.Code, out.Body.String(), calls)
	}
	p, e := serviceartifact.Check(t.Context(), wb.snapshot, []byte(resp.Package), resp.Report.PackageSHA)
	if e != nil || p.Spec.Initial["n"] != int64(9223372036854775807) || calls != 0 {
		t.Fatal(e, calls)
	}
	bad := func(m al.Inputs, o []string, code int) {
		t.Helper()
		res := post(m, o)
		if res.Code != code || strings.Contains(res.Body.String(), `"package"`) || calls != 0 {
			t.Fatal(res.Code, res.Body.String(), calls)
		}
	}
	for _, o := range [][]string{nil, {"http://other.invalid"}, {"http://127.0.0.1:7071", "http://127.0.0.1:7071"}} {
		bad(req, o, 403)
	}
	for _, field := range []string{"expected_plan", "expected_workspace"} {
		m := maps.Clone(req)
		b := maps.Clone(w)
		b[field] = strings.Repeat("0", 64)
		m["worker"] = b
		bad(m, origin, 422)
	}
	m := maps.Clone(req)
	m["state_dir"] = "private"
	bad(m, origin, 400)
	m = maps.Clone(req)
	m["initial_base64"] = b64(`{"n":1,"n":2}`)
	bad(m, origin, 422)
	m = maps.Clone(req)
	m["initial_base64"] = b64(strings.Repeat("x", serviceartifact.MaxObjectBytes+1))
	bad(m, origin, 413)
	m = maps.Clone(req)
	b := maps.Clone(w)
	orig, _ := base64.StdEncoding.DecodeString(b["workspace_base64"].(string))
	changed := strings.ReplaceAll(string(orig), "fixture.copy", "fixture.effect")
	b["workspace_base64"] = b64(changed)
	b["expected_workspace"] = serviceartifact.Digest([]byte(changed))
	m["worker"] = b
	bad(m, origin, 422)
	for _, x := range []string{"A===", "e31=", "e30=\n", "_w==", b64(string([]byte{0xff})), b64(`{"x":"\ud800"}`), b64(`{"x":"\udc00"}`)} {
		m := maps.Clone(req)
		m["initial_base64"] = x
		bad(m, origin, 422)
		m = maps.Clone(req)
		m["config_base64"] = x
		bad(m, origin, 422)
	}
}
