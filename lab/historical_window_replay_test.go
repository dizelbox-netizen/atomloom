package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const historicalToyWindows = `{"schema":1,"profile":"historical-draft-windows-v1","evaluation_cutoff":30,"windows":[{"start":0,"end":10,"cases":[{"case_id":"a","family":"train-a","feature_available":1,"decision":2,"label_available":8},{"case_id":"b","family":"train-a","feature_available":2,"decision":4,"label_available":10},{"case_id":"c","family":"train-a","feature_available":3,"decision":6,"label_available":30}]},{"start":10,"end":20,"cases":[{"case_id":"d","family":"train-b","feature_available":10,"decision":10,"label_available":20},{"case_id":"e","family":"train-b","feature_available":11,"decision":12,"label_available":21},{"case_id":"f","family":"train-b","feature_available":11,"decision":13,"label_available":25}]}]}`
const historicalToyCases = `[{"case_id":"a","input":{"n":1},"expected":{"a":1}},{"case_id":"b","input":{"n":2},"expected":{"a":3}},{"case_id":"c","input":{"n":3},"expected":{"a":3}},{"case_id":"d","input":{"n":4},"expected":{"a":4}},{"case_id":"e","input":{"n":5},"expected":{"a":5}},{"case_id":"f","input":{"n":6},"expected":{"a":8}}]`

func historicalToyFixture(t *testing.T, trip context.CancelFunc) (al.Snapshot, FrozenDraftWindowsRequest, *atomic.Int32) {
	t.Helper()
	var registry al.Registry
	var calls atomic.Int32
	err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "test.historical_calc", Version: "1.0.0",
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
	})
	if err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	makeDoc := func(name string, shift int) ShortlistDocument {
		src := []byte(fmt.Sprintf("loom 1; formula %s; input n:int64; let value=test.historical_calc@1.0.0(n=$inputs.n,shift=%d); output a=$steps.value;", name, shift))
		p, err := textdsl.CompileWorkflowDocument(src, al.Compiler{Atoms: atoms})
		if err != nil {
			t.Fatal(err)
		}
		return ShortlistDocument{Document: src, SourceSHA256: chainDigest(src), PlanSHA256: p.Hash()}
	}
	left, right := makeDoc("incumbent", 0), makeDoc("candidate", 1)
	contract := []byte(`{"description":"synthetic historical fixture","inputs":{"n":"int64"},"outputs":{"a":"int64"},"allow":["test.historical_calc@1.0.0"]}`)
	contractPin := chainDigest(contract)
	frozen, err := FreezeDraftShortlist(t.Context(), atoms, contract, contractPin, left, []ShortlistDocument{right})
	if err != nil || calls.Load() != 0 {
		t.Fatal(err, calls.Load())
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	return atoms, FrozenDraftWindowsRequest{
		Frozen: raw, FrozenSHA256: chainDigest(raw), Contract: contract, ContractSHA256: contractPin,
		Windows: []byte(historicalToyWindows), WindowsSHA256: chainDigest([]byte(historicalToyWindows)),
		CasesSHA256: chainDigest([]byte(historicalToyCases)), Incumbent: left, Candidate: right,
	}, &calls
}

func TestHistoricalWindowsExactPairedCrossCounts(t *testing.T) {
	atoms, req, calls := historicalToyFixture(t, nil)
	loads := 0
	r, err := ReplayFrozenDraftWindows(t.Context(), atoms, req, func(context.Context) ([]byte, error) {
		loads++
		if calls.Load() != 0 {
			t.Fatal("handler dispatched before oracle read")
		}
		return []byte(historicalToyCases), nil
	})
	if err != nil || loads != 1 || calls.Load() != 12 || len(r.Windows) != 2 {
		t.Fatal(err, loads, calls.Load(), r)
	}
	m := []HistoricalCrossCounts{{{1, 0, 0}, {1, 0, 0}, {0, 0, 1}}, {{1, 1, 0}, {0, 1, 0}, {0, 0, 0}}}
	for i, w := range r.Windows {
		if w.Window != i+1 || w.CrossCounts != m[i] || w.Comparison.Cases != 3 ||
			w.Comparison.Improvements != 1-i || w.Comparison.Regressions != i {
			t.Fatal(w)
		}
		left, right := w.Comparison.Incumbent, w.Comparison.Candidate
		wantLeft, wantRight := [3]int{left.Correct, left.Wrong, left.Failed}, [3]int{right.Correct, right.Wrong, right.Failed}
		for j := 0; j < 3; j++ {
			if wantLeft[j] != m[i][j][0]+m[i][j][1]+m[i][j][2] ||
				wantRight[j] != m[i][0][j]+m[i][1][j]+m[i][2][j] {
				t.Fatal(w)
			}
		}
	}
	if r.Status != "historical_draft_windows" || r.FrozenSHA256 != req.FrozenSHA256 ||
		r.WindowsSHA256 != req.WindowsSHA256 || r.ContractSHA256 != req.ContractSHA256 || r.CasesSHA256 != req.CasesSHA256 ||
		r.IncumbentPlanSHA256 != req.Incumbent.PlanSHA256 || r.CandidatePlanSHA256 != req.Candidate.PlanSHA256 ||
		r.IncumbentSourceSHA256 != req.Incumbent.SourceSHA256 || r.CandidateSourceSHA256 != req.Candidate.SourceSHA256 {
		t.Fatal(r)
	}
	raw, err := json.Marshal(r)
	if err != nil || bytes.Contains(raw, []byte("train-a")) || bytes.Contains(raw, []byte("case_id")) ||
		bytes.Contains(raw, []byte("evaluation_cutoff")) {
		t.Fatal("non-redacted report", err)
	}
}

func TestHistoricalWindowsPreDispatchRefusal(t *testing.T) {
	atoms, good, calls := historicalToyFixture(t, nil)
	for _, tc := range []struct {
		name, old, replacement string
		cases                  bool
		want                   al.Code
		loads                  int
	}{
		{"future feature", `"feature_available":11,"decision":13`, `"feature_available":14,"decision":13`, false, al.Invalid, 0},
		{"past exclusive end", `"decision":13`, `"decision":20`, false, al.Invalid, 0},
		{"future label", `"label_available":25`, `"label_available":31`, false, al.Invalid, 0},
		{"overlap", `"start":10`, `"start":9`, false, al.Invalid, 0},
		{"family reuse late", `"case_id":"f","family":"train-b"`, `"case_id":"f","family":"train-a"`, false, al.Conflict, 0},
		{"duplicate key", `"decision":13`, `"decision":13,"decision":13`, false, al.Invalid, 0},
		{"late case ID", `"case_id":"f"`, `"case_id":"g"`, true, al.Conflict, 1},
		{"normalized overlap", `"n":6`, `"n":1`, true, al.Conflict, 1},
		{"late shape", `"a":8`, `"a":"private"`, true, al.Invalid, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, data := good, []byte(historicalToyCases)
			if tc.cases {
				changed := bytes.Replace(data, []byte(tc.old), []byte(tc.replacement), 1)
				if bytes.Equal(changed, data) {
					t.Fatal("missing test anchor")
				}
				data, req.CasesSHA256 = changed, chainDigest(changed)
			} else {
				req.Windows = bytes.Replace(req.Windows, []byte(tc.old), []byte(tc.replacement), 1)
				if bytes.Equal(req.Windows, good.Windows) {
					t.Fatal("missing test anchor")
				}
				req.WindowsSHA256 = chainDigest(req.Windows)
			}
			loads := 0
			r, err := ReplayFrozenDraftWindows(t.Context(), atoms, req, func(context.Context) ([]byte, error) {
				loads++
				return data, nil
			})
			if !al.Is(err, tc.want) || !reflect.DeepEqual(r, HistoricalWindowsReport{}) ||
				loads != tc.loads || calls.Load() != 0 {
				t.Fatal(r, err, loads, calls.Load())
			}
		})
	}

	for _, tc := range []struct {
		edit  func(*FrozenDraftWindowsRequest)
		data  []byte
		loads int
	}{
		{func(r *FrozenDraftWindowsRequest) { r.Incumbent, r.Candidate = r.Candidate, r.Incumbent }, []byte(historicalToyCases), 0},
		{func(r *FrozenDraftWindowsRequest) { r.Windows = append(bytes.Clone(r.Windows), '\n') }, []byte(historicalToyCases), 0},
		{func(r *FrozenDraftWindowsRequest) {}, append([]byte(historicalToyCases), '\n'), 1},
	} {
		req, loads := good, 0
		tc.edit(&req)
		r, err := ReplayFrozenDraftWindows(t.Context(), atoms, req, func(context.Context) ([]byte, error) {
			loads++
			return tc.data, nil
		})
		if !al.Is(err, al.Conflict) || !reflect.DeepEqual(r, HistoricalWindowsReport{}) ||
			loads != tc.loads || calls.Load() != 0 {
			t.Fatal(r, err, loads, calls.Load())
		}
	}
}

func TestHistoricalWindowsCanceledDoesNotReturnPartial(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	atoms, req, calls := historicalToyFixture(t, stop)
	r, err := ReplayFrozenDraftWindows(ctx, atoms, req, func(context.Context) ([]byte, error) {
		return []byte(historicalToyCases), nil
	})
	if !al.Is(err, al.Canceled) || !reflect.DeepEqual(r, HistoricalWindowsReport{}) || calls.Load() != 3 {
		t.Fatal(r, err, calls.Load())
	}
}
