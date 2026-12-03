// quantlab runs the historical portfolio replay kernel.
// It cannot submit broker orders. Research data never writes into live account state.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"tradertip/internal/portfolio"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	mode := flag.String("mode", "replay", "replay only (no broker orders)")
	cache := flag.String("cache", "data/behavior/cache", "daily OHLCV cache")
	universe := flag.String("universe", "", "explicit instrument JSON map; required")
	strategy := flag.String("strategy", "breakout", "breakout, momentum, pullback")
	start := flag.String("start", "2022-01-01", "first decision date; earlier history only warms indicators")
	end := flag.String("end", "9999-12-31", "last closed session to consume")
	output := flag.String("out", "", "report JSON path")
	costScale := flag.Float64("cost-scale", 1, "commission and slippage multiplier")
	regime := flag.Bool("regime-filter", true, "enable causal entry vetoes")
	flag.Parse()
	if *mode != "replay" {
		return fmt.Errorf("only historical replay is supported; local PAPER was removed")
	}
	if *universe == "" {
		return fmt.Errorf("--universe is required: lot and sector may not be guessed")
	}
	var instruments map[string]portfolio.Instrument
	u, err := readSafe(*universe)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(u, &instruments); err != nil {
		return err
	}
	c := portfolio.DefaultConfig()
	c.Strategy = *strategy
	c.Start = *start
	c.Commission *= *costScale
	c.Slippage *= *costScale
	c.RegimeFilter = *regime
	s, err := portfolio.New(c, instruments)
	if err != nil {
		return err
	}
	sources := map[string]string{"universe": fmt.Sprintf("%x", sha256.Sum256(u))}
	{
		batches := map[string]map[string]portfolio.Bar{}
		tickers := make([]string, 0, len(instruments))
		for t := range instruments {
			tickers = append(tickers, t)
		}
		sort.Strings(tickers)
		valid := regexp.MustCompile(`^[A-Z0-9_-]+$`)
		for _, ticker := range tickers {
			if !valid.MatchString(ticker) {
				return fmt.Errorf("invalid ticker %q", ticker)
			}
			path := filepath.Join(*cache, ticker+".json")
			raw, err := readSafe(path)
			if err != nil {
				return err
			}
			sources[ticker] = fmt.Sprintf("%x", sha256.Sum256(raw))
			var bars []portfolio.Bar
			if err = json.Unmarshal(raw, &bars); err != nil {
				return err
			}
			prev := ""
			for _, b := range bars {
				if len(b.Day) >= 10 {
					b.Day = b.Day[:10]
				}
				if err = b.Validate(); err != nil {
					return fmt.Errorf("%s %s: %w", ticker, b.Day, err)
				}
				if b.Day <= prev {
					return fmt.Errorf("%s: duplicate or unordered daily bars", ticker)
				}
				prev = b.Day
				if b.Day > *end {
					continue
				}
				if batches[b.Day] == nil {
					batches[b.Day] = map[string]portfolio.Bar{}
				}
				batches[b.Day][ticker] = b
			}
		}
		days := make([]string, 0, len(batches))
		for d := range batches {
			days = append(days, d)
		}
		sort.Strings(days)
		for _, d := range days {
			if err = s.Step(d, batches[d]); err != nil {
				return err
			}
		}
	}
	report := struct {
		Version     string            `json:"version"`
		Mode        string            `json:"mode"`
		Sources     map[string]string `json:"sources_sha256"`
		Config      portfolio.Config  `json:"config"`
		Metrics     portfolio.Metrics `json:"metrics"`
		Approval    string            `json:"approval"`
		Limitations []string          `json:"limitations"`
		State       *portfolio.State  `json:"state"`
	}{portfolio.Version, *mode, sources, c, s.Metrics(.10), "research_only", []string{
		"Current selected universe: survivorship and historical lot changes require external point-in-time data.",
		"No verified corporate-action, dividends, tax, or total-return benchmark feed supplied.",
		"Cash comparison is a constant 10% annual scenario, not observed historical deposit returns.",
		"OHLC simulated fills and liquidity caps are assumptions, not exchange fills.",
		"Drawdown limits stop new entries; gaps can exceed the loss threshold. No future profitability guarantee.",
		"Historical periods have been used in earlier research; only a future frozen forward run is new evidence.",
	}, s}
	if *output != "" {
		if err = writeJSON(*output, report); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(report.Metrics, "", "  ")
	fmt.Println(string(b))
	return nil
}

func readSafe(path string) ([]byte, error) {
	if err := safePath(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
func safePath(path string) error {
	a, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	cur := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(a, cur), string(filepath.Separator)) {
		if part == ".env" || strings.HasPrefix(part, ".env.") || part == ".idea" {
			return fmt.Errorf("restricted path")
		}
		cur = filepath.Join(cur, part)
		st, e := os.Lstat(cur)
		if e != nil {
			if os.IsNotExist(e) {
				continue
			}
			return e
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink path not accepted: %s", cur)
		}
	}
	return nil
}
func writeJSON(path string, v any) error {
	if err := safePath(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".quant-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
