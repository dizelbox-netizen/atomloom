package model

import (
	"math"
	"sync"
	"time"

	"tradertip/internal/trades"
)

// stat — накопленная статистика по сделкам (глобально или по одному тикеру).
type stat struct {
	N       int // всего сделок
	Wins    int
	WinSum  float64 // сумма прибыльных P/L (₽)
	LossSum float64 // сумма убыточных P/L (₽, ≤0 обычно)

	WinSumPct  float64 // сумма PnLPct прибыльных
	LossSumPct float64 // сумма PnLPct убыточных (≤0)
}

func (s *stat) add(t trades.Trade) {
	s.N++
	if t.PnL > 0 {
		s.Wins++
		s.WinSum += t.PnL
		s.WinSumPct += t.PnLPct
	} else {
		s.LossSum += t.PnL
		s.LossSumPct += t.PnLPct
	}
}

func (s *stat) winRate() float64 {
	if s.N == 0 {
		return 0.5
	}
	return float64(s.Wins) / float64(s.N)
}

// avgWinPct / avgLossPct — средние величины PnLPct сделок.
func (s *stat) avgWinPct() float64 {
	if s.Wins == 0 {
		return 0
	}
	return s.WinSumPct / float64(s.Wins)
}
func (s *stat) avgLossPct() float64 {
	w := s.N - s.Wins
	if w == 0 {
		return 0
	}
	return s.LossSumPct / float64(w)
}

// evPct — ожидаемая доходность одной сделки, в процентных пунктах.
func (s *stat) evPct() float64 {
	wr := s.winRate()
	return wr*s.avgWinPct() + (1-wr)*s.avgLossPct()
}

// evWithout — leave-one-out EV по тикеру: исключает одну сделку из оценки.
// Это нужно для честной метрики Accuracy: иначе текущий результат уже сидит
// в EV, и метрика проверяет сама себя.
func (s *stat) evWithout(t trades.Trade) float64 {
	if s.N <= 1 {
		return 0
	}
	c := *s
	c.N--
	if t.PnL > 0 {
		c.Wins--
		c.WinSum -= t.PnL
		c.WinSumPct -= t.PnLPct
	} else {
		c.LossSum -= t.PnL
		c.LossSumPct -= t.PnLPct
	}
	if c.N <= 0 {
		return 0
	}
	wr := float64(c.Wins) / float64(c.N)
	var avgWin, avgLoss float64
	if c.Wins > 0 {
		avgWin = c.WinSumPct / float64(c.Wins)
	}
	if w := c.N - c.Wins; w > 0 {
		avgLoss = c.LossSumPct / float64(w)
	}
	return wr*avgWin + (1-wr)*avgLoss
}

// confidence — уверенность в оценке (растёт с числом сделок, до 1).
func (s *stat) confidence() float64 {
	const K = 10.0
	return float64(s.N) / (float64(s.N) + K)
}

// maxStatTrades — сколько последних сделок храним для затухающего опыта
// (экспоненциального взвешивания по времени и разбивки по режиму рынка).
// Кап ограничивает память и стоимость Bias: 4000 сделок ≈ месяцы intraday-торговли.
const maxStatTrades = 4000

// expHalfLifeDays — полураспад веса сделки (календарных дней): сделка недельной
// давности весит вдвое меньше вчерашней (6 дней ≈ 4 торговых дня). Решение по
// разбору 23.10.2026: «негативный опыт придерживает покупку» с bias −0.5…−0.77
// копился БЕЗ затухания — усреднённый за недели убыток душил сетапы задолго после
// того, как рынок менял характер; у старых сделок должен падать вес.
const expHalfLifeDays = 6.0

// regimeMinN — минимальный «эффективный» объём опыта по режиму рынка, при котором
// режимная ветка bias используется вместо общей по тикеру. Режимный опыт точнее
// (убытки боковика не тащатся в трендовый день), но редкий режим тикера не должен
// обнулять полезный общий опыт.
const regimeMinWeight = 5.0

// Stats — лёгкая обучаемая статистика по тикерам и в целом.
type Stats struct {
	mu     sync.RWMutex
	global stat
	byTick map[string]*stat
	// trades — последние сделки (для RegimeBias): затухающий по времени опыт
	// нельзя считать из агрегатов, нужна дата каждой сделки. Наполняется
	// Learn'ом (Rebuild тоже проходит через Learn).
	trades []trades.Trade
	// globalClean/byTickClean — та же статистика, но БЕЗ сделок с искажённым ошибками
	// брокера выходом (Trade.ExitDistorted). Bias рекомендаций опирается на «честный» опыт
	// входа, а не на потери от того, что брокер не дал вовремя закрыть позицию (30034/30079).
	// Полная статистика (global/byTick) остаётся для отображения и accuracy.
	globalClean stat
	byTickClean map[string]*stat
}

func NewStats() *Stats {
	return &Stats{byTick: map[string]*stat{}, byTickClean: map[string]*stat{}}
}

// Learn добавляет сделку в статистику (в обе ветки: полную и «чистую» — без искажённых
// ошибками брокера выходов).
func (st *Stats) Learn(t trades.Trade) {
	if t.AccountingIssue != "" || !finite(t.PnL) || !finite(t.PnLPct) {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.global.add(t)
	s := st.byTick[t.Ticker]
	if s == nil {
		s = &stat{}
		st.byTick[t.Ticker] = s
	}
	s.add(t)
	if !t.ExitDistorted {
		st.globalClean.add(t)
		sc := st.byTickClean[t.Ticker]
		if sc == nil {
			sc = &stat{}
			st.byTickClean[t.Ticker] = sc
		}
		sc.add(t)
	}
	// Список сделок для затухающего опыта (RegimeBias): только последние maxStatTrades.
	st.trades = append(st.trades, t)
	if len(st.trades) > maxStatTrades {
		st.trades = st.trades[len(st.trades)-maxStatTrades:]
	}
}

// decayedEV — затухающий по времени EV (п.п.) по списку сделок: каждая сделка
// весит 0.5^(возраст/полураспад), EV = взвешенное среднее PnLPct. Возвращает
// (EV, эффективный объём Σвесов) — объём нужен для уверенности оценки.
// Искажённые ошибками брокера выходы исключаются — как в «чистой» ветке.
func decayedEV(list []trades.Trade, now time.Time) (ev, weight float64) {
	var wsum, wpct float64
	for _, t := range list {
		if t.ExitDistorted {
			continue
		}
		te, err := time.Parse(time.RFC3339, t.ExitTime)
		if err != nil {
			te, err = time.Parse(time.RFC3339, t.EntryTime)
			if err != nil {
				continue // нет даты — сделка не участвует в затухании
			}
		}
		age := now.Sub(te).Hours() / 24
		if age < 0 {
			age = 0
		}
		w := math.Exp2(-age / expHalfLifeDays)
		wsum += w
		wpct += w * t.PnLPct
	}
	if wsum <= 0 {
		return 0, 0
	}
	return wpct / wsum, wsum
}

// regimeBiasOf — затухающее смещение [−1,1] по списку сделок (та же нормировка,
// что в Bias: tanh(EV/2%)·уверенность). Уверенность — от эффективного объёма.
func regimeBiasOf(list []trades.Trade, now time.Time) float64 {
	ev, w := decayedEV(list, now)
	if w <= 0 {
		return 0
	}
	const scale = 2.0    // EV is measured in percentage points, not fractional returns.
	conf := w / (w + 10) // та же калибровка уверенности, что у stat.confidence()
	return math.Tanh(ev/scale) * conf
}

// RegimeBias — смещение рекомендации для тикера с учётом (1) затухания по времени
// и (2) раздельного опыта по режиму рынка (решение по разбору 23.10.2026):
// убытки боковика больше не тащатся в трендовый день и наоборот. Опыт берётся
// «чистый» (без искажённых выходов) и затухающий; режимная ветка используется
// только при достаточном эффективном объёме, иначе — общий опыт тикера.
// Смешивание: 70% тикер + 30% глобальный рынок того же режима.
func (st *Stats) RegimeBias(ticker, regime string, now time.Time) float64 {
	st.mu.RLock()
	defer st.mu.RUnlock()
	// Готовим выборки одним проходом: тикер (весь/режим) и глобальный (режим).
	var tickAll, tickReg, globReg []trades.Trade
	for _, t := range st.trades {
		if t.Ticker == ticker {
			tickAll = append(tickAll, t)
			if regime == "" || t.Regime == regime {
				tickReg = append(tickReg, t)
			}
		}
		if regime != "" && t.Regime == regime {
			globReg = append(globReg, t)
		}
	}
	// Режимная ветка тикера — только при достаточном затухающем объёме; иначе
	// общий опыт тикера (редкий режим не должен терять полезную историю).
	_, tickRegW := decayedEV(tickReg, now)
	src := tickAll
	if tickRegW >= regimeMinWeight {
		src = tickReg
	}
	tick := regimeBiasOf(src, now)
	var glob float64
	if len(globReg) > 0 {
		glob = regimeBiasOf(globReg, now)
	}
	return 0.7*tick + 0.3*glob
}

// CleanEV — «честный» EV по тикеру и в целом (в п.п.), без сделок с искажённым ошибками
// брокера выходом. Используется Bias: качество ВХОДА не должно портить то, что брокер не
// дал вовремя закрыть позицию.
func (st *Stats) CleanEV(ticker string) (tickEV, globalEV float64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if sc := st.byTickClean[ticker]; sc != nil {
		tickEV = sc.evPct()
	}
	globalEV = st.globalClean.evPct()
	return
}

// CleanConfidence — уверенность оценки по «чистой» ветке статистики тикера (и в целом),
// если чистой истории нет — 0 (такого опыта ещё не видели → смещение нейтрально).
func (st *Stats) CleanConfidence(ticker string) float64 {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if sc := st.byTickClean[ticker]; sc != nil {
		return sc.confidence()
	}
	return st.globalClean.confidence()
}

// EV — ожидаемая доходность (в п.п.) для тикера и в целом.
func (st *Stats) EV(ticker string) (tickEV, globalEV float64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if s := st.byTick[ticker]; s != nil {
		tickEV = s.evPct()
	}
	globalEV = st.global.evPct()
	return
}

// ByTickerUnlocked возвращает указатель на статистику тикера.
// Вызывается только при удержании Stats.mu или Analyzer.mu.
func (st *Stats) ByTickerUnlocked(ticker string) *stat {
	return st.byTick[ticker]
}

// WinRate возвращает win rate тикера (0.5, если нет данных).
func (st *Stats) WinRate(ticker string) float64 {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if s := st.byTick[ticker]; s != nil {
		return s.winRate()
	}
	return 0.5
}

// Bias — историческое смещение рекомендации для тикера в [-1, 1]:
// положительный EV → ⟳ рекомендации вверх, отрицательный → вниз, масштабируется
// уверенностью (числом сделок).
//
// EV берём из «чистой» ветки статистики (без сделок с искажённым ошибками брокера
// выходом): негативный опыт должен отражать реально убыточные входы, а не убытки от
// того, что брокер не дал вовремя закрыть позицию (30034/30079). Иначе при застрявшем
// выходе тикер «накапливал» бы ложное негативное смещение и блокировал выгодные входы.
func (st *Stats) Bias(ticker string) float64 {
	tickEV, globalEV := st.CleanEV(ticker)
	ev := 0.7*tickEV + 0.3*globalEV
	// EV в п.п.: насыщаем около ±2% (tanh), домножая на уверенность.
	const scale = 2.0 // EV is measured in percentage points, not fractional returns.
	b := math.Tanh(ev / scale)
	return b * st.CleanConfidence(ticker)
}

// snapshot — копия статистики для обучения модели / сохранения.
func (st *Stats) snapshot() (global stat, byTick map[string]*stat) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	byTick = make(map[string]*stat, len(st.byTick))
	for k, v := range st.byTick {
		c := *v
		byTick[k] = &c
	}
	return st.global, byTick
}
