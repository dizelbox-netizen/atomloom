package aistrat

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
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
	mu      sync.Mutex
	cfg     Config
	log     func(string)
	dir     string                      // raw/...
	buf     map[string]*strings.Builder // тикер → буфер текущего дня (для подсчёта/целостности)
	last    map[string]time.Time        // тикер → время последнего записанного бара (дедупликация)
	pend    map[string][]BarRecord      // бары, не записанные на диск из-за сбоя (fallback в память)
	running bool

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
		buf:         map[string]*strings.Builder{},
		last:        map[string]time.Time{},
		pend:        map[string][]BarRecord{},
		tkDayCache:  map[string]*tkDayCacheEntry{},
		sessAnchors: map[string][2]float64{},
	}
}

// startRecording (start_recording) — инициализация на начало торгового дня.
func (r *DataRecorder) startRecording() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return nil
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
		dayDir := filepath.Join(dir, nowDay.AddDate(0, 0, -back).Format("2006/01/02"))
		entries, derr := os.ReadDir(dayDir)
		if derr != nil {
			continue // дня ещё нет (сегодня) / не существует (прошлые) — не ошибка
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
				continue
			}
			if t, ok := dayFileLastTime(filepath.Join(dayDir, e.Name())); ok {
				ticker := strings.TrimSuffix(e.Name(), ".txt")
				if prev, seen := last[ticker]; !seen || t.After(prev) {
					last[ticker] = t
				}
			}
		}
	}
	r.dir = dir
	r.buf = map[string]*strings.Builder{}
	r.last = last
	r.pend = map[string][]BarRecord{}
	r.running = true
	r.log(fmt.Sprintf("[aistrat] запись данных на день началась (dir=%s)", r.dir))
	return nil
}

// recordBar (record_bar) — запись одного бара по одному тикеру. Неблокирует движок
// и пишет бар на диск СРАЗУ (append в файл дня raw/<год>/<месяц>/<день>/<ticker>.txt),
// чтобы данные появлялись в raw в реальном времени и переживали рестарт. При сбое
// записи бар откладывается в память и дописывается в endRecording.
func (r *DataRecorder) recordBar(rec BarRecord) {
	if err := rec.Validate(); err != nil {
		r.log(fmt.Sprintf("[aistrat] WARN пропуск бара %s: %v", rec.Ticker, err))
		return
	}
	// Нормализуем к МСК (см. mskZone), чтобы файл дня писался канонически "+03:00", а не
	// вперемешку смещений (иначе при смене источника/формата один момент накапливался бы
	// на диске в двух записях — предпосылка дублей из-за разнобоя RFC3339-ключей).
	rec.Bar.Time = rec.Bar.Time.In(mskZone)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running {
		return
	}
	// Дедупликация: в цикл приходит всё скользящее окно свечей (нужно для индикаторов),
	// а не только новый бар — поэтому пропускаем ЛЮБОЙ бар не новее последнего уже
	// записанного по тикеру, а не только с тем же временем. Иначе каждый опрос
	// дописывал бы всё окно заново и файл дня раздувался до гигабайт (см. raw за сутки).
	if prev, ok := r.last[rec.Ticker]; ok && !rec.Bar.Time.After(prev) {
		return
	}
	line := encodeLine(rec)
	b, ok := r.buf[rec.Ticker]
	if !ok {
		b = &strings.Builder{}
		r.buf[rec.Ticker] = b
	}
	b.WriteString(line)
	r.last[rec.Ticker] = rec.Bar.Time

	// Реальная запись на диск (в файл дня по времени самого бара).
	if err := r.appendLine(r.dayPath(rec.Bar.Time, rec.Ticker), line); err != nil {
		r.log(fmt.Sprintf("[aistrat] WARN запись %s: %v — отложим в память", rec.Ticker, err))
		r.pend[rec.Ticker] = append(r.pend[rec.Ticker], rec)
	}
}

// endRecording (end_recording) — финализация дня: дописываем бары, отложенные в память
// из-за сбоев при реально-временной записи, и сбрасываем состояние. Основные данные
// уже на диске (recordBar пишет сразу), поэтому полной перезаписи не делаем — иначе
// задвоили бы бары.
func (r *DataRecorder) endRecording() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running {
		return
	}
	// Дописываем отложенные бары (не удалось записать в реальном времени).
	// Путь файла — по времени САМОГО бара (как в recordBar), а не по текущему моменту:
	// при пересечении полуночи/длительном сбое бар не должен уехать в файл соседнего дня.
	for t, recs := range r.pend {
		byDay := map[string]*strings.Builder{}
		for _, rc := range recs {
			p := r.dayPath(rc.Bar.Time, t)
			b, ok := byDay[p]
			if !ok {
				b = &strings.Builder{}
				byDay[p] = b
			}
			b.WriteString(encodeLine(rc))
		}
		for p, sb := range byDay {
			if err := r.appendLine(p, sb.String()); err != nil {
				r.log(fmt.Sprintf("[aistrat] ERROR финальная запись %s (%d баров): %v", t, len(recs), err))
			} else {
				r.log(fmt.Sprintf("[aistrat] записаны отложенные бары %s (%d)", t, len(recs)))
			}
		}
	}
	// Счётчики дня по буферу.
	tickers, bars := 0, 0
	for _, b := range r.buf {
		tickers++
		bars += strings.Count(strings.TrimRight(b.String(), "\n"), "\n") + 1
		if b.String() == "" {
			bars--
		}
	}
	r.running = false
	r.last = map[string]time.Time{}
	r.pend = map[string][]BarRecord{}
	r.log(fmt.Sprintf("[aistrat] запись дня завершена: %d тикеров, %d баров", tickers, bars))
}

// appendLine — дописывает строку в конец файла (создаёт при отсутствии) с одной
// повторной попыткой после пере-создания каталога.
func (r *DataRecorder) appendLine(path, line string) error {
	if err := appendFile(path, line); err == nil {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	return appendFile(path, line)
}

// appendFile — низкоуровневое дописывание в файл в режиме O_APPEND.
func appendFile(path, line string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line)
	return err
}

// availableDaysTicker возвращает список дат (YYYY-MM-DD), по которым в raw есть
// сырые данные по тикеру (идём по raw/<год>/<месяц>/<день>/<ticker>.txt).
// Используется страницей ИИ-модуля, чтобы подставить последнюю дату с данными.
func (r *DataRecorder) availableDaysTicker(ticker string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	root := r.dir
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
		if err != nil || de.IsDir() {
			return nil
		}
		if !strings.HasSuffix(de.Name(), ticker+".txt") {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 4 { // год/месяц/день/ticker.txt
			return nil
		}
		days = append(days, parts[0]+"-"+parts[1]+"-"+parts[2])
		return nil
	})
	sort.Strings(days)
	return days
}

// dayPath строит путь raw/ГГГГ/ММ/ДД/ticker.txt.
func (r *DataRecorder) dayPath(day time.Time, ticker string) string {
	return filepath.Join(r.dir,
		fmt.Sprintf("%04d", day.Year()),
		fmt.Sprintf("%02d", int(day.Month())),
		fmt.Sprintf("%02d", day.Day()),
		ticker+".txt")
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
			rec, ok := decodeLine(ticker, line)
			if ok {
				key := ticker + "\x00" + rec.Bar.Time.UTC().Format(time.RFC3339Nano)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, rec)
			} else {
				r.log(fmt.Sprintf("[aistrat] WARN битая строка %s: %s", e.Name(), line))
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
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return time.Time{}, false
	}
	off := int64(0)
	if st.Size() > dayFileLastTimeTail {
		off = st.Size() - dayFileLastTimeTail
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil {
		return time.Time{}, false
	}
	// Последняя ПОЛНАЯ строка (по завершающему '\n'); недописанный хвост игнорируем.
	data := buf
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[:i+1]
	}
	for i := len(data) - 1; i >= 0; i-- {
		if data[i] != '\n' {
			continue
		}
		ln := strings.TrimSuffix(string(data[i+1:]), "\n")
		data = data[:i]
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if t, ok := barTimeKey(ln); ok {
			return t, true
		}
	}
	// Хвост 64 КБ не содержал полной строки (короткий/битый файл) — не нашли.
	return time.Time{}, false
}

// dayFileLastClose возвращает close последней полной строки файла дня (ok=false, если
// файла нет/пуст/бит). Читает только хвост (64 КБ) — закрывающий бар append-only файла.
func dayFileLastClose(path string) (float64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return 0, false
	}
	off := int64(0)
	if st.Size() > dayFileLastTimeTail {
		off = st.Size() - dayFileLastTimeTail
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil {
		return 0, false
	}
	data := buf
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[:i]
	} else {
		return 0, false // нет завершённой строки
	}
	ln := ""
	if j := bytes.LastIndexByte(data, '\n'); j >= 0 {
		ln = string(data[j+1:])
	} else {
		ln = string(data)
	}
	ln = strings.TrimSpace(ln)
	if ln == "" {
		return 0, false
	}
	parts := strings.Split(ln, "\t")
	if len(parts) < 5 {
		return 0, false
	}
	c := atof(parts[4])
	if c <= 0 {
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

// encodeLine собирает TSV-строку бара: time|o|h|l|c|v|ind0,..,ind13|strat:огнеспinейр.
func encodeLine(rec BarRecord) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t",
		rec.Bar.Time.Format(time.RFC3339), rec.Bar.Open, rec.Bar.High, rec.Bar.Low, rec.Bar.Close, rec.Bar.Volume)
	for i, x := range rec.Ind {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, "%.4f", x)
	}
	// Индикаторы и выходы стратегий — отдельные таб-колонки (см. decodeLine: parts[6] — инд,
	// parts[7] — стратегии через '|').
	sb.WriteByte('\t')
	for _, s := range rec.Strats {
		sb.WriteByte('|')
		fmt.Fprintf(&sb, "%s:%s:%.4f:%t", s.Name, s.Signal, s.Score, s.Fired)
	}
	// Признак «падающего ножа» (число нисходящих минимумов окна) — отдельная таб-колонка,
	// чтобы переразметка/переобучение с диска сохраняли его (старые файлы без колонки → 0).
	fmt.Fprintf(&sb, "\t%d", rec.KnifeLows)
	// Признаки «где сейчас цена» относительно экстремума окна — те же четыре колонки
	// признаков (RangePos/MinDistPct/MaxDistPct/BarsFromMin), что подаёт модель: старые
	// файлы без колонок декодируются в −1 («нет данных», гейт и деревья молчат).
	fmt.Fprintf(&sb, "\t%.4f\t%.4f\t%.4f\t%d", rec.RangePos, rec.MinDistPct, rec.MaxDistPct, rec.BarsFromMin)
	// «Вектор развития» (много-горизонтные возвраты + междневной контекст) — ещё 10
	// колонок (6×CtxRets, GapPct, RetDayPct, RetWeekPct, PosDay): переобучение/разметка
	// с диска сохраняют контекст, старые файлы без колонок декодируются в −1.
	fmt.Fprintf(&sb, "\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\t%.4f\n",
		rec.CtxRets[0], rec.CtxRets[1], rec.CtxRets[2], rec.CtxRets[3], rec.CtxRets[4], rec.CtxRets[5],
		rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay)
	return sb.String()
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
	if b, ok := r.buf[ticker]; ok {
		s := strings.TrimRight(b.String(), "\n")
		if s == "" {
			return 0
		}
		return strings.Count(s, "\n") + 1
	}
	return 0
}
