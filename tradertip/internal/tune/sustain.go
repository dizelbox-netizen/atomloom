// Самоокупаемость в реальном времени (этап 6, раздел 4 ТЗ). Система в бою
// обязана непрерывно доказывать экономическую состоятельность:
//
//   - 4.1 Роллинг-метрики живой торговли (окно 20 торговых дней): net P/L,
//     PF, винрейт, Sharpe дневных P/L, просадка, средний R. Порог: PF < 1
//     ИЛИ P/L < 0 ИЛИ Sharpe < −1 → система АВТОМАТИЧЕСКИ спускается в
//     observe (параметры не трогаются, только диагностика и предложения),
//     последний применённый пакет корректировок откатывается. Возврат в
//     apply — только после восстановления метрик на новом окне после
//     кулдауна (5 торговых дней).
//   - 4.2 Экономика адаптера: вклад корректировок = Δ P/L текущего профиля
//     против дефолтных флагов на свежих окнах (контрфактическая оценка по
//     enriched-архиву). Вклад < 0 два окна подряд → откат последнего пакета.
//   - 4.4 Performance decay / kill-switch: еженедельно живой PF сверяется с
//     офлайн-ожиданием (night-sweep/replay); живой PF < 0.5 × ожидаемого два
//     сверки подряд → kill-switch: откат к последнему подтверждённому
//     профилю, затем к флаговым дефолтам, режим observe, уведомление.
//   - 4.5 Ежедневный отчёт: DailyReport печатает «адаптер окупается/не
//     окупается», вклад корректировок, роллинг-метрики, статус контура.
//
// Состояние самонастройки переживает рестарт (LiveTable.Sustain); кривая
// сделок роллинга — в памяти процесса (после рестарта копится заново, окно
// честно переоткрывается — это не искажает вердикт, лишь откладывает его).
package tune

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

// Пороги самоокупаемости (раздел 4 ТЗ; константы пакета — единая точка правды).
// 05.10.2026 (решение пользователя): контур агрессивнее — кулдаун после
// деградации 5 → 1 торговый день, окно экономики 10 → 5 дней; роллинг-окно
// 20 дней не тронуто (вердикт «окупается» на коротком окне шумит слишком сильно).
const (
	RollingWindow   = 20   // торговых дней в роллинг-окне
	PFFloor         = 1.0  // rolling PF ниже — не окупается
	SharpeFloor     = -1.0 // rolling дневной Sharpe ниже — не окупается
	CooldownDays    = 1    // торговых дней наблюдения после деградации
	EconomicsWindow = 5    // торговых дней в окне экономики адаптера
	DecayFactor     = 0.5  // живой PF < 0.5 × ожидаемого — расхождение
	DecayChecks     = 2    // сколько еженедельных сверок подряд → kill-switch
)

// SustainState — состояние контура самоокупаемости (персистентно).
type SustainState struct {
	Sustainable   bool   `json:"sustainable"`
	Status        string `json:"status"` // apply | observe | cooldown | rollback
	Degraded      bool   `json:"degraded,omitempty"`
	DegradeDay    string `json:"degradeDay,omitempty"`
	CooldownUntil string `json:"cooldownUntil,omitempty"`
	Reason        string `json:"reason,omitempty"`
	DecayCount    int    `json:"decayCount,omitempty"`
	LastDecay     string `json:"lastDecay,omitempty"`
}

// tradeRec — учётная запись закрытой сделки для роллинг-метрик (все сделки,
// включая принятые от брокера без снимка контекста).
type tradeRec struct {
	day string // день закрытия, МСК
	pnl float64
	r   float64
}

// Report учитывает закрытую сделку в роллинг-кривой (раздел 4.1). Вызывается
// движком для КАЖДОЙ закрытой сделки.
func (p *LiveProvider) Report(day time.Time, pnl, rMultiple float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ledger = append(p.ledger, tradeRec{day: day.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02"), pnl: pnl, r: rMultiple})
	// Леджер ограничен: 20 торговых дней сделок — с запасом храним хвост.
	if len(p.ledger) > 10000 {
		p.ledger = p.ledger[len(p.ledger)-5000:]
	}
	p.saveLedgerLocked()
	p.checkSustainability(day)
}

// ledgerFile — формат файла роллинг-кривой (data/tune/trade_ledger.json).
// tradeRec имеет неэкспортированные поля, поэтому сериализуется через DTO.
type ledgerRecJSON struct {
	Day string  `json:"day"` // день закрытия, МСК
	PnL float64 `json:"pnl"`
	R   float64 `json:"r"`
}

type ledgerFile struct {
	Days []ledgerRecJSON `json:"days"`
}

// loadLedger читает кривую с диска; отсутствие файла — не ошибка (пустая история).
func loadLedger(path string) []tradeRec {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f ledgerFile
	if json.Unmarshal(b, &f) != nil {
		return nil // битый файл начинаем с пустого окна, не роняя движок
	}
	if len(f.Days) > 5000 {
		f.Days = f.Days[len(f.Days)-5000:]
	}
	out := make([]tradeRec, 0, len(f.Days))
	for _, d := range f.Days {
		out = append(out, tradeRec{day: d.Day, pnl: d.PnL, r: d.R})
	}
	return out
}

// saveLedgerLocked атомарно перезаписывает файл кривой (файл крошечный — до
// нескольких тысяч записей, переписывать целиком дешевле и надёжнее журнала).
func (p *LiveProvider) saveLedgerLocked() {
	days := make([]ledgerRecJSON, 0, len(p.ledger))
	for _, t := range p.ledger {
		days = append(days, ledgerRecJSON{Day: t.day, PnL: t.pnl, R: t.r})
	}
	b, err := json.Marshal(ledgerFile{Days: days})
	if err != nil {
		return
	}
	tmp := p.ledgerPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, p.ledgerPath)
}

// rollingMetrics — метрики последних RollingWindow торговых дней (по дням,
// присутствующим в леджере).
func (p *LiveProvider) rollingMetrics() (Metrics, float64) {
	if len(p.ledger) == 0 {
		return Metrics{}, 0
	}
	days := make([]string, 0, 32)
	seen := map[string]bool{}
	for _, t := range p.ledger {
		if !seen[t.day] {
			seen[t.day] = true
			days = append(days, t.day)
		}
	}
	sort.Strings(days)
	if len(days) > RollingWindow {
		days = days[len(days)-RollingWindow:]
	}
	cutoff := days[0]
	var pnls []float64
	var rSum float64
	rN := 0
	for _, t := range p.ledger {
		if t.day < cutoff {
			continue
		}
		pnls = append(pnls, t.pnl)
		if t.r != 0 {
			rSum += t.r
			rN++
		}
	}
	m := metricsFromPnL(pnls)
	avgR := 0.0
	if rN > 0 {
		avgR = rSum / float64(rN)
	}
	return m, avgR
}

// sustainableNow — порог самоокупаемости (4.1): PF ≥ 1, P/L ≥ 0, Sharpe ≥ флоора.
// PF == 0 — это окно БЕЗ убыточных сделок (делить не на что): лучший исход,
// а не провал. Раньше такое окно (одни победы, PF 0.00 < 1) опускало систему
// в observe и откатывало пакет (05.10.2026: P/L +852₽, 0 убытков → «деградация»).
func sustainableNow(m Metrics) bool {
	if m.PnL < 0 || m.Sharpe < SharpeFloor {
		return false
	}
	return m.PF >= PFFloor || m.PF == 0
}

// checkSustainability — контроллер 4.1/4.4: деградация → observe + откат
// последнего пакета; восстановление после кулдауна → apply; kill-switch по decay.
func (p *LiveProvider) checkSustainability(nowT time.Time) {
	st := p.tbl.Sustain
	if st == nil {
		st = &SustainState{Sustainable: true, Status: p.mode}
		p.tbl.Sustain = st
	}
	m, avgR := p.rollingMetrics()
	ts := nowT.Format(time.RFC3339)

	// — Деградация живого apply —
	if p.mode == ModeApply && !sustainableNow(m) {
		if !st.Degraded {
			st.Degraded = true
			st.Sustainable = false
			st.DegradeDay = ts
			st.CooldownUntil = nowT.AddDate(0, 0, CooldownDays*7/5).Format(time.RFC3339) // 5 торговых ≈ 7 календарных
			st.Status = ModeObserve
			st.Reason = fmt.Sprintf("роллинг %d дн.: P/L %+.0f₽, PF %.2f, Sharpe %.2f — порог самоокупаемости не достигнут", RollingWindow, m.PnL, m.PF, m.Sharpe)
			// Откат последнего применённого пакета корректировок + downgrade.
			if p.rollbackLocked(nowT, "деградация самоокупаемости") {
				st.Status = "rollback"
			}
			p.mode = ModeObserve
			p.tbl.Mode = ModeObserve
			p.dirty = true
			p.jrnl.log(JournalEntry{Ts: ts, Param: "режим самонастройки", Cell: "глобально",
				Reason: "ДЕГРАДАЦИЯ: " + st.Reason + " → observe, последний пакет корректировок откатен; алерт в TUI",
				Source: "самоокупаемость", Version: p.tbl.Version, Status: "applied"})
		}
		return
	}

	// — Восстановление после деградации (новое окно после кулдауна) —
	if st.Degraded && sustainableNow(m) {
		cd := parseOr(st.CooldownUntil, time.Time{})
		if !cd.IsZero() && nowT.After(cd) {
			st.Degraded = false
			st.Sustainable = true
			st.Status = ModeApply
			st.CooldownUntil = ""
			st.Reason = fmt.Sprintf("восстановлено на новом окне: P/L %+.0f₽, PF %.2f, Sharpe %.2f", m.PnL, m.PF, m.Sharpe)
			p.mode = ModeApply
			p.tbl.Mode = ModeApply
			p.dirty = true
			p.jrnl.log(JournalEntry{Ts: ts, Param: "режим самонастройки", Cell: "глобально",
				Reason: "ВОССТАНОВЛЕНИЕ: " + st.Reason + " → apply", Source: "самоокупаемость",
				Version: p.tbl.Version, Status: "applied"})
		}
		return
	}

	// — Обычный мониторинг —
	st.Sustainable = sustainableNow(m) || !p.ledgerFull()
	if p.mode == ModeApply {
		st.Status = ModeApply
	} else if st.Degraded {
		st.Status = ModeObserve
	}
	_ = avgR
}

// ledgerFull — в леджере уже полное роллинг-окно (до этого суждение по метрикам
// преждевременно: мало данных — не считаем систему неокупаемой).
func (p *LiveProvider) ledgerFull() bool {
	seen := map[string]bool{}
	n := 0
	for _, t := range p.ledger {
		if !seen[t.day] {
			seen[t.day] = true
			n++
		}
	}
	return n >= RollingWindow
}

// EconomicsReport — отчёт «экономики адаптера» (4.2): вклад корректировок
// против дефолтных флагов на свежих окнах.
type EconomicsReport struct {
	Windows []EconWindow
	Action  string // "" | "rolled-back"
}

type EconWindow struct {
	From, To       string
	Contribution   float64 // Δ P/L профиля против дефолтов, ₽
	BlockedN       int     // сделок, блокированных профилем
	BlockedWinners int     // из них прибыльных — «цена ложных срабатываний»
	N              int
}

// CheckEconomics — контрфактическая оценка профиля на двух последних окнах по
// enriched-архиву. Вклад < 0 оба окна → откат последнего пакета (4.2).
// Работает под мьютексом провайдера: профиль и откат должны быть атомарны.
func (p *LiveProvider) CheckEconomics(all []trades.Trade, nowT time.Time) EconomicsReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	rep := EconomicsReport{}
	windows := EconomicsOf(all, p.bases, p.tbl)
	rep.Windows = windows
	// Вклад < 0 два окна подряд → откат последнего пакета корректировок.
	if len(rep.Windows) == 2 &&
		rep.Windows[0].Contribution < 0 && rep.Windows[1].Contribution < 0 {
		if p.rollbackLocked(nowT, "экономика адаптера отрицательна два окна подряд") {
			rep.Action = "rolled-back"
		}
	}
	return rep
}

// EconomicsOf — чистая контрфактическая оценка профиля tbl на двух последних
// окнах архива (используется провайдером и метанаблюдателем).
func EconomicsOf(all []trades.Trade, bases Bases, tbl *LiveTable) []EconWindow {
	days, byDay := splitByDays(all)
	if len(days) < 2*EconomicsWindow {
		return nil
	}
	var out []EconWindow
	for w := 0; w < 2; w++ {
		hi := len(days) - w*EconomicsWindow
		lo := hi - EconomicsWindow
		if lo < 0 {
			break
		}
		win := EconWindow{From: days[lo], To: days[hi-1]}
		var livePnL, defPnL float64
		for _, d := range days[lo:hi] {
			for _, i := range byDay[d] {
				tr := all[i]
				win.N++
				defPnL += tr.PnL
				if !profileAllowsView(tr, bases, tbl) {
					win.BlockedN++
					if tr.PnL > 0 {
						win.BlockedWinners++
					}
					continue
				}
				livePnL += tr.PnL
			}
		}
		win.Contribution = math.Round((livePnL-defPnL)*100) / 100
		out = append(out, win)
	}
	return out
}

// profileAllowsView — пропустил бы профиль tbl сделку (чистая функция).
// ВАЖНО (методология): архив — сделки ДЕФОЛТНОГО профиля, поэтому блокируют
// только КОРРЕКЦИИ (добавки > 0), а не базовые флаги: пустая таблица = дефолт =
// пропуск всего, иначе в «вклад корректировок» затесался бы эффект смены
// флагов, а не эффект самонастройки.
func profileAllowsView(tr trades.Trade, bases Bases, tbl *LiveTable) bool {
	th := activeThresholds(tbl, EntryCtx{
		Hour:     hourOfRFC3339(tr.EntryTime),
		Regime:   tr.Regime,
		Turnover: tr.EntryTurnover,
		Vol:      tr.Vol,
	})
	if th.Forbidden {
		return false
	}
	if th.MinScoreAdd > 0 && tr.Score > 0 && bases.MinScore > 0 && tr.Score < bases.MinScore+th.MinScoreAdd {
		return false
	}
	if th.RVOLAdd > 0 && tr.EntryRvol > 0 && bases.RVOLMin > 0 && tr.EntryRvol < bases.RVOLMin+th.RVOLAdd {
		return false
	}
	if th.TurnMult > 1 && tr.EntryTurnover > 0 && bases.MinTurnover > 0 && tr.EntryTurnover < bases.MinTurnover*th.TurnMult {
		return false
	}
	return true
}

// activeThresholds — пороги профиля tbl для контекста (чистая функция:
// глобальная линия + первое специфичное правило, аддитивно).
func activeThresholds(tbl *LiveTable, c EntryCtx) Thresholds {
	th := Thresholds{}
	if g := tbl.Global; g != nil && g.tightened() {
		th.MinScoreAdd = round2(float64(g.MinScoreSteps) * StepMinScore)
		th.RVOLAdd = round2(float64(g.RVOLSteps) * StepRVOL)
		th.TurnMult = turnMult(g.TurnSteps)
		th.Forbidden = g.Forbidden
	}
	for i, key := range ctxKeys(c) {
		var st *CellState
		if i == 0 {
			st = tbl.Cells[key]
		} else {
			st = tbl.Axes[key]
		}
		if !st.tightened() {
			continue
		}
		th.MinScoreAdd = round2(th.MinScoreAdd + float64(st.MinScoreSteps)*StepMinScore)
		th.RVOLAdd = round2(th.RVOLAdd + float64(st.RVOLSteps)*StepRVOL)
		if m := turnMult(st.TurnSteps); m > 1 {
			if th.TurnMult < 1 {
				th.TurnMult = 1
			}
			th.TurnMult = round2(th.TurnMult * m)
		}
		th.Forbidden = th.Forbidden || st.Forbidden
		break
	}
	if th.TurnMult < 1 {
		th.TurnMult = 1
	}
	return th
}

func hourOfRFC3339(s string) int {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.In(time.FixedZone("MSK", 3*60*60)).Hour()
}

// SetExpectation — офлайн-ожидание PF (из night-sweep/walk-forward) для
// детекции decay (4.4). Вызывается ночной горутиной.
func (p *LiveProvider) SetExpectation(pf float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.expectedPF = pf
}

// CheckDecay — еженедельная сверка живого PF с офлайн-ожиданием (4.4).
// Живой PF < 0.5 × ожидаемого DecayChecks сверок подряд → kill-switch:
// откат к флаговым дефолтам (все обученные ужесточения снимаются),
// режим observe, уведомление в журнал.
func (p *LiveProvider) CheckDecay(nowT time.Time) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.tbl.Sustain
	if st == nil {
		st = &SustainState{Sustainable: true, Status: p.mode}
		p.tbl.Sustain = st
	}
	if p.expectedPF <= 0 || len(p.ledger) == 0 {
		return "" // ожидания нет — сверка невозможна (не ошибка)
	}
	// Сверка не чаще раза в неделю.
	last := parseOr(st.LastDecay, time.Time{})
	if !last.IsZero() && nowT.Sub(last) < 7*24*time.Hour {
		return ""
	}
	st.LastDecay = nowT.Format(time.RFC3339)
	m, _ := p.rollingMetrics()
	if m.PF < DecayFactor*p.expectedPF {
		st.DecayCount++
	} else {
		st.DecayCount = 0
	}
	if st.DecayCount < DecayChecks {
		p.dirty = true
		return ""
	}
	// — KILL-SWITCH —
	st.DecayCount = 0
	st.Status = ModeObserve
	st.Reason = fmt.Sprintf("kill-switch: живой PF %.2f < %.1f × ожидаемого %.2f в %d сверках подряд — нестационарность/переобучение", m.PF, DecayFactor, p.expectedPF, DecayChecks)
	p.resetToDefaultsLocked()
	p.mode = ModeObserve
	p.tbl.Mode = ModeObserve
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль самонастройки", Cell: "глобально",
		Reason: "KILL-SWITCH: " + st.Reason + " → откат к флаговым дефолтам, режим observe, требуется внимание пользователя",
		Source: "decay", Version: p.tbl.Version, Status: "rolled-back"})
	return "kill-switch"
}

// resetToDefaultsLocked снимает ВСЕ обученные ужесточения (к флагам запуска).
func (p *LiveProvider) resetToDefaultsLocked() {
	p.tbl.Global = nil
	p.tbl.Cells = map[string]*CellState{}
	p.tbl.Axes = map[string]*CellState{}
	p.tbl.Version++
	p.dirty = true
}

// rollbackLocked откатывает ПОСЛЕДНИЙ применённый пакет корректировок по цепочке
// версий (4.4: «rollback всегда доступен»). Возвращает true, если откат был.
func (p *LiveProvider) rollbackLocked(nowT time.Time, why string) bool {
	if len(p.tbl.Versions) == 0 {
		return false
	}
	prev := p.tbl.Versions[len(p.tbl.Versions)-1]
	p.tbl.Versions = p.tbl.Versions[:len(p.tbl.Versions)-1]
	// Восстанавливаем состояние предыдущей версии.
	p.tbl.Global = prev.Global
	p.tbl.Cells = prev.Cells
	p.tbl.Axes = prev.Axes
	p.tbl.Version = prev.Version + 1 // новая версия поверх отката
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль самонастройки",
		Cell: "глобально", Reason: fmt.Sprintf("откат версии v%d к v%d (%s): %s", prev.Version+1, prev.Version, why, prev.Reason),
		Source: "rollback", Version: p.tbl.Version, Status: "rolled-back"})
	return true
}

// snapshotLocked — зафиксировать текущее состояние в цепочке версий ПЕРЕД
// применением нового изменения (вызывается из record()).
func (p *LiveProvider) snapshotLocked(reason string) {
	snap := ProfileSnapshot{
		Version: p.tbl.Version,
		Applied: time.Now().Format(time.RFC3339),
		Reason:  reason,
		Status:  "applied",
		Global:  p.tbl.Global,
		Cells:   copyStates(p.tbl.Cells),
		Axes:    copyStates(p.tbl.Axes),
	}
	p.tbl.Versions = append(p.tbl.Versions, snap)
	// Цепочка ограничена: последние 20 пакетов.
	if len(p.tbl.Versions) > 20 {
		p.tbl.Versions = p.tbl.Versions[len(p.tbl.Versions)-20:]
	}
}

func copyStates(m map[string]*CellState) map[string]*CellState {
	out := make(map[string]*CellState, len(m))
	for k, v := range m {
		cp := *v
		out[k] = &cp
	}
	return out
}

// DailyReport — ежедневный отчёт самоокупаемости (4.5): печатаемая сводка
// для ночного цикла/TUI.
func (p *LiveProvider) DailyReport(nowT time.Time) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var b strings.Builder
	m, avgR := p.rollingMetrics()
	st := p.tbl.Sustain
	mode := p.mode
	status := mode
	contrib := ""
	if st != nil {
		status = st.Status
	}
	if p.tbl.Candidate != nil && p.tbl.Candidate.Status == "shadow" {
		contrib = fmt.Sprintf("; канарейка с %s: день %d/%d", p.tbl.Candidate.Started[:10], len(p.tbl.Candidate.Days), ShadowDays)
	}
	state := "окупается"
	if !sustainableNow(m) {
		state = "не окупается"
	}
	if len(p.ledger) < 2 {
		state = "данных мало"
	}
	winPct := 0.0
	if m.N > 0 {
		winPct = 100 * float64(m.Wins) / float64(m.N)
	}
	pf := fmt.Sprintf("%.2f", m.PF)
	if m.PnL > 0 && m.PF == 0 {
		pf = "∞" // убыточных сделок в окне нет — делить не на что
	}
	fmt.Fprintf(&b, "[self-sustain] %s | режим %s | роллинг %d дн.: сделок %d, P/L %+.0f₽, PF %s, win %.0f%%, Sharpe %.2f, DD %.0f₽, Rср %+.2f%s",
		state, status, RollingWindow, m.N, m.PnL, pf, winPct, m.Sharpe, m.MaxDD, avgR, contrib)
	if st != nil && st.Reason != "" {
		fmt.Fprintf(&b, " | %s", st.Reason)
	}
	return b.String()
}
