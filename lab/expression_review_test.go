package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestExpressionReceiptNativeExactBytesAndPassOnly(t *testing.T) {
	ctx := context.Background()
	g, train, validation, holdout := quoteExpressionFixtures(false)
	var calls atomic.Int64
	s := expressionCountingSnapshot(t, g, &calls, false)
	d, err := SynthesizeExpression(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	artifact, artifactPin, err := FreezeExpression(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenExpressionReview(s, artifact, artifactPin)
	if err != nil || r.PlanHash() != d.PlanHash || calls.Load() != 0 {
		t.Fatalf("freeze/open executed or bound wrong plan: %v calls=%d", err, calls.Load())
	}
	h := receiptHoldout(t, holdout)
	raw, pin, m, err := r.VerifyReceipt(ctx, h)
	if err != nil || pin != chainDigest(raw) || m != (ExpressionScore{Cases: 2, Correct: 2}) || calls.Load() != 4 {
		t.Fatalf("expected two exact Money cases and two calls per case: %+v (%v), calls=%d", m, err, calls.Load())
	}
	want := fmt.Sprintf(`{"schema":1,"type":"expression_receipt","artifact_sha256":"%s","plan_sha256":"%s","holdout_sha256":"%s","cases":2,"correct":2}`, artifactPin, d.PlanHash, chainDigest(h))
	if string(raw) != want {
		t.Fatalf("wrong canonical wire or private data in receipt: %s", raw)
	}
	calls.Store(0)
	v, err := InspectExpressionReceipt(s, artifact, artifactPin, raw, pin)
	if err != nil || calls.Load() != 0 || v.ReceiptSHA256 != pin || v.Receipt.PlanSHA256 != d.PlanHash ||
		v.Receipt.HoldoutSHA256 != chainDigest(h) || v.Receipt.Cases != 2 || v.Receipt.Correct != 2 {
		t.Fatalf("inspect executed or returned bad metadata: %+v (%v), calls=%d", v, err, calls.Load())
	}
	doc, err := al.Parse([]byte(v.Canonical))
	if err != nil || len(doc.Steps) != 2 || doc.Steps[1].Use != "money.multiply@1.0.0" ||
		strings.Contains(v.Canonical, "9223372036854775806") || strings.Contains(v.Canonical, "holdout-") {
		t.Fatalf("returned text not detached canonical graph: %v", err)
	}
	calls.Store(0)
	for _, tc := range []struct {
		raw  []byte
		code al.Code
	}{
		{receiptHoldout(t, train), al.Conflict},
		{bytes.Replace(h, []byte(`"units": 3`), []byte(`"units": 3,"units":3`), 1), al.Invalid},
		{bytes.Replace(h, []byte(`"units": 3`), []byte(`"units": 3.0`), 1), al.Invalid},
		{make([]byte, MaxExpressionHoldoutBytes+1), al.Limit},
	} {
		if bytes.Equal(h, tc.raw) {
			t.Fatal("invalid fixture failed to modify holdout")
		}
		if out, next, m, err := r.VerifyReceipt(ctx, tc.raw); !al.Is(err, tc.code) || out != nil || next != "" ||
			m != (ExpressionScore{}) || calls.Load() != 0 {
			t.Fatalf("invalid holdout evaluated or emitted receipt: %s %q %+v (%v) calls=%d", out, next, m, err, calls.Load())
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if out, next, m, err := r.VerifyReceipt(canceled, h); !al.Is(err, al.Canceled) || out != nil || next != "" ||
		m != (ExpressionScore{}) || calls.Load() != 0 {
		t.Fatalf("canceled holdout evaluated or emitted receipt: %s %q %+v (%v) calls=%d", out, next, m, err, calls.Load())
	}
	perturbed := slices.Clone(holdout)
	perturbed[1].Expected = maps.Clone(holdout[1].Expected)
	perturbed[1].Expected["result"] = al.Inputs{"currency": "EUR", "minor": int64(9223372036854775805)}
	out, next, m, err := r.VerifyReceipt(ctx, receiptHoldout(t, perturbed))
	if err != nil || m != (ExpressionScore{Cases: 2, Correct: 1, Wrong: 1}) || out != nil || next != "" || calls.Load() != 4 {
		t.Fatalf("nonpass scores must not produce receipt: %s %q %+v (%v) calls=%d", out, next, m, err, calls.Load())
	}
	scoreJSON, err := json.Marshal(m)
	if err != nil || string(scoreJSON) != `{"cases":2,"correct":1,"wrong":1,"missing":0,"violations":0}` {
		t.Fatalf("failed verdict leaked more than counts: %s (%v)", scoreJSON, err)
	}
}

func TestExpressionReceiptRejectsStaleWrongPlanAndWrongKind(t *testing.T) {
	ctx := context.Background()
	g, train, validation, holdout := quoteExpressionFixtures(false)
	var calls atomic.Int64
	s := expressionCountingSnapshot(t, g, &calls, false)
	freeze := func(tr, val []Scenario) ([]byte, string, string) {
		t.Helper()
		d, err := SynthesizeExpression(ctx, s, g, tr, val)
		if err != nil {
			t.Fatal(err)
		}
		a, pin, err := FreezeExpression(s, g, d)
		if err != nil {
			t.Fatal(err)
		}
		return a, pin, d.PlanHash
	}
	a, ap, plan := freeze(train, validation)
	alternateTrain := slices.Clone(train)
	alternateTrain[0].ID += "-new-id"
	other, otherPin, samePlan := freeze(alternateTrain, validation)
	_, flatTrain, flatValidation, _ := quoteExpressionFixtures(true)
	flat, flatPin, differentPlan := freeze(flatTrain, flatValidation)
	if ap == otherPin || plan != samePlan || plan == differentPlan {
		t.Fatal("fixture must have a distinct freeze of the same plan and a genuine different plan")
	}
	r, err := OpenExpressionReview(s, a, ap)
	if err != nil {
		t.Fatal(err)
	}
	raw, pin, _, err := r.VerifyReceipt(ctx, receiptHoldout(t, holdout))
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	drift := expressionCountingSnapshot(t, g, &calls, true)
	for _, tc := range []struct {
		name               string
		snapshot           al.Snapshot
		artifact, receipt  []byte
		artifactPin, rrPin string
	}{
		{"wrong artifact pin", s, a, raw, strings.Repeat("0", 64), pin},
		{"wrong receipt pin", s, a, raw, ap, strings.Repeat("0", 64)},
		{"changed artifact bytes", s, append(bytes.Clone(a), '\n'), raw, ap, pin},
		{"changed receipt bytes", s, a, append(bytes.Clone(raw), '\n'), ap, pin},
		{"same plan but distinct freeze", s, other, raw, otherPin, pin},
		{"different plan", s, flat, raw, flatPin, pin},
		{"changed catalog", drift, a, raw, ap, pin},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if view, err := InspectExpressionReceipt(tc.snapshot, tc.artifact, tc.artifactPin, tc.receipt, tc.rrPin); !al.Is(err, al.Conflict) ||
				view != (ExpressionReceiptView{}) || calls.Load() != 0 {
				t.Fatalf("stale evidence returned a view or executed: %+v (%v), calls=%d", view, err, calls.Load())
			}
		})
	}
	for _, tc := range []struct {
		old, next string
		code      al.Code
	}{
		{`"type":"expression_receipt"`, `"type":"fanout_receipt"`, al.Invalid},
		{`"type":"expression_receipt"`, `"type":"guarded_pair_receipt"`, al.Invalid},
		{`"correct":2`, `"correct":1`, al.Invalid},
		{`"correct":2`, `"correct":2,"elapsed":1`, al.Invalid},
		{`"correct":2`, `"correct":2,"correct":2`, al.Invalid},
		{`"cases":2`, `"cases":2.0`, al.Invalid},
		{`"cases":2`, `"cases":25`, al.Invalid},
		{plan, differentPlan, al.Conflict},
	} {
		edited := bytes.Replace(raw, []byte(tc.old), []byte(tc.next), 1)
		if bytes.Equal(edited, raw) {
			t.Fatal("receipt mutation fixture did not change bytes")
		}
		if view, err := InspectExpressionReceipt(s, a, ap, edited, chainDigest(edited)); !al.Is(err, tc.code) || view != (ExpressionReceiptView{}) {
			t.Fatalf("re-pinned %q yielded view: %+v (%v)", tc.next, view, err)
		}
	}
	noncanonical := append(bytes.Clone(raw), '\n')
	if _, err := InspectExpressionReceipt(s, a, ap, noncanonical, chainDigest(noncanonical)); !al.Is(err, al.Invalid) {
		t.Fatal("noncanonical receipt with its own pin accepted:", err)
	}
	tooBig := make([]byte, MaxExpressionReceiptBytes+1)
	if _, err := InspectExpressionReceipt(s, a, ap, tooBig, chainDigest(tooBig)); !al.Is(err, al.Limit) {
		t.Fatal("oversized receipt accepted:", err)
	}
	if calls.Load() != 0 {
		t.Fatal("metadata inspection invoked a handler")
	}
}

func TestExpressionReceiptUnicodeHoldoutIsBoundWithoutValueLeak(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	g := ExpressionGoal{
		Inputs: al.Ports{"left": al.String, "right": al.String}, Output: al.String,
		Allow: []string{"text.concat@1.0.0"}, MaxCalls: 1, MaxStates: 64, MaxCandidates: 4,
	}
	ex := func(id, left, right, expected string) Scenario {
		return Scenario{ID: id, Family: "family-" + id, Input: al.Inputs{"left": left, "right": right}, Expected: al.Inputs{"result": expected}}
	}
	train := []Scenario{ex("train-1", "de", "sk", "desk"), ex("train-2", "cor", "ner", "corner")}
	validation := []Scenario{ex("validation-1", "al", "pha", "alpha"), ex("validation-2", "in", "put", "input")}
	holdout := []Scenario{
		ex("雪", "Café", " 🍵", "Café 🍵"),
		ex("точный", "Cafe\u0301", " привет", "Cafe\u0301 привет"),
	}
	d, err := SynthesizeExpression(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	a, ap, err := FreezeExpression(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenExpressionReview(s, a, ap)
	if err != nil {
		t.Fatal(err)
	}
	h := receiptHoldout(t, holdout)
	escaped := bytes.ReplaceAll(h, []byte("Café"), []byte(`Caf\u00e9`))
	if bytes.Equal(h, escaped) {
		t.Fatal("need a byte-distinct equivalent UTF-8 representation")
	}
	first, pin, m, err := r.VerifyReceipt(ctx, h)
	if err != nil || m != (ExpressionScore{Cases: 2, Correct: 2}) {
		t.Fatalf("expected Unicode to be preserved: %+v %v", m, err)
	}
	second, otherPin, m, err := r.VerifyReceipt(ctx, escaped)
	if err != nil || m.Correct != 2 || pin == otherPin || bytes.Equal(first, second) ||
		!bytes.Contains(first, []byte(chainDigest(h))) || !bytes.Contains(second, []byte(chainDigest(escaped))) {
		t.Fatalf("receipt did not distinguish exact representations: %+v %v", m, err)
	}
	for _, value := range []string{"Caf", "🍵", "雪", "точный", "привет"} {
		if bytes.Contains(first, []byte(value)) || bytes.Contains(second, []byte(value)) {
			t.Fatalf("receipt leaked Unicode fixture content %q", value)
		}
	}
}
