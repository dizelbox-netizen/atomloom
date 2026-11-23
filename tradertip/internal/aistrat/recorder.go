package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tradertip/internal/rawdata"

	"tradertip/internal/strictjson"
)

// DataRecorder — Блок 1. Сбор и запись данных в реальном времени.
//
// В течение торгового дня модуль непрерывно записывает на диск по каждому тикеру
// на каждый 5-минутный бар: OHLCV, 14 индикаторов и выходы всех стратегий.
// Формат файла: один файл на день на тикер, TSV-строки (см. encodeLine/decodeLine).
//
//	ai_strategy_data/raw/ГГГГ/ММ/ДД/ticker.txt
//
// Потокобезопасность: запись и последующий анализ могут идти параллельно, поэтому
// DataRecorder защищён mutex'ом; бар пишется в буфер и сбрасывается в конец дня.
// При сбое записи на диск — одна повторная попытка, затем fallback в память с логированием.
type DataRecorder struct {
	mu                  sync.Mutex
	cfg                 Config
	log                 func(string)
	dir                 string                 // raw/...
	counts              map[string]int         // per-ticker counters; raw text is not retained for statistics
	last                map[string]time.Time   // тикер → время последнего записанного бара (дедупликация)
	pend                map[string][]BarRecord // бары, не записанные на диск из-за сбоя (fallback в память)
	running             bool
	rawWriterRelease    func()
	rawRecoveryLoaded   bool
	rawRecoveryID       string
	rawPendingPersisted bool
	rawRecordingIssue   string
	rawDayWrites        map[string]uint64
	rawWriteSequence    uint64
	rawRecordingEpoch   uint64

	// dayCache — TTL-кэш разобранных дней (одна запись, последний прочитанный день).
	// Сырые данные дня бывают большими (десятки МБ 1-минутных баров), и их повторное
	// чтение+парсинг на КАЖДЫЙ запрос дорого: пачка /api/ai-strategy/forecasts по 15
	// тикерам перечитывало весь день 15 раз и блокировала отрисовку блока «Рынок».
	// Кэшируем последний день на короткий срок; по истечении TTL перечитываем, чтобы
	// видеть свежие бары дописываемой сессии.
	dayCache dayCacheEntry

	// tkDayCache — инкрементальный кэш дневных файлов ПО ТИКЕРУ (быстрый путь
	// getTickerDayData). Поля и вся механика — в daycache.go.
	tkDayCacheMu sync.Mutex
	tkDayCache   map[string]*tkDayCacheEntry

	// sessAnchorMu/sessAnchors — кэш сессионных якорей (закрытий предыдущих сессий)
	// для признаков «день/неделю назад» (sessionAnchors): закрытие сессии не меняется,
	// поэтому на (тикер, день) достаточно одного tail-чтения за всё время процесса.
	sessAnchorMu sync.Mutex
	sessAnchors  map[string][2]float64
}

// dayCacheTTL — срок жизни кэша разобранного дня. Должен быть заметно больше времени
// чтения+парсинга дня (иначе кэш не успевает «работать»), но достаточно коротким, чтобы
// график видел новые дописываемые бары. 20с — разумный компромисс.
const dayCacheTTL = 20 * time.Second

// dayCacheEntry — одна запись кэша дня: ключ (путь дня) и разобранные бары.
type dayCacheEntry struct {
	day  string
	at   time.Time
	data []BarRecord
}

// NewDataRecorder создаёт рекордер. log — колбэк для строк лога (nil — без лога).
func NewDataRecorder(cfg Config, log func(string)) *DataRecorder {
	if log == nil {
		log = func(string) {}
	}
	return &DataRecorder{
		cfg: cfg, log: log,
		counts:      map[string]int{},
		last:        map[string]time.Time{},
		pend:        map[string][]BarRecord{},
		tkDayCache:  map[string]*tkDayCacheEntry{},
		sessAnchors: map[string][2]float64{},
	}
}

// startRecording (start_recording) — инициализация на начало торгового дня.
func (r *DataRecorder) startRecording() error {
	ctx, cancel, _, err := newWorkContext(context.Background(), r.cfg.CatchUpWork)
	if err != nil {
		return err
	}
	defer cancel()
	return r.startRecordingContext(ctx)
}

func (r *DataRecorder) startRecordingContext(ctx context.Context) error {
	if err := catchUpLock(ctx, r.mu.TryLock); err != nil {
		return err
	}
	defer r.mu.Unlock()
	defer r.finishRawWriterLocked()
	if r.running {
		return nil
	}
	if err := r.ensureRawWriterLocked(ctx); err != nil {
		r.rawRecordingIssue = "raw_recovery_unavailable"
		return err
	}
	// Never reset a failed finalization's only in-memory copy. A repaired
	// recorder can resume only after exact pending records were acknowledged.
	if err := r.flushPendingLocked(ctx); err != nil {
		r.rawRecordingIssue = "raw_recovery_pending"
		return err
	}
	dir, err := r.cfg.Dir("raw")
	if err != nil {
		return err
	}
	// Чтобы рестарты/повторные запуски в течение дня не дописывали УЖЕ сохранённые бары
	// всего окна свечей заново (память-дедупликация r.last сбрасывается, файлы дня
	// раздувались дублями ~10×), инициализируем r.last по последнему уже записанному бару
	// на каждый тикер. recordBar пропускает всё не новее этого времени.
	// ВАЖНО: сид собирается в ОТДЕЛЬНУЮ карту и присваивается в r.last только после
	// чтения — раньше строка обнуления r.last стояла ПОСЛЕ чтения и стирала сид, и каждый
	// рестарт в течение дня дописывал всё окно свечей заново (см. raw_compact про ~10×).
	// Сид берём по последним ТРЁМ дням (максимум по тикеру): скользящее окно цикла сбора
	// достигает ~31.5 ч (needBars×интервал + сутки хвоста предыдущей сессии), поэтому при
	// переоткрытии записи на НОВЫЙ день (ReopenDay после CloseDay, долгоживущий процесс)
	// сегодняшний каталог raw ещё пуст — без хвоста предыдущих дней всё окно вчерашней
	// сессии задублилось бы в вчерашних файлах (см. TestRecorderReopenNewDaySeedFromPrevDay).
	last := map[string]time.Time{}
	nowDay := time.Now().In(mskZone)
	for back := 0; back < 3; back++ {
		if err := workCheck(ctx); err != nil {
			return err
		}
		dayDir := filepath.Join(dir, nowDay.AddDate(0, 0, -back).Format("2006/01/02"))
		entries, derr := os.ReadDir(dayDir)
		if os.IsNotExist(derr) {
			continue
		}
		if derr != nil {
			return derr
		}
		for _, e := range entries {
			if err := workCheck(ctx); err != nil {
				return err
			}
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
				continue
			}
			ticker := strings.TrimSuffix(e.Name(), ".txt")
			at, ok, err := recordingWatermarkContext(ctx, filepath.Join(dayDir, e.Name()), ticker, nowDay.AddDate(0, 0, -back))
			if err != nil {
				r.rawRecordingIssue = "raw_tail_unverified"
				return err
			}
			if ok {
				if prev, seen := last[ticker]; !seen || at.After(prev) {
					last[ticker] = at
				}
			}
		}
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	r.dir = dir
	r.counts = map[string]int{}
	r.last = last
	r.pend = map[string][]BarRecord{}
	r.running = true
	r.rawRecordingEpoch++
	r.rawRecordingIssue = ""
	r.log(fmt.Sprintf("[aistrat] запись данных на день началась (dir=%s)", r.dir))
	return nil
}

// recordBar (record_bar) — запись одного бара по одному тикеру. Неблокирует движок
// и пишет бар на диск СРАЗУ (append в файл дня raw/<год>/<месяц>/<день>/<ticker>.txt),
// чтобы данные появлялись в raw в реальном времени и переживали рестарт. При сбое
// записи бар откладывается в память и дописывается в endRecording.
func (r *DataRecorder) recordBar(rec BarRecord) {
	ctx, cancel, _, err := newWorkContext(context.Background(), r.cfg.CatchUpWork)
	if err != nil {
		r.log(fmt.Sprintf("[aistrat] ERROR политика записи raw: %v", err))
		return
	}
	defer cancel()
	if err := r.recordBarContext(ctx, rec); err != nil {
		r.log(fmt.Sprintf("[aistrat] ERROR запись raw: %v", err))
	}
}

func (r *DataRecorder) recordBarContext(ctx context.Context, rec BarRecord) error {
	if err := rec.Validate(); err != nil {
		return err
	}
	// Нормализуем к МСК (см. mskZone), чтобы файл дня писался канонически "+03:00", а не
	// вперемешку смещений (иначе при смене источника/формата один момент накапливался бы
	// на диске в двух записях — предпосылка дублей из-за разнобоя RFC3339-ключей).
	rec.Bar.Time = rec.Bar.Time.In(mskZone)
	if err := catchUpLock(ctx, r.mu.TryLock); err != nil {
		return err
	}
	defer r.mu.Unlock()
	defer r.finishRawWriterLocked()
	if !r.running {
		return fmt.Errorf("raw recording is stopped")
	}
	// Дедупликация: в цикл приходит всё скользящее окно свечей (нужно для индикаторов),
	// а не только новый бар — поэтому пропускаем ЛЮБОЙ бар не новее последнего уже
	// записанного по тикеру, а не только с тем же временем. Иначе каждый опрос
	// дописывал бы всё окно заново и файл дня раздувался до гигабайт (см. raw за сутки).
	if prev, ok := r.last[rec.Ticker]; ok && !rec.Bar.Time.After(prev) {
		if rec.Bar.Time.Equal(prev) && len(r.pend) > 0 {
			return r.flushPendingLocked(ctx)
		}
		return nil
	}
	// The lifetime lease excludes cooperating metadata writers. Already
	// acknowledged rolling-window rows need no filesystem reads. Head identity
	// is rechecked on lease acquisition, pending transitions and finalization.
	if r.rawWriterRelease == nil || !r.rawRecoveryLoaded {
		if err := r.ensureRawWriterLocked(ctx); err != nil {
			r.running = false
			r.rawRecordingIssue = "raw_recovery_unavailable"
			return err
		}
	}
	line := encodeLine(rec)
	limits, err := r.cfg.CatchUpWork.normalized()
	if err != nil || int64(len(line)) > limits.MaxPendingBytes {
		r.rawRecordingIssue = "raw_pending_capacity"
		return fmt.Errorf("raw record exceeds pending capacity")
	}
	if len(r.pend) > 0 {
		_ = r.flushPendingLocked(ctx)
		if err := workCheck(ctx); err != nil {
			return err
		}
	}
	if len(r.pend[rec.Ticker]) > 0 {
		return r.queuePendingRecordLocked(ctx, rec, line)
	}

	// Реальная запись на диск (в файл дня по времени самого бара).
	if err := r.appendLine(r.dayPath(rec.Bar.Time, rec.Ticker), line); err != nil {
		if saveErr := r.queuePendingRecordLocked(ctx, rec, line); saveErr != nil {
			return fmt.Errorf("raw append failed and pending data is not durably acknowledged: %w", saveErr)
		}
		r.rawRecordingIssue = "raw_recovery_pending"
		return fmt.Errorf("raw append failed; pending data checkpointed: %w", err)
	}
	r.counts[rec.Ticker]++
	r.noteRawDayWriteLocked(rec.Bar.Time)
	r.last[rec.Ticker] = rec.Bar.Time
	r.rawRecordingIssue = ""
	return nil
}

func (r *DataRecorder) queuePendingRecordLocked(ctx context.Context, rec BarRecord, line string) error {
	owned, err := trainingRaw(rec.Ticker, strings.TrimSuffix(line, "\n"), rec.Bar.Time)
	if err != nil || encodeLine(owned) != line {
		return fmt.Errorf("raw observation cannot be preserved exactly")
	}
	proposed := copyPending(r.pend)
	proposed[rec.Ticker] = append(proposed[rec.Ticker], owned)
	if _, err := pendingWire(ctx, r.cfg, proposed); err != nil {
		r.rawRecordingIssue = "raw_pending_capacity"
		return err
	}
	r.pend, r.rawPendingPersisted = proposed, false
	r.last[rec.Ticker] = rec.Bar.Time
	r.counts[rec.Ticker]++
	if err := r.persistRawPendingLocked(ctx, proposed); err != nil {
		r.rawRecordingIssue = "raw_pending_save_failed"
		return err
	}
	r.rawRecordingIssue = "raw_recovery_pending"
	return nil
}

// endRecording (end_recording) — финализация дня: дописываем бары, отложенные в память
// из-за сбоев при реально-временной записи, и сбрасываем состояние. Основные данные
// уже на диске (recordBar пишет сразу), поэтому полной перезаписи не делаем — иначе
// задвоили бы бары.
func (r *DataRecorder) endRecording() error {
	ctx, cancel, _, err := newWorkContext(context.Background(), r.cfg.CatchUpWork)
	if err != nil {
		return err
	}
	defer cancel()
	return r.endRecordingContext(ctx)
}

func (r *DataRecorder) endRecordingContext(ctx context.Context) error {
	if err := catchUpLock(ctx, r.mu.TryLock); err != nil {
		return err
	}
	defer r.mu.Unlock()
	defer r.finishRawWriterLocked()
	r.running = false
	if err := r.ensureRawWriterLocked(ctx); err != nil {
		r.rawRecordingIssue = "raw_recovery_unavailable"
		return err
	}
	if err := r.flushPendingLocked(ctx); err != nil {
		r.rawRecordingIssue = "raw_recovery_pending"
		r.log(fmt.Sprintf("[aistrat] ERROR запись дня не завершена; очередь требует восстановления: %v", err))
		return err
	}
	// Счётчики дня по буферу.
	tickers, bars := 0, 0
	for _, count := range r.counts {
		tickers++
		bars += count
	}
	r.running = false
	r.last = map[string]time.Time{}
	r.pend = map[string][]BarRecord{}
	r.rawRecordingIssue = ""
	r.log(fmt.Sprintf("[aistrat] запись дня завершена: %d тикеров, %d баров", tickers, bars))
	return nil
}

// A write can fail after some or all bytes reached the file. Never blindly
// repeat it: pending recovery compares the recorded row before another append.
func (r *DataRecorder) appendLine(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return appendFile(path, line)
}

// appendFile — низкоуровневое дописывание в файл в режиме O_APPEND.
func appendFile(path, line string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	n, err := f.WriteString(line)
	if err == nil && n != len(line) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return syncRawParent(path)
}

// availableDaysTicker возвращает список дат (YYYY-MM-DD), по которым в raw есть
// сырые данные по тикеру (идём по raw/<год>/<месяц>/<день>/<ticker>.txt).
// Для конкретного тикера проверяет его файл без обхода всех записей дня.
func (r *DataRecorder) availableDaysTicker(ticker string) []string {
	if ticker != "" && !rawdata.ValidTicker(ticker) {
		return nil
	}
	r.mu.Lock()
	root := r.dir
	r.mu.Unlock()
	if root == "" {
		// Рекордер ещё не стартовал (например, офлайн/backfill) — берём каталог из конфига.
		if dir, err := r.cfg.Dir("raw"); err == nil {
			root = dir
		}
	}
	if root == "" {
		return nil
	}
	var days []string
	_ = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if ticker != "" && de.IsDir() && len(parts) == 3 {
			day := strings.Join(parts, "-")
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return fs.SkipDir
			}
			if info, err := os.Lstat(filepath.Join(p, ticker+".txt")); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				days = append(days, day)
			}
			return fs.SkipDir
		}
		if ticker == "" && len(parts) == 4 && !de.IsDir() && strings.HasSuffix(de.Name(), ".txt") {
			days = append(days, strings.Join(parts[:3], "-"))
		}
		return nil
	})
	sort.Strings(days)
	return days
}

// dayPath строит путь raw/ГГГГ/ММ/ДД/ticker.txt.
func (r *DataRecorder) dayPath(day time.Time, ticker string) string {
	// Recovery runs before the recorder becomes active. Never derive this from
	// r.dir, which is not initialized on a fresh process yet.
	return filepath.Join(r.cfg.BaseDir(), "raw", day.In(mskZone).Format("2006/01/02"), ticker+".txt")
}

// getDayData (get_day_data) — загрузка данных за указанный день по всем тикерам.
func (r *DataRecorder) getDayData(day time.Time) ([]BarRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Корень сырых данных: r.dir ставится в startRecording() (живой сессии), но для
	// офлайн-чтения (переразметка raw, ей может не предшествовать Open) надёжно
	// резолвим каталог из конфига (как availableDaysTicker).
	root := r.dir
	if root == "" {
		if dir, derr := r.cfg.Dir("raw"); derr == nil {
			root = dir
		}
	}
	dir := filepath.Join(root,
		fmt.Sprintf("%04d", day.Year()),
		fmt.Sprintf("%02d", int(day.Month())),
		fmt.Sprintf("%02d", day.Day()))
	// TTL-кэш: тот же день и срок не вышел → отдаём копию без повторного чтения диска.
	// Копию, потому что вызывающие (DayBars через data[:0]) могут переиспользовать
	// буфер возвращённого среза и порушить бы кэш.
	if r.dayCache.day == dir && time.Since(r.dayCache.at) < dayCacheTTL {
		return append([]BarRecord(nil), r.dayCache.data...), nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []BarRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if rerr != nil {
			return nil, rerr
		}
		ticker := strings.TrimSuffix(e.Name(), ".txt")
		// Защита от дубликатов на диске (например, файл дня раздулся из-за прежних
		// перезаписей окна или перезапусков) — оставляем по одному бару на время.
		// Важно: ключ — по МОМЕНТУ времени в UTC, а не по форматированной строке. Сырые
		// бары дня смешивают смещения (один и тот же бар записан как "…T04:01Z" и
		// "…T07:01+03:00"); time.Parse сохраняет смещение из строки, поэтому RFC3339-ключ
		// различал бы один и тот же бар и не схлопывал дубли (линия на графике «двоилась»).
		seen := map[string]bool{}
		_ = seen
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if _, err := rawdata.SourceInterval(strings.Split(line, "\t")); err != nil {
				return nil, fmt.Errorf("raw volume units unverified for %s: %w", e.Name(), err)
			}
			rec, ok := decodeLine(ticker, line)
			if ok {
				key := ticker + "\x00" + rec.Bar.Time.UTC().Format(time.RFC3339Nano)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, rec)
			} else {
				return nil, fmt.Errorf("invalid raw observation in %s", e.Name())
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ticker != out[j].Ticker {
			return out[i].Ticker < out[j].Ticker
		}
		return out[i].Bar.Time.Before(out[j].Bar.Time)
	})
	// Кладём копию в кэш, а вызывающему отдаём оригинал (он его может переиспользовать
	// через [:0] — кэш от этого не пострадает).
	r.dayCache = dayCacheEntry{day: dir, at: time.Now(), data: append([]BarRecord(nil), out...)}
	return out, nil
}

// dayFileLastTimeTail — сколько байт с конца файла читаем в поисках последней полной
// строки (строка бара ~800 байт: 64 КБ — с многократным запасом).
const dayFileLastTimeTail = 64 * 1024

// dayFileLastTime возвращает время последнего ба́ра в файле дня (нормализованное к МСК,
// как barTimeKey), ok=false, если файла нет/пуст. Используется startRecording, чтобы
// проставить r.last и не дописывать уже сохранённые бары после рестарта.
// Читаем только ХВОСТ файла: файл append-only, последний бар — последняя полная строка
// (раньше сканировали файл целиком: на старте это 112 файлов × до 8 МБ — сотни МБ чтений).
func dayFileLastTime(path string) (time.Time, bool) {
	at, ok, _ := dayFileLastTimeContext(context.Background(), path)
	return at, ok
}

func dayFileLastTimeContext(ctx context.Context, path string) (time.Time, bool, error) {
	data, ok, err := readDayFileCompleteTailContext(ctx, path)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	for len(data) > 0 {
		i := bytes.LastIndexByte(data, '\n')
		ln := string(data[i+1:])
		if i < 0 {
			data = nil // The first row is complete too when the file starts here.
		} else {
			data = data[:i]
		}
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if t, ok := barTimeKey(ln); ok {
			return t, true, nil
		}
	}
	return time.Time{}, false, nil
}

// Reads at most 64 KiB, excludes unfinished final bytes and the unknown prefix
// of a tail that starts within a row. Returned bytes have no final newline.
func readDayFileCompleteTail(path string) ([]byte, bool) {
	data, ok, _ := readDayFileCompleteTailContext(context.Background(), path)
	return data, ok
}

func readDayFileCompleteTailContext(ctx context.Context, path string) ([]byte, bool, error) {
	return readDayFileTailContext(ctx, path, false)
}

func recordingWatermarkContext(ctx context.Context, path, ticker string, day time.Time) (time.Time, bool, error) {
	data, ok, err := readDayFileTailContext(ctx, path, true)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return time.Time{}, false, nil
	}
	line := string(data[bytes.LastIndexByte(data, '\n')+1:])
	row, err := trainingRaw(ticker, line, day)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("raw watermark row invalid; explicit recovery required: %w", err)
	}
	return row.Bar.Time, true, nil
}

func readDayFileTailContext(ctx context.Context, path string, strict bool) ([]byte, bool, error) {
	if err := workCheck(ctx); err != nil {
		return nil, false, err
	}
	initial, err := os.Lstat(path)
	if os.IsNotExist(err) && !strict {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !initial.Mode().IsRegular() {
		return nil, false, fmt.Errorf("raw tail source must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer f.Close()
	if err := workSpend(ctx, path, 0, 0); err != nil {
		return nil, false, err
	}
	st, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(initial, st) {
		return nil, false, fmt.Errorf("raw tail source changed while opening")
	}
	if st.Size() <= 0 {
		return nil, false, nil
	}
	off := int64(0)
	if st.Size() > dayFileLastTimeTail {
		off = st.Size() - dayFileLastTimeTail
	}
	if err := workSpend(ctx, path, st.Size()-off, 0); err != nil {
		return nil, false, err
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil {
		return nil, false, err
	}
	if err := workCheck(ctx); err != nil {
		return nil, false, err
	}
	finished, statErr := f.Stat()
	named, pathErr := os.Lstat(path)
	if statErr != nil || pathErr != nil || !os.SameFile(st, named) || finished.Size() != st.Size() || !finished.ModTime().Equal(st.ModTime()) {
		return nil, false, fmt.Errorf("raw tail changed during read")
	}
	if strict && buf[len(buf)-1] != '\n' {
		return nil, false, fmt.Errorf("incomplete raw append; explicit recovery required")
	}
	data := buf
	if off > 0 {
		// Without the preceding byte, the first row's completeness is unknown.
		// Do not turn a syntactically plausible fragment into an observation.
		first := bytes.IndexByte(data, '\n')
		if first < 0 {
			if strict {
				return nil, false, fmt.Errorf("raw watermark outside tail boundary")
			}
			return nil, false, nil
		}
		data = data[first+1:]
	}
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[:i]
	} else {
		if strict {
			return nil, false, fmt.Errorf("raw watermark outside tail boundary")
		}
		return nil, false, nil
	}
	return data, true, nil
}

// dayFileLastClose возвращает close последней полной строки файла дня (ok=false, если
// файла нет/пуст/бит). Читает только хвост (64 КБ) — закрывающий бар append-only файла.
func dayFileLastClose(path string) (float64, bool) {
	data, ok := readDayFileCompleteTail(path)
	if !ok {
		return 0, false
	}
	data = bytes.TrimSpace(data)
	ln := string(data[bytes.LastIndexByte(data, '\n')+1:])
	if _, ok := barTimeKey(ln); !ok {
		return 0, false
	}
	parts := strings.Split(ln, "\t")
	if len(parts) < 5 {
		return 0, false
	}
	c, err := strconv.ParseFloat(strings.TrimSpace(parts[4]), 64)
	if err != nil || c <= 0 || math.IsNaN(c) || math.IsInf(c, 0) {
		return 0, false
	}
	return c, true
}

// sessAnchorScanBack — сколько календарных дней назад максимально ищем 5-ю сессию
// (праздники/выходные: 5 торговых сессий могут занять до ~10 календарных дней).
const sessAnchorScanBack = 20

// sessionAnchors — сессионные якоря признаков «день/неделю назад»: prevClose —
// закрытие последней сессии ПЕРЕД day, weekClose — закрытие 5-й сессии назад
// (торговых, по наличию сырого файла). Закрытие сессии не меняется — результат
// кэшируется по (тикер, день) на всё время процесса. Нет архива — нули.
func (r *DataRecorder) sessionAnchors(ticker string, day time.Time) (prevClose, weekClose float64) {
	day = day.In(mskZone)
	key := ticker + "|" + day.Format("2006-01-02")
	r.sessAnchorMu.Lock()
	if a, ok := r.sessAnchors[key]; ok {
		r.sessAnchorMu.Unlock()
		return a[0], a[1]
	}
	r.sessAnchorMu.Unlock()

	var found []float64 // закрытия предыдущих торговых сессий, по убыванию свежести
	for i := 1; i <= sessAnchorScanBack && len(found) < 5; i++ {
		d := day.In(mskZone).AddDate(0, 0, -i)
		// Путь строится от корня хранилища (cfg.BaseDir()/raw), а не от r.dir: якоря
		// нужны и ДО startRecording (стартовая сверка/переобучение из архива).
		p := filepath.Join(r.cfg.BaseDir(), "raw", d.Format("2006"), d.Format("01"), d.Format("02"), ticker+".txt")
		if c, ok := dayFileLastClose(p); ok {
			found = append(found, c)
		}
	}
	if len(found) > 0 {
		prevClose = found[0]
	}
	if len(found) >= 5 {
		weekClose = found[4]
	}
	r.sessAnchorMu.Lock()
	if len(r.sessAnchors) > 8192 {
		r.sessAnchors = map[string][2]float64{}
	}
	r.sessAnchors[key] = [2]float64{prevClose, weekClose}
	r.sessAnchorMu.Unlock()
	return prevClose, weekClose
}

// ---- Сериализация строки бара (TSV) ----

// encodeLine preserves the first six OHLCV columns in every format. Raw-only
// observations carry @raw metadata; dense features retain the @obs format.
func encodeLine(rec BarRecord) string {
	if rec.Observation.Schema == RawOHLCVSchema {
		return encodeRawObservation(rec)
	}
	precise := rec.Observation.Schema == DenseFeatureSchema
	floatText := func(v float64, places int) string {
		if precise {
			return strconv.FormatFloat(v, 'g', -1, 64)
		}
		return strconv.FormatFloat(v, 'f', places, 64)
	}
	parts := []string{rec.Bar.Time.Format(time.RFC3339Nano), floatText(rec.Bar.Open, 6), floatText(rec.Bar.High, 6), floatText(rec.Bar.Low, 6), floatText(rec.Bar.Close, 6), floatText(rec.Bar.Volume, 6)}
	var indicators, strategies []string
	for _, v := range rec.Ind {
		indicators = append(indicators, floatText(v, 4))
	}
	for _, v := range rec.Strats {
		strategies = append(strategies, v.Name+":"+v.Signal+":"+floatText(v.Score, 4)+":"+strconv.FormatBool(v.Fired))
	}
	parts = append(parts, strings.Join(indicators, ","), strings.Join(strategies, "|"), strconv.Itoa(rec.KnifeLows), floatText(rec.RangePos, 4), floatText(rec.MinDistPct, 4), floatText(rec.MaxDistPct, 4), strconv.Itoa(rec.BarsFromMin))
	for _, v := range rec.CtxRets {
		parts = append(parts, floatText(v, 4))
	}
	for _, v := range []float64{rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay} {
		parts = append(parts, floatText(v, 4))
	}
	if precise {
		raw, err := json.Marshal(rec.Observation)
		if err != nil {
			return "invalid_observation\n"
		}
		parts = append(parts, "@obs:"+string(raw))
	}
	return strings.Join(parts, "\t") + "\n"
}

// decodeLine разбирает TSV-строку в BarRecord (полная форма — со стратегиями).
func decodeLine(ticker, line string) (BarRecord, bool) {
	return decodeLineCore(ticker, line, true)
}

// decodeLineSlim — быстрый вариант БЕЗ разбора колонки стратегий (rec.Strats == nil):
// чтение баров дня (getTickerDayData/DayBars) нужно прогнозу/реверсу/графику только
// ради OHLCV+индикаторов, а колонка стратегий — самая объёмная часть строки (~половина
// байт): её разбор даёт основную долю CPU и памяти разбора. Обучение модели стратегии
// не из DayBars, а из labeled/датасета — урезание безопасно.
func decodeLineSlim(ticker, line string) (BarRecord, bool) {
	return decodeLineCore(ticker, line, false)
}

// decodeLineCore — общий разбор TSV-строки (withStrats — разбирать колонку стратегий).
func decodeLineCore(ticker, line string, withStrats bool) (BarRecord, bool) {
	parts := strings.Split(line, "\t")
	if len(parts) < 7 {
		return BarRecord{}, false
	}
	t, err := time.Parse(time.RFC3339, parts[0])
	if err != nil {
		return BarRecord{}, false
	}
	var rec BarRecord
	rec.Ticker = ticker
	// Нормализуем время к МСК (см. mskZone): строки дня на диске смешивают смещения
	// ("…Z" и "…+03:00" — один и тот же момент), а весь пакет считает «минуты сессии»
	// и сериализует по МСК. Если этого не делать, t.Hour()*60+… давал бы временем UTC-
	// бара UTC-час (сдвиг на 3ч), а из-за разнобоя смещений ломались расчёт прогноза
	// и отрисовка графика (линия «двоилась»/«оборачивалась»).
	rec.Bar.Time = t.In(mskZone)
	if strings.HasPrefix(strings.TrimSpace(parts[6]), "@") {
		return decodeRawObservation(rec, parts)
	}
	rec.Bar.Open = atof(parts[1])
	rec.Bar.High = atof(parts[2])
	rec.Bar.Low = atof(parts[3])
	rec.Bar.Close = atof(parts[4])
	rec.Bar.Volume = atof(parts[5])
	rec.Ind = parseNumbers(parts[6])
	rec.IndN = indicatorOrder()
	if withStrats && len(parts) > 7 {
		for _, seg := range strings.Split(parts[7], "|") {
			seg = strings.TrimSpace(seg)
			if seg == "" {
				continue
			}
			sub := strings.Split(seg, ":")
			if len(sub) < 4 {
				continue
			}
			rec.Strats = append(rec.Strats, StrategyOut{
				Name: sub[0], Signal: sub[1], Score: atof(sub[2]),
				Fired: sub[3] == "true",
			})
		}
	}
	// Колонка числа минимумов («падающего ножа»): старые файлы без неё → 0 (мягкая совместимость).
	if len(parts) > 8 {
		rec.KnifeLows = int(atof(parts[8]))
	}
	// Колонки «где сейчас цена» (RangePos/MinDistPct/MaxDistPct/BarsFromMin): старые
	// файлы без них → −1 («нет данных» — гейт минимума и деревья их не путают с «цена
	// у дна», которое честное 0).
	if len(parts) > 11 {
		rec.RangePos = atof(parts[9])
		rec.MinDistPct = atof(parts[10])
		rec.MaxDistPct = atof(parts[11])
		if len(parts) > 12 {
			rec.BarsFromMin = int(atof(parts[12]))
		}
	} else {
		rec.RangePos, rec.MinDistPct, rec.MaxDistPct = -1, -1, -1
	}
	// Колонки «вектор развития» (6×CtxRets + GapPct/RetDayPct/RetWeekPct/PosDay):
	// старые файлы без них → −1 («нет данных», деревья изолируют ветку неизвестности).
	if len(parts) > 22 {
		for i := 0; i < 6; i++ {
			rec.CtxRets[i] = atof(parts[13+i])
		}
		rec.GapPct = atof(parts[19])
		rec.RetDayPct = atof(parts[20])
		rec.RetWeekPct = atof(parts[21])
		rec.PosDay = atof(parts[22])
	} else {
		for i := range rec.CtxRets {
			rec.CtxRets[i] = -1
		}
		rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay = -1, -1, -1, -1
	}
	if len(parts) > 23 {
		if len(parts) != 24 || !strings.HasPrefix(parts[23], "@obs:") {
			return BarRecord{}, false
		}
		raw := []byte(strings.TrimSpace(strings.TrimPrefix(parts[23], "@obs:")))
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if strictjson.Check(raw) != nil || decoder.Decode(&rec.Observation) != nil {
			return BarRecord{}, false
		}
		rec.Bar.DurationMinutes = rec.Observation.IntervalMinutes
		if _, err := BuildFeaturesChecked(Config{}, rec); err != nil {
			return BarRecord{}, false
		}
	}
	if rec.Bar.Close <= 0 || len(rec.Ind) == 0 {
		return BarRecord{}, false
	}
	return rec, true
}

func atof(s string) float64 {
	// strconv.ParseFloat вместо fmt.Sscanf: разбор строки числа на 1-2 порядка быстрее,
	// а decodeLine/atof вызывается на каждую колонку каждой строки raw-файла (прогнозный
	// контур разбирает файлы дня десятки раз в минуту по 112 бумагам). Семантика прежняя:
	// неразбираемое/пустое — 0 без ошибки.
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func parseNumbers(s string) []float64 {
	segs := strings.Split(s, ",")
	out := make([]float64, 0, len(segs))
	for _, g := range segs {
		out = append(out, atof(g))
	}
	return out
}

// bufferedLines — служебный метод для тестов: возвращает число баров в буфере тикера.
func (r *DataRecorder) bufferedLines(ticker string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counts[ticker]
}
