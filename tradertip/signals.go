package main

import (
	"bufio"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Forward-метрики качества сигналов (по образцу Tickeron/Composer): каждый открытый
// вход фиксируется как «сигнал», а затем на горизонте проверяется его исход — сумела
// ли цена пройти к целевой прибыли (хит) или ушла к стопу / истёк горизонт (мисс).
// По накопленным исходам считаются точность, средний выигрыш при успехе и средний
// проигрыш при провале — живая оценка работоспособности сигнальной стратегии.

// SignalState — статус сигнала.
type SignalState string

const (
	SignalOpen SignalState = "open"
	SignalHit  SignalState = "hit"
	SignalMiss SignalState = "miss"
)

// SignalRecord — одна запись открытого входа и его forward-исход.
type SignalRecord struct {
	Ticker   string      `json:"ticker"`
	Dir      string      `json:"dir"` // long | short
	OpenTime time.Time   `json:"openTime"`
	Entry    float64     `json:"entry"`           // цена входа
	Score    float64     `json:"score,omitempty"` // композитный балл на входе
	Target   float64     `json:"target"`          // целевая цена (хит для лонга — выше входа)
	Stop     float64     `json:"stop"`            // стоп (мисс для лонга — ниже входа)
	State    SignalState `json:"state"`
	Settle   float64     `json:"settle,omitempty"`  // цена, по которой сигнал закрыт (хит/мисс/экспайр)
	GainPct  float64     `json:"gainPct,omitempty"` // исход в % от входа
	Best     float64     `json:"best,omitempty"`    // макс. благоприятное отклонение, % (для лонга)
	Strat    string      `json:"strat,omitempty"`   // сильнейшая сработавшая стратегия на входе
	Rev      bool        `json:"rev,omitempty"`     // вход через реверс «ИИ-прогноз» (forward-метрики реверсов)
}

// SignalTracker — потокобезопасный накопитель сигналов. Держит последние Max записей
// в памяти и, если задан файл, дописывает каждую строкой JSON (как broker.Journal).
// Файл — журнал версий; когда он разрастается сверх signalCompactBytes, переписывается
// до последних версий текущих записей (раньше рос неограниченно).
type SignalTracker struct {
	mu      sync.Mutex
	file    string
	items   []SignalRecord
	Max     int
	TPPct   float64 // целевая прибыль хита, доля цены (Tickeron: +2%)
	SLPct   float64 // запас стопа-мисса, доля цены
	Horizon time.Duration

	fileMu sync.Mutex // сериализация записи файла + счётчика размера (порядок: fileMu → mu)
	size   int64      // текущий размер файла на диске (для решения о компакции)
}

// signalCompactBytes — порог размера файла сигналов, при превышении которого файл
// переписывается до последних версий записей.
const signalCompactBytes = 4 << 20 // 4 МБ

// NewSignalTracker создаёт накопитель. file может быть пустым (только в памяти).
func NewSignalTracker(file string) *SignalTracker {
	t := &SignalTracker{file: file, Max: 1000, TPPct: 0.02, SLPct: 0.02, Horizon: 6 * time.Hour}
	if file != "" {
		if f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			if st, serr := f.Stat(); serr == nil {
				t.size = st.Size()
			}
			_ = f.Close()
		}
		t.load()
	}
	return t
}

// load восстанавливает историю сигналов из JSON-lines. Файл дописывается после
// каждого изменения статуса, поэтому для одного сигнала может быть несколько
// версий: в метрики берем только последнюю.
func (t *SignalTracker) load() {
	if t.file == "" {
		return
	}
	versions := map[string][]SignalRecord{}
	f, err := os.Open(t.file)
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var r SignalRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil || r.Ticker == "" {
			continue
		}
		id := r.Ticker + "|" + r.Dir + "|" + r.OpenTime.Format(time.RFC3339Nano)
		versions[id] = append(versions[id], r)
	}
	for _, vs := range versions {
		t.items = append(t.items, vs[len(vs)-1])
	}
	sort.SliceStable(t.items, func(i, j int) bool {
		return t.items[i].OpenTime.Before(t.items[j].OpenTime)
	})
	if len(t.items) > t.Max {
		t.items = t.items[len(t.items)-t.Max:]
	}
}

// Open фиксирует новый сигнал-вход (открытие позиции). target/stop рассчитываются
// от цены входа по TPPct/SLPct в направлении Dir.
func (t *SignalTracker) Open(dir, ticker string, entry, score float64, now time.Time) {
	t.OpenMeta(dir, ticker, entry, score, "", false, now)
}

// OpenMeta — расширенный Open: дополнительно фиксирует стратегию-победителя на
// входе и признак реверс-входа «ИИ-прогноз» (для forward-метрик точности реверсов).
func (t *SignalTracker) OpenMeta(dir, ticker string, entry, score float64, strat string, rev bool, now time.Time) {
	if dir != "long" && dir != "short" {
		return
	}
	if entry <= 0 {
		return
	}
	rec := SignalRecord{Ticker: ticker, Dir: dir, OpenTime: now, Entry: entry, Score: score, Strat: strat, Rev: rev, State: SignalOpen}
	if dir == "long" {
		rec.Target = entry * (1 + t.TPPct)
		rec.Stop = entry * (1 - t.SLPct)
	} else {
		rec.Target = entry * (1 - t.TPPct)
		rec.Stop = entry * (1 + t.SLPct)
	}
	t.append(rec)
}

// Refresh проверяет открытые сигналы по текущим ценам: достижение цели → hit,
// достижение стопа → miss, истечение горизонта → miss. price: тикер → текущая цена.
func (t *SignalTracker) Refresh(price map[string]float64, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	settled := false
	for i := range t.items {
		r := &t.items[i]
		if r.State != SignalOpen {
			continue
		}
		p, ok := price[r.Ticker]
		if !ok || p <= 0 {
			continue
		}
		// Наилучшее благоприятное отклонение (для лонга — рост, для шорта — падение).
		if r.Dir == "long" {
			if g := (p/r.Entry - 1) * 100; g > r.Best {
				r.Best = g
			}
		} else {
			if g := (1 - p/r.Entry) * 100; g > r.Best {
				r.Best = g
			}
		}
		hit, miss := false, false
		if (r.Dir == "long" && p >= r.Target) || (r.Dir == "short" && p <= r.Target) {
			hit = true
		} else if (r.Dir == "long" && p <= r.Stop) || (r.Dir == "short" && p >= r.Stop) {
			miss = true
		}
		switch {
		case hit:
			r.State, r.Settle = SignalHit, p
			r.GainPct = t.gainPct(r, p)
			settled = true
		case miss:
			r.State, r.Settle = SignalMiss, p
			r.GainPct = t.gainPct(r, p)
			settled = true
		case now.After(r.OpenTime.Add(t.Horizon)):
			// Горизонт истёк без цели: мисс (засчитываем фактическую доходность).
			r.State, r.Settle = SignalMiss, p
			r.GainPct = t.gainPct(r, p)
			settled = true
		}
		if settled {
			settled = false
			t.upsertInMemory(*r)
			t.persist(*r)
		}
	}
}

// gainPct считает доходность сигнала от входа по цене закрытия p.
func (t *SignalTracker) gainPct(r *SignalRecord, p float64) float64 {
	if r.Entry <= 0 {
		return 0
	}
	if r.Dir == "long" {
		return (p/r.Entry - 1) * 100
	}
	return (r.Entry/p - 1) * 100
}

// SignalsMetrics — сводная статистика по закрытым сигналам.
type SignalsMetrics struct {
	Total      int     `json:"total"`      // всего зафиксировано входов
	Settled    int     `json:"settled"`    // закрыто (hit+miss)
	Hits       int     `json:"hits"`       // достигли целевой прибыли
	Misses     int     `json:"misses"`     // провал (стоп или истекший горизонт)
	HitRate    float64 `json:"hitRate"`    // точность (доля хитов среди закрытых)
	AvgGainPct float64 `json:"avgGainPct"` // средний выигрыш при успехе, %
	AvgLossPct float64 `json:"avgLossPct"` // средний проигрыш при провале, % (отрицательный)
	Open       int     `json:"open"`       // ещё не закрыто
	RevTotal   int     `json:"revTotal"`   // реверс-входов «ИИ-прогноз» всего
	RevSettled int     `json:"revSettled"` // реверсов закрыто (hit+miss)
	RevHits    int     `json:"revHits"`    // реверсов с хитом
	RevMisses  int     `json:"revMisses"`  // реверсов с провалом
	RevHitRate float64 `json:"revHitRate"` // точность реверсов (доля хитов среди закрытых)
}

// Metrics возвращает сводную статистику качества сигналов.
func (t *SignalTracker) Metrics() SignalsMetrics {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := SignalsMetrics{Total: len(t.items)}
	for _, r := range t.items {
		switch r.State {
		case SignalOpen:
			m.Open++
		case SignalHit:
			m.Settled++
			m.Hits++
			m.AvgGainPct += r.GainPct
		case SignalMiss:
			m.Settled++
			m.Misses++
			m.AvgLossPct += r.GainPct
		}
		if !r.Rev {
			continue // общие метрики посчитаны; реверсы — ниже
		}
		m.RevTotal++
		switch r.State {
		case SignalHit:
			m.RevSettled++
			m.RevHits++
		case SignalMiss:
			m.RevSettled++
			m.RevMisses++
		}
	}
	if m.Hits > 0 {
		m.AvgGainPct /= float64(m.Hits)
	}
	if m.Misses > 0 {
		m.AvgLossPct /= float64(m.Misses)
	}
	if m.Settled > 0 {
		m.HitRate = float64(m.Hits) / float64(m.Settled)
	}
	if m.RevSettled > 0 {
		m.RevHitRate = float64(m.RevHits) / float64(m.RevSettled)
	}
	return m
}

// Peek возвращает копию последних записей (новые — последними).
func (t *SignalTracker) Peek(n int) []SignalRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n <= 0 || n > len(t.items) {
		n = len(t.items)
	}
	out := make([]SignalRecord, n)
	copy(out, t.items[len(t.items)-n:])
	return out
}

// append добавляет запись в память и персистит.
func (t *SignalTracker) append(r SignalRecord) {
	t.mu.Lock()
	t.upsertInMemory(r)
	if len(t.items) > t.Max {
		t.items = t.items[len(t.items)-t.Max:]
	}
	t.mu.Unlock()
	t.persist(r)
}

// upsertInMemory заменяет последнюю версию того же сигнала в памяти. Файл —
// журнал изменений, а метрики должны учитывать только финальное состояние.
func (t *SignalTracker) upsertInMemory(r SignalRecord) {
	id := r.Ticker + "|" + r.Dir + "|" + r.OpenTime.Format(time.RFC3339Nano)
	for i := len(t.items) - 1; i >= 0; i-- {
		old := t.items[i]
		if old.Ticker+"|"+old.Dir+"|"+old.OpenTime.Format(time.RFC3339Nano) == id {
			t.items[i] = r
			return
		}
	}
	t.items = append(t.items, r)
}

// persist дописывает запись строкой JSON в файл (если задан); при превышении
// порога размера файл переписывается до последних версий записей. Файловые
// операции сериализуются fileMu (порядок блокировок fileMu → mu един везде).
func (t *SignalTracker) persist(r SignalRecord) {
	if t.file == "" {
		return
	}
	t.fileMu.Lock()
	defer t.fileMu.Unlock()
	if line, err := json.Marshal(r); err == nil {
		line = append(line, '\n')
		if f, err := os.OpenFile(t.file, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.Write(line)
			_ = f.Close()
			t.size += int64(len(line))
		}
	}
	if t.size > signalCompactBytes {
		t.compactFileLocked()
	}
}

// compactFileLocked переписывает файл сигналов до последних версий текущих записей
// (атомарно: tmp + rename). Метрики считают по окну Max — урезание файла до них
// семантику не меняет, а бесконечный рост и чтение всей истории на старте убирает.
// Вызывается под fileMu; снимок items берётся под mu.
func (t *SignalTracker) compactFileLocked() {
	t.mu.Lock()
	items := make([]SignalRecord, len(t.items))
	copy(items, t.items)
	t.mu.Unlock()
	var b strings.Builder
	for _, it := range items {
		if line, err := json.Marshal(it); err == nil {
			b.Write(line)
			b.WriteByte('\n')
		}
	}
	data := []byte(b.String())
	tmp := t.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, t.file); err == nil {
		t.size = int64(len(data))
	}
}
