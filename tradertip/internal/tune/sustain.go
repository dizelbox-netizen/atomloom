// Самоокупаемость в реальном времени (этап 6, раздел 4 ТЗ). Система в бою
// обязана непрерывно доказывать экономическую состоятельность:
//
//   - 4.1 Роллинг-метрики живой торговли (окно 20 торговых дней): net P/L,
//     PF, винрейт, Sharpe дневных P/L, просадка, средний R. Порог: PF < 1
//     ИЛИ P/L < 0 ИЛИ Sharpe < −1 → система АВТОМАТИЧЕСКИ спускается в
//     observe (параметры не трогаются, только диагностика и предложения),
//     ограничения сохраняются, новые входы запрещаются. Возврат в
//     apply требует независимой повторной проверки: восстановление метрик
//     и истечение кулдауна сами по себе не снимают блокировку деградации.
//   - 4.2 Экономика адаптера: вклад корректировок = Δ P/L текущего профиля
//     против дефолтных флагов на свежих окнах (контрфактическая оценка по
//     enriched-архиву). Вклад < 0 два окна подряд → независимая проверка.
//   - 4.4 Performance decay / kill-switch: еженедельно живой PF сверяется с
//     офлайн-ожиданием (night-sweep/replay); живой PF < 0.5 × ожидаемого два
//     сверки подряд → запрет новых входов, режим observe, уведомление;
//     действующий профиль и история ограничений сохраняются.
//   - 4.5 Ежедневный отчёт: DailyReport печатает «адаптер окупается/не
//     окупается», вклад корректировок, роллинг-метрики, статус контура.
//
// Состояние самонастройки и кривая сделок сохраняются. Перезапуск не снимает
// блокировку деградации и не служит допуском к применению правил.
package tune

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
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
	day     string // день закрытия, МСК
	pnl     float64
	r       float64
	outcome *trades.Trade
}

// Report учитывает закрытую сделку в роллинг-кривой (раздел 4.1). Вызывается
// движком для КАЖДОЙ закрытой сделки.
func (p *LiveProvider) Report(day time.Time, pnl, rMultiple float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rejectLearningOutcomeLocked(trades.Trade{ExitTime: day.Format(time.RFC3339Nano), PnL: pnl, RMultiple: rMultiple}, "unattributed_numeric_report")
}

// ledgerFile — формат файла роллинг-кривой (data/tune/trade_ledger.json).
// tradeRec имеет неэкспортированные поля, поэтому сериализуется через DTO.
type ledgerRecJSON struct {
	Day     string        `json:"day"` // день закрытия, МСК
	PnL     float64       `json:"pnl"`
	R       float64       `json:"r"`
	Outcome *trades.Trade `json:"outcome"`
}

type ledgerFile struct {
	Version          int             `json:"version"`
	Days             []ledgerRecJSON `json:"days"`
	UnverifiedLegacy string          `json:"unverifiedLegacy,omitempty"`
}

// loadLedger is retained for internal diagnostic/test compatibility. Invalid
// or unverified legacy data cannot become admitted performance observations.
func loadLedger(path string) []tradeRec {
	out, _, err := readLearningLedger(path)
	if err != nil {
		return nil
	}
	return out
}

func (p *LiveProvider) learningLedgerBytesLocked() ([]byte, error) {
	days := make([]ledgerRecJSON, 0, len(p.ledger))
	for _, t := range p.ledger {
		if t.outcome == nil {
			return nil, fmt.Errorf("performance record has no trade provenance")
		}
		days = append(days, ledgerRecJSON{Day: t.day, PnL: t.pnl, R: t.r, Outcome: t.outcome})
	}
	return json.Marshal(ledgerFile{Version: trades.LearningPolicyVersion, Days: days, UnverifiedLegacy: p.unverifiedLedger})
}

func (p *LiveProvider) learningLedgerFingerprintLocked() (string, error) {
	b, err := p.learningLedgerBytesLocked()
	if err != nil {
		return "", err
	}
	return historicalHash(b), nil
}

func (p *LiveProvider) saveLedgerLocked() error {
	b, err := p.learningLedgerBytesLocked()
	if err != nil {
		return err
	}
	return durablefile.Write(p.ledgerPath, b, 0600)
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

// FinancialSnapshot is a read-only copy for reconciliation with the dashboard's
// selected-account history. The rolling metrics and the records share a lock.
type FinancialSnapshot struct {
	Rolling      Metrics
	AvgR         float64
	Outcomes     []trades.Trade
	ObservedDays int
	Unreconciled bool
}

func (p *LiveProvider) SnapshotFinancials() FinancialSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := FinancialSnapshot{Outcomes: make([]trades.Trade, 0, len(p.ledger))}
	s.Rolling, s.AvgR = p.rollingMetrics()
	s.Unreconciled = p.tbl.BanditEvidence != nil && p.tbl.BanditEvidence.Status == "unreconciled"
	days := make(map[string]bool, RollingWindow)
	for _, row := range p.ledger {
		if row.outcome == nil {
			s.Unreconciled = true
			continue
		}
		s.Outcomes = append(s.Outcomes, trades.CopyTrade(*row.outcome))
		if len(days) < RollingWindow {
			days[row.day] = true
		}
	}
	s.ObservedDays = len(days)
	return s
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

// checkSustainability retains the current profile and holds new entries on
// degradation. Recovered metrics only request independent revalidation.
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
			p.recordEntryHoldLocked(st.Reason)
			if len(p.tbl.Versions) > 0 {
				p.proposeRollbackLocked(nowT, "performance degradation; entry hold retained")
			}
			p.mode = ModeObserve
			p.tbl.Mode = ModeObserve
			p.dirty = true
			p.jrnl.log(JournalEntry{Ts: ts, Param: "режим самонастройки", Cell: "глобально",
				Reason: "ДЕГРАДАЦИЯ: " + st.Reason + " → observe; новые входы запрещены, ограничения сохранены",
				Source: "самоокупаемость", Version: p.tbl.Version, Status: "applied"})
		}
		return
	}

	// — Восстановление после деградации (новое окно после кулдауна) —
	if st.Degraded && sustainableNow(m) {
		cd := parseOr(st.CooldownUntil, time.Time{})
		if !cd.IsZero() && nowT.After(cd) && !st.Sustainable {
			st.Sustainable = true
			st.Reason = fmt.Sprintf("rolling metrics recovered (PnL %.2f, PF %.2f); independent revalidation required", m.PnL, m.PF)
			p.dirty = true
			p.jrnl.log(JournalEntry{Ts: ts, Param: "revalidation", Cell: "global",
				Reason: st.Reason, Source: "sustainability", Version: p.tbl.Version, Status: "proposed"})
		}
		return // no automatic activation, including when the owner selected off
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
	Windows  []EconWindow
	Action   string // "" | "review_required" | "invalid_data"; never a release
	Reason   string
	Evidence HistoricalEvidence
}

type EconWindow struct {
	ContributionKnown bool
	UnknownN          int
	Scope             string
	Reason            string
	From, To          string
	Contribution      float64 // Δ P/L профиля против дефолтов, ₽
	BlockedN          int     // сделок, блокированных профилем
	BlockedWinners    int     // из них прибыльных — «цена ложных срабатываний»
	N                 int
}

// CheckEconomics — контрфактическая оценка профиля на двух последних окнах по
// enriched-архиву. Вклад < 0 оба окна → запрос независимой проверки.\n// Подмножество сделок не разрешает откат ограничений торгового профиля.
// Работает под мьютексом провайдера: профиль и откат должны быть атомарны.
func (p *LiveProvider) CheckEconomics(all []trades.Trade, nowT time.Time) EconomicsReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	checked, evidence, err := historicalEvidence(all, struct {
		Bases Bases
		Table *LiveTable
	}{p.bases, p.tbl}, nowT)
	rep := EconomicsReport{Evidence: evidence}
	if err != nil {
		rep.Action, rep.Reason = "invalid_data", err.Error()
		return rep
	}
	windows := EconomicsOf(checked, p.bases, p.tbl)
	rep.Windows = windows
	for _, window := range windows {
		if !window.ContributionKnown {
			rep.Action = "insufficient_policy_context"
			rep.Reason = "historical gate inputs or flag bases unavailable; contribution withheld"
			return rep
		}
	}
	// Вклад < 0 два окна подряд → откат последнего пакета корректировок.
	if len(rep.Windows) == 2 &&
		rep.Windows[0].Contribution < 0 && rep.Windows[1].Contribution < 0 {
		rep.Action = "review_required"
		rep.Reason = "negative closed-trade subset contribution; no causal portfolio comparison or authorized rollback"
		p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "historical economics review", Cell: "global",
			Reason: rep.Reason, Source: "economics-diagnostic", Version: p.tbl.Version, Status: rep.Action})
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
		win := EconWindow{From: days[lo], To: days[hi-1], ContributionKnown: true, Scope: ClosedTradeSubsetScope}
		var livePnL, defPnL float64
		for _, d := range days[lo:hi] {
			for _, i := range byDay[d] {
				tr := all[i]
				win.N++
				defPnL += tr.PnL
				allowed, unknown := profileViewAssessment(tr, bases, tbl)
				if unknown != "" {
					win.UnknownN++
					win.ContributionKnown = false
					win.Reason = unknown
					continue
				}
				if !allowed {
					win.BlockedN++
					if tr.PnL > 0 {
						win.BlockedWinners++
					}
					continue
				}
				livePnL += tr.PnL
			}
		}
		if win.ContributionKnown {
			win.Contribution = math.Round((livePnL-defPnL)*100) / 100
		}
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
	allowed, unknown := profileViewAssessment(tr, bases, tbl)
	return allowed && unknown == ""
}

// A basic recorded-trade projection is diagnostic only. Extended execution
// gates require contemporaneous inputs and flag bases absent from this archive.
func profileViewAssessment(tr trades.Trade, bases Bases, tbl *LiveTable) (bool, string) {
	if math.IsNaN(tr.PnL) || math.IsInf(tr.PnL, 0) {
		return false, "nonfinite_outcome"
	}
	if reason := trades.ContextLearningExclusion(tr); reason != "" {
		return false, reason
	}
	entry, err := time.Parse(time.RFC3339Nano, tr.EntryTime)
	if err != nil && tblHasCorrections(tbl) {
		return false, "entry_time_unavailable"
	}
	entry = trades.DecisionTime(tr)
	th, err := resolvePolicyThresholds(tbl, EntryCtx{Hour: entry.In(moscow).Hour(), Regime: tr.Regime, Turnover: tr.EntryTurnover, Vol: tr.Vol, Ticker: tr.Ticker})
	if err != nil {
		return false, "invalid_policy_composition"
	}
	if th.Forbidden {
		return false, ""
	}
	extra := th
	extra.MinScoreAdd, extra.RVOLAdd, extra.TurnMult, extra.Forbidden = 0, 0, 0, false
	if thresholdAdjustmentsPresent(extra) {
		return false, "gate_inputs_and_flag_bases_unavailable"
	}
	if th.MinScoreAdd > 0 && bases.MinScore > 0 {
		if tr.ContextSource == "" || math.IsNaN(tr.Score) || math.IsInf(tr.Score, 0) {
			return false, "entry_score_unavailable"
		}
		if tr.Score < bases.MinScore+th.MinScoreAdd {
			return false, ""
		}
	}
	if th.RVOLAdd > 0 && bases.RVOLMin > 0 {
		if tr.EntryRvol <= 0 || math.IsNaN(tr.EntryRvol) || math.IsInf(tr.EntryRvol, 0) {
			return false, "entry_rvol_unavailable"
		}
		if tr.EntryRvol < bases.RVOLMin+th.RVOLAdd {
			return false, ""
		}
	}
	if th.TurnMult > 1 && bases.MinTurnover > 0 {
		if tr.EntryTurnover <= 0 || math.IsNaN(tr.EntryTurnover) || math.IsInf(tr.EntryTurnover, 0) {
			return false, "entry_turnover_unavailable"
		}
		if tr.EntryTurnover < bases.MinTurnover*th.TurnMult {
			return false, ""
		}
	}
	return true, ""
}

// activeThresholds — пороги профиля tbl для контекста (чистая функция:
// глобальная линия + первое специфичное правило, аддитивно).
func activeThresholds(tbl *LiveTable, c EntryCtx) Thresholds {
	th, err := resolvePolicyThresholds(tbl, c)
	if err != nil {
		return Thresholds{Forbidden: true}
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

// CheckDecay holds new entries on repeated performance decay. It never
// resets execution restrictions or consumes policy history.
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
	st.Degraded = true
	st.Sustainable = false
	p.recordEntryHoldLocked(st.Reason)
	p.mode = ModeObserve
	p.tbl.Mode = ModeObserve
	p.dirty = true
	p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "профиль самонастройки", Cell: "глобально",
		Reason: "KILL-SWITCH: " + st.Reason + " → новые входы запрещены; действующие ограничения сохранены",
		Source: "decay", Version: p.tbl.Version, Status: "held"})
	return "kill-switch"
}

// Rollback planning never consumes history or replaces the current policy.
func (p *LiveProvider) proposeRollbackLocked(at time.Time, why string) (*PolicyProposal, error) {
	if len(p.tbl.Versions) == 0 {
		return nil, fmt.Errorf("policy history is empty")
	}
	previous := cloneProfileSnapshot(p.tbl.Versions[len(p.tbl.Versions)-1])
	return p.proposePolicyLocked("rollback", struct {
		Reason   string
		Previous ProfileSnapshot
	}{why, previous}, at)
}

// snapshotLocked retains a detached copy of the current execution profile.
func (p *LiveProvider) snapshotLocked(reason string) {
	snap := ProfileSnapshot{
		Version: p.tbl.Version,
		Applied: time.Now().Format(time.RFC3339),
		Reason:  reason,
		Status:  "applied",
		Global:  cloneCell(p.tbl.Global),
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
		if v == nil {
			out[k] = nil
			continue
		}
		out[k] = cloneCell(v)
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
