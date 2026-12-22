package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func studioOutputDraftPin(source string) string {
	digest := sha256.Sum256([]byte(source))
	return hex.EncodeToString(digest[:])
}

func studioOutputDraftRequest(source, plan, output, name string) al.Inputs {
	return al.Inputs{
		"action": "derive_output_draft", "formula": source,
		"expected_source": studioOutputDraftPin(source), "expected_plan": plan,
		"output": output, "name": name,
	}
}

func studioOutputDraftPost(t *testing.T, wb *local, ctx context.Context, method, path, site string, origins []string, body al.Inputs) *httptest.ResponseRecorder {
	t.Helper()
	wire, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:7071"+path, bytes.NewReader(wire))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", site)
	for _, origin := range origins {
		r.Header.Add("Origin", origin)
	}
	w := httptest.NewRecorder()
	wb.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("response must not be cached")
	}
	return w
}

func studioOutputDraftRefused(t *testing.T, w *httptest.ResponseRecorder, status int, code al.Code) {
	t.Helper()
	expected := fmt.Sprintf("{\"error\":{\"code\":%q}}\n", code)
	if w.Code != status || w.Body.String() != expected {
		t.Fatalf("not a redacted refusal: %d %q, want %d %q", w.Code, w.Body.String(), status, expected)
	}
}

func TestStudioDeriveOutputDraftCaption(t *testing.T) {
	raw, err := os.ReadFile("../examples/caption-timing-summary/flow.loom")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	atoms := std.Registry().Snapshot()
	c := al.Compiler{Atoms: atoms}
	plan, err := textdsl.CompileWorkflowDocument(raw, c)
	if err != nil {
		t.Fatal(err)
	}
	body := studioOutputDraftRequest(source, plan.Hash(), "overlap_count", "caption_overlap_only")
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(body al.Inputs) *httptest.ResponseRecorder {
		return studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, body)
	}
	want, err := textdsl.DeriveOutputDraft(t.Context(), atoms, raw, textdsl.OutputDraftRequest{
		ExpectedSource: studioOutputDraftPin(source), ExpectedPlan: plan.Hash(), Output: "overlap_count", Name: "caption_overlap_only",
	})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	w := post(body)
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), wire) ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response does not match native draft: status %d", w.Code)
	}
	if want.RetainedSteps != 3 || want.RemovedSteps != 6 || want.RetainedInputs != 2 || want.RemovedInputs != 1 ||
		want.Output != "overlap_count" || want.SourcePlan != plan.Hash() || want.DraftPlan == want.SourcePlan {
		t.Fatal("unexpected caption draft counts/pins")
	}
	candidate, err := textdsl.CompileWorkflowDocument([]byte(want.Formula), c)
	if err != nil || candidate.FormulaName() != "caption_overlap_only" || candidate.Hash() != want.DraftPlan ||
		!reflect.DeepEqual(candidate.Inputs(), al.Ports{"srt": al.String, "witness_limit": al.Int}) ||
		!reflect.DeepEqual(candidate.Outputs(), al.Ports{"overlap_count": al.Int}) {
		t.Fatal("draft did not recompile to the single exact port", err)
	}
	for _, tc := range []struct {
		name   string
		change func(al.Inputs)
		status int
		code   al.Code
	}{
		{"same_plan_comment_edit", func(m al.Inputs) { m["formula"] = source + "\n# retained only in original\n" }, 422, al.Conflict},
		{"wrong_plan", func(m al.Inputs) { m["expected_plan"] = strings.Repeat("0", 64) }, 422, al.Conflict},
		{"wrong_output", func(m al.Inputs) { m["output"] = "absent" }, 422, al.Invalid},
		{"same_name", func(m al.Inputs) { m["name"] = plan.FormulaName() }, 422, al.Conflict},
		{"malformed_pin", func(m al.Inputs) { m["expected_source"] = strings.Repeat("G", 64) }, 400, al.Invalid},
		{"not_a_name", func(m al.Inputs) { m["name"] = "bad.name" }, 400, al.Invalid},
		{"no_inputs", func(m al.Inputs) { m["inputs"] = "private sample sentinel" }, 400, al.Invalid},
		{"no_execute", func(m al.Inputs) { m["execute"] = true }, 400, al.Invalid},
		{"must_be_text", func(m al.Inputs) { m["formula"] = string(plan.Canonical()) }, 422, al.Invalid},
		{"not_bundle", func(m al.Inputs) { m["formula"] = "loom bundle 1; entry {" + source + "}" }, 422, al.Invalid},
		{"too_large", func(m al.Inputs) { m["formula"] = strings.Repeat("x", maxFormula+1) }, 413, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := studioOutputDraftRequest(source, plan.Hash(), "overlap_count", "caption_overlap_only")
			tc.change(request)
			studioOutputDraftRefused(t, post(request), tc.status, tc.code)
		})
	}
	// ServeHTTP owns method/site/raw query, this action owns exact single Origin.
	for _, origins := range [][]string{nil, {"http://127.0.0.1:7072"}, {origin[0], origin[0]}} {
		studioOutputDraftRefused(t, studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origins, body), 403, al.Denied)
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
		if w := studioOutputDraftPost(t, wb, t.Context(), tc.method, tc.path, tc.site, origin, body); w.Code != tc.status {
			t.Fatalf("%s %s yielded %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	studioOutputDraftRefused(t, studioOutputDraftPost(t, wb, canceled, http.MethodPost, "/api/authoring", "same-origin", origin, body), 422, al.Canceled)
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", io.LimitReader(strings.NewReader(strings.Repeat(" ", maxBody+1)), maxBody+1))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin[0])
	tooLarge := httptest.NewRecorder()
	wb.ServeHTTP(tooLarge, r)
	if tooLarge.Code != 413 {
		t.Fatalf("outer cap is not enforced: %d", tooLarge.Code)
	}
}

func TestStudioDeriveOutputDraftPurityAndStepCap(t *testing.T) {
	var r al.Registry
	var dispatched int
	for _, atom := range []struct {
		name   string
		effect al.Effect
	}{{"audit.step", al.Pure}, {"audit.read", al.Read}} {
		spec := al.Spec{Name: atom.name, Version: "1.0.0", Effect: atom.effect, Inputs: al.Ports{"x": al.Int}, Output: al.Int}
		if atom.effect == al.Read {
			spec.Capabilities = []string{"audit.read"}
		}
		if err := r.Register(al.Func{
			Descriptor: spec,
			Apply:      func(_ context.Context, in al.Inputs) (any, error) { dispatched++; return in["x"], nil },
		}); err != nil {
			t.Fatal(err)
		}
	}
	atoms := r.Snapshot()
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	run := func(source string) *httptest.ResponseRecorder {
		t.Helper()
		plan, err := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: atoms, Allow: map[al.Effect]bool{al.Pure: true, al.Read: true}})
		if err != nil {
			t.Fatal(err)
		}
		return studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin",
			[]string{"http://127.0.0.1:7071"}, studioOutputDraftRequest(source, plan.Hash(), "one", "new_name"))
	}
	pure := "loom 1; formula original;\nlet retained = audit.step@1.0.0(x=1);\nlet sample_sentinel_step = audit.step@1.0.0(x=2);\noutput one=$steps.retained;\n"
	if w := run(pure); w.Code != 200 || strings.Contains(w.Body.String(), "sample_sentinel_step") {
		t.Fatal("pure unrelated step must not be returned", w.Code)
	}
	impure := strings.Replace(pure, "sample_sentinel_step = audit.step", "sample_sentinel_step = audit.read", 1)
	studioOutputDraftRefused(t, run(impure), 422, al.Denied)
	var many strings.Builder
	many.WriteString("loom 1; formula original;\n")
	for i := 0; i <= maxSteps; i++ {
		fmt.Fprintf(&many, "let row%d = audit.step@1.0.0(x=%d);\n", i, i)
	}
	many.WriteString("output one=$steps.row0;")
	studioOutputDraftRefused(t, run(many.String()), 422, al.Limit)
	if dispatched != 0 {
		t.Fatalf("authoring action executed %d atoms", dispatched)
	}
}
