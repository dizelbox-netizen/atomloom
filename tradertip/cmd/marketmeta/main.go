// marketmeta captures public reference observations or inspects exact offline
// artifacts. It has no trading configuration, broker or credential loader.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/marketmeta"
)

type captureFunc func(context.Context, string) (*marketmeta.Snapshot, error)

func readRegular(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > marketmeta.MaxArtifactBytes {
		return nil, fmt.Errorf("metadata input unavailable or outside byte budget")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("metadata input unavailable")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) || !opened.Mode().IsRegular() {
		return nil, fmt.Errorf("metadata input changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, marketmeta.MaxArtifactBytes+1))
	after, statErr := f.Stat()
	if err != nil || statErr != nil || int64(len(raw)) != opened.Size() || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return nil, fmt.Errorf("metadata input changed while reading")
	}
	return raw, nil
}

func run(args []string, out, errs io.Writer, capture captureFunc) error {
	f := flag.NewFlagSet("marketmeta", flag.ContinueOnError)
	f.SetOutput(errs)
	current := f.Bool("capture-current", false, "capture one current public MOEX reference observation; no historical validity is inferred")
	day := f.String("capture-tqbr-day", "", "capture the official MOEX trading-parameter file for a calendar date (YYYY-MM-DD)")
	ticker := f.String("ticker", "", "TQBR ticker for current capture")
	directory := f.String("directory", "", "separate research directory for immutable captures")
	inspect := f.String("inspect", "", "exact offline metadata artifact")
	expected := f.String("expected-sha256", "", "independently expected exact artifact identity")
	from := f.String("coverage-from", "", "optional candle begin, RFC3339")
	through := f.String("coverage-through", "", "optional candle end, RFC3339")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	if *day != "" {
		if *current || *ticker != "" || *directory == "" || *inspect != "" || *expected != "" || *from != "" || *through != "" {
			return fmt.Errorf("daily MOEX capture requires a date and directory")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		snapshot, err := marketmeta.FetchDailyTQBR(ctx, nil, *day)
		if err != nil {
			return err
		}
		path, err := marketmeta.Save(*directory, snapshot)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Path string `json:"path"`
			marketmeta.Info
		}{path, snapshot.Info()})
	}
	if *current {
		if *ticker == "" || *directory == "" || *inspect != "" || *expected != "" || *from != "" || *through != "" || capture == nil {
			return fmt.Errorf("capture requires ticker/directory and no inspection arguments")
		}
		if _, err := marketmeta.ReferenceURL(*ticker); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		snapshot, err := capture(ctx, *ticker)
		if err != nil {
			return err
		}
		if snapshot == nil || snapshot.Info().Ticker != *ticker || snapshot.Info().Kind != marketmeta.CurrentKind {
			return fmt.Errorf("capture returned an incompatible observation")
		}
		path, err := marketmeta.Save(*directory, snapshot)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Status string `json:"status"`
			Path   string `json:"path"`
			marketmeta.Info
		}{"CAPTURED_CURRENT_REFERENCE_ONLY", path, snapshot.Info()})
	}
	if *inspect == "" || *expected == "" || *directory != "" || (*from == "") != (*through == "") || (*ticker != "" && *from == "") {
		return fmt.Errorf("inspection requires artifact/expected identity and optional paired coverage times")
	}
	raw, err := readRegular(*inspect)
	if err != nil {
		return err
	}
	snapshot, err := marketmeta.Parse(raw)
	if err != nil || snapshot.Info().ID != *expected {
		return fmt.Errorf("metadata artifact invalid or differs from expected identity")
	}
	failure := ""
	info := snapshot.Info()
	if *from != "" {
		begin, err1 := time.Parse(time.RFC3339, *from)
		end, err2 := time.Parse(time.RFC3339, *through)
		if err1 != nil || err2 != nil {
			return fmt.Errorf("coverage times must be RFC3339")
		}
		selected := *ticker
		if selected == "" {
			selected = info.Ticker
		}
		info, failure = snapshot.Coverage(selected, begin, end)
	}
	if err := json.NewEncoder(out).Encode(struct {
		Status       string `json:"status"`
		ReadOnly     bool   `json:"readOnly"`
		CoverageTest bool   `json:"coverageTest"`
		CoverageCode string `json:"coverageCode,omitempty"`
		marketmeta.Info
	}{"INSPECTED_METADATA_ONLY", true, *from != "", failure, info}); err != nil {
		return err
	}
	if failure != "" {
		return fmt.Errorf("metadata coverage rejected: %s", failure)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr, func(ctx context.Context, ticker string) (*marketmeta.Snapshot, error) {
		return marketmeta.FetchCurrent(ctx, nil, ticker, nil)
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
