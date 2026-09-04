// Пакет model — самообучаемый анализатор исторических сделок. Гибрид двух
// моделей: лёгкой статистики по тикерам (быстрая оценка ожидаемого профита) и
// небольшой нейросети (MLP), которая по признакам сделки (балл, волатильность,
// режим рынка, день недели, прошлый опыт) предсказывает вероятность прибыльного
// исхода. Анализатор обучается в фоне на закрытых сделках и в моменте добавляет
// смещение к базовой рекомендации движка: положительный исторический опыт → сделки
// этой бумаги рекомендуются чуть увереннее, негативный → перестраховка.
package model

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"tradertip/internal/trades"
)

// Features — признаковая карточка сделки/сигнала для модели.
type Features struct {
	Score   float64 // балл стратегии, ≈ [-1, 1]
	Vol     float64 // волатильность, %
	Regime  string  // режим рынка: "тренд"/"боковик"/"волатильность"…
	Weekday time.Weekday
	Ticker  string
}

// Analyzer объединяет статистику и нейросеть; потокобезопасен.
type Analyzer struct {
	mu    sync.RWMutex
	stats *Stats
	net   *mlp
	path  string // файл сохранения (data/model.json); "" — не сохранять
	nTr   int    // сколько сделок «видела» модель
	on    bool
}

// NewAnalyzer создаёт пустой анализатор. path — файл для сохранения ("" — без
// персистенции). При наличии файла модель загружается.
func NewAnalyzer(path string) (*Analyzer, error) {
	a := &Analyzer{stats: NewStats(), net: newMLP(), path: path, on: true}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if lerr := a.load(data); lerr != nil {
				return nil, fmt.Errorf("model: загрузка %s: %w", path, lerr)
			}
		}
	}
	return a, nil
}

// Enabled — включён ли анализатор.
func (a *Analyzer) Enabled() bool { return a != nil && a.on }

// vec строит признаковый вектор из карточки (для MLP). Статистика читается через
// собственные блокировки Stats — рекурсивных блокировок Analyzer не требуется.
func (a *Analyzer) vec(f Features) [NIn]float64 {
	var x [NIn]float64
	x[0] = clamp(f.Score, -1, 1)
	x[1] = clamp(f.Vol/10, 0, 3) // волатильность ~% → компактный диапазон
	// режим рынка (one-hot): тренд/боковик/волатильность/прочее → индексы 2..4
	switch f.Regime {
	case "тренд":
		x[2] = 1
	case "боковик":
		x[3] = 1
	case "волатильность":
		x[4] = 1
	}
	// день недели (пн..пт) → индексы 5..9
	if wd := int(f.Weekday); wd >= 1 && wd <= 5 {
		x[4+wd] = 1 // пн(1)→5 … пт(5)→9
	}
	// прошлый опыт: глобальный EV (в п.п.) и win rate тикера
	_, globalEV := a.stats.EV(f.Ticker)
	wr := a.stats.WinRate(f.Ticker)
	x[10] = clamp(globalEV/2, -1, 1) // ±2 п.п. → ±1
	x[11] = wr
	return x
}

// Bias возвращает итоговое смещение рекомендации в [-1, 1]: взвешенная сумма
// статистического смещения (опыт по бумаге) и предсказания нейросети.
func (a *Analyzer) Bias(f Features) float64 {
	if !a.Enabled() {
		return 0
	}
	a.mu.RLock()
	// Модель ничего ещё не видела — случайные веса сети не должны влиять.
	if a.nTr == 0 {
		a.mu.RUnlock()
		return 0
	}
	prob := a.net.predict(a.vec(f))
	a.mu.RUnlock()
	statBias := a.stats.Bias(f.Ticker)
	// вероятность 0.5 → 0, 1 → +1 (масштаб до ±1, расходимость опыт-лаг).
	netBias := (prob - 0.5) * 2
	// статистика — «быстрый» сигнал, сеть — «медленный»; в сумме не выходим за ±1.
	return 0.7*statBias + 0.3*netBias
}

// Learn добавляет одну закрытую сделку: обновляет статистику и делает один
// онлайн-шаг обучения сети.
func (a *Analyzer) Learn(t trades.Trade, f Features) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stats.Learn(t)
	// Нейросеть учим в отдельном проходе (без рекурсивных блокировок поверх stats).
	x := a.vecUnlocked(f)
	label := 0.0
	if t.Win {
		label = 1.0
	}
	a.net.trainOne(x, label, learnRate)
	a.nTr++
	if a.path != "" && a.nTr%saveEvery == 0 {
		_ = a.saveLocked()
	}
}

// Rebuild переучивает модель на полном списке сделок (фоновое «вспоминание»
// всей истории): пересчитывает статистику и прогоняет несколько эпох SGD.
func (a *Analyzer) Rebuild(tradesList []trades.Trade) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	st := NewStats()
	for _, t := range tradesList {
		st.Learn(t)
	}
	// Дообучаем сеть на истории (эпохи), без сброса весов к нулю.
	for epoch := 0; epoch < rebuildEpochs; epoch++ {
		for _, t := range tradesList {
			label := 0.0
			if t.Win {
				label = 1.0
			}
			f := Features{Ticker: t.Ticker, Regime: t.Regime, Score: 0.5}
			if exit, err := time.Parse(time.RFC3339, t.ExitTime); err == nil {
				f.Weekday = exit.Weekday()
			}
			a.net.trainOne(a.vecUnlocked(f), label, learnRate)
		}
	}
	a.stats = st
	a.nTr += len(tradesList)
	if a.path != "" {
		_ = a.saveLocked()
	}
}

// ------------------------- самоанализ (для панели UI) -------------------------

// StatLine — строка статистики модели для панели «Машинное обучение и рекомендации»
// (глобально или по одному тикеру): что «выучила» нейросеть по этой бумаге.
type StatLine struct {
	Ticker  string  `json:"ticker,omitempty"`
	Count   int     `json:"count"`   // проанализировано сделок
	Wins    int     `json:"wins"`    // из них прибыльных
	WinRate float64 `json:"winRate"` // 0..1
	EV      float64 `json:"ev"`      // ожидаемая доходность сделки, процентных пунктов
	Bias    float64 `json:"bias"`    // смещение рекомендации в [-1,1] (положит. — усиливать)
}

// Info — снимок состояния модели для панели.
type Info struct {
	Enabled  bool       `json:"enabled"`  // включён ли анализатор
	Trades   int        `json:"trades"`   // сколько сделок модель «видела» суммарно
	Accuracy float64    `json:"accuracy"` // доля сделок, исход совпал с ожиданием модели (0..1)
	Global   StatLine   `json:"global"`   // сводная статистика по всем сделкам
	ByTicker []StatLine `json:"byTicker"` // по тикерам, по убыванию числа сделок
	Updated  time.Time  `json:"updated"`
}

// Info собирает снимок состояния модели. tradesList — полный список известных сделок
// (из хранилища); используется для оценки accuracy (самообучения) и панели.
func (a *Analyzer) Info(tradesList []trades.Trade) Info {
	if a == nil {
		return Info{}
	}
	a.mu.RLock()
	on := a.on
	n := a.nTr
	global, byTick := a.stats.snapshot()
	a.mu.RUnlock()

	el := StatLine{Count: global.N, Wins: global.Wins, WinRate: global.winRate(), EV: global.evPct()}
	info := Info{Enabled: on, Trades: n, Global: el, Updated: time.Now(), Accuracy: a.Accuracy(tradesList)}
	rows := make([]StatLine, 0, len(byTick))
	for ticker, s := range byTick {
		if s.N == 0 {
			continue
		}
		rows = append(rows, StatLine{
			Ticker: ticker, Count: s.N, Wins: s.Wins, WinRate: s.winRate(), EV: s.evPct(),
			Bias: a.stats.Bias(ticker),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Count > rows[j].Count })
	info.ByTicker = rows
	return info
}

// Accuracy — доля закрытых сделок, чей фактический исход (прибыль/убыток) совпал
// с ожиданием модели (знаком EV по тикеру). Это мера того, верные ли рекомендации
// даёт нейросеть на практике, т.е. эффективность самообучения.
func (a *Analyzer) Accuracy(tradesList []trades.Trade) float64 {
	if a == nil || len(tradesList) == 0 {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	match, tot := 0, 0
	for _, t := range tradesList {
		tickEV, _ := a.stats.EVUnlocked(t.Ticker)
		if tickEV == 0 {
			continue // по этой бумаге модель ещё не имеет собственного ожидания
		}
		tot++
		if (tickEV > 0) == t.Win {
			match++
		}
	}
	if tot == 0 {
		return 0
	}
	return float64(match) / float64(tot)
}

// vecUnlocked — построение вектора без захвата a.mu (вызывается под блокировкой);
// использует a.stats напрямую (без внутренней блокировки — уже удержана).
func (a *Analyzer) vecUnlocked(f Features) [NIn]float64 {
	var x [NIn]float64
	x[0] = clamp(f.Score, -1, 1)
	x[1] = clamp(f.Vol/10, 0, 3)
	switch f.Regime {
	case "тренд":
		x[2] = 1
	case "боковик":
		x[3] = 1
	case "волатильность":
		x[4] = 1
	}
	if wd := int(f.Weekday); wd >= 1 && wd <= 5 {
		x[4+wd] = 1
	}
	_, g := a.stats.EVUnlocked(f.Ticker)
	x[10] = clamp(g/2, -1, 1)
	x[11] = a.stats.WinRateUnlocked(f.Ticker)
	return x
}

// ------------------------- сохранение -------------------------

const (
	learnRate     = 0.05
	rebuildEpochs = 3
	saveEvery     = 8 // сохраняться каждые N онлайн-сделок
)

type persisted struct {
	Stats map[string]persistedStat `json:"stats"`
	Net   json.RawMessage          `json:"net"`
	NTr   int                      `json:"nTr"`
}

type persistedStat struct {
	N, Wins               int
	WinSum, LossSum       float64
	WinSumPct, LossSumPct float64
}

func (a *Analyzer) saveLocked() error {
	if a.path == "" {
		return nil
	}
	global, byTick := a.stats.snapshot()
	p := persisted{NTr: a.nTr, Stats: map[string]persistedStat{}}
	// элемент под ключом "" — глобальная статистика.
	ps := persistedStat{global.N, global.Wins, global.WinSum, global.LossSum, global.WinSumPct, global.LossSumPct}
	p.Stats[""] = ps
	for k, s := range byTick {
		p.Stats[k] = persistedStat{s.N, s.Wins, s.WinSum, s.LossSum, s.WinSumPct, s.LossSumPct}
	}
	netData, err := a.net.marshal()
	if err != nil {
		return err
	}
	p.Net = netData
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return err
	}
	tmp := a.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.path)
}

func (a *Analyzer) load(data []byte) error {
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if len(p.Net) > 0 {
		if err := a.net.unmarshal(p.Net); err != nil {
			return err
		}
	}
	a.nTr = p.NTr
	st := NewStats()
	for k, ps := range p.Stats {
		s := &stat{N: ps.N, Wins: ps.Wins, WinSum: ps.WinSum, LossSum: ps.LossSum,
			WinSumPct: ps.WinSumPct, LossSumPct: ps.LossSumPct}
		if k == "" {
			st.global = *s
		} else {
			cc := *s
			st.byTick[k] = &cc
		}
	}
	a.stats = st
	return nil
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ------------------------- методы Stats без блокировки -------------------------

func (st *Stats) EVUnlocked(ticker string) (tickEV, globalEV float64) {
	if s := st.byTick[ticker]; s != nil {
		tickEV = s.evPct()
	}
	globalEV = st.global.evPct()
	return
}

func (st *Stats) WinRateUnlocked(ticker string) float64 {
	if s := st.byTick[ticker]; s != nil {
		return s.winRate()
	}
	return 0.5
}
