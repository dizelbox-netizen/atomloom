package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/ai2"
)

func TestRawCaptureExistingOHLCVReaders(t *testing.T) {
	// Explicit synthetic raw schema, with no market-history or broker access.
	path := filepath.Join(t.TempDir(), "SYNTH.txt")
	raw := "2026-10-01T10:00:00+03:00\t100.123456789\t102\t99\t101.987654321\t123\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := readRawDay(path, "SYNTH")
	if err != nil || len(a) != 1 || a[0].Open != 100.123456789 || a[0].Close != 101.987654321 || a[0].Volume != 123 {
		t.Fatal("offline datasource lost raw-only bar", a, err)
	}
	b, err := ai2.ReadRawDay(path, "SYNTH")
	if err != nil || len(b) != 1 || b[0].Open != a[0].Open || b[0].High != a[0].High || b[0].Low != a[0].Low || b[0].Close != a[0].Close || b[0].Volume != a[0].Volume || !b[0].Begin.Equal(a[0].Begin) || !b[0].Begin.Equal(time.Date(2026, 10, 1, 10, 0, 0, 0, mskZone)) {
		t.Fatal("AI2 raw-only compatibility", b, err)
	}
}
