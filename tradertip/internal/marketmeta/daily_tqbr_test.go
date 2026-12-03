package marketmeta

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func dailyTQBRFixture(t *testing.T, rows [][]any, modified time.Time) []byte {
	t.Helper()
	columns := []string{"tradedate", "trading_mode_name", "currency", "secid", "isin", "lot_size", "tick_size", "systime"}
	data := map[string]any{"dra_trade_params": map[string]any{"columns": columns, "data": rows}}
	var buf bytes.Buffer
	arch := zip.NewWriter(&buf)
	f, err := arch.Create("stock_dra_trade_params_2024-02-05.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(f).Encode(data); err != nil {
		t.Fatal(err)
	}
	if err := arch.Close(); err != nil {
		t.Fatal(err)
	}
	captured := modified.Add(time.Hour)
	doc := artifact{Schema: Schema, Kind: DailyTQBRKind, CalendarDate: "2024-02-05",
		LastModified: modified.UTC().Format(http.TimeFormat), StartedAt: captured.Add(-time.Second), CapturedAt: captured,
		SourceSHA256: digest(buf.Bytes()), SourceBase64: base64.StdEncoding.EncodeToString(buf.Bytes())}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDailyTQBRVolumeUsesDatedOfficialBoardAndClock(t *testing.T) {
	published := time.Date(2024, 2, 5, 0, 23, 0, 0, dailyTQBRZone)
	board := []any{"2024-02-05", dailyTQBRMode, "RUB", "AAA", "RU000A000AAA", 10, 0.05, "2024-02-05 00:20:00"}
	otherMarket := []any{"2024-02-05", "Неполные лоты", "RUB", "AAA", "RU000A000AAA", 1, 0.05, "2024-02-05 00:20:00"}
	s, err := Parse(dailyTQBRFixture(t, [][]any{board, otherMarket}, published))
	if err != nil {
		t.Fatal(err)
	}
	begin := published.Add(time.Hour)
	info, issue := s.Coverage("AAA", begin, begin.Add(5*time.Minute))
	if issue != "" || info.Kind != DailyTQBRKind || info.Lot != 10 || info.Tick != "0.05" || info.LiveAuthorized {
		t.Fatalf("wrong lot or scope: %+v (%s)", info, issue)
	}
	bar := moex.Candle{Begin: begin, Open: 100, High: 105, Low: 99, Close: 102, Volume: 7, VolumeUnit: moex.VolumeLots}
	bars, audit, err := NormalizeVolumes("AAA", 5, []moex.Candle{bar}, []*Snapshot{s})
	if err != nil || len(bars) != 1 || bars[0].Volume != 70 || audit.Segments[0].MetadataSourceSHA256 != info.SourceSHA256 {
		t.Fatalf("daily metadata not bound to converted volume: %+v %+v %v", bars, audit, err)
	}
	if _, why := s.Coverage("AAA", published.Add(-time.Second), published.Add(time.Minute)); why != "metadata_not_known_at_bar" {
		t.Fatal("lot became available before source publication", why)
	}
	if _, why := s.Coverage("AAA", begin, begin.AddDate(0, 0, 1)); why != "metadata_period_uncovered" {
		t.Fatal("daily metadata crossed the day boundary", why)
	}
	if _, why := s.Coverage("OTHER", begin, begin.Add(time.Minute)); why != "metadata_ticker_mismatch" {
		t.Fatal("daily metadata supplied a missing instrument", why)
	}
	for label, invalid := range map[string][][]any{
		"duplicate":  {board, board},
		"wrong day":  {{"2024-02-06", dailyTQBRMode, "RUB", "AAA", "RU000A000AAA", 10, 0.05, "2024-02-05 00:20:00"}},
		"future row": {{"2024-02-05", dailyTQBRMode, "RUB", "AAA", "RU000A000AAA", 10, 0.05, "2024-02-05 01:00:00"}},
	} {
		t.Run(label, func(t *testing.T) {
			if got, err := Parse(dailyTQBRFixture(t, invalid, published)); got != nil || err == nil || !strings.Contains(err.Error(), "MOEX daily") {
				t.Fatal("invalid source became a usable lot table", got, err)
			}
		})
	}
}

func TestDailyTQBRPublishedAheadOfMondayAppliesOnlyOnMonday(t *testing.T) {
	day := time.Date(2024, 2, 5, 0, 0, 0, 0, dailyTQBRZone)
	published := day.AddDate(0, 0, -2).Add(21 * time.Minute)
	row := []any{"2024-02-05", dailyTQBRMode, "RUB", "AAA", "RU000A000AAA", 10, 0.05, "2024-02-03 00:20:00"}
	snapshot, err := Parse(dailyTQBRFixture(t, [][]any{row}, published))
	if err != nil {
		t.Fatal(err)
	}
	if info := snapshot.Info(); !info.KnownAt.Equal(published) || !info.EffectiveFrom.Equal(day) ||
		!info.EffectiveUntil.Equal(day.AddDate(0, 0, 1)) {
		t.Fatalf("publication and validity clocks differ: %+v", info)
	}
	for _, offset := range []time.Duration{-time.Hour, 10 * time.Hour, 24 * time.Hour} {
		from := day.Add(offset)
		info, issue := snapshot.Coverage("AAA", from, from.Add(5*time.Minute))
		if offset == 10*time.Hour {
			if issue != "" || info.Lot != 10 || info.Tick != "0.05" {
				t.Fatalf("Monday candle lost its metadata: %+v (%s)", info, issue)
			}
		} else if issue != "metadata_period_uncovered" {
			t.Fatalf("metadata used outside Monday at %v: %s", from, issue)
		}
	}
}
