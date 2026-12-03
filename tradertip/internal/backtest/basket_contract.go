package backtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/strictjson"
)

const BasketResearchSchema = "basket-research-execution-profile-v1"

// This immutable declaration binds scenario inputs. It is not a publication,
// source/binary attestation, statistical result, or broker authorization.
type BasketResearchProfile struct {
	artifact string
	info     BasketResearchInfo
}

type BasketResearchInfo struct {
	AttemptID, DeclaredCodeID                                                  string `json:",omitempty"`
	Schema, Mode, Model, ID, ConfigID, DataID, StrategyID, SignalID            string
	BindingsConsistent, CodeIndependentlyAttested, SourceIndependentlyAttested bool
	EconomicsValidated, ExecutionAuthorized, LiveAuthorized                    bool
}

type basketResearchDocument struct {
	Schema, Mode, Model                    string
	ConfigID, DataID, StrategyID, SignalID string
	Parameters, Strategy                   json.RawMessage
}

func basketDigest(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func basketValidDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == sha256.Size && hex.EncodeToString(b) == s
}

func (s *BasketResearchProfile) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.artifact)
}
func (s *BasketResearchProfile) Info() BasketResearchInfo {
	if s == nil {
		return BasketResearchInfo{Schema: BasketResearchSchema, Mode: "BACKTEST"}
	}
	return s.info
}

func basketResearchParameters(p BasketParams) ([]byte, error) {
	if reason := basketReversalConfigurationFailure(p); reason != "" {
		return nil, fmt.Errorf("%s", reason)
	}
	p.Signals = nil
	p.ResearchProfile = nil
	p.RequireResearchProfile = false
	if p.Liquidity == nil {
		return nil, fmt.Errorf("research execution model declaration required")
	}
	if !p.EntryJournal {
		return nil, fmt.Errorf("research execution journal required")
	}
	if !p.RequireMetadataCoverage {
		return nil, fmt.Errorf("research declared metadata coverage required")
	}
	if p.Intraday && (!p.RequireSessionCalendar || p.SessionCalendar == nil) {
		return nil, fmt.Errorf("checked intraday research requires an explicit session calendar")
	}
	for i, v := range []float64{p.Risk.PerTradeRisk, p.Risk.MaxPosShare, p.Risk.MaxDailyLoss, p.Risk.MaxDrawdown} {
		if !finiteBasketValue(v) || v <= 0 || v > 1 || (i >= 2 && v >= 1) {
			return nil, fmt.Errorf("research position/trade/daily/drawdown limits required")
		}
	}
	if p.MaxPositions <= 0 || !finiteBasketValue(p.MinStopPct) || p.MinStopPct <= 0 || p.MinStopPct >= 1 {
		return nil, fmt.Errorf("research position count and stop declaration required")
	}
	if p.Short || p.Leverage > 1 || p.Risk.ShortLeverage > 1 {
		return nil, fmt.Errorf("checked research supports cash-funded long scenarios only")
	}
	if p.EntryPolicy != nil {
		base := p
		base.EntryPolicy = nil
		parameters, e := basketResearchParameters(base)
		if e != nil || basketDigest(parameters) != p.EntryPolicy.doc.BaselineConfigID {
			return nil, fmt.Errorf("entry policy differs from frozen baseline configuration")
		}
	}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > 1<<20 {
		return nil, fmt.Errorf("invalid or oversized research parameters")
	}
	return raw, nil
}

func RegisterBasketResearch(ind interface{}, stocks []BasketStock, p BasketParams) (*BasketResearchProfile, error) {
	p.RequireResearchProfile = false
	p.ResearchProfile = nil
	if a := ValidateBasketInputs(stocks, p); a.FatalCount > 0 {
		return nil, fmt.Errorf("%s", a.RejectionReason())
	} else if a.Rows == 0 {
		return nil, fmt.Errorf("research source history required")
	}
	parameters, err := basketResearchParameters(p)
	if err != nil {
		return nil, err
	}
	definer, ok := ind.(interface{ ResearchDefinition() ([]byte, error) })
	if !ok {
		return nil, fmt.Errorf("research strategy definition adapter required")
	}
	definition, err := definer.ResearchDefinition()
	if err != nil || len(definition) == 0 || len(definition) > 1<<20 || strictjson.Check(definition) != nil || !json.Valid(definition) {
		return nil, fmt.Errorf("research strategy definition rejected")
	}
	var compact bytes.Buffer
	if json.Compact(&compact, definition) != nil {
		return nil, fmt.Errorf("invalid strategy definition")
	}
	definition = compact.Bytes()
	for _, s := range stocks {
		if len(s.AI) > 0 || len(s.NetForecasts) > 0 {
			return nil, fmt.Errorf("research AI observation provenance adapter required")
		}
	}
	if p.Signals != nil {
		if reason := signalCacheStrategyFailure(ind, p.Signals); reason != "" {
			return nil, fmt.Errorf("%s", reason)
		}
	}
	doc := basketResearchDocument{Schema: BasketResearchSchema, Mode: "BACKTEST", Model: basketDeclaredLiquidityModel(p.Liquidity),
		ConfigID: basketDigest(parameters), DataID: signalCacheDataID(stocks), StrategyID: basketDigest(definition), Parameters: parameters, Strategy: append([]byte(nil), definition...)}
	if p.Signals != nil {
		raw, err := json.Marshal(p.Signals.Binding)
		if err != nil {
			return nil, err
		}
		doc.SignalID = basketDigest(raw)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return ParseBasketResearchProfile(raw)
}

func ParseBasketResearchProfile(raw []byte) (*BasketResearchProfile, error) {
	if len(raw) == 0 || len(raw) > 3<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid research profile")
	}
	var doc basketResearchDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil || doc.Schema != BasketResearchSchema || doc.Mode != "BACKTEST" || (doc.Model != basketLiquidityModel && doc.Model != basketParticipationModel && doc.Model != basketClockModel) || !basketValidDigest(doc.DataID) ||
		(doc.SignalID != "" && !basketValidDigest(doc.SignalID)) || doc.ConfigID != basketDigest(doc.Parameters) || doc.StrategyID != basketDigest(doc.Strategy) || strictjson.Check(doc.Strategy) != nil {
		return nil, fmt.Errorf("research profile identity/schema mismatch")
	}
	var p BasketParams
	decoder := json.NewDecoder(bytes.NewReader(doc.Parameters))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&p) != nil {
		return nil, fmt.Errorf("research parameters rejected")
	}
	if doc.Model != basketDeclaredLiquidityModel(p.Liquidity) {
		return nil, fmt.Errorf("research model and participation period differ")
	}
	// Parsing validates configuration fields, not absent source observations.
	// Real metadata coverage is mandatory when Register/check bind the tape.
	validationParams := p
	validationParams.RequireMetadataCoverage = false
	if a := ValidateBasketInputs(nil, validationParams); a.FatalCount > 0 {
		return nil, fmt.Errorf("invalid research parameters: %s", a.RejectionReason())
	}
	parameters, err := basketResearchParameters(p)
	if err != nil || !bytes.Equal(parameters, doc.Parameters) {
		return nil, fmt.Errorf("research parameters are not canonical or complete")
	}
	canonical, err := json.Marshal(doc)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("noncanonical research profile")
	}
	return &BasketResearchProfile{artifact: string(raw), info: BasketResearchInfo{Schema: doc.Schema, Mode: doc.Mode, Model: doc.Model, ID: basketDigest(raw),
		ConfigID: doc.ConfigID, DataID: doc.DataID, StrategyID: doc.StrategyID, SignalID: doc.SignalID}}, nil
}

func checkBasketResearch(ind interface{}, stocks []BasketStock, p BasketParams) (*BasketResearchInfo, error) {
	if p.ResearchProfile == nil {
		return nil, fmt.Errorf("registered research execution profile required")
	}
	expected, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(expected.Artifact(), p.ResearchProfile.Artifact()) {
		return nil, fmt.Errorf("research profile differs from current data/parameters/strategy/signals")
	}
	i := expected.Info()
	i.BindingsConsistent = true
	return &i, nil
}

// RejectBasketResearch preserves a failure without running a strategy or broker.
func RejectBasketResearch(p BasketParams, reason string) *BasketResult {
	a := BasketInputAudit{Status: "REJECTED", FailureCodes: map[string]int{}, ObservationCodes: map[string]int{}, ResearchIssue: reason}
	a.note("", -1, "research_profile_rejected", true)
	r := rejectedBasketInputs(p.Initial, a)
	if !finiteBasketValue(p.Initial) || p.Initial <= 0 {
		r.Cash = 0
	}
	r.LiquidityExecution = newBasketLiquidityAudit(p.Liquidity)
	return r
}

// Marked equity, not individual-trade returns. A latched peak drawdown never
// resets at a session rollover or price recovery; reductions remain available.
type BasketRiskAudit struct {
	MaximumDrawdownLimit, PeakEquity, ObservedDrawdown float64
	DrawdownHalted                                     bool
	FirstHaltAt                                        time.Time
}

func validateBasketDrawdown(a *BasketInputAudit, p BasketParams) {
	if math.IsNaN(p.Risk.MaxDrawdown) || math.IsInf(p.Risk.MaxDrawdown, 0) || p.Risk.MaxDrawdown < 0 || p.Risk.MaxDrawdown >= 1 {
		a.note("", -1, "invalid_peak_drawdown_limit", true)
	}
}
