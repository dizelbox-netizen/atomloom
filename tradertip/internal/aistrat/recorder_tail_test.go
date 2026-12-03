package aistrat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecorderTailSingleBarRestart(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	now := time.Now().In(mskZone)
	bar := mkBar(time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, mskZone), 100)
	first := NewDataRecorder(cfg, nil)
	if err := first.startRecording(); err != nil {
		t.Fatal(err)
	}
	first.recordBar(bar)
	first.endRecording()
	path := first.dayPath(bar.Bar.Time, bar.Ticker)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second := NewDataRecorder(cfg, nil)
	if err := second.startRecording(); err != nil {
		t.Fatal(err)
	}
	second.recordBar(bar)
	second.endRecording()
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatalf("restart duplicated the only complete bar: before%d after%d err%v", len(before), len(after), err)
	}
}

func TestRecorderTailCompleteLineBoundaries(t *testing.T) {
	base := time.Date(2026, 1, 2, 10, 0, 0, 0, mskZone)
	a, b := encodeLine(mkBar(base, 100)), encodeLine(mkBar(base.Add(time.Minute), 101))
	for _, tc := range []struct {
		name, data string
		at         time.Time
		close      float64
		ok         bool
	}{
		{"single", a, base, 100, true},
		{"multiple", a + b, base.Add(time.Minute), 101, true},
		{"unfinished tail", a + strings.TrimSuffix(b, "\n"), base, 100, true},
		{"CRLF", strings.ReplaceAll(a, "\n", "\r\n"), base, 100, true},
		{"blank tail", a + "\n\r\n", base, 100, true},
		{"no complete row", strings.TrimSuffix(a, "\n"), time.Time{}, 0, false},
		{"empty", "", time.Time{}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "SBER.txt")
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			at, ok := dayFileLastTime(path)
			if ok != tc.ok || !at.Equal(tc.at) {
				t.Errorf("watermark: got %s/%v want %s/%v", at, ok, tc.at, tc.ok)
			}
			close, ok := dayFileLastClose(path)
			if ok != tc.ok || close != tc.close {
				t.Errorf("close: got %v/%v want %v/%v", close, ok, tc.close, tc.ok)
			}
		})
	}
}

func TestRecorderTailRejectsInvalidAnchor(t *testing.T) {
	at := time.Date(2026, 1, 2, 10, 0, 0, 0, mskZone)
	for _, value := range []string{"NaN", "+Inf", "-Inf", "0", "-1", "invalid", "100trailing"} {
		t.Run(value, func(t *testing.T) {
			parts := strings.Split(encodeLine(mkBar(at, 100)), "\t")
			parts[4] = value
			path := filepath.Join(t.TempDir(), "SBER.txt")
			if err := os.WriteFile(path, []byte(strings.Join(parts, "\t")), 0600); err != nil {
				t.Fatal(err)
			}
			if c, ok := dayFileLastClose(path); ok || c != 0 {
				t.Fatalf("invalid close became an anchor: %v/%v", c, ok)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "SBER.txt")
	row := strings.Replace(encodeLine(mkBar(at, 100)), at.Format(time.RFC3339), "invalid-time", 1)
	if err := os.WriteFile(path, []byte(row), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := dayFileLastClose(path); ok {
		t.Fatal("invalid timestamp became a session anchor")
	}
}

func TestRecorderTailClippedPrefixCannotBecomeCompleteRow(t *testing.T) {
	row := strings.TrimSuffix(encodeLine(mkBar(time.Date(2026, 1, 2, 10, 0, 0, 0, mskZone), 100)), "\n")
	// The tail starts on a plausible timestamp embedded in an oversized,
	// malformed line. Its missing prefix cannot be inferred from these bytes.
	data := strings.Repeat("x", 100) + row + strings.Repeat(" ", dayFileLastTimeTail-len(row)-1) + "\n"
	path := filepath.Join(t.TempDir(), "SBER.txt")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := dayFileLastTime(path); ok {
		t.Fatal("clipped prefix became a watermark")
	}
	if _, ok := dayFileLastClose(path); ok {
		t.Fatal("clipped prefix became a session close")
	}
	// A following complete row remains available despite the clipped prefix.
	last := mkBar(time.Date(2026, 1, 2, 10, 1, 0, 0, mskZone), 101)
	if err := os.WriteFile(path, []byte(data+encodeLine(last)), 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := dayFileLastTime(path); !ok || !got.Equal(last.Bar.Time) {
		t.Fatal("complete suffix watermark lost", got, ok)
	}
	if got, ok := dayFileLastClose(path); !ok || got != last.Bar.Close {
		t.Fatal("complete suffix close lost", got, ok)
	}
}
