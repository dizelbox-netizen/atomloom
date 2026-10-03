// Пакет tunehist — офлайн-подготовка истории сделок для системы самонастройки
// параметров (bootstrap, этап 1–3). Центральная функция — Enrich: проходит по
// дневным файлам сделок data/<аккаунт>/ГГГГ/ММ/ДД.json и для сделок БЕЗ снимка
// контекста восстанавливает его по 1-минутным raw-барам (ai_strategy_data/raw/
// ГГГГ/ММ/ДД/<тикер>.txt): ликвидность ленты (медианный оборот ₽/мин по барам
// дня до входа) и рыночную широту (доля бумаг с ≥20 барами, чья цена выше SMA20
// на минутном ТФ). Восстановленный снимок пишется в обогащённый архив
// data/<аккаунт>/tune/enriched/ГГГГ/ММ/ДД.json — исходные файлы сделок НЕ
// изменяются. Сделки, для которых контекст восстановить нельзя (нет raw-баров
// тикера на день входа), помечаются ContextSource "" («без контекста») и
// исключаются из обучения самонастройки — ограничение «не выдумывать данные».
//
// Замечание о точности: живой движок считает широту по 5-секундным котировкам
// и TrendOK своего ТФ; восстановление работает по минутным барам и SMA(20) —
// это приближение, пригодное для атрибуции ячеек контекста, но не для точного
// повтора решений движка. Всё, что восстановлено, помечено ContextSource
// "raw-replay", чтобы обучение могло отличать восстановленный контекст от
// живого снимка ("snapshot").
package tunehist

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

// Stats — итог одного прогона Enrich.
type Stats struct {
	Files       int // обработано дневных файлов сделок
	Trades      int // всего сделок
	Snapshotted int // уже несут живой снимок (ContextSource "snapshot") — не тронуты
	Restored    int // контекст восстановлен по raw-барам (ContextSource "raw-replay")
	NoContext   int // восстановить нельзя — записаны как «без контекста» (ContextSource "")
}

// dayFileRe — путь дневного файла сделок относительно корня данных:
// [аккаунт/]ГГГГ/ММ/ДД.json.
var dayFileRe = regexp.MustCompile(`^(?:[^/]+/)?\d{4}/\d{2}/\d{2}\.json$`)

// bar — минутный бар из raw-файла тикера.
type bar struct {
	t time.Time
	c float64 // цена закрытия
	v float64 // объём, штук
}

// Enrich обогащает архив сделок восстановленным контекстом (см. пакетный док).
// dataRoot — корень данных (data/), rawRoot — корень raw-баров
// (ai_strategy_data/raw). Возвращает статистику; ошибки отдельных файлов не
// прерывают обход, а печатаются в log (nil — os.Stderr-подобный лог по умолчанию).
func Enrich(dataRoot, rawRoot string, logf func(string, ...any)) (Stats, error) {
	if logf == nil {
		logf = log.Printf
	}
	var st Stats
	if dataRoot == "" || rawRoot == "" {
		return st, fmt.Errorf("tunehist: пустой путь данных или raw")
	}
	if _, err := os.Stat(rawRoot); err != nil {
		return st, fmt.Errorf("tunehist: raw-каталог %s недоступен: %w", rawRoot, err)
	}
	// Дневные кэши сырых баров: день → тикер → бары. Файлы переиспользуются между
	// сделками одного дня, поэтому читаем каждый raw-файл не более одного раза.
	rawCache := map[string]map[string][]bar{}
	err := filepath.WalkDir(dataRoot, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if de.IsDir() {
			// tune/ — наши обогащённые архивы: не обходим и не пишем в них повторно.
			if de.Name() == "tune" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(dataRoot, path)
		if rerr != nil || !dayFileRe.MatchString(filepath.ToSlash(rel)) {
			return nil
		}
		st.Files++
		dayTrades, rerr := readTrades(path)
		if rerr != nil {
			logf("[tunehist] пропуск %s: %v", rel, rerr)
			return nil
		}
		for i := range dayTrades {
			tr := &dayTrades[i]
			st.Trades++
			if tr.ContextSource == "snapshot" {
				st.Snapshotted++
				continue
			}
			ok, bOK, turn, br := restoreContext(*tr, rawRoot, rawCache, logf)
			if !ok {
				// Восстановить нельзя — честно помечаем «без контекста».
				tr.ContextSource = ""
				st.NoContext++
				continue
			}
			tr.EntryTurnover = turn
			if bOK {
				tr.EntryBreadth = br
			}
			tr.ContextSource = "raw-replay"
			st.Restored++
		}
		// Обогащённый архив: data/tune/enriched/<аккаунт>/ГГГГ/ММ/ДД.json. Пишется
		// всегда (полная копия дня), чтобы enriched был замкнутым срезом истории.
		out := filepath.Join(dataRoot, "tune", "enriched", filepath.FromSlash(rel))
		if werr := writeTrades(out, dayTrades); werr != nil {
			logf("[tunehist] запись %s: %v", out, werr)
		}
		return nil
	})
	return st, err
}

// readTrades читает дневной файл сделок (JSON-массив trades.Trade).
func readTrades(path string) ([]trades.Trade, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var day []trades.Trade
	if err := json.Unmarshal(data, &day); err != nil {
		return nil, fmt.Errorf("json: %w", err)
	}
	return day, nil
}

// writeTrades атомарно пишет JSON-массив сделок (временный файл + rename —
// тот же приём, что в trades.Store).
func writeTrades(path string, list []trades.Trade) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// restoreContext восстанавливает снимок контекста сделки по raw-барам дня входа.
// Возвращает ok (контекст восстановим), bOK (широту посчитать удалось) и сами
// значения: оборот ₽/мин и широту [0..1]. rawCache переиспользует прочитанные
// raw-файлы между сделками одного дня.
func restoreContext(tr trades.Trade, rawRoot string, rawCache map[string]map[string][]bar, logf func(string, ...any)) (ok, bOK bool, turnover, breadth float64) {
	entryT, err := time.Parse(time.RFC3339, tr.EntryTime)
	if err != nil || tr.Ticker == "" {
		return false, false, 0, 0 // время входа неразбираемо — восстанавливать нечем
	}
	msk := entryT
	dayKey := msk.Format("2006/01/02")
	tkBars, err := dayBars(rawRoot, dayKey, tr.Ticker, rawCache, logf)
	if err != nil || len(tkBars) == 0 {
		return false, false, 0, 0 // raw-данных тикера на день входа нет — «без контекста»
	}
	// Бары дня ДО входа включительно. Оборот — медиана close×volume по этим барам
	// (₽/мин; raw-бары минутные, поэтому делить не нужно).
	prefix := barsBefore(tkBars, entryT)
	if len(prefix) == 0 {
		return false, false, 0, 0 // вход до первого бара дня — данных нет
	}
	turnover = medianTurnover(prefix)

	// Широта рынка на минуту входа: по ВСЕМ тикерам raw-дня с ≥20 барами до входа
	// доля тех, чья цена выше SMA(20) минутного ТФ. Тикер с меньшей историей в
	// широту не попадает (как в движке: бумаги без индикаторов не считаются).
	dayDir := filepath.Join(rawRoot, filepath.FromSlash(dayKey))
	entries, err := os.ReadDir(dayDir)
	if err == nil {
		up, tot := 0, 0
		for _, de := range entries {
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".txt") {
				continue // не raw-файл тикера
			}
			tk := strings.TrimSuffix(de.Name(), ".txt")
			bs, err := dayBars(rawRoot, dayKey, tk, rawCache, logf)
			if err != nil {
				continue
			}
			p := barsBefore(bs, entryT)
			if len(p) < 20 {
				continue
			}
			tot++
			if p[len(p)-1].c > sma20(p) {
				up++
			}
		}
		if tot > 0 {
			breadth, bOK = float64(up)/float64(tot), true
		}
	}
	return true, bOK, turnover, breadth
}

// dayBars читает (и кэширует) минутные бары тикера за день из raw-файла.
// Формат строки: время RFC3339, O, H, L, C, V через табуляцию (коллектор raw).
func dayBars(rawRoot, dayKey, ticker string, rawCache map[string]map[string][]bar, logf func(string, ...any)) ([]bar, error) {
	day, ok := rawCache[dayKey]
	if !ok {
		day = map[string][]bar{}
		rawCache[dayKey] = day
	}
	if bs, ok := day[ticker]; ok {
		return bs, nil
	}
	path := filepath.Join(rawRoot, filepath.FromSlash(dayKey), ticker+".txt")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []bar
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 6 {
			continue
		}
		tm, err := time.Parse(time.RFC3339, f[0])
		if err != nil {
			continue
		}
		var o, h, l, c float64
		var v int
		fmt.Sscanf(f[1], "%f", &o)
		fmt.Sscanf(f[2], "%f", &h)
		fmt.Sscanf(f[3], "%f", &l)
		fmt.Sscanf(f[4], "%f", &c)
		fmt.Sscanf(f[5], "%d", &v)
		out = append(out, bar{t: tm, c: c, v: float64(v)})
	}
	// Файл может содержать дубли минут (перезаписи дня) — сортируем и оставляем
	// последний бар минуты.
	sort.Slice(out, func(i, j int) bool { return out[i].t.Before(out[j].t) })
	dedup := out[:0]
	for i, b := range out {
		if i > 0 && b.t.Equal(out[i-1].t) {
			dedup[len(dedup)-1] = b
			continue
		}
		dedup = append(dedup, b)
	}
	day[ticker] = dedup
	return dedup, nil
}

// barsBefore возвращает бары с временем <= t (состояние ленты на момент входа).
func barsBefore(bs []bar, t time.Time) []bar {
	i := sort.Search(len(bs), func(i int) bool { return bs[i].t.After(t) })
	return bs[:i]
}

// sma20 — среднее последних 20 закрытий (вызывается для префиксов длиной ≥20).
func sma20(p []bar) float64 {
	sum := 0.0
	for _, b := range p[len(p)-20:] {
		sum += b.c
	}
	return sum / 20
}

// medianTurnover — медиана оборота ₽/мин по барам (close×volume).
func medianTurnover(p []bar) float64 {
	vals := make([]float64, 0, len(p))
	for _, b := range p {
		vals = append(vals, b.c*b.v)
	}
	sort.Float64s(vals)
	return vals[len(vals)/2]
}
