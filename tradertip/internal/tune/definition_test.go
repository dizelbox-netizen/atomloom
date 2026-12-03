package tune

import (
	"bytes"
	"testing"
)

func TestTuningRuleZeroValueIsUnavailable(t *testing.T) {
	for _, view := range []*ExecutionSnapshot{nil, {}} {
		if rule, err := view.RuleDefinition(); err == nil || rule != nil {
			t.Fatal("uninitialized tuning snapshot produced a definition")
		}
	}
}

func TestTuningRuleSeparatesEffectiveRestrictionsFromGuards(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 1}
	view, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := view.RuleDefinition()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseRuleDefinition(rule.Artifact())
	if err != nil || parsed.ID() != rule.ID() {
		t.Fatal("rule round trip", err)
	}
	guarded, err := encodeExecutionSnapshot(ExecutionProfileInfo{SchemaVersion: 1, Mode: ModeObserve, Bases: view.info.Bases, Pinned: true, EntryBlocked: true, Reason: "history_quarantined"}, view.table)
	if err != nil {
		t.Fatal(err)
	}
	other, err := guarded.RuleDefinition()
	if err != nil || other.ID() != rule.ID() || guarded.Info().ID == view.Info().ID {
		t.Fatal("guard changed parameter version", err)
	}
	p.tbl.Global.N = 12
	p.tbl.Global.Wins = 2
	next, err := p.SnapshotExecution(view.info.Bases)
	if err != nil {
		t.Fatal(err)
	}
	nextRule, err := next.RuleDefinition()
	if err != nil || nextRule.ID() != rule.ID() {
		t.Fatal("learning counters changed rule", err)
	}
	for _, kind := range []string{"restriction", "base", "mode", "version"} {
		info := view.info
		table := *view.table
		switch kind {
		case "restriction":
			table.Global = &CellState{MinScoreSteps: 2}
		case "base":
			info.Bases.MinScore = .7
		case "mode":
			info.Mode = ModeOff
		case "version":
			info.Version++
			table.Version++
		}
		changed, _ := encodeExecutionSnapshot(info, &table)
		actual, err := changed.RuleDefinition()
		if err != nil || actual.ID() == rule.ID() {
			t.Fatal("effective policy omitted", kind, err)
		}
	}
	raw := rule.Artifact()
	raw[0] = '!'
	if rule.Artifact()[0] != '{' {
		t.Fatal("bytes aliased")
	}
}

func TestTuningRuleRejectsIncompleteUnknownAndWeakeningValues(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 1}
	v, err := p.SnapshotExecution(Bases{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := v.RuleDefinition()
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{
		bytes.Replace(r.Artifact(), []byte(`"minScoreSteps":1`), []byte(`"minScoreSteps":-1`), 1),
		bytes.Replace(r.Artifact(), []byte(`"forbidden":false`), []byte(`"forbidden":null`), 1),
		bytes.Replace(r.Artifact(), []byte(`"forbidden":false,`), nil, 1),
		bytes.Replace(r.Artifact(), []byte(`"cells":{}`), []byte(`"cells":null`), 1),
		bytes.Replace(r.Artifact(), []byte(`"cells":{}`), []byte(`"cells":{"x":null}`), 1),
		bytes.Replace(r.Artifact(), []byte(`"scope":`), []byte(`"extra":true,"scope":`), 1),
	} {
		if got, err := ParseRuleDefinition(raw); err == nil || got != nil {
			t.Fatal("malformed tuning rule accepted", string(raw))
		}
	}
}
