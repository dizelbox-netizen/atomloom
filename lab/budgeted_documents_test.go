package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func budgetedTestBundle(t *testing.T, s al.Snapshot, entry al.Formula, defs map[string]al.Formula) ([]byte, *al.Plan) {
	t.Helper()
	b := textdsl.Bundle{Entry: entry, Definitions: defs}
	p, e := b.Compile(al.Compiler{Atoms: s})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(b.JSONDocument(p))
	if e != nil {
		t.Fatal(e)
	}
	return raw, p
}
func budgetedScanFixture(t *testing.T, s al.Snapshot) (BudgetedScoredExperimentSpec, []ExperimentCandidate, []byte, []byte, []byte) {
	t.Helper()
	ports := al.Ports{"rows": al.Records, "initial": al.Int}
	makeCandidate := func(id string, good bool) ExperimentCandidate {
		inner := al.New("reducer", al.Ports{"item": al.Object, "state": al.Int})
		next := al.Ref("inputs.state")
		if good {
			amount := inner.Add("amount", "object.get_int64@1.0.0", al.Args{"object": al.Ref("inputs.item"), "field": al.Value("amount")})
			next = inner.Add("next", "integer.add@1.0.0", al.Args{"left": next, "right": amount})
		}
		inner.Outputs["total"] = next
		f := al.New(id, ports)
		args := al.Args{"items": al.Ref("inputs.rows"), "state": al.Ref("inputs.initial")}
		f.Outputs["balances"] = f.Block("balances", "local.reducer@1.0.0", args, al.Control{Op: "scan"})
		f.Outputs["total"] = f.Block("total", "local.reducer@1.0.0", args, al.Control{Op: "fold"})
		raw, _ := budgetedTestBundle(t, s, f, map[string]al.Formula{"local.reducer@1.0.0": inner})
		return ExperimentCandidate{ID: id, SHA256: chainDigest(raw), Formula: raw}
	}
	candidates := []ExperimentCandidate{makeCandidate("exact", true), makeCandidate("unchanged", false)}
	in := al.Ports{"actual": al.Object, "expected": al.Object}
	helper := al.New("quality", in)
	read := func(k string) al.Expr {
		return helper.Add(k, "object.get_int64@1.0.0", al.Args{"object": al.Ref("inputs." + k), "field": al.Value("total")})
	}
	a, b := read("actual"), read("expected")
	equal := helper.Add("equal", "logic.equal_int64@1.0.0", al.Args{"a": a, "b": b})
	helper.Outputs["score"] = helper.Block("score", "integer.add@1.0.0", al.Args{"left": al.Value(int64(1)), "right": al.Value(int64(0)), "when": equal}, al.Control{Op: "if", Cases: map[string]string{"else": "integer.multiply@1.0.0"}})
	scorerEntry := al.New("score_bundle", in)
	val := scorerEntry.Add("quality", "local.quality@1.0.0", al.Args{"actual": al.Ref("inputs.actual"), "expected": al.Ref("inputs.expected")})
	scorerEntry.Outputs["score"] = scorerEntry.Add("score", "object.get_int64@1.0.0", al.Args{"object": val, "field": al.Value("score")})
	scorer, p := budgetedTestBundle(t, s, scorerEntry, map[string]al.Formula{"local.quality@1.0.0": helper})
	split := func(role string, at, initial int64) []byte {
		w := experimentSplit{Schema: 1, Dataset: "stocktake", Revision: "v1", Split: role}
		for i := int64(0); i < 2; i++ {
			seed := initial + i*10
			w.Cases = append(w.Cases, experimentCase{ID: fmt.Sprintf("%s-%d", role, i), Group: fmt.Sprintf("%s-%d", role, i), AsOfUnix: at + i,
				Input:    al.Inputs{"initial": seed, "rows": []any{al.Inputs{"amount": int64(2)}, al.Inputs{"amount": int64(3)}}},
				Expected: al.Inputs{"balances": []any{seed + 2, seed + 5}, "total": seed + 5}})
		}
		return experimentTestJSON(t, w)
	}
	validation, holdout := split("validation", 90, 10), split("holdout", 100, 50)
	spec := ScoredExperimentSpec{Schema: 1, Dataset: "stocktake", Revision: "v1", ValidationSHA256: chainDigest(validation), HoldoutSHA256: chainDigest(holdout), CutoffUnix: 100, ValidationMinMean: 1, HoldoutMinMean: 1,
		Contract: DraftContract{Description: "Synthetic prefix balances", Inputs: ports, Outputs: al.Ports{"balances": al.Array, "total": al.Int}, Allow: []string{"object.get_int64@1.0.0", "integer.add@1.0.0"}},
		Scorer:   ExperimentScorer{SHA256: chainDigest(scorer), PlanSHA256: p.Hash(), Allow: []string{"object.get_int64@1.0.0", "logic.equal_int64@1.0.0", "integer.add@1.0.0", "integer.multiply@1.0.0"}}}
	wide := ExperimentResourceBudget{MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter}
	return BudgetedScoredExperimentSpec{spec, wide, wide}, candidates, scorer, validation, holdout
}
func TestBudgetedPortableScanCandidateAndNestedScorer(t *testing.T) {
	s := std.Registry().Snapshot()
	spec, candidates, scorer, validation, holdout := budgetedScanFixture(t, s)
	p, e := CompileBudgetedExperimentDocument(t.Context(), s, spec.Experiment.Contract, candidates[0].Formula)
	if e != nil {
		t.Fatal(e)
	}
	out, e := p.Execute(t.Context(), al.Inputs{"initial": int64(10), "rows": []any{al.Inputs{"amount": int64(2)}, al.Inputs{"amount": int64(3)}}}, al.Limits{})
	want := al.Inputs{"balances": []any{int64(12), int64(15)}, "total": int64(15)}
	if e != nil || !reflect.DeepEqual(out, want) {
		t.Fatal(out, e)
	}
	r, artifact, e := SelectBudgetedScoredExperiment(t.Context(), s, spec, candidates, scorer, validation)
	if e != nil || r.Winner != "exact" || r.Status != "selected" || r.Scores[0].TotalScore != 2 || r.Scores[1].TotalScore != 0 {
		t.Fatal(r, e)
	}
	var a budgetedExperimentArtifact
	if e = json.Unmarshal(artifact, &a); e != nil {
		t.Fatal(e)
	}
	if !bytes.Contains(a.Winner, []byte(`"definitions"`)) || !bytes.Contains(a.Scorer, []byte(`"definitions"`)) {
		t.Fatal("nested definitions dropped")
	}
	if bytes.Contains(artifact, []byte("validation-0")) {
		t.Fatal("case values leaked")
	}
	if _, e = OpenBudgetedScoredExperiment(s, artifact, chainDigest(append(bytes.Clone(artifact), ' '))); !al.Is(e, al.Conflict) {
		t.Fatal("wrong artifact pin", e)
	}
	f, e := OpenBudgetedScoredExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Verify(t.Context(), append(bytes.Clone(holdout), ' ')); !al.Is(e, al.Conflict) {
		t.Fatal("wrong holdout pin", e)
	}
	h, e := f.Verify(t.Context(), holdout)
	if e != nil || h.Winner != "exact" || h.Status != "passed" || h.TotalScore != 2 || h.PlanSHA256 != p.Hash() {
		t.Fatal(h, e)
	}
	if _, e = f.Verify(t.Context(), validation); !al.Is(e, al.Conflict) {
		t.Fatal("validation reused as holdout", e)
	}
}
func TestBudgetedPortableBundleStrictRefusals(t *testing.T) {
	reg := std.Registry()
	calls := 0
	for _, desc := range []al.Spec{
		{Name: "test.bundle_read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Read, Capabilities: []string{"test.read"}},
		{Name: "test.bundle_unlisted", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
	} {
		if e := reg.Register(al.Func{Descriptor: desc, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }}); e != nil {
			t.Fatal(e)
		}
	}
	s := reg.Snapshot()
	spec, candidates, scorer, validation, _ := budgetedScanFixture(t, s)
	src := candidates[0].Formula
	type wire struct {
		Schema      int                        `json:"schema"`
		Entry       json.RawMessage            `json:"entry"`
		Definitions map[string]json.RawMessage `json:"definitions"`
	}
	modified := func(key string, f al.Formula) []byte {
		var w wire
		if e := json.Unmarshal(src, &w); e != nil {
			t.Fatal(e)
		}
		w.Definitions[key] = experimentTestJSON(t, f)
		return experimentTestJSON(t, w)
	}
	empty := al.New("unreachable", al.Ports{})
	empty.Outputs["value"] = al.Value(int64(1))
	use := func(op string) al.Formula {
		f := al.New("unreachable", al.Ports{})
		f.Outputs["value"] = f.Add("value", op, al.Args{})
		return f
	}
	alt := al.New("unreachable", al.Ports{})
	alt.Outputs["value"] = alt.Block("v", "integer.add@1.0.0", al.Args{"left": al.Value(int64(1)), "right": al.Value(int64(2)), "when": al.Value(true)}, al.Control{Op: "if", Cases: map[string]string{"else": "test.bundle_unlisted@1.0.0"}})
	many := al.New("unreachable", al.Ports{})
	for i := 0; i < 257; i++ {
		many.Add(fmt.Sprintf("s%d", i), "integer.add@1.0.0", al.Args{"left": al.Value(int64(1)), "right": al.Value(int64(2))})
	}
	many.Outputs["value"] = al.Value(int64(1))
	malformed := map[string][]byte{
		"native-shadow":         modified("integer.add@1.0.0", empty),
		"unreachable-read":      modified("local.unused@1.0.0", use("test.bundle_read@1.0.0")),
		"unreachable-unlisted":  modified("local.unused@1.0.0", use("test.bundle_unlisted@1.0.0")),
		"unreachable-unknown":   modified("local.unused@1.0.0", use("local.missing@1.0.0")),
		"unreachable-alt":       modified("local.unused@1.0.0", alt),
		"unreachable-oversteps": modified("local.unused@1.0.0", many),
		"duplicate":             bytes.Replace(src, []byte(`"schema":1`), []byte(`"schema":1,"schema":1`), 1),
		"extra":                 append(bytes.Clone(src[:len(src)-1]), []byte(`,"path":"/no"`)...),
		"invalid-unicode":       bytes.Replace(src, []byte(`"reducer"`), []byte(`"\ud800"`), 1),
	}
	malformed["extra"] = append(malformed["extra"], '}')
	for name, raw := range malformed {
		t.Run(name, func(t *testing.T) {
			bad := append([]ExperimentCandidate(nil), candidates...)
			bad[0].Formula = raw
			bad[0].SHA256 = chainDigest(raw)
			r, b, e := SelectBudgetedScoredExperiment(t.Context(), s, spec, bad, scorer, validation)
			if e == nil || len(b) != 0 || r.Winner != "" || calls != 0 {
				t.Fatal("admitted malformed bundle", e, calls)
			}
		})
	}
	// An unused benign definition is checked at import/compile and omitted
	// from portable frozen execution. It may not be injected into a frozen
	// artifact with a newly computed digest because canonical equality fails.
	good := modified("local.unused@1.0.0", empty)
	p, e := CompileBudgetedExperimentDocument(t.Context(), s, spec.Experiment.Contract, good)
	if e != nil {
		t.Fatal(e)
	}
	frozen, e := budgetedPortable(p)
	if e != nil || bytes.Contains(frozen, []byte("local.unused")) {
		t.Fatal("unused definition leaked", e)
	}
	r, a, e := SelectBudgetedScoredExperiment(t.Context(), s, spec, candidates, scorer, validation)
	if e != nil || r.Winner != "exact" {
		t.Fatal(e)
	}
	var art budgetedExperimentArtifact
	if e = json.Unmarshal(a, &art); e != nil {
		t.Fatal(e)
	}
	art.Winner = good
	changed := experimentTestJSON(t, art)
	if _, e = OpenBudgetedScoredExperiment(s, changed, chainDigest(changed)); !al.Is(e, al.Conflict) {
		t.Fatal("nonportable repinned artifact admitted", e)
	}
}
func TestBudgetedPortableLegacyFlatCanonicalUnchanged(t *testing.T) {
	s := std.Registry().Snapshot()
	b, c, sc, val, hold := scoredTriageFixture(t, s)
	v, h := experimentTestJSON(t, val), experimentTestJSON(t, hold)
	b.ValidationSHA256 = chainDigest(v)
	b.HoldoutSHA256 = chainDigest(h)
	wide := ExperimentResourceBudget{MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter, MaxBudgetedExperimentCounter}
	spec := BudgetedScoredExperimentSpec{b, wide, wide}
	r, a, e := SelectBudgetedScoredExperiment(t.Context(), s, spec, c, sc, v)
	if e != nil || r.Winner != "conservative" {
		t.Fatal(r, e)
	}
	var art budgetedExperimentArtifact
	if e = json.Unmarshal(a, &art); e != nil {
		t.Fatal(e)
	}
	p, e := (al.Compiler{Atoms: s}).CompileJSON(c[1].Formula)
	if e != nil {
		t.Fatal(e)
	}
	q, e := (al.Compiler{Atoms: s}).CompileJSON(sc)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(art.Winner, p.Canonical()) || !bytes.Equal(art.Scorer, q.Canonical()) {
		t.Fatal("legacy canonical artifact changed")
	}
}
