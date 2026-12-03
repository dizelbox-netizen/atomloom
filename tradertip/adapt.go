package main

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/trades"
)

// adaptiveConfig — параметры адаптивной обратной связи (рефлексии): программа
// следит за исходом закрытых сделок и меняет своё поведение, чтобы гасить серии
// убытков и не входить в устойчиво убыточные бумаги.
type adaptiveConfig struct {
	Streak    int     // после N подряд идущих убыточных сделок — входить мельче
	Scale     float64 // множитель размера входа при достигнутой серии убытков (0<Scale<=1)
	BlockWR   float64 // блокировать тикер, если его Win Rate < этого значения (0 — выключено)
	MinTrades int     // мин. число закрытых сделок тикера, чтобы решать о блокировке
}

// tickerStat — накопленная статистика закрытых сделок по одному тикеру.
type tickerStat struct {
	n    int     // число закрытых сделок
	wins int     // из них прибыльных
	pnl  float64 // суммарный реализованный P/L
}

// losses возвращает число УБЫТОЧНЫХ закрытых сделок по тикеру. Порог блокировки
// «устойчиво убыточного» тикера считается именно по ним (а не по общему числу сделок),
// чтобы 2–3 мелких слива подряд не требовали десятков сделок для срабатывания.
func (s *tickerStat) losses() int {
	if s == nil {
		return 0
	}
	return s.n - s.wins
}

// adaptive — замкнутый контур самоанализа. Накапливает статистику закрытых
// сделок (серию убытков и per-ticker P/L) и выставляет движку два параметра:
//   - scale()   — множитель размера новых входов (анти-мартингейл: после серии
//     убытков входим мельче, чтобы серия потерь не разгонялась);
//   - blocked() — нельзя ли открывать новые позиции по тикеру (устойчиво убыточные
//     бумаги временно исключаются из торговли).
//
// nil-подобный компонент «выключен»: если серия/пороги нулевые, scale() всегда 1
// и blocked() всегда false (поведение движка не меняется).
type adaptive struct {
	cfg adaptiveConfig
	mu  sync.Mutex

	lossStreak       int                    // текущая серия убыточных сделок подряд
	tickers          map[string]*tickerStat // тикер → статистика закрытых сделок
	wins             int                    // всего прибыльных сделок
	losses           int                    // всего убыточных сделок
	day              time.Time              // календарный день (МСК) текущего состояния — для ежедневного сброса серии
	history          []trades.Trade
	historyRoot      string
	seen             map[string]trades.Trade
	seenCash         map[string]string
	storeHistoryFrom time.Time // start of the successfully loaded account history
	admission        trades.LearningAdmission
	needsRebuild     bool
	configInvalid    bool
	tickerResets     map[string]time.Time
	sourceEvents     *adaptiveSourceJournal
	sourceErr        bool
}

// NewAdaptive создаёт контур адаптации с безопасными значениями по умолчанию:
// неположительные пороги трактуются как «выключено».
func NewAdaptive(cfg adaptiveConfig) *adaptive {
	a := newAdaptiveState(cfg)
	a.sourceEvents = &adaptiveSourceJournal{}
	a.initializeSource(cfg)
	return a
}

// Replay uses current deterministic code without a recorder, wall clock or IO.
func newAdaptiveState(cfg adaptiveConfig) *adaptive {
	invalid := math.IsNaN(cfg.Scale) || math.IsInf(cfg.Scale, 0) || math.IsNaN(cfg.BlockWR) || math.IsInf(cfg.BlockWR, 0) || cfg.BlockWR > 1
	if cfg.Scale <= 0 || cfg.Scale > 1 || math.IsNaN(cfg.Scale) || math.IsInf(cfg.Scale, 0) {
		cfg.Scale = 0.5
	}
	if math.IsNaN(cfg.BlockWR) || math.IsInf(cfg.BlockWR, 0) {
		cfg.BlockWR = 0
	}
	if cfg.MinTrades <= 0 {
		cfg.MinTrades = 5
	}
	return &adaptive{cfg: cfg, configInvalid: invalid, needsRebuild: invalid, tickers: map[string]*tickerStat{}, historyRoot: adaptiveSourceHash([]byte("[]")), seen: map[string]trades.Trade{}, seenCash: map[string]string{}, admission: trades.LearningAdmission{PolicyVersion: trades.LearningPolicyVersion, Excluded: map[string]int{}}}
}

// onDayStart сбрасывает серию убытков при наступлении нового календарного дня (МСК):
// анти-мартингейл не должен «висеть» на вчерашней серии потерь — новый торговый день
// начинает полный размер входа. Блокировка устойчиво убыточных тикеров (по накопленной
// статистике) при этом сохраняется.
func (a *adaptive) onDayStart(now time.Time) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.advanceDayLocked(now)
}

func (a *adaptive) advanceDayLocked(now time.Time) {
	dayStart := adaptation.FeedbackDay(now)
	if !a.day.IsZero() && dayStart.Before(a.day) {
		return
	} // an old callback cannot erase current losses
	if a.day.IsZero() || !a.day.Equal(dayStart) {
		p := a.beginSourceLocked("DAY", nil, now, "CONTROLLER")
		a.day = dayStart
		a.replayFeedbackLocked(now)
		a.endSourceLocked(p, "day_advanced")
	}
}

// Enabled — участвует ли контур в принятии решений (масштабирование после серии
// убытков и/или блокировка убыточных тикеров).
func (a *adaptive) Enabled() bool {
	return a != nil && (a.configInvalid || a.cfg.Streak > 0 || a.cfg.BlockWR > 0)
}

// loadRecent восстанавливает статистику из закрытий указанного хранилища за период от from.
func (a *adaptive) loadRecent(s *trades.Store, from time.Time) bool {
	if a == nil || s == nil {
		return false
	}
	all, err := s.Range(from, time.Time{})
	return a.rebuildFromStore(from, all, err != nil)
}

func (a *adaptive) rebuildFromStore(from time.Time, all []trades.Trade, failed bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := time.Now()
	p := a.beginSourceLocked("REBUILD", adaptiveRebuildInput{From: from, Rows: all, ReadFailed: failed}, at, "STORE")
	ok := a.applyRebuildLocked(all, failed, at)
	a.storeHistoryFrom = time.Time{}
	if ok {
		a.storeHistoryFrom = from
	}
	a.endSourceLocked(p, map[bool]string{true: "store_rebuilt", false: "store_unavailable"}[ok])
	return ok
}

func (a *adaptive) applyRebuildLocked(all []trades.Trade, failed bool, at time.Time) bool {
	if failed {
		a.needsRebuild = true
		return false
	}
	ordered, report := trades.PrepareLearningOutcomes(all, at)
	a.day = time.Time{}
	// A verified recent window cannot resolve an earlier rejected outcome or
	// uncertainty outside that window. Rebuild arithmetic without releasing
	// an existing safety restriction.
	a.needsRebuild = a.needsRebuild || a.configInvalid
	a.replaceFeedbackHistoryLocked(ordered)
	a.replayFeedbackLocked(at)
	a.admission = report
	for reason, n := range report.Excluded {
		if n > 0 && requiresAdaptiveReview(reason) {
			a.needsRebuild = true
		}
	}
	return true
}

// Online intake and store rebuild must use the same uncertainty policy. An
// unavailable future label or identical duplicate is harmless; any other
// exclusion leaves the financial outcome incomplete and stops new entries.
func requiresAdaptiveReview(reason string) bool {
	return reason != "" && reason != "duplicate" && reason != "outcome_not_available"
}

// account учитывает исход закрытой сделки в статистике контура.
func (a *adaptive) account(t trades.Trade) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.accountLocked(t)
}

// accountLocked — внутренний счёт без блокировки (вызывается под a.mu).
func (a *adaptive) accountLocked(t trades.Trade) {
	a.accountLockedOrigin(t, "DIRECT")
}

func (a *adaptive) accountLockedOrigin(t trades.Trade, origin string) string {
	at := time.Now()
	p := a.beginSourceLocked("OUTCOME", t, at, origin)
	reason := a.applyAccountLocked(t, at)
	a.endSourceLocked(p, reason)
	return reason
}

func (a *adaptive) applyAccountLocked(t trades.Trade, at time.Time) string {
	a.admission.InputRecords++
	if a.admission.Excluded == nil {
		a.admission.Excluded = map[string]int{}
	}
	// Causally available conflicting identities require review even if the
	// replacement is invalid. Future labels cannot poison current state.
	if exit, err := time.Parse(time.RFC3339Nano, t.ExitTime); err == nil && exit.After(at) {
		a.admission.Excluded["outcome_not_available"]++
		return "outcome_not_available"
	}
	if old, ok := a.seen[t.ID]; ok && !trades.SameLearningRecord(old, t) {
		a.admission.Excluded["conflicting_identity"]++
		a.needsRebuild = true
		return "conflicting_identity"
	}
	if t.CashFlow != nil {
		if id, ok := a.seenCash[t.CashFlow.Digest]; ok && id != t.ID {
			a.admission.Excluded["conflicting_execution_source"]++
			a.needsRebuild = true
			return "conflicting_execution_source"
		}
	}
	if reason := trades.LearningOutcomeExclusion(t, at); reason != "" {
		a.admission.Excluded[reason]++
		if requiresAdaptiveReview(reason) {
			a.needsRebuild = true
		}
		return reason
	}
	t = trades.CopyTrade(t)
	if old, ok := a.seen[t.ID]; ok {
		if trades.SameLearningRecord(old, t) {
			a.admission.Excluded["duplicate"]++
			return "duplicate"
		} else {
			a.admission.Excluded["conflicting_identity"]++
			a.needsRebuild = true
		}
		return "conflicting_identity"
	}
	if a.needsRebuild || len(a.history) >= 10000 {
		a.needsRebuild = true
		a.admission.Excluded["rebuild_required"]++
		return "rebuild_required"
	}
	if a.seen == nil {
		a.seen = map[string]trades.Trade{}
	}
	t = trades.CopyTrade(t)
	a.seen[t.ID] = t
	if a.seenCash == nil {
		a.seenCash = map[string]string{}
	}
	a.seenCash[t.CashFlow.Digest] = t.ID
	a.history = append(a.history, t)
	a.historyRoot = appendAdaptiveHistoryRoot(a.historyRoot, t)
	a.admission.Accepted = len(a.history)
	a.admission.DatasetSHA256 = ""
	if !a.replayFeedbackLocked(at) {
		return "feedback_replay_failed"
	}
	return "accepted"
}

// Accepted records are immutable. Rebuild only the small feedback arithmetic,
// not financial admission, network models, the trade store or owner limits.
func (a *adaptive) replayFeedbackLocked(at time.Time) bool {
	day := a.day
	for _, tr := range a.history {
		exit, err := time.Parse(time.RFC3339Nano, tr.ExitTime)
		if err != nil {
			a.needsRebuild = true
			return false
		}
		if next := adaptation.FeedbackDay(exit); day.IsZero() || next.After(day) {
			day = next
		}
	}
	s, err := adaptation.ReplayAggregates(a.history, day, a.tickerResets, at)
	if err != nil {
		a.needsRebuild = true
		return false
	}
	a.day, a.lossStreak, a.wins, a.losses = s.Day, s.LossStreak, s.Wins, s.Losses
	a.tickers = map[string]*tickerStat{}
	for ticker, v := range s.Tickers {
		a.tickers[ticker] = &tickerStat{n: v.N, wins: v.Wins, pnl: v.PnL}
	}
	return true
}

func (a *adaptive) replaceFeedbackHistoryLocked(rows []trades.Trade) {
	a.historyRoot = adaptiveSourceHash([]byte("[]"))
	a.history = make([]trades.Trade, 0, len(rows))
	a.seen = map[string]trades.Trade{}
	a.seenCash = map[string]string{}
	for _, tr := range rows {
		tr = trades.CopyTrade(tr)
		a.history = append(a.history, tr)
		a.historyRoot = appendAdaptiveHistoryRoot(a.historyRoot, tr)
		a.seen[tr.ID] = tr
		a.seenCash[tr.CashFlow.Digest] = tr.ID
	}
}

// scale возвращает множитель размера новых входов: 1.0 в норме, Scale при активной
// серии убытков (анти-мартингейл — входим мельче после серии потерь).
func (a *adaptive) scale() float64 {
	if a == nil || !a.Enabled() {
		return 1
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.scaleLocked()
}

// blocked сообщает, нельзя ли открывать новые позиции по тикеру: блокируем бумагу,
// по которой накоплено достаточно УБЫТОЧНЫХ сделок (MinTrades — лимит именно по
// числу сливов, а не по общему числу сделок), общий P/L отрицательный и Win Rate ниже
// порога (устойчиво убыточный инструмент).
func (a *adaptive) blocked(ticker string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.blockedLocked(ticker)
}

func (a *adaptive) blockedLocked(ticker string) bool {
	st := a.tickers[ticker]
	value := adaptation.Statistic{}
	if st != nil {
		value = adaptation.Statistic{N: st.n, Wins: st.wins, PnL: st.pnl}
	}
	return adaptation.BlocksTicker(adaptation.Config{Streak: a.cfg.Streak, Scale: a.cfg.Scale, BlockWR: a.cfg.BlockWR, MinTrades: a.cfg.MinTrades}, a.needsRebuild, a.configInvalid, value, st != nil)
}

// unblock — ручная разблокировка тикера (кнопка в UI): статистика сделок тикера
// сбрасывается, чтобы блокировка пересобралась заново на свежих доказательствах.
// Возвращает true, если статистика была. Решение пользователя (05.10.2026, ALRS:
// адаптация заблокировала бумагу, а следующая сильная рекомендация оказалась бы
// прибыльной — жёсткий бан без возможности сброса режет профиль).
func (a *adaptive) unblock(ticker string) bool {
	if a == nil || ticker == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st, ok := a.tickers[ticker]
	if !ok {
		return false
	}
	wasBlocked := a.cfg.BlockWR > 0 && st.losses() >= a.cfg.MinTrades && st.pnl < 0 &&
		float64(st.wins)/float64(st.n) < a.cfg.BlockWR
	at := time.Now()
	p := a.beginSourceLocked("TICKER_RESET", ticker, at, "OWNER")
	a.applyTickerResetLocked(ticker, at)
	a.endSourceLocked(p, adaptiveResetCommitted)
	return wasBlocked || ok
}

func (a *adaptive) applyTickerResetLocked(ticker string, at time.Time) {
	delete(a.tickers, ticker)
	if a.tickerResets == nil {
		a.tickerResets = map[string]time.Time{}
	}
	a.tickerResets[ticker] = at
}

// blockReason — человекочитаемая причина блокировки тикера (для UI):
// сколько сливов накоплено, против каких порогов и какой P/L.
func (a *adaptive) blockReason(ticker string) string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.needsRebuild {
		return "история опыта требует проверенной пересборки; новые входы запрещены"
	}
	if a.cfg.BlockWR <= 0 {
		return ""
	}
	st := a.tickers[ticker]
	if st == nil {
		return ""
	}
	wr := 0.0
	if st.n > 0 {
		wr = float64(st.wins) / float64(st.n)
	}
	if st.losses() < a.cfg.MinTrades || st.pnl >= 0 || wr >= a.cfg.BlockWR {
		return ""
	}
	return fmt.Sprintf("сливов %d ≥ %d, WR %.0f%% < %.0f%%, P/L %+.0f₽ — заблокирован как устойчиво убыточный",
		st.losses(), a.cfg.MinTrades, wr*100, a.cfg.BlockWR*100, st.pnl)
}

// Status — снимок состояния контура для UI/SSE/Prometheus.
type adaptiveStatus struct {
	NeedsRebuild  bool                     `json:"needsRebuild"`
	Admission     trades.LearningAdmission `json:"admission"`
	Enabled       bool                     `json:"enabled"`
	LossStreak    int                      `json:"lossStreak"`
	LossStreakMax int                      `json:"lossStreakMax"` // порог срабатывания Scale
	Scale         float64                  `json:"scale"`         // текущий множитель размера входа
	Wins          int                      `json:"wins"`
	Losses        int                      `json:"losses"`
	Blocked       []string                 `json:"blocked"` // тикеры, которые сейчас заблокированы
}

// status возвращает текущий снимок контура для отображения.
func (a *adaptive) status() adaptiveStatus {
	if a == nil {
		return adaptiveStatus{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.statusLocked()
}

func (a *adaptive) statusLocked() adaptiveStatus {
	s := adaptiveStatus{Enabled: a.Enabled()}
	s.NeedsRebuild = a.needsRebuild || a.configInvalid
	s.Admission = a.admission
	s.Admission.Excluded = map[string]int{}
	for reason, n := range a.admission.Excluded {
		s.Admission.Excluded[reason] = n
	}
	s.LossStreak = a.lossStreak
	s.LossStreakMax = a.cfg.Streak
	s.Wins = a.wins
	s.Losses = a.losses
	s.Scale = a.scaleLocked()
	if a.cfg.BlockWR > 0 {
		for t, st := range a.tickers {
			if st.losses() >= a.cfg.MinTrades && st.pnl < 0 &&
				float64(st.wins)/float64(st.n) < a.cfg.BlockWR {
				s.Blocked = append(s.Blocked, t)
			}
		}
	}
	return s
}

// adaptiveTickerStat — накопленная статистика закрытых сделок по одному тикеру для
// блока «Адаптивная обратная связь» (сколько сделок, их исходы и не заблокирован ли).
type adaptiveTickerStat struct {
	Ticker  string  `json:"ticker"`
	N       int     `json:"n"`
	Wins    int     `json:"wins"`
	WinRate float64 `json:"winRate"`
	Pnl     float64 `json:"pnl"` // суммарный реализованный P/L по тикеру, ₽
	Blocked bool    `json:"blocked"`
	Reason  string  `json:"reason,omitempty"` // причина блокировки (для UI, 05.10.2026)
}

// tickerTable — детальная статистика по каждому тикеру для UI/SSE, отсортированная
// так, что заблокированные бумаги первыми, далее — по убытку (самые проблемные сверху).
func (a *adaptive) tickerTable() []adaptiveTickerStat {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tickerTableLocked()
}

func (a *adaptive) tickerTableLocked() []adaptiveTickerStat {
	out := make([]adaptiveTickerStat, 0, len(a.tickers))
	for t, st := range a.tickers {
		wr := 0.0
		if st.n > 0 {
			wr = float64(st.wins) / float64(st.n)
		}
		bl := a.cfg.BlockWR > 0 && st.losses() >= a.cfg.MinTrades && st.pnl < 0 && wr < a.cfg.BlockWR
		var reason string
		if bl {
			reason = fmt.Sprintf("сливов %d ≥ %d, WR %.0f%% < %.0f%%, P/L %+.0f₽",
				st.losses(), a.cfg.MinTrades, wr*100, a.cfg.BlockWR*100, st.pnl)
		}
		out = append(out, adaptiveTickerStat{Ticker: t, N: st.n, Wins: st.wins, WinRate: wr, Pnl: st.pnl, Blocked: bl, Reason: reason})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Blocked != out[j].Blocked {
			return out[i].Blocked
		}
		return out[i].Pnl < out[j].Pnl
	})
	return out
}

// scaleLocked — scale() без блокировки (сьездить под a.mu уже захваченным).
func (a *adaptive) scaleLocked() float64 {
	return adaptation.NativeScale(adaptation.Config{Streak: a.cfg.Streak, Scale: a.cfg.Scale, BlockWR: a.cfg.BlockWR, MinTrades: a.cfg.MinTrades}, a.needsRebuild, a.configInvalid, a.lossStreak)
}

// stateJSON собирает состояние контура для сохранения на диск (персистентность).
func (a *adaptive) stateJSON() adaptiveStateJSON {
	if a == nil {
		return adaptiveStateJSON{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stateJSONLocked()
}

func (a *adaptive) stateJSONLocked() adaptiveStateJSON {
	s := adaptiveStateJSON{
		FeedbackVersion:  adaptation.FeedbackPolicyVersion,
		TickerResets:     map[string]time.Time{},
		AdmissionVersion: trades.LearningPolicyVersion,
		History:          append([]trades.Trade(nil), a.history...),
		NeedsRebuild:     a.needsRebuild,
		Day:              a.day,
		LossStreak:       a.lossStreak,
		Wins:             a.wins,
		Losses:           a.losses,
		Tickers:          map[string]tickerStatJSON{},
	}
	for t, st := range a.tickers {
		s.Tickers[t] = tickerStatJSON{N: st.n, Wins: st.wins, Pnl: st.pnl}
	}
	for ticker, at := range a.tickerResets {
		s.TickerResets[ticker] = at
	}
	for i := range s.History {
		s.History[i] = trades.CopyTrade(s.History[i])
	}
	return s
}

// restore восстанавливает состояние контура из сохранённого на диск.
func (a *adaptive) restore(s adaptiveStateJSON) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	at := time.Now()
	p := a.beginSourceLocked("RESTORE", s, at, "CHECKPOINT")
	a.applyRestoreLocked(s, at)
	a.endSourceLocked(p, "checkpoint_consumed")
}

func (a *adaptive) applyRestoreLocked(s adaptiveStateJSON, at time.Time) {
	priorHold := a.needsRebuild
	if s.AdmissionVersion != trades.LearningPolicyVersion {
		// Aggregates have no record lineage. Do not resurrect them as admitted
		// learning history or silently resume a larger size after restart.
		a.needsRebuild = priorHold || s.NeedsRebuild || s.AdmissionVersion != 0 || len(s.History) > 0 || s.LossStreak != 0 || s.Wins != 0 || s.Losses != 0 || len(s.Tickers) > 0
		return
	}
	ordered, report := trades.PrepareLearningOutcomes(s.History, at)
	a.tickerResets = map[string]time.Time{}
	for ticker, at := range s.TickerResets {
		a.tickerResets[ticker] = at
	}
	a.needsRebuild = a.configInvalid
	a.replaceFeedbackHistoryLocked(ordered)
	a.admission = report
	a.day = s.Day
	mathOK := a.replayFeedbackLocked(at)
	same := a.day.Equal(s.Day) && a.lossStreak == s.LossStreak && a.wins == s.Wins && a.losses == s.Losses && len(a.tickers) == len(s.Tickers)
	for ticker, v := range a.tickers {
		old, ok := s.Tickers[ticker]
		same = same && ok && old.N == v.n && old.Wins == v.wins && old.Pnl == v.pnl
	}
	legacyEvidence := s.FeedbackVersion != adaptation.FeedbackPolicyVersion && (len(s.History) > 0 || s.LossStreak != 0 || s.Wins != 0 || s.Losses != 0 || len(s.Tickers) > 0)
	if priorHold || !mathOK || !same || legacyEvidence || s.FeedbackVersion != 0 && s.FeedbackVersion != adaptation.FeedbackPolicyVersion || report.Accepted != len(s.History) || s.NeedsRebuild {
		a.needsRebuild = true
	}
}

// restoreResets keeps the selected account's loaded history and reports a
// disagreement with confirmed outcomes in the overlapping checkpoint window.
func (a *adaptive) restoreResets(s adaptiveStateJSON) (historyMismatch bool) {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	at := time.Now()
	historyMismatch = !a.matchesCheckpointHistoryLocked(s)
	input := adaptiveRestoreInput{NeedsRebuild: s.NeedsRebuild || historyMismatch, Resets: s.TickerResets}
	p := a.beginSourceLocked("RESTORE_RESTRICTIONS", input, at, "CHECKPOINT")
	a.applyRestoreRestrictionsLocked(input, at)
	a.endSourceLocked(p, "checkpoint_restrictions_consumed")
	return historyMismatch
}

func (a *adaptive) matchesCheckpointHistoryLocked(s adaptiveStateJSON) bool {
	if a.storeHistoryFrom.IsZero() || s.AdmissionVersion != trades.LearningPolicyVersion {
		return true
	}
	for _, expected := range s.History {
		exit, err := time.Parse(time.RFC3339Nano, expected.ExitTime)
		if err != nil {
			return false
		}
		if exit.Before(a.storeHistoryFrom) {
			continue
		}
		actual, exists := a.seen[expected.ID]
		if !exists || !trades.SameLearningRecord(expected, actual) {
			return false
		}
	}
	return true
}

func (a *adaptive) applyRestoreRestrictionsLocked(s adaptiveRestoreInput, at time.Time) {
	// Store-loaded recovery keeps the history of the selected account. The
	// checkpoint may still contain an earlier denial whose rejected input is
	// absent from accepted history or has aged out of the recent window.
	a.needsRebuild = a.needsRebuild || s.NeedsRebuild
	if len(s.Resets) == 0 {
		return
	}
	if a.tickerResets == nil {
		a.tickerResets = map[string]time.Time{}
	}
	for ticker, reset := range s.Resets {
		if reset.After(a.tickerResets[ticker]) {
			a.tickerResets[ticker] = reset
		}
	}
	a.replayFeedbackLocked(at)
}
