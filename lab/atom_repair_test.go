package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func repairPlan(t *testing.T, s al.Snapshot, f al.Formula) *al.Plan {
	t.Helper()
	p, err := al.Compile(s, f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSearchAtomRepairEndToEnd(t *testing.T) {
	s := std.Registry().Snapshot()
	f := al.New("invoice", al.Ports{"quantity": al.Int, "unit": al.Int, "fee": al.Int})
	sub := f.Add("subtotal", "integer.add@1.0.0", al.Args{"left": al.Ref("inputs.quantity"), "right": al.Ref("inputs.unit")})
	f.Outputs["total"] = f.Add("invoice", "integer.add@1.0.0", al.Args{"left": sub, "right": al.Ref("inputs.fee")})
	p := repairPlan(t, s, f)
	split := func(label string, at int64, rows ...[4]int64) []byte {
		batch := experimentSplit{Schema: 1, Dataset: "invoices", Revision: "v1", Split: label}
		for i, x := range rows {
			id := label + strconv.Itoa(i)
			batch.Cases = append(batch.Cases, experimentCase{ID: id, Group: id, AsOfUnix: at,
				Input: al.Inputs{"quantity": x[0], "unit": x[1], "fee": x[2]}, Expected: al.Inputs{"total": x[3]}})
		}
		return experimentTestJSON(t, batch)
	}
	history := split("validation", 10, [4]int64{2, 2, 1, 5}, [4]int64{3, 10, 2, 32}, [4]int64{math.MaxInt64, 1, 0, math.MaxInt64})
	holdout := split("holdout", 20, [4]int64{5, 7, 4, 39}, [4]int64{0, 9, 6, 6})
	spec := ExperimentSpec{Schema: 1, Dataset: "invoices", Revision: "v1", CutoffUnix: 20, MinCorrect: 1,
		ValidationSHA256: chainDigest(history), HoldoutSHA256: chainDigest(holdout),
		Contract: DraftContract{Description: "Check invoice totals", Inputs: f.Inputs, Outputs: al.Ports{"total": al.Int},
			Allow: []string{"integer.multiply@1.0.0", "integer.add@1.0.0", "text.trim@1.0.0", "logic.greater@1.0.0"}}}
	doc := p.Canonical()
	report, artifact, err := SearchAtomRepair(t.Context(), s, spec, doc, p.Hash(), history)
	if err != nil || report.Status != "review_only" || report.Incumbent.Correct != 1 || report.Incumbent.Wrong != 1 || report.Incumbent.Failed != 1 || len(report.Trials) != 2 {
		t.Fatal(report, err)
	}
	idx := slices.IndexFunc(report.Trials, func(tr AtomRepairTrial) bool { return tr.Score.ID == report.Winner })
	if idx < 0 || report.Trials[idx].Step != "subtotal" || report.Trials[idx].From != "integer.add@1.0.0" || report.Trials[idx].To != "integer.multiply@1.0.0" || report.Trials[idx].Score.Correct != 3 {
		t.Fatal(report)
	}
	f.Steps[0].Use = "integer.multiply@1.0.0"
	repaired := repairPlan(t, s, f)
	if !bytes.Equal(report.Document, repaired.Canonical()) || !bytes.Equal(doc, p.Canonical()) {
		t.Fatal("unexpected edit")
	}
	if bytes.Contains(artifact, []byte("validation0")) || bytes.Contains(artifact, []byte(`"expected"`)) {
		t.Fatal("fixture leaked")
	}
	frozen, err := OpenExperiment(s, artifact, report.ArtifactSHA256)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := frozen.Verify(t.Context(), holdout)
	if err != nil || ev.Status != "passed" || ev.Correct != 2 || ev.PlanSHA256 != repaired.Hash() {
		t.Fatal(ev, err)
	}
	if _, err := frozen.Verify(t.Context(), append(bytes.Clone(holdout), ' ')); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	t.Logf("baseline %d correct, %d wrong, %d failed; %s -> %s at %s passed %d/%d historical and %d/%d fresh cases", report.Incumbent.Correct, report.Incumbent.Wrong, report.Incumbent.Failed, report.Trials[idx].From, report.Trials[idx].To, report.Trials[idx].Step, report.Trials[idx].Score.Correct, report.Cases, ev.Correct, ev.Cases)
	slices.Reverse(spec.Contract.Allow)
	repeated, again, err := SearchAtomRepair(t.Context(), s, spec, doc, p.Hash(), history)
	if err != nil || !reflect.DeepEqual(report, repeated) || !bytes.Equal(artifact, again) {
		t.Fatal("allowlist order changed selection", err)
	}
	healthy, none, err := SearchAtomRepair(t.Context(), s, spec, report.Document, repaired.Hash(), history)
	if err != nil || healthy.Status != "healthy" || healthy.Document != nil || none != nil {
		t.Fatal(healthy, err)
	}
	// The holdout is independent of search. A contradictory unseen oracle
	// must fail review without reranking or silently training on it.
	holdout = split("holdout", 30, [4]int64{5, 7, 4, 0}, [4]int64{0, 9, 6, 6})
	spec.HoldoutSHA256 = chainDigest(holdout)
	next, art, err := SearchAtomRepair(t.Context(), s, spec, doc, p.Hash(), history)
	if err != nil || !bytes.Equal(next.Document, report.Document) {
		t.Fatal(next, err)
	}
	frozen, err = OpenExperiment(s, art, next.ArtifactSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if ev, err := frozen.Verify(t.Context(), holdout); err != nil || ev.Status != "not_passed" || ev.Correct != 1 || ev.Wrong != 1 {
		t.Fatal(ev, err)
	}
}

func TestSearchAtomRepairAbstainsAndPreflights(t *testing.T) {
	r := std.Registry()
	var calls atomic.Int64
	for i := 0; i <= MaxExperimentCandidates; i++ {
		spec := al.Spec{Name: "fixture.variant" + strconv.Itoa(i), Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
		if i == MaxExperimentCandidates {
			spec.Effect = al.Read
			spec.Capabilities = []string{"fixture.read"}
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			n := in["n"].(int64)
			if i == 0 {
				return n, nil
			}
			return n + 1, nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	s := r.Snapshot()
	_, spec, val, hold := experimentFixture(t)
	validation := experimentTestJSON(t, val)
	spec.ValidationSHA256 = chainDigest(validation)
	spec.HoldoutSHA256 = chainDigest(experimentTestJSON(t, hold))
	allow := []string{}
	for i := 0; i <= MaxExperimentCandidates; i++ {
		allow = append(allow, "fixture.variant"+strconv.Itoa(i)+"@1.0.0")
	}
	spec.Contract.Allow = allow[:3]
	f := al.New("echo", spec.Contract.Inputs)
	f.Outputs["result"] = f.Add("identity", allow[0], al.Args{"n": al.Ref("inputs.n")})
	p := repairPlan(t, s, f)
	for _, tc := range []struct {
		status string
		allow  []string
	}{
		{"ambiguous", allow[:3]},
		{"no_alternative", allow[:1]},
		{"no_alternative", []string{allow[0], "integer.parse_decimal@1.0.0", "text.trim@1.0.0"}},
	} {
		spec.Contract.Allow = tc.allow
		got, art, err := SearchAtomRepair(t.Context(), s, spec, p.Canonical(), p.Hash(), validation)
		if err != nil || got.Status != tc.status || got.Winner != "" || got.Document != nil || art != nil {
			t.Fatal(got, err)
		}
	}
	// A superficially better edit that still misses one historical case
	// cannot become a draft, even when the general experiment threshold is 2.
	spec.Contract.Allow = allow[:2]
	val.Cases[0].Expected["result"] = int64(0)
	validation = experimentTestJSON(t, val)
	spec.ValidationSHA256 = chainDigest(validation)
	if got, art, err := SearchAtomRepair(t.Context(), s, spec, p.Canonical(), p.Hash(), validation); err != nil || got.Status != "no_repair" || got.Trials[0].Score.Correct != 2 || art != nil {
		t.Fatal(got, err)
	}
	// Rejected pins, malformed input, unsafe alternatives and oversized
	// searches must not invoke even the original operation.
	calls.Store(0)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		ctx   context.Context
		pin   string
		allow []string
		data  []byte
		code  al.Code
	}{
		{t.Context(), "old", allow[:2], validation, al.Conflict},
		{t.Context(), p.Hash(), allow[:2], append(bytes.Clone(validation), ' '), al.Conflict},
		{t.Context(), p.Hash(), allow, validation, al.Denied},
		{canceled, p.Hash(), allow[:2], validation, al.Canceled},
		{t.Context(), p.Hash(), []string{allow[0], allow[0]}, validation, al.Invalid},
	} {
		spec.Contract.Allow = tc.allow
		got, art, err := SearchAtomRepair(tc.ctx, s, spec, p.Canonical(), tc.pin, tc.data)
		if !al.Is(err, tc.code) || got.Status != "" || art != nil || calls.Load() != 0 {
			t.Fatal(got, err, calls.Load())
		}
	}
	spec.Contract.Allow = allow[:MaxExperimentCandidates]
	f.Outputs["result"] = f.Add("next", allow[0], al.Args{"n": f.Outputs["result"]})
	p = repairPlan(t, s, f)
	if got, art, err := SearchAtomRepair(t.Context(), s, spec, p.Canonical(), p.Hash(), validation); !al.Is(err, al.Limit) || got.Status != "" || art != nil || calls.Load() != 0 {
		t.Fatal(got, err, calls.Load())
	}
	// Keep the bundle boundary explicit even if every nested operation is pure.
	bundle := experimentTestJSON(t, map[string]any{"schema": 1, "entry": json.RawMessage(p.Canonical()), "definitions": map[string]any{"example@1.0.0": json.RawMessage(p.Canonical())}})
	if _, _, err := SearchAtomRepair(t.Context(), s, spec, bundle, p.Hash(), validation); !al.Is(err, al.Invalid) || calls.Load() != 0 {
		t.Fatal(err)
	}
}
