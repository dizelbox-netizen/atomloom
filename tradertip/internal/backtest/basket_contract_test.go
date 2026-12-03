package backtest

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/strategy"
)

type contractDeclaredControl struct {
	exitCausalControl
	version *int
	mutate  func()
}

func (c contractDeclaredControl) ResearchDefinition() ([]byte, error) {
	v := 1
	if c.version != nil {
		v = *c.version
	}
	return json.Marshal(struct {
		Schema  string
		Version int
	}{"toy-fixed-causal-control-v1", v})
}
func (c contractDeclaredControl) Signal(p []float64) (strategy.Signal, string) {
	if c.mutate != nil {
		c.mutate()
	}
	return c.exitCausalControl.Signal(p)
}

func contractFixture(t *testing.T) (contractDeclaredControl, []BasketStock, BasketParams) {
	t.Helper()
	cs := liquidityRegressionTape()
	at := cs[0].Begin
	m := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.KnownAt = at.Add(-time.Hour)
		d.EffectiveFrom = at
		d.EffectiveUntil = at.Add(time.Hour)
	})
	p := liquidityRegressionParams(t, 0)
	p.RequireMetadataCoverage = true
	p.RequireResearchProfile = true
	p.Risk.MaxDrawdown = .1
	p.MaxPositions = 3
	return contractDeclaredControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs, Metadata: []*marketmeta.Snapshot{m}}}, p
}

func TestBasketContractRegisteredRoundTripAndBoundExecution(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	profile, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	round, err := ParseBasketResearchProfile(profile.Artifact())
	if err != nil || round.Info().ID != profile.Info().ID {
		t.Fatalf("round trip: %v", err)
	}
	copy := profile.Artifact()
	copy[0] = 'x'
	if bytes.Equal(copy, profile.Artifact()) {
		t.Fatal("profile aliases exported bytes")
	}
	p.ResearchProfile = profile
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" || r.Dates != 4 || r.InputAudit.Research == nil || !r.InputAudit.Research.BindingsConsistent || len(r.Full.ResearchArtifact) == 0 {
		t.Fatalf("registered execution rejected: %+v", r.InputAudit)
	}
	info := r.InputAudit.Research
	if info.ExecutionAuthorized || info.LiveAuthorized || info.EconomicsValidated || info.CodeIndependentlyAttested || info.SourceIndependentlyAttested {
		t.Fatal("scenario identity granted authority")
	}
	if profile.Info().BindingsConsistent {
		t.Fatal("unexecuted declaration claims runtime consistency")
	}
}

func TestBasketContractMissingProfileCannotEvaluateStrategy(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	calls := 0
	ind.mutate = func() { calls++ }
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError == "" || r.Dates != 0 || calls != 0 || r.InputAudit.FailureCodes["research_profile_rejected"] != 1 {
		t.Fatal("missing contract reached strategy evaluation")
	}
}

func TestBasketContractChangedSourceOrMetadataRejected(t *testing.T) {
	for _, kind := range []string{"price", "volume", "metadata"} {
		ind, stocks, p := contractFixture(t)
		profile, err := RegisterBasketResearch(ind, stocks, p)
		if err != nil {
			t.Fatal(err)
		}
		p.ResearchProfile = profile
		switch kind {
		case "price":
			stocks[0].Candles[3].Close = 99
			stocks[0].Candles[3].Low = 99
		case "volume":
			stocks[0].Candles[3].Volume++
		case "metadata":
			at := stocks[0].Candles[0].Begin
			stocks[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
				d.Tick = "0.1"
				d.KnownAt = at.Add(-time.Hour)
				d.EffectiveFrom = at
				d.EffectiveUntil = at.Add(time.Hour)
			})}
		}
		r := RunBasket(ind, stocks, p)
		if r.Full.InputError == "" || r.Dates != 0 {
			t.Fatalf("changed %s escaped profile", kind)
		}
	}
}

func TestBasketContractEveryChangedExecutionInputInvalidatesBinding(t *testing.T) {
	changes := []func(*BasketParams){func(p *BasketParams) { p.Cost.CommissionPct = .001 }, func(p *BasketParams) { p.Risk.MaxDailyLoss = .2 }, func(p *BasketParams) { p.Risk.MaxDrawdown = .05 },
		func(p *BasketParams) { p.Liquidity.Participation = .05 }, func(p *BasketParams) { p.Liquidity.ExtraSignalDelayBars = 1 }, func(p *BasketParams) { p.Cooldown = 3 }, func(p *BasketParams) { p.MaxPositions = 2 }, func(p *BasketParams) { p.EvalWindow = 30 }}
	for i, change := range changes {
		ind, stocks, p := contractFixture(t)
		profile, err := RegisterBasketResearch(ind, stocks, p)
		if err != nil {
			t.Fatal(err)
		}
		p.ResearchProfile = profile
		change(&p)
		r := RunBasket(ind, stocks, p)
		if r.Full.InputError == "" || r.Dates != 0 {
			t.Fatalf("changed input %d executed", i)
		}
	}
}

func TestBasketContractChangedStrategyBeforeAndDuringRunRejected(t *testing.T) {
	for _, during := range []bool{false, true} {
		ind, stocks, p := contractFixture(t)
		v := 1
		ind.version = &v
		profile, err := RegisterBasketResearch(ind, stocks, p)
		if err != nil {
			t.Fatal(err)
		}
		p.ResearchProfile = profile
		if during {
			ind.mutate = func() { v = 2 }
		} else {
			v = 2
		}
		r := RunBasket(ind, stocks, p)
		if r.Full.InputError == "" {
			t.Fatal("changed strategy admitted")
		}
		if during && (r.Dates != 4 || r.InputAudit.Research.BindingsConsistent) {
			t.Fatal("in-run change lost evidence or kept binding")
		}
	}
}

func TestBasketContractSourceMutationDuringRunRejected(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	profile, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ResearchProfile = profile
	ind.mutate = func() { stocks[0].Candles[3].Volume++ }
	r := RunBasket(ind, stocks, p)
	if !strings.Contains(r.Full.InputError, "changed during simulation") || r.InputAudit.Research.BindingsConsistent {
		t.Fatal("source changed during run without rejection")
	}
}

func TestBasketContractDeclarationCannotGrantAuthorityOrRehashInvalidParameters(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	profile, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"mode", "authority", "liquidity", "missing_drawdown"} {
		var doc basketResearchDocument
		if err := json.Unmarshal(profile.Artifact(), &doc); err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "mode":
			doc.Mode = "LIVE"
		case "authority":
			raw := append([]byte(nil), profile.Artifact()...)
			raw = append(raw[:len(raw)-1], []byte(`,"LiveAuthorized":true}`)...)
			if _, err := ParseBasketResearchProfile(raw); err == nil {
				t.Fatal("forged authority accepted")
			}
			continue
		default:
			var values BasketParams
			if err := json.Unmarshal(doc.Parameters, &values); err != nil {
				t.Fatal(err)
			}
			if kind == "liquidity" {
				values.Liquidity.Availability = 0
			} else {
				values.Risk.MaxDrawdown = 0
			}
			doc.Parameters, _ = json.Marshal(values)
			doc.ConfigID = basketDigest(doc.Parameters)
		}
		raw, _ := json.Marshal(doc)
		if _, err := ParseBasketResearchProfile(raw); err == nil {
			t.Fatalf("forged %s accepted", kind)
		}
	}
}

func TestBasketContractUnsupportedHistoryAndRiskStayBlocked(t *testing.T) {
	for _, kind := range []string{"model", "drawdown", "metadata", "strategy", "ai", "empty", "journal"} {
		ind, stocks, p := contractFixture(t)
		var strategyInput interface{} = ind
		switch kind {
		case "model":
			p.Liquidity = nil
		case "drawdown":
			p.Risk.MaxDrawdown = 0
		case "metadata":
			stocks[0].Metadata = nil
		case "strategy":
			strategyInput = entryOnceCausal{}
		case "ai":
			stocks[0].AI = make([]float64, len(stocks[0].Candles))
		case "empty":
			stocks = nil
		case "journal":
			p.EntryJournal = false
		}
		if _, err := RegisterBasketResearch(strategyInput, stocks, p); err == nil {
			t.Fatalf("missing %s fabricated admission", kind)
		}
	}
}

func TestBasketContractUnspecifiedCapitalIsNotAssumedFunds(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	p.Initial = 0
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError == "" || r.Cash != 0 || r.Dates != 0 {
		t.Fatal("missing research capital invented a funded account")
	}
	r = RejectBasketResearch(p, "explicit test rejection")
	if r.Cash != 0 {
		t.Fatal("preflight invented initial funds")
	}
}

func TestBasketContractCachedSignalIdentityIsBoundAndVerified(t *testing.T) {
	_, stocks, p := contractFixture(t)
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	direct, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	p.Signals = PrecomputeSignals(ind, stocks, p)
	cached, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	if cached.Info().SignalID == "" || cached.Info().ID == direct.Info().ID {
		t.Fatal("cached identity omitted")
	}
	p.ResearchProfile = cached
	p.Signals.ByTk["A"][0].Score = .5
	if r := RunBasket(ind, stocks, p); r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("mutated cached observations executed")
	}
}

func TestBasketContractInvalidCurveConfigurationRejectedBeforeObservation(t *testing.T) {
	for _, v := range []float64{-.1, 1, 2} {
		ind, stocks, p := contractFixture(t)
		p.Risk.MaxDrawdown = v
		r := RunBasket(ind, stocks, p)
		if r.Full.InputError == "" || r.Dates != 0 {
			t.Fatalf("invalid drawdown %v observed", v)
		}
	}
}

func TestBasketContractDrawdownAuditPreservesTriggerAfterRecovery(t *testing.T) {
	r := contractDrawdownRun(t, false, true)
	if !r.RiskExecution.DrawdownHalted || r.RiskExecution.FirstHaltAt.IsZero() || r.RiskExecution.MaximumDrawdownLimit != .05 || r.RiskExecution.ObservedDrawdown != 0 || r.RiskExecution.PeakEquity <= 10000 {
		t.Fatalf("risk lifecycle: %+v", r.RiskExecution)
	}
}
