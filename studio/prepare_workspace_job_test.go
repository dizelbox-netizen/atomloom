package studio

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacejob"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func TestStudioPrepareWorkspaceJob(t *testing.T) {
	var registry al.Registry
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "fixture.copy_int", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "fixture.read_int", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture"}},
	} {
		if err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["n"], nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	const source = `loom bundle 1;
def local.wrap@1.0.0 {
  loom 1; formula wrap; input n:int64;
  let copied = fixture.copy_int@1.0.0(n=$inputs.n); output value=$steps.copied;
}
entry {
  loom 1; formula manual_job; input high:int64; input low:int64;
  let copied = local.wrap@1.0.0(n=$inputs.high); output top=$steps.copied; output bottom=$inputs.low;
}`
	workspace := func(formula, sample string) string {
		t.Helper()
		raw, err := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": formula, "inputs": sample})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	sample := `{"high":9223372036854775807,"low":-9223372036854775808}`
	raw := workspace(source, sample)
	plan, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	req := al.Inputs{"action": "prepare_workspace_job", "workspace": raw, "expected_workspace": studioOutputDraftPin(raw),
		"expected_plan": plan.Hash(), "id": "manual-job", "max_attempts": 2}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(m al.Inputs, origins []string) (int, string) {
		w := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origins, m)
		return w.Code, w.Body.String()
	}
	status, response := post(req, origin)
	var receipt map[string]string
	if status != 200 || json.Unmarshal([]byte(response), &receipt) != nil || len(receipt) != 3 ||
		receipt["plan_sha256"] != plan.Hash() || calls != 0 {
		t.Fatalf("unexpected admission: %d, calls=%d", status, calls)
	}
	job, err := workspacejob.DecodeJob([]byte(receipt["job"]), true)
	if err != nil || job.ID != "manual-job" || job.Attempts != 2 || job.Document == nil ||
		job.Inputs["high"] != int64(9223372036854775807) || job.Inputs["low"] != int64(-9223372036854775808) {
		t.Fatal("job could not enter the stock queue codec")
	}
	check, err := workerqueue.CheckDocument(t.Context(), wb.snapshot, job.ID, job.Document, job.Inputs, job.Attempts)
	if err != nil || check.PlanHash != receipt["plan_sha256"] || check.TaskHash != receipt["task_sha256"] || calls != 0 {
		t.Fatal("not exact queue identity")
	}
	bad := func(m al.Inputs, origins []string, code int, kind al.Code) {
		t.Helper()
		out := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origins, m)
		studioOutputDraftRefused(t, out, code, kind)
		if calls != 0 {
			t.Fatal("prepare dispatched an atom")
		}
	}
	bad(req, nil, 403, al.Denied)
	bad(req, []string{origin[0], origin[0]}, 403, al.Denied)
	bad(req, []string{"http://evil.invalid"}, 403, al.Denied)
	for _, field := range []string{"expected_plan", "expected_workspace"} {
		m := maps.Clone(req)
		m[field] = strings.Repeat("0", 64)
		bad(m, origin, 422, al.Conflict)
	}
	for _, extra := range []string{"profile", "queue", "execute"} {
		m := maps.Clone(req)
		m[extra] = true
		bad(m, origin, 400, al.Invalid)
	}
	for _, entry := range []struct {
		field string
		value any
	}{{"id", "a.b"}, {"max_attempts", true}, {"max_attempts", -1}, {"max_attempts", 17}} {
		m := maps.Clone(req)
		m[entry.field] = entry.value
		bad(m, origin, 400, al.Invalid)
	}
	for _, v := range []string{`{"high":"wrong","low":1}`, `{"high":1,"high":2,"low":1}`} {
		m := maps.Clone(req)
		input := workspace(source, v)
		m["workspace"], m["expected_workspace"] = input, studioOutputDraftPin(input)
		bad(m, origin, 422, al.Invalid)
	}
	m := maps.Clone(req)
	changed := strings.ReplaceAll(source, "fixture.copy_int", "fixture.read_int")
	changedWire := workspace(changed, sample)
	// Bundle compilation rejects the unsafe nested definition before the
	// plan pin can be compared. Supply a syntactically valid pin.
	m["workspace"], m["expected_workspace"], m["expected_plan"] = changedWire, studioOutputDraftPin(changedWire), plan.Hash()
	bad(m, origin, 422, al.Denied)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out := studioOutputDraftPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", origin, req)
	studioOutputDraftRefused(t, out, 422, al.Canceled)
	if calls != 0 {
		t.Fatal("unexpected dispatch")
	}
}
