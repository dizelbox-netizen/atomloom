package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// AI2Rec — прогноз питон-ансамбля (trading_system/) по одному тикеру.
// Файл predictions.json пишет python main.py (см. trading_system/README.md);
// движок читает его лениво с контролем mtime.
type AI2Rec struct {
	Direction        int                `json:"direction"`          // 1 buy | -1 sell | 0 hold
	Confidence       float64            `json:"confidence"`         // 0..1 уверенность мета-модели
	ExpectedReturn   float64            `json:"expected_return"`    // ожидаемая доходность за гор., доля
	RiskScore        float64            `json:"risk_score"`         // 0..1
	PositionSizeHint float64            `json:"position_size_hint"` // 0..1 подсказка размера
	SignalAgreement  bool               `json:"signal_agreement"`   // подмодели согласны
	MetaPass         bool               `json:"meta_pass"`          // мета-модель пропустила сигнал (threshold)
	PathUncertainty  float64            `json:"path_uncertainty"`   // ширина конуса 10-90% на гор.сигнала, доля
	Forecast         []AI2Point         `json:"forecast,omitempty"` // путь прогноза (гор. баров) — розовая линия
	Models           map[string]float64 `json:"models,omitempty"`   // прогнозы подмоделей
}

// AI2Point — точка прогнозного пути ИИ2-прогноз (для графика). Lo/Hi — конус
// неопределённости (квантили 10/90% будущей доходности) — рисуется полосой
// вокруг розовой линии; 0 — старый прогноз без конуса.
type AI2Point struct {
	Time  time.Time `json:"time"`
	Price float64   `json:"price"`
	Lo    float64   `json:"lo,omitempty"`
	Hi    float64   `json:"hi,omitempty"`
}

// ai2File — корень данных ИИ2 (predictions.json и csv/).
type ai2File struct {
	GeneratedAt string            `json:"generated_at"`
	Timeframe   string            `json:"timeframe"`
	Horizon     int               `json:"horizon"`
	Tickers     map[string]AI2Rec `json:"tickers"`
}

// AI2 — потокобезопасное хранилище прогнозов ИИ2 с ленивой перезагрузкой по mtime.
type AI2 struct {
	mu          sync.Mutex
	path        string
	maxUnc      float64 // гейт входов по ширине конуса (0 — выкл)
	mtime       time.Time
	loggedMtime time.Time // mtime, о котором уже писали в лог — иначе спам на каждый вызов load()
	data        *ai2File
	fails       int
}

// NewAI2 создаёт хранилище прогнозов ИИ2 (path — файл predictions.json).
// maxUnc — порог ширины конуса неопределённости (path_uncertainty, доля
// цены): прогнозы с более широким конусом не ведут к входам ИИ2-стратегий
// (0 — гейт выключен).
func NewAI2(path string, maxUnc float64) *AI2 { return &AI2{path: path, maxUnc: maxUnc} }

// uncertain — конус шире порога (модель «не видит» ход; гейт входов).
func (a *AI2) uncertain(r *AI2Rec) bool {
	return a.maxUnc > 0 && r != nil && r.PathUncertainty > a.maxUnc
}

// load перечитывает predictions.json, если файл обновился. Ошибки не фатальны:
// питон может писать файл в момент чтения или ещё не создать его.
func (a *AI2) load() *ai2File {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := os.Stat(a.path)
	if err != nil {
		a.fails++
		return a.data
	}
	if a.data != nil && st.ModTime().Equal(a.mtime) {
		return a.data
	}
	raw, err := os.ReadFile(a.path)
	if err != nil {
		a.fails++
		return a.data
	}
	var f ai2File
	if err := json.Unmarshal(raw, &f); err != nil {
		// Возможно, файл в момент записи частично не дописан — не портим старые данные.
		a.fails++
		log.Printf("[ai2] predictions.json не читается: %v", err)
		return a.data
	}
	if len(f.Tickers) == 0 {
		// Файл без тикеров (мусор вроде «{}» от прерванного/неудавшегося прогона) — прежние
		// прогнозы НЕ затираем: лучше немного устаревшие данные, чем молчащие стратегии.
		a.fails++
		log.Printf("[ai2] predictions.json без тикеров — игнорирую, держу прежние прогнозы")
		return a.data
	}
	a.data, a.mtime, a.fails = &f, st.ModTime(), 0
	return a.data
}

// RecommendationByTicker — прогноз ИИ2 по тикеру (nil, если данных нет).
func (a *AI2) RecommendationByTicker(ticker string) *AI2Rec {
	f := a.load()
	if f == nil {
		return nil
	}
	if r, ok := f.Tickers[ticker]; ok {
		return &r
	}
	return nil
}

// Stale — давность predictions.json (0, если файл не читался).
func (a *AI2) Stale() time.Duration {
	f := a.load()
	if f == nil {
		return 0
	}
	t, err := time.Parse(time.RFC3339, f.GeneratedAt)
	if err != nil {
		return 0
	}
	return time.Since(t)
}

// Horizon — горизонт прогноза ИИ2 в M15-барах (0, если данных ещё нет).
func (a *AI2) Horizon() int {
	f := a.load()
	if f == nil {
		return 0
	}
	return f.Horizon
}

// ai2StrategySignal — провайдер 14-й стратегии «ИИ2-модуль»: направление и уверенность
// мета-модели python-ансамбля (LightGBM+TCN+Attention). BUY → +уверенность,
// SELL → −уверенность; без метки мета-модели (meta_pass) сигнал не срабатывает.
func ai2StrategySignal(ai2 *AI2) func(string) strategy.Result {
	return func(ticker string) strategy.Result {
		r := ai2.RecommendationByTicker(ticker)
		if r == nil || !r.MetaPass || r.Direction == 0 || r.Confidence <= 0 {
			return strategy.Result{Name: strategy.AI2StrategyName, Detail: "ИИ2-модуль: нет сигнала"}
		}
		if ai2.uncertain(r) {
			return strategy.Result{Name: strategy.AI2StrategyName,
				Detail: fmt.Sprintf("ИИ2-модуль: конус %.1f%% шире порога — входы гейтятся", r.PathUncertainty*100)}
		}
		sig := strategy.Hold
		det := "нет сигнала"
		switch {
		case r.Direction > 0:
			sig = strategy.Buy
			det = fmt.Sprintf("ИИ2-модуль: BUY (увер. %.0f%%, риск %.2f)", r.Confidence*100, r.RiskScore)
		case r.Direction < 0:
			sig = strategy.Sell
			det = fmt.Sprintf("ИИ2-модуль: SELL (увер. %.0f%%, риск %.2f)", r.Confidence*100, r.RiskScore)
		}
		if sig == strategy.Hold {
			return strategy.Result{Name: strategy.AI2StrategyName, Detail: "ИИ2-модуль: HOLD"}
		}
		return strategy.Result{Name: strategy.AI2StrategyName, Signal: sig, Score: r.Confidence, Fired: true, Detail: det}
	}
}

// ai2ProgSignal — провайдер 15-й стратегии «ИИ2-прогноз»: нормированная ожидаемая
// доходность за горизонт (зеркало «ИИ-прогноз»: totalRet/0.012 с клампом ±0.9).
// Срабатывает, когда |ожидаемая доходность| ≥ порога кругосветки ИИ-прогноза (0.25%).
func ai2ProgSignal(ai2 *AI2) func(string) strategy.Result {
	return func(ticker string) strategy.Result {
		r := ai2.RecommendationByTicker(ticker)
		if r == nil {
			return strategy.Result{Name: strategy.AI2ProgName, Detail: "ИИ2-прогноз: нет данных"}
		}
		if ai2.uncertain(r) {
			return strategy.Result{Name: strategy.AI2ProgName,
				Detail: fmt.Sprintf("ИИ2-прогноз: конус %.1f%% шире порога — сигнал гейтится", r.PathUncertainty*100)}
		}
		score := r.ExpectedReturn / 0.012
		if score > 0.9 {
			score = 0.9
		}
		if score < -0.9 {
			score = -0.9
		}
		sig, fired := strategy.Hold, false
		var det string
		switch {
		case r.ExpectedReturn >= 0.0025 && r.MetaPass:
			sig, fired = strategy.Buy, true
		case r.ExpectedReturn <= -0.0025 && r.MetaPass:
			sig, fired = strategy.Sell, true
		}
		if fired {
			det = fmt.Sprintf("ИИ2-прогноз: гор. 10 баров ≈ %.2f%% (увер. %.0f%%, согласие %v)",
				r.ExpectedReturn*100, r.Confidence*100, r.SignalAgreement)
		}
		return strategy.Result{Name: strategy.AI2ProgName, Signal: sig, Score: score, Fired: fired, Detail: det}
	}
}

// runAI2Export — фоновый экспорт собранных ИИ-модулем 1-минутных баров
// (ai_strategy_data/raw/ГГГГ/ММ/ДД/<ТИКЕР>.txt) в M15-CSV для питон-системы:
// <ai2dir>/csv/<ТИКЕР>.csv с колонками date,open,high,low,close,volume.
// Каждые 30 минут дописывает новые дни (инкрементально по датам в файле).
func runAI2Export(ctx context.Context, rawDir, ai2Dir string, days int, tickers []string) {
	if days <= 0 {
		days = 400
	}
	csvDir := filepath.Join(ai2Dir, "csv")
	if err := os.MkdirAll(csvDir, 0o755); err != nil {
		log.Printf("[ai2] csv-каталог: %v", err)
		return
	}
	exportOnce := func() {
		n := ai2ExportOnce(rawDir, csvDir, days, tickers, 120)
		if n > 0 {
			log.Printf("[ai2] экспорт CSV: %d тикеров → %s", n, csvDir)
		} else {
			log.Printf("[ai2] экспорт CSV: 0 тикеров (нет сырых баров в %s) — CSV не обновлялся", rawDir)
		}
	}
	exportOnce()
	tk := time.NewTicker(30 * time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			exportOnce()
		}
	}
}

// ai2ExportOnce — один проход экспорта raw→CSV; возвращает число записанных тикеров.
// minBars — минимум 15-мин баров на тикер (прод-порог 120 баров ≈ неделя, тесты — 0).
// Реализация — в internal/ai2 (общая с cmd/ai2export).
func ai2ExportOnce(rawDir, csvDir string, days int, tickers []string, minBars int) int {
	return ai2.ExportOnce(rawDir, csvDir, days, tickers, minBars)
}

// writeAI2CSV — обёртка над internal/ai2.WriteCSV (формат CSV движка ИИ2).
func writeAI2CSV(path string, bars []moex.Candle) error {
	return ai2.WriteCSV(path, bars)
}
