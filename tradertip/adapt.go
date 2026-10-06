package main

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"tradertip/internal/risk"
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

	lossStreak int                    // текущая серия убыточных сделок подряд
	tickers    map[string]*tickerStat // тикер → статистика закрытых сделок
	wins       int                    // всего прибыльных сделок
	losses     int                    // всего убыточных сделок
	day        time.Time              // календарный день (МСК) текущего состояния — для ежедневного сброса серии
}

// NewAdaptive создаёт контур адаптации с безопасными значениями по умолчанию:
// неположительные пороги трактуются как «выключено».
func NewAdaptive(cfg adaptiveConfig) *adaptive {
	if cfg.Scale <= 0 || cfg.Scale > 1 {
		cfg.Scale = 0.5
	}
	if cfg.MinTrades <= 0 {
		cfg.MinTrades = 5
	}
	return &adaptive{cfg: cfg, tickers: map[string]*tickerStat{}}
}

// onDayStart сбрасывает серию убытков при наступлении нового календарного дня (МСК):
// анти-мартингейл не должен «висеть» на вчерашней серии потерь — новый торговый день
// начинает полный размер входа. Блокировка устойчиво убыточных тикеров (по накопленной
// статистике) при этом сохраняется.
func (a *adaptive) onDayStart(now time.Time) {
	if a == nil {
		return
	}
	day := now.In(risk.MSK)
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, risk.MSK)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.day.IsZero() || !a.day.Equal(dayStart) {
		a.lossStreak = 0
		a.day = dayStart
	}
}

// Enabled — участвует ли контур в принятии решений (масштабирование после серии
// убытков и/или блокировка убыточных тикеров).
func (a *adaptive) Enabled() bool { return a != nil && (a.cfg.Streak > 0 || a.cfg.BlockWR > 0) }

// loadRecent инициализирует статистику контура из сделок, закрытых НЕ РАНЬШЕ from
// (скользящее окно — адаптивные рекомендации строятся на этом наборе, напр. за
// последние 2 недели). Через trades.Store.Range статистика собирается из каталога
// сделок ВСЕХ аккаунтов, чтобы серия убытков и per-ticker блокировки отражали общую
// историю, а не только текущий счёт.
func (a *adaptive) loadRecent(s *trades.Store, from time.Time) {
	if a == nil || s == nil {
		return
	}
	all, err := s.Range(from, time.Time{}) // новые первыми
	if err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// Идём от самых старых к самым новым, чтобы серия убытков считалась с прошлого
	// состояния (последняя закрытая сделка = конец счётчика). Range отдаёт новые первыми.
	seen := map[string]bool{}
	// Дедупликация по ID защищает серию убытков и статистику тикеров от двойного
	// учета при повторном импорте/старых файлах. Модель делает то же самое.
	for i := len(all) - 1; i >= 0; i-- {
		tr := all[i]
		if tr.ID != "" {
			if seen[tr.ID] {
				continue
			}
			seen[tr.ID] = true
		}
		a.accountLocked(tr)
	}

	// loadRecent восстанавливает и серию, и день ее действия. Без этого первый
	// Cycle вызывал onDayStart с нулевым a.day и сбрасывал уже восстановленную
	// серию текущего дня.
	if len(all) > 0 {
		if exitAt, err := time.Parse(time.RFC3339, all[0].ExitTime); err == nil {
			day := exitAt.In(risk.MSK)
			a.day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, risk.MSK)
		}
	}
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
	if t.PnL < 0 {
		a.lossStreak++
		a.losses++
	} else {
		a.lossStreak = 0
		a.wins++
	}
	st := a.tickers[t.Ticker]
	if st == nil {
		st = &tickerStat{}
		a.tickers[t.Ticker] = st
	}
	st.n++
	st.pnl += t.PnL
	if t.PnL >= 0 {
		st.wins++
	}
}

// scale возвращает множитель размера новых входов: 1.0 в норме, Scale при активной
// серии убытков (анти-мартингейл — входим мельче после серии потерь).
func (a *adaptive) scale() float64 {
	if a == nil || a.cfg.Streak <= 0 {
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
	if a == nil || a.cfg.BlockWR <= 0 {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.tickers[ticker]
	if st == nil || st.losses() < a.cfg.MinTrades {
		return false
	}
	if st.pnl >= 0 {
		return false // прибыльная бумага — не блокируем
	}
	wr := float64(st.wins) / float64(st.n)
	return wr < a.cfg.BlockWR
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
	delete(a.tickers, ticker)
	return wasBlocked || ok
}

// blockReason — человекочитаемая причина блокировки тикера (для UI):
// сколько сливов накоплено, против каких порогов и какой P/L.
func (a *adaptive) blockReason(ticker string) string {
	if a == nil || a.cfg.BlockWR <= 0 {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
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
	Enabled       bool     `json:"enabled"`
	LossStreak    int      `json:"lossStreak"`
	LossStreakMax int      `json:"lossStreakMax"` // порог срабатывания Scale
	Scale         float64  `json:"scale"`         // текущий множитель размера входа
	Wins          int      `json:"wins"`
	Losses        int      `json:"losses"`
	Blocked       []string `json:"blocked"` // тикеры, которые сейчас заблокированы
}

// status возвращает текущий снимок контура для отображения.
func (a *adaptive) status() adaptiveStatus {
	s := adaptiveStatus{Enabled: a != nil && a.Enabled()}
	if a == nil {
		return s
	}
	a.mu.Lock()
	defer a.mu.Unlock()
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
	if a.lossStreak >= a.cfg.Streak {
		return a.cfg.Scale
	}
	return 1
}

// stateJSON собирает состояние контура для сохранения на диск (персистентность).
func (a *adaptive) stateJSON() adaptiveStateJSON {
	if a == nil {
		return adaptiveStateJSON{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := adaptiveStateJSON{
		Day:        a.day,
		LossStreak: a.lossStreak,
		Wins:       a.wins,
		Losses:     a.losses,
		Tickers:    map[string]tickerStatJSON{},
	}
	for t, st := range a.tickers {
		s.Tickers[t] = tickerStatJSON{N: st.n, Wins: st.wins, Pnl: st.pnl}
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
	a.day = s.Day
	a.lossStreak = s.LossStreak
	a.wins = s.Wins
	a.losses = s.Losses
	a.tickers = map[string]*tickerStat{}
	for t, st := range s.Tickers {
		a.tickers[t] = &tickerStat{n: st.N, wins: st.Wins, pnl: st.Pnl}
	}
}
