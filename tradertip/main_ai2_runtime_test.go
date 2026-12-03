package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tradertip/internal/release"
	"tradertip/internal/strategy"
)

func ai2RuntimeDecisionFixture(t *testing.T, kind string) ([]byte, []byte, []byte, decisionArguments, string) {
	t.Helper()
	at := time.Now().UTC().Truncate(time.Second)
	r := releaseAuthorityRecord(at)
	r.PathUncertainty = .03
	switch kind {
	case "sell":
		r.Direction = -1
		r.ExpectedReturn = -.01
	case "no-buy":
		r.NoBuy = true
	case "wide-cone":
		r.PathUncertainty = .15
	case "small-return":
		r.ExpectedReturn = .001
	case "future":
		r.AsOf = at.Add(time.Minute)
	case "expired":
		r.ValidUntil = at
	case "meta-refused":
		r.MetaPass = false
	}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": r}, at)
	a.maxUnc = .1
	if kind == "unsigned" {
		a = NewAI2(a.path, .1)
	}
	if kind == "future-publication" || kind == "missing-publication" {
		raw, err := os.ReadFile(a.path)
		if err != nil {
			t.Fatal(err)
		}
		var file ai2File
		if err := json.Unmarshal(raw, &file); err != nil {
			t.Fatal(err)
		}
		file.GeneratedAt = at.Add(time.Hour).Format(time.RFC3339)
		if kind == "missing-publication" {
			file.GeneratedAt = ""
		}
		raw, err = json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(a.path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		a = newSignedAI2Fixture(t, a.path, .1, at)
	}
	_ = a.RecommendationByTickerAt("SBER", at)
	if kind == "artifact-missing" {
		if e := os.Remove(a.path); e != nil {
			t.Fatal(e)
		}
	}
	if kind == "artifact-changed" {
		raw, e := os.ReadFile(a.path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(a.path, append(raw, '\n'), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if kind == "malformed" {
		if e := os.WriteFile(a.path, []byte("{"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if kind == "duplicate" {
		if e := os.WriteFile(a.path, []byte(`{"tickers":{},"tickers":{}}`), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if kind == "revoked" {
		if e := os.Remove(a.release.certificate); e != nil {
			t.Fatal(e)
		}
	}
	var trace ai2ProviderTrace
	m, p := ai2ResultsAt(a, "SBER", at, &trace)
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	args := decisionTestArguments()
	args.At = at
	e.cfg = args.Config
	e.SetAI2Store(a)
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	args.Quotes[0].StratsMap = map[string]float64{strategy.AI2StrategyName: m.Score, strategy.AI2ProgName: p.Score}
	args.Quotes[0].StratsFired = map[string]bool{strategy.AI2StrategyName: m.Fired, strategy.AI2ProgName: p.Fired}
	args.Quotes[0].Strats = make([]float64, strategy.NStrategies)
	args.Quotes[0].Strats[13], args.Quotes[0].Strats[14] = m.Score, p.Score
	args.Instruments["SBER"] = decisionInstrument{Lot: 10, Tick: .01, KnownAt: at.Add(-time.Hour), Source: "synthetic-test-only"}
	code := os.Getenv("TRADERTIP_AI2_RUNTIME_CODE_ID")
	if code == "" {
		code = decisionTestCode
	}
	_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	return source.Artifact(), tr, d, args, code
}
func TestAI2RuntimeActualProviderDecisionChain(t *testing.T) {
	for _, kind := range []string{"buy", "sell", "no-buy", "wide-cone", "small-return", "future", "expired", "meta-refused", "unsigned", "revoked", "artifact-missing", "artifact-changed", "malformed", "duplicate", "future-publication", "missing-publication"} {
		t.Run(kind, func(t *testing.T) {
			profile, trace, decision, _, code := ai2RuntimeDecisionFixture(t, kind)
			var result ai2RuntimeBinding
			for repeat := 0; repeat < 2; repeat++ {
				var err error
				result, err = verifyAI2RuntimeBinding(profile, trace, decision, code)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !result.ReadOnly || !result.ComponentOnly || result.FullProfileReady || result.IndependentlyAttested || result.ValidatedOOS || result.ExecutionAuthorized || result.LiveApproved {
				t.Fatal(result)
			}
			if folder := os.Getenv("TRADERTIP_AI2_RUNTIME_EXPORT"); folder != "" {
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				answer, _ := json.Marshal(result)
				for suffix, raw := range map[string][]byte{"profile.json": profile, "trace.json": trace, "decision.json": decision, "result.json": answer} {
					if err := os.WriteFile(filepath.Join(folder, kind+"-"+suffix), raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}
func TestAI2RuntimeBindingRejectsConsistentForeignProvider(t *testing.T) {
	p, tr, _, args, code := ai2RuntimeDecisionFixture(t, "buy")
	args.Quotes[0].StratsMap[strategy.AI2StrategyName] = .1
	args.Quotes[0].Strats[13] = .1
	_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(envelope)
	if _, err := replayDecisionEnvelope(raw, code); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyAI2RuntimeBinding(p, tr, raw, code); err == nil {
		t.Fatal("foreign result accepted")
	}
}
func TestAI2RuntimeBindingRejectsTraceAndCodeSubstitution(t *testing.T) {
	p, raw, d, _, code := ai2RuntimeDecisionFixture(t, "buy")
	for _, kind := range []string{"time", "state", "score", "fired", "ticker", "code"} {
		t.Run(kind, func(t *testing.T) {
			var trace ai2ProviderTrace
			if err := json.Unmarshal(raw, &trace); err != nil {
				t.Fatal(err)
			}
			expected := code
			switch kind {
			case "time":
				trace.At = trace.At.Add(time.Second)
			case "state":
				trace.State = strings.Replace(trace.State, `"maxUncertainty":0.1`, `"maxUncertainty":0.2`, 1)
			case "score":
				trace.Forecast.Score = .1
			case "fired":
				trace.Module.Fired = false
			case "ticker":
				trace.Ticker = "GAZP"
			case "code":
				expected = strings.Repeat("c", 64)
			}
			changed, _ := json.Marshal(trace)
			if _, err := verifyAI2RuntimeBinding(p, changed, d, expected); err == nil {
				t.Fatal("substitution accepted")
			}
		})
	}
}
func TestAI2RuntimeSnapshotBusyAndExactClock(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	a.mu.Lock()
	_, err := a.tryRuntimeSnapshot()
	a.mu.Unlock()
	if err != errAI2SnapshotBusy {
		t.Fatal(err)
	}
	if !a.RecommendationByTickerAt("SBER", at).entryEligible(at) {
		t.Fatal("exact clock control")
	}
	if a.RecommendationByTickerAt("SBER", at.Add(2*time.Hour)).entryEligible(at.Add(2 * time.Hour)) {
		t.Fatal("expired clock retained grant")
	}
}
func TestAI2RuntimeCLIRejectsTradingFlags(t *testing.T) {
	for _, args := range [][]string{{}, {"--trade"}, {"--live"}} {
		var out, stderr bytes.Buffer
		if err := runAI2RuntimeCheck(args, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid CLI accepted")
		}
	}
}

func TestAI2RuntimeHistoricalObservationUsesItsClockForCertificate(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	original := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	binding := original.release.binding
	cert, err := release.Sign(release.Review{Version: release.Version, Binding: binding, Status: "VALIDATED_OOS", ResearchID: "synthetic-clock-research", ValidationID: "synthetic-clock-validator", IssuedAt: at.Add(-time.Hour), NotBefore: at.Add(-time.Hour), ExpiresAt: at.Add(time.Hour)}, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "historical-certificate.json")
	raw, _ := json.Marshal(cert)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a := NewAI2(original.path, .1)
	if err := a.ConfigureExecutionRelease(pub, binding, path); err != nil {
		t.Fatal(err)
	}
	if !a.RecommendationByTickerAt("SBER", at).entryEligible(at) {
		t.Fatal("historical certificate was checked against wall clock")
	}
	if a.RecommendationByTicker("SBER").hasExecutionRelease(time.Now()) {
		t.Fatal("expired certificate valid at wall clock")
	}
}
