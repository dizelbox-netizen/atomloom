package trades

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"
)

// EntryDecision is a local integrity record, not proof of independent release,
// source-candle freshness, broker execution or a complete EngineConfig.
type EntryDecision struct {
	Version            int              `json:"version"`
	Market             *EntryMarketData `json:"market,omitempty"`
	Behavior           *EntryBehavior   `json:"behavior,omitempty"`
	ID                 string           `json:"id"`
	At                 time.Time        `json:"at"`
	Ticker             string           `json:"ticker"`
	Buy                bool             `json:"buy"`
	PolicyID           string           `json:"policyId,omitempty"`
	PolicyContextID    string           `json:"policyContextId,omitempty"`
	PolicyVersion      string           `json:"policyVersion,omitempty"`
	ExperienceModelID  string           `json:"experienceModelId,omitempty"`
	AIRecommendationID string           `json:"aiRecommendationId,omitempty"`
	AIForecastID       string           `json:"aiForecastId,omitempty"`
	AI2ObservationID   string           `json:"ai2ObservationId,omitempty"`
	ReferencePrice     float64          `json:"referencePrice"`
	Score              float64          `json:"score"`
	Vol                float64          `json:"vol"`
	RVOL               float64          `json:"rvol"`
	Drop               float64          `json:"drop"`
	VWAP               float64          `json:"vwap"`
	VWAPPct            float64          `json:"vwapPct"`
	Turnover           float64          `json:"turnover"`
	Breadth            float64          `json:"breadth"`
	BreadthKnown       bool             `json:"breadthKnown"`
	TrendOK            bool             `json:"trendOK"`
	HTFOK              bool             `json:"htfOK"`
	HTFDown            bool             `json:"htfDown"`
	Regime             string           `json:"regime"`
	Strategy           string           `json:"strategy"`
	Ind                []float64        `json:"ind,omitempty"`
	Strats             []float64        `json:"strats,omitempty"`
	GatePeak           int              `json:"gatePeak"`
	GateKnife          int              `json:"gateKnife"`
	GateWall           int              `json:"gateWall"`
}

func CopyEntryDecision(d *EntryDecision) *EntryDecision {
	if d == nil {
		return nil
	}
	c := *d
	c.Market = CopyEntryMarketData(d.Market)
	c.Behavior = CopyEntryBehavior(d.Behavior)
	c.Ind = append([]float64(nil), d.Ind...)
	c.Strats = append([]float64(nil), d.Strats...)
	return &c
}

func entryDecisionDigest(d EntryDecision) (string, error) {
	d.ID = ""
	b, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func validEntryHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && strings.ToLower(s) == s
}

func SealEntryDecision(d EntryDecision) (*EntryDecision, error) {
	d.Version = 1
	d.At = d.At.UTC().Round(0)
	d.Market = CopyEntryMarketData(d.Market)
	if d.Market != nil {
		d.Market.BarBegin = d.Market.BarBegin.UTC().Round(0)
		d.Market.ObservedAt = d.Market.ObservedAt.UTC().Round(0)
		for i := range d.Market.Dependencies {
			d.Market.Dependencies[i].BarBegin = d.Market.Dependencies[i].BarBegin.UTC().Round(0)
			d.Market.Dependencies[i].ObservedAt = d.Market.Dependencies[i].ObservedAt.UTC().Round(0)
		}
	}
	id, err := entryDecisionDigest(d)
	if err != nil {
		return nil, err
	}
	d.ID = id
	if err = d.Validate(); err != nil {
		return nil, err
	}
	return CopyEntryDecision(&d), nil
}

func (d *EntryDecision) Validate() error {
	if d != nil && d.Behavior != nil && d.Behavior.ValidateAt(d.Ticker, d.At) != nil {
		return fmt.Errorf("entry behavior context invalid")
	}
	if d != nil && d.Market != nil && (d.Market.Validate() != nil || d.Market.ObservedAt.After(d.At)) {
		return fmt.Errorf("entry market data does not precede decision")
	}
	if d != nil && d.Market != nil {
		for _, m := range d.Market.Dependencies {
			if m.ObservedAt.After(d.At) {
				return fmt.Errorf("entry dependency does not precede decision")
			}
		}
	}
	if d == nil || d.Version != 1 || d.At.IsZero() || d.Ticker == "" || d.Ticker != strings.ToUpper(strings.TrimSpace(d.Ticker)) || d.ReferencePrice <= 0 || d.Vol < 0 || d.RVOL < 0 || d.VWAP < 0 || d.Turnover < 0 || d.GatePeak < 0 || d.GateKnife < 0 || d.GateWall < 0 || d.Breadth < 0 || d.Breadth > 1 || (!d.BreadthKnown && d.Breadth != 0) {
		return fmt.Errorf("invalid entry decision fields")
	}
	for _, id := range []string{d.PolicyID, d.PolicyContextID, d.ExperienceModelID} {
		if id != "" && !validEntryHash(id) {
			return fmt.Errorf("invalid entry policy identity")
		}
	}
	for _, id := range []string{d.AIRecommendationID, d.AIForecastID, d.AI2ObservationID} {
		if id != "" && !validEntryHash(id) {
			return fmt.Errorf("invalid entry AI observation identity")
		}
	}
	values := []float64{d.ReferencePrice, d.Score, d.Vol, d.RVOL, d.Drop, d.VWAP, d.VWAPPct, d.Turnover, d.Breadth}
	values = append(values, d.Ind...)
	values = append(values, d.Strats...)
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("nonfinite entry decision")
		}
	}
	id, err := entryDecisionDigest(*d)
	if err != nil || !validEntryHash(d.ID) || id != d.ID {
		return fmt.Errorf("entry decision digest mismatch")
	}
	return nil
}

// ValidateRecordedDecision verifies consistency when a versioned record exists.
// Legacy standalone `snapshot` labels are not upgraded or authenticated here.
func ValidateRecordedDecision(t Trade) error {
	if t.EntryDecision == nil {
		return nil
	}
	d := t.EntryDecision
	if err := d.Validate(); err != nil {
		return err
	}
	entry, err := time.Parse(time.RFC3339Nano, t.EntryTime)
	if err != nil || d.At.After(entry) || d.Ticker != t.Ticker || d.Buy == t.IsShort || t.PolicyID != d.PolicyID || t.PolicyContextID != d.PolicyContextID || t.ProfileVersion != d.PolicyVersion {
		return fmt.Errorf("entry decision does not match trade identity or time")
	}
	if t.EntryDecisionIssue != "" {
		return fmt.Errorf("entry decision issue: %s", t.EntryDecisionIssue)
	}
	if t.ContextSource != "snapshot" || t.Score != d.Score || t.Vol != d.Vol || t.Regime != d.Regime || t.Strategy != d.Strategy || t.EntryRvol != d.RVOL || t.EntryDrop != d.Drop || t.EntryVwap != d.VWAP || t.EntryVwapPct != d.VWAPPct || t.EntryTurnover != d.Turnover || t.EntryBreadth != d.Breadth || t.EntryTrendOK != d.TrendOK || t.EntryHTFOK != d.HTFOK || t.EntryHTFDown != d.HTFDown || t.EntryGatePeak != d.GatePeak || t.EntryGateKnife != d.GateKnife || t.EntryGateWall != d.GateWall || !reflect.DeepEqual(t.Ind, d.Ind) || !reflect.DeepEqual(t.EntryStrats, d.Strats) {
		return fmt.Errorf("trade features differ from original decision")
	}
	return nil
}

func DecisionTime(t Trade) time.Time {
	if t.EntryDecision != nil {
		return t.EntryDecision.At
	}
	at, _ := time.Parse(time.RFC3339Nano, t.EntryTime)
	return at
}
