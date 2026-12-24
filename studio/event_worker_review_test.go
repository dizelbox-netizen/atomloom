package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestStudioEventWorkerReview(t *testing.T) {
	var reg al.Registry
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "fixture.event_doc", Version: "1.0.0", Inputs: al.Ports{"payload": al.Object}, Output: al.Object, Effect: al.Pure},
		{Name: "fixture.worker_doc", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "fixture.nonpure_doc", Version: "1.0.0", Inputs: al.Ports{"payload": al.Object}, Output: al.Object, Effect: al.Read, Capabilities: []string{"fixture.read"}},
	} {
		if e := reg.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Denied) }}); e != nil {
			t.Fatal(e)
		}
	}
	atoms := reg.Snapshot()
	event := `{"schema":1,"name":"event_shape","inputs":{"payload":"object"},"steps":[{"id":"make","use":"fixture.event_doc@1.0.0","with":{"payload":{"ref":"inputs.payload"}}}],"outputs":{"result":{"ref":"steps.make"}}}`
	worker := `{"schema":1,"name":"worker_shape","inputs":{"n":"int64"},"steps":[{"id":"work","use":"fixture.worker_doc@1.0.0","with":{"n":{"ref":"inputs.n"}}}],"outputs":{"result":{"ref":"steps.work"}}}`
	doc := func(raw string) al.Inputs {
		t.Helper()
		p, e := (al.Compiler{Atoms: atoms}).CompileJSON([]byte(raw))
		if e != nil {
			t.Fatal(e)
		}
		return al.Inputs{"document_base64": base64.StdEncoding.EncodeToString([]byte(raw)), "expected_document": studioExperimentDigest([]byte(raw)), "expected_plan": p.Hash()}
	}
	body := func() al.Inputs {
		return al.Inputs{"action": "event_worker_review", "event_document": doc(event), "worker_document": doc(worker), "attempts": int64(2), "trigger": al.Inputs{"source": "urn:example:review", "type": "fixture.public", "not_before": "2001-01-01T00:00:00.123+03:00", "deadline": "2001-01-01T00:01:00+03:00"}}
	}
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(ctx context.Context, m al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, m))
	}
	deny := func(w *httptest.ResponseRecorder, status int, code al.Code) {
		t.Helper()
		studioMaterializationDenied(t, w, status, code)
		if calls != 0 {
			t.Fatal("handler invoked", calls)
		}
	}
	m := body()
	w := post(t.Context(), m)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	value, e := al.Decode(w.Body.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	out := value.(al.Inputs)
	if len(out) != 9 || out["schema"] != int64(1) || out["queue_profile"] != "local-v1" || out["attempts"] != int64(2) {
		t.Fatal(out)
	}
	ed, wd := m["event_document"].(al.Inputs), m["worker_document"].(al.Inputs)
	ep, wp := out["event"].(al.Inputs), out["worker"].(al.Inputs)
	for _, v := range []struct {
		got, want al.Inputs
		in, out   al.Inputs
	}{
		{ep, ed, al.Inputs{"payload": "object"}, al.Inputs{"result": "object"}},
		{wp, wd, al.Inputs{"n": "int64"}, al.Inputs{"result": "int64"}},
	} {
		if len(v.got) != 4 || v.got["document_sha256"] != v.want["expected_document"] || v.got["plan_sha256"] != v.want["expected_plan"] || !bytes.Equal(studioMaterializationJSON(t, v.got["inputs"].(al.Inputs)), studioMaterializationJSON(t, v.in)) || !bytes.Equal(studioMaterializationJSON(t, v.got["outputs"].(al.Inputs)), studioMaterializationJSON(t, v.out)) {
			t.Fatal(v.got)
		}
	}
	wantSpec := studioMaterializationJSON(t, al.Inputs{"schema": 1, "queue_profile": "local-v1", "attempts": 2, "event_sha256": ed["expected_document"], "event_plan_sha256": ed["expected_plan"], "worker_sha256": wd["expected_document"], "worker_plan_sha256": wd["expected_plan"]})
	if out["route_spec_json"] != string(wantSpec) || out["route_spec_sha256"] != studioExperimentDigest(wantSpec) || !bytes.Equal(studioMaterializationJSON(t, out["trigger"].(al.Inputs)), studioMaterializationJSON(t, m["trigger"].(al.Inputs))) {
		t.Fatal(out)
	}
	route, e := process.NewEventWorkerRoute(&al.Memory{}, nil, atoms, []byte(event), ed["expected_plan"].(string), process.LocalWorkerQueueConfig(), []byte(worker), wd["expected_plan"].(string), 2)
	if e != nil || out["binding"] != route.Binding() {
		t.Fatal(e, out)
	}
	if second := post(t.Context(), body()); second.Code != 200 || !bytes.Equal(second.Body.Bytes(), w.Body.Bytes()) {
		t.Fatal("not deterministic")
	}
	for _, test := range []struct {
		name   string
		change func(al.Inputs)
		status int
		code   al.Code
	}{
		{"extra", func(m al.Inputs) { m["store"] = "must-not-read" }, 400, al.Invalid},
		{"missing", func(m al.Inputs) { delete(m, "trigger") }, 400, al.Invalid},
		{"attempts zero", func(m al.Inputs) { m["attempts"] = 0 }, 400, al.Invalid},
		{"attempts high", func(m al.Inputs) { m["attempts"] = 17 }, 400, al.Invalid},
		{"raw pin", func(m al.Inputs) { m["worker_document"].(al.Inputs)["expected_document"] = strings.Repeat("0", 64) }, 409, al.Conflict},
		{"plan pin", func(m al.Inputs) { m["event_document"].(al.Inputs)["expected_plan"] = strings.Repeat("0", 64) }, 409, al.Version},
		{"nested extra", func(m al.Inputs) { m["event_document"].(al.Inputs)["path"] = "must-not-read" }, 400, al.Invalid},
		{"oversize", func(m al.Inputs) {
			m["worker_document"].(al.Inputs)["document_base64"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), maxFormula+1))
		}, 413, al.Limit},
		{"padding", func(m al.Inputs) { m["worker_document"].(al.Inputs)["document_base64"] = "AA" }, 422, al.Invalid},
		{"nonpure", func(m al.Inputs) {
			// Compile only this synthetic Read fixture to supply its real plan pin.
			// The reviewed Studio request still uses its unchanged pure-only policy.
			raw := strings.Replace(event, "fixture.event_doc", "fixture.nonpure_doc", 1)
			p, err := (al.Compiler{Atoms: atoms, Allow: map[al.Effect]bool{al.Read: true}}).CompileJSON([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			m["event_document"] = al.Inputs{"document_base64": base64.StdEncoding.EncodeToString([]byte(raw)), "expected_document": studioExperimentDigest([]byte(raw)), "expected_plan": p.Hash()}
		}, 422, al.Denied},
		{"output", func(m al.Inputs) { m["event_document"] = doc(worker) }, 422, al.Invalid},
		{"reversed", func(m al.Inputs) { m["trigger"].(al.Inputs)["deadline"] = "2000-01-01T00:00:00Z" }, 422, al.Invalid},
		{"invalid time", func(m al.Inputs) { m["trigger"].(al.Inputs)["not_before"] = "2001-01-01T00:00:00,1Z" }, 422, al.Invalid},
		{"invalid source", func(m al.Inputs) { m["trigger"].(al.Inputs)["source"] = "relative" }, 422, al.Invalid},
		{"empty type", func(m al.Inputs) { m["trigger"].(al.Inputs)["type"] = " " }, 422, al.Invalid},
		{"trigger extra", func(m al.Inputs) { m["trigger"].(al.Inputs)["store"] = "must-not-read" }, 400, al.Invalid},
	} {
		t.Run(test.name, func(t *testing.T) { m := body(); test.change(m); deny(post(t.Context(), m), test.status, test.code) })
	}
	raw := studioMaterializationJSON(t, body())
	bad := bytes.Replace(raw, []byte("fixture.public"), []byte(`\ud800`), 1)
	deny(studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, bad), 400, al.Invalid)
	deny(studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{"http://evil.invalid"}, raw), 403, al.Denied)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	deny(post(ctx, body()), 422, al.Canceled)
	if calls != 0 {
		t.Fatal("handler invoked", calls)
	}
}
