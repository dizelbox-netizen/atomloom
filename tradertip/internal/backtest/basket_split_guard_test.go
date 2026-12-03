package backtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

func splitGuardArtifact(t *testing.T) ([]byte, string) {
	t.Helper()
	src := []byte(`{"splits":{"columns":["tradedate","secid","before","after"],"data":[["2024-04-08","A",1,100],["2024-07-15","A",5000,1]]}}`)
	u, err := marketmeta.ArchiveURL(marketmeta.ArchiveSplits, 0)
	if err != nil {
		t.Fatal(err)
	}
	digest := func(raw []byte) string {
		h := sha256.Sum256(raw)
		return hex.EncodeToString(h[:])
	}
	raw, err := json.Marshal(map[string]any{
		"schema": marketmeta.ArchiveSchema, "kind": marketmeta.ArchiveSplits,
		"start": 0, "sourceUrl": u, "startedAt": "2026-11-17T12:00:00Z",
		"capturedAt": "2026-11-17T12:00:01Z", "httpStatus": 200, "readIssue": "",
		"sourceSha256": digest(src), "sourceBase64": base64.StdEncoding.EncodeToString(src),
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw, digest(raw)
}

func splitGuardParams(t *testing.T) BasketParams {
	t.Helper()
	artifact, id := splitGuardArtifact(t)
	risk := entryCausalParams()
	data, err := json.Marshal(map[string]any{
		"CorporateActions": map[string]any{"archive": artifact, "archiveSHA256": id},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &risk); err != nil {
		t.Fatal(err)
	}
	return risk
}

func splitGuardStock() BasketStock {
	before := time.Date(2024, 4, 1, 10, 0, 0, 0, msk)
	after := time.Date(2024, 4, 9, 10, 0, 0, 0, msk)
	return BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{
		entryCausalCandle(before, 100, 100),
		entryCausalCandle(before.Add(time.Minute), 100, 100),
		entryCausalCandle(after, 100, 100),
	}}
}

func TestBasketSplitGuardRejectsFlatLookingPriceAcrossReportedEvent(t *testing.T) {
	stocks := []BasketStock{splitGuardStock()}
	result := RunBasket(entryOnceCausal{}, stocks, splitGuardParams(t))
	if result.InputAudit.FailureCodes["corporate_action_reported_within_tape"] != 1 ||
		result.Full.InputError == "" || result.Cash != 10000 ||
		len(result.Trades) != 0 || len(result.Positions) != 0 {
		t.Fatalf("adjusted-looking tape reached simulation across a reported split: %+v cash=%f", result.InputAudit, result.Cash)
	}
}

func TestBasketSplitGuardUsesWholeTapeIncludingGapAndWarmup(t *testing.T) {
	p := splitGuardParams(t)
	s := splitGuardStock()
	s.WarmupBars = 2
	got := ValidateBasketInputs([]BasketStock{s}, p)
	if got.FatalCount != 1 || got.CorporateActions == nil ||
		len(got.CorporateActions.Intersections) != 1 ||
		got.CorporateActions.Intersections[0].ReportedTradeDate != "2024-04-08" ||
		len(got.CorporateActions.AfterTape) != 1 ||
		got.CorporateActions.HistoricalCoverageVerified || got.CorporateActions.PriceScaleVerified || got.EconomicsValidated {
		t.Fatalf("wrong split evidence: %+v", got)
	}
	s.Ticker = "B"
	clean := ValidateBasketInputs([]BasketStock{s}, p)
	if clean.FatalCount != 0 || len(clean.CorporateActions.Intersections) > 0 {
		t.Fatalf("unrelated ticker matched a split: %+v", clean)
	}
}

func TestBasketSplitGuardAcrossMoscowMidnight(t *testing.T) {
	p := splitGuardParams(t)
	s := splitGuardStock()
	beforeEvent := time.Date(2024, 4, 7, 23, 59, 0, 0, msk)
	s.Candles = []moex.Candle{entryCausalCandle(beforeEvent.UTC(), 100, 100)}
	one := ValidateBasketInputs([]BasketStock{s}, p)
	if one.FatalCount != 0 || len(one.CorporateActions.AfterTape) != 2 {
		t.Fatalf("an exclusive midnight end touched the following day: %+v", one)
	}
	s.IntervalMinutes = 2
	two := ValidateBasketInputs([]BasketStock{s}, p)
	if two.FailureCodes["corporate_action_reported_within_tape"] != 1 {
		t.Fatalf("bar spanning a split date escaped: %+v", two)
	}
}

func TestBasketSplitGuardRejectsUnverifiedBytes(t *testing.T) {
	p := splitGuardParams(t)
	p.CorporateActions.ArchiveSHA256 = basketDigest([]byte("other"))
	got := ValidateBasketInputs([]BasketStock{splitGuardStock()}, p)
	if got.FailureCodes["corporate_action_archive_unverified"] != 1 || got.CorporateActions != nil {
		t.Fatalf("mismatched receipt provided authority: %+v", got)
	}
}

func TestBasketSplitGuardArchiveIsBoundToRegisteredProfile(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	archive, _ := splitGuardArtifact(t)
	// Exact bytes, including whitespace, are part of the input identity.
	archive = append(archive, '\n')
	p.CorporateActions = &BasketCorporateActions{Archive: archive, ArchiveSHA256: basketDigest(archive)}
	profile, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ResearchProfile = profile
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" || r.InputAudit.CorporateActions == nil ||
		r.InputAudit.CorporateActions.ArchiveSHA256 != basketDigest(archive) {
		t.Fatalf("bound receipt failed round-trip: %+v", r.InputAudit)
	}
	p.CorporateActions = nil
	r = RunBasket(ind, stocks, p)
	if r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("removing the bound split archive reached execution")
	}
}

func TestBasketSplitGuardPublishedArchive(t *testing.T) {
	if os.Getenv("TRADERTIP_TEST_PUBLISHED_SPLITS") != "1" {
		t.Skip("optional retained public ISS evidence")
	}
	const id = "dbabc7c5d921738d419d2a09856907115c8cf90e12dfd06b0ee51de19d3339ed"
	path := "../../research/historical-data-contract-2026-11-17/official-metadata/splits01/" + id + ".json"
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, trial := range []struct {
		ticker, before, after string
		close, open           float64
	}{
		{"TRNFP", "2024-02-14", "2024-02-21", 1668.5, 1650},
		{"GMKN", "2024-04-01", "2024-04-08", 150.54, 152.5},
		{"VTBR", "2024-07-08", "2024-07-15", 99.65, 100},
		{"PLZL", "2025-03-21", "2025-03-27", 1901.7, 1901.8},
	} {
		t.Run(trial.ticker, func(t *testing.T) {
			from, _ := time.ParseInLocation(time.DateOnly, trial.before, msk)
			to, _ := time.ParseInLocation(time.DateOnly, trial.after, msk)
			s := BasketStock{Ticker: trial.ticker, Lot: 1, IntervalMinutes: 1440, Candles: []moex.Candle{
				entryCausalCandle(from, trial.close, trial.close),
				entryCausalCandle(to, trial.open, trial.open),
			}}
			p := entryCausalParams()
			p.CorporateActions = &BasketCorporateActions{Archive: archive, ArchiveSHA256: id}
			got := RunBasket(entryOnceCausal{}, []BasketStock{s}, p)
			if got.InputAudit.FailureCodes["corporate_action_reported_within_tape"] != 1 ||
				got.InputAudit.CorporateActions == nil || got.InputAudit.CorporateActions.ReportedSplits != 57 ||
				len(got.Positions) != 0 || len(got.Trades) != 0 {
				t.Fatalf("published event not enforced: %+v", got.InputAudit)
			}
		})
	}
}
