package marketmeta

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

const splitReviewSource = `{"splits":{"columns":["after","tradedate","secid","before"],"data":[[10,"2020-01-02","A",1],[1,"2020-02-03","A",5]]}}`
const listingReviewSource = `{"securities":{"columns":["decimals","SECID","history_till","BOARDID","history_from"],"data":[[2,"A","2020-03-04","TQBR","2010-01-01"]]}}`

func reviewFixture(t *testing.T, kind, source string) *Archive {
	t.Helper()
	a, err := newArchive(kind, 0, 200, []byte(source), fixtureTime, fixtureTime.Add(time.Second), "")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestArchiveReviewReportedFieldsAndReceiptAvailability(t *testing.T) {
	a := reviewFixture(t, ArchiveSplits, splitReviewSource)
	before := a.Artifact()
	r, err := a.ReviewAt(a.Info().CapturedAt)
	if err != nil || r.Schema != ArchiveReviewSchema || r.ArchiveID != a.Info().ID || r.SourceSHA256 != a.Info().SourceSHA256 ||
		!r.AvailableAt.Equal(a.Info().CapturedAt) || !r.AsOf.Equal(a.Info().CapturedAt) || len(r.Splits) != 2 || len(r.Listings) != 0 ||
		r.Splits[0] != (SplitFields{Ticker: "A", ReportedTradeDate: "2020-01-02", Before: 1, After: 10}) || r.Splits[1].Before != 5 || r.Splits[1].After != 1 {
		t.Fatal("reported observations changed", r, err)
	}
	if r.HistoricalAvailabilityVerified || r.HistoricalUniverseComplete || r.AdjustmentAuthorized || r.ExecutionAuthorized || r.LiveAuthorized ||
		!strings.Contains(strings.Join(r.Limitations, ","), "before_after_direction_not_verified") {
		t.Fatal("raw fields gained authority", r)
	}
	r.Splits[0].Ticker = "changed"
	r.Limitations[0] = "changed"
	again, err := a.ReviewAt(a.Info().CapturedAt.In(time.FixedZone("same instant", 3*3600)))
	if err != nil || again.Splits[0].Ticker != "A" || again.Limitations[0] == "changed" || !bytes.Equal(before, a.Artifact()) {
		t.Fatal("review mutated archive", err)
	}
}

func TestArchiveReviewRejectsHistoricalBackdatingAndInvalidClocksWithoutRecords(t *testing.T) {
	a := reviewFixture(t, ArchiveSplits, splitReviewSource)
	for _, instant := range []time.Time{fixtureTime, a.Info().CapturedAt.Add(-time.Nanosecond), time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)} {
		r, err := a.ReviewAt(instant)
		var typed *ArchiveReviewError
		if r != nil || !errors.As(err, &typed) || typed.Code != "archive_review_not_yet_available" || typed.Row != -1 {
			t.Fatal("future response leaked historical fields", r, err)
		}
	}
	for _, instant := range []time.Time{{}, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if r, err := a.ReviewAt(instant); r != nil || err == nil {
			t.Fatal("invalid clock admitted")
		}
	}
	if r, err := (*Archive)(nil).ReviewAt(fixtureTime); r != nil || err == nil {
		t.Fatal("nil observation admitted")
	}
}

func TestArchiveReviewListingDatesAndPrecisionAreNotGridOrContinuousUniverse(t *testing.T) {
	a := reviewFixture(t, ArchiveListing, listingReviewSource)
	r, err := a.ReviewAt(a.Info().CapturedAt)
	if err != nil || len(r.Listings) != 1 || len(r.Splits) != 0 || r.Listings[0] != (ListingFields{Ticker: "A", Board: "TQBR", FirstTradeDate: "2010-01-01", LastTradeDate: "2020-03-04", DisplayDecimalPlaces: 2}) {
		t.Fatal("listing field meaning lost", r, err)
	}
	if r.HistoricalUniverseComplete || r.HistoricalAvailabilityVerified || r.AdjustmentAuthorized || r.ExecutionAuthorized || r.LiveAuthorized ||
		!strings.Contains(strings.Join(r.Limitations, ","), "display_precision_is_not_price_tick") || !strings.Contains(strings.Join(r.Limitations, ","), "first_last_trade_dates_do_not_attest_continuous_membership") {
		t.Fatal("listing fields certified a grid/universe")
	}
}

func TestArchiveReviewPreservesHyphenatedHistoricalSecurityCodes(t *testing.T) {
	for _, kind := range []string{ArchiveSplits, ArchiveListing} {
		source := splitReviewSource
		if kind == ArchiveListing {
			source = listingReviewSource
		}
		for _, ticker := range []string{"NVDA-RM", "GE-RM", "BRK_B"} {
			a := reviewFixture(t, kind, strings.ReplaceAll(source, `"A"`, `"`+ticker+`"`))
			r, err := a.ReviewAt(a.Info().CapturedAt)
			if err != nil {
				t.Fatal("valid historical code rejected", kind, ticker, err)
			}
			if kind == ArchiveSplits && r.Splits[0].Ticker != ticker || kind == ArchiveListing && r.Listings[0].Ticker != ticker {
				t.Fatal("historical identifier normalized or truncated")
			}
		}
		for _, ticker := range []string{"", "../A", "A/B", "A B", "A:RM", strings.Repeat("A", 33)} {
			a := reviewFixture(t, kind, strings.ReplaceAll(source, `"A"`, `"`+ticker+`"`))
			if r, err := a.ReviewAt(a.Info().CapturedAt); r != nil || err == nil {
				t.Fatal("invalid identifier admitted", ticker)
			}
		}
	}
}

func TestArchiveReviewSplitFailuresDoNotReturnPartialRows(t *testing.T) {
	cases := []struct {
		name, source, want string
		row                int
	}{
		{"missing", `{"splits":{"columns":["secid"],"data":[]}}`, "archive_review_column_missing", -1},
		{"ambiguous", `{"splits":{"columns":["secid","SECID","tradedate","before","after"],"data":[]}}`, "archive_review_column_ambiguous", -1},
		{"unicode", `{"splits":{"columns":["secıd","tradedate","before","after"],"data":[]}}`, "archive_review_column_invalid", -1},
		{"ticker", `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["private-token!","2020-01-01",1,2]]}}`, "archive_review_ticker_invalid", 0},
		{"date", `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-02-30",1,2]]}}`, "archive_review_split_date_invalid", 0},
		{"date-only", `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-01-01T00:00:00Z",1,2]]}}`, "archive_review_split_date_invalid", 0},
		{"duplicate", `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-01-01",1,2],["A","2020-01-01",2,3]]}}`, "archive_review_split_duplicate", 1},
		{"atomic", `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-01-01",1,2],["B","2020-01-02",0,2]]}}`, "archive_review_split_counts_invalid", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := reviewFixture(t, ArchiveSplits, c.source)
			if !a.Info().StructureOK {
				t.Fatal("fixture is not a structurally valid raw table")
			}
			r, err := a.ReviewAt(a.Info().CapturedAt)
			var typed *ArchiveReviewError
			if r != nil || !errors.As(err, &typed) || typed.Code != c.want || typed.Row != c.row || strings.Contains(err.Error(), "private-token") {
				t.Fatal("bad field admitted or partial data/error content leaked", r, err)
			}
		})
	}
}

func TestArchiveReviewSplitCountsRejectInexactOrAmbiguousRepresentations(t *testing.T) {
	for _, value := range []string{"0", "-1", "1.5", "true", "null", " null ", `"1"`, "1e2", "9223372036854775808"} {
		source := `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-01-01",` + value + `,2]]}}`
		a := reviewFixture(t, ArchiveSplits, source)
		if r, err := a.ReviewAt(a.Info().CapturedAt); r != nil || err == nil {
			t.Fatal("invalid count admitted", value)
		}
	}
	// These are uninterpreted integer source fields, never float64 volume inputs.
	a := reviewFixture(t, ArchiveSplits, `{"splits":{"columns":["secid","tradedate","before","after"],"data":[["A","2020-01-01",9007199254740993,2]]}}`)
	r, err := a.ReviewAt(a.Info().CapturedAt)
	if err != nil || r.Splits[0].Before != 9007199254740993 {
		t.Fatal("integer field rounded", err)
	}
}

func TestArchiveReviewListingFailuresAreAtomic(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{strings.Replace(listingReviewSource, `"TQBR"`, `"OTHER"`, 1), "archive_review_listing_board_invalid"},
		{strings.Replace(listingReviewSource, `"2010-01-01"`, `"2021-01-01"`, 1), "archive_review_listing_dates_invalid"},
		{strings.Replace(listingReviewSource, `"2020-03-04"`, `null`, 1), "archive_review_listing_dates_invalid"},
		{strings.Replace(listingReviewSource, `[[2,`, `[[-1,`, 1), "archive_review_listing_precision_invalid"},
		{strings.Replace(listingReviewSource, `[[2,`, `[[null,`, 1), "archive_review_listing_precision_invalid"},
		{`{"securities":{"columns":["SECID","BOARDID","history_from","history_till","decimals"],"data":[["A","TQBR","2010-01-01","2020-01-01",0],["A","TQBR","2010-01-01","2020-01-01",1]]}}`, "archive_review_listing_duplicate"},
	} {
		a := reviewFixture(t, ArchiveListing, c.source)
		r, err := a.ReviewAt(a.Info().CapturedAt)
		var typed *ArchiveReviewError
		if r != nil || !errors.As(err, &typed) || typed.Code != c.want {
			t.Fatal("listing failed open", r, err)
		}
	}
}

func TestArchiveReviewEmptyTablesAndRejectedResponsesNeverCertifyAbsence(t *testing.T) {
	a := reviewFixture(t, ArchiveSplits, `{"splits":{"columns":["secid","tradedate","before","after"],"data":[]}}`)
	r, err := a.ReviewAt(a.Info().CapturedAt)
	if err != nil || len(r.Splits) != 0 || r.HistoricalUniverseComplete || r.HistoricalAvailabilityVerified || r.AdjustmentAuthorized {
		t.Fatal("empty response attested no historical events", err)
	}
	for _, status := range []int{200, 503} {
		bad, err := newArchive(ArchiveSplits, 0, status, []byte(`{}`), fixtureTime, fixtureTime, "")
		if err != nil {
			t.Fatal(err)
		}
		if r, err := bad.ReviewAt(fixtureTime); r != nil || err == nil {
			t.Fatal("rejected response produced fields")
		}
	}
}
