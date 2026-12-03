package behavior

// Reconstruct the consumed context from captured bars. This package performs no
// market I/O and does not attest exchange/session completeness or deployment.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strictjson"
	"tradertip/internal/trades"
)

const ContextSchema = "behavior-context-v1"
const ContextMaxBytes = 8 << 20
const ContextMaxBars = 40000
const DailyContextPolicy = "msk_prior_calendar_days_v1"

var contextMSK = time.FixedZone("MSK", 3*3600)

type HistoryContext struct {
	Source               string        `json:"source"`
	MarketDay            string        `json:"marketDay"`
	RequestedAt          time.Time     `json:"requestedAt"`
	ObservedAt           time.Time     `json:"observedAt"`
	ValidUntil           time.Time     `json:"validUntil"`
	Rows                 int           `json:"rows"`
	InputsID             string        `json:"inputsID"`
	CompletenessVerified bool          `json:"completenessVerified"`
	Bars                 []moex.Candle `json:"bars"`
}
type contextDocument struct {
	Schema   string                `json:"schema"`
	Scope    string                `json:"scope"`
	Ticker   string                `json:"ticker"`
	Interval int                   `json:"intervalMinutes"`
	At       time.Time             `json:"at"`
	Primary  []moex.Candle         `json:"primary"`
	History  *HistoryContext       `json:"history"`
	Evidence *trades.EntryBehavior `json:"evidence"`
}
type ContextSnapshot struct {
	raw, id                  string
	evidence                 *trades.EntryBehavior
	days                     int
	primaryRows, historyRows int
}

// Field order matches the engine's native context InputsID, deliberately without
// json tags. Older witnesses retain their byte-level identity.
type contextDay struct {
	Day                 string
	Open, Close         float64
	FirstBegin, LastEnd time.Time
	Bars                int
}

func strictContextJSON(raw []byte, target any, max int) error {
	if len(raw) == 0 || len(raw) > max || strictjson.Check(raw) != nil {
		return fmt.Errorf("behavior_context_json_invalid")
	}
	if e := contextFields(raw, reflect.TypeOf(target).Elem()); e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil {
		return fmt.Errorf("behavior_context_fields_invalid")
	}
	return nil
}
func contextFields(raw []byte, t reflect.Type) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if t.Kind() == reflect.Pointer || t.Kind() == reflect.Map || t.Kind() == reflect.Slice {
			return nil
		}
		return fmt.Errorf("behavior_context_null_scalar")
	}
	if t == reflect.TypeOf(time.Time{}) {
		return nil
	}
	switch t.Kind() {
	case reflect.Pointer:
		return contextFields(raw, t.Elem())
	case reflect.Struct:
		var fields map[string]json.RawMessage
		// Existing witnesses can omit both optional candle fields. Every other
		// field must be present, even when the enclosing record is optional.
		candle := t == reflect.TypeOf(moex.Candle{})
		if json.Unmarshal(raw, &fields) != nil || len(fields) > t.NumField() {
			return fmt.Errorf("behavior_context_field_contract_incomplete")
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "" {
				name = f.Name
			}
			value, ok := fields[name]
			if !ok && candle && (f.Name == "VolumeUnit" || f.Name == "TradedValue") {
				continue
			}
			if !ok || f.PkgPath != "" {
				return fmt.Errorf("behavior_context_field_contract_incomplete")
			}
			if e := contextFields(value, f.Type); e != nil {
				return e
			}
		}
	case reflect.Slice:
		var rows []json.RawMessage
		if json.Unmarshal(raw, &rows) != nil || len(rows) > ContextMaxBars {
			return fmt.Errorf("behavior_context_array_invalid")
		}
		for _, r := range rows {
			if e := contextFields(r, t.Elem()); e != nil {
				return e
			}
		}
	case reflect.Map:
		var values map[string]json.RawMessage
		if json.Unmarshal(raw, &values) != nil || len(values) > 8192 {
			return fmt.Errorf("behavior_context_map_invalid")
		}
		for _, value := range values {
			if e := contextFields(value, t.Elem()); e != nil {
				return e
			}
		}
	}
	return nil
}
func contextMidnight(at time.Time) time.Time {
	v := at.In(contextMSK)
	return time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, contextMSK)
}
func validContextBar(b moex.Candle) bool {
	for _, v := range []float64{b.Open, b.Close, b.High, b.Low} {
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return !b.Begin.IsZero() && b.VolumeUnit == moex.VolumeShares && b.Volume >= 0 && b.Low <= b.High && b.Open >= b.Low && b.Open <= b.High && b.Close >= b.Low && b.Close <= b.High
}
func contextInterval(v int) bool {
	switch v {
	case 1, 2, 3, 5, 10, 15, 30, 60, 120, 240, 1440:
		return true
	}
	return false
}
func primaryDays(rows []moex.Candle, at time.Time, interval int) ([]contextDay, error) {
	if len(rows) > ContextMaxBars || !contextInterval(interval) {
		return nil, fmt.Errorf("behavior_context_interval_or_budget_invalid")
	}
	days := []contextDay{}
	var previous time.Time
	for _, b := range rows {
		end := b.Begin.Add(time.Duration(interval) * time.Minute)
		if !validContextBar(b) || end.After(at) || !previous.IsZero() && !b.Begin.After(previous) {
			return nil, fmt.Errorf("behavior_context_primary_invalid_or_future")
		}
		previous = b.Begin
		if b.Volume == 0 {
			continue
		}
		day := b.Begin.In(contextMSK).Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Day != day {
			days = append(days, contextDay{Day: day, Open: b.Open, FirstBegin: b.Begin.UTC()})
		}
		d := &days[len(days)-1]
		d.Close = b.Close
		d.LastEnd = end.UTC()
		d.Bars++
	}
	return days, nil
}
func dailyDays(h *HistoryContext, at time.Time) ([]contextDay, error) {
	start := contextMidnight(at)
	from := start.AddDate(0, 0, -180)
	if h == nil || h.Source == "" || len(h.Source) > 200 || h.MarketDay != start.Format("2006-01-02") || h.RequestedAt.IsZero() || h.ObservedAt.Before(h.RequestedAt) || h.ObservedAt.After(at) || contextMidnight(h.RequestedAt) != start || !h.ValidUntil.After(at) || h.ValidUntil.After(h.ObservedAt.Add(30*time.Minute)) || h.ValidUntil.After(start.AddDate(0, 0, 1)) || h.CompletenessVerified || h.Rows != len(h.Bars) || len(h.Bars) == 0 || len(h.Bars) > 181 {
		return nil, fmt.Errorf("behavior_context_history_metadata_invalid")
	}
	days := []contextDay{}
	accepted := make([]moex.Candle, 0, len(h.Bars))
	var previous time.Time
	for _, b := range h.Bars {
		day := contextMidnight(b.Begin)
		if !validContextBar(b) || b.Volume == 0 || day.Before(from) || !day.Before(start) || !previous.IsZero() && !day.After(previous) {
			return nil, fmt.Errorf("behavior_context_daily_invalid_or_future")
		}
		previous = day
		b.Begin = b.Begin.UTC()
		accepted = append(accepted, b)
		days = append(days, contextDay{Day: day.Format("2006-01-02"), Open: b.Open, Close: b.Close, FirstBegin: b.Begin, LastEnd: day.AddDate(0, 0, 1).UTC(), Bars: 1})
	}
	raw, _ := json.Marshal(struct {
		Source, Policy string
		Interval       int
		Bars           []moex.Candle
	}{h.Source, DailyContextPolicy, 1440, accepted})
	if h.InputsID != parametersHash(raw) {
		return nil, fmt.Errorf("behavior_context_daily_identity_differs")
	}
	return days, nil
}
func contextExpected(doc contextDocument, p *ParametersSnapshot) (*trades.EntryBehavior, int, error) {
	if p == nil || doc.Schema != ContextSchema || doc.Scope != "closed_inputs_and_prior" || doc.Evidence == nil || doc.Ticker != doc.Evidence.Ticker || doc.At.IsZero() || !doc.At.Equal(doc.Evidence.At) || doc.Interval != doc.Evidence.IntervalMinutes || doc.Evidence.Validate() != nil {
		return nil, 0, fmt.Errorf("behavior_context_header_invalid")
	}
	if doc.Evidence.PassportID != p.PassportID(doc.Ticker) {
		return nil, 0, fmt.Errorf("behavior_context_passport_differs")
	}
	days, e := primaryDays(doc.Primary, doc.At, doc.Interval)
	if e != nil {
		return nil, 0, e
	}
	historyID := ""
	if doc.History != nil {
		if doc.Interval >= 1440 {
			return nil, 0, fmt.Errorf("behavior_context_intraday_required")
		}
		history, e := dailyDays(doc.History, doc.At)
		if e != nil {
			return nil, 0, e
		}
		today := contextMidnight(doc.At).Format("2006-01-02")
		for _, day := range days {
			if day.Day != today {
				return nil, 0, fmt.Errorf("behavior_context_mixed_primary_history")
			}
		}
		days = append(history, days...)
		historyID = doc.History.InputsID
	}
	today := doc.At.In(contextMSK).Format("2006-01-02")
	if len(days) < 2 || days[len(days)-1].Day != today {
		return nil, 0, fmt.Errorf("behavior_context_coverage_missing")
	}
	if len(days) > 21 {
		days = days[len(days)-21:]
	}
	sb := p.passports[doc.Ticker]
	if sb == nil || len(days) < sb.RequiredContextDays() {
		return nil, 0, fmt.Errorf("behavior_context_rule_coverage_insufficient")
	}
	last, previous := days[len(days)-1], days[len(days)-2]
	ctx := DayCtx{GapPct: (last.Open/previous.Close - 1) * 100}
	hi := last.Close
	for i := len(days) - 1; i > 0; i-- {
		change := days[i].Close - days[i-1].Close
		if change == 0 {
			break
		}
		direction := 1
		if change < 0 {
			direction = -1
		}
		if ctx.Streak == 0 || ctx.Streak*direction > 0 {
			ctx.Streak += direction
		} else {
			break
		}
	}
	for _, d := range days {
		if d.Close > hi {
			hi = d.Close
		}
	}
	ctx.DDPct = (1 - last.Close/hi) * 100
	prior, e := p.PriorAt(doc.Ticker, ctx, doc.At)
	if e != nil {
		return nil, 0, e
	}
	raw, _ := json.Marshal(struct {
		Interval  int
		Days      []contextDay
		HistoryID string `json:",omitempty"`
	}{doc.Interval, days, historyID})
	until := doc.At.Add(trades.EntrySignalTTL)
	if doc.History != nil && doc.History.ValidUntil.Before(until) {
		until = doc.History.ValidUntil
	}
	if end := last.LastEnd.Add(time.Duration(doc.Interval)*time.Minute + trades.EntrySignalTTL); end.Before(until) {
		until = end
	}
	if midnight := contextMidnight(doc.At).AddDate(0, 0, 1); midnight.Before(until) {
		until = midnight
	}
	expected, e := trades.SealEntryBehavior(trades.EntryBehavior{Ticker: doc.Ticker, MarketDay: today, PassportID: p.PassportID(doc.Ticker), InputsID: parametersHash(raw), At: doc.At, ValidUntil: until, BarEnd: last.LastEnd, IntervalMinutes: doc.Interval, Days: len(days), GapPct: ctx.GapPct, Streak: ctx.Streak, DDPct: ctx.DDPct, MinScoreAdd: prior.MinScoreAdd, VetoLong: prior.VetoLong, VetoShort: prior.VetoShort, Why: prior.Why})
	if e != nil {
		return nil, 0, e
	}
	actual, _ := json.Marshal(doc.Evidence)
	want, _ := json.Marshal(expected)
	if !bytes.Equal(actual, want) {
		return nil, 0, fmt.Errorf("behavior_context_result_or_identity_differs")
	}
	return expected, len(days), nil
}
func CaptureContext(p *ParametersSnapshot, primary []moex.Candle, history *HistoryContext, evidence *trades.EntryBehavior) (*ContextSnapshot, error) {
	if evidence == nil {
		return nil, fmt.Errorf("behavior_context_evidence_missing")
	}
	// Mirror the native ignored suffix, preserving only the effective 21-date
	// primary window. Daily-source mode consumes only today's primary prefix.
	accepted := []moex.Candle{}
	today := contextMidnight(evidence.At)
	for _, b := range primary {
		if history != nil && !b.Begin.IsZero() && b.Begin.Before(today) {
			continue
		}
		if !b.Begin.IsZero() && b.Begin.Add(time.Duration(evidence.IntervalMinutes)*time.Minute).After(evidence.At) {
			continue
		}
		accepted = append(accepted, b)
		if len(accepted) > ContextMaxBars {
			return nil, fmt.Errorf("behavior_context_capture_budget_exceeded")
		}
	}
	days, e := primaryDays(accepted, evidence.At, evidence.IntervalMinutes)
	if e != nil {
		return nil, e
	}
	if len(days) > 21 {
		first := days[len(days)-21].Day
		cut := 0
		for cut < len(accepted) && accepted[cut].Begin.In(contextMSK).Format("2006-01-02") < first {
			cut++
		}
		accepted = accepted[cut:]
	}
	doc := contextDocument{ContextSchema, "closed_inputs_and_prior", evidence.Ticker, evidence.IntervalMinutes, evidence.At.UTC(), accepted, history, trades.CopyEntryBehavior(evidence)}
	raw, e := json.Marshal(doc)
	if e != nil || len(raw) > ContextMaxBytes {
		return nil, fmt.Errorf("behavior_context_capture_budget_exceeded")
	}
	// The typed document marshals with a fixed field set and no maps. Decode
	// once so validation still uses the same wire values as ParseContext.
	var decoded contextDocument
	if e := json.Unmarshal(raw, &decoded); e != nil {
		return nil, fmt.Errorf("behavior_context_fields_invalid")
	}
	return validateContextSnapshot(raw, decoded, p)
}
func ParseContext(raw []byte, p *ParametersSnapshot) (*ContextSnapshot, error) {
	var doc contextDocument
	if e := strictContextJSON(raw, &doc, ContextMaxBytes); e != nil {
		return nil, e
	}
	return validateContextSnapshot(raw, doc, p)
}

func validateContextSnapshot(raw []byte, doc contextDocument, p *ParametersSnapshot) (*ContextSnapshot, error) {
	evidence, days, e := contextExpected(doc, p)
	if e != nil {
		return nil, e
	}
	canonical, _ := json.Marshal(doc)
	if !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("behavior_context_noncanonical")
	}
	historyRows := 0
	if doc.History != nil {
		historyRows = len(doc.History.Bars)
	}
	return &ContextSnapshot{string(raw), parametersHash(raw), evidence, days, len(doc.Primary), historyRows}, nil
}
func (v *ContextSnapshot) Artifact() []byte {
	if v == nil {
		return nil
	}
	return []byte(v.raw)
}
func (v *ContextSnapshot) ID() string {
	if v == nil {
		return ""
	}
	return v.id
}
func (v *ContextSnapshot) Evidence() *trades.EntryBehavior {
	if v == nil {
		return nil
	}
	return trades.CopyEntryBehavior(v.evidence)
}
