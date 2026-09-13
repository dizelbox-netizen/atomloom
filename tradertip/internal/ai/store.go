package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store — JSON-хранилище снимков по дням: stockdata/ГГГГ/ММ/ДД/TICKER.json.
type Store struct {
	root              string
	mu                sync.Mutex
	summary           *StoreSummary
	summaryGeneration int
}

// NewStore создаёт каталог хранилища.
func NewStore(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("ai: пустой каталог хранилища")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Root возвращает путь к каталогу.
func (s *Store) Root() string { return s.root }

func (s *Store) dayPath(day time.Time) string {
	return filepath.Join(s.root, day.Format("2006"), day.Format("01"), day.Format("02"))
}

func (s *Store) tickerPath(day time.Time, ticker string) string {
	return filepath.Join(s.dayPath(day), sanitizeTicker(ticker)+".json")
}

func sanitizeTicker(t string) string {
	t = strings.ToUpper(strings.TrimSpace(t))
	var b strings.Builder
	for _, r := range t {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// Append сохраняет пачку снимков, группируя их по дням и исключая дубли по времени.
// Повторная загрузка исторических свечей не создаёт вторые записи.
func (s *Store) Append(snaps ...Snapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	byDayTicker := map[string][]Snapshot{}
	for _, snap := range snaps {
		if snap.Ticker == "" || snap.Timestamp.IsZero() {
			continue
		}
		day := snap.Timestamp.UTC().Format("2006-01-02")
		key := day + "|" + snap.Ticker
		byDayTicker[key] = append(byDayTicker[key], snap)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	summaryChanged := false
	for _, day := range byDayTicker {
		path := s.tickerPath(day[0].Timestamp.UTC(), day[0].Ticker)
		items, err := readJSON[[]Snapshot](path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		existing := map[string]struct{}{}
		for _, x := range items {
			existing[x.Timestamp.Format(time.RFC3339Nano)] = struct{}{}
		}
		changed := false
		for _, x := range day {
			key := x.Timestamp.Format(time.RFC3339Nano)
			if _, ok := existing[key]; ok {
				continue
			}
			items = append(items, x)
			existing[key] = struct{}{}
			changed = true
		}
		if !changed {
			// Повторный опрос той же свечи не должен переписывать весь дневной файл.
			continue
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Timestamp.Before(items[j].Timestamp) })
		if err := writeFileAtomic(path, mustJSON(items)); err != nil {
			return err
		}
		summaryChanged = true
	}
	if summaryChanged {
		s.summaryGeneration++
		s.summary = nil
	}
	return nil
}

// Tail читает только самые свежие снимки тикера, ограничивая число IO-операций.
// Это нужно для восстановления ring buffer после рестарта: вместо чтения всех
// дневных файлов за год достаточно прочитать дни от новой к старой, пока не
// наберется нужное число баров.
func (s *Store) Tail(ticker string, limit int) ([]Snapshot, error) {
	if ticker == "" || limit <= 0 {
		return nil, nil
	}
	days, err := s.Days()
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	for i := len(days) - 1; i >= 0; i-- {
		items, rerr := s.Day(days[i], ticker)
		if rerr != nil {
			return nil, rerr
		}
		if len(items) == 0 {
			continue
		}
		for j := len(items) - 1; j >= 0; j-- {
			out = append(out, items[j])
			if len(out) >= limit {
				break
			}
		}
		if len(out) >= limit {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out, nil
}

// SaveDay атомарно заменяет дневной файл тикера размеченными данными.
func (s *Store) SaveDay(day time.Time, ticker string, items []Snapshot) error {
	if ticker == "" {
		return errors.New("ai: пустой тикер")
	}
	path := s.tickerPath(day.UTC(), ticker)
	s.mu.Lock()
	defer s.mu.Unlock()
	items = dedupeSnapshots(items)
	sort.Slice(items, func(i, j int) bool { return items[i].Timestamp.Before(items[j].Timestamp) })
	if err := writeFileAtomic(path, mustJSON(items)); err != nil {
		return err
	}
	s.summaryGeneration++
	s.summary = nil
	return nil
}

// Day читает снимки тикера за день. Отсутствующий файл — не ошибка.
func (s *Store) Day(day time.Time, ticker string) ([]Snapshot, error) {
	path := s.tickerPath(day.UTC(), ticker)
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := readJSON[[]Snapshot](path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return dedupeSnapshots(items), nil
}

// Range читает снимки тикера за [from, to] включительно.
func (s *Store) Range(ticker string, from, to time.Time) ([]Snapshot, error) {
	if to.Before(from) {
		return nil, errors.New("ai: неверный диапазон дат")
	}
	var out []Snapshot
	for day := from.UTC(); !day.After(to.UTC()); day = day.AddDate(0, 0, 1) {
		items, err := s.Day(day, ticker)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// Days сканирует каталог и возвращает все найденные даты по возрастанию.
func (s *Store) Days() ([]time.Time, error) {
	var out []time.Time
	err := filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".json") || d.Name() == "model.json" {
			return nil
		}
		rel, rerr := filepath.Rel(s.root, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		if len(parts) != 4 {
			return nil
		}
		tm, perr := time.Parse("2006/01/02", strings.Join(parts[:3], "/"))
		if perr != nil {
			return nil
		}
		out = append(out, tm)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return dedupDays(out), nil
}

func dedupDays(days []time.Time) []time.Time {
	var out []time.Time
	for _, d := range days {
		if len(out) == 0 || !out[len(out)-1].Equal(d) {
			out = append(out, d)
		}
	}
	return out
}

// Tickers возвращает все тикеры из файловых имён.
func (s *Store) Tickers() ([]string, error) {
	set := map[string]struct{}{}
	err := filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(d.Name()) != ".json" {
			return nil
		}
		// В корне и в recommendations лежат модель/рекомендации; снимки — только
		// по пути YYYY/MM/DD/TICKER.json.
		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 4 || !isDatePath(parts[0], parts[1], parts[2]) {
			return nil
		}
		set[strings.TrimSuffix(d.Name(), ".json")] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

// StoreSummary — сводка по всем файлам снимков.
type StoreSummary struct {
	Total    int64
	Labeled  int64
	ByTicker map[string]TickerStatus
}

// Summary делает один обход каталога и возвращает общие/по-тикерные счётчики.
// Прежняя версия строила декартово произведение дней и тикеров и читала дневной
// файл для каждой пары; на большом списке это создавало тысячи повторных IO-запросов.
func (s *Store) Summary() (StoreSummary, error) {
	s.mu.Lock()
	if s.summary != nil {
		out := *s.summary
		out.ByTicker = make(map[string]TickerStatus, len(s.summary.ByTicker))
		for k, v := range s.summary.ByTicker {
			out.ByTicker[k] = v
		}
		s.mu.Unlock()
		return out, nil
	}
	generation := s.summaryGeneration
	s.mu.Unlock()
	var out StoreSummary
	out.ByTicker = make(map[string]TickerStatus)
	lastByTicker := make(map[string]time.Time)
	err := filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(d.Name()) != ".json" || strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		rel, rerr := filepath.Rel(s.root, path)
		if rerr != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 4 || !isDatePath(parts[0], parts[1], parts[2]) {
			return nil
		}
		items, jerr := readJSON[[]Snapshot](path)
		if jerr != nil {
			return jerr
		}
		ticker := ""
		if len(items) > 0 {
			ticker = items[0].Ticker
		}
		if ticker == "" {
			ticker = strings.TrimSuffix(parts[3], ".json")
		}
		if ticker == "" {
			return nil
		}
		st := out.ByTicker[ticker]
		for _, it := range items {
			if it.Labeled {
				out.Labeled++
				st.Labeled++
			}
			if it.Timestamp.After(lastByTicker[ticker]) {
				lastByTicker[ticker] = it.Timestamp
			}
		}
		st.Snapshots += int64(len(items))
		out.Total += int64(len(items))
		out.ByTicker[ticker] = st
		return nil
	})
	if err != nil {
		return out, err
	}
	for t, at := range lastByTicker {
		st := out.ByTicker[t]
		st.Last = at.Format(time.RFC3339)
		out.ByTicker[t] = st
	}
	cache := out
	cache.ByTicker = make(map[string]TickerStatus, len(out.ByTicker))
	for k, v := range out.ByTicker {
		cache.ByTicker[k] = v
	}
	s.mu.Lock()
	if s.summaryGeneration == generation {
		s.summary = &cache
	}
	s.mu.Unlock()
	return out, nil
}

// readJSON — маленькая generic-обёртка над os.ReadFile/Unmarshal.
func readJSON[T any](path string) (T, error) {
	var out T
	data, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("decode %s: %w", path, err)
	}
	return out, nil
}

func isDatePath(year, month, day string) bool {
	if len(year) != 4 || len(month) != 2 || len(day) != 2 {
		return false
	}
	for _, s := range []string{year, month, day} {
		for _, r := range s {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// dedupeSnapshots удаляет дубликаты по тикеру и времени. Если старая версия
// программы сохранила одну свечу дважды (например, сначала без разметки, затем
// с меткой), предпочтение отдается размеченной записи.
func dedupeSnapshots(items []Snapshot) []Snapshot {
	if len(items) < 2 {
		return items
	}
	type entry struct {
		snap Snapshot
	}
	byKey := map[string]entry{}
	order := make([]string, 0, len(items))
	for _, item := range items {
		key := item.Ticker + "|" + item.Timestamp.Format(time.RFC3339Nano)
		old, exists := byKey[key]
		if !exists {
			byKey[key] = entry{snap: item}
			order = append(order, key)
			continue
		}
		if item.Labeled && !old.snap.Labeled {
			byKey[key] = entry{snap: item}
		}
	}
	out := make([]Snapshot, 0, len(order))
	for _, key := range order {
		out = append(out, byKey[key].snap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out
}
