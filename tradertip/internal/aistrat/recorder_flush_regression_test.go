package aistrat

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func recorderFlushFailureFixture(t *testing.T) (*DataRecorder, Config, BarRecord, string) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(mskZone)
	row := mkBar(time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, mskZone), 100)
	path := r.dayPath(row.Bar.Time, row.Ticker)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	r.recordBar(row)
	if len(r.pend[row.Ticker]) != 1 {
		t.Fatal("fixture did not queue the failed raw append")
	}
	return r, cfg, row, path
}

func TestRecorderFlushFailureRetainsRowsAndReopenReplaysOnce(t *testing.T) {
	r, _, row, path := recorderFlushFailureFixture(t)
	r.endRecording()
	if r.running || len(r.pend[row.Ticker]) != 1 {
		t.Fatalf("failed flush lost pending rows: running=%v pending=%d", r.running, len(r.pend[row.Ticker]))
	}
	// A restart of recording with the same obstruction must not reset its queue.
	if err := r.startRecording(); err == nil || r.running || len(r.pend[row.Ticker]) != 1 {
		t.Fatal("reopen discarded the failed pending append", err)
	}
	if err := os.Remove(path); err != nil { // remove only the synthetic empty obstruction
		t.Fatal(err)
	}
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	r.recordBar(row) // a source poll repeats its rolling window
	r.endRecording()
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != encodeLine(row) || len(r.pend) != 0 {
		t.Fatalf("pending replay was lost or duplicated: %q error%v", raw, err)
	}
}

func TestRecorderFlushFailureCannotAdvanceEOD(t *testing.T) {
	r, cfg, _, _ := recorderFlushFailureFixture(t)
	s := NewAIStrategy(cfg, nil)
	s.rec, s.running = r, true
	s.dataset = []LabeledBar{trainingTestRow(0)}
	before := catchUpView(t, cfg).id
	model := s.mdl
	s.CloseDay(time.Now().In(mskZone))
	if s.EODRuns() != 0 || s.DatasetSize() != 1 || s.mdl != model || s.Trained() || catchUpView(t, cfg).id != before || len(r.pend["SBER"]) != 1 {
		t.Fatal("failed raw write was admitted to learning or its queued row was lost", s.EODRuns(), s.DatasetSize(), len(r.pend["SBER"]))
	}
}

func TestRecorderFlushFailureKeepsTickerOrder(t *testing.T) {
	r, _, row, path := recorderFlushFailureFixture(t)
	next := mkBar(row.Bar.Time.Add(time.Minute), 101)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A transient storage repair between polling ticks must not put a newer bar
	// in front of the still-pending older one.
	r.recordBar(next)
	r.endRecording()
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != encodeLine(row)+encodeLine(next) {
		t.Fatalf("raw replay changed chronological order: %q error%v", raw, err)
	}
}

func TestRecorderFlushFailureDoesNotSkipReopenError(t *testing.T) {
	r, cfg, row, _ := recorderFlushFailureFixture(t)
	r.endRecording()
	s := NewAIStrategy(cfg, nil)
	s.rec = r
	s.ReopenDay()
	if s.running || r.running || len(r.pend[row.Ticker]) != 1 {
		t.Fatal("failed recorder start was declared running or lost pending data")
	}
	if _, err := os.Stat(filepath.Join(cfg.BaseDir(), "training-store", "current.json")); err == nil {
		t.Fatal("reopen unexpectedly published a training model")
	}
}
