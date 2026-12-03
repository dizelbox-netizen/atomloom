package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketstrategy"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

const researchBasketTaskSchema = "research-basket-task-v1"

type researchCandidate struct {
	ID            string          `json:"id"`
	Family        string          `json:"family"`
	Version       int             `json:"version"`
	Configuration json.RawMessage `json:"configuration"`
}

type researchBasketTask struct {
	Schema              string                `json:"schema"`
	Mode                string                `json:"mode"`
	PlanID              string                `json:"planID"`
	TaskID              string                `json:"taskID"`
	CodeID              string                `json:"codeID"`
	StocksSHA256        string                `json:"stocksSHA256"`
	From                time.Time             `json:"from"`
	Until               time.Time             `json:"until"`
	Candidate           researchCandidate     `json:"candidate"`
	Declaration         json.RawMessage       `json:"declaration"`
	Parameters          backtest.BasketParams `json:"parameters"`
	ExecutionAuthorized *bool                 `json:"executionAuthorized"`
}

type researchBasketTaskResult struct {
	Schema              string                 `json:"schema"`
	Status              string                 `json:"status"`
	PlanID              string                 `json:"planID"`
	TaskID              string                 `json:"taskID"`
	TaskSHA256          string                 `json:"taskSHA256"`
	CodeID              string                 `json:"codeID"`
	StartedAt           time.Time              `json:"startedAt"`
	FinishedAt          time.Time              `json:"finishedAt"`
	Reason              string                 `json:"reason,omitempty"`
	Result              *backtest.BasketResult `json:"result,omitempty"`
	ExecutionAuthorized bool                   `json:"executionAuthorized"`
	ValidatedOOS        bool                   `json:"validatedOOS"`
	LiveApproved        bool                   `json:"liveApproved"`
}

var researchTaskName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,79}$`)

func decodeResearchTaskJSON(raw []byte, target interface{}) error {
	if len(raw) == 0 || len(raw) > 64<<20 || strictjson.Check(raw) != nil {
		return fmt.Errorf("ambiguous or oversized research task input")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(target)
}

type researchCash struct{}

func (researchCash) ResearchDefinition() ([]byte, error) {
	return []byte(`{"schema":"cash-no-trade-v1"}`), nil
}
func (researchCash) Signal([]float64) (strategy.Signal, string) { return strategy.Hold, "cash_control" }

func researchTaskStrategy(c researchCandidate) (interface{}, error) {
	if !researchTaskName.MatchString(c.ID) || (c.Version != 1 && (c.Family != "VWAP" || c.Version != 2)) {
		return nil, fmt.Errorf("explicit versioned candidate required")
	}
	switch c.Family {
	case "CASH", "SET":
		var cfg struct{}
		if err := decodeResearchTaskJSON(c.Configuration, &cfg); err != nil || string(bytes.TrimSpace(c.Configuration)) != "{}" {
			return nil, fmt.Errorf("baseline candidate configuration must be empty")
		}
		if c.Family == "CASH" {
			return researchCash{}, nil
		}
		return strategy.NewSet(strategy.SetConfig{}), nil
	case "ORB":
		var cfg sessionstrategy.OpeningRangeConfig
		if err := decodeResearchTaskJSON(c.Configuration, &cfg); err != nil {
			return nil, err
		}
		return sessionstrategy.NewOpeningRange(cfg)
	case "VWAP":
		var cfg sessionstrategy.VWAPReversionConfig
		if err := decodeResearchTaskJSON(c.Configuration, &cfg); err != nil {
			return nil, err
		}
		if (c.Version == 2) != (cfg.ObservedTurnoverCurrency == "RUB") {
			return nil, fmt.Errorf("VWAP version 2 requires observed RUB turnover; version 1 uses the price proxy")
		}
		return sessionstrategy.NewVWAPReversion(cfg)
	case "RELATIVE":
		var cfg marketstrategy.Config
		if err := decodeResearchTaskJSON(c.Configuration, &cfg); err != nil {
			return nil, err
		}
		return marketstrategy.NewRelativeStrength(cfg)
	default:
		return nil, fmt.Errorf("unsupported registered research family")
	}
}

func researchTaskInputs(t researchBasketTask, stockRaw []byte) ([]backtest.BasketStock, error) {
	if t.Schema != researchBasketTaskSchema || t.Mode != "BACKTEST" || !researchTaskName.MatchString(t.PlanID) || !researchTaskName.MatchString(t.TaskID) ||
		t.ExecutionAuthorized == nil || *t.ExecutionAuthorized || t.From.IsZero() || !t.Until.After(t.From) || t.Until.After(time.Now()) || t.Until.Sub(t.From) > 3660*24*time.Hour {
		return nil, fmt.Errorf("explicit historical BACKTEST task required")
	}
	p := t.Parameters
	if !p.Intraday || p.Short || p.Leverage != 0 || p.Risk.ShortLeverage != 0 || len(p.HoldOvernight) > 0 || p.MaxHoldBars <= 0 || p.MaxEntriesPerTickerDay <= 0 ||
		p.Initial <= 0 || p.Risk.MaxPosShare <= 0 || p.Risk.PerTradeRisk <= 0 || p.Risk.MaxDailyLoss <= 0 || p.Risk.MaxDrawdown <= 0 ||
		p.Cost.CommissionPct <= 0 || p.Cost.SpreadPct < 0 || p.Cost.SlippagePct < 0 || p.Signals != nil || p.EntryPolicy != nil || p.Proactive != nil || p.EntryQuality != nil || p.ReversalExitMode != "" {
		return nil, fmt.Errorf("cash-long intraday risk, costs and holding limits must be declared; external execution modules forbidden")
	}
	d, err := parseBasketResearchDeclaration(t.Declaration)
	if err != nil {
		return nil, err
	}
	if len(d.Calendar) == 0 || d.MaxDrawdown != p.Risk.MaxDrawdown || d.Liquidity.ExecutionIntervalMinutes <= 0 || d.Liquidity.ParticipationWindowMinutes <= 0 || d.Liquidity.EntryTTLMinutes <= 0 {
		return nil, fmt.Errorf("explicit calendar, risk and physical execution clock required")
	}
	if researchstore.Hash(stockRaw) != t.StocksSHA256 {
		return nil, fmt.Errorf("task stock bytes differ")
	}
	var captures []basketStockCapture
	if err := decodeResearchTaskJSON(stockRaw, &captures); err != nil {
		return nil, err
	}
	if len(captures) == 0 || len(captures) > 40 {
		return nil, fmt.Errorf("bounded declared market required")
	}
	stocks := make([]backtest.BasketStock, len(captures))
	count := 0
	for i, s := range captures {
		if len(s.AI) > 0 || s.IntervalMinutes <= 0 || s.IntervalMinutes > 60 || len(s.ExecutionCandles) == 0 || s.WarmupBars < 0 {
			return nil, fmt.Errorf("source/fine clocks required; AI observation injection forbidden")
		}
		if len(s.Metadata) > 0 {
			return nil, fmt.Errorf("instrument metadata must be declared once in the task declaration")
		}
		warmup := 0
		for _, bar := range s.Candles {
			close := bar.Begin.Add(time.Duration(s.IntervalMinutes) * time.Minute)
			if !bar.Begin.Before(t.Until) || close.After(t.Until) {
				return nil, fmt.Errorf("task cannot read following research phases")
			}
			if bar.Begin.Before(t.From) {
				if close.After(t.From) {
					return nil, fmt.Errorf("source window overlaps research split")
				}
				warmup++
			}
		}
		if warmup != s.WarmupBars || warmup == len(s.Candles) {
			return nil, fmt.Errorf("task warmup boundary differs")
		}
		for _, bar := range s.ExecutionCandles {
			if !bar.Begin.Before(t.Until) || bar.Begin.Add(time.Duration(d.Liquidity.ExecutionIntervalMinutes)*time.Minute).After(t.Until) {
				return nil, fmt.Errorf("execution tape crosses task period")
			}
		}
		count += len(s.Candles) + len(s.ExecutionCandles)
		if count > 1_000_000 {
			return nil, fmt.Errorf("task observation budget exceeded")
		}
		stocks[i] = backtest.BasketStock{Ticker: s.Ticker, Lot: s.Lot, IntervalMinutes: s.IntervalMinutes, WarmupBars: s.WarmupBars, Candles: s.Candles, ExecutionCandles: s.ExecutionCandles}
	}
	// Retain the original unit-tagged observations until the existing durable
	// attempt captures them. Check-only and execution normalize at the same
	// preparation boundary, without replacing the source evidence with shares.
	return attachBasketSourceMetadata(d, stocks)
}

// Task dates are the authoritative evaluation scope. Source warmup remains
// available to indicators, but cannot silently become part of reported returns.
// Resolve into a fresh value so neither the decoded input nor its optional
// window pointer can be changed by downstream profile/cache preparation.
func researchTaskEvaluationParameters(task researchBasketTask) (backtest.BasketParams, error) {
	p := task.Parameters
	if task.From.IsZero() || !task.Until.After(task.From) {
		return p, fmt.Errorf("explicit research task evaluation period required")
	}
	if w := p.EvaluationWindow; w != nil && (!w.From.Equal(task.From) || !w.Until.Equal(task.Until)) {
		return p, fmt.Errorf("research task and parameter evaluation periods conflict")
	}
	window := backtest.BasketEvaluationWindow{From: task.From.UTC().Round(0), Until: task.Until.UTC().Round(0)}
	p.EvaluationWindow = &window
	return p, nil
}

func writeResearchTaskJSON(path string, v interface{}) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(raw) > 64<<20 {
		return fmt.Errorf("research result exceeds output budget")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(append(raw, '\n')); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// The only task entry point. It is dispatched before ordinary flags, Engine,
// broker SDK, restore, loops or model initialization. No credentials are read.
func runResearchBasketTask(args []string, out, errors io.Writer) error {
	flags := flag.NewFlagSet("research-basket-task", flag.ContinueOnError)
	flags.SetOutput(errors)
	root := flags.String("root", "", "explicit isolated task directory")
	expected := flags.String("expected-task-sha256", "", "registered task bytes")
	checkOnly := flags.Bool("check-only", false, "validate immutable research inputs without computing signals or portfolio")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *root == "" || len(*expected) != 64 {
		return fmt.Errorf("only an explicit isolated research task is accepted")
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	for _, part := range strings.Split(filepath.ToSlash(abs), "/") {
		if strings.HasPrefix(part, ".") || part == "Library" {
			return fmt.Errorf("restricted task directory")
		}
	}
	raw, err := researchstore.ReadFile(filepath.Join(abs, "task.json"), 4<<20)
	if err != nil {
		return err
	}
	if researchstore.Hash(raw) != *expected {
		return fmt.Errorf("task hash differs from registered input")
	}
	var task researchBasketTask
	if err := decodeResearchTaskJSON(raw, &task); err != nil {
		return err
	}
	parameters, err := researchTaskEvaluationParameters(task)
	if err != nil {
		return err
	}
	stockRaw, err := researchstore.ReadFile(filepath.Join(abs, "stocks.json"), 64<<20)
	if err != nil {
		return err
	}
	stocks, err := researchTaskInputs(task, stockRaw)
	if err != nil {
		return err
	}
	ind, err := researchTaskStrategy(task.Candidate)
	if err != nil {
		return err
	}
	manifest, err := researchstore.ReadFile(filepath.Join(abs, "source-manifest.json"), sourcebundle.ManifestMaxBytes)
	if err != nil {
		return err
	}
	archive, err := researchstore.ReadFile(filepath.Join(abs, "source.tar.gz"), sourcebundle.ArchiveMaxBytes)
	if err != nil {
		return err
	}
	if _, err = sourcebundle.Verify(manifest, archive, task.CodeID); err != nil {
		return err
	}
	if *checkOnly {
		if compatibility := backtest.AssessBasketCompatibility(ind, parameters); compatibility.Blocked {
			return fmt.Errorf("strategy and execution contract differ")
		}
		_, params, err := prepareBasketExperiment(task.Declaration, ind, stocks, parameters)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Schema     string                      `json:"schema"`
			TaskSHA256 string                      `json:"taskSHA256"`
			Profile    backtest.BasketResearchInfo `json:"profile"`
			ReadOnly   bool                        `json:"readOnly"`
		}{"research-basket-task-check-v1", *expected, params.ResearchProfile.Info(), true})
	}
	native := filepath.Join(abs, "native")
	if err := os.Mkdir(native, 0700); err != nil {
		return fmt.Errorf("task already started or unavailable; preserve existing attempt")
	}
	receipt := researchBasketTaskResult{Schema: "research-basket-task-result-v1", Status: "STARTED", PlanID: task.PlanID, TaskID: task.TaskID, TaskSHA256: *expected, CodeID: task.CodeID, StartedAt: time.Now().UTC()}
	if err := writeResearchTaskJSON(filepath.Join(native, "started.json"), receipt); err != nil {
		return err
	}
	finish := func(problem error) error {
		receipt.FinishedAt = time.Now().UTC()
		if problem != nil {
			if receipt.Status != "REJECTED" {
				receipt.Status = "FAILED"
			}
			receipt.Reason = problem.Error()
		}
		if err := writeResearchTaskJSON(filepath.Join(native, "result.json"), receipt); err != nil {
			return err
		}
		if err := json.NewEncoder(out).Encode(receipt); err != nil {
			return err
		}
		return problem
	}
	store, err := researchstore.Open(filepath.Join(native, "registry"), manifest, archive, task.CodeID)
	if err != nil {
		return finish(err)
	}
	p := parameters
	if task.Candidate.Family != "CASH" {
		p.Signals = precomputeDeclaredBasketSignals(store, task.Declaration, ind, stocks, p)
		if p.Signals == nil || p.Signals.InputError != "" {
			return finish(fmt.Errorf("recorded strategy signal computation failed"))
		}
	}
	receipt.Result = runBasketRegisteredSession(store, task.Declaration, ind, stocks, p)
	if receipt.Result == nil || receipt.Result.Attempt == nil || !receipt.Result.Attempt.Recorded {
		return finish(fmt.Errorf("native portfolio attempt incomplete"))
	}
	receipt.Status = receipt.Result.Attempt.State
	if receipt.Status != "TESTED" || receipt.Result.Full.InputError != "" {
		reason := receipt.Result.Full.InputError
		if reason == "" {
			reason = "research attempt did not reach TESTED"
		}
		return finish(fmt.Errorf("%s", reason))
	}
	return finish(nil)
}
