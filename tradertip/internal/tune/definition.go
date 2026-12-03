package tune

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"tradertip/internal/strictjson"
)

type definitionCell struct {
	MinScoreSteps int        `json:"minScoreSteps"`
	RVOLSteps     int        `json:"rvolSteps"`
	TurnSteps     int        `json:"turnSteps"`
	Forbidden     bool       `json:"forbidden"`
	Gates         Thresholds `json:"gates"`
}
type tuningRuleArtifact struct {
	Schema  string                     `json:"schema"`
	Scope   string                     `json:"scope"`
	Version int                        `json:"version"`
	Mode    string                     `json:"mode"`
	Bases   Bases                      `json:"bases"`
	Global  *definitionCell            `json:"global"`
	Cells   map[string]*definitionCell `json:"cells"`
	Axes    map[string]*definitionCell `json:"axes"`
}
type RuleDefinition struct{ raw, id string }

var ruleFieldContracts = map[reflect.Type]string{
	reflect.TypeOf(ExecutionProfileInfo{}): "SchemaVersion ID Version Mode Bases Pinned EntryBlocked Reason",
	reflect.TypeOf(LiveTable{}):            "BanditEvidence SchemaVersion LedgerSHA256 EntryHold PolicyReview Version Updated Mode Cells Axes GateLadder Versions Sustain Global Candidate Relax",
	reflect.TypeOf(CellState{}):            "MinScoreSteps RVOLSteps TurnSteps Forbidden ExtraSteps Gates N Wins PnL GrossSum GrossSq NoSignal SinceChange RecentLosses LastChange LastTighten LastProposed LastInsufficient StockSrc",
	reflect.TypeOf(Thresholds{}):           "MinScoreAdd RVOLAdd TurnMult Forbidden CompositeGateSub ConflictSub BreadthAdd MaxVolSub PeakSub KnifeSub MinPriceMult NoEntryAdd EntriesDaySub CooldownMult WeakRvolAdd WeakCompAdd AIMinCompAdd AIMinRvolAdd AIMaxVolSub AIConfirmAdd AIGateVetoSub StopVetoAdd",
}

func checkRuleFields() error {
	for typ, names := range ruleFieldContracts {
		fields := strings.Fields(names)
		if len(fields) != typ.NumField() {
			return fmt.Errorf("tuning rule field contract incomplete: %s", typ.Name())
		}
		known := map[string]bool{}
		for _, name := range fields {
			known[name] = true
		}
		for i := 0; i < typ.NumField(); i++ {
			if !known[typ.Field(i).Name] {
				return fmt.Errorf("unclassified tuning rule field")
			}
		}
	}
	return nil
}
func projectCell(s *CellState) *definitionCell {
	if !s.tightened() {
		return nil
	}
	return &definitionCell{MinScoreSteps: s.MinScoreSteps, RVOLSteps: s.RVOLSteps, TurnSteps: s.TurnSteps, Forbidden: s.Forbidden, Gates: s.Gates}
}
func restoreDefinitionCell(s *definitionCell) *CellState {
	if s == nil {
		return nil
	}
	return &CellState{MinScoreSteps: s.MinScoreSteps, RVOLSteps: s.RVOLSteps, TurnSteps: s.TurnSteps, Forbidden: s.Forbidden, Gates: s.Gates}
}

// RuleDefinition retains effective restrictions, version, mode and bases.
// Availability latches and diagnostic pinned/counter state stay in observations.
func (s *ExecutionSnapshot) RuleDefinition() (*RuleDefinition, error) {
	if s == nil || s.table == nil {
		return nil, fmt.Errorf("tuning snapshot absent")
	}
	if err := checkRuleFields(); err != nil {
		return nil, err
	}
	a := tuningRuleArtifact{Schema: "tuning-rule-v1", Scope: "tuning_parameters", Version: s.info.Version, Mode: s.info.Mode, Bases: s.info.Bases, Global: projectCell(s.table.Global), Cells: map[string]*definitionCell{}, Axes: map[string]*definitionCell{}}
	for i, group := range []map[string]*CellState{s.table.Cells, s.table.Axes} {
		dst := a.Cells
		if i == 1 {
			dst = a.Axes
		}
		for key, state := range group {
			if c := projectCell(state); c != nil {
				dst[key] = c
			}
		}
	}
	raw, err := json.Marshal(a)
	if err != nil || len(raw) > 8<<20 {
		return nil, fmt.Errorf("tuning rule over budget")
	}
	return &RuleDefinition{raw: string(raw), id: historicalHash(raw)}, nil
}

func ParseRuleDefinition(raw []byte) (*RuleDefinition, error) {
	if len(raw) == 0 || len(raw) > 8<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid tuning rule")
	}
	var a tuningRuleArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || a.Schema != "tuning-rule-v1" || a.Scope != "tuning_parameters" || a.Cells == nil || a.Axes == nil {
		return nil, fmt.Errorf("incomplete tuning rule")
	}
	info := ExecutionProfileInfo{SchemaVersion: 1, Version: a.Version, Mode: a.Mode, Bases: a.Bases}
	table := &LiveTable{Version: a.Version, Global: restoreDefinitionCell(a.Global), Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}
	for i, group := range []map[string]*definitionCell{a.Cells, a.Axes} {
		dst := table.Cells
		if i == 1 {
			dst = table.Axes
		}
		for key, state := range group {
			dst[key] = restoreDefinitionCell(state)
		}
	}
	encoded, err := encodeExecutionSnapshot(info, table)
	if err != nil {
		return nil, err
	}
	checked, err := ParseExecutionSnapshot(encoded.Artifact())
	if err != nil {
		return nil, err
	}
	rule, err := checked.RuleDefinition()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(rule.Artifact(), raw) {
		return nil, fmt.Errorf("noncanonical tuning rule")
	}
	return rule, nil
}
func (r *RuleDefinition) Artifact() []byte {
	if r == nil {
		return nil
	}
	return []byte(r.raw)
}
func (r *RuleDefinition) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
