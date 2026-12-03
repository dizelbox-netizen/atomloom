package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestResearchInputsMissingReadsConsumeFileBudget(t *testing.T) {
	cfg := trainingTestConfig(t)
	limits := DefaultWorkLimits()
	limits.MaxInputFiles = 1
	ctx, cancel, work, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	root := filepath.Join(cfg.BaseDir(), "raw")
	if _, err := trainingReadContext(ctx, filepath.Join(root, "FIRST.txt"), 1024); !os.IsNotExist(err) {
		t.Fatal("first absent observation", err)
	}
	if _, err := trainingReadContext(ctx, filepath.Join(root, "SECOND.txt"), 1024); !errors.Is(err, ErrWorkBudget) {
		t.Fatal("second absent target bypassed configured file allowance", err)
	}
	if usage := work.snapshot(); usage.Files != 1 || usage.Bytes != 0 {
		t.Fatal("attempted file budget", usage)
	}
}

func TestResearchInputsExactVersionsAbsenceAndImmutableCopies(t *testing.T) {
	cfg := trainingTestConfig(t)
	capture := newResearchCapture(cfg)
	ctx := withResearchCapture(context.Background(), capture)
	path := filepath.Join(cfg.BaseDir(), "raw", "SYNTH.txt")
	if _, err := trainingReadContext(ctx, path, 1024); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{"first exact bytes\n", "first exact bytes\n", "changed exact bytes\n"} {
		if err := os.WriteFile(path, []byte(payload), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := trainingReadContext(ctx, path, 1024)
		if err != nil || string(got) != payload {
			t.Fatal("captured read changed payload", string(got), err)
		}
		got[0] = '!'
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := trainingReadContext(ctx, path, 1024); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	snapshot := capture.snapshot()
	if !snapshot.Complete || snapshot.Reads != 5 || len(snapshot.Entries) != 1 || len(snapshot.Entries[0].Versions) != 4 {
		t.Fatal("read/version/absence history lost", snapshot)
	}
	versions := snapshot.Entries[0].Versions
	if versions[0].State != "absent" || versions[1].Reads != 2 || versions[3].State != "absent" {
		t.Fatal(versions)
	}
	for i, want := range []string{"first exact bytes\n", "changed exact bytes\n"} {
		raw, err := trainingRead(researchInputObject(cfg, versions[i+1].SHA256), 1024)
		if err != nil || string(raw) != want {
			t.Fatal("immutable copy followed caller/source mutation", string(raw), err)
		}
	}
	id, err := saveResearchReceipt(cfg, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readResearchReceipt(context.Background(), cfg, id)
	if err != nil || !reflect.DeepEqual(got, snapshot) {
		t.Fatal("receipt round trip", err)
	}
	if err := verifyResearchReceipt(context.Background(), cfg, id); err != nil {
		t.Fatal("original source removal invalidated immutable evidence", err)
	}
}

func TestResearchInputsWalkMatchesStandardSemantics(t *testing.T) {
	for _, mode := range []string{"all", "skipdir", "skipfile", "skipall", "failure"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			root := filepath.Join(cfg.BaseDir(), "raw")
			for _, name := range []string{"a/first.txt", "a/stop.txt", "a/zlast.txt", "b/one.txt", "b/sub/two.txt", "c/skipall.txt", "z/last.txt", ".hidden/not-read.txt"} {
				p := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("synthetic"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			collect := func(result *[]string) fs.WalkDirFunc {
				return func(path string, entry fs.DirEntry, err error) error {
					rel, _ := filepath.Rel(root, path)
					*result = append(*result, filepath.ToSlash(rel))
					if err != nil {
						return err
					}
					if strings.HasPrefix(entry.Name(), ".") && path != root {
						return filepath.SkipDir
					}
					switch {
					case mode == "skipdir" && rel == "b":
						return filepath.SkipDir
					case mode == "skipfile" && entry.Name() == "stop.txt":
						return filepath.SkipDir
					case mode == "skipall" && entry.Name() == "skipall.txt":
						return filepath.SkipAll
					case mode == "failure" && entry.Name() == "stop.txt":
						return errors.New("fixture failure")
					}
					return nil
				}
			}
			var want, got []string
			first := filepath.WalkDir(root, collect(&want))
			ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
			second := researchWalkDirContext(ctx, root, collect(&got))
			if (first == nil) != (second == nil) || !reflect.DeepEqual(want, got) {
				t.Fatal("walk changed selection/order/skip behavior", want, got, first, second)
			}
		})
	}
}

func TestResearchInputsWorkflowFailureRetainsWarmupInputs(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	before := catchUpView(t, cfg).id
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "catch-up staged day") {
			cancel()
		}
	}
	if err := s.ResearchDayContext(ctx, day); !errors.Is(err, context.Canceled) {
		t.Fatal("actual workflow cancellation", err)
	}
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || view.last.End.Status != "canceled" || !view.last.End.InputsComplete || view.last.End.InputsSHA256 == "" {
		t.Fatal("failed input receipt not committed", err, view)
	}
	receipt, err := readResearchReceipt(context.Background(), cfg, view.last.End.InputsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	raw, absent, dirs := 0, 0, 0
	for _, entry := range receipt.Entries {
		if strings.HasPrefix(entry.Path, "raw/") && entry.Kind == "file" {
			raw++
		}
		if entry.Kind == "directory" {
			dirs++
		}
		for _, v := range entry.Versions {
			if v.State == "absent" {
				absent++
			}
		}
	}
	if raw < 3 || absent == 0 || dirs == 0 || catchUpView(t, cfg).id != before {
		t.Fatal("warmup/absence/selection evidence missing or model changed", raw, absent, dirs)
	}
	if err := verifyResearchReceipt(context.Background(), cfg, view.last.End.InputsSHA256); err != nil {
		t.Fatal(err)
	}
}

func TestResearchInputsSuccessfulDayBindsInputsAndRejectsCorruptCopies(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	if err := s.ResearchDayContext(context.Background(), day); err != nil {
		t.Fatal(err)
	}
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || view.last.End.Status != "completed" || !view.last.End.InputsComplete {
		t.Fatal("complete daily evidence", err)
	}
	id := view.last.End.InputsSHA256
	if err := verifyResearchReceipt(context.Background(), cfg, id); err != nil {
		t.Fatal(err)
	}
	status := s.DailyResearchStatus(context.Background(), day)
	if status.InputsSHA256 != id || !status.InputsComplete || status.ExecutionAuthorized {
		t.Fatal("input status changed authority", status)
	}
	receipt, err := readResearchReceipt(context.Background(), cfg, id)
	if err != nil {
		t.Fatal(err)
	}
	object := ""
	for _, entry := range receipt.Entries {
		if entry.Kind == "file" && strings.HasPrefix(entry.Path, "raw/") {
			for _, v := range entry.Versions {
				if v.State == "read" {
					object = v.SHA256
					break
				}
			}
		}
		if object != "" {
			break
		}
	}
	if object == "" {
		t.Fatal("raw input copy absent")
	}
	if err := os.WriteFile(researchInputObject(cfg, object), []byte("damaged synthetic copy"), 0600); err != nil {
		t.Fatal(err)
	}
	before := catchUpView(t, cfg).id
	if err := s.ResearchDayContext(context.Background(), day); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("damaged captured input became confirmed repeat", err)
	}
	if catchUpView(t, cfg).id != before {
		t.Fatal("broken evidence changed model")
	}
}

func TestResearchInputsCaptureCancellationAndBoundariesRefuseIncompleteClaims(t *testing.T) {
	cfg := trainingTestConfig(t)
	path := filepath.Join(cfg.BaseDir(), "raw", "SYNTH.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("exact"), 0600); err != nil {
		t.Fatal(err)
	}
	capture := newResearchCapture(cfg)
	ctx, cancel := context.WithCancel(withResearchCapture(context.Background(), capture))
	cancel()
	if _, err := trainingReadContext(ctx, path, 1024); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(researchInputRoot(cfg)); !os.IsNotExist(err) {
		t.Fatal("canceled IO archived data", err)
	}
	snapshot := capture.snapshot()
	if !snapshot.Complete || snapshot.Reads != 1 || snapshot.Entries[0].Versions[0].State != "canceled" {
		t.Fatal("canceled read invented bytes", snapshot)
	}
	capture = newResearchCapture(cfg)
	capture.metadataBytes = researchReceiptMaxBytes
	if raw, err := trainingReadContext(withResearchCapture(context.Background(), capture), path, 1024); err == nil || raw != nil {
		t.Fatal("capture refusal supplied unrecorded data")
	}
	snapshot = capture.snapshot()
	if snapshot.Complete || snapshot.Issue == "" {
		t.Fatal("metadata truncation hidden")
	}
	id, err := saveResearchReceipt(cfg, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readResearchReceipt(context.Background(), cfg, id); err != nil {
		t.Fatal("incomplete receipt unreadable", err)
	}
	if err := verifyResearchReceipt(context.Background(), cfg, id); err == nil {
		t.Fatal("incomplete capture admitted")
	}
}

func TestResearchInputsReceiptCodecsAndDirectoryVersionsAreStrict(t *testing.T) {
	cfg := trainingTestConfig(t)
	capture := newResearchCapture(cfg)
	ctx := withResearchCapture(context.Background(), capture)
	root := filepath.Join(cfg.BaseDir(), "raw")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := researchReadDirContext(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "SYNTH.txt"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := researchReadDirContext(ctx, root); err != nil {
		t.Fatal(err)
	}
	snapshot := capture.snapshot()
	if len(snapshot.Entries) != 1 || len(snapshot.Entries[0].Versions) != 2 {
		t.Fatal("directory versions collapsed", snapshot)
	}
	id, err := saveResearchReceipt(cfg, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyResearchReceipt(context.Background(), cfg, id); err != nil {
		t.Fatal(err)
	}
	if _, ok := researchInputPath(cfg, filepath.Join(cfg.BaseDir(), "labeled", "2026", "10", "01", ".covered")); !ok {
		t.Fatal("declared legacy coverage input refused")
	}
	for _, kind := range []string{"schema", "counts", "failure_bytes", "overflow", "duplicate", "object_id", "negative"} {
		raw, _ := json.Marshal(snapshot)
		var bad researchInputReceipt
		if err := json.Unmarshal(raw, &bad); err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "schema":
			bad.Schema = "unknown-v99"
		case "counts":
			bad.Reads++
		case "failure_bytes":
			bad.Entries[0].Versions[0].State = "absent"
		case "overflow":
			bad.Entries[0].Versions[0].Reads = int(^uint(0) >> 1)
		case "duplicate":
			bad.Entries = append(bad.Entries, bad.Entries[0])
		case "object_id":
			bad.Entries[0].Versions[0].SHA256 = "not-a-hash"
		case "negative":
			bad.Entries[0].Versions[0].Reads = -1
		}
		raw, _ = json.Marshal(bad)
		badID, err := putResearchInput(context.Background(), cfg, raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := readResearchReceipt(context.Background(), cfg, badID); err == nil {
			t.Fatal("malformed receipt accepted", kind)
		}
		if _, err := saveResearchReceipt(cfg, bad); err == nil {
			t.Fatal("producer acknowledged invalid receipt", kind)
		}
	}
}
