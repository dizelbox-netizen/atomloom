// Package ai2runtime replays exact AI2 consumer inputs without readers, clocks,
// training or execution authority. Public trust is supplied explicitly.
package ai2runtime

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/release"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

const Schema = "ai2-runtime-state-v1"
const RulesSchema = "ai2-runtime-rules-v1"
const MaxBytes = 48 << 20
const MaxAge = 30 * time.Minute

// Only fields consumed by the two signal providers. Full original producer
// bytes, including unused fields, are preserved separately and signature-bound.
type Record struct {
	ExecutionReleaseID     string             `json:"execution_release_id,omitempty"`
	ExecutionReleaseReason string             `json:"execution_release_reason,omitempty"`
	SchemaVersion          string             `json:"schema_version"`
	SourceBar              time.Time          `json:"source_bar,omitempty"`
	AsOf                   time.Time          `json:"as_of"`
	PublishedAt            *time.Time         `json:"published_at,omitempty"`
	ValidUntil             time.Time          `json:"valid_until"`
	ValidationStatus       string             `json:"validation_status"`
	ExecutionApproval      string             `json:"execution_approval"`
	NoBuy                  bool               `json:"no_buy"`
	NoBuyReason            string             `json:"no_buy_reason"`
	Regime                 string             `json:"regime"`
	HistoricalNoBuyPeriods []NoBuyPeriod      `json:"historical_no_buy_periods,omitempty"`
	Direction              int                `json:"direction"`
	Confidence             float64            `json:"confidence"`
	ExpectedReturn         float64            `json:"expected_return"`
	ExpectedHorizonMinutes int                `json:"expected_return_horizon_minutes,omitempty"`
	SourceClose            float64            `json:"source_close,omitempty"`
	RiskScore              float64            `json:"risk_score"`
	PositionSizeHint       float64            `json:"position_size_hint"`
	MetaPass               bool               `json:"meta_pass"`
	EntryCheck             *EntryCheck        `json:"entry_check,omitempty"`
	PathUncertainty        float64            `json:"path_uncertainty"`
	SignalAgreement        bool               `json:"signal_agreement"`
	Forecast               []Point            `json:"forecast,omitempty"`
	ForecastQuality        *ForecastQuality   `json:"forecast_quality,omitempty"`
	Models                 map[string]float64 `json:"models,omitempty"`
}
type Point struct {
	Time  time.Time `json:"time"`
	Price float64   `json:"price"`
	Lo    float64   `json:"lo,omitempty"`
	Hi    float64   `json:"hi,omitempty"`
}
type NoBuyPeriod struct {
	From      string `json:"from"`
	Through   string `json:"through"`
	Reason    string `json:"reason"`
	Regime    string `json:"regime"`
	Effective string `json:"effective"`
}
type Policy struct {
	Version          string  `json:"version"`
	MaxUncertainty   float64 `json:"maxUncertainty"`
	MaxAgeNS         int64   `json:"maxAgeNS"`
	ReturnThreshold  float64 `json:"returnThreshold"`
	ScoreDenominator float64 `json:"scoreDenominator"`
	ScoreCap         float64 `json:"scoreCap"`
}

func BuiltinPolicy(max float64) Policy {
	return Policy{"verified-price-horizon-v2", max, int64(MaxAge), .0025, .012, .9}
}

func (p Policy) valid() bool {
	current := BuiltinPolicy(p.MaxUncertainty)
	legacy := current
	legacy.Version = "uncertainty-all-entry-paths-v1"
	return finite(p.MaxUncertainty) && p.MaxUncertainty >= 0 && (p == current || p == legacy)
}

type Trust struct {
	PublicKey string          `json:"publicKey"`
	Binding   release.Binding `json:"binding"`
}
type Inputs struct {
	Policy           Policy `json:"policy"`
	Display          string `json:"display"`
	Current          string `json:"current"`
	CurrentIssue     string `json:"currentIssue"`
	Certificate      string `json:"certificate"`
	CertificateIssue string `json:"certificateIssue"`
	Trust            *Trust `json:"trust"`
}
type document struct {
	Schema string `json:"schema"`
	Scope  string `json:"scope"`
	Inputs Inputs `json:"inputs"`
}
type rulesDocument struct {
	Schema string `json:"schema"`
	Scope  string `json:"scope"`
	Policy Policy `json:"policy"`
	Trust  *Trust `json:"trust"`
}
type Snapshot struct {
	raw, id string
	input   Inputs
}
type Rules struct{ raw, id string }

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// RecordPublicationAt is the original publication time of a ticker. Old
// snapshots published all tickers together and only have a document clock.
func RecordPublicationAt(generated string, known time.Time, published *time.Time) time.Time {
	generation, err := time.Parse(time.RFC3339Nano, generated)
	if err != nil || generation.IsZero() {
		return time.Time{}
	}
	if published == nil {
		return generation
	}
	if known.IsZero() || published.IsZero() || published.Before(known) || published.After(generation) {
		return time.Time{}
	}
	return *published
}

// Execution uses the exact signed generation and its constituent record.
func PublicationIssue(generated string, known time.Time, published *time.Time, at time.Time) string {
	generation := RecordPublicationAt(generated, time.Time{}, nil)
	if at.IsZero() || RecordPublicationAt(generated, known, published).IsZero() {
		return "publication_time_unavailable"
	}
	if generation.After(at) {
		return "publication_after_request"
	}
	return ""
}
func Uncertain(max, value float64) bool {
	return !finite(max) || max < 0 || !finite(value) || value < 0 || max > 0 && value > max
}
func currentObservation(r *Record, at time.Time) bool {
	return r != nil && !at.IsZero() && r.SchemaVersion == "causal-v2" && !r.AsOf.IsZero() && !at.Before(r.AsOf) && at.Sub(r.AsOf) <= MaxAge && at.Before(r.ValidUntil)
}

func Eligible(r *Record, verified bool, at time.Time) bool {
	return verified && currentObservation(r, at) && r.ValidationStatus == "complete" && r.ExecutionApproval == "approved" && finite(r.Confidence) && r.Confidence > 0 && r.Confidence <= 1 && r.MetaPass
}

func (policy Policy) Signals(r *Record, verified bool, at time.Time) (strategy.Result, strategy.Result) {
	m := strategy.Result{Name: strategy.AI2StrategyName, Signal: strategy.Hold, Detail: "ИИ2-модуль: нет сигнала"}
	p := strategy.Result{Name: strategy.AI2ProgName, Signal: strategy.Hold, Detail: "ИИ2-прогноз: нет данных"}
	if !Eligible(r, verified, at) {
		if detail := r.entryRefusal(verified, at); detail != "" {
			m.Detail = "ИИ2-модуль: " + detail
			p.Detail = "ИИ2-прогноз: " + detail
		}
		return m, p
	}
	if Uncertain(policy.MaxUncertainty, r.PathUncertainty) {
		m.Detail = fmt.Sprintf("ИИ2-модуль: конус %.1f%% шире порога или некорректен — входы гейтятся", r.PathUncertainty*100)
		p.Detail = fmt.Sprintf("ИИ2-прогноз: конус %.1f%% шире порога или некорректен — сигнал гейтится", r.PathUncertainty*100)
		return m, p
	}
	if r.Direction != 0 && !(r.Direction > 0 && r.NoBuy) {
		m.Signal, m.Score, m.Fired = strategy.Buy, r.Confidence, true
		if r.Direction < 0 {
			m.Signal, m.Score = strategy.Sell, -r.Confidence
		}
		m.Detail = fmt.Sprintf("ИИ2-модуль: %s (увер. %.0f%%, риск %.2f)", map[bool]string{true: "BUY", false: "SELL"}[r.Direction > 0], r.Confidence*100, r.RiskScore)
	}
	if policy.Version == "verified-price-horizon-v2" {
		estimate, issue := r.ForecastEstimateAt(at)
		if issue != "" {
			p.Detail = "ИИ2-прогноз: " + issue
			return m, p
		}
		if Uncertain(policy.MaxUncertainty, (estimate.Point.Hi-estimate.Point.Lo)/estimate.Point.Price) {
			p.Detail = fmt.Sprintf("ИИ2-прогноз: интервал на %d мин шире порога или некорректен", estimate.Minutes)
			return m, p
		}
		if r.NoBuy && estimate.Return > 0 {
			p.Detail = "ИИ2-прогноз: покупка закрыта фильтром рынка"
			return m, p
		}
		p.Score = math.Max(-policy.ScoreCap, math.Min(policy.ScoreCap, estimate.Return/policy.ScoreDenominator))
		p.Detail = fmt.Sprintf("ИИ2-прогноз: изменение %+.2f%% за %d мин, цель %.2f ₽",
			estimate.Return*100, estimate.Minutes, estimate.Point.Price)
		switch {
		case estimate.Return >= policy.ReturnThreshold:
			p.Signal, p.Fired = strategy.Buy, true
		case estimate.Return <= -policy.ReturnThreshold:
			p.Signal, p.Fired = strategy.Sell, true
		}
		return m, p
	}
	// Receipts captured with v1 retain the exact original feature and detail.
	if !(r.ExpectedReturn > 0 && r.NoBuy) {
		if !finite(r.ExpectedReturn) {
			return m, p
		}
		p.Score = math.Max(-.9, math.Min(.9, r.ExpectedReturn/.012))
		p.Detail = ""
		switch {
		case r.ExpectedReturn >= .0025:
			p.Signal, p.Fired = strategy.Buy, true
		case r.ExpectedReturn <= -.0025:
			p.Signal, p.Fired = strategy.Sell, true
		}
		if p.Fired {
			p.Detail = fmt.Sprintf("ИИ2-прогноз: гор. 10 баров ≈ %.2f%% (увер. %.0f%%, согласие %v)", r.ExpectedReturn*100, r.Confidence*100, r.SignalAgreement)
		}
	}
	return m, p
}

type predictionFile struct {
	GeneratedAt string                     `json:"generated_at"`
	Timeframe   string                     `json:"timeframe"`
	Horizon     int                        `json:"horizon"`
	Tickers     map[string]json.RawMessage `json:"tickers"`
}

func parseFile(raw string) (predictionFile, error) {
	var file predictionFile
	if raw == "" {
		return file, nil
	}
	if len(raw) > 16<<20 || strictjson.Check([]byte(raw)) != nil {
		return file, fmt.Errorf("ai2_input_json_invalid")
	}
	if json.Unmarshal([]byte(raw), &file) != nil || len(file.Tickers) > 8192 {
		return file, fmt.Errorf("ai2_input_file_invalid")
	}
	for _, raw := range file.Tickers {
		var record Record
		if json.Unmarshal(raw, &record) != nil {
			return file, fmt.Errorf("ai2_input_record_invalid")
		}
	}
	return file, nil
}
func validTrust(t *Trust) bool {
	if t == nil {
		return true
	}
	key, e := hex.DecodeString(t.PublicKey)
	return e == nil && len(key) == ed25519.PublicKeySize && hex.EncodeToString(key) == t.PublicKey && t.Binding.Validate() == nil
}
func Capture(in Inputs) (*Snapshot, error) {
	if !in.Policy.valid() || !validTrust(in.Trust) {
		return nil, fmt.Errorf("ai2_policy_or_trust_invalid")
	}
	if _, e := parseFile(in.Display); e != nil {
		return nil, e
	}
	if in.CurrentIssue != "" && in.CurrentIssue != "artifact_unavailable" || in.CertificateIssue != "" && in.CertificateIssue != "artifact_unavailable" || in.CurrentIssue != "" && in.Current != "" || in.CertificateIssue != "" && in.Certificate != "" {
		return nil, fmt.Errorf("ai2_input_issue_invalid")
	}
	if in.Trust == nil && (in.Current != "" || in.Certificate != "" || in.CertificateIssue != "" || in.CurrentIssue != "") {
		return nil, fmt.Errorf("ai2_unsigned_input_conflict")
	}
	if len(in.Current) > 16<<20 || len(in.Certificate) > 1<<20 {
		return nil, fmt.Errorf("ai2_input_budget")
	}
	raw, e := json.Marshal(document{Schema, "consumer_inputs_and_public_trust", in})
	if e != nil || len(raw) > MaxBytes {
		return nil, fmt.Errorf("ai2_state_budget")
	}
	var owned document
	if json.Unmarshal(raw, &owned) != nil {
		return nil, fmt.Errorf("ai2_state_invalid")
	}
	return &Snapshot{string(raw), release.Hash(raw), owned.Inputs}, nil
}
func Parse(raw []byte) (*Snapshot, error) {
	if len(raw) == 0 || len(raw) > MaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("ai2_state_json_invalid")
	}
	var d document
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != Schema || d.Scope != "consumer_inputs_and_public_trust" {
		return nil, fmt.Errorf("ai2_state_schema_invalid")
	}
	s, e := Capture(d.Inputs)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(s.Artifact(), raw) {
		return nil, fmt.Errorf("ai2_state_noncanonical_or_incomplete")
	}
	return s, nil
}
func (s *Snapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *Snapshot) ID() string {
	if s == nil {
		return ""
	}
	return s.id
}
func (s *Snapshot) Rules() *Rules {
	if s == nil {
		return nil
	}
	raw, _ := json.Marshal(rulesDocument{RulesSchema, "immutable_signal_rules_and_public_trust", s.input.Policy, s.input.Trust})
	return &Rules{string(raw), release.Hash(raw)}
}
func (r *Rules) Artifact() []byte {
	if r == nil {
		return nil
	}
	return []byte(r.raw)
}
func (r *Rules) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
func ParseRules(raw []byte) (*Rules, error) {
	if len(raw) == 0 || len(raw) > 64<<10 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("ai2_rules_invalid")
	}
	var d rulesDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != RulesSchema || d.Scope != "immutable_signal_rules_and_public_trust" || !d.Policy.valid() || !validTrust(d.Trust) {
		return nil, fmt.Errorf("ai2_rules_schema_invalid")
	}
	canonical, _ := json.Marshal(d)
	if !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("ai2_rules_noncanonical")
	}
	return &Rules{string(raw), release.Hash(raw)}, nil
}

type Replay struct {
	At                time.Time       `json:"at"`
	Ticker            string          `json:"ticker"`
	ReleaseID         string          `json:"releaseID"`
	ReleaseReason     string          `json:"releaseReason"`
	CandidateEligible bool            `json:"candidateEligible"`
	Uncertain         bool            `json:"uncertain"`
	Module            strategy.Result `json:"module"`
	Forecast          strategy.Result `json:"forecast"`
	RecordSHA256      string          `json:"recordSHA256"`
}

func (s *Snapshot) At(ticker string, at time.Time) (Replay, error) {
	if s == nil || at.IsZero() || ticker == "" {
		return Replay{}, fmt.Errorf("explicit_ai2_observation_required")
	}
	result := Replay{At: at, Ticker: ticker, ReleaseReason: "independent_release_required"}
	display, e := parseFile(s.input.Display)
	if e != nil {
		return result, e
	}
	var record *Record
	if raw, ok := display.Tickers[ticker]; ok {
		record = &Record{}
		if json.Unmarshal(raw, record) != nil {
			return result, fmt.Errorf("ai2_record_invalid")
		}
	}
	verified := false
	if record != nil && s.input.Trust != nil {
		result.ReleaseReason = "independent_release_not_verified"
		current, parseErr := parseFile(s.input.Current)
		cert, certErr := release.Decode([]byte(s.input.Certificate))
		key, _ := hex.DecodeString(s.input.Trust.PublicKey)
		grant, verifyErr := release.Verify(cert, key, s.input.Trust.Binding, at)
		if s.input.CurrentIssue == "" && release.Hash([]byte(s.input.Current)) == s.input.Trust.Binding.ArtifactSHA256 && parseErr == nil {
			raw, ok := current.Tickers[ticker]
			exact := &Record{}
			if ok && json.Unmarshal(raw, exact) != nil {
				return result, fmt.Errorf("ai2_current_record_invalid")
			}
			if issue := PublicationIssue(current.GeneratedAt, exact.AsOf, exact.PublishedAt, at); issue != "" {
				result.ReleaseReason = issue
			} else if ok && s.input.CertificateIssue == "" && certErr == nil && verifyErr == nil {
				record = exact
				verified = true
				result.ReleaseID = grant.ID()
				result.ReleaseReason = "verified_sandbox_artifact"
				result.RecordSHA256 = release.Hash(raw)
			}
		}
	}
	result.CandidateEligible = Eligible(record, verified, at)
	result.Uncertain = record != nil && Uncertain(s.input.Policy.MaxUncertainty, record.PathUncertainty)
	result.Module, result.Forecast = s.input.Policy.Signals(record, verified, at)
	return result, nil
}
func (s *Snapshot) HoldsAt(at time.Time) ([]string, error) {
	if s == nil || at.IsZero() {
		return nil, fmt.Errorf("explicit_ai2_observation_required")
	}
	return []string{"ai2_training_and_forecast_provenance_unverified", "ai2_runtime_state_observation_unattested", "ai2_full_profile_release_binding"}, nil
}
