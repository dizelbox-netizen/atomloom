package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
)

func researchEvaluationTaskFixture(t *testing.T, family string) (researchBasketTask, []byte) {
	t.Helper()
	task, raw := researchTaskFixture(t, family)
	var stocks []basketStockCapture
	if err := json.Unmarshal(raw, &stocks); err != nil {
		t.Fatal(err)
	}
	task.From = task.From.Add(5 * time.Minute)
	stocks[0].WarmupBars = 1
	raw, err := json.Marshal(stocks)
	if err != nil {
		t.Fatal(err)
	}
	task.StocksSHA256 = researchstore.Hash(raw)
	return task, raw
}

func TestResearchTaskEvaluationRecordedProfilesAndStrategies(t *testing.T) {
	for _, family := range []string{"CASH", "SET", "ORB"} {
		t.Run(family, func(t *testing.T) {
			task, stocks := researchEvaluationTaskFixture(t, family)
			root, args := putResearchTaskFixture(t, task, stocks)
			var preflight bytes.Buffer
			if err := runResearchBasketTask(append(append([]string{}, args...), "--check-only"), &preflight, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, "native")); !os.IsNotExist(err) {
				t.Fatal("preflight created execution output", err)
			}
			var checked struct {
				Profile backtest.BasketResearchInfo `json:"profile"`
			}
			if err := json.Unmarshal(preflight.Bytes(), &checked); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := runResearchBasketTask(args, &output, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			var receipt researchBasketTaskResult
			if err := json.Unmarshal(output.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			r := receipt.Result
			if receipt.Status != "TESTED" || r == nil || r.Evaluation == nil || r.Full.Research == nil || r.Full.Research.ConfigID != checked.Profile.ConfigID {
				t.Fatal("preflight/cache/execution profile diverged", output.String())
			}
			manifest, archive, _ := basketRegistrySource(t)
			store, err := researchstore.OpenExisting(filepath.Join(root, "native", "registry"), manifest, archive, task.CodeID)
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := store.Inspect(r.Attempt.ID)
			if err != nil || attempt.Inputs == nil {
				t.Fatal(attempt, err)
			}
			raw, err := store.Object(attempt.Inputs.Objects["parameters"])
			if err != nil {
				t.Fatal(err)
			}
			var params backtest.BasketParams
			if err := json.Unmarshal(raw, &params); err != nil || params.EvaluationWindow == nil ||
				!params.EvaluationWindow.From.Equal(task.From) || !params.EvaluationWindow.Until.Equal(task.Until) {
				t.Fatal("recorded parameters lost task scope", string(raw), err)
			}
			if r.Evaluation.WarmupRows != 5 || r.Evaluation.EvaluationRows != 10 || task.Parameters.EvaluationWindow != nil {
				t.Fatal("warmup scope or caller changed", r.Evaluation)
			}
		})
	}
}

func TestResearchTaskEvaluationEquivalentOffsetDetachesCaller(t *testing.T) {
	task, _ := researchTaskFixture(t, "CASH")
	task.Parameters.EvaluationWindow = &backtest.BasketEvaluationWindow{From: task.From.In(time.FixedZone("equivalent", -5*3600)), Until: task.Until.UTC()}
	before := *task.Parameters.EvaluationWindow
	params, err := researchTaskEvaluationParameters(task)
	if err != nil || params.EvaluationWindow == task.Parameters.EvaluationWindow ||
		!params.EvaluationWindow.From.Equal(task.From) || !params.EvaluationWindow.Until.Equal(task.Until) ||
		*task.Parameters.EvaluationWindow != before {
		t.Fatal("equivalent instants rejected or aliased", params.EvaluationWindow, err)
	}
	params.EvaluationWindow.From = params.EvaluationWindow.From.Add(time.Hour)
	if *task.Parameters.EvaluationWindow != before {
		t.Fatal("effective window aliases original input")
	}
}

func TestResearchTaskEvaluationNativeCLI(t *testing.T) {
	binary := os.Getenv("TRADERTIP_RTW1_BINARY")
	if binary == "" {
		t.Skip("isolated native binary supplied only by explicit RTW1 driver")
	}
	task, stocks := researchEvaluationTaskFixture(t, "CASH")
	root, args := putResearchTaskFixture(t, task, stocks)
	run := func(arguments []string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append([]string{"--research-basket-task"}, arguments...)...)
		cmd.Dir = root
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + os.TempDir()}
		return cmd.CombinedOutput()
	}
	if raw, err := run(append(append([]string{}, args...), "--check-only")); err != nil {
		t.Fatal(err, string(raw))
	}
	if _, err := os.Stat(filepath.Join(root, "native")); !os.IsNotExist(err) {
		t.Fatal("native preflight wrote execution state", err)
	}
	raw, err := run(args)
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var receipt researchBasketTaskResult
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Status != "TESTED" || receipt.Result == nil || receipt.Result.Evaluation == nil ||
		!receipt.Result.Evaluation.Window.From.Equal(task.From) || receipt.Result.Evaluation.WarmupRows != 5 || receipt.Result.Evaluation.EvaluationRows != 10 ||
		receipt.ExecutionAuthorized || receipt.ValidatedOOS || receipt.LiveApproved {
		t.Fatal("native task scope lost or promoted", string(raw), err)
	}
	saved, err := os.ReadFile(filepath.Join(root, "native", "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(args); err == nil {
		t.Fatal("native task executed twice")
	}
	after, err := os.ReadFile(filepath.Join(root, "native", "result.json"))
	if err != nil || !bytes.Equal(saved, after) {
		t.Fatal("repeat changed native result", err)
	}
	t.Logf("RTW1_NATIVE=scope_bound warmup=5 evaluation=10 cash=%.2f trades=%d", receipt.Result.Cash, len(receipt.Result.Trades))
}

func TestResearchTaskEvaluationImplicitWindowIsBound(t *testing.T) {
	task, stocks := researchEvaluationTaskFixture(t, "CASH")
	_, args := putResearchTaskFixture(t, task, stocks)
	var output bytes.Buffer
	if err := runResearchBasketTask(args, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var receipt researchBasketTaskResult
	if err := json.Unmarshal(output.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "TESTED" || receipt.Result == nil {
		t.Fatal(output.String())
	}
	r := receipt.Result
	if r.Evaluation == nil || !r.Evaluation.Window.From.Equal(task.From) || !r.Evaluation.Window.Until.Equal(task.Until) ||
		r.Evaluation.WarmupRows != 5 || r.Evaluation.EvaluationRows != 10 {
		t.Fatalf("RTW1 task bounds absent or changed: declared=%s..%s audit=%+v dates=%d", task.From, task.Until, r.Evaluation, r.Dates)
	}
	if task.Parameters.EvaluationWindow != nil || receipt.LiveApproved || receipt.ValidatedOOS || receipt.ExecutionAuthorized {
		t.Fatal("caller mutated or authority promoted")
	}
	t.Logf("RTW1_BOUND=%s..%s warmup=%d evaluation=%d", r.Evaluation.Window.From, r.Evaluation.Window.Until, r.Evaluation.WarmupRows, r.Evaluation.EvaluationRows)
}

func TestResearchTaskEvaluationConflictRejectsBeforeWrites(t *testing.T) {
	for _, checkOnly := range []bool{false, true} {
		name := "execute"
		if checkOnly {
			name = "preflight"
		}
		t.Run(name, func(t *testing.T) {
			task, stocks := researchTaskFixture(t, "CASH")
			task.Parameters.EvaluationWindow = &backtest.BasketEvaluationWindow{From: task.From.Add(5 * time.Minute), Until: task.Until}
			root, args := putResearchTaskFixture(t, task, stocks)
			if checkOnly {
				args = append(args, "--check-only")
			}
			var output bytes.Buffer
			if err := runResearchBasketTask(args, &output, &bytes.Buffer{}); err == nil {
				t.Fatalf("RTW1 conflicting task/window accepted: task=%s..%s window=%+v", task.From, task.Until, task.Parameters.EvaluationWindow)
			}
			if _, err := os.Stat(filepath.Join(root, "native")); !os.IsNotExist(err) {
				t.Fatal("conflicting task created execution output", err)
			}
		})
	}
}
