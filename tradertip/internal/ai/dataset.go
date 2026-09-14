package ai

import (
	"context"
	"log"
	"time"
)

// Sample — обучающий пример: окно признаков K×F и hindsight-класс.
type Sample struct {
	Ticker string
	Start  time.Time
	End    time.Time
	X      [][]float64
	Y      int
	Weight float64
	Profit float64
}

// TrainMetrics — строка лога обучения.
type TrainMetrics struct {
	Epoch         int        `json:"epoch"`
	TrainLoss     float64    `json:"train_loss"`
	TrainAccuracy float64    `json:"train_accuracy"`
	ValidLoss     float64    `json:"val_loss"`
	ValidAccuracy float64    `json:"val_accuracy"`
	ValidF1       [3]float64 `json:"val_f1"`
	Samples       int        `json:"samples"`
	TrainSamples  int        `json:"train_samples"`
	ValidSamples  int        `json:"val_samples"`
	// Состав обучающей выборки по классам (что именно видел блок при обучении).
	ClassBuy   int       `json:"class_buy"`
	ClassSell  int       `json:"class_sell"`
	ClassHold  int       `json:"class_hold"`
	FinishedAt time.Time `json:"finished_at"`
}

// classWeights возвращает обратные к частоте веса классов, нормированные так,
// чтобы средний вес был равен 1. Это лечит дисбаланс HOLD (обычно 80–90%).
func classWeights(samples []Sample) [3]float64 {
	var counts [3]int
	for _, s := range samples {
		if s.Y >= 0 && s.Y < 3 {
			counts[s.Y]++
		}
	}
	var out [3]float64
	total := 0
	for _, c := range counts {
		total += c
	}
	if total == 0 {
		return out
	}
	sum := 0.0
	for i, c := range counts {
		if c > 0 {
			out[i] = float64(total) / (3 * float64(c))
		}
		sum += out[i]
	}
	// Дополнительное сглаживание: 0.7*частотный вес + 0.3*1 — меньше агрессии
	// при почти полном отсутствии одного класса.
	for i := range out {
		if counts[i] == 0 {
			out[i] = 1
		} else {
			out[i] = 0.7*out[i] + 0.3
		}
	}
	return out
}

// buildSamples превращает размеченные снимки в скользящие окна. Окно не пересекает
// слишком большой разрыв по времени: если данные пропущены, серия начинается заново.
func buildSamples(ticker string, snaps []Snapshot, cfg Config) []Sample {
	var out []Sample
	gapMultiplier := 2
	if cfg.CandleInterval >= 1440 {
		// Дневные данные закономерно содержат выходные и праздники.
		gapMultiplier = 5
	}
	for i := cfg.FeatureWindow - 1; i < len(snaps); i++ {
		cur := snaps[i]
		label, ok := labelOf(cur)
		if !ok || !cur.Labeled || cur.ProfitPotential == nil {
			continue
		}
		// Окно должно быть непрерывным по времени.
		if snaps[i-cfg.FeatureWindow+1].Timestamp.Sub(snaps[i].Timestamp) > time.Duration(cfg.FeatureWindow*gapMultiplier*cfg.CandleInterval)*time.Minute {
			continue
		}
		X := make([][]float64, 0, cfg.FeatureWindow)
		valid := true
		for j := i - cfg.FeatureWindow + 1; j <= i; j++ {
			if len(snaps[j].Features) != NumFeatures() || snaps[j].Price <= 0 {
				valid = false
				break
			}
			if j > i-cfg.FeatureWindow+1 && snaps[j].Timestamp.Sub(snaps[j-1].Timestamp) > time.Duration(gapMultiplier*cfg.CandleInterval)*time.Minute {
				valid = false
				break
			}
			X = append(X, snaps[j].Features)
		}
		if !valid {
			continue
		}
		profit := *cur.ProfitPotential
		if label == LabelSell && cur.ProfitSell != nil {
			profit = *cur.ProfitSell
		} else if label == LabelBuy && cur.ProfitBuy != nil {
			profit = *cur.ProfitBuy
		}
		out = append(out, Sample{
			Ticker: ticker,
			Start:  snaps[i-cfg.FeatureWindow+1].Timestamp,
			End:    cur.Timestamp,
			X:      X,
			Y:      int(label),
			Weight: 1,
			Profit: profit,
		})
	}
	return out
}

// LoadTrainingSamples читает все сохранённые дни за lookback и размечает их,
// если разметка ещё не завершена. Функция не требует сети и безопасна для тестов.
func (s *Service) LoadTrainingSamples(ctx context.Context) ([]Sample, error) {
	cfg := s.Config()
	to := time.Now().UTC()
	from := to.AddDate(0, 0, -cfg.TrainingLookbackDays)
	stored, err := s.store.Tickers()
	if err != nil {
		return nil, err
	}
	// Если в конфиге задан список тикеров, обучаемся только на нем: данные старых
	// прогонов и посторонних бумаг не должны размывать текущую модель.
	tickers := stored
	if len(cfg.Tickers) > 0 {
		want := make(map[string]struct{}, len(cfg.Tickers))
		for _, t := range cfg.Tickers {
			want[sanitizeTicker(t)] = struct{}{}
		}
		tickers = tickers[:0]
		for _, t := range stored {
			if _, ok := want[t]; ok {
				tickers = append(tickers, t)
			}
		}
	}
	var out []Sample
	for _, ticker := range tickers {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		default:
		}
		items, err := s.store.Range(ticker, from, to)
		if err != nil {
			log.Printf("[ai] чтение %s: %v", ticker, err)
			continue
		}
		// Если файлы старые/не размечены, размечаем в памяти. Обновлять файлы
		// не обязательно: они будут перезаписаны при LabelDay.
		items = LabelSnapshots(items, cfg, to)
		out = append(out, buildSamples(ticker, items, cfg)...)
	}
	if len(out) > cfg.MaxTrainSamples {
		// Хронологически берём последние N — старые выбросы не должны вытеснять свежий рынок.
		out = out[len(out)-cfg.MaxTrainSamples:]
	}
	sortSamplesChronologically(out)
	return out, nil
}
