package aistrat

// Файл daycache.go — инкрементальный кэш чтения дневных raw-файлов ПО ТИКЕРУ
// (быстрый путь getTickerDayData/DayBars).
//
// Зачем: прогнозный контур (планы «ИИ-прогноз» с TTL 15с на ~112 бумаг, буфер заявок,
// страницы ИИ-прогноза) запрашивал бары дня десятки раз в минуту, и каждый запрос
// перечитывал файл дня с диска (до нескольких МБ) — сотни гигабайт дисковых чтений
// в сутки. Файл дня append-only (пишет recordBar), поэтому кэш валидируется дешёвым
// stat (размер/mtime) и при росте ДОЧИТЫВАЕТ только приписанный хвост (десятки байт
// на новую минуту); полный разбор файла — один раз. Записи кэша держат «худые» бары
// (без колонки стратегий — на этом пути она никому не нужна, см. decodeLineSlim).
//
// Потокобезопасность: разбор файла и чтение — вне r.mu (долгий разбор под r.mu вешал
// торговый цикл — стеки-цикла-20261001); карта кэша защищена tkDayCacheMu. Вызову
// отдаётся КОПИЯ (вызывающие переиспользуют буфер среза через bars[:0]).

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"tradertip/internal/rawdata"
)

// tkDayCacheTTL — срок жизни записи кэша дневного файла тикера. Свежесть данных при
// этом не ограничена TTL: каждый вызов делает stat и подхватывает приписанные бары
// сразу; TTL лишь защищает от горячего перечитывания в цикле.
const tkDayCacheTTL = 20 * time.Second

// tkDayCacheMax — предел числа записей кэша (тикер×день; страницы могут запрашивать
// исторические дни). При переполнении вытесняются просроченные, затем самые старые.
const tkDayCacheMax = 512

// tkDayCacheEntry — запись кэша дневного файла тикера: снимок файла (размер/mtime),
// смещение конца последней разобранной ПОЛНОЙ строки и разобранные бары (без Strats).
type tkDayCacheEntry struct {
	size     int64     // размер файла на момент последней синхронизации
	modTime  time.Time // mtime на момент последней синхронизации
	parsedTo int64     // смещение конца последней разобранной ПОЛНОЙ строки
	at       time.Time // момент последней синхронизации
	data     []BarRecord
}

// getTickerDayData — быстрый путь чтения бара дня по ОДНОМУ тикеру. В отличие от
// getDayData (который разбирает ВСЕ файлы дня — 112 тикеров, десятки МБ 1-минутных баров,
// и потому холодное чтение даты занимает ~2 с), читаем и разбираем только файл нужного
// тикера: холодное чтение падает до ~20 мс. Используется DayBars для известного тикера
// (страница ИИ-прогноз и блок «Рынок» ходят по одному тикеру). Дубликаты на диске
// схлопываются по моменту времени, как в getDayData; бары возвращаются БЕЗ Strats.
func (r *DataRecorder) getTickerDayData(day time.Time, ticker string) []BarRecord {
	// Под мьютексом только снапшот корня raw: чтение файла и разбор строк — ВНЕ блокировки.
	// Файл append-only (пишет recordBar), параллельное чтение безопасно: частично дописанная
	// строка просто не распарсится. Раньше разбор раздутого файла дня (до 8+ МБ) шёл ПОД
	// r.mu — один такой разбор ставил в очередь ~150 горутин (прогноз-буфер движка, страницы
	// ИИ, recordBar) и вешал торговый цикл дольше порога watchdog'а (стеки-цикла-20261001).
	r.mu.Lock()
	root := r.dir
	if root == "" {
		if dir, derr := r.cfg.Dir("raw"); derr == nil {
			root = dir
		}
	}
	r.mu.Unlock()
	if root == "" {
		return nil
	}
	path := filepath.Join(root,
		fmt.Sprintf("%04d", day.Year()),
		fmt.Sprintf("%02d", int(day.Month())),
		fmt.Sprintf("%02d", day.Day()),
		ticker+".txt")
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}

	// Свежий кэш и файл не менялся (размер совпадает с разобранным) — копия из памяти.
	r.tkDayCacheMu.Lock()
	e := r.tkDayCache[path]
	if e != nil && e.size == st.Size() && e.modTime.Equal(st.ModTime()) && time.Since(e.at) < tkDayCacheTTL {
		out := append([]BarRecord(nil), e.data...)
		r.tkDayCacheMu.Unlock()
		return out
	}
	r.tkDayCacheMu.Unlock()

	// Файл не вырос с прошлого разбора (новых полных строк нет) — просто продлеваем
	// запись кэша: stat на каждый вызов уже сделан, перечитывать файл не нужно.
	if e != nil && st.Size() == e.parsedTo && e.modTime.Equal(st.ModTime()) {
		r.tkDayCacheMu.Lock()
		e.size, e.modTime, e.at = st.Size(), st.ModTime(), time.Now()
		out := append([]BarRecord(nil), e.data...)
		r.tkDayCacheMu.Unlock()
		return out
	}

	// Файл вырос (append-only): дочитываем только приписанный хвост. Для страховки
	// работаем на КОПИИ (параллельный вызов мог одновременно обновить запись кэша).
	if e != nil && st.Size() > e.parsedTo {
		if tail, terr := readAt(path, e.parsedTo, st.Size()); terr == nil {
			complete, parsedTo := completeTail(tail)
			recs := make([]BarRecord, len(e.data), len(e.data)+16)
			copy(recs, e.data)
			for _, line := range strings.Split(string(complete), "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				if _, err := rawdata.SourceInterval(strings.Split(line, "\t")); err != nil {
					r.tkDayCacheMu.Lock()
					delete(r.tkDayCache, path)
					r.tkDayCacheMu.Unlock()
					return nil
				}
				if rec, ok := decodeLineSlim(ticker, line); ok {
					recs = append(recs, rec)
				} else {
					r.tkDayCacheMu.Lock()
					delete(r.tkDayCache, path)
					r.tkDayCacheMu.Unlock()
					return nil
				}
			}
			r.tkDayCacheMu.Lock()
			if parsedTo > 0 && len(recs) > 0 {
				// Приписанные бары идут по времени (append + дедуп рекордера), но
				// исторические файлы могли быть не отсортированы — сортируем слитый ряд.
				sort.Slice(recs, func(i, j int) bool { return recs[i].Bar.Time.Before(recs[j].Bar.Time) })
				e.data, e.parsedTo = recs, e.parsedTo+parsedTo
			}
			e.size, e.modTime, e.at = st.Size(), st.ModTime(), time.Now()
			out := append([]BarRecord(nil), e.data...)
			r.tkDayCacheMu.Unlock()
			return out
		}
		// Чтение хвоста не удалось — полный разбор ниже.
	}

	// Полный разбор файла (первое чтение, файл переписан/усох, сбой дочитывания).
	b, rerr := os.ReadFile(path)
	if rerr != nil {
		return nil
	}
	complete, parsedTo := completeTail(b)
	if complete == nil {
		// Файл без единого '\n': единственная строка — парсим как есть (исторические
		// писатели всегда завершали строку '\n'; это страховка).
		complete, parsedTo = b, int64(len(b))
	}
	seen := map[string]bool{}
	var recs []BarRecord
	for _, line := range strings.Split(string(complete), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if _, err := rawdata.SourceInterval(strings.Split(line, "\t")); err != nil {
			r.tkDayCacheMu.Lock()
			delete(r.tkDayCache, path)
			r.tkDayCacheMu.Unlock()
			return nil
		}
		rec, ok := decodeLineSlim(ticker, line)
		if !ok {
			r.tkDayCacheMu.Lock()
			delete(r.tkDayCache, path)
			r.tkDayCacheMu.Unlock()
			return nil
		}
		key := ticker + "\x00" + rec.Bar.Time.UTC().Format(time.RFC3339Nano)
		if seen[key] {
			continue
		}
		seen[key] = true
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Bar.Time.Before(recs[j].Bar.Time) })
	r.tkDayCacheMu.Lock()
	r.tkDayCache[path] = &tkDayCacheEntry{size: st.Size(), modTime: st.ModTime(),
		parsedTo: parsedTo, at: time.Now(), data: recs}
	r.evictTickerDayCacheLocked()
	r.tkDayCacheMu.Unlock()
	out := append([]BarRecord(nil), recs...)
	return out
}

// readAt читает [off, size) файла (дочитывание приписанного хвоста append-only файла).
func readAt(path string, off, size int64) ([]byte, error) {
	if size <= off {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, size-off)
	if _, err := f.ReadAt(buf, off); err != nil {
		return nil, err
	}
	return buf, nil
}

// completeTail обрезает хвост до последней ПОЛНОЙ строки (по завершающему '\n') и
// возвращает его смещение от начала фрагмента: недописанная строка будет разобрана
// при следующем дочитывании, когда append её завершит.
func completeTail(b []byte) ([]byte, int64) {
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[:i+1], int64(i + 1)
	}
	return nil, 0
}

// evictTickerDayCacheLocked — вытеснение при переполнении кэша: сначала просроченные
// записи, затем самые старые. Вызывается под tkDayCacheMu.
func (r *DataRecorder) evictTickerDayCacheLocked() {
	if len(r.tkDayCache) <= tkDayCacheMax {
		return
	}
	for p, e := range r.tkDayCache {
		if time.Since(e.at) > tkDayCacheTTL {
			delete(r.tkDayCache, p)
		}
	}
	for len(r.tkDayCache) > tkDayCacheMax {
		var oldPath string
		var oldAt time.Time
		for p, e := range r.tkDayCache {
			if oldAt.IsZero() || e.at.Before(oldAt) {
				oldPath, oldAt = p, e.at
			}
		}
		delete(r.tkDayCache, oldPath)
	}
}
