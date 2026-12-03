package aistrat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"tradertip/internal/durablefile"
)

func forecastStoreCal(value float64) *fCalibStore {
	return &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": {value}}}
}

func forecastStoreCommit(t *testing.T, s *AIStrategy, generation float64) *forecastSnapshot {
	t.Helper()
	u, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	defer u.close()
	net := newFnet()
	net.B2 = generation
	v, err := u.commit(net, forecastStoreCal(generation*.01), forecastStoreCal(generation*.02))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestForecastStoreBundleRoundTripOwnsModelsAndPreservesLegacy(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	if err := newFnet().save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	legacy, _ := os.ReadFile(s.forecastNetPath())
	u, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	net, cal := newFnet(), forecastStoreCal(.01)
	stored, err := u.commit(net, cal, forecastStoreCal(.02))
	u.close()
	if err != nil {
		t.Fatal(err)
	}
	net.B2, cal.Per["SBER"] = 99, [24]float64{99}
	if s.fnet.B2 != 0 || s.fCalib.Per["SBER"][0] != .01 {
		t.Fatal("caller retained mutable ownership of installed model")
	}
	got, err := readForecastSnapshot(s.cfg)
	if err != nil || got.id != stored.id || got.manifest.Parent != stored.manifest.Parent || got.network.B2 != 0 || got.networkCalibration.Per["SBER"][0] != .01 {
		t.Fatal("snapshot round trip lost components", err)
	}
	after, _ := os.ReadFile(s.forecastNetPath())
	if !bytes.Equal(after, legacy) {
		t.Fatal("migration rewrote legacy weights")
	}
	reader := NewAIStrategy(s.cfg, nil)
	if err := reader.loadForecastSnapshot(); err != nil || reader.Info().ForecastStorageID != stored.id || reader.sCalib.Per["SBER"][0] != .02 {
		t.Fatal("restart did not load the same complete set", err)
	}
}

func TestForecastStoreCorruptionBlocksFallbackCachesAndParameters(t *testing.T) {
	for _, kind := range []string{"head", "missing-head", "object", "missing", "interval"} {
		t.Run(kind, func(t *testing.T) {
			s := NewAIStrategy(trainingTestConfig(t), nil)
			if err := newFnet().save(s.forecastNetPath()); err != nil {
				t.Fatal(err)
			}
			stored := forecastStoreCommit(t, s, 1)
			switch kind {
			case "missing-head":
				if err := os.Remove(filepath.Join(forecastRoot(s.cfg), "current.json")); err != nil {
					t.Fatal(err)
				}
			case "head":
				if err := os.WriteFile(filepath.Join(forecastRoot(s.cfg), "current.json"), []byte(`{"version":1,"manifest":null}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "object":
				if err := os.WriteFile(stored.path(stored.manifest.Network), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(stored.path(stored.manifest.ShapeCalibration)); err != nil {
					t.Fatal(err)
				}
			case "interval":
				s.cfg.AnalysisIntervalMin = 10
			}
			day := forecastTrainingDay()
			s.forecastCachePut(fcKey{epoch: s.forecastEpoch.Load(), day: day.Format("2006-01-02"), ticker: "SBER", at: "0"}, []ForecastPoint{{Price: 999}})
			s.planCachePut(fcKey{epoch: s.forecastEpoch.Load(), day: day.Format("2006-01-02"), ticker: "SBER", at: "p"}, &ForecastTradePlan{Signal: "BUY"})
			if err := s.loadForecastSnapshot(); err == nil {
				t.Fatal("invalid new storage fell back to a valid legacy network")
			}
			if s.fnet != nil || s.fCalib != nil || s.sCalib != nil || s.Info().ForecastStorageError == "" || s.Info().ForecastStorageID != "" {
				t.Fatal("unverified forecast set still exposed as current")
			}
			if len(s.Forecast(day, "SBER")) != 0 {
				t.Fatal("failed storage retained a cached or fallback forecast")
			}
			for _, plan := range []*ForecastTradePlan{s.ForecastTradePlan(day, "SBER"), s.ForecastTradePlanAt(day, "SBER", day)} {
				if plan == nil || plan.Signal != "HOLD" || plan.Issue != "forecast_source_unavailable" || len(plan.Points) != 0 {
					t.Fatal("failed storage lost explicit refusal or retained a trading plan", plan)
				}
			}
			if _, err := s.SnapshotParameters(); err == nil {
				t.Fatal("invalid storage was hidden inside a captured AI component")
			}
		})
	}
}

func TestForecastStoreInjectedWriteFailuresPreserveCompleteHead(t *testing.T) {
	for failAt := 1; failAt <= 5; failAt++ {
		t.Run(strconv.Itoa(failAt), func(t *testing.T) {
			s := NewAIStrategy(trainingTestConfig(t), nil)
			before := forecastStoreCommit(t, s, 1)
			u, err := s.beginForecastUpdate()
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			u.write = func(path string, raw []byte, mode os.FileMode) error {
				calls++
				if calls == failAt {
					return errors.New("injected write failure")
				}
				return durablefile.Write(path, raw, mode)
			}
			net := newFnet()
			net.B2 = 2
			_, err = u.commit(net, forecastStoreCal(.03), forecastStoreCal(.04))
			u.close()
			if err == nil || calls != failAt {
				t.Fatal("failure injection missed a write", err, calls)
			}
			after, err := readForecastSnapshot(s.cfg)
			if err != nil || after.id != before.id || after.network.B2 != 1 || after.networkCalibration.Per["SBER"][0] != .01 || after.shapeCalibration.Per["SBER"][0] != .02 {
				t.Fatal("write failure produced mixed persisted generations", err)
			}
			if failAt == 5 && s.Info().ForecastStorageError == "" {
				t.Fatal("uncertain head write did not disable forecast decisions")
			}
		})
	}
}

func TestForecastStoreUncertainHeadWriteRequiresReload(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	forecastStoreCommit(t, s, 1)
	u, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	u.write = func(path string, raw []byte, mode os.FileMode) error {
		if err := durablefile.Write(path, raw, mode); err != nil {
			return err
		}
		if filepath.Base(path) == "current.json" {
			return errors.New("injected failure after atomic rename")
		}
		return nil
	}
	net := newFnet()
	net.B2 = 2
	_, err = u.commit(net, forecastStoreCal(.03), forecastStoreCal(.04))
	u.close()
	if err == nil || s.Info().ForecastStorageError == "" || s.forecastStoreAvailable() {
		t.Fatal("uncertain publication continued using old parameters")
	}
	if err := s.loadForecastSnapshot(); err != nil || !s.forecastStoreAvailable() || s.fnet.B2 != 2 || s.fCalib.Per["SBER"][0] != .03 || s.sCalib.Per["SBER"][0] != .04 {
		t.Fatal("verified recovery did not load the complete new generation", err)
	}
}

func TestForecastStoreCrashWorker(t *testing.T) {
	root := os.Getenv("TRADERTIP_FORECAST_TEST_ROOT")
	if root == "" {
		return // Parent test invokes this binary with an isolated explicit root.
	}
	stop, err := strconv.Atoi(os.Getenv("TRADERTIP_FORECAST_CRASH_AT"))
	if err != nil || stop < 1 || stop > 5 {
		t.Fatal("invalid crash fixture")
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	s := NewAIStrategy(cfg, nil)
	u, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	defer u.close()
	calls := 0
	u.write = func(path string, raw []byte, mode os.FileMode) error {
		if err := durablefile.Write(path, raw, mode); err != nil {
			return err
		}
		calls++
		if calls == stop {
			os.Exit(23) // A real process exit deliberately bypasses deferred unlock.
		}
		return nil
	}
	net := newFnet()
	net.B2 = 2
	if _, err := u.commit(net, forecastStoreCal(.03), forecastStoreCal(.04)); err != nil {
		t.Fatal(err)
	}
	t.Fatal("worker did not crash at the declared write")
}

func TestForecastStoreProcessCrashRecoversOneWholeGeneration(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for stop := 1; stop <= 5; stop++ {
		t.Run(strconv.Itoa(stop), func(t *testing.T) {
			s := NewAIStrategy(trainingTestConfig(t), nil)
			before := forecastStoreCommit(t, s, 1)
			cmd := exec.Command(executable, "-test.run=^TestForecastStoreCrashWorker$", "-test.count=1")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_FORECAST_TEST_ROOT=" + s.cfg.Storage.Path, "TRADERTIP_FORECAST_CRASH_AT=" + strconv.Itoa(stop)}
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 23 {
				t.Fatalf("worker did not exit at the controlled crash: %v %s", err, output)
			}
			after, err := readForecastSnapshot(s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if stop < 5 {
				if after.id != before.id || after.network.B2 != 1 || after.networkCalibration.Per["SBER"][0] != .01 || after.shapeCalibration.Per["SBER"][0] != .02 {
					t.Fatal("crash before head exposed mixed generations")
				}
			} else if after.id == before.id || after.network.B2 != 2 || after.networkCalibration.Per["SBER"][0] != .03 || after.shapeCalibration.Per["SBER"][0] != .04 {
				t.Fatal("crash after head did not expose the complete new generation")
			}
			// The OS, not a stale lock filename, releases the dead writer's lock.
			u, err := s.beginForecastUpdate()
			if err != nil {
				t.Fatal("dead process left the storage permanently locked", err)
			}
			u.close()
		})
	}
}

func TestForecastStoreChangedLegacyParentIsNotOverwritten(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	if err := newFnet().save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	u, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	defer u.close()
	changed := newFnet()
	changed.B2 = 7
	if err := changed.save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := u.commit(newFnet(), nil, nil); err == nil {
		t.Fatal("a stale trainer silently migrated a changed legacy source")
	}
	if _, err := os.Stat(filepath.Join(forecastRoot(s.cfg), "current.json")); !os.IsNotExist(err) {
		t.Fatal("stale preparation created an active head")
	}
}

func TestForecastStoreStrictParsersRejectNullMissingUnknownAndWrongSizes(t *testing.T) {
	raw, _ := json.Marshal(newFnet())
	for _, invalid := range [][]byte{
		bytes.Replace(raw, []byte(`"B2":0`), []byte(`"B2":null`), 1),
		bytes.Replace(raw, []byte(`"B2":0`), []byte(`"B2":0,"unknown":1`), 1),
		bytes.Replace(raw, []byte(`"B2":0`), []byte(`"B2":0,"B2":1`), 1),
		[]byte(`{"W1":[],"B1":[],"W2":[],"B2":0}`),
		append(append([]byte{}, raw...), []byte(`{}`)...),
	} {
		if _, err := parseForecastNetwork(invalid); err == nil {
			t.Fatal("malformed network accepted")
		}
	}
	for _, raw := range []string{`{"step":5,"per":{"SBER":[1]}}`, `{"step":5,"per":null}`, `{"step":10,"per":{}}`, `{"step":5,"per":{},"unknown":true}`} {
		if _, err := parseForecastCalibration([]byte(raw), 5); err == nil {
			t.Fatal("malformed calibration accepted", raw)
		}
	}
}

func TestForecastStoreConcurrentReadersNeverMixComponents(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	forecastStoreCommit(t, s, 1)
	var wg sync.WaitGroup
	for reader := 0; reader < 2; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				state, err := readForecastSnapshot(s.cfg)
				if err != nil {
					t.Error(err)
					return
				}
				g := state.network.B2
				if state.networkCalibration.Per["SBER"][0] != g*.01 || state.shapeCalibration.Per["SBER"][0] != g*.02 {
					t.Error(fmt.Sprintf("reader mixed network/calibration generations at %v", g))
					return
				}
				// The public calibration accessor must use the same parameter lock.
				if value := s.calibFor("SBER"); value == nil {
					t.Error("committed calibration disappeared during a replacement")
					return
				}
			}
		}()
	}
	for i := 2; i < 7; i++ {
		forecastStoreCommit(t, s, float64(i))
	}
	wg.Wait()
}
