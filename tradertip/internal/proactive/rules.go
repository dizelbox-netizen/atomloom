// Explicitly released legacy position-management rules. Research drafts live
// separately and cannot be loaded here, regardless of the --proactive flag.
package proactive

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// RulesSchema — версия схемы файла правил (как в ИИ-модуле: несовпадение = отказ).
const RulesSchema = "branch-rules-v1"

// Rule — одно правило ведения позиции.
type Rule struct {
	Name     string  `json:"name"`
	State    string  `json:"state"`
	Action   string  `json:"action"` // exit | exit_partial | hold | tighten_stop
	ScalePct float64 `json:"scale_pct,omitempty"`
	Horizon  int     `json:"horizon_min,omitempty"`
	Enabled  bool    `json:"enabled,omitempty"` // только данные файла; загрузчиком не читается
}

// Rules — набор правил; активность всего набора задаёт один флаг --proactive.
type Rules struct {
	mu      sync.RWMutex
	Schema  string `json:"schema"`
	Rules   []Rule `json:"rules"`
	Note    string `json:"note,omitempty"`
	enabled map[string]bool
}

// LoadRules — чтение и валидация файла правил. Ошибка схемы/имён — ошибка
// загрузки (молча менять поведение движка нельзя). on — включение модуля
// (флаг --proactive): false — все правила молчат, true — активен весь набор.
func LoadRules(path string, on bool) (*Rules, error) {
	s, err := LoadSettings(path, on)
	if err != nil {
		return nil, err
	}
	if s.Evidence.Status != "LOADED" {
		return nil, fmt.Errorf("proactive settings: RULES_FILE_MISSING")
	}
	if s.Rules == nil {
		return &Rules{Schema: RulesSchema, enabled: map[string]bool{}}, nil
	}
	return s.Rules, nil
}

func parseParam(p string) (string, float64, error) {
	i := strings.Index(p, "=")
	if i < 0 {
		return p, 0, fmt.Errorf("нет =")
	}
	var v float64
	_, err := fmt.Sscanf(p[i+1:], "%g", &v)
	return p[:i], v, err
}

// Enable — программное включение правила (тесты).
func (r *Rules) Enable(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.enabled == nil {
		r.enabled = map[string]bool{}
	}
	r.enabled[name] = true
}

// Enabled — включено ли правило (модуль включён флагом --proactive, Enable — тесты).
func (r *Rules) Enabled(name string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled[name]
}

// RulesSnapshot records both file metadata and actual activation. Rule.Enabled
// alone is deliberately not treated as the effective activation flag.
type RulesSnapshot struct {
	Schema  string          `json:"schema"`
	Rules   []Rule          `json:"rules"`
	Note    string          `json:"note"`
	Enabled map[string]bool `json:"effectiveEnabled"`
}

// CheckRulesSnapshotContract prevents a new private parameter from silently
// disappearing behind the explicitly built RulesSnapshot representation.
func CheckRulesSnapshotContract() error {
	typ := reflect.TypeOf(Rules{})
	fields := map[string]bool{"mu": true, "Schema": true, "Rules": true, "Note": true, "enabled": true}
	if typ.NumField() != len(fields) {
		return fmt.Errorf("rules snapshot source contract is incomplete")
	}
	for i := 0; i < typ.NumField(); i++ {
		if !fields[typ.Field(i).Name] {
			return fmt.Errorf("unclassified rules source field")
		}
	}
	return nil
}

func (r *Rules) Snapshot() *RulesSnapshot {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	s := &RulesSnapshot{Schema: r.Schema, Rules: slices.Clone(r.Rules), Note: r.Note}
	if r.enabled != nil {
		s.Enabled = make(map[string]bool, len(r.enabled))
		for k, v := range r.enabled {
			s.Enabled[k] = v
		}
	}
	return s
}

// Clone is used when attaching rules to an engine. Later edits to the producer
// cannot alter the already attached rules or their hidden activation map.
func (r *Rules) Clone() *Rules {
	s := r.Snapshot()
	if s == nil {
		return nil
	}
	return &Rules{Schema: s.Schema, Rules: s.Rules, Note: s.Note, enabled: s.Enabled}
}

// ScalePct — доля частичного выхода (0 — не определено).
func (r *Rules) ScalePct(name string) float64 {
	if r == nil {
		return 0
	}
	for _, rule := range r.Rules {
		if rule.Name == name {
			return rule.ScalePct
		}
	}
	return 0
}
