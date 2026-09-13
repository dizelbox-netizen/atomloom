package ai

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// RecStore хранит рекомендации и их фактические исходы в JSONL по дням.
type RecStore struct {
	root string
	mu   sync.Mutex
}

// NewRecStore создаёт каталог рекомендаций.
func NewRecStore(root string) (*RecStore, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &RecStore{root: root}, nil
}

func (r *RecStore) path(day time.Time) string {
	return filepath.Join(r.root, day.Format("2006"), day.Format("01"), day.Format("02")+".json")
}

// Append добавляет рекомендацию. Повторный опрос той же свечи не перезаписывает
// исходный сигнал, иначе журнал теряет момент первичной рекомендации. Обратная связь
// (заполненный RealizedPnL у ещё не оценённой записи) — единственное разрешённое обновление.
func (r *RecStore) Append(rec Recommendation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	day := rec.Timestamp.UTC()
	path := r.path(day)
	items, err := readJSON[[]Recommendation](path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for i := range items {
		if items[i].ID != rec.ID {
			continue
		}
		if rec.Evaluated && !items[i].Evaluated {
			items[i] = rec
		}
		return writeFileAtomic(path, mustJSON(items))
	}
	items = append(items, rec)
	sort.SliceStable(items, func(i, j int) bool { return items[i].Timestamp.Before(items[j].Timestamp) })
	return writeFileAtomic(path, mustJSON(items))
}

// Range читает рекомендации за диапазон дат.
func (r *RecStore) Range(from, to time.Time) ([]Recommendation, error) {
	if to.Before(from) {
		return nil, errors.New("ai: неверный диапазон рекомендаций")
	}
	var out []Recommendation
	for d := from.UTC(); !d.After(to.UTC()); d = d.AddDate(0, 0, 1) {
		items, err := readJSON[[]Recommendation](r.path(d))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		out = append(out, items...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out, nil
}

// feedbackMetrics считает win rate, avg profit/loss и Sharpe-like ratio.
func feedbackMetrics(recs []Recommendation) Metrics {
	var out Metrics
	var profits, losses []float64
	for _, rec := range recs {
		// HOLD — это отсутствие сделки. Если включить его в метрики с P/L=0,
		// win rate и Sharpe-like размываются нулевыми сигналами.
		if !rec.Evaluated || rec.RealizedPnL == nil || (rec.Action != "BUY" && rec.Action != "SELL") {
			continue
		}
		pnl := *rec.RealizedPnL
		out.Samples++
		out.PnL += pnl
		if pnl >= 0 {
			out.Wins++
			profits = append(profits, pnl)
		} else {
			out.Losses++
			losses = append(losses, pnl)
		}
	}
	if out.Samples > 0 {
		out.WinRate = float64(out.Wins) / float64(out.Samples)
	}
	if len(profits) > 0 {
		for _, v := range profits {
			out.AvgProfit += v
		}
		out.AvgProfit /= float64(len(profits))
	}
	if len(losses) > 0 {
		for _, v := range losses {
			out.AvgLoss += v
		}
		out.AvgLoss /= float64(len(losses))
	}
	// Sharpe-like: средняя доходность / std по рекомендациям. Консервативно 0 при <2 точках.
	if out.Samples > 1 {
		mean := out.PnL / float64(out.Samples)
		var ss float64
		for _, rec := range recs {
			if rec.Evaluated && rec.RealizedPnL != nil && (rec.Action == "BUY" || rec.Action == "SELL") {
				d := *rec.RealizedPnL - mean
				ss += d * d
			}
		}
		sd := math.Sqrt(ss / float64(out.Samples-1))
		if sd > 0 {
			out.SharpeLike = mean / sd * math.Sqrt(252)
		}
	}
	return out
}
