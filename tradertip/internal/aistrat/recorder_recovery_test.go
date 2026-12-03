package aistrat

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRecorderRecoveryCapacityPolicyIsRuntimeAndStrict(t *testing.T) {
	if err := checkParameterContracts(); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := DecodeConfigSource([]byte(`{"catch_up_work":{"max_pending_rows":3,"max_pending_bytes":2048}}`))
	if err != nil || cfg.CatchUpWork.MaxPendingRows != 3 || cfg.CatchUpWork.MaxPendingBytes != 2048 {
		t.Fatal("pending policy not decoded", err)
	}
	a := DefaultConfig()
	b := a.Clone()
	b.CatchUpWork = cfg.CatchUpWork
	x, _ := parameterConfigJSON(a)
	y, _ := parameterConfigJSON(b)
	if string(x) != string(y) {
		t.Fatal("pending capacity changed predictor identity")
	}
	for _, raw := range []string{`{"catch_up_work":{"max_pending_rows":-1}}`, `{"catch_up_work":{"max_pending_bytes":-1}}`, `{"catch_up_work":{"max_pending_rows":1000001}}`, `{"catch_up_work":{"max_pending_bytes":33554433}}`} {
		if _, _, err := DecodeConfigSource([]byte(raw)); err == nil {
			t.Fatal("invalid capacity policy accepted", raw)
		}
	}
}

func TestRecorderRecoveryUncheckpointedBadTailCannotResume(t *testing.T) {
	for _, kind := range []string{"partial", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Storage.Path = t.TempDir()
			r := NewDataRecorder(cfg, nil)
			row := mkBar(forecastDate(time.Now()).Add(10*time.Hour), 100)
			next := mkBar(row.Bar.Time.Add(time.Minute), 101)
			tail := encodeLine(next)
			if kind == "partial" {
				tail = tail[:len(tail)/2]
			} else {
				tail = next.Bar.Time.Format(time.RFC3339) + "\tBROKEN\n"
			}
			path := r.dayPath(row.Bar.Time, row.Ticker)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			data := encodeLine(row) + tail
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			err := r.startRecording()
			defer r.endRecording()
			if err == nil || r.running {
				t.Fatal("uncheckpointed uncertain raw tail became a healthy writer")
			}
			after, _ := os.ReadFile(path)
			if string(after) != data {
				t.Fatal("startup silently rewrote the uncertain tail")
			}
		})
	}
}

func recoveryQueuedFixture(t *testing.T, two bool) (*DataRecorder, Config, []BarRecord, string) {
	t.Helper()
	r, cfg, row, path := recorderFlushFailureFixture(t)
	rows := []BarRecord{row}
	if two {
		next := mkBar(row.Bar.Time.Add(time.Minute), 101)
		r.recordBar(next)
		rows = append(rows, next)
	}
	if err := r.endRecording(); err == nil || !r.rawPendingPersisted || r.rawWriterRelease != nil {
		t.Fatal("fixture did not durably retain pending data and release the lease", err)
	}
	return r, cfg, rows, path
}

func TestRecorderRecoveryRejectsDamagedMissingAndForeignState(t *testing.T) {
	for _, kind := range []string{"invalid", "null rows", "future version", "foreign storage", "future clock", "invalid row", "duplicate row", "invalid ticker", "missing", "bad activation", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			_, cfg, rows, rawPath := recoveryQueuedFixture(t, false)
			path := rawRecoveryPath(cfg)
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var wire rawRecoveryWire
			if err := json.Unmarshal(original, &wire); err != nil {
				t.Fatal(err)
			}
			modified := []byte(nil)
			switch kind {
			case "invalid":
				modified = []byte("broken checkpoint")
			case "null rows":
				wire.Rows = nil
			case "future version":
				wire.Version++
			case "foreign storage":
				wire.StorageSHA256 = strings.Repeat("0", 64)
			case "future clock":
				wire.SavedAt = time.Now().Add(time.Hour)
			case "invalid row":
				wire.Rows[rows[0].Ticker][0] = "invalid\n"
			case "duplicate row":
				wire.Rows[rows[0].Ticker] = append(wire.Rows[rows[0].Ticker], wire.Rows[rows[0].Ticker][0])
			case "invalid ticker":
				wire.Rows["../OTHER"] = wire.Rows[rows[0].Ticker]
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "bad activation":
				if err := os.WriteFile(filepath.Join(rawRecoveryRoot(cfg), "activated.json"), []byte(`{"version":2}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(cfg.BaseDir(), "synthetic-pending-copy.json")
				if err := os.WriteFile(target, original, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			if kind != "missing" && kind != "bad activation" && kind != "symlink" {
				if modified == nil {
					modified, err = json.Marshal(wire)
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(path, modified, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			r := NewDataRecorder(cfg, nil)
			if err := r.startRecording(); err == nil || r.running {
				t.Fatal("damaged recovery state became a fresh recording session", err)
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Fatal("failed read overwrote its input")
			}
			if st, err := os.Stat(rawPath); err != nil || !st.IsDir() {
				t.Fatal("recovery modified the obstructed raw path", err)
			}
		})
	}
}

func TestRecorderRecoveryCapacityRefusalAndBudgetShrinkPreserveHead(t *testing.T) {
	for _, kind := range []string{"rows", "bytes"} {
		t.Run(kind, func(t *testing.T) {
			_, cfg, rows, path := recoveryQueuedFixture(t, true)
			before, err := os.ReadFile(rawRecoveryPath(cfg))
			if err != nil {
				t.Fatal(err)
			}
			small := cfg.Clone()
			if kind == "rows" {
				small.CatchUpWork.MaxPendingRows = 1
			} else {
				small.CatchUpWork.MaxPendingBytes = 1
			}
			r := NewDataRecorder(small, nil)
			if err := r.startRecording(); err == nil || r.running {
				t.Fatal("smaller capacity erased an existing queue", err)
			}
			after, _ := os.ReadFile(rawRecoveryPath(cfg))
			if string(before) != string(after) {
				t.Fatal("capacity refusal changed the head")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			r.cfg.CatchUpWork = cfg.CatchUpWork
			if err := r.startRecording(); err != nil {
				t.Fatal("restored policy did not resume", err)
			}
			defer r.endRecording()
			raw, _ := os.ReadFile(path)
			if string(raw) != encodeLine(rows[0])+encodeLine(rows[1]) {
				t.Fatal("restored queue was lost or reordered")
			}
		})
	}
}

func TestRecorderRecoveryCheckpointSaveFailureAndCancellationKeepMemory(t *testing.T) {
	for _, kind := range []string{"filesystem", "canceled"} {
		t.Run(kind, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Storage.Path = t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			once := false
			r := NewDataRecorder(cfg, func(line string) {
				if once || !strings.Contains(line, "raw recovery committing") {
					return
				}
				once = true
				if kind == "canceled" {
					cancel()
				} else if err := os.Mkdir(rawRecoveryPath(cfg), 0700); err != nil {
					t.Error(err)
				}
			})
			if err := r.startRecording(); err != nil {
				t.Fatal(err)
			}
			now := forecastDate(time.Now()).Add(10 * time.Hour)
			row := mkBar(now, 100)
			path := r.dayPath(row.Bar.Time, row.Ticker)
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			if err := r.recordBarContext(ctx, row); err == nil || len(r.pend[row.Ticker]) != 1 || r.rawPendingPersisted {
				t.Fatal("failed save silently acknowledged or lost the row", err)
			}
			s := NewAIStrategy(cfg, nil)
			s.rec = r
			if err := s.rawHistoryReadyContext(context.Background()); err == nil {
				t.Fatal("unpersisted local data was ignored by historical training guard")
			}
			if kind == "filesystem" {
				if err := os.Remove(rawRecoveryPath(cfg)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := r.endRecording(); err != nil {
				t.Fatal("fresh bounded retry failed", err)
			}
			raw, _ := os.ReadFile(path)
			if string(raw) != encodeLine(row) || len(r.pend) != 0 || !r.rawPendingPersisted {
				t.Fatal("retry lost the unacknowledged row")
			}
		})
	}
}

func TestRecorderRecoveryCapacityStopsAdmissionAndOwnsQueuedRows(t *testing.T) {
	r, _, row, path := recorderFlushFailureFixture(t)
	before, _ := os.ReadFile(rawRecoveryPath(r.cfg))
	r.cfg.CatchUpWork.MaxPendingRows = 1
	next := mkBar(row.Bar.Time.Add(time.Minute), 101)
	r.recordBar(next)
	after, _ := os.ReadFile(rawRecoveryPath(r.cfg))
	if len(r.pend[row.Ticker]) != 1 || !r.last[row.Ticker].Equal(row.Bar.Time) || string(before) != string(after) || r.RecordingStatus().Issue != "raw_pending_capacity" {
		t.Fatal("full queue admitted another row or advanced its watermark")
	}
	row.Ind[0] = 12345 // the caller must not mutate the committed observation
	if r.pend[row.Ticker][0].Ind[0] == 12345 {
		t.Fatal("pending row aliases the source slice")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r.recordBar(next)
	if err := r.endRecording(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	row.Ind[0] = 0
	if string(raw) != encodeLine(row)+encodeLine(next) {
		t.Fatal("capacity recovery lost or mutated rows")
	}
}

func TestRecorderRecoveryStatusIsReadOnlyAndUncertaintyIsExplicit(t *testing.T) {
	var absent *DataRecorder
	if v := absent.RecordingStatus(); !v.ReadOnly || v.Available || v.Issue != "raw_recording_unavailable" {
		t.Fatal(v)
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	r := NewDataRecorder(cfg, nil)
	v := r.RecordingStatus()
	if !v.ReadOnly || v.Available || v.Issue != "raw_recovery_not_loaded" {
		t.Fatal(v)
	}
	if _, err := os.Stat(rawRecoveryRoot(cfg)); !os.IsNotExist(err) {
		t.Fatal("status created a writer store")
	}
	r, cfg, rows, _ := recoveryQueuedFixture(t, false)
	before, _ := os.ReadFile(rawRecoveryPath(cfg))
	v = r.RecordingStatus()
	if !v.Available || v.Running || !v.Persisted || v.PendingRows != 1 || v.PendingBytes != int64(len(encodeLine(rows[0]))) {
		t.Fatal(v)
	}
	r.mu.Lock()
	busy := r.RecordingStatus()
	r.mu.Unlock()
	if busy.Available || busy.Issue != "raw_recording_busy" {
		t.Fatal(busy)
	}
	after, _ := os.ReadFile(rawRecoveryPath(cfg))
	if !reflect.DeepEqual(before, after) {
		t.Fatal("status changed the durable head")
	}
}

func TestRecorderRecoveryDuplicateWindowHasNoStorageReads(t *testing.T) {
	_, cfg, rows, path := recoveryQueuedFixture(t, false)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	defer r.endRecording()
	before, _ := os.ReadFile(rawRecoveryPath(cfg))
	ctx, cancel, usage, err := newWorkContext(context.Background(), WorkLimits{MaxInputBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	for i := 0; i < 10; i++ {
		if err := r.recordBarContext(ctx, rows[0]); err != nil {
			t.Fatal("duplicate rolling window performed storage work", err)
		}
	}
	if usage.snapshot() != (WorkUsage{}) || !r.running {
		t.Fatal("duplicate window used resource budget or stopped collection", usage.snapshot())
	}
	after, _ := os.ReadFile(rawRecoveryPath(cfg))
	raw, _ := os.ReadFile(path)
	if string(before) != string(after) || string(raw) != encodeLine(rows[0]) {
		t.Fatal("duplicate window changed acknowledged data")
	}
}

func TestRecorderRecoveryPendingBlocksHistoricalTrainingAndReplacement(t *testing.T) {
	_, cfg, _, path := recoveryQueuedFixture(t, false)
	s := NewAIStrategy(cfg, nil)
	before := catchUpView(t, cfg).id
	if rep := s.CatchUpClassifierContext(context.Background()); rep.Error == "" || rep.Published {
		t.Fatal("catchup ignored pending raw")
	}
	if rep := s.LabelAllAndRetrain(); rep.Error == "" || rep.ModelUpdated {
		t.Fatal("relabel ignored pending raw")
	}
	if _, err := s.buildForecastNetContext(context.Background(), filepath.Join(cfg.BaseDir(), "raw"), time.Time{}); err == nil {
		t.Fatal("forecast ignored pending raw")
	}
	if err := s.refreshShapesAtContext(context.Background(), time.Now()); err == nil {
		t.Fatal("shape ignored pending raw")
	}
	if _, err := lockRawArchive(cfg); err == nil {
		t.Fatal("archive replacement ignored pending raw")
	}
	if catchUpView(t, cfg).id != before || s.Trained() {
		t.Fatal("blocked history changed model state")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	if err := r.endRecording(); err != nil {
		t.Fatal(err)
	}
	if err := checkRawRecoveryClearContext(context.Background(), cfg); err != nil {
		t.Fatal("acknowledged raw queue remained blocked", err)
	}
}
