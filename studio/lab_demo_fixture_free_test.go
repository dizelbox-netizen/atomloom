//go:build atomloom_experimental_no_lab_fixtures

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioExperimentalLabBootstrapAndDispatch(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	call := func(method, path, origin, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:7071"+path, strings.NewReader(body))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		return w
	}
	meta := call(http.MethodGet, "/api/studio-build", "", "")
	var identity studioBuildIdentity
	if meta.Code != http.StatusOK || json.Unmarshal(meta.Body.Bytes(), &identity) != nil || identity.Schema != 1 {
		t.Fatal("missing asset report", meta.Code)
	}
	for path, pin := range map[string]string{"/": identity.HTML, "/studio.js": identity.JS, "/studio.css": identity.CSS} {
		w := call(http.MethodGet, path, "", "")
		sum := sha256.Sum256(w.Body.Bytes())
		if w.Code != http.StatusOK || hex.EncodeToString(sum[:]) != pin {
			t.Fatalf("wrong asset identity for %s", path)
		}
	}
	html := call(http.MethodGet, "/", "", "").Body.Bytes()
	for _, id := range []string{"lab-editor-example", "lab-split-example", "lab-tune-example"} {
		if !bytes.Contains(html, []byte(`id="`+id+`" type="application/json">{}</script>`)) {
			t.Fatalf("missing empty slot %s", id)
		}
	}
	for _, id := range []string{"run-revision-lab", "load-lab-pair", "load-lab-split", "lab-tune-load"} {
		if !bytes.Contains(html, []byte(`id="`+id+`" type="button" disabled hidden>`)) {
			t.Fatalf("canned control not disabled: %s", id)
		}
	}
	for _, marker := range []string{
		`<div aria-label="Учебный набор AtomLoom" hidden>`,
		`id="lab-replay-stock-load" disabled hidden>`,
		`id="lab-replay-stock-run" disabled hidden>`,
		`<form id="lab-replay-form">`,
	} {
		if !bytes.Contains(html, []byte(marker)) {
			t.Fatalf("unexpected stock/manual replay controls: %q", marker)
		}
	}
	for _, tc := range []struct {
		origin, body string
		status       int
		code         al.Code
	}{
		{"http://127.0.0.1:7072", `{"action":"lab_replay_stock"}`, 403, al.Denied},
		{"http://127.0.0.1:7071", `{"action":"lab_replay_stock","path":"private-marker"}`, 400, al.Invalid},
		{"http://127.0.0.1:7071", `{"action":"lab_replay_stock"}`, 404, al.Unavailable},
	} {
		w := call(http.MethodPost, "/api/authoring", tc.origin, tc.body)
		got, e := al.Decode(w.Body.Bytes())
		if w.Code != tc.status || e != nil || len(got.(al.Inputs)) != 1 ||
			got.(al.Inputs)["error"].(al.Inputs)["code"] != string(tc.code) ||
			bytes.Contains(w.Body.Bytes(), []byte("private-marker")) {
			t.Fatalf("canned replay admission: %d %s", w.Code, w.Body.Bytes())
		}
	}
	// TestStudioPinnedReplayExactLocalSuite remains untagged: it exercises
	// the manual replay action with a generated suite in both profiles.
	if !bytes.Contains(html, []byte(`<details id="lab-demo" hidden>`)) ||
		!bytes.Contains(html, []byte(`<form id="lab-tune-form">`)) ||
		!bytes.Contains(html, []byte(`<form id="lab-pair-form">`)) {
		t.Fatal("only canned Lab controls and bootstrap should change")
	}
	_, legacy, found := bytes.Cut(html, []byte(`id="embedded-example-data" type="application/json">`))
	legacy, _, closed := bytes.Cut(legacy, []byte("</script>"))
	if !found || !closed || len(legacy) > maxGalleryBytes {
		t.Fatal("missing bounded legacy Gallery bootstrap")
	}
	if noLegacyGallery {
		if !bytes.Equal(legacy, []byte("{}")) {
			t.Fatal("no-legacy profile must have an exactly empty Gallery bootstrap")
		}
	} else if !bytes.Contains(legacy, []byte(`"kirov-two-card-replay":{"lazy":true}`)) {
		t.Fatal("Lab-only profile must preserve the nonempty legacy Gallery bootstrap")
	}
	for _, tc := range []struct {
		method, origin string
		code           int
	}{
		{http.MethodGet, "", http.StatusMethodNotAllowed},
		{http.MethodPost, "http://127.0.0.1:7072", http.StatusForbidden},
		{http.MethodPost, "http://127.0.0.1:7071", http.StatusNotFound},
	} {
		w := call(tc.method, "/api/lab-demo", tc.origin, `{"example":"latest-record-revisions"}`)
		if w.Code != tc.code || bytes.Contains(w.Body.Bytes(), []byte("latest-record-revisions")) ||
			bytes.Contains(w.Body.Bytes(), []byte(`"report"`)) {
			t.Fatalf("canned path: got %d want %d", w.Code, tc.code)
		}
	}
	// The existing untagged Compare test exercises the generic Lab handler
	// with its own synthetic cases. Also prove the generic tuner with no
	// dependency on the excluded tuner example.
	const formula = `loom 1; formula core_demo; input n: int64; let adjust = integer.add@1.0.0(left=$inputs.n,right=1); output result=$steps.adjust;`
	parsed, e := textdsl.Parse([]byte(formula))
	if e != nil {
		t.Fatal(e)
	}
	plan, e := (al.Compiler{Atoms: wb.snapshot}).Compile(parsed)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256([]byte(formula))
	const tuning = `{"contract":{"description":"local synthetic adjustment","inputs":{"n":"int64"},"outputs":{"result":"int64"},"allow":["integer.add@1.0.0"]},"location":{"step":"adjust","port":"right"},"values":[2],"calibration":[{"case_id":"owned-test","input":{"n":8},"expected":{"result":10}}]}`
	req, e := json.Marshal(al.Inputs{"action": "lab_tune_int", "incumbent": formula, "request": tuning,
		"expected_file": hex.EncodeToString(sum[:]), "expected_incumbent_plan": plan.Hash()})
	if e != nil {
		t.Fatal(e)
	}
	w := call(http.MethodPost, "/api/authoring", "http://127.0.0.1:7071", string(req))
	var reply struct {
		Status   string
		Selected struct{ Value string }
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Status != "review_only" || reply.Selected.Value != "2" {
		t.Fatalf("generic tune got %d: %s", w.Code, w.Body.Bytes())
	}
}
