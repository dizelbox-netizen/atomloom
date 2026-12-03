package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func checkpointFixtureConfig(root string) Config {
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	cfg.Model.ValDays = 1
	cfg.Model.Trees = 4
	cfg.Model.Depth = 2
	return cfg
}
func TestResearchCheckpointLegacyCrashHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_READSET_CRASH")
	if root == "" {
		t.Skip("explicit synthetic child only")
	}
	cfg := checkpointFixtureConfig(root)
	raw, _ := cfg.Dir("raw")
	for i := 1; i <= 3; i++ {
		writeWSDay(t, raw, forecastDate(time.Now()).AddDate(0, 0, -i), "SYNTH", vsDay(100+float64(i)))
	}
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "catch-up staged day") {
			os.Exit(73)
		}
	})
	t.Fatal("crash boundary not reached", s.CatchUpClassifierContext(context.Background()))
}
func TestResearchCheckpointLegacyCrashReadSetPreserved(t *testing.T) {
	root := t.TempDir()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestResearchCheckpointLegacyCrashHelper$", "-test.v")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_READSET_CRASH=" + root}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("actual crash boundary not reached: %v %s", err, out)
	}
	cfg := checkpointFixtureConfig(root)
	day := forecastDate(time.Now())
	v, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || v == nil || v.last.Kind != "start" {
		t.Fatal("actual unfinished public attempt absent", err)
	}
	path := filepath.Join(dailyJobRoot(cfg, day), "inputs", v.last.Attempt, "current.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("consumed reads lost their attempt binding after process death", err)
	}
	var head struct {
		Reads int `json:"reads"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Reads < 1 {
		t.Fatal("crashed read set lacks actual reads")
	}
}

func checkpointRun(t *testing.T, s *AIStrategy, task func(context.Context, *CatchUpReport) error) (*CatchUpReport, error) {
	t.Helper()
	ctx, cancel, w, err := s.workerContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	return s.runWorkerResearch(ctx, w, "classifier", task)
}
func checkpointTerminal(t *testing.T, cfg Config) (*dailyJobView, researchInputReceipt, researchCheckpointHead) {
	t.Helper()
	day := forecastDate(time.Now())
	v, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || v == nil || v.last.Kind != "terminal" {
		t.Fatal("actual terminal missing", err, v)
	}
	receipt, head, id, err := readResearchCheckpointContext(context.Background(), cfg, day, v.last.Attempt, dailyEventID(v.start))
	if err != nil || id != v.last.End.InputCheckpointSHA256 || head.Receipt != v.last.End.InputsSHA256 {
		t.Fatal("terminal checkpoint binding", err)
	}
	saved, err := readResearchReceipt(context.Background(), cfg, v.last.End.InputsSHA256)
	if err != nil || !reflect.DeepEqual(saved, receipt) {
		t.Fatal("checkpoint replay differs from exact final receipt", err)
	}
	return v, receipt, head
}

// archiveGuard consumes this explicit preflight observation before checkpoint
// attachment. It belongs to the seed, while Count covers subsequent task nodes.
func checkpointImportAbsenceSeed(t *testing.T, cfg Config, head researchCheckpointHead) researchInputReceipt {
	t.Helper()
	seed, err := readResearchReceipt(context.Background(), cfg, head.Seed)
	if err != nil || !seed.Complete || seed.Reads != 1 || len(seed.Entries) != 1 {
		t.Fatal("exact preflight seed unavailable", seed, err)
	}
	entry := seed.Entries[0]
	if entry.Path != "models/historical-import/active.json" || entry.Kind != "file" || len(entry.Versions) != 1 || entry.Versions[0] != (researchReadVersion{State: "absent", Reads: 1}) {
		t.Fatal("preflight absence changed or lost", entry)
	}
	if head.Reads != seed.Reads+head.Count {
		t.Fatal("seed and acknowledged task reads diverged", head, seed)
	}
	return seed
}

func TestResearchCheckpointVersionsFailuresCancellationAndTerminalBinding(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	path := filepath.Join(cfg.BaseDir(), "models", "SYNTH.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("alpha"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
		for _, value := range []string{"alpha", "alpha", "beta", "alpha"} {
			if err := os.WriteFile(path, []byte(value), 0600); err != nil {
				return err
			}
			raw, err := trainingReadContext(ctx, path, 100)
			if err != nil || string(raw) != value {
				t.Fatal(err)
			}
		}
		if _, err := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", "absent"), 100); !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if _, err := researchReadDirContext(ctx, filepath.Join(cfg.BaseDir(), "models")); err != nil {
			return err
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := trainingReadContext(canceled, path, 100); !errors.Is(err, context.Canceled) {
			t.Fatal("canceled read lost", err)
		}
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	v, receipt, head := checkpointTerminal(t, cfg)
	checkpointImportAbsenceSeed(t, cfg, head)
	if v.last.End.Status != "canceled" || head.Count != 7 || head.Reads != 8 || receipt.Reads != 8 || !receipt.Complete {
		t.Fatal("wrong acknowledged canceled attempt", head, receipt)
	}
	var versions []researchReadVersion
	for _, entry := range receipt.Entries {
		if entry.Path == "models/SYNTH.txt" && entry.Kind == "file" {
			versions = entry.Versions
		}
	}
	if len(versions) != 4 || versions[0].Reads != 2 || versions[0].SHA256 != versions[2].SHA256 || versions[1].SHA256 == versions[0].SHA256 || versions[3].State != "canceled" || versions[3].SHA256 != "" {
		t.Fatal("versions/failure invented or lost", versions)
	}
	if _, err := checkpointRun(t, s, func(context.Context, *CatchUpReport) error { return nil }); err != nil {
		t.Fatal("canceled checkpoint cannot retry", err)
	}
	if v, _, _ := checkpointTerminal(t, cfg); v.head.Count != 4 {
		t.Fatal("old attempt overwritten", v.head.Count)
	}
}
func TestResearchCheckpointCrashRecoversPrefixWithoutOriginalSources(t *testing.T) {
	// The baseline assertion already launches an actual child; this separate
	// instance independently reconstructs every acknowledged prefix observation.
	root := t.TempDir()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestResearchCheckpointLegacyCrashHelper$", "-test.v")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_READSET_CRASH=" + root}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("crash not reached: %v %s", err, out)
	}
	cfg := checkpointFixtureConfig(root)
	day := forecastDate(time.Now())
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil {
		t.Fatal(err)
	}
	before, head, id, err := readResearchCheckpointContext(context.Background(), cfg, day, view.last.Attempt, dailyEventID(view.start))
	if err != nil || head.Count == 0 || head.Receipt != "" || before.Reads == 0 {
		t.Fatal("crash prefix missing", err, head)
	}
	if err := os.RemoveAll(filepath.Join(cfg.BaseDir(), "raw")); err != nil {
		t.Fatal(err)
	}
	after, _, afterID, err := readResearchCheckpointContext(context.Background(), cfg, day, view.last.Attempt, dailyEventID(view.start))
	if err != nil || id != afterID || !reflect.DeepEqual(before, after) {
		t.Fatal("prefix depends on removed sources", err)
	}
	rawInputs := 0
	for _, entry := range after.Entries {
		for _, version := range entry.Versions {
			if version.State == "read" {
				bytes, err := trainingReadContext(context.Background(), researchInputObject(cfg, version.SHA256), trainingMaxBytes)
				if err != nil || trainingHash(bytes) != version.SHA256 || len(bytes) != version.Bytes {
					t.Fatal("copied prefix bytes lost", err)
				}
				if strings.HasPrefix(entry.Path, "raw/") {
					rawInputs++
				}
			}
		}
	}
	if rawInputs == 0 {
		t.Fatal("actual raw boundary not captured")
	}
	status := NewAIStrategy(cfg, nil).LatestResearchStatus(context.Background())
	if status.InputCheckpointState != "declared_open" || status.InputCheckpointReads != head.Reads || status.InputCheckpointChainVerified || status.WorkerLivenessAttested {
		t.Fatal("crashed prefix metadata inferred liveness/integrity", status)
	}
	restarted := NewAIStrategy(cfg, nil)
	if r := restarted.CatchUpRetrainContext(context.Background()); !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
		t.Fatal("readset recovery lifted review", r)
	}
	_, _, lastID, err := readResearchCheckpointContext(context.Background(), cfg, day, view.last.Attempt, dailyEventID(view.start))
	if err != nil || lastID != id {
		t.Fatal("refusal rewrote checkpoint", err)
	}
}
func TestResearchCheckpointFailureCannotDeliverUnjournaledBytes(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	path := filepath.Join(cfg.BaseDir(), "models", "SYNTH.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("synthetic owned bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	day := forecastDate(time.Now())
	blocked := false
	s.log = func(line string) {
		if strings.Contains(line, "worker research start evidence committed") {
			view, err := readDailyJob(context.Background(), cfg, day, false)
			if err != nil {
				t.Error(err)
				return
			}
			head := filepath.Join(researchCheckpointRoot(cfg, day, view.last.Attempt), "current.json")
			if err := os.Remove(head); err != nil {
				t.Error(err)
				return
			}
			if err := os.Mkdir(head, 0700); err != nil {
				t.Error(err)
				return
			}
			blocked = true
		}
	}
	called := false
	_, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
		raw, err := trainingReadContext(ctx, path, 100)
		if raw != nil || !errors.Is(err, ErrDailyResearchReview) {
			t.Error("unacknowledged bytes handed to caller", string(raw), err)
		}
		called = true
		return err
	})
	if !blocked || !called || !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("failed checkpoint boundary not exercised", blocked, called, err)
	}
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || view.last.Kind != "start" {
		t.Fatal("uncertain checkpoint gained terminal acknowledgement", err)
	}
	if r := s.CatchUpClassifierContext(context.Background()); !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
		t.Fatal("uncertainty bypassed", r)
	}
}
func TestResearchCheckpointCorruptionRollbackAndForeignReferencesRefuseReuse(t *testing.T) {
	for _, kind := range []string{"event", "missing_event", "extra_event", "head", "foreign", "rollback", "start"} {
		t.Run(kind, func(t *testing.T) {
			for _, format := range []struct {
				name   string
				legacy bool
			}{{"legacy", true}, {"bundle", false}} {
				t.Run(format.name, func(t *testing.T) {
					s, cfg := catchUpAtomicFixture(t)
					if format.legacy {
						// Keep the original per-node corruption checks on actual v1
						// output, and test v2's canonical event bundle independently.
						cfg.CatchUpWork.MaxPendingBytes = 64
						s = NewAIStrategy(cfg, nil)
					}
					path := filepath.Join(cfg.BaseDir(), "models", "absent")
					if _, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
						for i := 0; i < 2; i++ {
							_, err := trainingReadContext(ctx, path, 100)
							if !os.IsNotExist(err) {
								return err
							}
						}
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					view, _, head := checkpointTerminal(t, cfg)
					if format.legacy && head.Version != 1 || !format.legacy && head.Version != 2 {
						t.Fatal("requested checkpoint format was not exercised", head.Version)
					}
					root := researchCheckpointRoot(cfg, forecastDate(time.Now()), view.last.Attempt)
					switch kind {
					case "event":
						path := researchCheckpointNodePath(root, 1)
						if head.Version == 2 {
							path = researchCheckpointBundlePath(cfg, head)
						}
						if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
							t.Fatal(err)
						}
					case "missing_event":
						if err := os.Remove(researchCheckpointNodePath(root, 1)); err != nil {
							t.Fatal(err)
						}
					case "extra_event":
						if err := os.WriteFile(researchCheckpointNodePath(root, 3), []byte("unacknowledged tail"), 0600); err != nil {
							t.Fatal(err)
						}
					case "head":
						if err := os.Remove(filepath.Join(root, "current.json")); err != nil {
							t.Fatal(err)
						}
					default:
						if kind == "foreign" {
							head.Storage = strings.Repeat("0", 64)
						}
						if kind == "start" {
							head.Start = strings.Repeat("0", 64)
						}
						if kind == "rollback" {
							raw, err := os.ReadFile(researchCheckpointNodePath(root, 1))
							if err != nil {
								t.Fatal(err)
							}
							head.Count = 1
							head.Reads--
							head.Last = trainingHash(raw)
						}
						raw, _ := json.Marshal(head)
						if err := os.WriteFile(filepath.Join(root, "current.json"), raw, 0600); err != nil {
							t.Fatal(err)
						}
					}
					if r := s.CatchUpClassifierContext(context.Background()); !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
						t.Fatal("bad checkpoint reused", r)
					}
					if s.Trained() || catchUpView(t, cfg).Model != "" {
						t.Fatal("corruption trained model")
					}
				})
			}
		})
	}
}
func TestResearchCheckpointResourceRefusalIsRetryableAndStrict(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	task := func(ctx context.Context, _ *CatchUpReport) error {
		_, err := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", "absent"), 100)
		if !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if _, err := checkpointRun(t, s, task); err != nil {
		t.Fatal(err)
	}
	view, _, _ := checkpointTerminal(t, cfg)
	old := view.head
	limits := DefaultWorkLimits()
	limits.MaxInputFiles = 1
	ctx, cancel, work, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if _, err := s.runWorkerResearch(ctx, work, "classifier", task); !errors.Is(err, ErrWorkBudget) || errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("budget refusal became permanent review", err)
	}
	if barrier, err := readDailyBarrier(context.Background(), cfg); err != nil || barrier.State != "terminal" {
		t.Fatal("refusal changed barrier", err)
	}
	if v, err := readDailyJob(context.Background(), cfg, forecastDate(time.Now()), true); err != nil || v.head != old {
		t.Fatal("refusal changed attempt history", err)
	}
	if _, err := checkpointRun(t, s, task); err != nil {
		t.Fatal("bounded retry", err)
	}
	for _, v := range []researchReadVersion{{State: "read", Reads: 1}, {State: "absent", Reads: 1, Bytes: 1}, {State: "unavailable", Reads: 0}, {State: "guessed", Reads: 1}} {
		if validResearchVersion(v) {
			t.Fatal("invalid version accepted", v)
		}
	}
}

func TestResearchCheckpointIncompleteAttemptStillProtectsCopiedPrefix(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	path := filepath.Join(cfg.BaseDir(), "models", "SYNTH.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
		if _, err := trainingReadContext(ctx, path, 100); err != nil {
			return err
		}
		return observeResearchRead(ctx, filepath.Join(cfg.BaseDir(), "unscoped", "synthetic.txt"), "file", nil, nil)
	})
	if err == nil {
		t.Fatal("unscoped input accepted")
	}
	v, receipt, _ := checkpointTerminal(t, cfg)
	if receipt.Complete || v.last.End.Status != "failed" {
		t.Fatal("incomplete attempt claimed success", v.last.End)
	}
	if err := os.WriteFile(researchInputObject(cfg, trainingHash([]byte("synthetic"))), []byte("corrupted synthetic prefix"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := s.CatchUpClassifierContext(context.Background()); !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
		t.Fatal("failed attempt bypassed copied-prefix integrity", r)
	}
}
