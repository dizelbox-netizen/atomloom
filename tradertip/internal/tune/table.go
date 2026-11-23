// Таблицы контекстных политик входа (контур 1 системы самонастройки, этап 3 —
// bootstrap-инициализация). Таблица — JSON-артефакт: ячейка контекста → политика
// (запрет входа / ужесточение порогов). Правила строятся по ИСТОРИИ сделок и
// применяются только к НОВЫМ входам; закрытые позиции не трогаются.
//
// Иерархия правил (от частного к общему): точная ячейка (час|режим|ликв|волат)
// → час → ликвидность → режим → волатильность. Полная ячейка при малой истории
// редко набирает достаточно сделок (бандит-правило «N < порога — не трогать»),
// поэтому правилом может обладать и отдельная ось контекста: так известные
// эффекты (вечерние входы, мёртвая лента) покрываются даже при 20 днях истории.
// Первое найденное правило применяется — иерархия фиксирована и детерминирована.
package tune

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/trades"
)

// rvolBase — базовый порог RVOL новых входов (дефолт --rvol движка), к которому
// таблица добавляет ужесточение ячейки.
const rvolBase = 0.9

// BootstrapCfg — правила инициализации таблиц из истории (раздел 3 ТЗ).
type BootstrapCfg struct {
	MinCellN    int     // мин. сделок в группе, чтобы правило появилось (бандит-порог)
	ForbidWR    float64 // винрейт ниже — запрет входа в группе
	ForbidPF    float64 // и PF ниже этого
	TightenWR   float64 // винрейт ниже — ужесточение порогов (мягкая мера)
	TightenPF   float64 // и PF ниже этого
	MinScoreAdd float64 // добавка к --min-score ячейки при ужесточении
	RVOLAdd     float64 // добавка к --rvol ячейки при ужесточении
}

// DefaultBootstrap — рабочие пороги bootstrap: запрет только для явных
// статистических ям (WR<0.30 при PF<0.7 — каждая третья сделка в плюс и
// убыток втрое больше прибыли), ужесточение — для слабых групп.
var DefaultBootstrap = BootstrapCfg{
	MinCellN: 20, ForbidWR: 0.30, ForbidPF: 0.70,
	TightenWR: 0.40, TightenPF: 1.00,
	MinScoreAdd: 0.15, RVOLAdd: 0.20,
}

// CellPolicy — политика одной группы (ячейки или оси контекста).
type CellPolicy struct {
	Forbidden   bool    `json:"forbidden,omitempty"`   // вход в группе запрещён
	MinScoreAdd float64 `json:"minScoreAdd,omitempty"` // добавка к порогу композита
	RVOLAdd     float64 `json:"rvolAdd,omitempty"`     // добавка к порогу RVOL
	N           int     `json:"n"`                     // сделок в группе на момент построения
	Wins        int     `json:"wins"`                  // прибыльных
	PnL         float64 `json:"pnl"`                   // суммарный NET P/L группы
}

// Table — таблица политик по ячейкам и осям контекста (JSON-артефакт).
type Table struct {
	BuiltAt  string                `json:"builtAt"`  // момент построения
	FirstDay string                `json:"firstDay"` // первый день истории
	LastDay  string                `json:"lastDay"`  // последний день истории
	Trades   int                   `json:"trades"`   // сделок в истории построения
	Status   string                `json:"status"`   // bootstrap-proposed | applied | rolled-back
	Cfg      BootstrapCfg          `json:"cfg"`      // правила построения (воспроизводимость)
	Cells    map[string]CellPolicy `json:"cells"`    // полные ячейки (ключ Cell.String())
	Axes     map[string]CellPolicy `json:"axes"`     // оси: "час 10", "ликв мёртвая <30k", "режим боковик", "волат низкая <1%"
	Evidence HistoricalEvidence    `json:"evidence"`
}

// BuildTable строит таблицу политик по истории сделок. Группа трогается только
// при достаточной выборке; хуже порогов запрета — запрет, хуже порогов
// ужесточения — добавки к порогам композита/RVOL.
func BuildTable(history []trades.Trade, cfg BootstrapCfg) *Table {
	cells := map[string]*Group{}
	perHour := map[int]*Group{}
	byRegime := map[string]*Group{}
	byLiq := map[string]*Group{}
	byVol := map[string]*Group{}
	first, last := "", ""
	admitted, admission := trades.PrepareLearningOutcomes(history, time.Now())
	for _, tr := range admitted {
		c, ok := CellOf(tr)
		if !ok {
			continue // без контекста — в обучение не идёт (не выдумывать данные)
		}
		key := c.String()
		g := cells[key]
		if g == nil {
			g = &Group{}
			cells[key] = g
		}
		g.Add(tr)
		addAxis := func(m map[string]*Group, k string) {
			gg := m[k]
			if gg == nil {
				gg = &Group{}
				m[k] = gg
			}
			gg.Add(tr)
		}
		addAxis(byRegime, "режим "+orNone(c.Regime))
		addAxis(byLiq, "ликв "+c.Liquidity)
		addAxis(byVol, "волат "+c.Vol)
		hg := perHour[c.Hour]
		if hg == nil {
			hg = &Group{}
			perHour[c.Hour] = hg
		}
		hg.Add(tr)
		if first == "" || tr.EntryTime < first {
			first = tr.EntryTime
		}
		if tr.EntryTime > last {
			last = tr.EntryTime
		}
	}
	// Часовые оси — строковые ключи для единообразия с Axes.
	hours := map[string]*Group{}
	for h, g := range perHour {
		hours[fmt.Sprintf("час %02d", h)] = g
	}

	t := &Table{
		BuiltAt: time.Now().Format(time.RFC3339),
		Status:  "bootstrap-proposed",
		Cfg:     cfg,
		Trades:  len(history),
		Cells:   map[string]CellPolicy{},
		Axes:    map[string]CellPolicy{},
		Evidence: HistoricalEvidence{Version: HistoricalDiagnosticVersion, Scope: ClosedTradeSubsetScope,
			FinancialAdmission: &admission,
			ContextAdmission:   trades.AssessEntryContexts(history),
			Records:            len(history), DataSHA256: historicalConfigHash(history), ConfigSHA256: historicalConfigHash(cfg),
			Reason: "bootstrap proposal only; no independent portfolio validation or release authorization"},
	}
	policy := func(g *Group) (CellPolicy, bool) {
		if g == nil || g.N < cfg.MinCellN {
			return CellPolicy{}, false
		}
		p := CellPolicy{N: g.N, Wins: g.Wins, PnL: g.PnL}
		switch {
		case g.WinRate() < cfg.ForbidWR && g.PF() < cfg.ForbidPF:
			p.Forbidden = true
		case g.WinRate() < cfg.TightenWR && g.PF() < cfg.TightenPF:
			p.MinScoreAdd, p.RVOLAdd = cfg.MinScoreAdd, cfg.RVOLAdd
		default:
			return CellPolicy{}, false // группа в норме — правила нет
		}
		return p, true
	}
	for key, g := range cells {
		if p, ok := policy(g); ok {
			t.Cells[key] = p
		}
	}
	for key, g := range hours {
		if p, ok := policy(g); ok {
			t.Axes[key] = p
		}
	}
	for key, g := range byLiq {
		if p, ok := policy(g); ok {
			t.Axes[key] = p
		}
	}
	for key, g := range byRegime {
		if p, ok := policy(g); ok {
			t.Axes[key] = p
		}
	}
	for key, g := range byVol {
		if p, ok := policy(g); ok {
			t.Axes[key] = p
		}
	}
	if first != "" {
		if et, err := time.Parse(time.RFC3339, first); err == nil {
			t.FirstDay = et.Format("2006-01-02")
		}
		if et, err := time.Parse(time.RFC3339, last); err == nil {
			t.LastDay = et.Format("2006-01-02")
		}
	}
	return t
}

// Rules — количество активных правил (ячейки + оси) — для отчёта и артефакта.
func (t *Table) Rules() int { return len(t.Cells) + len(t.Axes) }

// policyFor — первое правило по иерархии: точная ячейка → час → ликвидность →
// режим → волатильность (порядок фиксирован, см. пакетный док).
func (t *Table) policyFor(tr trades.Trade) (CellPolicy, string, bool) {
	c, ok := CellOf(tr)
	if !ok {
		return CellPolicy{}, "", false
	}
	lookup := []struct {
		key string
	}{
		{c.String()},
		{fmt.Sprintf("час %02d", c.Hour)},
		{"ликв " + c.Liquidity},
		{"режим " + orNone(c.Regime)},
		{"волат " + c.Vol},
	}
	for _, lk := range lookup {
		if p, ok := t.Cells[lk.key]; ok {
			return p, lk.key, true
		}
		if p, ok := t.Axes[lk.key]; ok {
			return p, lk.key, true
		}
	}
	return CellPolicy{}, "", false
}

// Allow решает, разрешила бы таблица вход с этим снимком контекста. Сделки без
// контекста не блокируются (нет основания). Пороги сделки сравниваются с
// базовыми дефолтами движка + добавками политики; признаки с нулевым значением
// (не записаны) проверку не заваливают — не выдумываем данные.
func (t *Table) Allow(tr trades.Trade) bool {
	p, _, ok := t.policyFor(tr)
	if !ok {
		return true
	}
	if p.Forbidden {
		return false
	}
	if p.MinScoreAdd > 0 && tr.Score > 0 && tr.Score < strongScore+p.MinScoreAdd {
		return false
	}
	if p.RVOLAdd > 0 && tr.EntryRvol > 0 && tr.EntryRvol < rvolBase+p.RVOLAdd {
		return false
	}
	return true
}

// SaveJSON пишет таблицу в файл (data/tune/tune-config.json) атомарно.
func (t *Table) SaveJSON(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
