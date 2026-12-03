package aistrat

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func rawCapturePending(t *testing.T) (*DataRecorder, Config, BarRecord, string) {
	t.Helper()
	cfg := trainingTestConfig(t)
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	row := rawCaptureRows(forecastDate(time.Now()), 1, 1)[0]
	path := r.dayPath(row.Bar.Time, row.Ticker)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.recordBarContext(context.Background(), row); err == nil || len(r.pend[row.Ticker]) != 1 || !r.rawPendingPersisted {
		t.Fatal("raw-only failure not durably queued", err)
	}
	if err := r.endRecording(); err == nil {
		t.Fatal("blocked pending falsely flushed")
	}
	return r, cfg, row, path
}

func TestRawCaptureRecoveryPendingAndRestart(t *testing.T) {
	_, cfg, row, path := rawCapturePending(t)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r := NewDataRecorder(cfg, nil)
	if err := r.startRecording(); err != nil {
		t.Fatal("raw-only restart recovery", err)
	}
	if err := r.recordBarContext(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	next := row
	next.Bar.Time = next.Bar.Time.Add(time.Minute)
	if err := r.recordBarContext(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	if err := r.endRecording(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != encodeLine(row)+encodeLine(next) {
		t.Fatal("restart loss/duplicate/precision drift", string(raw), err)
	}
	again := NewDataRecorder(cfg, nil)
	if err := again.startRecording(); err != nil {
		t.Fatal(err)
	}
	defer again.endRecording()
	if err := again.recordBarContext(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(raw) {
		t.Fatal("raw-only watermark failed after second restart")
	}
}

func TestRawCaptureRecoveryUncertainTailRefused(t *testing.T) {
	for _, kind := range []string{"complete_sync_uncertain", "partial", "conflicting", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			_, cfg, row, path := rawCapturePending(t)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			data := encodeLine(row)
			switch kind {
			case "partial":
				data = data[:len(data)/2]
			case "conflicting":
				other := row
				other.Bar.Volume++
				data = encodeLine(other)
			case "malformed":
				data = strings.Replace(data, RawOHLCVSchema, "raw_ohlcv_v99", 1)
			}
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			r := NewDataRecorder(cfg, nil)
			err := r.startRecording()
			defer r.endRecording()
			if kind == "complete_sync_uncertain" {
				if err != nil {
					t.Fatal("exact row after unacknowledged append rejected", err)
				}
			} else if err == nil {
				t.Fatal("uncertain raw tail became healthy")
			}
			after, _ := os.ReadFile(path)
			if string(after) != data {
				t.Fatal("recovery overwrote ambiguous source")
			}
		})
	}
}

func TestRawCaptureRecoveryProcessHelper(t *testing.T) {
	root, phase := os.Getenv("TRADERTIP_RAW_CAPTURE_FIXTURE"), os.Getenv("TRADERTIP_RAW_CAPTURE_PHASE")
	if root == "" {
		t.Skip("explicit isolated raw-capture child required")
	}
	if !filepath.IsAbs(root) || !strings.HasPrefix(filepath.Base(root), "tradertip-raw-capture-") {
		t.Fatal("isolated fixture required")
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	r := NewDataRecorder(cfg, func(line string) {
		if phase == "queued" && strings.Contains(line, "raw recovery saved rows=1 ") || phase == "written" && strings.Contains(line, "raw recovery written ") || phase == "acknowledged" && strings.Contains(line, "raw recovery acknowledged ") {
			os.Exit(73)
		}
	})
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	rows := rawCaptureRows(forecastDate(time.Now()), 2, 1)
	path := r.dayPath(rows[0].Bar.Time, rows[0].Ticker)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	r.recordBar(rows[0])
	r.recordBar(rows[1])
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := r.endRecording(); err != nil {
		t.Fatal(err)
	}
	t.Fatal("crash barrier not reached")
}

func TestRawCaptureRecoveryProcessCrashBoundaries(t *testing.T) {
	for _, phase := range []string{"queued", "written", "acknowledged"} {
		t.Run(phase, func(t *testing.T) {
			root, err := os.MkdirTemp(t.TempDir(), "tradertip-raw-capture-")
			if err != nil {
				t.Fatal(err)
			}
			bin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "-test.run=^TestRawCaptureRecoveryProcessHelper$", "-test.v")
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_RAW_CAPTURE_FIXTURE=" + root, "TRADERTIP_RAW_CAPTURE_PHASE=" + phase}
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 73 {
				t.Fatalf("crash barrier error %v\n%s", err, out)
			}
			cfg := DefaultConfig()
			cfg.Storage.Path = root
			r := NewDataRecorder(cfg, nil)
			rows := rawCaptureRows(forecastDate(time.Now()), 2, 1)
			path := r.dayPath(rows[0].Bar.Time, rows[0].Ticker)
			if phase == "queued" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.startRecording(); err != nil {
				t.Fatal("raw-only crash recovery", err)
			}
			defer r.endRecording()
			want := encodeLine(rows[0])
			if phase != "queued" {
				want += encodeLine(rows[1])
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != want || len(r.pend) != 0 {
				t.Fatal("crash lost/duplicated raw-only rows", string(raw), err)
			}
		})
	}
}
