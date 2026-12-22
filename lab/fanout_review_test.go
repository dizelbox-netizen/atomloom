package lab

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func countingFanoutReviewSnapshot(t *testing.T, goal FanoutGoal, calls *atomic.Int64, changed bool) al.Snapshot {
	t.Helper()
	stock := std.Registry().Snapshot()
	c := al.Compiler{Atoms: stock}
	var r al.Registry
	for _, key := range goal.Allow {
		spec, ok := stock.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if changed && key == "time.interval_intersection@1.0.0" {
			spec.Inputs = al.Ports{"first": al.Records, "second": al.Records}
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return c.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return r.Snapshot()
}

func TestFanoutReceiptExactDetachedVerificationAndInspect(t *testing.T) {
	ctx := context.Background()
	g, train, validation, holdout := stockFanoutExamples()
	var calls atomic.Int64
	s := countingFanoutReviewSnapshot(t, g, &calls, false)
	d, err := SynthesizeFanout(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	artifact, artifactPin, err := FreezeFanout(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenFanoutReview(s, artifact, artifactPin)
	if err != nil || calls.Load() != 0 {
		t.Fatalf("open invoked handlers or failed: calls=%d err=%v", calls.Load(), err)
	}
	holdoutRaw := receiptHoldout(t, holdout)
	raw, pin, m, err := r.VerifyReceipt(ctx, holdoutRaw)
	if err != nil || m.Correct != 4 || calls.Load() != 12 || pin != chainDigest(raw) {
		t.Fatalf("expected exact stock oracle verification: %+v, %d calls, %v", m, calls.Load(), err)
	}
	want := fmt.Sprintf(`{"schema":1,"type":"fanout_receipt","artifact_sha256":"%s","plan_sha256":"%s","holdout_sha256":"%s","cases":4,"correct":4}`,
		artifactPin, d.PlanHash, chainDigest(holdoutRaw))
	if string(raw) != want {
		t.Fatalf("wrong canonical receipt or unexpected leaked data: %s", raw)
	}
	calls.Store(0)
	view, err := InspectFanoutReceipt(s, artifact, artifactPin, raw, pin)
	if err != nil || calls.Load() != 0 || view.ReceiptSHA256 != pin ||
		view.Receipt.HoldoutSHA256 != chainDigest(holdoutRaw) || view.Receipt.ArtifactSHA256 != artifactPin ||
		view.Receipt.PlanSHA256 != d.PlanHash || view.Receipt.Cases != 4 || view.Receipt.Correct != 4 {
		t.Fatalf("read-only inspect returned %+v, %d calls, %v", view, calls.Load(), err)
	}
	doc, err := al.Parse([]byte(view.Canonical))
	if err != nil || len(doc.Steps) != 3 || len(doc.Outputs) != 2 || doc.Steps[0].Use != "time.interval_intersection@1.0.0" {
		t.Fatalf("inspect did not return the actual reconstructed fanout: %v", err)
	}
	whitespace := append(bytes.Clone(holdoutRaw), '\n')
	next, nextPin, metrics, err := r.VerifyReceipt(ctx, whitespace)
	if err != nil || metrics.Correct != m.Correct || calls.Load() != 12 ||
		nextPin == pin || bytes.Equal(next, raw) || !bytes.Contains(next, []byte(chainDigest(whitespace))) {
		t.Fatalf("receipt failed to bind exact holdout bytes: calls=%d, %v", calls.Load(), err)
	}

	calls.Store(0)
	overlap := receiptHoldout(t, train)
	duplicate := bytes.Replace(holdoutRaw, []byte(`"start": 0`), []byte(`"start": 0, "start": 0`), 1)
	inexact := bytes.Replace(holdoutRaw, []byte(`"start": 0`), []byte(`"start": 0.0`), 1)
	if bytes.Equal(duplicate, holdoutRaw) || bytes.Equal(inexact, holdoutRaw) {
		t.Fatal("malformed fixtures did not modify the exact input")
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		code al.Code
	}{
		{"overlap", overlap, al.Conflict},
		{"duplicate name", duplicate, al.Invalid},
		{"inexact number", inexact, al.Invalid},
		{"oversize holdout", make([]byte, MaxFanoutHoldoutBytes+1), al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if raw, pin, _, err := r.VerifyReceipt(ctx, tc.raw); !al.Is(err, tc.code) || raw != nil || pin != "" || calls.Load() != 0 {
				t.Fatalf("must not issue a receipt or invoke for bad holdout, got %q %q %v calls=%d", raw, pin, err, calls.Load())
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if raw, pin, _, err := r.VerifyReceipt(canceled, holdoutRaw); !al.Is(err, al.Canceled) || raw != nil || pin != "" || calls.Load() != 0 {
		t.Fatalf("canceled review evaluated or issued receipt: %q %q %v calls=%d", raw, pin, err, calls.Load())
	}
	wrong := slices.Clone(holdout)
	wrong[3].Expected = maps.Clone(wrong[3].Expected)
	wrong[3].Expected["lines"] = strings.Replace(wrong[3].Expected["lines"].(string), "9223372036854775802", "9223372036854775801", 1)
	if raw, pin, m, err := r.VerifyReceipt(ctx, receiptHoldout(t, wrong)); err != nil || raw != nil || pin != "" ||
		m.Cases != 4 || m.Correct != 3 || m.Wrong != 1 || calls.Load() != 12 {
		t.Fatalf("well-formed wrong endpoint must produce metrics without receipt: %q %q %+v %v calls=%d", raw, pin, m, err, calls.Load())
	}
}

func TestFanoutReceiptRejectsStaleAndWrongKind(t *testing.T) {
	ctx := context.Background()
	g, train, validation, holdout := stockFanoutExamples()
	var calls atomic.Int64
	s := countingFanoutReviewSnapshot(t, g, &calls, false)
	freeze := func(examples []Scenario) ([]byte, string, string) {
		t.Helper()
		d, err := SynthesizeFanout(ctx, s, g, examples, validation)
		if err != nil {
			t.Fatal(err)
		}
		a, pin, err := FreezeFanout(s, g, d)
		if err != nil {
			t.Fatal(err)
		}
		return a, pin, d.PlanHash
	}
	artifact, artifactPin, plan := freeze(train)
	otherTrain := slices.Clone(train)
	otherTrain[0].ID = "different-selection-case-id"
	other, otherPin, otherPlan := freeze(otherTrain)
	if plan != otherPlan || artifactPin == otherPin {
		t.Fatal("need two genuine freezes of the same plan")
	}
	r, err := OpenFanoutReview(s, artifact, artifactPin)
	if err != nil {
		t.Fatal(err)
	}
	raw, pin, _, err := r.VerifyReceipt(ctx, receiptHoldout(t, holdout))
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	changed := countingFanoutReviewSnapshot(t, g, &calls, true)
	for _, tc := range []struct {
		name              string
		snapshot          al.Snapshot
		artifact, receipt []byte
		artifactPin, pin  string
	}{
		{"artifact pin", s, artifact, raw, strings.Repeat("0", 64), pin},
		{"receipt pin", s, artifact, raw, artifactPin, strings.Repeat("0", 64)},
		{"changed receipt bytes", s, artifact, append(bytes.Clone(raw), '\n'), artifactPin, pin},
		{"changed artifact bytes", s, append(bytes.Clone(artifact), '\n'), raw, artifactPin, pin},
		{"same plan in another freeze", s, other, raw, otherPin, pin},
		{"changed catalog", changed, artifact, raw, artifactPin, pin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view, err := InspectFanoutReceipt(tc.snapshot, tc.artifact, tc.artifactPin, tc.receipt, tc.pin)
			if !al.Is(err, al.Conflict) || view != (FanoutReceiptView{}) || calls.Load() != 0 {
				t.Fatalf("unexpected inspect result %+v %v, %d calls", view, err, calls.Load())
			}
		})
	}
	for _, tc := range []struct {
		old, next string
		code      al.Code
	}{
		{`"type":"fanout_receipt"`, `"type":"guarded_pair_receipt"`, al.Invalid},
		{`"correct":4`, `"correct":3`, al.Invalid},
		{`"correct":4`, `"correct":4,"extra":1`, al.Invalid},
		{`"correct":4`, `"correct":4,"correct":4`, al.Invalid},
		{`"cases":4`, `"cases":4.0`, al.Invalid},
		{`"cases":4`, `"cases":25`, al.Invalid},
		{plan, strings.Repeat("a", 64), al.Conflict},
	} {
		changed := bytes.Replace(raw, []byte(tc.old), []byte(tc.next), 1)
		if bytes.Equal(changed, raw) {
			t.Fatal("bad fixture did not mutate receipt")
		}
		if view, err := InspectFanoutReceipt(s, artifact, artifactPin, changed, chainDigest(changed)); !al.Is(err, tc.code) || view != (FanoutReceiptView{}) {
			t.Fatalf("changed receipt %s: %+v %v", tc.old, view, err)
		}
	}
	noncanonical := append(bytes.Clone(raw), '\n')
	if _, err := InspectFanoutReceipt(s, artifact, artifactPin, noncanonical, chainDigest(noncanonical)); !al.Is(err, al.Invalid) {
		t.Fatal("re-pinned noncanonical receipt was accepted:", err)
	}
	tooBig := make([]byte, MaxFanoutReceiptBytes+1)
	if _, err := InspectFanoutReceipt(s, artifact, artifactPin, tooBig, chainDigest(tooBig)); !al.Is(err, al.Limit) {
		t.Fatal("oversize receipt was accepted:", err)
	}
	if calls.Load() != 0 {
		t.Fatal("metadata inspection invoked a handler")
	}
}

func TestGuardedPairReceiptV1WireUnchangedAndProfilesDisjoint(t *testing.T) {
	ctx := context.Background()
	g, train, validation, holdout := guardedFixture()
	s := std.Registry().Snapshot()
	d, err := SynthesizeGuardedPair(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	artifact, artifactPin, err := FreezeGuardedPair(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenGuardedPairReview(s, artifact, artifactPin)
	if err != nil {
		t.Fatal(err)
	}
	h := receiptHoldout(t, holdout)
	raw, pin, m, err := r.VerifyReceipt(ctx, h)
	want := fmt.Sprintf(`{"schema":1,"type":"guarded_pair_receipt","artifact_sha256":"%s","plan_sha256":"%s","holdout_sha256":"%s","cases":2,"correct":2}`,
		artifactPin, d.PlanHash, chainDigest(h))
	if err != nil || string(raw) != want || pin != chainDigest([]byte(want)) || m.Correct != 2 {
		t.Fatalf("legacy wire changed: %s (%v)", raw, err)
	}
	view, err := InspectGuardedPairReceipt(s, artifact, artifactPin, raw, pin)
	if err != nil || reflect.TypeOf(view.Receipt).Name() != "GuardedPairReceipt" {
		t.Fatalf("legacy receipt type changed: %+v (%v)", view, err)
	}
	// A genuine guarded receipt and its genuine pins must not be admitted
	// by the fanout inspector, even before reconstructing the artifact.
	if v, err := InspectFanoutReceipt(s, artifact, artifactPin, raw, pin); !al.Is(err, al.Invalid) || v != (FanoutReceiptView{}) {
		t.Fatalf("guarded receipt accepted as fanout: %+v %v", v, err)
	}
}
