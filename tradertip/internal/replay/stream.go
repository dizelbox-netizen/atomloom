// Пакет replay — запись и чтение «потока решений» движка: снимок котировок,
// состояния движка и принятых решений на каждый цикл торговли. Это сырьё для
// диагностики. Legacy-формат НЕ содержит всех входов decide(), эффективной
// конфигурации и ответов автонастройки; совпадение действий не сертифицирует
// эмуляцию, реальные исполнения или прибыльность.
//
// Файлы: data/<аккаунт>/quotes/ГГГГ/ММ/ДД.jsonl.gz — gzip-сжатый JSONL,
// одна строка = один цикл (CycleSnap). Запись append-only, ротация по дню.
// Здесь же — версионирование изменяемых артефактов (модель, прогнозы,
// tune-профиль): ArchiveCopy кладёт копию в архив, только если содержимое
// изменилось (по хешу), — «что знала система в момент X» остаётся восстановимым.
package replay

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// TickSnap — legacy-подмножество Quote и состояния. Не все входы decide()
// сохранены; состояние scaled/peak/gates записано уже после решения.
type TickSnap struct {
	Ticker      string             `json:"tk"`
	Price       float64            `json:"p"`
	Score       float64            `json:"score"`
	Signal      string             `json:"sig"`
	Raw         string             `json:"raw"`
	Reason      string             `json:"why,omitempty"`
	BuyLimit    float64            `json:"buy,omitempty"`
	SellLimit   float64            `json:"sell,omitempty"`
	StopLoss    float64            `json:"sl,omitempty"`
	TakeProfit  float64            `json:"tp,omitempty"`
	ShortStop   float64            `json:"ssl,omitempty"`
	ShortCover  float64            `json:"sc,omitempty"`
	Regime      string             `json:"reg,omitempty"`
	Volatility  float64            `json:"vol,omitempty"`
	RVOL        float64            `json:"rvol,omitempty"`
	RVOLIssue   string             `json:"rvolIssue,omitempty"`
	TurnoverPM  float64            `json:"tov,omitempty"`
	DayTurnover float64            `json:"dtov,omitempty"`
	Vwap        float64            `json:"vwap,omitempty"`
	VwapPct     float64            `json:"vwapPct,omitempty"`
	DropPct     float64            `json:"drop,omitempty"`
	GrindDrop   float64            `json:"grind,omitempty"`
	Indicators  []float64          `json:"ind,omitempty"`
	Strats      []float64          `json:"st,omitempty"`
	StratsMap   map[string]float64 `json:"stm,omitempty"`
	Strategy    string             `json:"strat,omitempty"`
	ModelFactor float64            `json:"mf,omitempty"`
	MomUp       bool               `json:"momUp,omitempty"`
	TrendOK     bool               `json:"tOK,omitempty"`
	TrendDown   bool               `json:"tDown,omitempty"`
	HTFOK       bool               `json:"htfOK,omitempty"`
	HTFDown     bool               `json:"htfDown,omitempty"`
	H1Down      bool               `json:"h1Down,omitempty"`
	AIStrongBuy bool               `json:"aiBuy,omitempty"`
	Priority    bool               `json:"prio,omitempty"`
	Error       string             `json:"err,omitempty"`
	SanityBad   bool               `json:"sanity,omitempty"`
	// Состояние позиции и контекста на момент решения.
	Held      int     `json:"held,omitempty"`
	AvgCost   float64 `json:"avg,omitempty"`
	Scaled    bool    `json:"scaled,omitempty"`
	WinPeak   float64 `json:"wp,omitempty"`
	Cooldown  string  `json:"cd,omitempty"` // до какого времени закрыт повторный вход
	GatePeak  int     `json:"gPk,omitempty"`
	GateKnife int     `json:"gKn,omitempty"`
	GateWall  int     `json:"gWl,omitempty"`
	// Итоговое решение живого движка в этом цикле.
	Action string `json:"act,omitempty"` // BUY | SELL | SHORT | COVER | HOLD
	Qty    int    `json:"qty,omitempty"`
}

// CycleSnap — снимок одного цикла.
type CycleSnap struct {
	Ts      time.Time          `json:"ts"`
	Total   float64            `json:"total"`            // капитал (свободно + позиции)
	Free    float64            `json:"free"`             // доступно к расходованию
	Hurdle  float64            `json:"hurdle,omitempty"` // порог профита с издержками
	Breadth float64            `json:"br,omitempty"`     // широта рынка
	CfgF    map[string]float64 `json:"cfgF,omitempty"`
	CfgB    map[string]bool    `json:"cfgB,omitempty"`
	CfgS    map[string]string  `json:"cfgS,omitempty"`
	Ticks   []TickSnap         `json:"t"`
}

// Writer — потоковая запись снимков в посуточные gzip-JSONL файлы.
type Writer struct {
	mu  sync.Mutex
	dir string
	f   *os.File
	gz  *gzip.Writer
	day string
}

// NewWriter создаёт писатель потоков в каталог dir (создаётся при первом Write).
func NewWriter(dir string) *Writer { return &Writer{dir: dir} }

// Write дописывает снимок в файл соответствующего дня (ротация по дате).
func (w *Writer) Write(c CycleSnap) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	day := c.Ts.Format("2006-01-02")
	if w.f == nil || day != w.day {
		if err := w.rotateLocked(c.Ts); err != nil {
			return err
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := w.gz.Write(append(b, '\n')); err != nil {
		return err
	}
	// Сброс на диск каждый цикл: рестарт не теряет записанное.
	return w.gz.Flush()
}

func (w *Writer) rotateLocked(ts time.Time) error {
	if w.gz != nil {
		_ = w.gz.Close()
	}
	if w.f != nil {
		_ = w.f.Close()
		w.f = nil
	}
	day := ts.Format("2006-01-02")
	parts := strings.SplitN(day, "-", 3)
	path := filepath.Join(w.dir, parts[0], parts[1])
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(path, day+".jsonl.gz"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	w.f = f
	w.gz = gzip.NewWriter(f)
	w.day = day
	return nil
}

// Close закрывает текущий файл.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.gz != nil {
		_ = w.gz.Close()
		w.gz = nil
	}
	if w.f != nil {
		err := w.f.Close()
		w.f = nil
		return err
	}
	return nil
}

// ReadDay returns a complete validated day or no records and an error. A damaged
// suffix must never turn a partial prefix into apparently successful evidence.
func ReadDay(root, day string) ([]CycleSnap, error) {
	return ReadDayContext(context.Background(), root, day)
}

func ReadDayContext(ctx context.Context, root, day string) ([]CycleSnap, error) {
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil || parsed.Format("2006-01-02") != day {
		return nil, fmt.Errorf("день должен быть в формате ГГГГ-ММ-ДД")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parts := strings.Split(day, "-")
	path := filepath.Join(root, parts[0], parts[1], day+".jsonl.gz")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	return readCycleRecords(ctx, gz, day, 128<<20, 16<<20)
}

func readCycleRecords(ctx context.Context, src io.Reader, day string, maxBytes int64, maxLine int) ([]CycleSnap, error) {
	limited := &io.LimitedReader{R: src, N: maxBytes + 1}
	sc := bufio.NewScanner(limited)
	sc.Buffer(make([]byte, 0, min(64<<10, maxLine)), maxLine)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return 0, nil, fmt.Errorf("незавершённая строка потока")
		}
		return 0, nil, nil
	})
	var out []CycleSnap
	var previous time.Time
	line := 0
	for sc.Scan() {
		line++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if limited.N <= 0 {
			return nil, fmt.Errorf("поток превышает лимит %d байт", maxBytes)
		}
		var c CycleSnap
		if err := uniqueJSONKeys(json.NewDecoder(bytes.NewReader(sc.Bytes())), 0); err != nil {
			return nil, fmt.Errorf("строка %d: %w", line, err)
		}
		decoder := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&c); err != nil {
			return nil, fmt.Errorf("строка %d: %w", line, err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("строка %d: лишние JSON-данные", line)
		}
		if c.Ts.IsZero() || c.Ts.Format("2006-01-02") != day || (!previous.IsZero() && !c.Ts.After(previous)) {
			return nil, fmt.Errorf("строка %d: неверный день или непоследовательное время", line)
		}
		seen := make(map[string]bool, len(c.Ticks))
		for _, tick := range c.Ticks {
			if tick.Ticker == "" || seen[tick.Ticker] || tick.Qty < 0 {
				return nil, fmt.Errorf("строка %d: пустой/повторный тикер или отрицательное количество", line)
			}
			seen[tick.Ticker] = true
		}
		previous = c.Ts
		out = append(out, c)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limited.N <= 0 {
		return nil, fmt.Errorf("поток превышает лимит %d байт", maxBytes)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("чтение потока после строки %d: %w", line, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("пустой поток решений")
	}
	return out, nil
}

func uniqueJSONKeys(dec *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("слишком глубокий JSON")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := tok.(string)
			if !ok || seen[key] {
				return fmt.Errorf("повторный или неверный JSON-ключ")
			}
			seen[key] = true
			if err := uniqueJSONKeys(dec, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for dec.More() {
			if err := uniqueJSONKeys(dec, depth+1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("неверная JSON-структура")
	}
	_, err = dec.Token()
	return err
}

// Coverage — полнота записи дня: сколько циклов, среднее число бумаг в цикле
// и доля циклов, где присутствуют все ожидаемые тикеры.
type Coverage struct {
	Cycles      int
	AvgTicks    float64
	FullPct     float64 // % циклов с полным набором ожидаемых тикеров
	First, Last time.Time
}

func CoverageOf(snaps []CycleSnap, want map[string]bool) Coverage {
	var cov Coverage
	full := 0
	for _, s := range snaps {
		cov.Cycles++
		seen := map[string]bool{}
		for _, t := range s.Ticks {
			seen[t.Ticker] = true
		}
		if len(snaps) == 1 || cov.Cycles == 1 {
			cov.First = s.Ts
		}
		cov.Last = s.Ts
		cov.AvgTicks += float64(len(seen))
		ok := true
		for tk := range want {
			if !seen[tk] {
				ok = false
				break
			}
		}
		if ok {
			full++
		}
	}
	if cov.Cycles > 0 {
		cov.AvgTicks /= float64(cov.Cycles)
		cov.FullPct = 100 * float64(full) / float64(cov.Cycles)
	}
	return cov
}

// ArchiveCopy копирует файл в архив dir, если его содержимое изменилось
// (сравнение по SHA-256 со всеми копиями архива). Возвращает true, если копия
// создана. Имя: ГГГГ-ММ-ДД_ЧЧММСС_<basename>.
func ArchiveCopy(src, dir string) (bool, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return false, err // нет файла — не ошибка вызывающего
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), filepath.Base(src)) {
			continue
		}
		old, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err == nil && fmt.Sprintf("%x", sha256.Sum256(old)) == sum {
			return false, nil // без изменений
		}
	}
	name := time.Now().Format("2006-01-02_150405.000000000") + "_" + filepath.Base(src)
	return true, os.WriteFile(filepath.Join(dir, name), data, 0o644)
}

// ListDays — отсортированный список дней с записанными потоками.
func ListDays(root string) []string {
	var days []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl.gz") {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) == 3 {
			days = append(days, strings.TrimSuffix(parts[2], ".jsonl.gz"))
		}
		return nil
	})
	sort.Strings(days)
	return days
}
