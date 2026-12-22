package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func TestGuardedPairInspectorChecksTwoPinsWithoutExecuting(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	var calls atomic.Int32
	for _, name := range []string{"fixture.plus", "fixture.times"} {
		e := reg.Register(al.Func{Descriptor: al.Spec{
			Name: name, Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int}, Output: al.Int, Effect: al.Pure,
		}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			a, b := in["a"].(int64), in["b"].(int64)
			if name == "fixture.plus" {
				return a + b, nil
			}
			return a * b, nil
		}})
		if e != nil {
			t.Fatal(e)
		}
	}
	for _, name := range []string{"fixture.identity", "fixture.format"} {
		out := al.Int
		if name == "fixture.format" {
			out = al.String
		}
		e := reg.Register(al.Func{Descriptor: al.Spec{
			Name: name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: out, Effect: al.Pure,
		}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			n := in["n"].(int64)
			if name == "fixture.format" {
				return strconv.FormatInt(n, 10), nil
			}
			return n, nil
		}})
		if e != nil {
			t.Fatal(e)
		}
	}
	snapshot := reg.Snapshot()
	example := func(id string, when bool, a, b int64) lab.Scenario {
		result := a * b
		if when {
			result = a + b
		}
		return lab.Scenario{Schema: 1, ID: id, Family: "family-" + id,
			Input: al.Inputs{"left": a, "right": b, "when": when}, Expected: al.Inputs{"result": result}}
	}
	train := []lab.Scenario{example("train-plus", true, 2, 5), example("train-times", false, 3, 6)}
	validation := []lab.Scenario{example("val-plus", true, 4, 7), example("val-times", false, 5, 8)}
	holdout := []lab.Scenario{example("holdout-plus", true, 7, 10), example("holdout-times", false, 9, 11)}
	goal := lab.GuardedPairGoal{Left: al.Int, Right: al.Int, Output: al.Int, Allow: []string{"fixture.plus@1.0.0", "fixture.times@1.0.0"}, MaxCandidates: 8}
	freeze := func(val []lab.Scenario) ([]byte, string) {
		t.Helper()
		draft, e := lab.SynthesizeGuardedPair(ctx, snapshot, goal, train, val)
		if e != nil {
			t.Fatal(e)
		}
		b, p, e := lab.FreezeGuardedPair(snapshot, goal, draft)
		if e != nil {
			t.Fatal(e)
		}
		return b, p
	}
	artifact, artifactPin := freeze(validation)
	other, otherPin := freeze([]lab.Scenario{example("alt-plus", true, 8, 12), example("alt-times", false, 10, 13)})
	review, e := lab.OpenGuardedPairReview(snapshot, artifact, artifactPin)
	if e != nil {
		t.Fatal(e)
	}
	wireHoldout := make([]al.Inputs, 0, len(holdout))
	for _, row := range holdout {
		wireHoldout = append(wireHoldout, al.Inputs{"case_id": row.ID, "family": row.Family, "input": row.Input, "expected": row.Expected})
	}
	holdoutBytes, e := json.Marshal(wireHoldout)
	if e != nil {
		t.Fatal(e)
	}
	receipt, receiptPin, metrics, e := review.VerifyReceipt(ctx, holdoutBytes)
	if e != nil || metrics.Correct != 2 || receiptPin == "" {
		t.Fatal(e, metrics)
	}
	fanCase := func(id string, left, right int64) lab.Scenario {
		n := left + right
		return lab.Scenario{Schema: 1, ID: id, Family: "family-" + id,
			Input: al.Inputs{"left": left, "right": right}, Expected: al.Inputs{"sum": n, "text": strconv.FormatInt(n, 10)}}
	}
	fanGoal := lab.FanoutGoal{
		Left: al.Int, Right: al.Int, Outputs: al.Ports{"sum": al.Int, "text": al.String},
		Allow: []string{"fixture.plus@1.0.0", "fixture.identity@1.0.0", "fixture.format@1.0.0"}, MaxCandidates: 4,
	}
	fanDraft, e := lab.SynthesizeFanout(ctx, snapshot, fanGoal,
		[]lab.Scenario{fanCase("fan-train1", 2, 3), fanCase("fan-train2", 3, 5)},
		[]lab.Scenario{fanCase("fan-val1", 5, 7), fanCase("fan-val2", 7, 11)})
	if e != nil {
		t.Fatal(e)
	}
	fanArtifact, fanArtifactPin, e := lab.FreezeFanout(snapshot, fanGoal, fanDraft)
	if e != nil {
		t.Fatal(e)
	}
	fanReview, e := lab.OpenFanoutReview(snapshot, fanArtifact, fanArtifactPin)
	if e != nil {
		t.Fatal(e)
	}
	fanHoldout := []al.Inputs{}
	for _, sample := range []lab.Scenario{fanCase("fan-hold1", 11, 13), fanCase("fan-hold2", 13, 17)} {
		fanHoldout = append(fanHoldout, al.Inputs{"case_id": sample.ID, "family": sample.Family, "input": sample.Input, "expected": sample.Expected})
	}
	fanHoldoutBytes, e := json.Marshal(fanHoldout)
	if e != nil {
		t.Fatal(e)
	}
	fanReceipt, fanReceiptPin, fanMetrics, e := fanReview.VerifyReceipt(ctx, fanHoldoutBytes)
	if e != nil || fanMetrics.Correct != 2 || fanReceiptPin == "" {
		t.Fatal(e, fanMetrics)
	}
	expressionGoal := lab.ExpressionGoal{
		Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int,
		Allow: []string{"fixture.plus@1.0.0"}, MaxCalls: 1, MaxStates: 64, MaxCandidates: 8,
	}
	expressionCase := func(id string, left, right int64) lab.Scenario {
		return lab.Scenario{Schema: 1, ID: id, Family: "family-" + id,
			Input: al.Inputs{"left": left, "right": right}, Expected: al.Inputs{"result": left + right}}
	}
	expressionDraft, e := lab.SynthesizeExpression(ctx, snapshot, expressionGoal,
		[]lab.Scenario{expressionCase("expr-train1", 1, 4), expressionCase("expr-train2", 5, 9)},
		[]lab.Scenario{expressionCase("expr-val1", 8, 6), expressionCase("expr-val2", 11, 9)})
	if e != nil {
		t.Fatal(e)
	}
	expressionArtifact, expressionArtifactPin, e := lab.FreezeExpression(snapshot, expressionGoal, expressionDraft)
	if e != nil {
		t.Fatal(e)
	}
	expressionReview, e := lab.OpenExpressionReview(snapshot, expressionArtifact, expressionArtifactPin)
	if e != nil {
		t.Fatal(e)
	}
	expressionHoldoutBytes, e := json.Marshal([]al.Inputs{
		{"case_id": "expr-hold1", "family": "expr-hold1", "input": al.Inputs{"left": int64(9007199254740993), "right": int64(1)}, "expected": al.Inputs{"result": int64(9007199254740994)}},
		{"case_id": "expr-hold2", "family": "expr-hold2", "input": al.Inputs{"left": int64(7), "right": int64(3)}, "expected": al.Inputs{"result": int64(10)}},
	})
	if e != nil {
		t.Fatal(e)
	}
	expressionReceipt, expressionReceiptPin, expressionScore, e := expressionReview.VerifyReceipt(ctx, expressionHoldoutBytes)
	if e != nil || expressionScore.Correct != 2 || expressionReceiptPin == "" {
		t.Fatal(e, expressionScore)
	}
	calls.Store(0)
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 2)}
	encode := base64.StdEncoding.EncodeToString
	request := func() al.Inputs {
		return al.Inputs{
			"action": "inspect_guarded_pair", "artifact": encode(artifact), "artifact_sha256": artifactPin,
			"receipt": encode(receipt), "receipt_sha256": receiptPin,
		}
	}
	post := func(m al.Inputs, site string, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d: %s; want %d", w.Code, w.Body.String(), status)
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		reply := v.(al.Inputs)
		if status != 200 && len(reply) != 1 {
			t.Fatalf("failed inspection returned payload %v", reply)
		}
		return reply
	}
	match := post(request(), "same-origin", 200)
	evidence := match["evidence"].(al.Inputs)
	if len(match) != 2 || len(evidence) != 5 || evidence["artifact_sha256"] != artifactPin ||
		evidence["receipt_sha256"] != receiptPin || evidence["cases"] != int64(2) || evidence["correct"] != int64(2) {
		t.Fatal(match)
	}
	f, e := al.Parse([]byte(match["canonical"].(string)))
	if e != nil {
		t.Fatal(e)
	}
	plan, e := al.Compile(snapshot, f)
	if e != nil || plan.Hash() != evidence["plan_sha256"] || len(f.Steps) != 1 || f.Steps[0].Control.Op != "if" {
		t.Fatal(match, e)
	}
	post(request(), "cross-site", http.StatusForbidden)
	for _, tc := range []struct {
		name   string
		edit   func(al.Inputs)
		status int
		code   string
	}{
		{"wrong-draft-pin", func(m al.Inputs) { m["artifact_sha256"] = strings.Repeat("0", 64) }, 422, "conflict"},
		{"wrong-receipt-pin", func(m al.Inputs) { m["receipt_sha256"] = strings.Repeat("0", 64) }, 422, "conflict"},
		{"modified-draft", func(m al.Inputs) { m["artifact"] = encode(append(bytes.Clone(artifact), ' ')) }, 422, "conflict"},
		{"modified-receipt", func(m al.Inputs) { m["receipt"] = encode(append(bytes.Clone(receipt), ' ')) }, 422, "conflict"},
		{"other-pinned-draft", func(m al.Inputs) { m["artifact"] = encode(other); m["artifact_sha256"] = otherPin }, 422, "conflict"},
		{"not-bytes", func(m al.Inputs) { m["artifact"] = "/some/file.json" }, 422, "invalid_input"},
		{"noncanonical-base64", func(m al.Inputs) { m["receipt"] = encode(receipt) + "\n" }, 422, "invalid_input"},
		{"too-large-artifact", func(m al.Inputs) { m["artifact"] = encode(make([]byte, lab.MaxGuardedPairArtifactBytes+1)) }, 413, "limit"},
		{"too-large-receipt", func(m al.Inputs) { m["receipt"] = encode(make([]byte, lab.MaxGuardedPairReceiptBytes+1)) }, 413, "limit"},
		{"extra-field", func(m al.Inputs) { m["holdout"] = "not accepted" }, 400, "invalid_input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := request()
			tc.edit(m)
			v := post(m, "same-origin", tc.status)
			if v["error"].(al.Inputs)["code"] != tc.code {
				t.Fatal(v)
			}
		})
	}
	fanRequest := func() al.Inputs {
		return al.Inputs{
			"action": "inspect_fanout", "artifact": encode(fanArtifact), "artifact_sha256": fanArtifactPin,
			"receipt": encode(fanReceipt), "receipt_sha256": fanReceiptPin,
		}
	}
	fanView := post(fanRequest(), "same-origin", 200)
	fanEvidence := fanView["evidence"].(al.Inputs)
	if len(fanView) != 2 || len(fanEvidence) != 5 ||
		fanEvidence["artifact_sha256"] != fanArtifactPin || fanEvidence["receipt_sha256"] != fanReceiptPin ||
		fanEvidence["plan_sha256"] != fanDraft.PlanHash || fanEvidence["cases"] != int64(2) {
		t.Fatal(fanView)
	}
	expressionRequest := func() al.Inputs {
		return al.Inputs{
			"action": "inspect_expression", "artifact": encode(expressionArtifact), "artifact_sha256": expressionArtifactPin,
			"receipt": encode(expressionReceipt), "receipt_sha256": expressionReceiptPin,
		}
	}
	expressionView := post(expressionRequest(), "same-origin", 200)
	expressionEvidence := expressionView["evidence"].(al.Inputs)
	if len(expressionView) != 2 || len(expressionEvidence) != 5 ||
		expressionEvidence["artifact_sha256"] != expressionArtifactPin || expressionEvidence["receipt_sha256"] != expressionReceiptPin ||
		expressionEvidence["plan_sha256"] != expressionReview.PlanHash() || expressionEvidence["cases"] != int64(2) ||
		expressionEvidence["correct"] != int64(2) {
		t.Fatal(expressionView)
	}
	expressionFormula, err := al.Parse([]byte(expressionView["canonical"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	expressionCompiled, err := al.Compile(snapshot, expressionFormula)
	if err != nil || expressionCompiled.Hash() != expressionReview.PlanHash() {
		t.Fatal(err)
	}
	// The forged type uses a fresh exact receipt pin and retains the real
	// artifact and plan hashes. A matching plan is not a profile match.
	for _, tc := range []struct {
		name, profile, wrong, otherAction string
		wire                              []byte
		makeRequest                       func() al.Inputs
	}{
		{"fanout", "fanout_receipt", "guarded_pair_receipt", "inspect_guarded_pair", fanReceipt, fanRequest},
		{"guarded", "guarded_pair_receipt", "fanout_receipt", "inspect_fanout", receipt, request},
		{"expression-as-fanout", "expression_receipt", "fanout_receipt", "inspect_fanout", expressionReceipt, expressionRequest},
		{"fanout-as-expression", "fanout_receipt", "expression_receipt", "inspect_expression", fanReceipt, fanRequest},
	} {
		t.Run("profile-only-mutation-"+tc.name, func(t *testing.T) {
			changed := bytes.Replace(tc.wire, []byte(`"type":"`+tc.profile+`"`), []byte(`"type":"`+tc.wrong+`"`), 1)
			if bytes.Equal(changed, tc.wire) {
				t.Fatal("fixture did not have the expected profile")
			}
			m := tc.makeRequest()
			m["receipt"] = encode(changed)
			m["receipt_sha256"] = fmt.Sprintf("%x", sha256.Sum256(changed))
			refused := post(m, "same-origin", 422)
			if refused["error"].(al.Inputs)["code"] != "invalid_input" {
				t.Fatal(refused)
			}
			m = tc.makeRequest()
			m["action"] = tc.otherAction
			post(m, "same-origin", 422)
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("inspection invoked %d handlers", calls.Load())
	}
}
