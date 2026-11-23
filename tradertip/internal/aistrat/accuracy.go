package aistrat

// Пер-тикерная историческая точность ИИ-модуля ([T320], пункт 5 отчёта 29.10,
// уточнение владельца «Сделать»): уверенность «100%» ничего не стоит, если по
// этому тикеру модель исторически ошибается. После каждого обучения на
// отложенной выборке считается точность направленных прогнозов ПО ТИКЕРАМ
// (прогноз BUY/SELL совпал с разметкой → hit), накапливается с затуханием
// (свежие обучения важнее старых) и хранится в models/ticker_accuracy.json.
// Движок использует её двумя способами:
//   - гейт: точность ниже AIEarlyMinAcc (при достаточной выборке) — байпас
//     «сильный BUY ИИ» по тикеру запрещён;
//   - размер: байпасный вход платит размером ∝ точности (×clamp(acc, 0.5, 1)).

import (
	"fmt"
	"sort"
	"sync"
)

// TickerAccStat — статистика точности направленных прогнозов по одному тикеру.
type TickerAccStat struct {
	Hits  int `json:"hits"`  // прогноз направления совпал с разметкой
	Total int `json:"total"` // всего направленных прогнозов на выборке
}

// Acc — точность [0..1]; 0.5 = монетка. Total==0 → 0.
func (s TickerAccStat) Acc() float64 {
	if s.Total <= 0 {
		return 0
	}
	return float64(s.Hits) / float64(s.Total)
}

// TickerAccuracyStore — потокобезопасное хранилище пер-тикерной точности
// (map читают торговый цикл и UI, пишет — горутина обучения).
type TickerAccuracyStore struct {
	mu         sync.RWMutex
	persistMu  sync.Mutex
	stats      map[string]TickerAccStat
	path       string
	issue      string
	generation uint64
	seen       bool
}

// NewTickerAccuracyStore — пустое хранилище с путём персистентности.
func NewTickerAccuracyStore(path string) *TickerAccuracyStore {
	return &TickerAccuracyStore{stats: map[string]TickerAccStat{}, path: path}
}

// Load читает статистику с диска (нет файла — пустое хранилище, не ошибка).
func (ts *TickerAccuracyStore) Load() error {
	return ts.loadAccuracy()
}

// Save атомарно пишет статистику на диск (tmp → rename).
func (ts *TickerAccuracyStore) Save() error {
	return ts.saveAccuracy()
}

// Merge добавляет свежую статистику обучения к накопленной с затуханием:
// старые счётчики гасятся (decay < 1), новые входят полностью — точность
// «последних обучений» важнее накопленной за месяцы (модель меняется).
func (ts *TickerAccuracyStore) Merge(fresh map[string]TickerAccStat, decay float64) {
	_ = ts.MergeChecked(fresh, decay)
}

// Get возвращает точность по тикеру и объём выборки (ok=false — данных нет).
func (ts *TickerAccuracyStore) Get(ticker string) (acc float64, n int, ok bool) {
	ts.mu.RLock()
	if ts.issue != "" {
		ts.mu.RUnlock()
		return 0, 0, false
	}
	st, has := ts.stats[ticker]
	ts.mu.RUnlock()
	if !has || st.Total <= 0 {
		return 0, 0, false
	}
	return st.Acc(), st.Total, true
}

// Summary — топ-строки «лучшие/худшие тикеры» для лога обучения (для владельца).
func (ts *TickerAccuracyStore) Summary(limit int) (worst, best []string) {
	ts.mu.RLock()
	if ts.issue != "" {
		ts.mu.RUnlock()
		return nil, nil
	}
	type kv struct {
		t string
		s TickerAccStat
	}
	all := make([]kv, 0, len(ts.stats))
	for t, st := range ts.stats {
		if st.Total > 0 {
			all = append(all, kv{t, st})
		}
	}
	ts.mu.RUnlock()
	sort.Slice(all, func(i, j int) bool { return all[i].s.Acc() < all[j].s.Acc() })
	for i, it := range all {
		line := fmt.Sprintf("%s %.0f%% (%d пр.)", it.t, it.s.Acc()*100, it.s.Total)
		if i < limit {
			worst = append(worst, line)
		}
		if i >= len(all)-limit {
			best = append(best, line)
		}
	}
	return worst, best
}
