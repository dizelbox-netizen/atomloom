package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/release"
	"tradertip/internal/strategy"
)

// Certificates below are cryptographic fixtures on synthetic predictions, not
// financial validation results. Private issuer keys exist only inside tests.
func newSignedAI2Fixture(t *testing.T, path string, maxUnc float64, at time.Time) *AI2 {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := func(s string) string { return release.Hash([]byte("synthetic-release-fixture:" + s)) }
	b := release.Binding{Scope: release.SandboxAI2, CodeSHA256: h("code"), ProfileSHA256: h("profile"), ArtifactSHA256: release.Hash(raw), ModelSHA256: h("model"), DataSHA256: h("data"), StrategySHA256: h("strategy"), EvaluationSHA256: h("evaluation")}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	if at.After(expires) {
		expires = at.Add(time.Hour)
	}
	cert, err := release.Sign(release.Review{Version: release.Version, Binding: b, Status: "VALIDATED_OOS", ResearchID: "synthetic-research", ValidationID: "synthetic-validator", IssuedAt: at.Add(-time.Hour), NotBefore: at.Add(-time.Hour), ExpiresAt: expires}, key)
	if err != nil {
		t.Fatal(err)
	}
	certificatePath := filepath.Join(t.TempDir(), "independent-certificate.json")
	bytes, _ := json.Marshal(cert)
	if err := os.WriteFile(certificatePath, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	a := NewAI2(path, maxUnc)
	if err := a.ConfigureExecutionRelease(pub, b, certificatePath); err != nil {
		t.Fatal(err)
	}
	return a
}

func signedAI2RecordsFixture(t *testing.T, records map[string]AI2Rec, at time.Time) *AI2 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "predictions.json")
	raw, err := json.Marshal(ai2File{GeneratedAt: at.Format(time.RFC3339Nano), Timeframe: "15min", Horizon: 10, Tickers: records})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return newSignedAI2Fixture(t, path, 0, at)
}

func releaseAuthorityRecord(now time.Time) AI2Rec {
	return AI2Rec{SchemaVersion: "causal-v2", ValidationStatus: "complete", ExecutionApproval: "approved", AsOf: now.Add(-time.Minute), ValidUntil: now.Add(20 * time.Minute), Confidence: .9, Direction: 1, ExpectedReturn: .01, MetaPass: true}
}

func ai2PriceFixture(r AI2Rec, at time.Time, change float64) AI2Rec {
	const horizon = 15 * time.Minute
	r.AsOf = at.Truncate(horizon)
	r.SourceBar = r.AsOf.Add(-horizon)
	r.SourceClose, r.ExpectedHorizonMinutes = 100, 15
	price := 100 + 100*change
	r.Forecast = []AI2Point{{Time: r.AsOf.Add(horizon), Price: price, Lo: price - 1, Hi: price + 1}}
	r.ForecastQuality = ai2ForecastQualityFixture(1)
	return r
}

func TestReleaseAuthorityProducerApprovalIsNotPermission(t *testing.T) {
	now := time.Now()
	r := releaseAuthorityRecord(now)
	if r.entryEligible(now) {
		t.Fatal("producer's execution_approval authorized an entry without independent release")
	}
	path := filepath.Join(t.TempDir(), "predictions.json")
	raw, _ := json.Marshal(ai2File{Tickers: map[string]AI2Rec{"A": r}})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a := NewAI2(path, 0)
	if ai2StrategySignal(a)("A").Fired || ai2ProgSignal(a)("A").Fired {
		t.Fatal("producer bypassed independent release through a strategy provider")
	}
	if got := a.RecommendationByTicker("A"); got == nil || got.Direction != 1 || got.ExecutionReleaseID != "" || got.ExecutionReleaseReason != "independent_release_required" {
		t.Fatal("diagnostic forecast lost or producer forged runtime authority", got)
	}
}

func TestReleaseAuthoritySignedFixtureKeepsStrategyRules(t *testing.T) {
	now := time.Date(2026, 11, 27, 16, 1, 0, 0, mskZone)
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": ai2PriceFixture(releaseAuthorityRecord(now), now, .01)}, now)
	r := a.RecommendationByTickerAt("A", now)
	m, p := ai2ResultsAt(a, "A", now, nil)
	if r == nil || !r.entryEligible(now) || r.ExecutionReleaseID == "" || !m.Fired || !p.Fired {
		t.Fatal("verified sandbox fixture did not preserve existing signal rules", r)
	}
	if err := a.ConfigureExecutionRelease(a.release.key, a.release.binding, a.release.certificate); err == nil {
		t.Fatal("runtime trust was reconfigured without controlled release")
	}
}

func TestReleaseAuthorityArtifactAndCertificateReplacementRevoke(t *testing.T) {
	for _, change := range []string{"invalid JSON", "empty JSON", "changed same mtime", "certificate removed", "certificate edited", "duplicate keys"} {
		t.Run(change, func(t *testing.T) {
			now := time.Now()
			a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": releaseAuthorityRecord(now)}, now)
			if !a.RecommendationByTicker("A").entryEligible(now) {
				t.Fatal("invalid positive control")
			}
			st, _ := os.Stat(a.path)
			var err error
			switch change {
			case "invalid JSON":
				err = os.WriteFile(a.path, []byte("{"), 0600)
			case "empty JSON":
				err = os.WriteFile(a.path, []byte("{}"), 0600)
			case "changed same mtime":
				raw, _ := os.ReadFile(a.path)
				err = os.WriteFile(a.path, append(raw, '\n'), 0600)
				if err == nil {
					err = os.Chtimes(a.path, st.ModTime(), st.ModTime())
				}
			case "certificate removed":
				err = os.Remove(a.release.certificate)
			case "certificate edited":
				err = os.WriteFile(a.release.certificate, []byte(`{"signature":"approved"}`), 0600)
			case "duplicate keys":
				err = os.WriteFile(a.path, []byte(`{"tickers":{},"tickers":{}}`), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			r := a.RecommendationByTicker("A")
			if r != nil && r.entryEligible(now) || ai2StrategySignal(a)("A").Fired || ai2ProgSignal(a)("A").Fired {
				t.Fatal("cache fallback/mtime retained authority after artifact failure", r)
			}
		})
	}
}

func TestReleaseAuthorityReturnedRecordCannotBeMutatedIntoAnotherSignal(t *testing.T) {
	now := time.Now()
	r := releaseAuthorityRecord(now)
	r.Forecast, r.Models = []AI2Point{{Time: now.Add(time.Minute), Price: 100}}, map[string]float64{"m": .1}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": r}, now)
	copy := a.RecommendationByTicker("A")
	copy.Direction = -1
	if copy.entryEligible(now) {
		t.Fatal("verified record mutated into an unrelated signal")
	}
	copy.Forecast[0].Price, copy.Models["m"] = 999, 999
	fresh := a.RecommendationByTicker("A")
	if fresh.Forecast[0].Price != 100 || fresh.Models["m"] != .1 || fresh.Direction != 1 {
		t.Fatal("caller changed diagnostic cache or verified artifact")
	}
}

func TestReleaseAuthorityUnsignedForecastCannotCreateBufferTask(t *testing.T) {
	now := time.Now()
	r := releaseAuthorityRecord(now)
	r.Forecast = []AI2Point{{Time: now.Add(time.Minute), Price: 100}, {Time: now.Add(2 * time.Minute), Price: 99}, {Time: now.Add(3 * time.Minute), Price: 101}, {Time: now.Add(4 * time.Minute), Price: 102}}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": r}, now)
	unsigned := NewAI2(a.path, 0)
	b := newForecastBuffer()
	b.refreshAI2(unsigned, "A", 100, now)
	if len(b.tasks) != 0 || ai2StrategySignal(unsigned)("A").Signal == strategy.Buy {
		t.Fatal("unsigned producer created a delayed entry")
	}
}

func TestReleaseAuthorityMarketAPIDistinguishesResearchFromExecution(t *testing.T) {
	now := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": releaseAuthorityRecord(now)}, now)
	d := &dashboard{br: validSnapshotBroker(), ai2: NewAI2(a.path, 0), quotes: []Quote{clientFreshnessQuote(now)}}
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	var out marketResp
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Prep) != 1 || !out.Prep[0].AI2On || out.Prep[0].AI2ExecutionEligible || out.Prep[0].AI2ReleaseID != "" || out.Prep[0].AI2ReleaseReason != "independent_release_required" {
		t.Fatal("market API hid research forecast or reported an execution permission", w.Body.String())
	}
	d.ai2 = a
	w = httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Prep[0].AI2CandidateEligible || out.Prep[0].AI2ExecutionEligible {
		t.Fatal("artifact certificate was promoted to complete execution approval", w.Body.String())
	}
}

func TestReleaseAuthorityMarketPreservesSellUnderNoBuy(t *testing.T) {
	now := time.Date(2026, 11, 27, 16, 1, 0, 0, mskZone)
	r := ai2PriceFixture(releaseAuthorityRecord(now), now, -.006)
	r.Direction, r.ExpectedReturn, r.NoBuy = -1, -.006, true
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": r}, now)
	m, p := ai2ResultsAt(a, "A", now, nil)
	if m.Signal != strategy.Sell || p.Signal != strategy.Sell {
		t.Fatal("invalid signed SELL fixture", m, p)
	}
	d := &dashboard{ai2: a}
	out := marketResp{Prep: []prepResp{{Ticker: "A"}}}
	d.addMarketAI2(&out, []Quote{{Ticker: "A"}}, now)
	if out.Prep[0].AI2Action != "SELL" || out.Prep[0].AI2ProgAction != "SELL" {
		t.Fatalf("market misrepresented a sell as blocked by the no-buy rule: %+v", out.Prep[0])
	}
}

func TestReleaseAuthorityBufferRechecksRevocationBeforeOffer(t *testing.T) {
	now := time.Now()
	r := releaseAuthorityRecord(now)
	r.Forecast = []AI2Point{{Time: now.Add(time.Minute), Price: 100}, {Time: now.Add(2 * time.Minute), Price: 99}, {Time: now.Add(3 * time.Minute), Price: 101}, {Time: now.Add(4 * time.Minute), Price: 102}}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": r}, now)
	b := newForecastBuffer()
	b.refreshAI2(a, "A", 100, now)
	task := b.tasks["A"]
	if task == nil {
		t.Fatal("signed positive control did not create a plan")
	}
	if _, _, _, ok := b.offerEntry("A", task.EntryAt); !ok {
		t.Fatal("signed current plan could not be offered")
	}
	if err := os.Remove(a.release.certificate); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := b.offerEntry("A", task.EntryAt); ok {
		t.Fatal("buffer reused a revoked release without a refresh cycle")
	}
}
