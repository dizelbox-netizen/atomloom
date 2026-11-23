package tune

// Файл gates.go — расширенная лестница самонастройки (05.10.2026, по запросу
// «все параметры торговли — в автонастройку»): к базовой тройке порогов входа
// (min-score, rvol, min-turnover) добавляются УЖЕСТОЧАЮЩИЕ ступени по гейтам
// движка: композит-гейт, конфликт-вето, широта, кап-вол, нож/пик, мин-цена,
// утренний гейт, дневной лимит входов, cooldown после убытка, weak-фильтр,
// семейство ИИ-фильтров (ai-min-composite/ai-min-rvol/ai-max-vol, ai-confirm,
// ai-gate-veto). Stop-veto сохранён только для чтения старых схем. Состав включённых ступеней настраивается флагом
// --tune-gates (по умолчанию — все; пустое значение — прежнее поведение).
//
// Принципы прежние: флаг запуска — жёсткий дефолт, бандит только ДОБАВЛЯЕТ
// ужесточение (никогда не ослабляет ниже флага) и не трогает выключенные
// флаги (порог 0 — параметр вне тюнинга). Замороженные риск-параметры
// (risk-max-daily-loss, risk-max-pos-share, panic-stop, плечо, blacklist)
// в лестницу не входят принципиально. Параметры, не имеющие пер-тикерной
// точки потребления (ai2-max-unc — порог живёт в python-прогнозе), в
// лестницу не включены.
//
// Лестница удлинилась (33 ступени до запрета ячейки вместо 14): бандит
// ужесточает по одному рангу за раз с окном наблюдения, поэтому запрет
// ячейки теперь наступает позже, а до него система пробует ТОНКИЕ
// пороговые ужесточения — это осознанный компромисс расширения.

import (
	"fmt"
	"math"
)

// Константы ступеней гейтов (шаг, максимум ужесточения).
const (
	StepGate          = 0.05 // универсальный шаг для долей-порогов (композит/конфликт/широта/weak/ai)
	MaxCompositeAdd   = 0.20
	MaxConflictSub    = 0.20 // конфликт-вето ужесточается ВНИЗ по порогу
	MaxBreadthAdd     = 0.20
	MaxVolSub         = 0.08
	MaxPeakSub        = 0.08
	MaxKnifeSub       = 0.04
	StepMinPrice      = 1.5 // множитель мин-цены
	MaxMinPriceMult   = 4.0
	StepNoEntryMin    = 3 // минуты утреннего гейта
	MaxNoEntryAdd     = 12
	StepEntriesDaySub = 5 // шаг дневного лимита входов вниз
	MaxEntriesDaySub  = 20
	StepCooldown      = 1.5 // множитель cooldown после убытка
	MaxCooldownMult   = 3.0
	MaxWeakRvolAdd    = 0.30
	MaxWeakCompAdd    = 0.20
	MaxAIMinCompAdd   = 0.20
	MaxAIMinRvolAdd   = 0.30
	MaxAIMaxVolSub    = 0.06
	MaxAIConfirmAdd   = 3
	MaxAIGateVetoSub  = 2
	MaxStopVetoAdd    = 0.30
)

// GateRung — одна ступень расширенной лестницы: имя (для журнала и --tune-gates),
// один шаг ужесточения/ослабления и предикаты «максимум достигнут» / «активно».
type GateRung struct {
	Name    string
	Tighten func(th *Thresholds) (old, newv float64)
	Loosen  func(th *Thresholds) (old, newv float64)
	Maxed   func(th *Thresholds) bool
	Active  func(th *Thresholds) bool
}

// round2g — округление добавок гейтов (см. round2).
func round2g(x float64) float64 { return math.Round(x*100) / 100 }

// AllGateRungs — полный список ступеней (порядок = порядок лестницы).
func AllGateRungs() []GateRung {
	return []GateRung{
		{Name: "composite-gate",
			// Ужесточение = МЕНЬШЕ порога (гейт блокирует при композите ≤ −порога:
			// меньший порог ловит более слабый медвежий фон).
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.CompositeGateSub
				th.CompositeGateSub = round2g(o + StepGate)
				return o, th.CompositeGateSub
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.CompositeGateSub
				th.CompositeGateSub = round2g(o - StepGate)
				return o, th.CompositeGateSub
			},
			Maxed:  func(th *Thresholds) bool { return th.CompositeGateSub >= MaxCompositeAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.CompositeGateSub > 1e-9 },
		},
		{Name: "conflict",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.ConflictSub
				th.ConflictSub = round2g(o + StepGate)
				return o, th.ConflictSub
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.ConflictSub
				th.ConflictSub = round2g(o - StepGate)
				return o, th.ConflictSub
			},
			Maxed:  func(th *Thresholds) bool { return th.ConflictSub >= MaxConflictSub-1e-9 },
			Active: func(th *Thresholds) bool { return th.ConflictSub > 1e-9 },
		},
		{Name: "breadth",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.BreadthAdd
				th.BreadthAdd = round2g(o + StepGate)
				return o, th.BreadthAdd
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.BreadthAdd
				th.BreadthAdd = round2g(o - StepGate)
				return o, th.BreadthAdd
			},
			Maxed:  func(th *Thresholds) bool { return th.BreadthAdd >= MaxBreadthAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.BreadthAdd > 1e-9 },
		},
		{Name: "max-vol",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.MaxVolSub
				th.MaxVolSub = round2g(o + 0.02)
				return o, th.MaxVolSub
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.MaxVolSub
				th.MaxVolSub = round2g(o - 0.02)
				return o, th.MaxVolSub
			},
			Maxed:  func(th *Thresholds) bool { return th.MaxVolSub >= MaxVolSub-1e-9 },
			Active: func(th *Thresholds) bool { return th.MaxVolSub > 1e-9 },
		},
		{Name: "peak",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.PeakSub
				th.PeakSub = round2g(o + 0.02)
				return o, th.PeakSub
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.PeakSub
				th.PeakSub = round2g(o - 0.02)
				return o, th.PeakSub
			},
			Maxed:  func(th *Thresholds) bool { return th.PeakSub >= MaxPeakSub-1e-9 },
			Active: func(th *Thresholds) bool { return th.PeakSub > 1e-9 },
		},
		{Name: "knife",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.KnifeSub
				th.KnifeSub = round2g(o + 0.01)
				return o, th.KnifeSub
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.KnifeSub
				th.KnifeSub = round2g(o - 0.01)
				return o, th.KnifeSub
			},
			Maxed:  func(th *Thresholds) bool { return th.KnifeSub >= MaxKnifeSub-1e-9 },
			Active: func(th *Thresholds) bool { return th.KnifeSub > 1e-9 },
		},
		{Name: "min-price",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.MinPriceMult
				th.MinPriceMult = math.Min(or1(o)*StepMinPrice, MaxMinPriceMult)
				return o, th.MinPriceMult
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.MinPriceMult
				th.MinPriceMult = math.Max(o/StepMinPrice, 1)
				return o, th.MinPriceMult
			},
			Maxed:  func(th *Thresholds) bool { return th.MinPriceMult >= MaxMinPriceMult-1e-9 },
			Active: func(th *Thresholds) bool { return th.MinPriceMult > 1 },
		},
		{Name: "no-entry-first",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.NoEntryAdd
				th.NoEntryAdd = int(math.Min(float64(o+StepNoEntryMin), MaxNoEntryAdd))
				return float64(o), float64(th.NoEntryAdd)
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.NoEntryAdd
				th.NoEntryAdd = int(math.Max(float64(o-StepNoEntryMin), 0))
				return float64(o), float64(th.NoEntryAdd)
			},
			Maxed:  func(th *Thresholds) bool { return th.NoEntryAdd >= MaxNoEntryAdd },
			Active: func(th *Thresholds) bool { return th.NoEntryAdd > 0 },
		},
		{Name: "entries-day",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.EntriesDaySub
				th.EntriesDaySub = int(math.Min(float64(o+StepEntriesDaySub), MaxEntriesDaySub))
				return float64(o), float64(th.EntriesDaySub)
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.EntriesDaySub
				th.EntriesDaySub = int(math.Max(float64(o-StepEntriesDaySub), 0))
				return float64(o), float64(th.EntriesDaySub)
			},
			Maxed:  func(th *Thresholds) bool { return th.EntriesDaySub >= MaxEntriesDaySub },
			Active: func(th *Thresholds) bool { return th.EntriesDaySub > 0 },
		},
		{Name: "cooldown",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.CooldownMult
				th.CooldownMult = math.Min(or1(o)*StepCooldown, MaxCooldownMult)
				return o, th.CooldownMult
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.CooldownMult
				th.CooldownMult = math.Max(o/StepCooldown, 1)
				return o, th.CooldownMult
			},
			Maxed:  func(th *Thresholds) bool { return th.CooldownMult >= MaxCooldownMult-1e-9 },
			Active: func(th *Thresholds) bool { return th.CooldownMult > 1 },
		},
		{Name: "weak-rvol",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.WeakRvolAdd
				th.WeakRvolAdd = round2g(o + 0.10)
				return o, th.WeakRvolAdd
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.WeakRvolAdd
				th.WeakRvolAdd = round2g(o - 0.10)
				return o, th.WeakRvolAdd
			},
			Maxed:  func(th *Thresholds) bool { return th.WeakRvolAdd >= MaxWeakRvolAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.WeakRvolAdd > 1e-9 },
		},
		{Name: "weak-comp",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.WeakCompAdd
				th.WeakCompAdd = round2g(o + StepGate)
				return o, th.WeakCompAdd
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.WeakCompAdd
				th.WeakCompAdd = round2g(o - StepGate)
				return o, th.WeakCompAdd
			},
			Maxed:  func(th *Thresholds) bool { return th.WeakCompAdd >= MaxWeakCompAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.WeakCompAdd > 1e-9 },
		},
		{Name: "ai-min-composite",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.AIMinCompAdd
				th.AIMinCompAdd = round2g(o + StepGate)
				return o, th.AIMinCompAdd
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.AIMinCompAdd
				th.AIMinCompAdd = round2g(o - StepGate)
				return o, th.AIMinCompAdd
			},
			Maxed:  func(th *Thresholds) bool { return th.AIMinCompAdd >= MaxAIMinCompAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.AIMinCompAdd > 1e-9 },
		},
		{Name: "ai-min-rvol",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.AIMinRvolAdd
				th.AIMinRvolAdd = round2g(o + 0.10)
				return o, th.AIMinRvolAdd
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.AIMinRvolAdd
				th.AIMinRvolAdd = round2g(o - 0.10)
				return o, th.AIMinRvolAdd
			},
			Maxed:  func(th *Thresholds) bool { return th.AIMinRvolAdd >= MaxAIMinRvolAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.AIMinRvolAdd > 1e-9 },
		},
		{Name: "ai-max-vol",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.AIMaxVolSub
				th.AIMaxVolSub = round2g(o + 0.02)
				return o, th.AIMaxVolSub
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.AIMaxVolSub
				th.AIMaxVolSub = round2g(o - 0.02)
				return o, th.AIMaxVolSub
			},
			Maxed:  func(th *Thresholds) bool { return th.AIMaxVolSub >= MaxAIMaxVolSub-1e-9 },
			Active: func(th *Thresholds) bool { return th.AIMaxVolSub > 1e-9 },
		},
		{Name: "ai-confirm",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.AIConfirmAdd
				th.AIConfirmAdd = int(math.Min(float64(o+1), MaxAIConfirmAdd))
				return float64(o), float64(th.AIConfirmAdd)
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.AIConfirmAdd
				th.AIConfirmAdd = int(math.Max(float64(o-1), 0))
				return float64(o), float64(th.AIConfirmAdd)
			},
			Maxed:  func(th *Thresholds) bool { return th.AIConfirmAdd >= MaxAIConfirmAdd },
			Active: func(th *Thresholds) bool { return th.AIConfirmAdd > 0 },
		},
		{Name: "ai-gate-veto",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.AIGateVetoSub
				th.AIGateVetoSub = int(math.Min(float64(o+1), MaxAIGateVetoSub))
				return float64(o), float64(th.AIGateVetoSub)
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.AIGateVetoSub
				th.AIGateVetoSub = int(math.Max(float64(o-1), 0))
				return float64(o), float64(th.AIGateVetoSub)
			},
			Maxed:  func(th *Thresholds) bool { return th.AIGateVetoSub >= MaxAIGateVetoSub },
			Active: func(th *Thresholds) bool { return th.AIGateVetoSub > 0 },
		},
		{Name: "stop-veto",
			Tighten: func(th *Thresholds) (float64, float64) {
				o := th.StopVetoAdd
				th.StopVetoAdd = round2g(o + 0.10)
				return o, th.StopVetoAdd
			},
			Loosen: func(th *Thresholds) (float64, float64) {
				o := th.StopVetoAdd
				th.StopVetoAdd = round2g(o - 0.10)
				return o, th.StopVetoAdd
			},
			Maxed:  func(th *Thresholds) bool { return th.StopVetoAdd >= MaxStopVetoAdd-1e-9 },
			Active: func(th *Thresholds) bool { return th.StopVetoAdd > 1e-9 },
		},
	}
}

// gateRungsByName — индекс ступеней по имени (для --tune-gates).
var gateRungsByName = func() map[string]GateRung {
	m := map[string]GateRung{}
	for _, r := range AllGateRungs() {
		m[r.Name] = r
	}
	return m
}()

// GateRungNames — имена всех ступеней (для флага --tune-gates и UI).
func GateRungNames() []string {
	out := make([]string, 0, len(gateRungsByName))
	for _, r := range AllGateRungs() {
		if r.Name == "stop-veto" {
			continue
		}
		out = append(out, r.Name)
	}
	return out
}

// buildGateLadder — активная лестница по включённым именам (--tune-gates).
// Пустой список = расширенная лестница выключена (только базовая тройка + запрет).
func buildGateLadder(names []string) []GateRung {
	if len(names) == 0 {
		return nil
	}
	out := make([]GateRung, 0, len(names))
	for _, n := range names {
		if n == "stop-veto" {
			continue
		}
		if r, ok := gateRungsByName[n]; ok {
			out = append(out, r)
		}
	}
	return out
}

// tightenGates — один ранг вверх по расширенной лестнице (после базовой тройки).
func tightenGates(rungs []GateRung, st *CellState) (param string, old, newv float64, ok bool) {
	if st.ExtraSteps >= len(rungs) {
		return "", 0, 0, false
	}
	r := rungs[st.ExtraSteps]
	o, n := r.Tighten(&st.Gates)
	st.ExtraSteps++
	return r.Name, o, n, true
}

// relaxGates — один ранг вниз по расширенной лестнице (обратный порядок).
func relaxGates(rungs []GateRung, st *CellState) (param string, old, newv float64, ok bool) {
	if st.ExtraSteps <= 0 || st.ExtraSteps > len(rungs) {
		return "", 0, 0, false
	}
	r := rungs[st.ExtraSteps-1]
	o, n := r.Loosen(&st.Gates)
	st.ExtraSteps--
	return r.Name, o, n, true
}

// gatesMaxed — расширенная лестница исчерпана (для решения о запрете ячейки).
func gatesMaxed(rungs []GateRung, st *CellState) bool {
	return st.ExtraSteps >= len(rungs)
}

// describeGates — человекочитаемая сводка активных добавок ячейки (для UI/лога).
func describeGates(th *Thresholds) string {
	s := ""
	add := func(name string, v float64, unit string) {
		if math.Abs(v) > 1e-9 {
			if s != "" {
				s += ", "
			}
			s += fmt.Sprintf("%s %+.2f%s", name, v, unit)
		}
	}
	add("composite-gate", -th.CompositeGateSub, "")
	add("conflict", -th.ConflictSub, "")
	add("breadth", th.BreadthAdd, "")
	add("max-vol", -th.MaxVolSub, "")
	add("peak", -th.PeakSub, "")
	add("knife", -th.KnifeSub, "")
	if th.MinPriceMult > 1.001 {
		add("min-price", th.MinPriceMult, "×")
	}
	if th.NoEntryAdd > 0 {
		add("no-entry-first", float64(th.NoEntryAdd), "м")
	}
	if th.EntriesDaySub > 0 {
		add("entries-day", -float64(th.EntriesDaySub), "")
	}
	if th.CooldownMult > 1.001 {
		add("cooldown", th.CooldownMult, "×")
	}
	add("weak-rvol", th.WeakRvolAdd, "")
	add("weak-comp", th.WeakCompAdd, "")
	add("ai-min-composite", th.AIMinCompAdd, "")
	add("ai-min-rvol", th.AIMinRvolAdd, "")
	add("ai-max-vol", -th.AIMaxVolSub, "")
	if th.AIConfirmAdd > 0 {
		add("ai-confirm", float64(th.AIConfirmAdd), "")
	}
	if th.AIGateVetoSub > 0 {
		add("ai-gate-veto", -float64(th.AIGateVetoSub), "")
	}
	if th.StopVetoAdd > 0 {
		if s != "" {
			s += ", "
		}
		s += "stop-veto: устаревшее поле, не применяется"
	}
	return s
}
