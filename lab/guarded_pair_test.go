package lab

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

const (
	guardedAdd = "integer.add@1.0.0"
	guardedMul = "integer.multiply@1.0.0"
)

func guardedExample(id string, when bool, left, right, expected int64) Scenario {
	return Scenario{
		ID: id, Family: "family-" + id,
		Input:    al.Inputs{"when": when, "left": left, "right": right},
		Expected: al.Inputs{"result": expected},
	}
}

func guardedFixture() (GuardedPairGoal, []Scenario, []Scenario, []Scenario) {
	g := GuardedPairGoal{Left: al.Int, Right: al.Int, Output: al.Int, Allow: []string{guardedMul, guardedAdd}, MaxCandidates: 16}
	train := []Scenario{guardedExample("training-add", true, 3, 4, 7), guardedExample("training-mul", false, 3, 4, 12)}
	valid := []Scenario{guardedExample("validation-add", true, 5, 6, 11), guardedExample("validation-mul", false, 5, 6, 30)}
	holdout := []Scenario{
		guardedExample("holdout-add-skips-overflowing-mul", true, math.MaxInt64-4, 2, math.MaxInt64-2),
		guardedExample("holdout-mul-skips-overflowing-add", false, math.MaxInt64, 1, math.MaxInt64),
	}
	return g, train, valid, holdout
}

func TestGuardedPairSynthesisAndLazyNativeHoldout(t *testing.T) {
	ctx := context.Background()
	goal, train, valid, holdout := guardedFixture()
	s := std.Registry().Snapshot()
	draft, err := SynthesizeGuardedPair(ctx, s, goal, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	if draft.TrueOperation != guardedAdd || draft.FalseOperation != guardedMul ||
		draft.LeftPort != "left" || draft.RightPort != "right" || draft.Candidates != 1 ||
		len(draft.Document.Steps) != 1 || draft.Document.Steps[0].Control.Op != "if" {
		t.Fatalf("unexpected guarded draft: %+v", draft)
	}
	reordered := goal
	reordered.Allow = slices.Clone(goal.Allow)
	slices.Reverse(reordered.Allow)
	again, err := SynthesizeGuardedPair(ctx, s, reordered, train, valid)
	if err != nil || again.PlanHash != draft.PlanHash || again.CatalogHash != draft.CatalogHash {
		t.Fatalf("input allowlist order changed the choice: %+v %v", again, err)
	}
	raw, pin, err := FreezeGuardedPair(s, goal, draft)
	if err != nil {
		t.Fatal(err)
	}
	rawAgain, pinAgain, err := FreezeGuardedPair(s, reordered, again)
	if err != nil || !bytes.Equal(raw, rawAgain) || pin != pinAgain {
		t.Fatal("freeze was not reproducible:", err)
	}
	for _, private := range []string{"training-add", "validation-mul", "family-", `"examples"`} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("artifact exposed raw selection examples")
		}
	}
	frozen, err := OpenGuardedPair(s, raw, pin)
	if err != nil {
		t.Fatal(err)
	}
	// Prove that both other arms would actually fail for the holdout input,
	// rather than merely using a convenient value that lets both succeed.
	compiler := al.Compiler{Atoms: s}
	for i, key := range []string{guardedMul, guardedAdd} {
		args := al.Inputs{"left": holdout[i].Input["left"], "right": holdout[i].Input["right"]}
		if _, err := compiler.Invoke(ctx, key, args, al.Limits{}); !al.Is(err, al.Invalid) {
			t.Fatalf("unselected branch %d must overflow, got %v", i, err)
		}
	}
	for _, suffix := range []string{"one", "two"} {
		t.Run(suffix, func(t *testing.T) {
			t.Parallel() // The verified plan and split identity are shared and immutable.
			report, err := frozen.Verify(ctx, holdout)
			if err != nil || report.Cases != 2 || report.Correct != 2 || report.Wrong != 0 || report.Missing != 0 || report.Violations != 0 {
				t.Fatalf("unexpected holdout outcome: %+v %v", report, err)
			}
		})
	}
	// Projecting the exact same operand tuple from both modes into the old
	// two-input pair gives contradictory required outputs for one function.
	project := func(set []Scenario) []Scenario {
		out := slices.Clone(set)
		for i := range out {
			out[i].Input = al.Inputs{"left": out[i].Input["left"], "right": out[i].Input["right"]}
		}
		return out
	}
	if _, err := SynthesizePair(ctx, s,
		PairGoal{Left: al.Int, Right: al.Int, Output: al.Int, Allow: goal.Allow, MaxDepth: 1, MaxCandidates: 16},
		project(train), project(valid)); !al.Is(err, al.Unavailable) {
		t.Fatal("old pair unexpectedly represented a Boolean-dependent goal:", err)
	}
}

func TestGuardedPairLimitsAndNoAuthority(t *testing.T) {
	ctx := context.Background()
	goal, train, valid, _ := guardedFixture()
	s := std.Registry().Snapshot()
	// Reverse the role of the commands. The successful ordered pair is third
	// after the old role's two port orientations have been ruled out.
	for _, set := range [][]Scenario{train, valid} {
		for i, ex := range set {
			l, r := ex.Input["left"].(int64), ex.Input["right"].(int64)
			if ex.Input["when"].(bool) {
				set[i].Expected = al.Inputs{"result": l * r}
			} else {
				set[i].Expected = al.Inputs{"result": l + r}
			}
		}
	}
	goal.MaxCandidates = 2
	if _, err := SynthesizeGuardedPair(ctx, s, goal, train, valid); !al.Is(err, al.Limit) {
		t.Fatal("candidate budget must distinguish a truncated search:", err)
	}
	goal.MaxCandidates = 3
	got, err := SynthesizeGuardedPair(ctx, s, goal, train, valid)
	if err != nil || got.Candidates != 3 || got.TrueOperation != guardedMul {
		t.Fatal(got, err)
	}
	short := slices.Clone(train)
	short[1] = guardedExample("training-true-only", true, 4, 4, 16)
	if _, err := SynthesizeGuardedPair(ctx, s, goal, short, valid); !al.Is(err, al.Invalid) {
		t.Fatal("single-branch selection was accepted:", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := SynthesizeGuardedPair(canceled, s, goal, train, valid); !al.Is(err, al.Canceled) {
		t.Fatal(err)
	}
	goal.MaxCandidates = maxGuardedPairCandidates + 1
	if _, err := SynthesizeGuardedPair(ctx, s, goal, train, valid); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}

	r := std.Registry()
	var invoked bool
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.effect", Version: "1.0.0",
			Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { invoked = true; return int64(0), nil },
	}); err != nil {
		t.Fatal(err)
	}
	goal.MaxCandidates = 4
	goal.Allow = []string{guardedAdd, guardedMul, "fixture.effect@1.0.0"}
	if _, err := SynthesizeGuardedPair(ctx, r.Snapshot(), goal, train, valid); !al.Is(err, al.Denied) || invoked {
		t.Fatal("effectful descriptor was not denied before execution:", err)
	}
}

func TestGuardedPairArtifactRejectsTamperAndHoldoutOverlap(t *testing.T) {
	ctx := context.Background()
	goal, train, valid, holdout := guardedFixture()
	s := std.Registry().Snapshot()
	draft, err := SynthesizeGuardedPair(ctx, s, goal, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	raw, pin, err := FreezeGuardedPair(s, goal, draft)
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := OpenGuardedPair(s, raw, pin)
	if err != nil {
		t.Fatal(err)
	}
	for i, mutate := range []func(*Scenario){
		func(ex *Scenario) { ex.ID = train[0].ID },
		func(ex *Scenario) { ex.Family = valid[0].Family },
		func(ex *Scenario) { ex.Input = train[0].Input },
	} {
		cases := slices.Clone(holdout)
		mutate(&cases[0])
		if _, err := frozen.Verify(ctx, cases); !al.Is(err, al.Conflict) {
			t.Fatalf("overlap %d did not fail closed: %v", i, err)
		}
	}
	wrong := slices.Clone(holdout)
	wrong[0].Expected = al.Inputs{"result": int64(0)}
	if m, err := frozen.Verify(ctx, wrong); err != nil || m.Correct != 1 || m.Wrong != 1 {
		t.Fatalf("wrong answer must be reported without re-synthesis: %+v %v", m, err)
	}
	for _, badPin := range []string{strings.ToUpper(pin), "0" + pin[1:len(pin)-1], strings.Repeat("f", 64)} {
		if _, err := OpenGuardedPair(s, raw, badPin); !al.Is(err, al.Conflict) {
			t.Fatal("untrusted pin accepted:", err)
		}
	}
	for _, tc := range []struct {
		old, next string
		code      al.Code
	}{
		{`"type":"guarded_pair"`, `"type":"guarded_pair","extra":true`, al.Invalid},
		{`"type":"guarded_pair"`, `"type":"guarded_pair","type":"guarded_pair"`, al.Invalid},
		{`"candidates":1`, `"candidates":2`, al.Conflict},
		{`"op":"if"`, `"op":"assert"`, al.Invalid},
		{`"ref":"inputs.left"`, `"ref":"inputs.right"`, al.Conflict},
		{`"left_port":"left"`, `"left_port":"right"`, al.Conflict},
	} {
		bad := bytes.Replace(raw, []byte(tc.old), []byte(tc.next), 1)
		if bytes.Equal(bad, raw) {
			t.Fatal("mutation did not change fixture:", tc.old)
		}
		if _, err := OpenGuardedPair(s, bad, chainDigest(bad)); !al.Is(err, tc.code) {
			t.Fatalf("tamper %s: wanted %s, got %v", tc.old, tc.code, err)
		}
	}
	if _, err := OpenGuardedPair(s, make([]byte, MaxGuardedPairArtifactBytes+1), pin); !al.Is(err, al.Limit) {
		t.Fatal("oversize artifact was not rejected:", err)
	}
}
