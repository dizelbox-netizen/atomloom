package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestArchiveCheckSeparatesDailyAgreementFromMissingOrInvalidMinutes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	issueDay := time.Date(2024, 1, 8, 0, 0, 0, 0, msk)
	fixture := []moex.Candle{
		{Begin: issueDay, Open: 100, High: 105, Low: 99, Close: 103, Volume: 17},
		{Begin: issueDay.AddDate(0, 0, 1), Open: 100, High: 105, Low: 99, Close: 103, Volume: 15},
		{Begin: issueDay.AddDate(0, 0, 2), Open: 100, High: 105, Low: 99, Close: 103, Volume: 17},
		{Begin: issueDay.AddDate(0, 0, 3), Open: 100, High: 105, Low: 99, Close: 103, Volume: 17},
	}
	reference, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "reference.json")
	if err := os.WriteFile(path, reference, 0600); err != nil {
		t.Fatal(err)
	}
	// A gap inside an archive day can coexist with exact daily totals.
	for _, offset := range []int{0, 1, 3, 4} {
		day := issueDay.AddDate(0, 0, offset)
		prefix := day.Format(time.DateOnly)
		rows := prefix + "T10:00:00+03:00\t100\t105\t99\t102\t10.000000\told\n" +
			prefix + "T10:03:00+03:00\t102\t104\t101\t103\t7\told\n"
		if offset == 3 {
			rows = strings.Replace(rows, "\told\n", "\t@raw:{\"schema\":\"raw_ohlcv_v1\",\"intervalMinutes\":5}\n", 1)
		}
		dir := filepath.Join(root, day.Format("2006/01/02"))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SBER.txt"), []byte(rows), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--raw", root, "--ticker", "SBER", "--from", "2024-01-08", "--until", "2024-01-13", "--daily-reference", path, "--reference-sha256", digest(reference)}
	var out bytes.Buffer
	if err := run(context.Background(), args, &out, &out); err != nil {
		t.Fatal(err)
	}
	var result report
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"daily_ohlcv_matches", "daily_volume_differs", "archive_day_absent", "archive_day_invalid", "reference_day_absent"} {
		if result.Counts[status] != 1 {
			t.Fatalf("%s: %#v", status, result.Counts)
		}
	}
	if result.Scope != "retrospective_daily_totals" || result.Days[0].Archive.Rows != 2 {
		t.Fatalf("unexpected scope or minute count: %+v", result)
	}
	args[len(args)-1] = strings.Repeat("0", 64)
	if err := run(context.Background(), args, &out, &out); err == nil {
		t.Fatal("unmatched reference hash was accepted")
	}
}
