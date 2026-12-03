package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/researchstore"
)

func TestResearchTaskRejectionIsProcessFailure(t *testing.T) {
	task, stocks := researchTaskFixture(t, "CASH")
	task.Parameters.MaxPositions = 0 // invalid declared research limit; never infer one
	root, args := putResearchTaskFixture(t, task, stocks)
	var output bytes.Buffer
	err := runResearchBasketTask(args, &output, &bytes.Buffer{})
	var receipt researchBasketTaskResult
	if decode := json.Unmarshal(output.Bytes(), &receipt); decode != nil {
		t.Fatal("rejection receipt unavailable", decode, output.String())
	}
	if receipt.Status != "REJECTED" || receipt.Result == nil || receipt.Result.Attempt == nil || receipt.Result.Attempt.State != "REJECTED" || !receipt.Result.Attempt.Recorded || receipt.Result.Full.InputError == "" {
		t.Fatalf("expected a durable rejected attempt: %+v", receipt)
	}
	saved, readErr := os.ReadFile(filepath.Join(root, "native/result.json"))
	if readErr != nil || !bytes.Equal(bytes.TrimSpace(saved), bytes.TrimSpace(output.Bytes())) {
		t.Fatal("terminal receipt not retained", readErr)
	}
	if err == nil {
		t.Fatal("recorded rejection returned nil instead of process failure")
	}
	if receipt.ExecutionAuthorized || receipt.ValidatedOOS || receipt.LiveApproved {
		t.Fatal("rejection acquired authority")
	}
}

func keylessClosedTask(t *testing.T) (researchBasketTask, []byte) {
	t.Helper()
	task, raw := researchTaskFixture(t, "ORB")
	var stocks []basketStockCapture
	if err := json.Unmarshal(raw, &stocks); err != nil {
		t.Fatal(err)
	}
	at := task.From
	source, physical := stocks[0].Candles[2], stocks[0].ExecutionCandles[14]
	source.Begin = at.Add(15 * time.Minute)
	stocks[0].Candles = append(stocks[0].Candles, source)
	for i := 15; i < 20; i++ {
		bar := physical
		bar.Begin = at.Add(time.Duration(i) * time.Minute)
		stocks[0].ExecutionCandles = append(stocks[0].ExecutionCandles, bar)
	}
	raw, err := json.Marshal(stocks)
	if err != nil {
		t.Fatal(err)
	}
	task.PlanID, task.TaskID = "KNP1-SYNTHETIC", "ORB-CLOSED-CYCLE"
	task.Until = at.Add(20 * time.Minute)
	task.StocksSHA256 = researchstore.Hash(raw)
	return task, raw
}

func keylessNativeInputs(t *testing.T, task researchBasketTask, stocks []byte, name string) (string, string, []byte, []byte, researchBasketTask) {
	t.Helper()
	binary, root, manifestPath, archivePath := os.Getenv("KNP1_NATIVE_BINARY"), os.Getenv("KNP1_NATIVE_ROOT"), os.Getenv("KNP1_SOURCE_MANIFEST"), os.Getenv("KNP1_SOURCE_ARCHIVE")
	if binary == "" || root == "" || manifestPath == "" || archivePath == "" {
		t.Skip("explicit private native binary/workspace/source required")
	}
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	task.CodeID = researchstore.Hash(manifest)
	folder := filepath.Join(root, name)
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal("fresh isolated native task required", err)
	}
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"task.json": raw, "stocks.json": stocks, "source-manifest.json": manifest, "source.tar.gz": archive} {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return binary, folder, manifest, archive, task
}

func keylessInvoke(t *testing.T, binary, root, label string, extra ...string) ([]byte, error) {
	t.Helper()
	task, err := os.ReadFile(filepath.Join(root, "task.json"))
	if err != nil {
		t.Fatal(err)
	}
	argv := []string{"--research-basket-task", "--root", root, "--expected-task-sha256", researchstore.Hash(task)}
	argv = append(argv, extra...)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, argv...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, runErr := cmd.Output()
	logs := filepath.Join(filepath.Dir(root), "commands")
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Base(root) + "-" + label
	for suffix, raw := range map[string][]byte{"stdout": stdout, "stderr": stderr.Bytes()} {
		if err := os.WriteFile(filepath.Join(logs, prefix+"."+suffix), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	code := 0
	if runErr != nil {
		if e, ok := runErr.(*exec.ExitError); ok {
			code = e.ExitCode()
		} else {
			code = -1
		}
	}
	raw, _ := json.Marshal(struct {
		Args                       []string
		Exit                       int
		StdoutSHA256, StderrSHA256 string
	}{append([]string{binary}, argv...), code, researchstore.Hash(stdout), researchstore.Hash(stderr.Bytes())})
	if err := os.WriteFile(filepath.Join(logs, prefix+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return stdout, runErr
}

func keylessTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			t.Fatal("nonregular synthetic native evidence")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[name] = researchstore.Hash(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestResearchTaskNativeRejectedExit(t *testing.T) {
	task, stocks := researchTaskFixture(t, "CASH")
	task.Parameters.MaxPositions = 0
	binary, root, manifest, archive, task := keylessNativeInputs(t, task, stocks, "rejected")
	raw, runErr := keylessInvoke(t, binary, root, "execute")
	var receipt researchBasketTaskResult
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal("native rejected receipt missing", err, string(raw))
	}
	if receipt.Status != "REJECTED" || receipt.Result == nil || receipt.Result.Attempt == nil || !receipt.Result.Attempt.Recorded || receipt.Result.Attempt.State != "REJECTED" {
		t.Fatalf("native did not retain its rejection: %+v", receipt)
	}
	store, err := researchstore.OpenExisting(filepath.Join(root, "native/registry"), manifest, archive, task.CodeID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Inspect(receipt.Result.Attempt.ID)
	if err != nil || saved.State != "REJECTED" || saved.Inputs == nil || saved.Terminal == nil {
		t.Fatal("rejected registry chain incomplete", saved, err)
	}
	t.Logf("KNP1_REJECTED_RECEIPT=%s childError=%v", receipt.Status, runErr)
	if runErr == nil {
		t.Fatal("native recorded REJECTED but exited successfully")
	}
	before := keylessTree(t, root)
	if _, err := keylessInvoke(t, binary, root, "repeat"); err == nil {
		t.Fatal("rejected task executed twice")
	}
	if !reflect.DeepEqual(before, keylessTree(t, root)) {
		t.Fatal("repeat changed rejected native evidence")
	}
}

func TestResearchTaskNativeClosedCycle(t *testing.T) {
	task, stocks := keylessClosedTask(t)
	binary, root, manifest, archive, task := keylessNativeInputs(t, task, stocks, "closed-cycle")
	original := keylessTree(t, root)
	if raw, err := keylessInvoke(t, binary, root, "preflight", "--check-only"); err != nil {
		t.Fatal("native preflight failed", err, string(raw))
	}
	if !reflect.DeepEqual(original, keylessTree(t, root)) {
		t.Fatal("native check-only wrote state")
	}
	raw, err := keylessInvoke(t, binary, root, "execute")
	if err != nil {
		t.Fatal("actual native roundtrip failed", err, string(raw))
	}
	var receipt researchBasketTaskResult
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	r := receipt.Result
	if receipt.Status != "TESTED" || r == nil || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || r.Full.InputError != "" || len(r.Trades) != 1 || len(r.Positions) != 0 {
		t.Fatalf("native did not settle exactly one roundtrip: %+v", receipt)
	}
	tr := r.Trades[0]
	if tr.Financials == nil || tr.Financials.Shares != 9 || tr.EntryTime != 10 || tr.ExitTime != 15 {
		t.Fatalf("native lot/time differs from predeclared oracle: %+v finances=%+v", tr, tr.Financials)
	}
	for name, pair := range map[string][2]float64{"gross": {tr.Financials.GrossPnL, -1.8}, "commission": {tr.Financials.Commission, 1.818}, "net": {tr.Financials.NetPnL, -3.618}, "cash": {r.Cash, 9996.382}, "equity": {r.Full.Capital, 9996.382}, "residual": {r.Accounting.ReconciliationResidual, 0}} {
		if math.Abs(pair[0]-pair[1]) > 1e-8 {
			t.Fatalf("native manual %s mismatch: %.12f != %.12f", name, pair[0], pair[1])
		}
	}
	if r.Clock == nil || r.Clock.ReservedCashAtDataEnd != 0 || r.EntryExecution.Filled != 1 || r.Accounting.Completed != 1 || receipt.ExecutionAuthorized || receipt.ValidatedOOS || receipt.LiveApproved {
		t.Fatal("reservation/accounting/authority boundary differs")
	}
	store, err := researchstore.OpenExisting(filepath.Join(root, "native/registry"), manifest, archive, task.CodeID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := store.List(10)
	if err != nil || len(ids) != 2 {
		t.Fatal("native cache/portfolio registry missing", ids, err)
	}
	kinds := map[string]int{}
	for _, id := range ids {
		state, err := store.Inspect(id)
		if err != nil || state.State != "TESTED" || state.Inputs == nil || state.Terminal == nil || state.Start.CodeID != task.CodeID {
			t.Fatal("native input/terminal chain incomplete", state, err)
		}
		kinds[state.Start.Kind]++
	}
	if kinds["SIGNAL_CACHE"] != 1 || kinds["BASKET"] != 1 {
		t.Fatal("unexpected native experiment chain", kinds)
	}
	before := keylessTree(t, root)
	if _, err := keylessInvoke(t, binary, root, "repeat"); err == nil {
		t.Fatal("successful task executed twice")
	}
	if !reflect.DeepEqual(before, keylessTree(t, root)) {
		t.Fatal("repeat changed settled native evidence")
	}
	t.Logf("KNP1_NATIVE_ROUNDTRIP shares=9 entry=10 exit=15 cash=%.12f gross=%.12f commission=%.12f net=%.12f", r.Cash, tr.Financials.GrossPnL, tr.Financials.Commission, tr.Financials.NetPnL)
}
