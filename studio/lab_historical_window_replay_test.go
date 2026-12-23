package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Same fictional case bytes as the native Lab test; its helpers are package-private.
const studioToyWindows = `{"schema":1,"profile":"historical-draft-windows-v1","evaluation_cutoff":30,"windows":[{"start":0,"end":10,"cases":[{"case_id":"a","family":"train-a","feature_available":1,"decision":2,"label_available":8},{"case_id":"b","family":"train-a","feature_available":2,"decision":4,"label_available":10},{"case_id":"c","family":"train-a","feature_available":3,"decision":6,"label_available":30}]},{"start":10,"end":20,"cases":[{"case_id":"d","family":"train-b","feature_available":10,"decision":10,"label_available":20},{"case_id":"e","family":"train-b","feature_available":11,"decision":12,"label_available":21},{"case_id":"f","family":"train-b","feature_available":11,"decision":13,"label_available":25}]}]}`
const studioToyCases = `[{"case_id":"a","input":{"n":1},"expected":{"a":1}},{"case_id":"b","input":{"n":2},"expected":{"a":3}},{"case_id":"c","input":{"n":3},"expected":{"a":3}},{"case_id":"d","input":{"n":4},"expected":{"a":4}},{"case_id":"e","input":{"n":5},"expected":{"a":5}},{"case_id":"f","input":{"n":6},"expected":{"a":8}}]`

func TestStudioHistoricalWindowsPreflightAndRun(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	var reg al.Registry
	var calls atomic.Int32
	var trip context.CancelFunc
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.historical_calc", Version: "1.0.0",
		Inputs: al.Ports{"n": al.Int, "shift": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			if calls.Add(1) == 3 && trip != nil {
				trip()
			}
			n := in["n"].(int64)
			switch n {
			case 3:
				return nil, al.Reject(al.Failed)
			case 2, 5, 6:
				return n + in["shift"].(int64), nil
			default:
				return n, nil
			}
		},
	}); err != nil {
		t.Fatal(err)
	}
	atoms := reg.Snapshot()
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	doc := func(name string, shift int) lab.ShortlistDocument {
		t.Helper()
		src := fmt.Sprintf("loom 1; formula %s; input n:int64; let value=test.historical_calc@1.0.0(n=$inputs.n,shift=%d); output a=$steps.value;", name, shift)
		plan, err := textdsl.CompileWorkflowDocument([]byte(src), al.Compiler{Atoms: atoms})
		if err != nil {
			t.Fatal(err)
		}
		return lab.ShortlistDocument{Document: []byte(src), SourceSHA256: visualBundleIdentity(src), PlanSHA256: plan.Hash()}
	}
	incumbent, candidate := doc("incumbent", 0), doc("candidate", 1)
	contract := `{"description":"synthetic historical fixture","inputs":{"n":"int64"},"outputs":{"a":"int64"},"allow":["test.historical_calc@1.0.0"]}`
	ci := visualBundleIdentity(contract)
	receipt, err := lab.FreezeDraftShortlist(t.Context(), atoms, []byte(contract), ci, incumbent, []lab.ShortlistDocument{candidate})
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	frozen = append(frozen, '\n')
	proposal := func(d lab.ShortlistDocument) al.Inputs {
		return al.Inputs{"source": string(d.Document), "source_sha256": d.SourceSHA256, "plan_sha256": d.PlanSHA256}
	}
	pre := al.Inputs{"action": "lab_preflight_historical_windows", "frozen": string(frozen), "contract": contract,
		"windows": studioToyWindows, "frozen_sha256": visualBundleIdentity(string(frozen)), "contract_sha256": ci,
		"windows_sha256": visualBundleIdentity(studioToyWindows), "cases_sha256": visualBundleIdentity(studioToyCases),
		"incumbent": proposal(incumbent), "candidate": proposal(candidate)}
	run := maps.Clone(pre)
	run["action"] = "lab_run_historical_windows"
	run["cases"] = studioToyCases
	marshal := func(m al.Inputs) []byte {
		t.Helper()
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	post := func(ctx context.Context, raw []byte, code int, origins ...string) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, origin+"/api/authoring", bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		for _, s := range origins {
			req.Header.Add("Origin", s)
		}
		rec := httptest.NewRecorder()
		wb.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("historical status %d want %d", rec.Code, code)
		}
		b := rec.Body.Bytes()
		if bytes.Contains(b, []byte("case_id")) || bytes.Contains(b, []byte("train-a")) ||
			bytes.Contains(b, []byte("evaluation_cutoff")) || bytes.Contains(b, []byte("test.historical_calc")) {
			t.Fatal("historical data escaped structured response")
		}
		return b
	}
	ctx := t.Context()
	wantPins := al.Inputs{"schema": int64(1), "frozen_sha256": pre["frozen_sha256"], "contract_sha256": ci,
		"windows_sha256": pre["windows_sha256"], "cases_sha256": pre["cases_sha256"],
		"incumbent_source_sha256": incumbent.SourceSHA256, "incumbent_plan_sha256": incumbent.PlanSHA256,
		"candidate_source_sha256": candidate.SourceSHA256, "candidate_plan_sha256": candidate.PlanSHA256}
	wantPre := maps.Clone(wantPins)
	wantPre["status"] = "historical_draft_windows_preflight"
	wantPre["window_cases"] = []any{int64(3), int64(3)}
	got, err := al.Decode(post(ctx, marshal(pre), 200, origin))
	if err != nil || !reflect.DeepEqual(got, wantPre) || calls.Load() != 0 {
		t.Fatal("preflight must be exact and inert")
	}
	refuse := func(m al.Inputs, status int, code al.Code, origins ...string) {
		t.Helper()
		b := post(ctx, marshal(m), status, origins...)
		v, e := al.Decode(b)
		if e != nil || !reflect.DeepEqual(v, al.Inputs{"error": al.Inputs{"code": string(code)}}) || calls.Load() != 0 {
			t.Fatal("expected a code-only refusal before any call")
		}
	}
	refuse(pre, 403, al.Denied)
	refuse(pre, 403, al.Denied, origin, origin)
	refuse(pre, 403, al.Denied, "http://127.0.0.1:7072")
	m := maps.Clone(pre)
	m["cases"] = nil
	refuse(m, 400, al.Invalid, origin)
	m = maps.Clone(run)
	delete(m, "cases")
	refuse(m, 400, al.Invalid, origin)
	for _, key := range []string{"frozen_sha256", "contract_sha256", "windows_sha256", "cases_sha256"} {
		m = maps.Clone(run)
		m[key] = strings.Repeat("0", 64)
		refuse(m, 422, al.Conflict, origin)
	}
	for _, side := range []string{"incumbent", "candidate"} {
		for _, key := range []string{"source_sha256", "plan_sha256"} {
			m = maps.Clone(run)
			sub := maps.Clone(m[side].(al.Inputs))
			m[side] = sub
			sub[key] = strings.Repeat("0", 64)
			refuse(m, 422, al.Conflict, origin)
		}
	}
	m = maps.Clone(pre)
	late := strings.Replace(studioToyWindows, `"label_available":25`, `"label_available":31`, 1)
	m["windows"], m["windows_sha256"] = late, visualBundleIdentity(late)
	refuse(m, 422, al.Invalid, origin)
	m = maps.Clone(run)
	wrong := strings.Replace(studioToyCases, `"case_id":"f"`, `"case_id":"g"`, 1)
	m["cases"], m["cases_sha256"] = wrong, visualBundleIdentity(wrong)
	refuse(m, 422, al.Conflict, origin)
	m = maps.Clone(run)
	wrong = strings.Replace(studioToyCases, `"n":6`, `"n":6,"n":6`, 1)
	m["cases"], m["cases_sha256"] = wrong, visualBundleIdentity(wrong)
	refuse(m, 422, al.Invalid, origin)
	m = maps.Clone(run)
	m["cases"] = strings.Repeat(" ", studioHistoricalCasesBytes+1)
	refuse(m, 413, al.Limit, origin)
	outerDuplicate := append([]byte(`{"action":"lab_preflight_historical_windows",`), marshal(pre)[1:]...)
	post(ctx, outerDuplicate, 400, origin)
	if calls.Load() != 0 {
		t.Fatal("malformed requests dispatched")
	}
	canceledPre, cancelPre := context.WithCancel(ctx)
	cancelPre()
	got, err = al.Decode(post(canceledPre, marshal(pre), 422, origin))
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"error": al.Inputs{"code": "canceled"}}) || calls.Load() != 0 {
		t.Fatal("already canceled preflight must be inert")
	}
	got, err = al.Decode(post(ctx, marshal(run), 200, origin))
	side := func(pin string, correct, wrong, failed int64) al.Inputs {
		return al.Inputs{"status": "draft", "plan_hash": pin, "static_steps": int64(1), "correct": correct, "wrong": wrong, "failed": failed}
	}
	row := func(a, b, c int64) []any { return []any{a, b, c} }
	window := func(index, disagreements, regressions, improvements int64, left, right al.Inputs, cross []any) al.Inputs {
		return al.Inputs{"window": index, "cross_counts": cross, "comparison": al.Inputs{
			"status": "draft_comparison", "cases": int64(3), "incumbent": left, "candidate": right,
			"output_disagreements": disagreements, "execution_disagreements": int64(0),
			"regressions": regressions, "improvements": improvements,
		}}
	}
	wantRun := maps.Clone(wantPins)
	wantRun["status"] = "historical_draft_windows"
	wantRun["windows"] = []any{
		window(1, 1, 0, 1, side(incumbent.PlanSHA256, 1, 1, 1), side(candidate.PlanSHA256, 2, 0, 1),
			[]any{row(1, 0, 0), row(1, 0, 0), row(0, 0, 1)}),
		window(2, 2, 1, 0, side(incumbent.PlanSHA256, 2, 1, 0), side(candidate.PlanSHA256, 1, 2, 0),
			[]any{row(1, 1, 0), row(0, 1, 0), row(0, 0, 0)}),
	}
	if err != nil || !reflect.DeepEqual(got, wantRun) || calls.Load() != 12 {
		t.Fatalf("historical Run: decode_ok=%t exact_receipt=%t calls=%d (want 12)",
			err == nil, reflect.DeepEqual(got, wantRun), calls.Load())
	}
	calls.Store(0)
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	trip = cancel
	v, e := al.Decode(post(cancelCtx, marshal(run), 422, origin))
	if e != nil || !reflect.DeepEqual(v, al.Inputs{"error": al.Inputs{"code": "canceled"}}) || calls.Load() != 3 {
		t.Fatal("mid-evaluation cancellation must return no partial report")
	}
}
