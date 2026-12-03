package tunehist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRawCaptureTSVCompatibility(t *testing.T) {
	root := t.TempDir()
	day := "2026/10/01"
	dir := filepath.Join(root, day)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	raw := "2026-10-01T10:00:00+03:00\t100.123456789\t102\t99\t101.987654321\t123\t@raw:{\"schema\":\"raw_ohlcv_v1\",\"intervalMinutes\":1}\n"
	if err := os.WriteFile(filepath.Join(dir, "SYNTH.txt"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := dayBars(root, day, "SYNTH", map[string]map[string][]bar{}, nil)
	if err != nil || len(got) != 1 {
		t.Fatal("raw-only context source", got, err)
	}
}
