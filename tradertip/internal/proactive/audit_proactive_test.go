package proactive

// Файл audit_proactive_test.go — Фаза 6 аудита: проактивная торговля
// (internal/proactive) против независимой ре-деривации контрактов ТЗ B1/B2/B4:
//   - Feed строит план сессии ТОЛЬКО из агрегатов ПРЕДЫДУЩЕГО торгового дня
//     (первый Feed дня фиксирует план — последующие агрегаты того же дня НЕ
//     перестраивают его, корзина обязана дать полные dayAggs заранее);
//   - без предыдущего дня план = «вне плана», Filter отклоняет весь день;
//   - верхняя граница веток: активных ≤ BranchCap−1 + обязательная «ничего не
//     делать» (всего ≤ BranchCap), ID веток не дублируются.

import (
	"testing"
	"time"
)

// TestAuditProactiveFeedCausality — план сессии каузален: берётся последний
// торговый день СТРОГО раньше текущего (агрегаты текущего/будущих дней не
// видны), и первый Feed дня фиксирует план.
func TestAuditProactiveFeedCausality(t *testing.T) {
	cfg := DefaultCfg()
	t1 := timeMSK(2025, 3, 3, 11, 0) // понедельник, вне запрещённых окон
	day := "2025-03-03"

	// (a) Нет предыдущего дня → «вне плана», весь день отклонён.
	c := New(cfg)
	c.SetBudget(0.03, 1_000_000)
	c.Feed("GAZP", day, t1, 96, 1500, map[string]DayAgg{"2025-03-03": {High: 100, Low: 90}})
	if pl := c.plans["GAZP"]; pl == nil || pl.Mode != "вне плана" {
		t.Fatalf("без вчерашнего дня план должен быть «вне плана», got %+v", pl)
	}
	if ok, reason, _, _ := c.Filter("GAZP", day, t1, 96, 1, 0); ok || reason != "бумага вне плана дня" {
		t.Fatalf("без плана Filter обязан отклонить: ok=%v reason=%q", ok, reason)
	}

	// (b) Первый Feed фиксирует «вне плана»: последующий Feed с полным aggs
	//     того же дня НЕ перестраивает план. Контракт: корзина обязана дать
	//     dayAggs заранее (она это и делает — DayAggs всех свечей до старта).
	prev := DayAgg{High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}
	aggs := map[string]DayAgg{
		"2025-02-27": {High: 80, Low: 70, VWAP: 75, ATR: 1, MedianVol: 500, Close: 75},
		"2025-02-28": prev,
	}
	c.Feed("GAZP", day, t1, 96, 1500, aggs) // повторный — уже был первый с пустым aggs
	if pl := c.plans["GAZP"]; pl == nil || pl.Mode != "вне плана" {
		t.Fatalf("первый Feed дня фиксирует «вне плана»: got %+v", pl)
	}

	// (c) Свежий контроллер и день с вчерашним агрегатом → план ИЗ последнего
	//     дня < date (2025-02-28), а не позавчерашнего.
	c2 := New(cfg)
	c2.SetBudget(0.03, 1_000_000)
	c2.Feed("GAZP", day, t1, 96, 1500, aggs)
	pl := c2.plans["GAZP"]
	if pl == nil || pl.Mode == "вне плана" {
		t.Fatalf("вчерашний агрегат должен дать живой план, got %+v", pl)
	}
	if pl.DayAgg.High != prev.High || pl.DayAgg.Close != prev.Close {
		t.Fatalf("план построен не из последнего пред. дня: DayAgg=%+v, ждали %+v", pl.DayAgg, prev)
	}
}

// TestAuditProactiveBranchCapAndNone — верхняя граница веток ТЗ B2:
// активных ≤ BranchCap−1, обязательная «ничего не делать», ID не дублируются.
func TestAuditProactiveBranchCapAndNone(t *testing.T) {
	for _, cap := range []int{2, 3, 4, 7} {
		cfg := DefaultCfg()
		cfg.BranchCap = cap
		prev := DayAgg{High: 110, Low: 100, VWAP: 105, ATR: 1, MedianVol: 1000, Close: 104,
			Nodes: []float64{102, 106}}
		pl := BuildDay(cfg, "GAZP", "2025-03-03", prev, 0, 0, 1_000_000)
		if pl == nil {
			t.Fatalf("cap=%d: план не построен", cap)
		}
		active, none := 0, false
		seen := map[string]bool{}
		for _, br := range pl.Branches {
			if br.Kind == "none" {
				none = true
			} else {
				active++
			}
			if seen[br.ID] {
				t.Fatalf("cap=%d: дубль ID ветки %s", cap, br.ID)
			}
			seen[br.ID] = true
		}
		if !none {
			t.Fatalf("cap=%d: нет обязательной ветки «ничего не делать»", cap)
		}
		if active > cap-1 {
			t.Fatalf("cap=%d: активных веток %d > BranchCap-1=%d", cap, active, cap-1)
		}
		if len(pl.Branches) > cap {
			t.Fatalf("cap=%d: всего веток %d > BranchCap=%d", cap, len(pl.Branches), cap)
		}
	}
}

// timeMSK — время в поясе МСК (как minutesOfDay считает).
func timeMSK(y, m, d, hh, mm int) time.Time {
	return time.Date(y, time.Month(m), d, hh, mm, 0, 0, msk)
}
