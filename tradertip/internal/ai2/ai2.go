// Package ai2 — экспорт собранных ИИ-модулем баров в CSV для python-ансамбля.
// Используется движком (main_ai2.go, фоновый экспорт) и командой cmd/ai2export
// (разовый экспорт/бэктинг).
package ai2

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"tradertip/internal/rawdata"

	"tradertip/internal/moex"
)

// Тонкие обёртки для тестируемости (в тестах подменяются на in-memory FS при необходимости).
var (
	osOpen      = os.Open
	osCreate    = os.Create
	osWriteFile = os.WriteFile
	osRemove    = os.Remove
	osReadDir   = os.ReadDir
	osMkdirAll  = os.MkdirAll
	osRename    = os.Rename
)

// ReadRawDay читает один дневной файл 1-минутных баров (TSV raw-формата ИИ-модуля):
// time \t open \t high \t low \t close \t volume \t ind \t |strats| \t knifeLows.
func ReadRawDay(path, ticker string) ([]moex.Candle, error) {
	f, err := osOpen(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, rawdata.MaxDayBytes+1))
	if err != nil {
		return nil, err
	}
	return rawdata.ReadDay(context.Background(), raw, ticker, time.Time{}, 1)
}

// Resample агрегирует минутные бары в бары minutes минут (выравнивание по UTC-бакету).
func Resample(mins []moex.Candle, minutes int) []moex.Candle {
	if minutes <= 1 || len(mins) == 0 {
		return mins
	}
	step := int64(minutes * 60)
	out := make([]moex.Candle, 0, len(mins)/minutes+1)
	var cur *moex.Candle
	var curBucket int64 = -1
	for i := range mins {
		c := mins[i]
		bucket := c.Begin.Unix() / step
		if cur != nil && bucket == curBucket {
			if c.High > cur.High {
				cur.High = c.High
			}
			if c.Low < cur.Low {
				cur.Low = c.Low
			}
			cur.Close = c.Close
			cur.AddVolume(c)
			continue
		}
		b := c
		b.Begin = time.Unix(bucket*step, 0)
		out = append(out, b)
		cur = &out[len(out)-1]
		curBucket = bucket
	}
	return out
}

// Raw observations are sorted, unique whole-minute records. A clock-aligned
// bucket with fifteen records contains every minute. Sparse buckets stay gaps.
func resampleCompleteM15(mins []moex.Candle, asOf time.Time) []moex.Candle {
	const period = 15 * time.Minute
	complete := mins[:0]
	for begin := 0; begin < len(mins); {
		bucket := rawdata.Bucket(mins[begin].Begin, 15)
		end := bucket.Add(period)
		next := begin + 1
		for next < len(mins) && mins[next].Begin.Before(end) {
			next++
		}
		if next-begin == 15 && !end.After(asOf) {
			complete = append(complete, mins[begin:next]...)
		}
		begin = next
	}
	return Resample(complete, 15)
}

// WriteCSV declares share units and binds the exact CSV body to a checksum.
// Columns remain date,open,high,low,close,volume. Publication is atomic.
// Запись атомарная
// (tmp + rename): python-ансамбль может читать CSV прямо во время экспорта —
// иначе он раз в полчаса получал бы разорванную строку. Ряд пишется СТРИМИНГОВО
// через буфер в файл: раньше весь CSV собирался одной строкой в памяти — на
// глубокой истории это до пары МБ × 112 бумаг аллокаций на каждый проход.
func WriteCSV(path string, bars []moex.Candle) error {
	release, err := csvExportLock(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer release()
	return writeCSVContract(path, bars)
}

// rawSeenLimit — предел карты отпечатков raw-файлов (после гигантских пересборок
// карта просто сбрасывается — точность guard'а не критична: пропуск лишь экономит
// чтение, а лишнее чтение безопасно).
const rawSeenLimit = 8192

// rawGuard — отпечаток raw-файла на момент последнего чтения: размер, mtime и дата
// последнего бара CSV (csvTail). Файл считается «не изменившимся», когда совпали все три.
type rawGuard struct {
	size    int64
	mtime   time.Time
	csvTail time.Time
}

var (
	rawSeenMu sync.Mutex
	rawSeen   = map[string]rawGuard{}
)

// rawSeenGet/put — доступ к карте отпечатков под мьютексом (ExportOnce зовут
// параллельно из движка и cmd/ai2export разных процессов не бывает, но горутины
// тестов и экспорт могут пересекаться).
func rawSeenGet(path string) (rawGuard, bool) {
	rawSeenMu.Lock()
	defer rawSeenMu.Unlock()
	g, ok := rawSeen[path]
	return g, ok
}

func rawSeenPut(path string, g rawGuard) {
	rawSeenMu.Lock()
	defer rawSeenMu.Unlock()
	if len(rawSeen) >= rawSeenLimit {
		rawSeen = map[string]rawGuard{}
	}
	rawSeen[path] = g
}

// ExportOnce — один проход экспорта raw→CSV; возвращает число ОБНОВЛЁННЫХ
// тикеров. minBars — минимум 15-мин баров на тикер (прод-порог 120 ≈ неделя;
// тесты — 0).
//
// Экспорт ИНКРЕМЕНТАЛЬНЫЙ (05.10.2026): прежде каждый проход перечитывал ВСЕ
// дневные raw-файлы окна (400 дней × 112 бумаг ≈ 22 ГБ) каждые 30 минут —
// сотни гигабайт дисковых чтений в сутки (жалоба пользователя: «950 ГБ с
// момента запуска»). Теперь для каждого тикера по хвосту его CSV определяется
// последняя экспортированная дата. Более старые дни не читаются повторно,
// если они уже есть в CSV. Дни из позднего исторического импорта добавляются.
// свежие минуты сливаются с существующим рядом (хвостовой 15-мин бакет
// пересобирается), CSV перезаписывается только при новых данных (sameTail).
// Дополнительно raw-файл с неизменившимся отпечатком (размер/mtime + хвост CSV)
// не перечитывается вовсе — ночью проход не касается диска. Разовый экспорт
// новой бумаги по-прежнему читает полное окно.
func ExportOnce(rawDir, csvDir string, days int, tickers []string, minBars int) int {
	return exportOnce(rawDir, csvDir, days, tickers, minBars, false, time.Now())
}

// CompleteCSVDir is the default data directory for AI2 model inputs. Existing
// observed-price CSVs carry no assertion about their underlying minute coverage.
const CompleteCSVDir = "csv-complete"

func ExportCompleteOnce(rawDir, csvDir string, days int, tickers []string, minBars int) int {
	return exportOnce(rawDir, csvDir, days, tickers, minBars, true, time.Now())
}

func exportOnce(rawDir, csvDir string, days int, tickers []string, minBars int, complete bool, now time.Time) int {
	if err := osMkdirAll(csvDir, 0o755); err != nil {
		log.Printf("[ai2] csv-каталог: %v", err)
		return 0
	}
	release, err := csvExportLock(csvDir)
	if err != nil {
		log.Printf("[ai2] CSV publisher unavailable: %v", err)
		return 0
	}
	defer release()
	tickersSet := map[string]bool{}
	for _, t := range tickers {
		tickersSet[strings.ToUpper(t)] = true
	}
	msk := time.FixedZone("MSK", 3*60*60)
	from := now.In(msk).AddDate(0, 0, -days)
	today := now.In(msk).Format(time.DateOnly)
	prelude := CSVPrelude
	if complete {
		prelude = CompleteM15Prelude
	}
	type dayPath struct{ y, m, d string }
	var daysList []dayPath
	for cur := from; !cur.After(now); cur = cur.AddDate(0, 0, 1) {
		daysList = append(daysList, dayPath{fmt.Sprintf("%04d", cur.Year()),
			fmt.Sprintf("%02d", int(cur.Month())), fmt.Sprintf("%02d", cur.Day())})
	}
	type csvCoverage struct {
		tail    time.Time
		tailDay string
		days    map[string]bool
	}
	coverage := map[string]csvCoverage{}
	perTicker := map[string][]moex.Candle{}
	blocked := map[string]bool{}
	pending := map[string]map[string]rawGuard{}
	acknowledge := func(ticker string, tail time.Time) {
		for path, guard := range pending[ticker] {
			guard.csvTail = tail
			rawSeenPut(path, guard)
		}
	}
	for _, dp := range daysList {
		dir := filepath.Join(rawDir, dp.y, dp.m, dp.d)
		ents, err := osReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			log.Printf("[ai2] raw directory unavailable; export refused")
			return 0
		}
		day := dp.y + "-" + dp.m + "-" + dp.d
		for _, e := range ents {
			name := e.Name()
			if !strings.HasSuffix(name, ".txt") {
				continue
			}
			ticker := strings.TrimSuffix(name, ".txt")
			if len(tickersSet) > 0 && !tickersSet[ticker] {
				continue
			}
			if blocked[ticker] {
				continue
			}
			known, seen := coverage[ticker]
			if !seen {
				old, err := readCSV(filepath.Join(csvDir, ticker+".csv"), complete)
				if err != nil && !os.IsNotExist(err) {
					blocked[ticker] = true
					log.Printf("[ai2] csv %s rejected; existing dataset preserved: %v", ticker, err)
					continue
				}
				known.days = make(map[string]bool)
				var previous time.Time
				for _, bar := range old {
					stamp := bar.Begin.In(msk)
					if stamp.YearDay() != previous.YearDay() || stamp.Year() != previous.Year() {
						known.days[stamp.Format("2006-01-02")] = true
						previous = stamp
					}
				}
				if len(old) > 0 {
					known.tail = old[len(old)-1].Begin
					known.tailDay = known.tail.In(msk).Format("2006-01-02")
				}
				coverage[ticker] = known
			}
			ld := known.tail
			if known.days[day] && day < known.tailDay {
				continue
			}
			path := filepath.Join(dir, name)
			guardKey := csvDir + "\x00" + prelude + "\x00" + path
			// Файл и хвост CSV не менялись с прошлого прохода — читать не нужно.
			if st, serr := os.Stat(path); serr == nil {
				if g, ok := rawSeenGet(guardKey); ok && g.size == st.Size() &&
					g.mtime.Equal(st.ModTime()) && g.csvTail.Equal(ld) {
					continue
				}
				mins, err := ReadRawDay(path, ticker)
				if err != nil {
					blocked[ticker] = true
					log.Printf("[ai2] raw %s/%s rejected; ticker export refused: %v", day, ticker, err)
					continue
				}
				for _, bar := range mins {
					if bar.Begin.In(msk).Format("2006-01-02") != day {
						blocked[ticker] = true
					}
				}
				if blocked[ticker] {
					log.Printf("[ai2] raw %s/%s source date differs", day, ticker)
					continue
				}
				if len(mins) == 0 {
					continue
				}
				if pending[ticker] == nil {
					pending[ticker] = map[string]rawGuard{}
				}
				// Even unchanged source bytes can yield one more closed bucket.
				if !complete || day != today {
					pending[ticker][guardKey] = rawGuard{size: st.Size(), mtime: st.ModTime(), csvTail: ld}
				}
				perTicker[ticker] = append(perTicker[ticker], mins...)
			} else {
				blocked[ticker] = true
				log.Printf("[ai2] raw %s/%s unavailable; ticker export refused", day, ticker)
			}
		}
	}
	written := 0
	for ticker, mins := range perTicker {
		if blocked[ticker] {
			continue
		}
		sort.Slice(mins, func(i, j int) bool { return mins[i].Begin.Before(mins[j].Begin) })
		var add []moex.Candle
		if complete {
			add = resampleCompleteM15(mins, now)
		} else {
			add = Resample(mins, 15)
		}
		if len(add) == 0 {
			continue
		}
		var bars []moex.Candle
		if tail := coverage[ticker].tail; !tail.IsZero() {
			old, err := readCSV(filepath.Join(csvDir, ticker+".csv"), complete)
			if err != nil {
				log.Printf("[ai2] csv %s changed or rejected; existing dataset preserved: %v", ticker, err)
				continue
			} else if sameTail(old, add) {
				acknowledge(ticker, old[len(old)-1].Begin)
				// Свежие минуты не добавили ничего нового (хвостовой бакет совпадает
				// с уже записанным) — CSV не переписываем: не греем диск впустую
				// (проход раз в 30 минут по 112 бумагам).
				continue
			} else if complete {
				bars = mergeCompleteM15(old, add)
			} else {
				local := tail.In(msk)
				start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, msk)
				gaps := sort.Search(len(add), func(i int) bool { return !add[i].Begin.Before(start) })
				if gaps > 0 {
					// A newly imported day has no CSV rows. Keep the other old
					// days and replace the current tail using the usual rules.
					old = append(old, add[:gaps]...)
					sort.Slice(old, func(i, j int) bool { return old[i].Begin.Before(old[j].Begin) })
				}
				bars = mergeBars(old, add[gaps:])
			}
		}
		if bars == nil {
			bars = add
		}
		if len(bars) < minBars {
			continue
		}
		if err := writeCSVWithPrelude(filepath.Join(csvDir, ticker+".csv"), bars, prelude); err != nil {
			log.Printf("[ai2] csv %s: %v", ticker, err)
			continue
		}
		acknowledge(ticker, bars[len(bars)-1].Begin)
		written++
	}
	return written
}
