// Package ai2 — экспорт собранных ИИ-модулем баров в CSV для python-ансамбля.
// Используется движком (main_ai2.go, фоновый экспорт) и командой cmd/ai2export
// (разовый экспорт/бэктинг).
package ai2

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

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
	var out []moex.Candle
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 6 {
			continue
		}
		ts, err := time.Parse(time.RFC3339, parts[0])
		if err != nil {
			continue
		}
		close_, err := strconv.ParseFloat(parts[4], 64)
		if err != nil || close_ <= 0 {
			continue
		}
		open, _ := strconv.ParseFloat(parts[1], 64)
		high, _ := strconv.ParseFloat(parts[2], 64)
		low, _ := strconv.ParseFloat(parts[3], 64)
		vol, _ := strconv.ParseFloat(parts[5], 64)
		out = append(out, moex.Candle{
			Open: open, High: high, Low: low, Close: close_, Volume: int(vol),
			Begin: ts.In(time.FixedZone("MSK", 3*60*60)).Truncate(time.Minute),
		})
	}
	return out, sc.Err()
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
			cur.Volume += c.Volume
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

// WriteCSV пишет бары в CSV (date,open,high,low,close,volume). Запись атомарная
// (tmp + rename): python-ансамбль может читать CSV прямо во время экспорта —
// иначе он раз в полчаса получал бы разорванную строку. Ряд пишется СТРИМИНГОВО
// через буфер в файл: раньше весь CSV собирался одной строкой в памяти — на
// глубокой истории это до пары МБ × 112 бумаг аллокаций на каждый проход.
func WriteCSV(path string, bars []moex.Candle) error {
	tmp := path + ".tmp"
	f, err := osCreate(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 128*1024)
	_, _ = w.WriteString("date,open,high,low,close,volume\n")
	for _, c := range bars {
		fmt.Fprintf(w, "%s,%.6f,%.6f,%.6f,%.6f,%d\n",
			c.Begin.Format(time.RFC3339), c.Open, c.High, c.Low, c.Close, c.Volume)
	}
	if err := w.Flush(); err != nil {
		f.Close()
		osRemove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		osRemove(tmp)
		return err
	}
	return osRename(tmp, path)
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
// последняя экспортированная дата, и raw-дни СТАРШЕ её не читаются вовсе;
// свежие минуты сливаются с существующим рядом (хвостовой 15-мин бакет
// пересобирается), CSV перезаписывается только при новых данных (sameTail).
// Дополнительно raw-файл с неизменившимся отпечатком (размер/mtime + хвост CSV)
// не перечитывается вовсе — ночью проход не касается диска. Разовый экспорт
// новой бумаги по-прежнему читает полное окно.
func ExportOnce(rawDir, csvDir string, days int, tickers []string, minBars int) int {
	if err := osMkdirAll(csvDir, 0o755); err != nil {
		log.Printf("[ai2] csv-каталог: %v", err)
		return 0
	}
	tickersSet := map[string]bool{}
	for _, t := range tickers {
		tickersSet[strings.ToUpper(t)] = true
	}
	msk := time.FixedZone("MSK", 3*60*60)
	from := time.Now().In(msk).AddDate(0, 0, -days)
	type dayPath struct{ y, m, d string }
	var daysList []dayPath
	for cur := from; !cur.After(time.Now()); cur = cur.AddDate(0, 0, 1) {
		daysList = append(daysList, dayPath{fmt.Sprintf("%04d", cur.Year()),
			fmt.Sprintf("%02d", int(cur.Month())), fmt.Sprintf("%02d", cur.Day())})
	}
	// lastDay — тикер → дата последнего бара в его CSV (ленивое чтение хвоста).
	lastDay := map[string]time.Time{}
	perTicker := map[string][]moex.Candle{}
	for _, dp := range daysList {
		dir := filepath.Join(rawDir, dp.y, dp.m, dp.d)
		ents, err := osReadDir(dir)
		if err != nil {
			continue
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
			ld, seen := lastDay[ticker]
			if !seen {
				ld = readCSVLastDate(filepath.Join(csvDir, ticker+".csv"))
				lastDay[ticker] = ld
			}
			// День целиком уже в CSV — минуты не перечитываем.
			if !ld.IsZero() && day < ld.In(msk).Format("2006-01-02") {
				continue
			}
			path := filepath.Join(dir, name)
			// Файл и хвост CSV не менялись с прошлого прохода — читать не нужно.
			if st, serr := os.Stat(path); serr == nil {
				if g, ok := rawSeenGet(path); ok && g.size == st.Size() &&
					g.mtime.Equal(st.ModTime()) && g.csvTail.Equal(ld) {
					continue
				}
				mins, err := ReadRawDay(path, ticker)
				if err != nil || len(mins) == 0 {
					continue
				}
				rawSeenPut(path, rawGuard{size: st.Size(), mtime: st.ModTime(), csvTail: ld})
				perTicker[ticker] = append(perTicker[ticker], mins...)
			}
		}
	}
	written := 0
	for ticker, mins := range perTicker {
		sort.Slice(mins, func(i, j int) bool { return mins[i].Begin.Before(mins[j].Begin) })
		add := Resample(mins, 15)
		if len(add) == 0 {
			continue
		}
		var bars []moex.Candle
		if ld := lastDay[ticker]; !ld.IsZero() {
			old, err := ReadCSV(filepath.Join(csvDir, ticker+".csv"))
			if err != nil {
				log.Printf("[ai2] csv %s: пересборка целиком (%v)", ticker, err)
			} else if sameTail(old, add) {
				// Свежие минуты не добавили ничего нового (хвостовой бакет совпадает
				// с уже записанным) — CSV не переписываем: не греем диск впустую
				// (проход раз в 30 минут по 112 бумагам).
				continue
			} else {
				bars = mergeBars(old, add)
			}
		}
		if bars == nil {
			bars = add
		}
		if len(bars) < minBars {
			continue
		}
		if err := WriteCSV(filepath.Join(csvDir, ticker+".csv"), bars); err != nil {
			log.Printf("[ai2] csv %s: %v", ticker, err)
			continue
		}
		written++
	}
	return written
}
