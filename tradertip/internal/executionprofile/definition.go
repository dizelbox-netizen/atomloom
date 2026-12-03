package executionprofile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/execution"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/model"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

const DefinitionSchema = "execution-definition-v1"
const DefinitionScope = "parameters_and_frozen_models"

// These are actual Cycle inputs that the engine's configuration alone omits.
// Universe order is retained because equal-priority decisions can depend on it.
type Pipeline struct {
	IntervalMinutes int      `json:"intervalMinutes"`
	HistoryDays     int      `json:"historyDays"`
	BuyBuffer       float64  `json:"buyBuffer"`
	SellBuffer      float64  `json:"sellBuffer"`
	Universe        []string `json:"universe"`
}
type definitionComponent struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	Artifact string `json:"artifact,omitempty"`
}
type definitionDocument struct {
	Schema     string                `json:"schema"`
	Scope      string                `json:"scope"`
	Strategy   string                `json:"strategy"`
	Pipeline   Pipeline              `json:"pipeline"`
	Components []definitionComponent `json:"components"`
}
type Definition struct {
	raw, id          string
	configuration    string
	adaptiveRules    string
	components       []Component
	providers        []string
	aiParameters     *aistrat.ParametersSnapshot
	behavior         *behavior.ParametersSnapshot
	experience       model.SnapshotInfo
	riskConfig       risk.Config
	interval         int
	universe         []string
	technicalOnly    []string
	aiRecommendation bool
	aiForecast       bool
	ai2Module        bool
	ai2Forecast      bool
	ai2Runtime       *ai2runtime.Snapshot
}
type DefinitionInfo struct {
	Available           bool        `json:"available"`
	ID                  string      `json:"id,omitempty"`
	Schema              string      `json:"schema"`
	Scope               string      `json:"scope"`
	Components          []Component `json:"components"`
	ProviderComponents  []string    `json:"providerComponents,omitempty"`
	MissingBindings     []string    `json:"missingBindings"`
	FullProfileReady    bool        `json:"fullProfileReady"`
	ExecutionAuthorized bool        `json:"executionAuthorized"`
	LiveAuthorized      bool        `json:"liveAuthorized"`
}

func checkPipeline(p Pipeline) error {
	if p.IntervalMinutes <= 0 || p.HistoryDays <= 0 || len(p.Universe) == 0 || len(p.Universe) > 8192 || math.IsNaN(p.BuyBuffer) || math.IsInf(p.BuyBuffer, 0) || math.IsNaN(p.SellBuffer) || math.IsInf(p.SellBuffer, 0) {
		return fmt.Errorf("complete finite market pipeline required")
	}
	seen := map[string]bool{}
	for _, name := range p.Universe {
		if strings.TrimSpace(name) == "" || len(name) > 128 || seen[name] {
			return fmt.Errorf("invalid or duplicate universe member")
		}
		seen[name] = true
	}
	return nil
}

func typedFields(raw []byte, target any) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return fmt.Errorf("required configuration object absent")
	}
	typ := reflect.TypeOf(target).Elem()
	if len(fields) != typ.NumField() {
		return fmt.Errorf("configuration field contract incomplete")
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		value, ok := fields[field.Name]
		if !ok {
			return fmt.Errorf("missing configuration field")
		}
		if field.Type.Kind() != reflect.Slice && field.Type.Kind() != reflect.Map && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("unknown configuration scalar")
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(target)
}

type definitionConfig struct {
	flags map[string]bool
	risk  risk.Config
}

func definitionConfiguration(raw []byte) (*definitionConfig, error) {
	flags, err := configuration(raw)
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return nil, fmt.Errorf("configuration object required")
	}
	keys := strings.Fields("schema engine regimeSizing ownerControls safetyLatches configuredComponents risk costs intraday activeRules declaredRules declaredProactiveConfig activeProactiveConfig behaviorPassports behaviorPolicy aiResearchConfig observerContract intradayPolicy fieldRoles")
	if len(doc) != len(keys) {
		return nil, fmt.Errorf("full configuration capture required")
	}
	for _, key := range keys {
		if _, ok := doc[key]; !ok {
			return nil, fmt.Errorf("configuration capture omits required bindings")
		}
	}
	var engine map[string]json.RawMessage
	var roles map[string]string
	if json.Unmarshal(doc["engine"], &engine) != nil || len(engine) == 0 || json.Unmarshal(doc["fieldRoles"], &roles) != nil || len(roles) == 0 {
		return nil, fmt.Errorf("engine parameter classification required")
	}
	parameters := 0
	for name, role := range roles {
		switch role {
		case "parameter":
			parameters++
			if _, ok := engine[name]; !ok {
				return nil, fmt.Errorf("classified parameter missing")
			}
		case "runtime_input", "dependency", "observer":
			if _, ok := engine[name]; ok {
				return nil, fmt.Errorf("runtime service mixed into parameters")
			}
		default:
			return nil, fmt.Errorf("unclassified engine field")
		}
	}
	if parameters != len(engine) {
		return nil, fmt.Errorf("unknown engine parameter")
	}
	owner, err := booleanDeclarations(doc["ownerControls"])
	if err != nil || len(owner) != 2 {
		return nil, fmt.Errorf("explicit owner controls required")
	}
	if _, ok := owner["manual"]; !ok {
		return nil, fmt.Errorf("owner mode missing")
	}
	if _, ok := owner["short"]; !ok {
		return nil, fmt.Errorf("owner side control missing")
	}
	var riskCfg risk.Config
	var costs execution.CostModel
	if typedFields(doc["risk"], &riskCfg) != nil || typedFields(doc["costs"], &costs) != nil {
		return nil, fmt.Errorf("complete owner risk and cost parameters required")
	}
	if _, err := booleanDeclarations([]byte(`{"value":` + string(doc["regimeSizing"]) + `}`)); err != nil {
		return nil, fmt.Errorf("explicit regime sizing control required")
	}
	return &definitionConfig{flags: flags, risk: riskCfg}, nil
}

// CaptureDefinition projects a complete supported capture into parameters and
// frozen models. It is not a code/data attestation or a trading release.
func CaptureDefinition(source *Snapshot, indicators *strategy.DefinitionSnapshot, pipeline Pipeline) (*Definition, error) {
	if source == nil || indicators == nil {
		return nil, fmt.Errorf("component and strategy captures required")
	}
	if _, err := indicators.RequiredProviderComponents(); err != nil {
		return nil, err
	}
	doc := definitionDocument{Schema: DefinitionSchema, Scope: DefinitionScope, Strategy: string(indicators.Artifact()), Pipeline: pipeline, Components: []definitionComponent{}}
	var currentAI2 *ai2runtime.Snapshot
	for _, part := range source.components {
		item := definitionComponent{Name: part.Name, State: part.State}
		if part.State == "DISABLED" {
			doc.Components = append(doc.Components, item)
			continue
		}
		if part.State != "CAPTURED" {
			return nil, fmt.Errorf("required definition component unavailable: %s", part.Name)
		}
		raw := []byte(part.Artifact)
		switch part.Name {
		case "proactive":
			state, err := boundProactiveRuntime([]byte(source.components[0].Artifact), raw)
			if err != nil {
				return nil, err
			}
			item.Artifact = string(state.Rules().Artifact())
		case "ai2":
			state, err := ai2runtime.Parse(raw)
			if err != nil {
				return nil, err
			}
			item.Artifact = string(state.Rules().Artifact())
			currentAI2 = state
		case "forecastBuffer":
			state, err := forecastbuffer.Parse(raw)
			if err != nil {
				return nil, err
			}
			item.Artifact = string(state.Rules().Artifact())
		case "behavior":
			if source.behaviorParameters == nil {
				return nil, fmt.Errorf("verified behavior parameters missing")
			}
			item.Artifact = string(source.behaviorParameters.Artifact())
		case "configuration", "experienceModel", "ai":
			item.Artifact = part.Artifact
		case "tuning":
			view, err := tune.ParseExecutionSnapshot(raw)
			if err != nil {
				return nil, err
			}
			rule, err := view.RuleDefinition()
			if err != nil {
				return nil, err
			}
			item.Artifact = string(rule.Artifact())
		case "adaptive":
			view, err := adaptation.Parse(raw)
			if err != nil {
				return nil, err
			}
			rule, err := view.RuleDefinition()
			if err != nil {
				return nil, err
			}
			item.Artifact = string(rule.Artifact())
		default:
			return nil, fmt.Errorf("definition adapter unavailable")
		}
		doc.Components = append(doc.Components, item)
	}
	definition, err := encodeDefinition(doc, source.behaviorParameters)
	if err == nil {
		definition.ai2Runtime = currentAI2
	}
	return definition, err
}

func encodeDefinition(doc definitionDocument, capturedBehavior *behavior.ParametersSnapshot) (*Definition, error) {
	if doc.Schema != DefinitionSchema || doc.Scope != DefinitionScope || len(doc.Components) != len(orderedComponents) {
		return nil, fmt.Errorf("invalid definition schema")
	}
	indicators, err := strategy.ParseDefinition([]byte(doc.Strategy))
	if err != nil {
		return nil, fmt.Errorf("complete supported strategy parameters required")
	}
	required, err := indicators.RequiredProviderComponents()
	if err != nil {
		return nil, err
	}
	if err := checkPipeline(doc.Pipeline); err != nil {
		return nil, err
	}
	config, err := definitionConfiguration([]byte(doc.Components[0].Artifact))
	if err != nil {
		return nil, err
	}
	for _, name := range required {
		if !config.flags[name] {
			return nil, fmt.Errorf("selected external provider lacks required component: %s", name)
		}
	}
	parts := make([]Component, 0, len(orderedComponents))
	var aiParameters *aistrat.ParametersSnapshot
	var behaviorParameters *behavior.ParametersSnapshot
	var experienceModel model.SnapshotInfo
	var adaptiveRules string
	for i, name := range orderedComponents {
		part := doc.Components[i]
		if part.Name != name {
			return nil, fmt.Errorf("definition component order mismatch")
		}
		metadata := Component{Name: name, State: part.State}
		if name != "configuration" && !config.flags[name] {
			if part.State != "DISABLED" || part.Artifact != "" {
				return nil, fmt.Errorf("disabled definition dependency supplied")
			}
			parts = append(parts, metadata)
			continue
		}
		if part.State != "CAPTURED" || part.Artifact == "" {
			return nil, fmt.Errorf("definition dependency missing")
		}
		raw := []byte(part.Artifact)
		switch name {
		case "proactive":
			if _, err := boundProactiveRules([]byte(doc.Components[0].Artifact), raw); err != nil {
				return nil, err
			}
		case "ai2":
			if _, err := ai2runtime.ParseRules(raw); err != nil {
				return nil, err
			}
		case "forecastBuffer":
			if _, err := forecastbuffer.ParseRules(raw); err != nil {
				return nil, err
			}
		case "behavior":
			if capturedBehavior == nil {
				behaviorParameters, err = boundBehaviorParameters([]byte(doc.Components[0].Artifact), raw)
				if err != nil {
					return nil, err
				}
			} else {
				behaviorParameters = capturedBehavior
			}
		case "ai":
			var err error
			if aiParameters, err = boundAIParameters([]byte(doc.Components[0].Artifact), raw); err != nil {
				return nil, err
			}
		case "configuration":
		case "experienceModel":
			experienceModel, err = model.InspectSnapshot(raw)
			if err != nil {
				return nil, err
			}
		case "tuning":
			if _, err := tune.ParseRuleDefinition(raw); err != nil {
				return nil, err
			}
		case "adaptive":
			if _, err := adaptation.ParseRuleDefinition(raw); err != nil {
				return nil, err
			}
			adaptiveRules = part.Artifact
		default:
			return nil, fmt.Errorf("required definition adapter unsupported")
		}
		metadata.ID, metadata.Bytes = hash(raw), len(raw)
		parts = append(parts, metadata)
	}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > MaxBytes {
		return nil, fmt.Errorf("definition over budget")
	}
	var technicalOnly []string
	if info := indicators.Info(); !info.ExternalBindingsRequired {
		technicalOnly = info.Names
	}
	return &Definition{
		raw: string(raw), id: hash(raw), components: parts, providers: required,
		configuration: doc.Components[0].Artifact, adaptiveRules: adaptiveRules,
		riskConfig:   config.risk,
		aiParameters: aiParameters, behavior: behaviorParameters, experience: experienceModel, interval: doc.Pipeline.IntervalMinutes,
		universe: slices.Clone(doc.Pipeline.Universe), technicalOnly: technicalOnly, aiRecommendation: indicators.DeclaresAIRecommendation(),
		aiForecast: indicators.DeclaresAIForecast(),
		ai2Module:  indicators.DeclaresAI2(strategy.AI2StrategyName), ai2Forecast: indicators.DeclaresAI2(strategy.AI2ProgName),
	}, nil
}

// TechnicalOnly returns the selected candle strategies when no external signal
// source participates in the verified strategy definition.
func (d *Definition) TechnicalOnly() []string { return slices.Clone(d.technicalOnly) }

func (d *Definition) IntervalMinutes() int { return d.interval }
func (d *Definition) Universe() []string   { return slices.Clone(d.universe) }

// PresetInputs returns the configuration and adaptive rules bound to the definition.
func (d *Definition) PresetInputs() (configuration, adaptive []byte) {
	return []byte(d.configuration), []byte(d.adaptiveRules)
}

// RiskConfig returns the verified risk parameters for an independent replay.
func (d *Definition) RiskConfig() risk.Config {
	config := d.riskConfig
	config.Blackouts = slices.Clone(config.Blackouts)
	return config
}

func (d *Definition) CheckCurrentAI2(ticker string, at time.Time, rulesID, releaseID, recordID string, module, forecast bool) error {
	if d == nil || d.ai2Runtime == nil || (module && !d.ai2Module) || (forecast && !d.ai2Forecast) || d.ai2Runtime.Rules().ID() != rulesID {
		return fmt.Errorf("источник ИИ2 не совпадает с проверенным профилем")
	}
	return d.CheckCurrentAI2Release(ticker, at, releaseID, recordID)
}

func (d *Definition) CheckCurrentAI2Release(ticker string, at time.Time, releaseID, recordID string) error {
	if d == nil || d.ai2Runtime == nil || releaseID == "" {
		return fmt.Errorf("допуск исходной публикации ИИ2 отсутствует")
	}
	state, err := d.ai2Runtime.At(ticker, at)
	if err != nil || !state.CandidateEligible || state.Uncertain || state.ReleaseID != releaseID || (recordID != "" && state.RecordSHA256 != recordID) {
		return fmt.Errorf("публикация ИИ2 или её допуск изменились после решения")
	}
	return nil
}

func (d *Definition) ExperienceModel() model.SnapshotInfo {
	if d == nil {
		return model.SnapshotInfo{}
	}
	return d.experience
}

func (d *Definition) UsesMarket(ticker string, interval int) bool {
	return d != nil && d.interval == interval && slices.Contains(d.universe, ticker)
}

func (d *Definition) CheckBehaviorEvidence(ticker string, evidence *trades.EntryBehavior, at time.Time) error {
	if d == nil || d.behavior == nil || evidence == nil || evidence.ValidateAt(ticker, at) != nil {
		return fmt.Errorf("не подтверждён контекст поведения для проверенного профиля")
	}
	if !d.UsesMarket(ticker, evidence.IntervalMinutes) {
		return fmt.Errorf("бумага или интервал свечей вне проверенного профиля")
	}
	if d.behavior.PassportID(ticker) != evidence.PassportID {
		return fmt.Errorf("паспорт бумаги отличается от проверенного профиля")
	}
	ctx := behavior.DayCtx{GapPct: evidence.GapPct, Streak: evidence.Streak, DDPct: evidence.DDPct}
	prior, err := d.behavior.PriorAt(ticker, ctx, evidence.At)
	if err != nil || prior.MinScoreAdd != evidence.MinScoreAdd || prior.VetoLong != evidence.VetoLong || prior.VetoShort != evidence.VetoShort || prior.Why != evidence.Why {
		return fmt.Errorf("правило поведения отличается от проверенного профиля")
	}
	return nil
}

func (d *Definition) CheckForecastParameters(p *aistrat.ParametersSnapshot, ticker string) error {
	if d == nil || !d.aiForecast || d.aiParameters == nil {
		return fmt.Errorf("candidate does not bind a native forecast source")
	}
	return d.aiParameters.CheckForecastParameters(p, ticker)
}

func (d *Definition) RequiresForecastObservation() bool {
	return d != nil && d.aiForecast
}

func (d *Definition) RequiresAIRecommendationObservation() bool {
	return d != nil && d.aiRecommendation
}

func (d *Definition) CheckAuxiliaryAIInputs(o *aistrat.RecommendationObservation, cfg aistrat.Config, ticker string, stat aistrat.TickerAccStat, present bool) error {
	if d == nil || d.aiParameters == nil {
		return fmt.Errorf("candidate has no captured auxiliary AI component")
	}
	if !bytes.Equal(d.aiParameters.ConfigurationArtifact(), (aistrat.TradeInputs{Config: cfg}).ConfigurationArtifact()) {
		return fmt.Errorf("auxiliary AI configuration differs from definition")
	}
	if o != nil {
		if err := d.aiParameters.CheckRecommendationObservation(o); err != nil {
			return err
		}
	}
	return d.aiParameters.CheckTradeAccuracy(ticker, stat, present)
}

// Match only the original classifier and configuration used by this native
// source. This does not verify the rest of a Cycle or confer release authority.
func (d *Definition) CheckAIRecommendationObservation(o *aistrat.RecommendationObservation) error {
	if d == nil || !d.aiRecommendation || d.aiParameters == nil {
		return fmt.Errorf("candidate does not bind a native AI recommendation source")
	}
	return d.aiParameters.CheckRecommendationObservation(o)
}
func ParseDefinition(raw []byte) (*Definition, error) {
	if len(raw) == 0 || len(raw) > MaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid definition artifact")
	}
	var doc definitionDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil {
		return nil, fmt.Errorf("invalid definition fields")
	}
	definition, err := encodeDefinition(doc, nil)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(definition.Artifact(), raw) {
		return nil, fmt.Errorf("noncanonical or incomplete definition")
	}
	return definition, nil
}
func (d *Definition) Artifact() []byte {
	if d == nil {
		return nil
	}
	return []byte(d.raw)
}
func (d *Definition) Info() DefinitionInfo {
	i := DefinitionInfo{Schema: DefinitionSchema, Scope: DefinitionScope, Components: []Component{}, MissingBindings: []string{"verified_code_identity", "compiled_binary_binding", "data_provenance", "independent_evaluation", "full_profile_publisher"}}
	if d == nil {
		return i
	}
	i.Available, i.ID = true, d.id
	i.Components = append(i.Components, d.components...)
	i.ProviderComponents = append(i.ProviderComponents, d.providers...)
	if len(d.providers) > 0 {
		i.MissingBindings = append(i.MissingBindings, "consumed_provider_observations")
	}
	return i
}
