package aistrat

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/strictjson"
)

const ForecastOriginSchema = "forecast-calculation-origin-v1"
const forecastReversalOriginSchema = "forecast-calculation-origin-v2-reversal-window"
const ForecastOriginMaxBytes = 8 << 20

type forecastOriginDocument struct {
	Schema       string             `json:"schema"`
	RequestedAt  time.Time          `json:"requestedAt"`
	ReceivedAt   time.Time          `json:"receivedAt"`
	ParametersID string             `json:"parametersID"`
	Parameters   json.RawMessage    `json:"parameters"`
	Input        ParametersInput    `json:"input"`
	Source       ForecastSource     `json:"source"`
	Plan         *ForecastTradePlan `json:"plan"`
}

// ForecastOrigin owns the original calculation, not a snapshot of a later
// model. Its receipt is mathematical evidence only and grants no authority.
type ForecastOrigin struct {
	raw, id string
	doc     forecastOriginDocument
	p       *ParametersSnapshot
	refusal *ForecastTradePlan
}

func checkForecastOriginInput(in ParametersInput) error {
	if in.Day.IsZero() || in.At.IsZero() || shapeTicker(in.Ticker) == "" || in.Classification != nil || len(in.Bars) > 20000 || in.Day.In(mskZone).Format("2006-01-02") != in.At.In(mskZone).Format("2006-01-02") {
		return fmt.Errorf("forecast_origin_input_invalid")
	}
	for _, r := range in.Bars {
		minutes := forecastSourceMinutes(r)
		if r.Ticker != in.Ticker || minutes <= 0 || minutes > 1440 || r.Bar.Time.IsZero() || r.Bar.Time.Add(time.Duration(minutes)*time.Minute).After(in.At) || r.Bar.Time.In(mskZone).Format("2006-01-02") != in.Day.In(mskZone).Format("2006-01-02") {
			return fmt.Errorf("forecast_origin_input_not_closed")
		}
	}
	if r := in.Recommendation; r != nil && (r.Ticker != in.Ticker || !recommendationKnownAt(*r, in.Day, in.At)) {
		return fmt.Errorf("forecast_origin_recommendation_not_available")
	}
	return nil
}

// CaptureForecastOrigin is deterministic for explicit parameters, inputs and
// completion clock. Native callers use ForecastOriginAt to stamp completion
// after the calculation; imported clocks are observations, not authenticated time.
func (p *ParametersSnapshot) CaptureForecastOrigin(in ParametersInput, received time.Time) (*ForecastOrigin, error) {
	if p == nil || received.Before(in.At) || checkForecastOriginInput(in) != nil {
		return nil, fmt.Errorf("forecast_origin_input_or_clock_invalid")
	}
	view, err := p.ReplayForecast(in)
	if err != nil {
		return nil, err
	}
	return encodeForecastOrigin(p, in, view, received)
}

func encodeForecastOrigin(p *ParametersSnapshot, in ParametersInput, view ForecastView, received time.Time) (*ForecastOrigin, error) {
	schema := ForecastOriginSchema
	if view.reversalCheckedPlan != nil {
		schema = forecastReversalOriginSchema
	}
	return encodeForecastOriginVersion(p, in, view, received, schema)
}

func encodeForecastOriginVersion(p *ParametersSnapshot, in ParametersInput, view ForecastView, received time.Time, schema string) (*ForecastOrigin, error) {
	plan, refusal := view.Plan, view.decisionRefusal()
	if schema == forecastReversalOriginSchema {
		if view.reversalCheckedPlan == nil {
			return nil, fmt.Errorf("forecast_origin_reversal_projection_missing")
		}
		plan = view.reversalCheckedPlan
		if plan.Issue != "" {
			refusal = plan
		}
	} else if view.reversalCheckedPlan != nil && !reflect.DeepEqual(plan, view.reversalCheckedPlan) {
		// Reproduce an old task's original plan, while refusing to admit a
		// materially different result from the same receipt today.
		refusal = forecastPlanWithoutReversal(nil, view.ReversalInput, in.At)
	}
	d := forecastOriginDocument{schema, in.At, received, p.Info().ID, p.Artifact(), in, view.Source, plan}
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > ForecastOriginMaxBytes {
		return nil, fmt.Errorf("forecast_origin_encoding_or_budget")
	}
	// Own all caller-provided slices and pointers, including the plan points.
	var owned forecastOriginDocument
	if json.Unmarshal(raw, &owned) != nil {
		return nil, fmt.Errorf("forecast_origin_encoding_invalid")
	}
	h := sha256.Sum256(raw)
	return &ForecastOrigin{raw: string(raw), id: hex.EncodeToString(h[:]), doc: owned, p: p, refusal: refusal}, nil
}

// ForecastOriginAt deliberately bypasses chart caches. The detached parameter
// set is the one actually consumed by the shared forecast mathematics.
func (s *AIStrategy) ResearchForecastOriginAt(day time.Time, ticker string, at time.Time) (*ForecastOrigin, error) {
	p, err := s.SnapshotParameters()
	if err != nil {
		return nil, err
	}
	in := ParametersInput{Day: day, At: at, Ticker: ticker}
	for _, record := range s.DayBars(day, ticker) {
		minutes := forecastSourceMinutes(record)
		if minutes > 0 && minutes <= 1440 && !record.Bar.Time.Add(time.Duration(minutes)*time.Minute).After(at) {
			in.Bars = append(in.Bars, record)
		}
	}
	if r := s.RecommendationByTicker(ticker); r != nil && recommendationKnownAt(*r, day, at) {
		in.Recommendation = r
	}
	if err := checkForecastOriginInput(in); err != nil {
		return nil, err
	}
	view, err := p.ReplayForecast(in)
	if err != nil {
		return nil, err
	}
	received := time.Now()
	if received.Before(at) {
		return nil, fmt.Errorf("forecast_origin_completion_before_request")
	}
	return encodeForecastOrigin(p, in, view, received)
}

// The trading buffer can only receive plans from the selected immutable
// Sandbox generation. Research charts continue using the research API above.
func (s *AIStrategy) ForecastOriginAt(day time.Time, ticker string, at time.Time) (*ForecastOrigin, error) {
	p, input, err := s.SandboxForecastInputAt(day, ticker, at)
	if err != nil {
		return nil, err
	}
	view, err := p.ReplayForecast(input)
	if err != nil {
		return nil, err
	}
	received := time.Now()
	if received.Before(at) {
		return nil, fmt.Errorf("forecast completion before request")
	}
	return encodeForecastOrigin(p, input, view, received)
}

func ParseForecastOrigin(raw []byte) (*ForecastOrigin, error) {
	if len(raw) == 0 || len(raw) > ForecastOriginMaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("forecast_origin_json_invalid")
	}
	var d forecastOriginDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || (d.Schema != ForecastOriginSchema && d.Schema != forecastReversalOriginSchema) || !d.RequestedAt.Equal(d.Input.At) ||
		d.ReceivedAt.Before(d.Input.At) || checkForecastOriginInput(d.Input) != nil {
		return nil, fmt.Errorf("forecast_origin_schema_or_clock_invalid")
	}
	p, err := ParseParameters(d.Parameters)
	if err != nil || p.Info().ID != d.ParametersID {
		return nil, fmt.Errorf("forecast_origin_parameters_invalid")
	}
	view, err := p.ReplayForecast(d.Input)
	if err != nil {
		return nil, err
	}
	v, err := encodeForecastOriginVersion(p, d.Input, view, d.ReceivedAt, d.Schema)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, []byte(v.raw)) {
		return nil, fmt.Errorf("forecast_origin_differs_from_original_math")
	}
	return v, nil
}

func (v *ForecastOrigin) Artifact() []byte {
	if v == nil {
		return nil
	}
	return []byte(v.raw)
}
func (v *ForecastOrigin) ID() string {
	if v == nil {
		return ""
	}
	return v.id
}
func (v *ForecastOrigin) ByteLen() int {
	if v == nil {
		return 0
	}
	return len(v.raw)
}
func (v *ForecastOrigin) Ticker() string {
	if v == nil {
		return ""
	}
	return v.doc.Input.Ticker
}
func (v *ForecastOrigin) Input() ParametersInput {
	if v == nil {
		return ParametersInput{}
	}
	var input ParametersInput
	raw, _ := json.Marshal(v.doc.Input)
	_ = json.Unmarshal(raw, &input)
	return input
}
func (v *ForecastOrigin) Plan() *ForecastTradePlan {
	if v == nil {
		return nil
	}
	var p *ForecastTradePlan
	raw, _ := json.Marshal(v.doc.Plan)
	_ = json.Unmarshal(raw, &p)
	return p
}

func (v *ForecastOrigin) DecisionPlan() *ForecastTradePlan {
	if v != nil && v.refusal != nil {
		refusal := *v.refusal
		return &refusal
	}
	return v.Plan()
}
func (v *ForecastOrigin) RequestedAt() time.Time {
	if v == nil {
		return time.Time{}
	}
	return v.doc.RequestedAt
}
func (v *ForecastOrigin) ReceivedAt() time.Time {
	if v == nil {
		return time.Time{}
	}
	return v.doc.ReceivedAt
}
func (v *ForecastOrigin) Parameters() *ParametersSnapshot {
	if v == nil {
		return nil
	}
	return v.p // immutable API; no exposed mutable parameters
}
