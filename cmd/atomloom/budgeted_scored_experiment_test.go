package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

// Independent CLI wire oracle: fixed synthetic rows, constant integer scorer,
// exact charged-byte arithmetic and complete output comparisons. Nothing
// reaches a real integration or user dataset.
func TestBudgetedScoredExperimentCLI(t *testing.T) {
	dir := t.TempDir()
	encode := func(v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pin := func(b []byte) string {
		h := sha256.Sum256(b)
		return hex.EncodeToString(h[:])
	}
	put := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(args ...string) (al.Inputs, al.Code) {
		t.Helper()
		var out, stderr bytes.Buffer
		rc := execute(t.Context(), args, &out, &stderr)
		if rc != 0 {
			var e al.Error
			if out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &e) != nil || e.Code == "" {
				t.Fatalf("partial output or malformed refusal: rc=%d stdout=%q stderr=%q", rc, out.String(), stderr.String())
			}
			return nil, e.Code
		}
		if stderr.Len() != 0 {
			t.Fatalf("successful stderr: %q", stderr.String())
		}
		v, err := al.Decode(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs), ""
	}
	noFile := func(path string) {
		t.Helper()
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected artifact: %s (%v)", path, err)
		}
	}
	scorer := al.New("constant_score", al.Ports{"actual": al.Object, "expected": al.Object})
	scorer.Outputs["score"] = al.Value(int64(10))
	scorerRaw := encode(scorer)
	scorerPlan, err := al.Compile(std.Registry().Snapshot(), scorer)
	if err != nil {
		t.Fatal(err)
	}
	scorerPath := put("scorer.json", scorerRaw)
	direct := func(name string) al.Formula {
		f := al.New(name, al.Ports{"n": al.Int})
		f.Outputs["result"] = al.Ref("inputs.n")
		return f
	}
	directRaw := encode(direct("cheap"))
	directPath := put("cheap.json", directRaw)
	more := al.New("extra", al.Ports{"n": al.Int})
	more.Outputs["result"] = more.Add("work", "integer.add@1.0.0", al.Args{"left": al.Ref("inputs.n"), "right": al.Value(int64(0))})
	moreRaw := encode(more)
	morePath := put("extra.json", moreRaw)
	otherRaw := encode(direct("same_behavior_different_name"))
	otherPath := put("other.json", otherRaw)
	makeSplit := func(split string, firstUnix, firstN int64) []byte {
		cases := []al.Inputs{}
		for i, suffix := range []string{"first", "second"} {
			n := firstN + int64(i)
			cases = append(cases, al.Inputs{
				"id": split + "-" + suffix, "group": split + "-family-" + suffix,
				"as_of_unix": firstUnix + int64(i),
				"input":      al.Inputs{"n": n}, "expected": al.Inputs{"result": n},
			})
		}
		return encode(al.Inputs{"schema": 1, "dataset": "synthetic", "revision": "v1", "split": split, "cases": cases})
	}
	validation := makeSplit("validation", 90, 1)
	holdout := makeSplit("holdout", 100, 3)
	valPath := put("validation.json", validation)
	// Holdout is intentionally NOT materialized until selection has returned
	// its independently retained artifact digest.
	holdPath := filepath.Join(dir, "holdout.json")
	base := al.Inputs{
		"schema": 1, "dataset": "synthetic", "revision": "v1",
		"validation_sha256": pin(validation), "holdout_sha256": pin(holdout),
		"cutoff_unix": int64(100), "validation_min_mean": int64(10), "holdout_min_mean": int64(10),
		"contract": al.Inputs{"description": "Synthetic typed output", "inputs": al.Inputs{"n": "int64"}, "outputs": al.Inputs{"result": "int64"}, "allow": []string{"integer.add@1.0.0"}},
		"scorer":   al.Inputs{"sha256": pin(scorerRaw), "plan_sha256": scorerPlan.Hash(), "allow": []string{}},
	}
	wide := al.Inputs{"native_calls": int64(1 << 40), "step_budget_used": int64(1 << 40), "output_byte_budget_used": int64(1 << 40)}
	specBytes := func(v, h al.Inputs) []byte {
		return encode(al.Inputs{"experiment": base, "validation_budget": v, "holdout_budget": h})
	}
	specRaw := specBytes(wide, wide)
	specPath := put("spec.json", specRaw)
	selectArgs := func(spec, artifact string, secondID, secondPath, secondPin string) []string {
		return []string{"budgeted-scored-experiment-select", spec, valPath, "--scorer", scorerPath,
			"--candidate", secondID, secondPath, secondPin,
			"--candidate", "cheap", directPath, pin(directRaw), "--out", artifact}
	}
	artifact := filepath.Join(dir, "frozen.json")
	args := selectArgs(specPath, artifact, "extra", morePath, pin(moreRaw))
	r, code := run(args...)
	if code != "" {
		t.Fatal(code)
	}
	selection := r["selection"].(al.Inputs)
	if r["schema"] != int64(1) || len(r) != 3 || len(selection) != 5 ||
		selection["status"] != "selected" || selection["winner"] != "cheap" ||
		selection["cases"] != int64(2) || len(selection["frontier"].([]any)) != 1 ||
		selection["frontier"].([]any)[0] != "cheap" {
		t.Fatalf("unexpected selected envelope: %#v", r)
	}
	// Exact output charge is the serialized final result for a direct plan;
	// the extra plan also charges its intermediate integer per case.
	finalBytes := int64(len(`{"result":1}`) + len(`{"result":2}`))
	scores := selection["scores"].([]any)
	if len(scores) != 2 {
		t.Fatal(scores)
	}
	for i, row := range scores {
		s := row.(al.Inputs)
		native, step, charged, id, source := int64(0), int64(0), finalBytes, "cheap", directRaw
		if i == 1 {
			native, step, charged, id, source = 2, 2, finalBytes+2, "extra", moreRaw
		}
		if len(s) != 7 || s["id"] != id || s["sha256"] != pin(source) || s["scored"] != int64(2) ||
			s["failed"] != int64(0) || s["total_score"] != int64(20) || len(s["plan_sha256"].(string)) != 64 ||
			!bytes.Equal(encode(s["counters"]), encode(al.Inputs{"native_calls": native, "step_budget_used": step, "output_byte_budget_used": charged})) {
			t.Fatalf("counter/score mismatch: %#v", s)
		}
	}
	noFile(holdPath)
	original, err := os.ReadFile(artifact)
	if err != nil {
		t.Fatal(err)
	}
	digest := r["artifact_sha256"].(string)
	if digest != pin(original) || bytes.Contains(original, []byte("validation-first")) || bytes.Contains(original, []byte(`"input"`)) {
		t.Fatal("artifact digest or raw case leakage")
	}
	// Missing holdout path cannot mask an invalid artifact pin.
	if _, code = run("budgeted-scored-experiment-verify", artifact, strings.Repeat("0", 64), holdPath); code != al.Conflict {
		t.Fatal("must open pinned artifact before reading holdout", code)
	}
	holdPath = put("holdout.json", holdout)
	verified, code := run("budgeted-scored-experiment-verify", artifact, digest, holdPath)
	expectedHoldout := al.Inputs{"status": "passed", "winner": "cheap", "plan_sha256": scores[0].(al.Inputs)["plan_sha256"],
		"scorer_plan_sha256": scorerPlan.Hash(), "artifact_sha256": digest, "holdout_sha256": pin(holdout),
		"cases": int64(2), "total_score": int64(20), "scored": int64(2), "failed": int64(0),
		"counters": al.Inputs{"native_calls": int64(0), "step_budget_used": int64(0), "output_byte_budget_used": int64(len(`{"result":3}`) + len(`{"result":4}`))}}
	if code != "" || !bytes.Equal(encode(verified), encode(expectedHoldout)) {
		t.Fatalf("holdout output mismatch: %#v (%v)", verified, code)
	}
	if _, code = run("budgeted-scored-experiment-verify", artifact, digest, put("stale-holdout", append(bytes.Clone(holdout), ' '))); code != al.Conflict {
		t.Fatal("stale holdout accepted", code)
	}
	// Exact existing artifact never overwritten; same input order included in
	// canonical result; differently ordered candidate arguments are equivalent.
	if _, code = run(args...); code != al.Conflict {
		t.Fatal("artifact overwrite accepted", code)
	}
	after, err := os.ReadFile(artifact)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatal("existing artifact changed")
	}
	reordered := filepath.Join(dir, "reordered.json")
	rev := append([]string{}, args[:5]...)
	rev = append(rev, args[9:13]...)
	rev = append(rev, args[5:9]...)
	rev = append(rev, "--out", reordered)
	again, code := run(rev...)
	b, err := os.ReadFile(reordered)
	if code != "" || err != nil || !bytes.Equal(b, original) || again["artifact_sha256"] != digest {
		t.Fatal("candidate permutation changed exact artifact", code, err)
	}
	// An inclusive post-execution holdout ceiling can fail the fixed winner;
	// it does not cause reselection.
	zeroBytes := al.Inputs{"native_calls": int64(1 << 40), "step_budget_used": int64(1 << 40), "output_byte_budget_used": int64(0)}
	lowHold := put("low-holdout-spec.json", specBytes(wide, zeroBytes))
	failedArtifact := filepath.Join(dir, "failed-holdout.json")
	frozen, code := run(selectArgs(lowHold, failedArtifact, "extra", morePath, pin(moreRaw))...)
	if code != "" {
		t.Fatal(code)
	}
	failed, code := run("budgeted-scored-experiment-verify", failedArtifact, frozen["artifact_sha256"].(string), holdPath)
	if code != "" || failed["status"] != "not_passed" || failed["winner"] != "cheap" ||
		failed["counters"].(al.Inputs)["output_byte_budget_used"] != expectedHoldout["counters"].(al.Inputs)["output_byte_budget_used"] {
		t.Fatal("budget failure reranked or hid completed counters", code, failed)
	}
	ambiguousPath := filepath.Join(dir, "ambiguous.json")
	ambiguous, code := run(selectArgs(specPath, ambiguousPath, "other", otherPath, pin(otherRaw))...)
	if code != "" || len(ambiguous) != 2 || ambiguous["selection"].(al.Inputs)["status"] != "ambiguous" ||
		len(ambiguous["selection"].(al.Inputs)["frontier"].([]any)) != 2 {
		t.Fatal("equal quality/cost should abstain", ambiguous, code)
	}
	noFile(ambiguousPath)
	noSelectionPath := filepath.Join(dir, "no-selection.json")
	lowVal := put("low-val-spec.json", specBytes(zeroBytes, wide))
	noSelection, code := run(selectArgs(lowVal, noSelectionPath, "extra", morePath, pin(moreRaw))...)
	if code != "" || len(noSelection) != 2 || noSelection["selection"].(al.Inputs)["status"] != "no_selection" ||
		len(noSelection["selection"].(al.Inputs)["frontier"].([]any)) != 0 {
		t.Fatal("zero-byte eligibility should abstain", noSelection, code)
	}
	noFile(noSelectionPath)
	for i, token := range []string{"null", "1.5", "1e0", "-1", "1099511627777"} {
		mutated := bytes.Replace(specRaw, []byte(`"native_calls":1099511627776`), []byte(`"native_calls":`+token), 1)
		if bytes.Equal(mutated, specRaw) {
			t.Fatal("budget mutation not applied")
		}
		malformed := put("bad-spec-"+string(rune('a'+i)), mutated)
		target := filepath.Join(dir, "bad-out-"+string(rune('a'+i)))
		if _, code = run(selectArgs(malformed, target, "extra", morePath, pin(moreRaw))...); code == "" {
			t.Fatal("accepted invalid exact budget", token)
		}
		noFile(target)
	}
	target := filepath.Join(dir, "bad-pin-output")
	if _, code = run(selectArgs(specPath, target, "extra", morePath, strings.Repeat("0", 64))...); code != al.Conflict {
		t.Fatal("candidate stale pin accepted", code)
	}
	noFile(target)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var canceledOut, canceledErr bytes.Buffer
	if execute(ctx, selectArgs(specPath, target, "extra", morePath, pin(moreRaw)), &canceledOut, &canceledErr) == 0 || canceledOut.Len() != 0 {
		t.Fatal("canceled command produced output")
	}
	noFile(target)
}
