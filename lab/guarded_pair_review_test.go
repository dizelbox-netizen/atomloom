package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func receiptHoldout(t *testing.T, examples []Scenario) []byte {
	t.Helper()
	rows := make([]al.Inputs, 0, len(examples))
	for _, ex := range examples {
		rows = append(rows, al.Inputs{"case_id": ex.ID, "family": ex.Family, "input": ex.Input, "expected": ex.Expected})
	}
	raw, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func receiptCountingSnapshot(t *testing.T, calls *atomic.Int64, changed bool) al.Snapshot {
	t.Helper()
	native := std.Registry().Snapshot()
	compiler := al.Compiler{Atoms: native}
	var r al.Registry
	for _, key := range []string{guardedAdd, guardedMul} {
		spec, _ := native.Lookup(key)
		if changed {
			spec.Inputs = al.Ports{"first": al.Int, "second": al.Int}
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return compiler.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return r.Snapshot()
}

func TestGuardedPairReceiptBindsExactEvaluationAndInspectDoesNotInvoke(t *testing.T) {
	ctx := context.Background()
	g, train, valid, holdout := guardedFixture()
	var calls atomic.Int64
	s := receiptCountingSnapshot(t, &calls, false)
	d, err := SynthesizeGuardedPair(ctx, s, g, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	artifact, artifactPin, err := FreezeGuardedPair(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	review, err := OpenGuardedPairReview(s, artifact, artifactPin)
	if err != nil || calls.Load() != 0 {
		t.Fatalf("open used the evaluator: %d calls, %v", calls.Load(), err)
	}
	holdoutRaw := receiptHoldout(t, holdout)
	raw, pin, metrics, err := review.VerifyReceipt(ctx, holdoutRaw)
	if err != nil || metrics.Correct != 2 || pin != chainDigest(raw) || calls.Load() != 2 {
		t.Fatalf("expected exactly two successful native calls: %+v, %d calls, %v", metrics, calls.Load(), err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil || len(wire) != 7 ||
		wire["holdout_sha256"] != chainDigest(holdoutRaw) || wire["artifact_sha256"] != artifactPin ||
		wire["plan_sha256"] != d.PlanHash || bytes.Contains(raw, []byte("9223372036854775807")) ||
		bytes.Contains(raw, []byte("holdout-add")) {
		t.Fatalf("unexpected receipt metadata: %#v (%v)", wire, err)
	}
	calls.Store(0)
	view, err := InspectGuardedPairReceipt(s, artifact, artifactPin, raw, pin)
	if err != nil || calls.Load() != 0 || view.ReceiptSHA256 != pin ||
		view.Receipt.HoldoutSHA256 != chainDigest(holdoutRaw) || view.Receipt.Correct != 2 {
		t.Fatalf("unexpected read-only inspection: %+v, %d calls, %v", view, calls.Load(), err)
	}
	doc, err := al.Parse([]byte(view.Canonical))
	if err != nil || len(doc.Steps) != 1 || doc.Steps[0].Control.Op != "if" {
		t.Fatalf("returned text was not the reconstructed plan: %v", err)
	}
	withWhitespace := append(bytes.Clone(holdoutRaw), '\n')
	differentRaw, differentPin, _, err := review.VerifyReceipt(ctx, withWhitespace)
	if err != nil || differentPin == pin || bytes.Equal(raw, differentRaw) ||
		!bytes.Contains(differentRaw, []byte(chainDigest(withWhitespace))) {
		t.Fatal("receipt did not bind the exact holdout bytes:", err)
	}
}

func TestGuardedPairReceiptRejectsForgedAndStaleBindings(t *testing.T) {
	ctx := context.Background()
	g, train, valid, holdout := guardedFixture()
	s := std.Registry().Snapshot()
	d, err := SynthesizeGuardedPair(ctx, s, g, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	artifact, artifactPin, err := FreezeGuardedPair(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	review, err := OpenGuardedPairReview(s, artifact, artifactPin)
	if err != nil {
		t.Fatal(err)
	}
	raw, pin, _, err := review.VerifyReceipt(ctx, receiptHoldout(t, holdout))
	if err != nil {
		t.Fatal(err)
	}
	// A genuine second freeze selects the exact same plan from different
	// selection provenance; a receipt for the first must not attach to it.
	train[0].ID = "different-selection-case-id"
	other, err := SynthesizeGuardedPair(ctx, s, g, train, valid)
	if err != nil || other.PlanHash != d.PlanHash {
		t.Fatal("test needs another freeze of the same plan:", err)
	}
	otherArtifact, otherPin, err := FreezeGuardedPair(s, g, other)
	if err != nil || otherPin == artifactPin {
		t.Fatal("test needs genuinely different artifact bytes:", err)
	}
	var changedCalls atomic.Int64
	changed := receiptCountingSnapshot(t, &changedCalls, true)
	for _, tc := range []struct {
		name            string
		snapshot        al.Snapshot
		artifact, entry []byte
		artifactPin     string
		receiptPin      string
	}{
		{"wrong artifact pin", s, artifact, raw, strings.Repeat("0", 64), pin},
		{"wrong receipt pin", s, artifact, raw, artifactPin, strings.Repeat("0", 64)},
		{"changed artifact bytes", s, append(bytes.Clone(artifact), '\n'), raw, artifactPin, pin},
		{"changed receipt bytes", s, artifact, append(bytes.Clone(raw), '\n'), artifactPin, pin},
		{"different freeze of same plan", s, otherArtifact, raw, otherPin, pin},
		{"changed catalog", changed, artifact, raw, artifactPin, pin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if view, err := InspectGuardedPairReceipt(tc.snapshot, tc.artifact, tc.artifactPin, tc.entry, tc.receiptPin); !al.Is(err, al.Conflict) || view != (GuardedPairReceiptView{}) {
				t.Fatalf("stale evidence returned a view: %+v, %v", view, err)
			}
		})
	}
	if changedCalls.Load() != 0 {
		t.Fatal("inspect invoked handlers in changed catalog")
	}
	for _, tc := range []struct {
		old, next string
		code      al.Code
	}{
		{`"correct":2`, `"correct":1`, al.Invalid},
		{`"correct":2`, `"correct":2,"timing":1`, al.Invalid},
		{`"correct":2`, `"correct":2,"correct":2`, al.Invalid},
		{`"correct":2`, `"correct":2.0`, al.Invalid},
		{`"cases":2`, `"cases":25`, al.Invalid},
		{d.PlanHash, strings.Repeat("a", 64), al.Conflict},
		{`"holdout_sha256":"`, `"holdout_sha256":"A`, al.Invalid},
	} {
		bad := bytes.Replace(raw, []byte(tc.old), []byte(tc.next), 1)
		if bytes.Equal(raw, bad) {
			t.Fatal("test did not change receipt")
		}
		if _, err := InspectGuardedPairReceipt(s, artifact, artifactPin, bad, chainDigest(bad)); !al.Is(err, tc.code) {
			t.Fatalf("tamper %s: expected %s, got %v", tc.old, tc.code, err)
		}
	}
	noncanonical := append(bytes.Clone(raw), '\n')
	if _, err := InspectGuardedPairReceipt(s, artifact, artifactPin, noncanonical, chainDigest(noncanonical)); !al.Is(err, al.Invalid) {
		t.Fatal("pinned noncanonical receipt passed:", err)
	}
	huge := make([]byte, MaxGuardedPairReceiptBytes+1)
	if _, err := InspectGuardedPairReceipt(s, artifact, artifactPin, huge, chainDigest(huge)); !al.Is(err, al.Limit) {
		t.Fatal("oversize receipt passed:", err)
	}
}

func TestGuardedPairReceiptNeverIssuedForFailedOrLeakingHoldout(t *testing.T) {
	ctx := context.Background()
	g, train, valid, holdout := guardedFixture()
	var calls atomic.Int64
	s := receiptCountingSnapshot(t, &calls, false)
	d, err := SynthesizeGuardedPair(ctx, s, g, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	artifact, artifactPin, err := FreezeGuardedPair(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	review, err := OpenGuardedPairReview(s, artifact, artifactPin)
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	exact := receiptHoldout(t, holdout)
	for _, tc := range []struct {
		raw  []byte
		code al.Code
	}{
		{receiptHoldout(t, train), al.Conflict},
		{bytes.Replace(exact, []byte(`"when": true`), []byte(`"when": true,"when": true`), 1), al.Invalid},
		{bytes.Replace(exact, []byte(`"right": 1`), []byte(`"right": 1.0`), 1), al.Invalid},
		{make([]byte, MaxGuardedPairHoldoutBytes+1), al.Limit},
	} {
		if raw, pin, _, err := review.VerifyReceipt(ctx, tc.raw); !al.Is(err, tc.code) || raw != nil || pin != "" || calls.Load() != 0 {
			t.Fatalf("invalid holdout unexpectedly scored, issued or accepted: %s %q %v", raw, pin, err)
		}
	}
	holdout[0].Expected = al.Inputs{"result": int64(0)}
	if raw, pin, m, err := review.VerifyReceipt(ctx, receiptHoldout(t, holdout)); err != nil || raw != nil ||
		pin != "" || m.Correct != 1 || m.Wrong != 1 {
		t.Fatalf("well-formed failing suite should get metrics but no receipt: %s %q %+v %v", raw, pin, m, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	calls.Store(0)
	if raw, pin, _, err := review.VerifyReceipt(canceled, exact); !al.Is(err, al.Canceled) || raw != nil ||
		pin != "" || calls.Load() != 0 {
		t.Fatalf("canceled verification must not issue a receipt: %s %q %v", raw, pin, err)
	}
}
