package tune

// Inactivity and rejection counts produce hypotheses for frequency research.
// Legacy relaxations and new proposals cannot lower execution thresholds.

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// Полы/капы/параметры контура ослабления.
const (
	FloorMinScore        = 0.40 // min-score никогда не ослабляется ниже (пол нано-пилота каскада)
	relaxStepMinScore    = 0.05
	relaxCapMinScore     = 0.30 // суммарное ослабление ≤ 0.30 от флагового дефолта
	relaxStepAIComp      = 0.05
	relaxCapAIComp       = 0.10
	relaxStepAIRvol      = 0.10
	relaxCapAIRvol       = 0.30
	relaxStepRVOL        = 0.10
	relaxCapRVOL         = 0.30
	relaxStepCompGate    = 0.05
	relaxCapCompGate     = 0.10
	relaxIdleTriggerDays = 3  // дней простоя подряд до первого шага
	relaxMinRejects      = 50 // минимум пороговых отклонений за день («рынок есть»)
	relaxTTLDays         = 7  // календарных ≈ 5 торговых — потом шаг снимается
	relaxCooldownDays    = 2  // пауза контура после отката по анти-качелям
	relaxLossStreakMax   = 3  // убытков подряд на ослабленных порогах → откат
)

// RelaxStep — один активный шаг ослабления (порог ослаблен на Delta).
type RelaxStep struct {
	Param      string  `json:"param"`      // minScore | aiMinComp | aiMinRvol | rvol | compositeGate
	Delta      float64 `json:"delta"`      // положительное число = размер ослабления
	Day        string  `json:"day"`        // день применения (МСК)
	ExpiresDay string  `json:"expiresDay"` // день снятия по TTL (МСК)
	Level      int     `json:"level"`      // уровень лестницы (1..5)
}

// RelaxState — состояние контура ослабления простоя (персистентно в
// tune-live.json, ключ "relax"; старые файлы без ключа совместимы).
type RelaxState struct {
	ProposedSteps []RelaxStep `json:"proposedSteps,omitempty"`
	Steps         []RelaxStep `json:"steps,omitempty"`
	IdleDays      int         `json:"idleDays"`           // дней «0 входов + есть кандидаты» подряд
	LastDay       string      `json:"lastDay"`            // день последнего агрегата (МСК)
	Cooldown      string      `json:"cooldown,omitempty"` // МСК-день, до которого контур молчит
	LossStreak    int         `json:"lossStreak"`         // убытков подряд при активном ослаблении
	Note          string      `json:"note,omitempty"`     // человекочитаемое состояние (UI/лог)
}

// relaxLadder — лестница ослабления, от «мягкого» к «жёсткому»: имя параметра,
// шаг, суммарный кап ослабления.
func relaxLadder() []struct {
	param string
	step  float64
	cap   float64
} {
	return []struct {
		param string
		step  float64
		cap   float64
	}{
		{"minScore", relaxStepMinScore, relaxCapMinScore},
		{"aiMinComp", relaxStepAIComp, relaxCapAIComp},
		{"aiMinRvol", relaxStepAIRvol, relaxCapAIRvol},
		{"rvol", relaxStepRVOL, relaxCapRVOL},
		// композит-гейт — последний: «вход против медвежьего техфона» — класс
		// с win 26–33%, ослабляем только если всё остальное уже не помогло.
		{"compositeGate", relaxStepCompGate, relaxCapCompGate},
	}
}

// dayOf — МСК-день (текст) для агрегаторов контура.
func dayOf(now time.Time) string {
	return now.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02")
}

// dayAdd — МСК-день через n календарных дней.
func dayAdd(day string, n int) string {
	t, err := time.ParseInLocation("2006-01-02", day, time.FixedZone("MSK", 3*60*60))
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// ObserveIdle — дневной агрегатор простоя: движок вызывает раз в цикл с
// счётчиками дня (успешные новые входы; отклонения входов пороговыми гейтами
// из журнала кандидатов). Метод дешёвый (O(шагов)) — вызов на каждый цикл
// безопасен; день определяется по МСК. Возвращает человекочитаемое состояние
// (для лога/UI). Пороговые пороги меняются ТОЛЬКО в режиме apply.
func (p *LiveProvider) ObserveIdle(now time.Time, entries, thresholdRejects int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tbl.Relax == nil {
		p.tbl.Relax = &RelaxState{}
	}
	r := p.tbl.Relax
	day := dayOf(now)
	if day <= r.LastDay {
		return r.Note // агрегат дня уже посчитан
	}
	r.LastDay = day
	// Cooldown истёк — снимаем.
	if r.Cooldown != "" && day > r.Cooldown {
		r.Cooldown = ""
	}
	// TTL: снимаем протухшие шаги.
	if len(r.ProposedSteps) > 0 {
		alive := r.ProposedSteps[:0]
		for _, s := range r.ProposedSteps {
			if day <= s.ExpiresDay {
				alive = append(alive, s)
			} else {
				p.jrnl.log(JournalEntry{Ts: now.Format(time.RFC3339), Param: s.Param,
					Old: s.Delta, New: 0, Cell: "простой", Reason: "TTL ослабления истёк",
					Source: "idle-relax", Version: p.tbl.Version, Status: "proposed"})
			}
		}
		r.ProposedSteps = alive
	}
	switch {
	case entries > 0:
		// Торговля есть — серия простоя обнуляется (ослабленные шаги живут по TTL).
		r.IdleDays = 0
		r.LossStreak = 0
		r.Note = fmt.Sprintf("входы есть (%d за %s) — контур простоя в ожидании", entries, day)
	case thresholdRejects < relaxMinRejects:
		// Кандидатов нет вовсе: гейт не виноват — рынок пуст. Серия НЕ растёт,
		// но и не сбрасывается мгновенно? Честная семантика: сбрасываем —
		// «нет сигналов» не доказывает, что пороги виноваты.
		r.IdleDays = 0
		r.Note = fmt.Sprintf("кандидатов мало (%d отклонений < %d) — рынок пуст, ослаблять нечего", thresholdRejects, relaxMinRejects)
	default:
		r.IdleDays++
		r.Note = fmt.Sprintf("простой %d-й день (%d входов, %d пороговых отклонений)", r.IdleDays, entries, thresholdRejects)
	}
	// Триггер шага — только apply, вне cooldown, при достаточной серии.
	if r.IdleDays >= relaxIdleTriggerDays && r.Cooldown == "" && p.mode != ModeOff {
		if made, desc := p.relaxStepLocked(day, now); made {
			r.Note = desc
			log.Printf("[auto-tune] %s", desc)
		}
	}

	p.saveLocked()
	return r.Note
}

// fmtCapLeft — человекочитаемый запас капа.
func fmtCapLeft(left float64) string {
	return fmt.Sprintf("%.2f", left)
}

func capLeftOf(param string) float64 {
	for _, l := range relaxLadder() {
		if l.param == param {
			return l.cap
		}
	}
	return 0
}

// nextRelaxParam — следующий параметр лестницы и его запас до капа. Лестница
// проходится по уровню: сначала по одному шагу на каждом параметре
// (minScore → aiMinComp → aiMinRvol → rvol → compositeGate), потом второй
// виток — пока у каждого не исчерпан кап. Так каждое ослабление затрагивает
// один новый «контур» сразу, а не закапывает весь запас в первый параметр.
func (p *LiveProvider) nextRelaxParam() (string, float64) {
	cur := map[string]float64{}
	for _, s := range p.tbl.Relax.ProposedSteps {
		cur[s.Param] += s.Delta
	}
	hasRoom := [2]string{"", ""}
	capLeft := [2]float64{}
	for _, l := range relaxLadder() {
		left := l.cap - cur[l.param]
		if left < l.step-1e-9 {
			continue
		}
		if cur[l.param] <= 1e-9 && hasRoom[0] == "" {
			hasRoom[0], capLeft[0] = l.param, left // ещё без шага — первый виток
		}
		if hasRoom[1] == "" {
			hasRoom[1], capLeft[1] = l.param, left
		}
	}
	if hasRoom[0] != "" {
		return hasRoom[0], capLeft[0]
	}
	return hasRoom[1], capLeft[1]
}

// relaxStepLocked — один шаг ослабления (под p.mu). Возвращает (сделан, описание).
func (p *LiveProvider) relaxStepLocked(day string, now time.Time) (bool, string) {
	if p.tbl.Relax == nil { // прямой вызов без ObserveIdle (тесты/CLI)
		p.tbl.Relax = &RelaxState{}
	}
	r := p.tbl.Relax
	param, left := p.nextRelaxParam()
	if param == "" {
		// Пороги у полов (T285, 27.10.2026): если день всё равно ПОЛНОСТЬЮ
		// забанен запретами ячеек/осей (27.10: запрещены все 4 уровня оси
		// «ликв» + «режим боковик» — у любого кандидата есть уровень
		// ликвидности и режим, итого 2392 отклонения auto-tune = бан рынка),
		// ослаблять пороги бессмысленно. Последняя ступень лестницы — снять
		// ОДИН самый слабо обоснованный запрет (ось/ячейка с лучшей живой
		// статистикой); оси «тикер X» не трогаем — это бумажные запреты.
		if ok, desc := p.relaxBanLocked(now); ok {
			r.Note = desc
			return true, desc
		}
		return false, "простой: все ступени ослабления исчерпаны — пороги у полов, запретов контекста нет"
	}
	var step float64
	for _, l := range relaxLadder() {
		if l.param == param {
			step = l.step
		}
	}
	// min-score не опускается ниже пола относительно базового дефолта.
	if param == "minScore" && p.bases.MinScore > 0 {
		if floorDelta := p.bases.MinScore - FloorMinScore; floorDelta < left {
			if floorDelta <= 0 {
				return false, fmt.Sprintf("простой: min-score %.2f уже у пола %.2f — ослабление недоступно", p.bases.MinScore, FloorMinScore)
			}
			step = floorDelta // последний частичный шаг точно до пола
		}
	}
	if left < step {
		step = left
	}
	proposed := RelaxStep{Param: param, Delta: round2(step), Day: day, ExpiresDay: dayAdd(day, relaxTTLDays), Level: len(r.ProposedSteps)}
	if _, err := p.proposePolicyLocked("idle-relax", proposed, now); err != nil {
		return false, "исследование простоя не сохранено: " + err.Error()
	}
	r.ProposedSteps = append(r.ProposedSteps, proposed)
	r.IdleDays = 0 // окно наблюдения заново: эффект шага смотрим следующие дни
	desc := fmt.Sprintf("исследование простоя: кандидат %s −%.2f (до %s); пороги не изменены",
		relaxParamTitle(param), step, dayAdd(day, relaxTTLDays))
	r.Note = desc
	p.jrnl.log(JournalEntry{Ts: now.Format(time.RFC3339), Param: param,
		Old: 0, New: -step, Cell: "простой",
		Reason: fmt.Sprintf("простой %d дней: 0 входов при достатке кандидатов", relaxIdleTriggerDays),
		Source: "idle-relax", Version: p.tbl.Version, Status: "proposed"})
	return true, desc
}

// relaxBanLocked proposes a ban review after exhausting the parameter ladder.
// It preserves bans and their observations; win rate is only a hypothesis cue.
func (p *LiveProvider) relaxBanLocked(now time.Time) (bool, string) {
	var bestKey string
	var best *CellState
	pick := func(key string, st *CellState) {
		if st == nil || !st.Forbidden || strings.HasPrefix(key, "тикер ") {
			return
		}
		if best == nil {
			bestKey, best = key, st
			return
		}
		// Приоритет: группа с достаточной выборкой и лучшим WR; при равенстве —
		// большая выборка; контекстные группы без выборки — в конце.
		bOK, kOK := best.N >= MinCellN, st.N >= MinCellN
		switch {
		case kOK && !bOK:
			bestKey, best = key, st
		case kOK == bOK:
			bwr := 0.0
			if best.N > 0 {
				bwr = float64(best.Wins) / float64(best.N)
			}
			kwr := 0.0
			if st.N > 0 {
				kwr = float64(st.Wins) / float64(st.N)
			}
			if kwr > bwr || (kwr == bwr && st.N > best.N) {
				bestKey, best = key, st
			}
		}
	}
	for key, st := range p.tbl.Axes {
		pick(key, st)
	}
	for key, st := range p.tbl.Cells {
		pick(key, st)
	}
	if best == nil {
		return false, ""
	}
	payload := struct {
		Key    string
		Before CellState
	}{bestKey, *best}
	if _, err := p.proposePolicyLocked("idle-ban-review", payload, now); err != nil {
		return false, err.Error()
	}
	desc := "исследовательское предложение проверить запрет " + bestKey + "; запрет сохранён"
	p.tbl.Relax.Note = desc
	return true, desc
}

// relaxParamTitle — человекочитаемое имя параметра (журнал/UI).
func relaxParamTitle(p string) string {
	switch p {
	case "minScore":
		return "min-score"
	case "aiMinComp":
		return "ai-min-композит"
	case "aiMinRvol":
		return "ai-min-rvol"
	case "rvol":
		return "rvol"
	case "compositeGate":
		return "композит-гейт"
	}
	return p
}

// No execution threshold is derived from legacy Steps or ProposedSteps.

// RelaxCount — сколько шагов ослабления сейчас активно (для снимка сделки:
// версия профиля помечается «+ослN» — атрибуция «сделка на ослабленных порогах»).
func (p *LiveProvider) RelaxCount() int { return 0 }

// RelaxSummary — короткая строка состояния контура (UI/лог).
func (p *LiveProvider) RelaxSummary() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.tbl.Relax
	if r == nil {
		return "контур простоя: ожидание данных"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("кандидатов ослабления %d, серия простоя %d дн.", len(r.ProposedSteps), r.IdleDays))
	if r.Cooldown != "" {
		b.WriteString(", cooldown до " + r.Cooldown)
	}
	if r.Note != "" {
		b.WriteString(" — " + r.Note)
	}
	return b.String()
}
