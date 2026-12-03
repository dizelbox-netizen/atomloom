// outcomecheck audits isolated observations; it has no broker or trading modes.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/reconciliation"
	"tradertip/internal/strictjson"
	"tradertip/internal/trades"
)

func readCaptured(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("invalid captured input path")
	}
	var original os.FileInfo
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") && filepath.Base(p) != "." {
			return nil, fmt.Errorf("hidden captured input path is unsupported")
		}
		info, e := os.Lstat(p)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("captured input unavailable or linked")
		}
		if p == abs {
			original = info
		}
		if p == abs && (!info.Mode().IsRegular() || info.Size() > 64<<20) {
			return nil, fmt.Errorf("captured input must be bounded and regular")
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, fmt.Errorf("captured input cannot be opened")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(original, opened) {
		return nil, fmt.Errorf("captured input changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, (64<<20)+1))
	if err != nil || len(b) > 64<<20 {
		return nil, fmt.Errorf("captured input incomplete or oversized")
	}
	final, err := f.Stat()
	linked, linkErr := os.Lstat(abs)
	if err != nil || linkErr != nil || !linked.Mode().IsRegular() || !os.SameFile(original, linked) || original.Size() != final.Size() || !original.ModTime().Equal(final.ModTime()) || int64(len(b)) != original.Size() {
		return nil, fmt.Errorf("captured input changed while reading")
	}
	return b, nil
}

func run(args []string, stdout io.Writer) error {
	f := flag.NewFlagSet("outcomecheck", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	historyPath := f.String("trades", "", "isolated closed-trade JSON array")
	fillsPath := f.String("fills", "", "isolated native fill journal")
	cutoff := f.String("as-of", "", "explicit RFC3339 cutoff")
	code := f.String("code-sha256", "", "tested source manifest SHA256")
	output := f.String("out", "", "new report file, never overwrite")
	evidence := f.Bool("evidence", false, "also match original entry sizing and decision evidence (v2)")
	if err := f.Parse(args); err != nil {
		return err
	}
	decoded, err := hex.DecodeString(*code)
	if *historyPath == "" || *fillsPath == "" || *output == "" || len(f.Args()) != 0 || err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != *code {
		return fmt.Errorf("--trades, --fills, --as-of, --code-sha256 and --out are required")
	}
	at, err := time.Parse(time.RFC3339Nano, *cutoff)
	if err != nil || at.IsZero() {
		return fmt.Errorf("explicit valid --as-of is required")
	}
	raw, err := readCaptured(*historyPath)
	if err != nil {
		return err
	}
	if strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid captured history JSON")
	}
	var history []trades.Trade
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&history) != nil || history == nil {
		return fmt.Errorf("closed-trade input must be a documented non-null array")
	}
	fills, err := readCaptured(*fillsPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	audit := reconciliation.AuditOutcomes
	if *evidence {
		audit = reconciliation.AuditOutcomeEvidence
	}
	report, err := audit(ctx, history, fills, at)
	if err != nil {
		return err
	}
	result := struct {
		CodeSHA256, HistoryFileSHA256, FillsFileSHA256 string
		Report                                         reconciliation.OutcomeAudit
	}{CodeSHA256: *code, Report: report}
	historyHash, fillsHash := sha256.Sum256(raw), sha256.Sum256(fills)
	result.HistoryFileSHA256, result.FillsFileSHA256 = hex.EncodeToString(historyHash[:]), hex.EncodeToString(fillsHash[:])
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	out, err := os.OpenFile(*output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("audit output must be a new writable file")
	}
	n, werr := out.Write(append(encoded, '\n'))
	serr := out.Sync()
	cerr := out.Close()
	if werr != nil || n != len(encoded)+1 || serr != nil || cerr != nil {
		return fmt.Errorf("audit output incomplete; retained for review")
	}
	if report.Evidence != nil {
		_, err = fmt.Fprintf(stdout, "OBSERVATION_EVIDENCE records=%d cash_eligible=%d risk_source_eligible=%d decision_source_eligible=%d combined_eligible=%d; no execution authority\n", report.InputRecords, report.Eligible, report.Evidence.FinancialAndRiskEligible, report.Evidence.FinancialAndDecisionEligible, report.Evidence.FinancialRiskAndDecisionEligible)
	} else {
		_, err = fmt.Fprintf(stdout, "OBSERVATION_AUDIT records=%d source_matched=%d eligible=%d; no execution authority\n", report.InputRecords, report.SourceMatched, report.Eligible)
	}
	return err
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
