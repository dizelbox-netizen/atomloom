package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
)

func TestBasketNetRankingRegisteredComparison(t *testing.T) {
	root := os.Getenv("TRADERTIP_NET_RANKING_ROOT")
	if root == "" {
		t.Skip("explicit registered diagnostic directory required")
	}
	read := func(name string, limit int) []byte {
		t.Helper()
		raw, err := researchstore.ReadFile(filepath.Join(root, name), limit)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	write := func(name string, value any) {
		t.Helper()
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(filepath.Join(root, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = file.Write(append(raw, '\n'))
		if closeErr := file.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	protocol := read("protocol.json", 1<<16)
	var plan struct {
		ID, Scope                         string
		Training                          [2]string
		Evaluation                        [2]string
		Universe                          []string
		MinimumTrainingSessions           int
		MaximumFinancialRuns              int
		Arms                              []string
		ValidatedOOS, ExecutionAuthorized bool
	}
	if err := json.Unmarshal(protocol, &plan); err != nil || plan.ID != "NR1" || plan.ValidatedOOS || plan.ExecutionAuthorized ||
		plan.Training != [2]string{"2022-07-01", "2023-01-01"} || plan.Evaluation != [2]string{"2023-01-01", "2023-04-01"} ||
		plan.MinimumTrainingSessions != 20 || plan.MaximumFinancialRuns != 5 ||
		fmt.Sprint(plan.Universe) != "[SBER GAZP LKOH]" || fmt.Sprint(plan.Arms) != "[TRAIN_RAW RAW NET RAW_COST_X2 NET_COST_X2]" {
		t.Fatal("net ranking protocol differs from registered matrix", err)
	}
	date := func(s string) time.Time {
		at, err := time.ParseInLocation(time.DateOnly, s, optMSK)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	manifest := read("go-source.json", sourcebundle.ManifestMaxBytes)
	archive := read("go-source.tar.gz", sourcebundle.ArchiveMaxBytes)
	codeID := researchstore.Hash(manifest)
	store, err := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, codeID)
	if err != nil {
		t.Fatal(err)
	}
	req := entryEconomicsPreset()
	for i := range req.Assets {
		req.Assets[i].Data.From, req.Assets[i].Data.Until = date("2022-06-01"), date(plan.Evaluation[1])
	}
	stocks, audits, declaration, err := stockHistoryLoad(root, &stockHistoryRequest{Assets: req.Assets})
	if err != nil {
		t.Fatal(err)
	}
	stocks, err = entryEconomicsLots(stocks, req.Assets)
	if err != nil {
		t.Fatal(err)
	}
	var minutes []backtest.BasketStock
	for _, asset := range req.Assets {
		cfg := asset.Data
		cfg.TargetMinutes = 1
		raw := read("data/"+cfg.Ticker+".json.gz", history.MaxCompressedBytes)
		candles, _, err := history.LoadCompactGzip(bytes.NewReader(raw), cfg)
		if err != nil {
			t.Fatal(err)
		}
		minutes = append(minutes, backtest.BasketStock{Ticker: cfg.Ticker, Candles: candles, IntervalMinutes: 1})
	}
	d, err := parseBasketResearchDeclaration(declaration)
	if err != nil {
		t.Fatal(err)
	}
	d.Liquidity.ParticipationWindowMinutes, d.Liquidity.ExecutionIntervalMinutes, d.Liquidity.EntryTTLMinutes = 5, 1, 5
	d.Liquidity.CompactParticipationAudit = true
	// These phases are explicitly a clock assumption for both arms. No
	// modeled holiday or missing market observation becomes a synthetic fill.
	calendar := sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR"}
	for day := date("2022-06-01"); day.Before(date(plan.Evaluation[1])); day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		calendar.Records = append(calendar.Records, sessioncalendar.Record{
			Day: day.Format(time.DateOnly), KnownAt: date("2022-05-31"), PublishedAt: date("2022-05-31"),
			SourceURL: "https://tradertip.invalid/nr1/session-scenario", SourceSHA256: researchstore.Hash(protocol),
			Phases: []sessioncalendar.Phase{{From: day.Add(10 * time.Hour), Until: day.Add(18 * time.Hour), Mode: sessioncalendar.Continuous}},
		})
	}
	d.Calendar, err = json.Marshal(calendar)
	if err != nil {
		t.Fatal(err)
	}
	declaration, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	arms := make(map[string]backtest.BasketParams)
	base := entryEconomicsClock(req.Parameters, d.Liquidity)
	write("registration.json", map[string]any{"codeID": codeID, "protocolID": researchstore.Hash(protocol),
		"parameters": base, "data": audits, "declaration": d, "goTests": "TestBasketNetRankingRegisteredComparison"})
	window := func(id string, period [2]string) []backtest.BasketStock {
		t.Helper()
		selected, err := entryEconomicsSlice(stocks, minutes, entryEconomicsWindow{id, date(period[0]), date(period[1])})
		if err != nil {
			t.Fatal(err)
		}
		return selected
	}
	train := window("training", plan.Training)
	later := window("evaluation", plan.Evaluation)
	results := map[string]any{}
	run := func(arm string, tape []backtest.BasketStock, params backtest.BasketParams) (*backtest.BasketResult, string) {
		t.Helper()
		if len(results) >= plan.MaximumFinancialRuns || results[arm] != nil {
			t.Fatal("net ranking attempt budget exhausted")
		}
		write(arm+"-started.json", params)
		t.Log("NR1:", arm)
		result := runBasketRecordedExperiment(store, declaration, strategy.NewSet(strategy.SetConfig{}), tape, params)
		if result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" || result.Full.InputError != "" {
			write(arm+"-refused.json", result)
			t.Fatalf("%s: %s (%+v)", arm, result.Full.InputError, result.Attempt)
		}
		inspection, err := store.Inspect(result.Attempt.ID)
		if err != nil {
			t.Fatal(err)
		}
		if result.Accounting.Unattributed != 0 || !result.Full.Research.BindingsConsistent ||
			math.Abs(result.Accounting.ReconciliationResidual) > .001 {
			t.Fatal("simulation account does not reconcile")
		}
		var observed *backtest.BasketQualityAudit
		if result.EntryQuality != nil {
			copy := *result.EntryQuality
			copy.Events = nil
			observed = &copy
		}
		row := map[string]any{"netRub": result.Full.Capital - params.Initial, "maxDrawdown": result.Full.MaxDrawdown,
			"trades": len(result.Trades), "positions": len(result.Positions), "pendingExits": len(result.ExitExecution.Pending),
			"overnightCarryViolations": result.ExitExecution.OvernightCarryViolations, "profitFactor": result.Accounting.ProfitFactor,
			"turnoverRub": result.Accounting.Turnover, "paidCommissionRub": result.Accounting.PaidCommission,
			"reconciliationResidual": result.Accounting.ReconciliationResidual, "resultID": inspection.Terminal.ResultHash,
			"attempt": result.Attempt, "quality": observed}
		write(arm+"-result.json", row)
		results[arm] = row
		return result, inspection.Terminal.ResultHash
	}
	training, id := run("TRAIN_RAW", train, base)
	net, err := backtest.FitBasketNetRanking(training, id, date(plan.Evaluation[0]), plan.MinimumTrainingSessions)
	if err != nil {
		t.Fatal(err)
	}
	write("frozen-ranking.json", net)
	arms["RAW"] = base
	netParams := base
	netParams.EntryQuality = &backtest.BasketQualityConfig{Rule: "net_expectation", NetRanking: &net}
	arms["NET"] = netParams
	for _, arm := range plan.Arms[1:3] {
		stress := arms[arm]
		stress.Cost.CommissionPct *= 2
		stress.Cost.SpreadPct *= 2
		stress.Cost.SlippagePct *= 2
		arms[arm+"_COST_X2"] = stress
	}
	for _, arm := range plan.Arms[1:] {
		run(arm, later, arms[arm])
	}
	write("result.json", map[string]any{"id": plan.ID, "arms": results, "cashNetRub": 0,
		"validatedOOS": false, "executionAuthorized": false})
}
