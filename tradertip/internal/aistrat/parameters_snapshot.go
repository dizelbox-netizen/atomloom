package aistrat

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

// v2 uses central model paths without scenario noise/detrending, compounds
// network simple returns correctly, and cannot replay v1's stochastic semantics.
const ParametersSchema = "ai-parameters-v2"
const ParametersMaxBytes = 64 << 20

var ErrParametersBusy = errors.New("AI parameter capture busy")

type parameterDocument struct {
	Schema             string                     `json:"schema"`
	Scope              string                     `json:"scope"`
	Config             json.RawMessage            `json:"config"`
	Strategies         string                     `json:"strategies"`
	Classifier         string                     `json:"classifier"`
	Present            map[string]bool            `json:"present"`
	Network            *fnet                      `json:"network"`
	NetworkCalibration *fCalibStore               `json:"networkCalibration"`
	ShapeCalibration   *fCalibStore               `json:"shapeCalibration"`
	Shapes             map[string]*parameterShape `json:"shapes"`
	Accuracy           map[string]TickerAccStat   `json:"accuracy"`
}

// ParametersSnapshot has no training, persistence, broker or publication API.
// All numeric parameter families are captured; mutable observations stay out.
type ParametersSnapshot struct {
	id, raw  string
	document parameterDocument
	config   Config
	core     *ModelSnapshot
	shapes   map[string]*shapeProfile
	missing  []string
}
type ParametersInfo struct {
	Available                bool     `json:"available"`
	ID                       string   `json:"id,omitempty"`
	Schema                   string   `json:"schema"`
	Scope                    string   `json:"scope"`
	CompleteParameterCapture bool     `json:"completeParameterCapture"`
	ClassifierID             string   `json:"classifierID,omitempty"`
	ClassifierTrained        bool     `json:"classifierTrained"`
	NetworkPresent           bool     `json:"networkPresent"`
	ShapeProfiles            int      `json:"shapeProfiles"`
	AccuracyTickers          int      `json:"accuracyTickers"`
	MissingBindings          []string `json:"missingBindings"`
	FullStrategyReady        bool     `json:"fullStrategyReady"`
	ExecutionAuthorized      bool     `json:"executionAuthorized"`
	LiveAuthorized           bool     `json:"liveAuthorized"`
}

func cloneCalibration(c *fCalibStore) *fCalibStore {
	if c == nil {
		return nil
	}
	out := &fCalibStore{Fit: cloneShapeCalibrationFit(c.Fit), NetworkFit: cloneNetworkCalibrationFit(c.NetworkFit), Basis: c.Basis, Step: c.Step, Per: map[string][24]float64{}}
	for key, value := range c.Per {
		out.Per[key] = value
	}
	return out
}
func (s *AIStrategy) SnapshotParameters() (*ParametersSnapshot, error) {
	if s == nil {
		return nil, fmt.Errorf("AI source absent")
	}
	if err := checkParameterContracts(); err != nil {
		return nil, err
	}
	var cfg Config
	var work *TradingModel
	var doc parameterDocument
	err := func() error {
		if !s.mu.TryRLock() {
			return ErrParametersBusy
		}
		defer s.mu.RUnlock()
		if !s.forecastMu.TryRLock() {
			return ErrParametersBusy
		}
		defer s.forecastMu.RUnlock()
		if s.forecastStoreError != "" {
			return fmt.Errorf("AI forecast storage unavailable")
		}
		if !s.shapesLock.TryRLock() {
			return ErrParametersBusy
		}
		defer s.shapesLock.RUnlock()
		if s.shapeHistoryError != "" {
			return fmt.Errorf("AI shape history unavailable")
		}
		if s.mdl == nil || s.stratSetVal == nil {
			return fmt.Errorf("required AI dependency absent")
		}
		if !s.mdl.mu.TryRLock() {
			return ErrParametersBusy
		}
		defer s.mdl.mu.RUnlock()
		if s.accStore != nil {
			if !s.accStore.mu.TryRLock() {
				return ErrParametersBusy
			}
			defer s.accStore.mu.RUnlock()
			if err := s.accStore.integrityError(); err != nil {
				return err
			}
		}
		cfg = s.cfg.Clone()
		ind, err := s.stratSetVal.SnapshotDefinition()
		if errors.Is(err, strategy.ErrDefinitionBusy) {
			return ErrParametersBusy
		}
		if err != nil {
			return err
		}
		if ind.Info().ExternalBindingsRequired {
			return fmt.Errorf("internal AI indicators contain external providers")
		}
		m := s.mdl
		work = &TradingModel{buyTrees: append([]*gbNode(nil), m.buyTrees...), sellTrees: append([]*gbNode(nil), m.sellTrees...), buyBase: m.buyBase, sellBase: m.sellBase, cfg: m.cfg, nFeatures: m.nFeatures, featureSchema: m.featureSchema, fit: cloneFit(m.fit), names: append([]string(nil), m.names...), trained: m.trained, calibT: m.calibT}
		doc = parameterDocument{Schema: ParametersSchema, Scope: "all_in_memory_parameters", Strategies: string(ind.Artifact()), Present: map[string]bool{"network": s.fnet != nil, "networkCalibration": s.fCalib != nil, "shapeCalibration": s.sCalib != nil, "accuracy": s.accStore != nil}, Shapes: map[string]*parameterShape{}}
		if s.fnet != nil {
			net := *s.fnet
			doc.Network = &net
		}
		if len(s.shapes) > 4096 {
			return fmt.Errorf("shape universe exceeds budget")
		}
		doc.NetworkCalibration, doc.ShapeCalibration = cloneCalibration(s.fCalib), cloneCalibration(s.sCalib)
		for ticker, shape := range s.shapes {
			if len(shapeTicker(ticker)) == 0 {
				return fmt.Errorf("invalid shape key")
			}
			item, err := captureParameterShape(shape)
			if err != nil {
				return err
			}
			doc.Shapes[ticker] = item
		}
		if s.accStore != nil {
			doc.Accuracy = map[string]TickerAccStat{}
			for ticker, v := range s.accStore.stats {
				doc.Accuracy[ticker] = v
			}
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}
	core, err := snapshotModel(work)
	if err != nil {
		return nil, err
	}
	doc.Classifier = string(core.Artifact())
	doc.Config, err = parameterConfigJSON(cfg)
	if err != nil {
		return nil, err
	}
	return encodeParameters(doc)
}
func shapeTicker(name string) string {
	if len(name) > 128 || strings.TrimSpace(name) != name {
		return ""
	}
	return name
}
func encodeParameters(doc parameterDocument) (*ParametersSnapshot, error) {
	if err := checkParameterContracts(); err != nil {
		return nil, err
	}
	if doc.Schema != ParametersSchema || doc.Scope != "all_in_memory_parameters" || doc.Shapes == nil || len(doc.Shapes) > 4096 || len(doc.Accuracy) > 10000 || len(doc.Present) != 4 {
		return nil, fmt.Errorf("invalid AI parameter schema")
	}
	for _, name := range []string{"network", "networkCalibration", "shapeCalibration", "accuracy"} {
		if _, ok := doc.Present[name]; !ok {
			return nil, fmt.Errorf("explicit model-family declarations required")
		}
	}
	if doc.Present["network"] != (doc.Network != nil) || doc.Present["networkCalibration"] != (doc.NetworkCalibration != nil) || doc.Present["shapeCalibration"] != (doc.ShapeCalibration != nil) || doc.Present["accuracy"] != (doc.Accuracy != nil) {
		return nil, fmt.Errorf("inconsistent parameter family presence")
	}
	var cfg Config
	d := json.NewDecoder(bytes.NewReader(doc.Config))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || cfg.AnalysisIntervalMin <= 0 || cfg.AnalysisIntervalMin > 1440 || 1440%cfg.AnalysisIntervalMin != 0 {
		return nil, fmt.Errorf("invalid AI configuration")
	}
	canonical, err := parameterConfigJSON(cfg)
	if err != nil || !bytes.Equal(canonical, doc.Config) {
		return nil, fmt.Errorf("noncanonical or incomplete AI configuration")
	}
	ind, err := strategy.ParseDefinition([]byte(doc.Strategies))
	if err != nil || ind.Info().ExternalBindingsRequired {
		return nil, fmt.Errorf("unsupported AI indicator definition")
	}
	core, err := ParseModelSnapshot([]byte(doc.Classifier))
	if err != nil {
		return nil, err
	}
	if doc.Network != nil {
		if err := doc.Network.Fit.validate(doc.Network); err != nil {
			return nil, err
		}
	}
	for index, c := range []*fCalibStore{doc.NetworkCalibration, doc.ShapeCalibration} {
		if err := checkCalibrationFamily(c, index+1); err != nil {
			return nil, err
		}
		if c == nil {
			continue
		}
		if err := c.Fit.validate(c); err != nil {
			return nil, err
		}
		if err := c.NetworkFit.validate(c); err != nil {
			return nil, err
		}
		if index == 1 && c.Fit != nil && c.Fit.ApplicationSHA256 != shapeConfigurationHash(cfg.Shape) {
			return nil, fmt.Errorf("shape calibration configuration differs")
		}
		if c.Step <= 0 || c.Step > 1440 || 1440%c.Step != 0 || len(c.Per) > 10000 {
			return nil, fmt.Errorf("invalid calibration parameters")
		}
		for key, values := range c.Per {
			if shapeTicker(key) == "" || !finiteVector(values[:], 24, false) {
				return nil, fmt.Errorf("invalid calibration values")
			}
		}
	}
	if err := checkNetworkCalibrationPair(doc.Network, doc.NetworkCalibration); err != nil {
		return nil, err
	}
	for key, shape := range doc.Shapes {
		if shapeTicker(key) == "" {
			return nil, fmt.Errorf("invalid shape ticker")
		}
		if err := validateParameterShape(key, shape); err != nil {
			return nil, err
		}
		if shape.Step != cfg.AnalysisIntervalMin {
			return nil, fmt.Errorf("shape interval differs from configuration")
		}
	}
	for key, v := range doc.Accuracy {
		if shapeTicker(key) == "" || v.Hits < 0 || v.Total < 0 || v.Hits > v.Total {
			return nil, fmt.Errorf("invalid accuracy statistic")
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > ParametersMaxBytes {
		return nil, fmt.Errorf("AI parameters invalid or over byte budget")
	}
	// Own all slices/maps, including the ones supplied by a decoder or producer.
	var owned parameterDocument
	if json.Unmarshal(raw, &owned) != nil {
		return nil, fmt.Errorf("cannot own AI parameters")
	}
	var ownedConfig Config
	if json.Unmarshal(owned.Config, &ownedConfig) != nil {
		return nil, fmt.Errorf("cannot own AI configuration")
	}
	shapes := map[string]*shapeProfile{}
	for key, shape := range owned.Shapes {
		shapes[key] = restoreParameterShape(shape)
	}
	h := sha256.Sum256(raw)
	missing := []string{"verified_code_identity", "compiled_binary_binding", "input_data_provenance", "independent_evaluation", "full_profile_publisher"}
	if core.model.trained && core.model.fit == nil {
		missing = append(missing, "classifier_fit_lineage")
	}
	if owned.Network != nil && owned.Network.Fit == nil {
		missing = append(missing, "forecast_network_fit_lineage")
	}
	if owned.NetworkCalibration != nil && len(owned.NetworkCalibration.Per) > 0 && owned.NetworkCalibration.NetworkFit == nil {
		missing = append(missing, "network_calibration_lineage")
	}
	if owned.ShapeCalibration != nil && len(owned.ShapeCalibration.Per) > 0 && owned.ShapeCalibration.Fit == nil {
		missing = append(missing, "shape_calibration_lineage")
	}
	if len(owned.Shapes) > 0 {
		missing = append(missing, "shape_training_provenance")
	}
	if len(owned.Accuracy) > 0 {
		missing = append(missing, "accuracy_training_lineage")
	}
	return &ParametersSnapshot{id: hex.EncodeToString(h[:]), raw: string(raw), document: owned, config: ownedConfig, core: core, shapes: shapes, missing: missing}, nil
}
func ParseParameters(raw []byte) (*ParametersSnapshot, error) {
	if len(raw) == 0 || len(raw) > ParametersMaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid AI parameter artifact")
	}
	var doc parameterDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil {
		return nil, fmt.Errorf("unknown AI parameter fields")
	}
	s, err := encodeParameters(doc)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(s.Artifact(), raw) {
		return nil, fmt.Errorf("noncanonical or incomplete AI parameters")
	}
	return s, nil
}
func (s *ParametersSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *ParametersSnapshot) Info() ParametersInfo {
	info := ParametersInfo{Schema: ParametersSchema, Scope: "all_in_memory_parameters", MissingBindings: []string{}}
	if s == nil || s.id == "" || s.core == nil {
		return info
	}
	info.Available, info.CompleteParameterCapture, info.ID = true, true, s.id
	info.ClassifierID = s.core.Info().ID
	info.ClassifierTrained = s.core.Info().Trained
	info.NetworkPresent = s.document.Network != nil
	info.ShapeProfiles = len(s.shapes)
	info.AccuracyTickers = len(s.document.Accuracy)
	info.MissingBindings = append(info.MissingBindings, s.missing...)
	return info
}

// Only declared, inspectable time bounds are checked. This is not proof of the
// authenticity/completeness of training history; Info retains missing lineage.
func (s *ParametersSnapshot) CheckDeclaredAvailability(at time.Time) error {
	if s == nil || s.core == nil || at.IsZero() {
		return fmt.Errorf("AI parameters or observation time absent")
	}
	if f := s.core.model.fit; f != nil && (f.Through.After(at) || f.CalibrationThrough.After(at)) {
		return fmt.Errorf("classifier inputs not available")
	}
	if network := s.document.Network; network != nil && network.Fit != nil && network.Fit.AvailableThrough.After(at) {
		return fmt.Errorf("forecast network inputs not available")
	}
	if c := s.document.NetworkCalibration; c != nil && c.NetworkFit != nil && c.NetworkFit.AvailableThrough.After(at) {
		return fmt.Errorf("network calibration targets not available")
	}
	if c := s.document.ShapeCalibration; c != nil && c.Fit != nil && c.Fit.AvailableThrough.After(at) {
		return fmt.Errorf("shape calibration targets not available")
	}
	for _, shape := range s.document.Shapes {
		if shape.SelectionThrough != "" {
			through, err := time.Parse(time.RFC3339Nano, shape.SelectionThrough)
			if err != nil || through.After(at) {
				return fmt.Errorf("shape selection inputs not available")
			}
		}
		for _, day := range shape.Days {
			y, m, d := day.Date.In(mskZone).Date()
			end := time.Date(y, m, d, 0, 0, 0, 0, mskZone).Add(time.Duration(day.Minutes[len(day.Minutes)-1]+shape.Step) * time.Minute)
			if end.After(at) {
				return fmt.Errorf("shape inputs not available")
			}
		}
	}
	return nil
}
