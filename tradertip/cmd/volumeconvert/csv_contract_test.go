package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/moex"
)

func TestCSVContractExistingConverterReadsCapturedShares(t *testing.T) {
	path := filepath.Join(t.TempDir(), "A.csv")
	bar := moex.Candle{Begin: time.Date(2024, 2, 5, 10, 0, 0, 0, time.UTC), Open: 100.123456789, High: 102, Low: 99, Close: 101, Volume: 10}
	if err := ai2.WriteCSV(path, []moex.Candle{bar}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readCSV(raw, "shares")
	if err != nil || len(got) != 1 || got[0].Open != bar.Open || got[0].Volume != 10 {
		t.Fatal(got, err)
	}
	if got, err := readCSV(raw, "lots"); err == nil || got != nil {
		t.Fatal("conflicting unit overrode CSV declaration")
	}
	complete := bytes.Replace(raw, []byte(ai2.CSVPrelude), []byte(ai2.CompleteM15Prelude), 1)
	if got, err := readCSV(complete, "shares"); err != nil || len(got) != 1 || !got[0].Begin.Equal(bar.Begin) || got[0].Volume != bar.Volume || got[0].Open != bar.Open {
		t.Fatal("converter did not accept the complete M15 contract", got, err)
	}
	raw[len(raw)-3] ^= 1
	if got, err := readCSV(raw, "shares"); err == nil || got != nil {
		t.Fatal("converter ignored changed CSV body")
	}
}
