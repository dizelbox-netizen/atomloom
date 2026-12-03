package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRawCaptureTSVCompatibility(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SYNTH.txt")
	raw := "2026-10-01T10:00:00+03:00\t100.123456789\t102\t99\t101.987654321\t123\t@raw:{\"schema\":\"raw_ohlcv_v1\",\"intervalMinutes\":1}\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readDayMinuted(path)
	if err != nil || len(got) != 1 || got[0].Open != 100.123456789 || got[0].Close != 101.987654321 || got[0].Volume != 123 {
		t.Fatal("audit OHLCV source lost raw-only row", got, err)
	}
}
