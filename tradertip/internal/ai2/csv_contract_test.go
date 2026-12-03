package ai2

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func resetCSVTestGuards(t *testing.T) {
	t.Helper()
	rawSeenMu.Lock()
	old := rawSeen
	rawSeen = map[string]rawGuard{}
	rawSeenMu.Unlock()
	t.Cleanup(func() { rawSeenMu.Lock(); rawSeen = old; rawSeenMu.Unlock() })
}

func csvDeclaredFixture(body string) []byte {
	h := sha256.Sum256([]byte(body))
	return []byte(CSVPrelude + hex.EncodeToString(h[:]) + "\n" + body)
}

func TestCSVContractChecksNumbersAndClocksAfterChecksum(t *testing.T) {
	base := "date,open,high,low,close,volume\n2024-02-05T10:00:00+03:00,100,102,99,101,10\n"
	for _, kind := range []string{"control", "fractional", "overflow-exact", "negative", "bad-open", "bad-ohlc", "subminute", "naive", "offset", "duplicate", "partial"} {
		t.Run(kind, func(t *testing.T) {
			body := base
			switch kind {
			case "fractional":
				body = strings.Replace(body, ",10\n", ",10.5\n", 1)
			case "overflow-exact":
				body = strings.Replace(body, ",10\n", ",9007199254740993\n", 1)
			case "negative":
				body = strings.Replace(body, ",10\n", ",-1\n", 1)
			case "bad-open":
				body = strings.Replace(body, ",100,", ",broken,", 1)
			case "bad-ohlc":
				body = strings.Replace(body, ",102,", ",98,", 1)
			case "subminute":
				body = strings.Replace(body, "10:00:00", "10:00:30", 1)
			case "naive":
				body = strings.Replace(body, "+03:00", "", 1)
			case "offset":
				body = strings.Replace(body, "+03:00", "+24:00", 1)
			case "duplicate":
				body += strings.Split(body, "\n")[1] + "\n"
			case "partial":
				body = strings.TrimSuffix(body, "\n")
			}
			bars, err := DecodeCSV(csvDeclaredFixture(body))
			if kind == "control" {
				if err != nil || len(bars) != 1 || bars[0].Volume != 10 {
					t.Fatal(bars, err)
				}
			} else if err == nil || bars != nil {
				t.Fatal("matching checksum bypassed semantic checks", bars, err)
			}
		})
	}
}

func TestCSVContractPublisherLeaseAndExactRoundTrip(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "A.csv")
	bar := moex.Candle{Begin: time.Date(2024, 2, 5, 10, 0, 0, 0, msk), Open: 100.123456789, High: 102, Low: 99, Close: 101, Volume: 2000000}
	release, err := csvExportLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteCSV(path, []moex.Candle{bar}); err == nil {
		t.Fatal("second publisher bypassed kernel ownership")
	}
	release()
	release()
	if err := WriteCSV(path, []moex.Candle{bar}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCSV(path)
	if err != nil || len(got) != 1 || got[0].Open != bar.Open || got[0].Volume != bar.Volume {
		t.Fatal("CSV changed exact inputs", got, err)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.HasPrefix(raw, []byte("# tradertip-declared-shares-csv-v1 sha256=")) {
		t.Fatal("unexpected external CSV contract")
	}
	if matches, _ := filepath.Glob(path + ".tmp-*"); len(matches) != 0 {
		t.Fatal("temporary publication leaked", matches)
	}
	if output := os.Getenv("TRADERTIP_CSV_CONTRACT_EXPORT"); output != "" {
		if err := os.MkdirAll(output, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "go.csv"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCSVContractActualPythonFixture(t *testing.T) {
	path := os.Getenv("TRADERTIP_PYTHON_CSV_FIXTURE")
	if path == "" {
		t.Skip("explicit independently emitted Python CSV required")
	}
	got, err := ReadCSV(path)
	if err != nil || len(got) != 1 || got[0].Open != 100.123456789 || got[0].Volume != 2000000 {
		t.Fatal("Go rejected actual Python contract bytes", got, err)
	}
}

func TestCSVContractPublishFailureDoesNotAcknowledgeRows(t *testing.T) {
	resetCSVTestGuards(t)
	root := t.TempDir()
	rawDir, csvDir := filepath.Join(root, "raw"), filepath.Join(root, "csv")
	writeRawDay(t, rawDir, time.Now().In(msk).AddDate(0, 0, -1), 45, 100)
	prior := osRename
	t.Cleanup(func() { osRename = prior })
	osRename = func(string, string) error { return os.ErrPermission }
	if n := ExportOnce(rawDir, csvDir, 7, []string{"TEST"}, 0); n != 0 {
		t.Fatal("failed rename reported publication", n)
	}
	osRename = prior
	if n := ExportOnce(rawDir, csvDir, 7, []string{"TEST"}, 0); n != 1 {
		t.Fatal("failed publication acknowledged unreadable rows", n)
	}
	bars, err := ReadCSV(filepath.Join(csvDir, "TEST.csv"))
	if err != nil || len(bars) != 3 {
		t.Fatal(bars, err)
	}
}

func TestCSVContractBadDayCannotPublishPartialTicker(t *testing.T) {
	resetCSVTestGuards(t)
	root := t.TempDir()
	rawDir, csvDir := filepath.Join(root, "raw"), filepath.Join(root, "csv")
	day := time.Now().In(msk).AddDate(0, 0, -2)
	writeRawDay(t, rawDir, day, 10, 100)
	if n := ExportOnce(rawDir, csvDir, 7, []string{"TEST"}, 0); n != 1 {
		t.Fatal("initial positive export", n)
	}
	path := filepath.Join(csvDir, "TEST.csv")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeRawDay(t, rawDir, day, 14, 100)
	badDay := day.AddDate(0, 0, 1)
	badPath := writeRawDay(t, rawDir, badDay, 1, 200)
	badRaw := []byte("invalid source row\n")
	if err := os.WriteFile(badPath, badRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if n := ExportOnce(rawDir, csvDir, 7, []string{"TEST"}, 0); n != 0 {
		t.Fatal("bad day still published a partial ticker", n)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("failed export replaced existing CSV")
	}
	// Unpublished good rows must not enter rawSeen: repair and retry retains them.
	writeRawDay(t, rawDir, badDay, 1, 200)
	if n := ExportOnce(rawDir, csvDir, 7, []string{"TEST"}, 0); n != 1 {
		t.Fatal("repair did not resume export", n)
	}
	bars, err := ReadCSV(path)
	if err != nil || len(bars) != 2 || bars[0].Volume != 1400 || bars[1].Volume != 100 {
		t.Fatal("repair omitted uncommitted raw rows", bars, err)
	}
}

func TestCSVContractMinBarsAccumulatesUnpublishedDays(t *testing.T) {
	resetCSVTestGuards(t)
	root := t.TempDir()
	rawDir, csvDir := filepath.Join(root, "raw"), filepath.Join(root, "csv")
	first := time.Now().In(msk).AddDate(0, 0, -4)
	for i := 0; i < 3; i++ {
		writeRawDay(t, rawDir, first.AddDate(0, 0, i), 45, 100+float64(i))
		n := ExportOnce(rawDir, csvDir, 7, []string{"TEST"}, 8)
		want := 0
		if i == 2 {
			want = 1
		}
		if n != want {
			t.Fatal("unpublished raw was acknowledged before minBars", i, n, want)
		}
	}
	bars, err := ReadCSV(filepath.Join(csvDir, "TEST.csv"))
	if err != nil || len(bars) != 9 {
		t.Fatal("three days must yield nine complete synthetic buckets", bars, err)
	}
	for _, b := range bars {
		if b.Volume != 1500 {
			t.Fatal("manual 15*100 volume differs", b)
		}
	}
}

func TestCSVContractReaderRefusesUnknownUnitsAndPartialPrefix(t *testing.T) {
	t.Run("unitless", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "A.csv")
		raw := "date,open,high,low,close,volume\n2024-02-05T10:00:00+03:00,100,102,99,101,10\n"
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if bars, err := ReadCSV(path); err == nil || bars != nil {
			t.Fatal("unitless CSV silently became canonical shares", bars, err)
		}
	})
	t.Run("invalid-suffix", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "A.csv")
		bar := moex.Candle{Begin: time.Date(2024, 2, 5, 10, 0, 0, 0, msk), Open: 100, High: 102, Low: 99, Close: 101, Volume: 10}
		if err := WriteCSV(path, []moex.Candle{bar}); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString("bad suffix\n")
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if bars, err := ReadCSV(path); err == nil || bars != nil {
			t.Fatal("CSV reader returned a usable prefix after corruption", bars, err)
		}
	})
}
