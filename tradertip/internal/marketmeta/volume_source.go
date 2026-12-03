package marketmeta

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
)

const VolumeComparisonSchema = "observed-minute-daily-volume-comparison-v1"
const MaxVolumeSourceBytes = 1 << 20
const MaxVolumeComparisonBytes = 8 << 20
const MaxVolumeComparisonPages = 16

// VolumeSourceInput contains volume-only responses for one exchange-local day.
// Source hashes prove identity, not publication, authenticity or completeness.
type VolumeSourceInput struct {
	Ticker, Day       string
	Definition, Daily []byte
	Pages             [][]byte
}

type VolumeComparison struct {
	Schema, Scope, Status                        string
	Ticker, Day, Board                           string
	Session                                      int
	DefinitionSHA256, DailySHA256                string
	PageSHA256                                   []string
	Rows, Pages, UnobservedMinuteSlots           int
	FirstBegin, LastBegin                        string
	DailyVolume, CandleVolume, Difference, Ratio string
	ObservedTerminal                             bool
	HistoricalAvailabilityVerified               bool
	HistoricalCompletenessVerified               bool
	LegacyVolumeUnitsVerified                    bool
	CalendarVerified, LiquidityVerified          bool
	EconomicsValidated, ExecutionAuthorized      bool
	LiveAuthorized                               bool
}

type VolumeSourceError struct {
	Page, Row int
	Code      string
}

func (e *VolumeSourceError) Error() string {
	return fmt.Sprintf("volume source page %d row %d: %s", e.Page, e.Row, e.Code)
}

func observedColumnIndices(table archiveSourceTable, required []string, exact bool) (map[string]int, bool) {
	indices := map[string]int{}
	for i, name := range table.Columns {
		indices[name] = i
	}
	if exact && len(indices) != len(required) {
		return nil, false
	}
	for _, name := range required {
		if _, ok := indices[name]; !ok {
			return nil, false
		}
	}
	return indices, true
}

// exactObservedVolume accepts integral JSON numbers without a float64 detour.
// Precision bounds match existing share-volume consumers; units remain separate.
func exactObservedVolume(raw json.RawMessage) (int, bool) {
	text := string(bytes.TrimSpace(raw))
	if len(text) == 0 || len(text) > 128 || text[0] != '-' && (text[0] < '0' || text[0] > '9') || !json.Valid([]byte(text)) {
		return 0, false
	}
	if at := strings.LastIndexAny(text, "eE"); at >= 0 {
		exponent, err := strconv.Atoi(text[at+1:])
		if err != nil || exponent < -128 || exponent > 128 {
			return 0, false
		}
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok || !value.IsInt() || value.Sign() < 0 || !value.Num().IsInt64() || value.Num().Int64() > int64(^uint(0)>>1) {
		return 0, false
	}
	count := int(value.Num().Int64())
	return count, moex.ValidShareVolume(count)
}

func dailyShareDefinition(raw []byte) bool {
	table, issue := parseObservedTable(raw, "history", 256)
	if issue != "" {
		return false
	}
	columns, ok := observedColumnIndices(table, []string{"name", "title", "type", "precision"}, false)
	if !ok {
		return false
	}
	matches := 0
	for _, row := range table.Data {
		name, _ := archiveFieldString(row[columns["name"]])
		if name != "VOLUME" {
			continue
		}
		matches++
		title, _ := archiveFieldString(row[columns["title"]])
		typeName, _ := archiveFieldString(row[columns["type"]])
		precision, valid := archiveFieldCount(row[columns["precision"]])
		if title != "Объем сделок за день, штук ценных бумаг" || typeName != "number" || !valid || precision != 0 {
			return false
		}
	}
	return matches == 1
}

// CompareVolumeSources is a retrospective source diagnostic, never a volume
// converter or model/trading admission. It does not fit a multiplier. A complete
// observed response chain is distinct from independently verified market data.
func CompareVolumeSources(input VolumeSourceInput) (*VolumeComparison, error) {
	fail := func(page, row int, code string) (*VolumeComparison, error) {
		return nil, &VolumeSourceError{Page: page, Row: row, Code: code}
	}
	day, err := time.Parse("2006-01-02", input.Day)
	if err != nil || day.IsZero() || day.Format("2006-01-02") != input.Day || !observedSecurityPattern.MatchString(input.Ticker) {
		return fail(-1, -1, "volume_identity_or_date_invalid")
	}
	if len(input.Pages) == 0 || len(input.Pages) > MaxVolumeComparisonPages {
		return fail(-1, -1, "volume_page_budget_invalid")
	}
	bytesUsed := 0
	for _, raw := range append([][]byte{input.Definition, input.Daily}, input.Pages...) {
		if len(raw) == 0 || len(raw) > MaxVolumeSourceBytes {
			return fail(-1, -1, "volume_source_byte_budget_invalid")
		}
		bytesUsed += len(raw)
		if bytesUsed > MaxVolumeComparisonBytes {
			return fail(-1, -1, "volume_total_byte_budget_exceeded")
		}
	}
	if !dailyShareDefinition(input.Definition) {
		return fail(-1, -1, "volume_daily_share_definition_unavailable")
	}
	daily, issue := parseObservedTable(input.Daily, "history", 1)
	dailyColumns, valid := observedColumnIndices(daily, []string{"SECID", "BOARDID", "TRADEDATE", "VOLUME", "TRADINGSESSION"}, true)
	if issue != "" || !valid || len(daily.Data) != 1 {
		return fail(-1, -1, "volume_daily_shape_invalid")
	}
	row := daily.Data[0]
	ticker, _ := archiveFieldString(row[dailyColumns["SECID"]])
	board, _ := archiveFieldString(row[dailyColumns["BOARDID"]])
	date, _ := archiveFieldDate(row[dailyColumns["TRADEDATE"]])
	session, valid := exactObservedVolume(row[dailyColumns["TRADINGSESSION"]])
	if ticker != input.Ticker || board != "TQBR" || date != input.Day || !valid || session != 3 {
		return fail(-1, 0, "volume_daily_identity_or_session_mismatch")
	}
	reference, valid := exactObservedVolume(row[dailyColumns["VOLUME"]])
	if !valid {
		return fail(-1, 0, "volume_daily_count_invalid")
	}
	result := &VolumeComparison{Schema: VolumeComparisonSchema, Scope: "retrospective_observed_totals_only",
		Ticker: input.Ticker, Day: input.Day, Board: "TQBR", Session: 3,
		DefinitionSHA256: digest(input.Definition), DailySHA256: digest(input.Daily), Pages: len(input.Pages),
		DailyVolume: strconv.Itoa(reference)}
	total := new(big.Int)
	var previous time.Time
	for page, raw := range input.Pages {
		table, issue := parseObservedTable(raw, "candles", 500)
		columns, valid := observedColumnIndices(table, []string{"begin", "volume"}, true)
		if issue != "" || !valid {
			return fail(page, -1, "volume_candle_shape_invalid")
		}
		result.PageSHA256 = append(result.PageSHA256, digest(raw))
		if len(table.Data) == 0 {
			if page != len(input.Pages)-1 {
				return fail(page, -1, "volume_rows_after_terminal")
			}
			result.ObservedTerminal = true
		}
		for index, row := range table.Data {
			stamp, valid := archiveFieldString(row[columns["begin"]])
			begin, err := time.Parse("2006-01-02 15:04:05", stamp)
			// Parse only source-local clock ordering; no UTC event time or
			// exchange calendar is inferred from these volume-only fields.
			if !valid || err != nil || begin.Format("2006-01-02") != input.Day || begin.Format("2006-01-02 15:04:05") != stamp || begin.Second() != 0 || !previous.IsZero() && !begin.After(previous) {
				return fail(page, index, "volume_candle_clock_invalid_or_nonadvancing")
			}
			count, valid := exactObservedVolume(row[columns["volume"]])
			if !valid {
				return fail(page, index, "volume_candle_count_invalid")
			}
			if previous.IsZero() {
				result.FirstBegin = stamp
			} else {
				result.UnobservedMinuteSlots += int(begin.Sub(previous)/time.Minute) - 1
			}
			result.LastBegin, previous = stamp, begin
			result.Rows++
			total.Add(total, big.NewInt(int64(count)))
		}
	}
	if !result.ObservedTerminal {
		return fail(len(input.Pages)-1, -1, "volume_terminal_not_observed")
	}
	result.CandleVolume = total.String()
	result.Difference = new(big.Int).Sub(total, big.NewInt(int64(reference))).String()
	result.Status = "DIFFERENT_OBSERVED_TOTALS"
	if reference > 0 {
		result.Ratio = new(big.Rat).SetFrac(new(big.Int).Set(total), big.NewInt(int64(reference))).RatString()
	}
	if result.Difference == "0" {
		result.Status = "MATCHED_OBSERVED_TOTALS"
		if reference == 0 {
			result.Status = "ZERO_TOTALS_NO_UNIT_EVIDENCE"
		}
	}
	return result, nil
}
