package marketmeta

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

const DailyTQBRKind = "MOEX_DAILY_TQBR_PARAMETERS"

const dailyTQBRArchiveRoot = "https://iss.moex.com/iss/downloads/statistics/engines/stock/dra_trade_params/"
const dailyTQBRMode = "Режим торгов «Режим основных торгов T+»"
const maxDailyTQBRJSON = 8 << 20

var dailyTQBRZone = time.FixedZone("MSK", 3*60*60)
var dailyTQBRTicker = regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)

type dailyLot struct {
	lot  int
	tick string
}

func dailyTQBRURL(date string) string {
	return dailyTQBRArchiveRoot + "stock_dra_trade_params_" + date + ".json.zip"
}

// FetchDailyTQBR retains the exact daily file and its origin's modification
// clock. The date in the request must match the contents.
func FetchDailyTQBR(ctx context.Context, client HTTPDoer, date string) (*Snapshot, error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return nil, fmt.Errorf("invalid MOEX daily metadata date")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dailyTQBRURL(date), nil)
	if err != nil {
		return nil, err
	}
	started := time.Now().UTC()
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MOEX trading parameters unavailable: %w", err)
	}
	if response == nil || response.Body == nil {
		return nil, fmt.Errorf("MOEX trading parameters response unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MOEX trading parameters HTTP status %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, MaxSourceBytes+1))
	captured := time.Now().UTC()
	if err != nil || len(raw) == 0 || len(raw) > MaxSourceBytes {
		return nil, fmt.Errorf("MOEX trading parameters archive size or read invalid")
	}
	modified := response.Header.Values("Last-Modified")
	if len(modified) != 1 {
		return nil, fmt.Errorf("MOEX trading parameters publication clock unavailable")
	}
	doc := artifact{Schema: Schema, Kind: DailyTQBRKind, CalendarDate: date, LastModified: modified[0],
		StartedAt: started, CapturedAt: captured, SourceSHA256: digest(raw), SourceBase64: base64.StdEncoding.EncodeToString(raw)}
	artifactBytes, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return Parse(artifactBytes)
}

func parseDailyTQBR(raw, source []byte, doc artifact) (*Snapshot, error) {
	day, dayErr := time.ParseInLocation(time.DateOnly, doc.CalendarDate, dailyTQBRZone)
	modified, modifiedErr := http.ParseTime(doc.LastModified)
	until := day.AddDate(0, 0, 1)
	// MOEX can publish the next trading date before a weekend or holiday.
	// The named archive and row dates determine when its parameters apply.
	if doc.Ticker != "" || dayErr != nil || modifiedErr != nil || modified.After(doc.CapturedAt) ||
		doc.CapturedAt.Sub(doc.StartedAt) > time.Minute || !modified.Before(until) {
		return nil, fmt.Errorf("invalid MOEX daily parameters date or publication clock")
	}
	archive, err := zip.NewReader(bytes.NewReader(source), int64(len(source)))
	if err != nil || len(archive.File) != 1 {
		return nil, fmt.Errorf("invalid MOEX daily parameters archive")
	}
	file := archive.File[0]
	if file.Name != "stock_dra_trade_params_"+doc.CalendarDate+".json" ||
		!file.Mode().IsRegular() || file.UncompressedSize64 == 0 || file.UncompressedSize64 > maxDailyTQBRJSON {
		return nil, fmt.Errorf("MOEX daily parameters member differs from requested date or budget")
	}
	body, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("MOEX daily parameters member unavailable")
	}
	defer body.Close()
	unpacked, err := io.ReadAll(io.LimitReader(body, maxDailyTQBRJSON+1))
	if err != nil || uint64(len(unpacked)) != file.UncompressedSize64 {
		return nil, fmt.Errorf("MOEX daily parameters member incomplete")
	}
	table, issue := parseObservedTable(unpacked, "dra_trade_params", 20_000)
	if issue != "" {
		return nil, fmt.Errorf("MOEX daily parameters: %s", issue)
	}
	rows, err := dailyTQBRRows(table, doc.CalendarDate, modified)
	if err != nil {
		return nil, err
	}
	info := Info{ID: digest(raw), Kind: DailyTQBRKind, Board: "TQBR", CapturedAt: doc.CapturedAt,
		KnownAt: modified, EffectiveFrom: day, EffectiveUntil: until,
		SourceSHA256: doc.SourceSHA256, SourceBytes: len(source), SourceURL: dailyTQBRURL(doc.CalendarDate)}
	return &Snapshot{artifact: string(raw), info: info, daily: rows}, nil
}

func dailyTQBRRows(table archiveSourceTable, date string, modified time.Time) (map[string]dailyLot, error) {
	indices := make(map[string]int, len(table.Columns))
	for i, name := range table.Columns {
		indices[name] = i
	}
	for _, name := range []string{"tradedate", "trading_mode_name", "currency", "secid", "isin", "lot_size", "tick_size", "systime"} {
		if _, ok := indices[name]; !ok {
			return nil, fmt.Errorf("MOEX daily parameters column %s missing", name)
		}
	}
	rows := make(map[string]dailyLot)
	for _, row := range table.Data {
		var mode, currency string
		if json.Unmarshal(row[indices["trading_mode_name"]], &mode) != nil ||
			json.Unmarshal(row[indices["currency"]], &currency) != nil ||
			mode != dailyTQBRMode || currency != "RUB" {
			continue
		}
		var rowDate, ticker, isin, clock string
		if json.Unmarshal(row[indices["tradedate"]], &rowDate) != nil || rowDate != date ||
			json.Unmarshal(row[indices["secid"]], &ticker) != nil || !dailyTQBRTicker.MatchString(ticker) ||
			json.Unmarshal(row[indices["isin"]], &isin) != nil || len(isin) != 12 ||
			json.Unmarshal(row[indices["systime"]], &clock) != nil {
			return nil, fmt.Errorf("MOEX daily TQBR row has invalid date or identity")
		}
		created, err := time.ParseInLocation("2006-01-02 15:04:05", clock, dailyTQBRZone)
		if err != nil || created.After(modified) || modified.Sub(created) > 24*time.Hour {
			return nil, fmt.Errorf("MOEX daily TQBR parameters postdate their publication clock")
		}
		lot, err := strconv.Atoi(string(row[indices["lot_size"]]))
		tick := string(row[indices["tick_size"]])
		if _, ok := tickValue(tick); err != nil || lot <= 0 || !ok {
			return nil, fmt.Errorf("MOEX daily TQBR parameters have invalid units")
		}
		if _, exists := rows[ticker]; exists {
			return nil, fmt.Errorf("MOEX daily TQBR instrument %s is ambiguous", ticker)
		}
		rows[ticker] = dailyLot{lot: lot, tick: tick}
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("MOEX daily TQBR parameters are empty")
	}
	return rows, nil
}
