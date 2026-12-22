package lab

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func experimentTestJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func experimentFixture(t *testing.T) ([]ExperimentCandidate, ExperimentSpec, experimentSplit, experimentSplit) {
	t.Helper()
	io := al.Ports{"n": al.Int}
	spec := ExperimentSpec{Schema: 1, Dataset: "scanner", Revision: "v1", CutoffUnix: 100, MinCorrect: 2,
		Contract: DraftContract{Description: "Calibrate crate scanner", Inputs: io, Outputs: al.Ports{"result": al.Int},
			Allow: []string{"integer.multiply@1.0.0", "integer.add@1.0.0"}}}
	makeSplit := func(split string, cases ...[2]int64) experimentSplit {
		at := int64(90)
		if split == "holdout" {
			at = 100
		}
		x := experimentSplit{Schema: 1, Dataset: spec.Dataset, Revision: spec.Revision, Split: split}
		for i, pair := range cases {
			id := split + string(rune('a'+i))
			x.Cases = append(x.Cases, experimentCase{ID: id, Group: id, AsOfUnix: at + int64(i),
				Input: al.Inputs{"n": pair[0]}, Expected: al.Inputs{"result": pair[1]}})
		}
		return x
	}
	val := makeSplit("validation", [2]int64{0, 1}, [2]int64{1, 2}, [2]int64{3, 4})
	hold := makeSplit("holdout", [2]int64{4, 5}, [2]int64{5, 10}, [2]int64{6, 12})
	var candidates []ExperimentCandidate
	for _, tc := range []struct {
		id, atom string
		n        int64
	}{{"unchanged", "", 0}, {"double", "integer.multiply@1.0.0", 2}, {"add-one", "integer.add@1.0.0", 1}} {
		f := al.New(tc.id, io)
		result := al.Ref("inputs.n")
		if tc.atom != "" {
			result = f.Add("calibrated", tc.atom, al.Args{"left": al.Ref("inputs.n"), "right": al.Value(tc.n)})
		}
		f.Outputs["result"] = result
		raw := experimentTestJSON(t, f)
		candidates = append(candidates, ExperimentCandidate{tc.id, chainDigest(raw), raw})
	}
	return candidates, spec, val, hold
}

func TestExperimentCommitsValidationAndNeverReRanksHoldout(t *testing.T) {
	ctx := t.Context()
	s := std.Registry().Snapshot()
	candidates, spec, val, hold := experimentFixture(t)
	validation, holdout := experimentTestJSON(t, val), experimentTestJSON(t, hold)
	spec.ValidationSHA256, spec.HoldoutSHA256 = chainDigest(validation), chainDigest(holdout)
	r, artifact, e := SelectExperiment(ctx, s, spec, candidates, validation)
	if e != nil || r.Status != "selected" || r.Winner != "add-one" || len(r.Scores) != 3 {
		t.Fatalf("bad selection %#v %v", r, e)
	}
	for i, want := range []int{3, 1, 0} {
		if x := r.Scores[i]; x.Correct != want || x.Wrong != 3-want || x.Failed != 0 {
			t.Fatalf("bad score %#v", x)
		}
	}
	if bytes.Contains(artifact, []byte("validationa")) || bytes.Contains(artifact, []byte(`"expected"`)) {
		t.Fatal("raw fixture exposed")
	}
	r2, artifact2, e := SelectExperiment(ctx, s, spec, []ExperimentCandidate{candidates[2], candidates[0], candidates[1]}, validation)
	if e != nil || !reflect.DeepEqual(r, r2) || !bytes.Equal(artifact, artifact2) {
		t.Fatal("selection depends on candidate order")
	}
	frozen, e := OpenExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	ev, e := frozen.Verify(ctx, holdout)
	if e != nil || ev.Status != "not_passed" || ev.Winner != "add-one" || ev.Correct != 1 || ev.Wrong != 2 || ev.Failed != 0 {
		t.Fatalf("unexpected holdout %#v %v", ev, e)
	}
	if _, e = frozen.Verify(ctx, append(bytes.Clone(holdout), ' ')); !al.Is(e, al.Conflict) {
		t.Fatalf("changed holdout accepted: %v", e)
	}
	for i := range hold.Cases {
		hold.Cases[i].Expected["result"] = int64(5 + i)
	}
	holdout = experimentTestJSON(t, hold)
	spec.HoldoutSHA256 = chainDigest(holdout)
	_, artifact, e = SelectExperiment(ctx, s, spec, candidates, validation)
	if e != nil {
		t.Fatal(e)
	}
	frozen, e = OpenExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	ev, e = frozen.Verify(ctx, holdout)
	if e != nil || ev.Status != "passed" || ev.Correct != 3 {
		t.Fatalf("expected confirmed holdout %#v %v", ev, e)
	}
}

func TestExperimentRejectsOverlapAndAbstainsOnTies(t *testing.T) {
	ctx := t.Context()
	s := std.Registry().Snapshot()
	candidates, spec, val, hold := experimentFixture(t)
	hold.Cases[0].Group = val.Cases[0].Group
	validation, holdout := experimentTestJSON(t, val), experimentTestJSON(t, hold)
	spec.ValidationSHA256, spec.HoldoutSHA256 = chainDigest(validation), chainDigest(holdout)
	_, artifact, e := SelectExperiment(ctx, s, spec, candidates, validation)
	if e != nil {
		t.Fatal(e)
	}
	frozen, e := OpenExperiment(s, artifact, chainDigest(artifact))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = frozen.Verify(ctx, holdout); !al.Is(e, al.Conflict) {
		t.Fatalf("group overlap accepted: %v", e)
	}
	twin := candidates[2]
	twin.ID = "other"
	r, artifact, e := SelectExperiment(ctx, s, spec, append(candidates, twin), validation)
	if e != nil || r.Status != "ambiguous" || r.Winner != "" || artifact != nil {
		t.Fatalf("tie selected %#v %v", r, e)
	}
	candidates[2].Formula = append(bytes.Clone(candidates[2].Formula), ' ')
	if _, _, e := SelectExperiment(ctx, s, spec, candidates, validation); !al.Is(e, al.Conflict) {
		t.Fatalf("stale candidate accepted: %v", e)
	}
}
