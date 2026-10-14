// Файл rules.go — загрузчик правил «ведения по ветвям» из data/tune/proactive.json
// (ЭТАП 3 ТЗ 13.10.2026). Файл формируется майнингом (branchmin.SaveRulesDraft):
// в него попадают только правила, прошедшие статистический гейт (N ≥ 30, edge
// ≥ 25 ₽/сделку, знак на ≥2 из 3 окон, t-тест p < 0.05, bootstrap-CI не
// пересекает ноль). Включение — ОДИН флаг --proactive: модуль либо работает
// целиком по набору правил из файла, либо молчит полностью (по умолч. off).
package proactive

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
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
	Schema  string `json:"schema"`
	Rules   []Rule `json:"rules"`
	Note    string `json:"note,omitempty"`
	enabled map[string]bool
}

// LoadRules — чтение и валидация файла правил. Ошибка схемы/имён — ошибка
// загрузки (молча менять поведение движка нельзя). on — включение модуля
// (флаг --proactive): false — все правила молчат, true — активен весь набор.
func LoadRules(path string, on bool) (*Rules, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Rules
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("proactive.json: %w", err)
	}
	if r.Schema != "" && r.Schema != RulesSchema {
		return nil, fmt.Errorf("proactive.json: схема %q, ожидается %q", r.Schema, RulesSchema)
	}
	r.Schema = RulesSchema
	r.enabled = map[string]bool{}
	seen := map[string]bool{}
	for _, rule := range r.Rules {
		if rule.Name == "" {
			return nil, fmt.Errorf("proactive.json: правило без имени")
		}
		if seen[rule.Name] {
			return nil, fmt.Errorf("proactive.json: дубль правила %q", rule.Name)
		}
		seen[rule.Name] = true
		switch rule.Action {
		case "exit", "exit_partial", "hold", "tighten_stop":
		default:
			return nil, fmt.Errorf("proactive.json: неизвестное действие %q у %q", rule.Action, rule.Name)
		}
		if rule.Action == "exit_partial" && (rule.ScalePct <= 0 || rule.ScalePct >= 1) {
			return nil, fmt.Errorf("proactive.json: scale_pct у %q вне (0,1): %.2f", rule.Name, rule.ScalePct)
		}
		// Правило активно, только если модуль включён флагом --proactive (один
		// переключатель на весь набор; поле enabled в файле — данные, не источник
		// истины — защита от случайного редактирования).
		r.enabled[rule.Name] = on
	}
	return &r, nil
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
	return r.enabled[name]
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
