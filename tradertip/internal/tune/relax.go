package tune

// Файл relax.go — контур ослабления простоя (IdleRelax, «адаптивная
// самонастройка в ОБЕ стороны»; решение владельца 24.10.2026 по разбору дня
// 23.10: 22 392 отклонений «боковик», 0 сделок — система молчала днями и
// не училась). Контур A (бандит, provider.go) только УЖЕСТОЧАЕТ пороги от
// флаговых дефолтов; контур B умеет ОСЛАБЛЯТЬ ниже дефолтов, когда торговля
// не ведётся, а кандидаты есть — и откатывать ослабление, если оно плодит
// убыток.
//
// Триггер: N торговых дней подряд «0 успешных входов И ≥ порога отклонений
// входов пороговыми гейтами» (min-score/RVOL/ai-min-*/композит-гейт/weak).
// Меньше порога отклонений — рынок пуст (сигналов нет вовсе), ослаблять
// нечего: гейт не виноват.
//
// Инварианты (нарушать нельзя):
//   - один шаг в сутки, лестница от «мягкого» к «жёсткому»;
//   - жёсткие полы: min-score не ниже FloorMinScore, капы ослабления по
//     каждому параметру (защитные гейты — нож/пик/вола/широта/дедлайн —
//     контур не трогает вовсе);
//   - шаги живут TTL-календарных дней (≈5 торговых), потом снимаются;
//   - анти-качели: серия убытков при активном ослаблении откатывает ВСЕ шаги
//     и ставит cooldown;
//   - в observe контур только СЧИТАЕТ и пишет в журнал «что бы ослабил»,
//     пороги не меняются.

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
	Steps      []RelaxStep `json:"steps,omitempty"`
	IdleDays   int         `json:"idleDays"`           // дней «0 входов + есть кандидаты» подряд
	LastDay    string      `json:"lastDay"`            // день последнего агрегата (МСК)
	Cooldown   string      `json:"cooldown,omitempty"` // МСК-день, до которого контур молчит
	LossStreak int         `json:"lossStreak"`         // убытков подряд при активном ослаблении
	Note       string      `json:"note,omitempty"`     // человекочитаемое состояние (UI/лог)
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
	if day == r.LastDay {
		return r.Note // агрегат дня уже посчитан
	}
	r.LastDay = day
	// Cooldown истёк — снимаем.
	if r.Cooldown != "" && day > r.Cooldown {
		r.Cooldown = ""
	}
	// TTL: снимаем протухшие шаги.
	if len(r.Steps) > 0 {
		alive := r.Steps[:0]
		for _, s := range r.Steps {
			if day <= s.ExpiresDay {
				alive = append(alive, s)
			} else {
				p.jrnl.log(JournalEntry{Ts: now.Format(time.RFC3339), Param: s.Param,
					Old: s.Delta, New: 0, Cell: "простой", Reason: "TTL ослабления истёк",
					Source: "idle-relax", Version: p.tbl.Version, Status: "applied"})
			}
		}
		r.Steps = alive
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
	if r.IdleDays >= relaxIdleTriggerDays && r.Cooldown == "" && p.mode == ModeApply {
		if made, desc := p.relaxStepLocked(day, now); made {
			r.Note = desc
			log.Printf("[auto-tune] %s", desc)
		}
	} else if r.IdleDays >= relaxIdleTriggerDays && p.mode == ModeObserve {
		// Observe: только сообщение о намерении — и в журнал параметров.
		next, _ := p.nextRelaxParam()
		msg := fmt.Sprintf("observe: простой %d дней — ослабил бы %s (+%s), но режим observe",
			r.IdleDays, next, fmtCapLeft(capLeftOf(next)))
		r.Note = msg
		p.jrnl.log(JournalEntry{Ts: now.Format(time.RFC3339), Param: next,
			Old: 0, New: 0, Cell: "простой", Reason: msg, Source: "idle-relax",
			Version: p.tbl.Version, Status: "proposed"})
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
	for _, s := range p.tbl.Relax.Steps {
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
	p.snapshotLocked("перед ослаблением простоя (idle-relax)") // откат из UI работает
	r.Steps = append(r.Steps, RelaxStep{Param: param, Delta: round2(step),
		Day: day, ExpiresDay: dayAdd(day, relaxTTLDays), Level: len(r.Steps)})
	p.tbl.Version++
	r.IdleDays = 0 // окно наблюдения заново: эффект шага смотрим следующие дни
	desc := fmt.Sprintf("простой: порог %s ослаблен на %.2f (суммарно; TTL до %s) — ждём входы",
		relaxParamTitle(param), step, dayAdd(day, relaxTTLDays))
	r.Note = desc
	p.jrnl.log(JournalEntry{Ts: now.Format(time.RFC3339), Param: param,
		Old: 0, New: -step, Cell: "простой",
		Reason: fmt.Sprintf("простой %d дней: 0 входов при достатке кандидатов", relaxIdleTriggerDays),
		Source: "idle-relax", Version: p.tbl.Version, Status: "applied"})
	return true, desc
}

// relaxBanLocked — снятие ОДНОГО полного запрета ячейки/оси контекста
// (последняя ступень лестницы ослабления простоя; T285, 27.10.2026). Контур B
// ослаблял только ПОРОГИ, а полный запрет ячейки они не чинят: запрещённая
// ось режет входы независимо от порогов, и день уходит в «2392 отклонения
// auto-tune, 0 входов движка». Выбор группы: максимум WR при N ≥ MinCellN,
// при отсутствии таких — любая контекстная группа с Forbidden (запрет без
// статистики — чистый «запрет-вампир»). Оси «тикер X» не трогаются: запрет
// конкретной бумаги — не контекст рынка. Снимок профиля делается — откат
// работает из UI. Возвращает (снят, описание).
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
	ts := now.Format(time.RFC3339)
	p.snapshotLocked("перед снятием запрета простоя (idle-relax)")
	best.Forbidden = false
	best.LastChange = ts
	best.SinceChange = 0
	p.tbl.Version++
	p.tbl.Updated = ts
	p.dirty = true
	desc := fmt.Sprintf("простой: снят полный запрет %q (последняя ступень ослабления; живая статистика N=%d WR=%.0f%% P/L %+.0f₽) — ждём входы",
		bestKey, best.N, 100*float64(best.Wins)/float64(best.N), best.PnL)
	p.jrnl.log(JournalEntry{Ts: ts, Param: "запрет ячейки", Old: 1, New: 0,
		Cell: bestKey, Reason: "простой при полном бане: пороги у полов, запреты не снимались контуром (T285 27.10.2026)",
		Source: "idle-relax", Version: p.tbl.Version, Status: "applied"})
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

// RelaxFeedback — анти-качели: исход закрытой сделки при АКТИВНОМ ослаблении.
// Серия убытков подряд откатывает все шаги и ставит cooldown (решение — в
// тот же день, не дожидаясь TTL). Вызывается из Observe (закрытие сделки).
func (p *LiveProvider) relaxFeedbackLocked(win bool, now time.Time) {
	r := p.tbl.Relax
	if r == nil || len(r.Steps) == 0 {
		return
	}
	if win {
		r.LossStreak = 0
		return
	}
	r.LossStreak++
	if r.LossStreak < relaxLossStreakMax {
		return
	}
	dropped := len(r.Steps)
	r.Steps = nil
	r.LossStreak = 0
	r.IdleDays = 0
	r.Cooldown = dayAdd(dayOf(now), relaxCooldownDays)
	r.Note = fmt.Sprintf("анти-качели: %d убытков подряд при ослабленных порогах — сняты все %d шагов, cooldown до %s",
		relaxLossStreakMax, dropped, r.Cooldown)
	log.Printf("[auto-tune] %s", r.Note)
	p.tbl.Version++
	p.jrnl.log(JournalEntry{Ts: now.Format(time.RFC3339), Param: "relax",
		Old: float64(dropped), New: 0, Cell: "простой",
		Reason: r.Note, Source: "idle-relax", Version: p.tbl.Version, Status: "applied"})
}

// applyRelaxLocked — вычитает активные ослабления из порогов (activeLocked).
// Вызывается ПОСЛЕ суммирования ужесточений: ослабление не может увести порог
// ниже жёсткого пола (min-score → FloorMinScore, капы по остальным).
func (p *LiveProvider) applyRelaxLocked(th *Thresholds) {
	r := p.tbl.Relax
	if r == nil || len(r.Steps) == 0 {
		return
	}
	for _, s := range r.Steps {
		switch s.Param {
		case "minScore":
			th.MinScoreAdd = round2(th.MinScoreAdd - s.Delta)
		case "aiMinComp":
			th.AIMinCompAdd = round2(th.AIMinCompAdd - s.Delta)
		case "aiMinRvol":
			th.AIMinRvolAdd = round2(th.AIMinRvolAdd - s.Delta)
		case "rvol":
			th.RVOLAdd = round2(th.RVOLAdd - s.Delta)
		case "compositeGate":
			th.CompositeGateSub = round2(th.CompositeGateSub - s.Delta)
		}
	}
	// Пол min-score: базовый дефолт минус ослабление не опускается ниже пола.
	if p.bases.MinScore > 0 && p.bases.MinScore+th.MinScoreAdd < FloorMinScore {
		th.MinScoreAdd = round2(FloorMinScore - p.bases.MinScore)
	}
	// Капы ослабления по остальным (защита от абсурда при ручном редактировании).
	if th.AIMinCompAdd < -relaxCapAIComp {
		th.AIMinCompAdd = -relaxCapAIComp
	}
	if th.AIMinRvolAdd < -relaxCapAIRvol {
		th.AIMinRvolAdd = -relaxCapAIRvol
	}
	if th.RVOLAdd < -relaxCapRVOL {
		th.RVOLAdd = -relaxCapRVOL
	}
	if th.CompositeGateSub < -relaxCapCompGate {
		th.CompositeGateSub = -relaxCapCompGate
	}
}

// RelaxCount — сколько шагов ослабления сейчас активно (для снимка сделки:
// версия профиля помечается «+ослN» — атрибуция «сделка на ослабленных порогах»).
func (p *LiveProvider) RelaxCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tbl.Relax == nil {
		return 0
	}
	return len(p.tbl.Relax.Steps)
}

// RelaxSummary — короткая строка состояния контура (UI/лог).
func (p *LiveProvider) RelaxSummary() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.tbl.Relax
	if r == nil {
		return "контур простоя: ожидание данных"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("ослаблений %d, серия простоя %d дн.", len(r.Steps), r.IdleDays))
	if r.Cooldown != "" {
		b.WriteString(", cooldown до " + r.Cooldown)
	}
	if r.Note != "" {
		b.WriteString(" — " + r.Note)
	}
	return b.String()
}
