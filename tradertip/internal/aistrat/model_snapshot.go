package aistrat

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"

	"tradertip/internal/strictjson"
)

const maxCoreArtifactBytes = 8 << 20

var ErrModelSnapshotBusy = errors.New("AI model snapshot busy")

// This deliberately captures only the tabular classifier. AIStrategy also uses
// forecasts, accuracy weights, shape state and dynamic recommendations. A core
// snapshot cannot stand in for that complete strategy or authorize an entry.
type modelCoreArtifact struct {
	Schema         string     `json:"schema"`
	Scope          string     `json:"scope"`
	FeatureHistory string     `json:"featureHistory"`
	StrategyNames  []string   `json:"strategyNames"`
	Model          savedModel `json:"model"`
}

type ModelSnapshot struct {
	id, raw string
	model   *TradingModel
}
type ModelSnapshotInfo struct {
	ID                  string `json:"id"`
	Scope               string `json:"scope"`
	Trained             bool   `json:"trained"`
	FeatureSchema       string `json:"featureSchema"`
	CausalFeatureReady  bool   `json:"causalFeatureReady"`
	Features            int    `json:"features"`
	Trees               int    `json:"trees"`
	FullStrategyReady   bool   `json:"fullStrategyReady"`
	ExecutionAuthorized bool   `json:"executionAuthorized"`
}

var modelSnapshotFields = map[string]string{
	"buyTrees": "weights", "sellTrees": "weights", "buyBase": "weights", "sellBase": "weights", "cfg": "parameters", "nFeatures": "schema", "featureSchema": "schema", "fit": "training_lineage",
	"mu": "synchronization", "generation": "publication_check", "names": "schema", "trained": "state", "LastEval": "diagnostic_only", "calibT": "calibration",
	"recommendationSnapshot": "diagnostic_only",
}

func modelCore(m *TradingModel) savedModel {
	return savedModel{Cfg: m.cfg, NFeatures: m.nFeatures, Trained: m.trained, BuyTrees: m.buyTrees, SellTrees: m.sellTrees, BuyBase: m.buyBase, SellBase: m.sellBase, CalibT: m.temperatureLocked(), FeatureSchema: m.featureSchema, Fit: cloneFit(m.fit)}
}

func coreFinite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func validateModelCore(sm savedModel) error {
	if err := sm.Fit.validate(); err != nil {
		return err
	}
	if len(sm.StrategyNames) > 4096 {
		return fmt.Errorf("strategy schema exceeds budget")
	}
	seenNames := map[string]bool{}
	for _, name := range sm.StrategyNames {
		if strings.TrimSpace(name) == "" || len(name) > 512 || seenNames[name] {
			return fmt.Errorf("invalid saved strategy order")
		}
		seenNames[name] = true
	}
	if sm.FeatureSchema != "" && sm.FeatureSchema != DenseFeatureSchema && sm.FeatureSchema != LegacyFeatureSchema {
		return fmt.Errorf("unknown model feature schema")
	}
	c := sm.Cfg
	if sm.NFeatures < 0 || sm.NFeatures > 4096 || !coreFinite(sm.BuyBase) || !coreFinite(sm.SellBase) || !coreFinite(sm.CalibT) || sm.CalibT < 0 ||
		!coreFinite(c.DecisionThreshold) || c.DecisionThreshold < 0 || c.DecisionThreshold > 1 || !coreFinite(c.DecisionMargin) || c.DecisionMargin < 0 || c.DecisionMargin > 1 ||
		!coreFinite(c.LearnRate) || c.LearnRate < 0 || c.LearnRate > 1 || !coreFinite(c.Subsample) || c.Subsample < 0 || c.Subsample > 1 || c.Trees < 0 || c.Trees > 10000 || c.Depth < 0 || c.Depth > 64 || len(sm.BuyTrees)+len(sm.SellTrees) > 20000 {
		return fmt.Errorf("invalid GBM model dimensions or numeric parameters")
	}
	budget := 100000
	var walk func(*gbNode, int) error
	walk = func(n *gbNode, depth int) error {
		budget--
		if n == nil || depth > 64 || budget < 0 || !coreFinite(n.Leaf) || !coreFinite(n.Thr) {
			return fmt.Errorf("invalid GBM tree or node budget")
		}
		if n.Left == nil && n.Right == nil {
			return nil
		}
		if n.Left == nil || n.Right == nil || n.Feat < 0 || (sm.NFeatures > 0 && n.Feat >= sm.NFeatures) {
			return fmt.Errorf("invalid GBM split")
		}
		if err := walk(n.Left, depth+1); err != nil {
			return err
		}
		return walk(n.Right, depth+1)
	}
	for _, forest := range [][]*gbNode{sm.BuyTrees, sm.SellTrees} {
		for _, tree := range forest {
			if err := walk(tree, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

func snapshotModel(work *TradingModel) (*ModelSnapshot, error) {
	typ := reflect.TypeOf(TradingModel{})
	if typ.NumField() != len(modelSnapshotFields) {
		return nil, fmt.Errorf("model snapshot field contract incomplete")
	}
	for i := 0; i < typ.NumField(); i++ {
		if modelSnapshotFields[typ.Field(i).Name] == "" {
			return nil, fmt.Errorf("unclassified model field")
		}
	}
	sm := modelCore(work)
	if err := validateModelCore(sm); err != nil {
		return nil, err
	}
	if len(work.names) > 4096 {
		return nil, fmt.Errorf("model strategy schema exceeds budget")
	}
	seen := map[string]bool{}
	for _, name := range work.names {
		if strings.TrimSpace(name) == "" || len(name) > 512 || seen[name] {
			return nil, fmt.Errorf("invalid model strategy schema")
		}
		seen[name] = true
	}
	doc := modelCoreArtifact{Schema: "ai-gbm-core-v2", Scope: "classifier_core_only", FeatureHistory: work.featureSchema, StrategyNames: append([]string{}, work.names...), Model: sm}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > maxCoreArtifactBytes {
		return nil, fmt.Errorf("model core exceeds byte budget")
	}
	sum := sha256.Sum256(raw)
	return &ModelSnapshot{id: hex.EncodeToString(sum[:]), raw: string(raw), model: work}, nil
}

func (m *TradingModel) Snapshot() (*ModelSnapshot, error) {
	if m == nil {
		return nil, fmt.Errorf("model absent")
	}
	if !m.mu.TryRLock() {
		return nil, ErrModelSnapshotBusy
	}
	work := m.detachedLocked()
	m.mu.RUnlock()
	return snapshotModel(work)
}

func ParseModelSnapshot(raw []byte) (*ModelSnapshot, error) {
	if len(raw) == 0 || len(raw) > maxCoreArtifactBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid model core artifact")
	}
	var a modelCoreArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || a.Scope != "classifier_core_only" || a.Model.LastEval != nil {
		return nil, fmt.Errorf("invalid model core schema or scope")
	}
	legacy := a.Schema == "ai-gbm-core-v1" && a.FeatureHistory == "sparse_labeled_previous_bar_v1" && a.Model.FeatureSchema == ""
	if !legacy && (a.Schema != "ai-gbm-core-v2" || a.FeatureHistory != a.Model.FeatureSchema || (a.FeatureHistory != DenseFeatureSchema && a.FeatureHistory != LegacyFeatureSchema)) {
		return nil, fmt.Errorf("invalid model core schema or scope")
	}
	sm := a.Model
	work := &TradingModel{buyTrees: sm.BuyTrees, sellTrees: sm.SellTrees, buyBase: sm.BuyBase, sellBase: sm.SellBase, cfg: sm.Cfg, nFeatures: sm.NFeatures, names: a.StrategyNames, trained: sm.Trained, calibT: sm.CalibT, featureSchema: sm.FeatureSchema, fit: cloneFit(sm.Fit)}
	if legacy {
		work.featureSchema = LegacyFeatureSchema
	}
	s, err := snapshotModel(work)
	if err != nil {
		return nil, err
	}
	if legacy {
		canonical, err := json.Marshal(a)
		if err != nil || !bytes.Equal(canonical, raw) {
			return nil, fmt.Errorf("legacy core is not canonical")
		}
		sum := sha256.Sum256(raw)
		s.id = hex.EncodeToString(sum[:])
		s.raw = string(raw)
	}
	if !bytes.Equal(raw, s.Artifact()) {
		return nil, fmt.Errorf("model core is not canonical")
	}
	return s, nil
}

func (s *ModelSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *ModelSnapshot) Info() ModelSnapshotInfo {
	if s == nil {
		return ModelSnapshotInfo{Scope: "classifier_core_only"}
	}
	return ModelSnapshotInfo{ID: s.id, Scope: "classifier_core_only", Trained: s.model.trained, FeatureSchema: s.model.featureSchema, CausalFeatureReady: s.model.featureSchema == DenseFeatureSchema, Features: s.model.nFeatures, Trees: len(s.model.buyTrees) + len(s.model.sellTrees)}
}
func (s *ModelSnapshot) Predict(x []float64) Prediction {
	if s == nil {
		return Prediction{Action: "HOLD"}
	}
	return s.model.Predict(x)
}
