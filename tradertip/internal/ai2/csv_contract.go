package ai2

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
)

// A declared unit contract and checksum, not a provider signature or permission
// to trade. One atomic file binds the exact body, avoiding sidecar races.
const CSVPrelude = "# tradertip-declared-shares-csv-v1 sha256="
const CompleteM15Prelude = "# tradertip-complete-m15-shares-csv-v2 sha256="
const CompleteM15Contract = "complete-m15-share-volume-v2"
const CSVHeader = "date,open,high,low,close,volume"
const CSVMaxBytes = 64 << 20
const csvMaxRows = 500000

func csvBarIssue(c moex.Candle, previous time.Time) error {
	if c.Begin.IsZero() || c.Begin.Second() != 0 || c.Begin.Nanosecond() != 0 || !previous.IsZero() && !c.Begin.After(previous) {
		return fmt.Errorf("CSV timestamps must be whole-minute, unique and ordered")
	}
	text := c.Begin.Format(time.RFC3339Nano)
	if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
		return fmt.Errorf("CSV timestamp outside supported range")
	}
	if !strings.HasSuffix(text, "Z") {
		h, e := strconv.Atoi(text[len(text)-5 : len(text)-3])
		m, me := strconv.Atoi(text[len(text)-2:])
		if e != nil || me != nil || h > 23 || m > 59 {
			return fmt.Errorf("CSV timezone invalid")
		}
	}
	if issue := moex.ShareVolumeIssue([]moex.Candle{c}); issue != "" {
		return fmt.Errorf("CSV share volume unavailable: %s", issue)
	}
	for _, v := range []float64{c.Open, c.High, c.Low, c.Close} {
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("CSV price invalid")
		}
	}
	if c.High < math.Max(c.Open, c.Close) || c.Low > math.Min(c.Open, c.Close) || c.High < c.Low {
		return fmt.Errorf("CSV OHLC bounds invalid")
	}
	return nil
}

// DecodeCSV validates the exact captured bytes before returning any candle.
func DecodeCSV(raw []byte) ([]moex.Candle, error) {
	return decodeCSV(raw, false)
}

func decodeCSV(raw []byte, requireComplete bool) ([]moex.Candle, error) {
	prelude := CSVPrelude
	complete := bytes.HasPrefix(raw, []byte(CompleteM15Prelude))
	reconciled := bytes.HasPrefix(raw, []byte(ISSHistoryM15Prelude))
	sandbox := bytes.HasPrefix(raw, []byte(SandboxHistoryPrelude))
	if complete {
		prelude = CompleteM15Prelude
	} else if reconciled {
		prelude = ISSHistoryM15Prelude
	} else if sandbox {
		prelude = SandboxHistoryPrelude
	}
	if requireComplete && !complete {
		return nil, fmt.Errorf("complete M15 source contract required; use a new export directory")
	}
	if len(raw) > CSVMaxBytes || !bytes.HasPrefix(raw, []byte(prelude)) {
		return nil, fmt.Errorf("declared share-volume CSV contract required; legacy units unverified")
	}
	line, body, ok := bytes.Cut(raw, []byte{'\n'})
	if !ok || len(line) != len(prelude)+64 || len(body) == 0 || body[len(body)-1] != '\n' {
		return nil, fmt.Errorf("CSV contract or complete body missing")
	}
	expected := string(line[len(prelude):])
	decoded, err := hex.DecodeString(expected)
	if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != expected {
		return nil, fmt.Errorf("CSV body identity invalid")
	}
	actual := sha256.Sum256(body)
	if hex.EncodeToString(actual[:]) != expected {
		return nil, fmt.Errorf("CSV body checksum differs")
	}
	if !bytes.HasPrefix(body, []byte(CSVHeader+"\n")) {
		return nil, fmt.Errorf("canonical OHLCV CSV header required")
	}
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = 6
	if _, err := r.Read(); err != nil {
		return nil, fmt.Errorf("CSV header invalid")
	}
	var out []moex.Candle
	var previous time.Time
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(out) >= csvMaxRows {
			return nil, fmt.Errorf("CSV row shape or budget invalid")
		}
		at, err := time.Parse(time.RFC3339Nano, row[0])
		if err != nil {
			return nil, fmt.Errorf("CSV timestamp invalid")
		}
		c := moex.Candle{Begin: at}
		for i, target := range []*float64{&c.Open, &c.High, &c.Low, &c.Close} {
			text := row[i+1]
			if len(text) > 128 || !json.Valid([]byte(text)) {
				return nil, fmt.Errorf("CSV price syntax invalid")
			}
			v, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, fmt.Errorf("CSV price invalid")
			}
			*target = v
		}
		c.Volume, err = rawdata.ShareVolume(row[5])
		if err != nil {
			return nil, err
		}
		if err := csvBarIssue(c, previous); err != nil {
			return nil, err
		}
		if (complete || reconciled || sandbox) && !c.Begin.Equal(rawdata.Bucket(c.Begin, 15)) {
			return nil, fmt.Errorf("complete M15 timestamp is off the 15-minute grid")
		}
		previous = c.Begin
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("CSV history empty")
	}
	return out, nil
}

// Caller holds the directory publisher lock throughout read/merge/publication.
func writeCSVContract(path string, bars []moex.Candle) error {
	return writeCSVWithPrelude(path, bars, CSVPrelude)
}

func validateCSVSeries(bars []moex.Candle, prelude string) error {
	if len(bars) == 0 || len(bars) > csvMaxRows {
		return fmt.Errorf("bounded nonempty CSV history required")
	}
	var previous time.Time
	for _, c := range bars {
		if err := csvBarIssue(c, previous); err != nil {
			return err
		}
		if (prelude == CompleteM15Prelude || prelude == ISSHistoryM15Prelude || prelude == SandboxHistoryPrelude) && !c.Begin.Equal(rawdata.Bucket(c.Begin, 15)) {
			return fmt.Errorf("complete M15 timestamp is off the 15-minute grid")
		}
		previous = c.Begin
	}
	return nil
}

func writeCSVWithPrelude(path string, bars []moex.Candle, prelude string) error {
	if len(bars) > csvMaxRows {
		return fmt.Errorf("CSV row budget exceeded")
	}
	captured := append([]moex.Candle(nil), bars...)
	if err := validateCSVSeries(captured, prelude); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	placeholder := prelude + strings.Repeat("0", 64) + "\n"
	if _, err := io.WriteString(f, placeholder); err != nil {
		return err
	}
	h := sha256.New()
	writer := bufio.NewWriterSize(io.MultiWriter(f, h), 128*1024)
	if _, err := io.WriteString(writer, CSVHeader+"\n"); err != nil {
		return err
	}
	for _, c := range captured {
		row := []string{c.Begin.Format(time.RFC3339Nano)}
		for _, v := range []float64{c.Open, c.High, c.Low, c.Close} {
			row = append(row, strconv.FormatFloat(v, 'g', -1, 64))
		}
		row = append(row, strconv.Itoa(c.Volume))
		if _, err := io.WriteString(writer, strings.Join(row, ",")+"\n"); err != nil {
			return err
		}
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil || st.Size() > CSVMaxBytes {
		return fmt.Errorf("CSV byte budget exceeded")
	}
	if _, err := f.Seek(int64(len(prelude)), io.SeekStart); err != nil {
		return err
	}
	if n, err := io.WriteString(f, hex.EncodeToString(h.Sum(nil))); err != nil {
		return err
	} else if n != 64 {
		return io.ErrShortWrite
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := osRename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
