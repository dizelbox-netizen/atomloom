package proactive

// Файл audit_proactive_test.go — Фаза 6 аудита: проактивная торговля
// (internal/proactive) против независимой ре-деривации контрактов ТЗ B1/B2/B4:
//   - Feed строит план сессии ТОЛЬКО из агрегатов ПРЕДЫДУЩЕГО торгового дня
//     (первый план на пригодных данных фиксируется до смены дня);
//   - без предыдущего дня план ждёт историю, последующий Feed умеет её принять;
//   - верхняя граница веток: активных ≤ BranchCap−1 + обязательная «ничего не
//     делать» (всего ≤ BranchCap), ID веток не дублируются.

import (
	"testing"
	"time"
)

// TestAuditProactiveFeedCausality — план сессии каузален: берётся последний
// торговый день СТРОГО раньше текущего (агрегаты текущего/будущих дней не
// видны), и план фиксируется после получения пригодного агрегата.
func TestAuditProactiveFeedCausality(t *testing.T) {
	cfg := DefaultCfg()
	t1 := timeMSK(2025, 3, 3, 11, 0) // понедельник, вне запрещённых окон
	day := "2025-03-03"

	// (a) Свечи своего и следующего дня не дают предысторию.
	c := NewIsolated(cfg)
	c.SetBudget(0.03, 1_000_000)
	c.Feed("GAZP", day, t1, 96, 1500, map[string]DayAgg{
		"2025-03-03": {High: 100, Low: 90},
		"2025-03-04": {High: 105, Low: 95},
	})
	if pl := c.plans["GAZP"]; pl == nil || pl.Mode != "вне плана" {
		t.Fatalf("без вчерашнего дня план должен быть «вне плана», got %+v", pl)
	}
	if ok, reason, _, _ := c.Filter("GAZP", day, t1, 96, 1, 0); ok || reason != "бумага вне плана дня" {
		t.Fatalf("без плана Filter обязан отклонить: ok=%v reason=%q", ok, reason)
	}

	// (b) Повтор последнего бара с историей восстанавливает план.
	prev := DayAgg{High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}
	aggs := map[string]DayAgg{
		"2025-02-27": {High: 80, Low: 70, VWAP: 75, ATR: 1, MedianVol: 500, Close: 75},
		"2025-02-28": prev,
	}
	c.Feed("GAZP", day, t1, 96, 1500, aggs)
	pl := c.plans["GAZP"]
	if pl == nil || pl.Mode == "вне плана" || pl.PreviousDate != "2025-02-28" ||
		pl.DayAgg.High != prev.High || pl.DayAgg.Close != prev.Close || len(c.recent["GAZP"]) != 1 {
		t.Fatalf("план не восстановлен из последнего предыдущего дня: %+v", pl)
	}

	// (c) Обновлённая история не заменяет уже построенный план.
	aggs["2025-02-28"] = DayAgg{High: 200, Low: 190}
	c.Feed("GAZP", day, t1.Add(5*time.Minute), 97, 1500, aggs)
	if c.plans["GAZP"] != pl || pl.DayAgg.High != prev.High {
		t.Fatal("пересоздан готовый план")
	}
}

func TestProactivePlanRecoveryKeepsNarrowExclusion(t *testing.T) {
	cfg := DefaultCfg()
	cfg.NarrowLossPct, cfg.NarrowTopN = .01, 1
	c := NewIsolated(cfg)
	const day = "2025-03-03"
	at := timeMSK(2025, 3, 3, 11, 0)
	c.SetBudget(.05, 10000)
	c.RollDay(-100)
	c.SetPriorities(map[string]float64{"GAZP": 100, "SBER": 10})
	aggs := map[string]DayAgg{"2025-02-28": {High: 100, Low: 90}}
	c.Feed("SBER", day, at, 96, 1500, aggs)
	excluded := c.plans["SBER"]
	if excluded == nil || excluded.Mode != "вне плана" || c.NeedsPlan("SBER", day) {
		t.Fatal("ограничение суженного режима не применилось", excluded)
	}
	c.SetPriorities(map[string]float64{"SBER": 100, "GAZP": 10})
	c.Feed("SBER", day, at.Add(5*time.Minute), 97, 1500, aggs)
	if c.plans["SBER"] != excluded {
		t.Fatal("новые данные заменили исключение суженного режима")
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
