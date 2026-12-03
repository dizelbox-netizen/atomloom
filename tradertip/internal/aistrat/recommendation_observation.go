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

const RecommendationObservationSchema = "ai-recommendation-observation-v1"
const RecommendationObservationMaxBytes = 256 << 10
const RecommendationModelMaxBytes = maxCoreArtifactBytes
const recommendationAuditMaxBytes = 32 << 20

func hashRecommendation(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type recommendationModelCache struct {
	generation uint64
	snapshot   *ModelSnapshot
}

// The model view was already detached by the actual prediction. Serializing
// current weights again would not prove which weights generated that result.
func (m *TradingModel) recommendationModel(work *TradingModel) (*ModelSnapshot, error) {
	m.mu.RLock()
	cached := m.recommendationSnapshot
	m.mu.RUnlock()
	if cached != nil && cached.generation == work.generation {
		return cached.snapshot, nil
	}
	work.LastEval = nil // diagnostics do not belong to a retained inference core
	snapshot, err := snapshotModel(work)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.generation == work.generation {
		m.recommendationSnapshot = &recommendationModelCache{work.generation, snapshot}
	}
	m.mu.Unlock()
	return snapshot, nil
}

type recommendationObservationDocument struct {
	Schema         string         `json:"schema"`
	ModelID        string         `json:"modelID"`
	Configuration  string         `json:"configuration"`
	Record         BarRecord      `json:"record"`
	Recommendation Recommendation `json:"recommendation"`
}

// Opaque owned original evidence. The classifier is deliberately separate so
// a decision journal can store one artifact for many ticker recommendations.
type RecommendationObservation struct {
	raw, id string
	doc     recommendationObservationDocument
	model   *ModelSnapshot
	cfg     Config
}

func (o *RecommendationObservation) ArtifactText() string {
	if o == nil {
		return ""
	}
	return o.raw
}
func (o *RecommendationObservation) ModelArtifactText() string {
	if o == nil || o.model == nil {
		return ""
	}
	return o.model.raw
}
func (o *RecommendationObservation) ID() string {
	if o == nil {
		return ""
	}
	return o.id
}
func (o *RecommendationObservation) ModelID() string {
	if o == nil || o.model == nil {
		return ""
	}
	return o.model.id
}
func (o *RecommendationObservation) ConfigurationArtifact() []byte {
	if o == nil {
		return nil
	}
	raw, _ := parameterConfigurationJSON(o.cfg, false)
	return raw
}
func (o *RecommendationObservation) Recommendation() Recommendation {
	if o == nil {
		return Recommendation{}
	}
	return o.doc.Recommendation
}

func recommendationFromView(cfg Config, model *TradingModel, record BarRecord, at time.Time, coverage BarCoverage) Recommendation {
	view := &AIStrategy{cfg: cfg}
	pred, veto := model.predictDetachedObservation(cfg, record)
	if veto == "" {
		pred, veto = view.applyMinGate(record, pred)
	}
	target, stop := view.priceTargets(record, pred.Action)
	return Recommendation{Ticker: record.Ticker, Time: at, BarBegin: record.Bar.Time,
		DataAvailableAt: record.Bar.Time.Add(time.Duration(cfg.AnalysisIntervalMin) * time.Minute), Coverage: coverage,
		Action: pred.Action, Confidence: pred.ActionProb, Price: record.Bar.Close, TargetPrice: target, StopLoss: stop,
		Source: "ai-strategy", Trained: model.trained, Probs: pred.Probs, VetoReason: veto}
}

// Parse verifies replay from the exact retained classifier, observed record,
// minimum-price veto and price-target parameters. It does not establish raw
// market provenance, economic validation or execution authority.
func ParseRecommendationObservation(raw, modelRaw []byte) (*RecommendationObservation, error) {
	if len(raw) == 0 || len(raw) > RecommendationObservationMaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid bounded recommendation observation")
	}
	var doc recommendationObservationDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil || doc.Schema != RecommendationObservationSchema {
		return nil, fmt.Errorf("invalid recommendation observation schema")
	}
	model, err := ParseModelSnapshot(modelRaw)
	if err != nil || model.Info().ID != doc.ModelID {
		return nil, fmt.Errorf("recommendation model identity differs")
	}
	var cfg Config
	d = json.NewDecoder(bytes.NewReader([]byte(doc.Configuration)))
	d.DisallowUnknownFields()
	if strictjson.Check([]byte(doc.Configuration)) != nil || d.Decode(&cfg) != nil {
		return nil, fmt.Errorf("invalid recommendation configuration")
	}
	configuration, err := parameterConfigJSON(cfg)
	if err != nil || string(configuration) != doc.Configuration {
		return nil, fmt.Errorf("incomplete or noncanonical recommendation configuration")
	}
	r, rec := doc.Recommendation, doc.Record
	step := time.Duration(cfg.AnalysisIntervalMin) * time.Minute
	if cfg.AnalysisIntervalMin <= 0 || cfg.AnalysisIntervalMin > 1440 || 1440%cfg.AnalysisIntervalMin != 0 || rec.Bar.DurationMinutes != cfg.AnalysisIntervalMin || rec.Observation.IntervalMinutes != cfg.AnalysisIntervalMin || rec.Ticker == "" || !validObservationBar(rec.Bar) || !rec.Bar.Time.Equal(marketBucket(rec.Bar.Time, cfg.AnalysisIntervalMin)) ||
		r.Time.IsZero() || r.Time.Before(rec.Bar.Time.Add(step)) || !r.Time.Before(rec.Bar.Time.Add(2*step)) ||
		r.Coverage.SourceMinutes <= 0 || r.Coverage.SourceMinutes > cfg.AnalysisIntervalMin || cfg.AnalysisIntervalMin%r.Coverage.SourceMinutes != 0 || r.Coverage.TargetMinutes != cfg.AnalysisIntervalMin || r.Coverage.Complete <= 0 || !r.Coverage.ObservedAt.Equal(r.Time) || !r.Coverage.LatestBegin.Equal(rec.Bar.Time) || !r.Coverage.LatestAvailableAt.Equal(rec.Bar.Time.Add(step)) {
		return nil, fmt.Errorf("closed original recommendation input unavailable")
	}
	if _, err := BuildFeaturesChecked(Config{StrategyNames: model.model.names}, rec); err != nil {
		return nil, err
	}
	expected := recommendationFromView(cfg, model.model, rec, r.Time, r.Coverage)
	if !validVolumeReceiptID(r.SourceVolumeReceiptID) {
		return nil, fmt.Errorf("invalid source volume receipt identity")
	}
	// Source provenance is observed metadata, not a numerical model output.
	expected.SourceVolumeReceiptID = r.SourceVolumeReceiptID
	if !reflect.DeepEqual(expected, r) {
		return nil, fmt.Errorf("recommendation differs from retained input and model")
	}
	canonical, err := json.Marshal(doc)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("noncanonical recommendation observation")
	}
	return &RecommendationObservation{raw: string(raw), id: hashRecommendation(raw), doc: doc, model: model, cfg: cfg}, nil
}

func (o *RecommendationObservation) FreshAt(at time.Time) error {
	if o == nil || at.IsZero() || at.Before(o.doc.Recommendation.Time) || !at.Before(o.doc.Record.Bar.Time.Add(2*time.Duration(o.cfg.AnalysisIntervalMin)*time.Minute)) {
		return fmt.Errorf("recommendation is unavailable or expired at consumption")
	}
	return nil
}

func (s *ParametersSnapshot) CheckRecommendationObservation(o *RecommendationObservation) error {
	if s == nil || s.core == nil || o == nil || s.core.id != o.model.id {
		return fmt.Errorf("consumed classifier differs from profile")
	}
	configuration, err := parameterConfigJSON(s.config)
	if err != nil || string(configuration) != o.doc.Configuration {
		return fmt.Errorf("consumed recommendation configuration differs from profile")
	}
	return nil
}

type recommendationAuditState struct {
	records map[string]*RecommendationObservation
	models  map[string]int
	bytes   int
}

func newRecommendationAuditState() *recommendationAuditState {
	return &recommendationAuditState{records: map[string]*RecommendationObservation{}, models: map[string]int{}}
}

// Startup opt-in for original recommendation evidence, independently of model
// training or publication. Turning it off discards prior evidence.
func (s *AIStrategy) SetRecommendationAudit(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recommendationAudit = nil
	if enabled {
		s.recommendationAudit = newRecommendationAuditState()
	}
}
func (s *AIStrategy) forgetRecommendationLocked(ticker string) {
	a := s.recommendationAudit
	if a == nil {
		return
	}
	if old := a.records[ticker]; old != nil {
		a.bytes -= len(old.raw)
		a.models[old.model.id]--
		if a.models[old.model.id] == 0 {
			a.bytes -= len(old.model.raw)
			delete(a.models, old.model.id)
		}
	}
	delete(a.records, ticker)
}
func (s *AIStrategy) captureRecommendationLocked(record BarRecord, result Recommendation, work *TradingModel) {
	a := s.recommendationAudit
	if a == nil {
		return
	}
	s.forgetRecommendationLocked(record.Ticker)
	if len(a.records) >= 4096 {
		return
	}
	model, err := s.mdl.recommendationModel(work)
	if err != nil {
		return
	}
	configuration, err := parameterConfigJSON(s.cfg)
	if err != nil {
		return
	}
	raw, err := json.Marshal(recommendationObservationDocument{Schema: RecommendationObservationSchema, ModelID: model.id, Configuration: string(configuration), Record: record, Recommendation: result})
	if err != nil || len(raw) > RecommendationObservationMaxBytes {
		return
	}
	// Own the record without scoring twice or reparsing the model for each
	// ticker. Independent replay happens later, on the consumer side.
	var doc recommendationObservationDocument
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	o := &RecommendationObservation{raw: string(raw), id: hashRecommendation(raw), doc: doc, model: model, cfg: s.cfg.Clone()}
	needed := len(raw)
	if a.models[model.id] == 0 {
		needed += len(model.raw)
	}
	if a.bytes+needed > recommendationAuditMaxBytes {
		return
	}
	a.records[record.Ticker] = o
	a.models[model.id]++
	a.bytes += needed
}

// One ordinary recommendation read, with the originally paired evidence under
// the same lock. No scoring, snapshotting or current-model reconstruction.
func (s *AIStrategy) RecommendationByTickerObserved(ticker string) (*Recommendation, *RecommendationObservation, error) {
	if s == nil || !s.mu.TryRLock() {
		return nil, nil, ErrTradeInputsBusy
	}
	defer s.mu.RUnlock()
	r, ok := s.recs[ticker]
	if !ok {
		return nil, nil, fmt.Errorf("recommendation unavailable")
	}
	if s.recommendationAudit == nil || s.recommendationAudit.records[ticker] == nil {
		return &r, nil, fmt.Errorf("original recommendation evidence unavailable")
	}
	return &r, s.recommendationAudit.records[ticker], nil
}
