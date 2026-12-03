package ai2

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
)

const SandboxHistoryPrelude = "# tradertip-sandbox-iss-m15-v1 sha256="
const SandboxHistoryContract = "sandbox-iss-m15-v1"
const sandboxM15 = 15 * time.Minute

type SandboxHistoryRestore struct {
	Added     int `json:"added"`
	Matched   int `json:"matched"`
	Conflicts int `json:"conflicts"`
}

// RestoreSandboxDay fills missing rows for a closed Moscow day after the
// dashboard moves to a different data directory. Current rows take precedence.
func RestoreSandboxDay(sourcePath, outputPath string, day, now time.Time, apply bool) (SandboxHistoryRestore, error) {
	var result SandboxHistoryRestore
	if !day.Equal(issHistoryDay(day)) || !day.Before(issHistoryDay(now)) ||
		filepath.Base(sourcePath) != filepath.Base(outputPath) ||
		filepath.Clean(sourcePath) == filepath.Clean(outputPath) {
		return result, fmt.Errorf("restore requires matching files in different directories and a closed Moscow day")
	}
	source, err := readSandboxHistoryCSV(sourcePath, SandboxHistoryPrelude)
	if err != nil {
		return result, err
	}
	unlock, err := csvExportLock(filepath.Dir(outputPath))
	if err != nil {
		return result, err
	}
	defer unlock()
	current, err := readSandboxHistoryCSV(outputPath, SandboxHistoryPrelude)
	if err != nil {
		return result, err
	}
	next := day.AddDate(0, 0, 1)
	var recovered []moex.Candle
	for _, candle := range source {
		if candle.Begin.Before(day) || !candle.Begin.Before(next) {
			continue
		}
		i := sort.Search(len(current), func(i int) bool { return !current[i].Begin.Before(candle.Begin) })
		if i == len(current) || !current[i].Begin.Equal(candle.Begin) {
			recovered = append(recovered, candle)
			continue
		}
		saved := current[i]
		if candle.Open == saved.Open && candle.High == saved.High && candle.Low == saved.Low &&
			candle.Close == saved.Close && candle.Volume == saved.Volume {
			result.Matched++
		} else {
			result.Conflicts++
		}
	}
	result.Added = len(recovered)
	if apply && result.Added > 0 {
		err = writeCSVWithPrelude(outputPath, mergeCompleteM15(recovered, current), SandboxHistoryPrelude)
	}
	return result, err
}

// PublishSandboxHistory joins a reconciled ISS archive and closed Sandbox
// candles with a saved volume receipt. The dataset is for forecasts and charts.
func PublishSandboxHistory(historyPath, outputPath string, batch candlevolume.Batch, through, now time.Time) error {
	closed := batch.Candles
	date := issHistoryDay(now)
	if batch.Schema != "sandbox-candle-volume-batch-v1" || batch.Environment != "SANDBOX" || !validCandleReceipt(batch.ReceiptID) ||
		!validCandleReceipt(batch.CodeID) || !validCandleReceipt(batch.PolicyID) ||
		!through.After(date) || !through.Equal(through.Truncate(sandboxM15)) || through.After(batch.ObservedAt) ||
		batch.ObservedAt.After(now) || now.Sub(through) >= 2*sandboxM15 || len(closed) == 0 ||
		!closed[len(closed)-1].Begin.Add(sandboxM15).Equal(through) {
		return fmt.Errorf("Sandbox M15 receipt or clock is invalid")
	}
	for _, candle := range closed {
		if candle.Begin.Before(date) || candle.Begin.Add(sandboxM15).After(through) {
			return fmt.Errorf("Sandbox candle is outside the closed session window")
		}
	}
	if err := validateCSVSeries(closed, SandboxHistoryPrelude); err != nil {
		return err
	}
	history, err := readSandboxHistoryCSV(historyPath, ISSHistoryM15Prelude)
	if err != nil {
		return err
	}
	lastHistory := history[len(history)-1].Begin
	if !lastHistory.Before(date) {
		return fmt.Errorf("ISS history includes the current session")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0700); err != nil {
		return err
	}
	unlock, err := csvExportLock(filepath.Dir(outputPath))
	if err != nil {
		return err
	}
	defer unlock()
	old, err := readSandboxHistoryCSV(outputPath, SandboxHistoryPrelude)
	if err == nil {
		if old[len(old)-1].Begin.After(through.Add(-sandboxM15)) {
			return fmt.Errorf("Sandbox M15 series would move backwards")
		}
		for _, candle := range old {
			if issHistoryDay(candle.Begin).After(issHistoryDay(lastHistory)) && candle.Begin.Before(date) {
				history = append(history, candle)
			}
		}
		// A missing minute in a partial re-read cannot erase a previously
		// confirmed bar. Retain the old day's prefix, now overlapped by the source.
		i := len(old)
		for i > 0 && !old[i-1].Begin.Before(date) {
			i--
		}
		closed = mergeCompleteM15(old[i:], closed)
	} else if !os.IsNotExist(err) {
		return err
	}
	return writeCSVWithPrelude(outputPath, append(history, closed...), SandboxHistoryPrelude)
}

func readSandboxHistoryCSV(path, prelude string) ([]moex.Candle, error) {
	raw, err := researchstore.ReadFile(path, CSVMaxBytes)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(raw, []byte(prelude)) {
		return nil, fmt.Errorf("unexpected M15 input contract")
	}
	return DecodeCSV(raw)
}

func validCandleReceipt(id string) bool {
	raw, err := hex.DecodeString(id)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == id
}
