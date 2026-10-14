package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

// ruleCfg — конфиг с включённым правилом S2_scale_out (доля 0.5) и картой
// одноразовых отметок.
func ruleCfg() EngineConfig {
	r := &proactive.Rules{Rules: []proactive.Rule{
		{Name: "S2_scale_out", State: "S2", Action: "exit_partial", ScalePct: 0.5, Enabled: false},
	}}
	r.Enable("S2_scale_out")
	return EngineConfig{MaxShare: 0.2, TakeProfit: false, ProactiveRules: r,
		ProactiveScaled: map[string]bool{}, ProactivePeak: map[string]float64{}}
}

// s2Quote — котировка в состоянии S2: пик 102 (+2% от средней 100), цена 101.3
// (откат 0.69%), RVOL 2, импульс вниз (DropPct < 0).
func s2Quote() Quote {
	q := mkQuote("SBER", 101.3, 0, 0, strategy.Hold)
	q.RVOL = 2.0
	q.DropPct = -0.4
	return q
}

// TestProactiveS2ScaleOut — лонг: пик ≥+1%, откат ≥0.3%, RVOL ≥1.5, импульс
// против → частичная продажа 50%; повторный тик — тишина (одноразовость).
func TestProactiveS2ScaleOut(t *testing.T) {
	cfg := ruleCfg()
	// Первый тик: пик инициализируется ценой 101.3 — отката нет, правило молчит.
	q0 := s2Quote()
	decide(cfg, []Quote{q0}, map[string]int{"SBER": 100}, 10000, 10000, func(string) int { return 10 },
		nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.003, map[string]float64{}, nil)
	// Второй тик: цена ниже пика ≥ 0.3% — частичный выход.
	q := s2Quote()
	q.Price = 100.99 // откат (101.3−100.99)/101.3 = 0.306%
	pos := map[string]int{"SBER": 100}
	avgp := map[string]float64{"SBER": 100}
	lot := func(string) int { return 10 }
	acts := decide(cfg, []Quote{q}, pos, 10000, 10000, lot, nil, time.Now(), avgp, nil, 1.003, map[string]float64{}, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали один частичный выход, получили %+v", acts)
	}
	a := acts[0]
	if a.IsBuy || a.Shares != 50 {
		t.Fatalf("ожидали продажу 50 шт, получили %+v", a)
	}
	if a.Reason == "" || !strings.Contains(a.Reason, "проактив S2") {
		t.Fatalf("причина без метки правила: %q", a.Reason)
	}
	// Повторный тик — отметка стоит, действие не дублируется.
	acts2 := decide(cfg, []Quote{q}, pos, 10000, 10000, lot, nil, time.Now(), avgp, nil, 1.003, map[string]float64{}, nil)
	if len(acts2) != 0 {
		t.Fatalf("правило повторилось: %+v", acts2)
	}
}

// TestProactiveS2PeakFromEntry — пик ведётся ОТ ВХОДА, не от winPeak
// (winPeak заполняется только под контролем прибыли): winPeak пуст,
// позиция ни разу не была под контролем — правило всё равно срабатывает
// на откате от пика, достигнутого в первые минуты (семантика майнера/корзины).
func TestProactiveS2PeakFromEntry(t *testing.T) {
	cfg := ruleCfg()
	lot := func(string) int { return 10 }
	pos := map[string]int{"SBER": 100}
	avgp := map[string]float64{"SBER": 100}
	emptyWinPeak := map[string]float64{}
	// Тик 1: цена 102.0 (+2%) — пик инициализируется.
	q1 := mkQuote("SBER", 102.0, 0, 0, strategy.Hold)
	q1.RVOL = 2.0
	q1.DropPct = 0.1
	decide(cfg, []Quote{q1}, pos, 10000, 10000, lot, nil, time.Now(), avgp, nil, 1.003, emptyWinPeak, nil)
	// Тик 2: цена 101.6 — откат 0.39% от пика при RVOL 2 и импульсе вниз → выход.
	q2 := mkQuote("SBER", 101.6, 0, 0, strategy.Hold)
	q2.RVOL = 2.0
	q2.DropPct = -0.4
	acts := decide(cfg, []Quote{q2}, pos, 10000, 10000, lot, nil, time.Now(), avgp, nil, 1.003, emptyWinPeak, nil)
	if len(acts) != 1 {
		t.Fatalf("пик от входа не отработал (winPeak пуст): %+v", acts)
	}
	if acts[0].IsBuy {
		t.Fatalf("лонг-частичный выход должен быть ПРОДАЖЕЙ: %+v", acts[0])
	}
}

// TestProactiveS2ScaleOutShort — шорт: дно 98 (пик прибыли +2%), откат вверх
// 1.5%, RVOL 2, импульс вверх → частичное покрытие 50%.
func TestProactiveS2ScaleOutShort(t *testing.T) {
	cfg := ruleCfg()
	q := s2Quote()
	q.Price = 99.5
	q.DropPct = 0.4
	pos := map[string]int{"SBER": -100}
	avgp := map[string]float64{"SBER": 100}
	lot := func(string) int { return 10 }
	// Тик 1: цена 98.0 — дно инициализируется.
	q0 := mkQuote("SBER", 98.0, 0, 0, strategy.Hold)
	q0.RVOL = 2.0
	q0.DropPct = -0.1
	decide(cfg, []Quote{q0}, pos, 10000, 10000, lot, nil, time.Now(), avgp, nil, 1.003, map[string]float64{}, nil)
	// Тик 2: откат вверх от дна 1.5% → частичное покрытие.
	acts := decide(cfg, []Quote{q}, pos, 10000, 10000, lot, nil, time.Now(), avgp, nil, 1.003, map[string]float64{}, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали одно частичное покрытие, получили %+v", acts)
	}
	a := acts[0]
	if !a.IsBuy || !a.Cover || a.Shares != 50 {
		t.Fatalf("ожидали покрытие 50 шт, получили %+v", a)
	}
}

// TestProactiveS2Conditions — граница условий: без объёма (RVOL 1.2), без
// отката (0.2%) и без импульса против (DropPct > 0) правило молчит.
func TestProactiveS2Conditions(t *testing.T) {
	lot := func(string) int { return 10 }
	cases := []struct {
		name string
		q    Quote
	}{
		{"нет объёма", func() Quote { q := s2Quote(); q.RVOL = 1.2; return q }()},
		{"малый откат", func() Quote { q := s2Quote(); q.Price = 101.8; return q }()}, // откат 0.2%
		{"нет пика", func() Quote { q := s2Quote(); return q }()},                     // переопределим пик ниже
		{"импульс не против", func() Quote { q := s2Quote(); q.DropPct = 0.3; return q }()},
	}
	// Пик формируется в decide от входа: задаём его пре-заполнением карты пика.
	for _, c := range cases {
		cfg := ruleCfg()
		peak := 102.0
		if c.name == "нет пика" {
			peak = 100.9 // пик всего +0.9% < +1%
		}
		cfg.ProactivePeak["SBER"] = peak
		acts := decide(cfg, []Quote{c.q}, map[string]int{"SBER": 100}, 10000, 10000, lot, nil, time.Now(),
			map[string]float64{"SBER": 100}, nil, 1.003, map[string]float64{}, nil)
		if len(acts) != 0 {
			t.Fatalf("%s: правило не должно было сработать: %+v", c.name, acts)
		}
	}
}

// TestProactiveS2OffByDefault — без правил/флага и с выключенным правилом
// поведение прежнее (дефолт off — общие правила ТЗ).
func TestProactiveS2OffByDefault(t *testing.T) {
	lot := func(string) int { return 10 }
	q := s2Quote()
	args := []any{}
	_ = args
	// nil-правила
	cfgNil := EngineConfig{MaxShare: 0.2}
	if acts := decide(cfgNil, []Quote{q}, map[string]int{"SBER": 100}, 10000, 10000, lot, nil, time.Now(),
		map[string]float64{"SBER": 100}, nil, 1.003, map[string]float64{}, nil); len(acts) != 0 {
		t.Fatalf("nil-правила: %+v", acts)
	}
	// правила есть, но правило не включено флагом (Enabled=false в файле, флага нет)
	r := &proactive.Rules{Rules: []proactive.Rule{{Name: "S2_scale_out", Action: "exit_partial", ScalePct: 0.5}}}
	if acts := decide(EngineConfig{MaxShare: 0.2, ProactiveRules: r, ProactiveScaled: map[string]bool{}, ProactivePeak: map[string]float64{"SBER": 102}},
		[]Quote{q}, map[string]int{"SBER": 100}, 10000, 10000, lot, nil, time.Now(),
		map[string]float64{"SBER": 100}, nil, 1.003, map[string]float64{}, nil); len(acts) != 0 {
		t.Fatalf("выключенное правило сработало: %+v", acts)
	}
}

// TestProactiveRulesLoad — загрузчик: валидный файл, битая схема, дубль, доля вне (0,1).
func TestProactiveRulesLoad(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.json")
	os.WriteFile(ok, []byte(`{"schema":"branch-rules-v1","rules":[{"name":"S2_scale_out","state":"S2","action":"exit_partial","scale_pct":0.5,"horizon_min":60}]}`), 0o644)
	r, err := proactive.LoadRules(ok, true)
	if err != nil || !r.Enabled("S2_scale_out") || r.ScalePct("S2_scale_out") != 0.5 {
		t.Fatalf("валидный файл не загружен: %v %+v", err, r)
	}
	// Флаг --proactive выключен — весь набор молчит, даже при enabled-файле.
	rOff, err := proactive.LoadRules(ok, false)
	if err != nil || rOff.Enabled("S2_scale_out") {
		t.Fatalf("правило активно без флага: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"schema":"ancient","rules":[]}`), 0o644)
	if _, err := proactive.LoadRules(bad, false); err == nil {
		t.Fatal("битая схема должна давать ошибку")
	}
	dup := filepath.Join(dir, "dup.json")
	os.WriteFile(dup, []byte(`{"rules":[{"name":"x","action":"exit"},{"name":"x","action":"exit"}]}`), 0o644)
	if _, err := proactive.LoadRules(dup, false); err == nil {
		t.Fatal("дубль имени должен давать ошибку")
	}
	scale := filepath.Join(dir, "scale.json")
	os.WriteFile(scale, []byte(`{"rules":[{"name":"y","action":"exit_partial","scale_pct":1.5}]}`), 0o644)
	if _, err := proactive.LoadRules(scale, true); err == nil {
		t.Fatal("scale_pct вне (0,1) должен давать ошибку")
	}
}

// TestProactiveS2Journal — телеметрия срабатывания: JSONL с ценой, объёмом,
// остатком и всеми условиями S2 в момент срабатывания (требование paper-фазы).
func TestProactiveS2Journal(t *testing.T) {
	dir := t.TempDir()
	setProactJournalPath(filepath.Join(dir, "engine_state.json"))
	t.Cleanup(func() { setProactJournalPath("") })
	cfg := ruleCfg()
	// Тик 1: пик инициализируется 101.3; тик 2: откат 0.306% — срабатывание
	// (winPeak пуст: пик S2 не зависит от контроля прибыли).
	decide(cfg, []Quote{s2Quote()}, map[string]int{"SBER": 100}, 10000, 10000, func(string) int { return 10 },
		nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.003, map[string]float64{}, nil)
	q := s2Quote()
	q.Price = 100.99
	decide(cfg, []Quote{q}, map[string]int{"SBER": 100}, 10000, 10000, func(string) int { return 10 },
		nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.003, map[string]float64{}, nil)
	b, err := os.ReadFile(filepath.Join(dir, "proactive", "scale-outs.jsonl"))
	if err != nil {
		t.Fatalf("журнал срабатываний не создан: %v", err)
	}
	var ev proactive.S2Event
	if err := json.Unmarshal(b, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Ticker != "SBER" || ev.Dir != "long" || ev.RequestedShares != 50 || ev.RemainingShares != 50 {
		t.Fatalf("запись неполная: %+v", ev)
	}
	if ev.PeakFrac < 0.01 || ev.Drawdown < 0.003 || ev.RVOL < 1.5 {
		t.Fatalf("условия S2 не зафиксированы: %+v", ev)
	}
}
