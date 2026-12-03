package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
)

type jobCandleSource struct {
	calls map[string]int
	fail  string
	empty bool
}

func (s *jobCandleSource) Candles(_ context.Context, ticker string, _ int, from, asOf time.Time) ([]moex.Candle, error) {
	if s.calls == nil {
		s.calls = map[string]int{}
	}
	s.calls[ticker]++
	if ticker == s.fail {
		if s.empty {
			return nil, nil
		}
		return nil, fmt.Errorf("synthetic outage")
	}
	var out []moex.Candle
	for day := 0; day < 3; day++ {
		for i := 0; i < 600; i++ {
			p := 100 + .02*float64(i) + math.Sin(float64(i))*.2
			at := time.Date(2018, 1, 10+day, 10, 0, 0, 0, time.FixedZone("MSK", 10800)).Add(time.Duration(i) * time.Minute)
			out = append(out, moex.Candle{Begin: at, Open: p, High: p + .3, Low: p - .3, Close: p + .05, Volume: 1000 + i})
		}
	}
	return out, nil
}
func jobFixture(t *testing.T) (aistrat.Config, *aistrat.AIStrategy, *importJob, string) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.AnalysisIntervalMin = 1
	cfg.Model.Trees, cfg.Model.Depth = 4, 2
	cfg.Model.ValDays = 0
	cfg.CatchUpWork.MaxDays = 1
	ai := aistrat.NewAIStrategy(cfg, nil)
	configuration, err := ai.ResearchConfigurationID()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cfg.BaseDir(), "history-import")
	j, err := openImportJob(context.Background(), root, configuration, []string{"AFKS", "SBER"}, 1, 4, false, time.Date(2018, 1, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, ai, j, configuration
}

func TestImportJobPersistsSourcesAndCompletedTickersAcrossRestart(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprint(empty), func(t *testing.T) {
			cfg, ai, j, configuration := jobFixture(t)
			source := &jobCandleSource{fail: "SBER", empty: empty}
			first, err := runImportJob(context.Background(), cfg, ai, j, source, nil)
			if err == nil || first.DataComplete || first.Completed != 1 || first.Requested != 2 {
				t.Fatal("partial batch admitted", first, err)
			}
			fixedAsOf := j.plan.AsOf
			j, err = openImportJob(context.Background(), j.root, configuration, []string{"SBER", "AFKS"}, 1, 4, true, fixedAsOf.Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			restarted := aistrat.NewAIStrategy(cfg, nil)
			source.fail = ""
			result, err := runImportJob(context.Background(), cfg, restarted, j, source, nil)
			if err != nil || !result.DataComplete || result.Completed != 2 || source.calls["AFKS"] != 1 || source.calls["SBER"] != 2 || !j.plan.AsOf.Equal(fixedAsOf) {
				t.Fatal("resume did not preserve fixed source/coverage", result, source.calls, err)
			}
			if _, err := restarted.ReloadResearchTrainingContext(context.Background(), result.TrainingVersion); err != nil {
				t.Fatal(err)
			}
			rows, err := restarted.LoadDatasetFromDisk(time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			tickers := map[string]bool{}
			for _, r := range rows {
				tickers[r.Ticker] = true
			}
			if len(tickers) != 2 || restarted.DatasetSize() != len(rows) {
				t.Fatal("earlier ticker missing from training memory", tickers, len(rows), restarted.DatasetSize())
			}
			fit, err := restarted.RetrainImportedStoreContext(context.Background(), result.TrainingVersion, j.plan.AsOf, j.plan.Tickers)
			if err != nil || !fit.Published || fit.Train != len(rows) {
				t.Fatal("incomplete training universe", fit, len(rows), err)
			}
		})
	}
}

func TestImportJobRecentEmptyRawNeverAcknowledgesTicker(t *testing.T) {
	cfg, ai, j, _ := jobFixture(t)
	folder := filepath.Join(cfg.BaseDir(), "raw", time.Now().AddDate(0, 0, -1).Format("2006/01/02"))
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "SBER.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	source := &jobCandleSource{}
	out, err := runImportJob(context.Background(), cfg, ai, j, source, nil)
	if err != nil || !out.DataComplete || source.calls["SBER"] != 1 || source.calls["AFKS"] != 1 {
		t.Fatal("filename replaced coverage proof", out, source.calls, err)
	}
}

func TestImportJobChangedPlanSourceOrPartitionFailsClosed(t *testing.T) {
	for _, fault := range []string{"config", "interval", "universe", "source", "event", "raw", "missing_pointer"} {
		t.Run(fault, func(t *testing.T) {
			cfg, ai, j, configuration := jobFixture(t)
			source := &jobCandleSource{fail: "SBER"}
			if _, err := runImportJob(context.Background(), cfg, ai, j, source, nil); err == nil {
				t.Fatal("missing partial fixture")
			}
			if fault == "config" || fault == "interval" || fault == "universe" {
				interval, tickers := 1, []string{"AFKS", "SBER"}
				if fault == "config" {
					configuration = importHash([]byte("changed"))
				}
				if fault == "interval" {
					interval = 5
				}
				if fault == "universe" {
					tickers = []string{"AFKS"}
				}
				if _, err := openImportJob(context.Background(), j.root, configuration, tickers, interval, 4, true, j.plan.AsOf.Add(time.Hour)); err == nil {
					t.Fatal("changed plan accepted")
				}
				return
			}
			switch fault {
			case "missing_pointer":
				if err := os.Remove(filepath.Join(j.root, "current.json")); err != nil {
					t.Fatal(err)
				}
			case "source":
				for _, e := range j.events {
					if e.Kind == "source" {
						if err := os.WriteFile(j.sourcePath(e.Source), []byte("{}"), 0600); err != nil {
							t.Fatal(err)
						}
						break
					}
				}
			case "event":
				if err := os.WriteFile(filepath.Join(j.eventRoot(), "000001.json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "raw":
				if err := os.WriteFile(filepath.Join(cfg.BaseDir(), "raw", "2018", "01", "10", "AFKS.txt"), []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := openImportJob(context.Background(), j.root, configuration, j.plan.Tickers, 1, 4, true, j.plan.AsOf.Add(time.Hour))
			if err == nil {
				source.fail = ""
				_, err = runImportJob(context.Background(), cfg, aistrat.NewAIStrategy(cfg, nil), reopened, source, nil)
			}
			if err == nil {
				t.Fatal("corrupted continuation accepted", fault)
			}
		})
	}
}

func TestImportJobLockAndRetainedPartialFiles(t *testing.T) {
	_, _, j, configuration := jobFixture(t)
	unlock, err := lockImportJob(j.root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if release, err := lockImportJob(j.root); err == nil {
		release()
		t.Fatal("parallel job owner accepted")
	}
	if err := os.MkdirAll(j.eventRoot(), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.eventRoot(), ".checkpoint-uncommitted")
	if err := os.WriteFile(path, []byte("uncommitted"), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := openImportJob(context.Background(), j.root, configuration, j.plan.Tickers, 1, 4, true, j.plan.AsOf.Add(time.Hour))
	if err != nil || len(reopened.events) != 0 {
		t.Fatal("temporary file inferred as progress", err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "uncommitted" {
		t.Fatal("uncommitted evidence deleted", err)
	}
	if !reflect.DeepEqual(j.plan, reopened.plan) {
		t.Fatal("fixed plan changed")
	}
}
