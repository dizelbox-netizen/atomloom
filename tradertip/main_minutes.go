package main

// main_minutes.go — сбор ПОМИНУТНЫХ (1 мин) свечей за N календарных лет по списку
// акций напрямую в raw-архив ИИ-модула: ai_strategy_data/raw/<ГГГГ>/<ММ>/<ДД>/<тикер>.txt
// (полный формат строки aistrat: время|O|H|L|C|V|14 индикаторов|выходы стратегий|knifeLows —
// encodeLine). Именно этот каталог читают ИИ-модул (aistrat.decodeLine → getDayData) и
// ИИ-прогноз (ai2.ReadRawDay), поэтому собранные 10 лет сразу пригодны для обучения и
// прогноза без промежуточного CSV.
//
// Мотивация (проверено живыми запросами 09.10.2026): публичный MOEX ISS раздаёт
// 1-минутные свечи как минимум с 2011–2012 года (у ликвидных глубже), поэтому
// «10 лет поминутных данных» доступны. Но объём огромный: ~1.3–1.8 млн баров на
// тикер → ~2600–3500 запросов пагинации (по 500) → при RPS 4 это ~15 мин на тикер
// и десятки ГБ на диск. Поэтому сбор идёт по одному тикеру с сохранением результата
// ПОСЛЕ каждого тикера (обрыв/перезапуск не теряет готовое), а индикаторы и стратегии
// добавляет уже при записи. При повторном запуске каждая бумага докачивается от
// последнего дня, найденного в её raw-файлах: уже записанные дни не пересчитываются
// (пересчёт индикаторов холодного окна испортил бы архив) — переписывается только
// самый свежий день докачки.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

// minutesMSK — московская таймзона (время свечей MOEX — МСК).
var minutesMSK = time.FixedZone("MSK", 3*60*60)

// runCollectMinutesCLI — сбор поминутных свечей за years лет по списку stocks в
// raw-архив ai_strategy_data (через конфиг ИИ-module aiCfg). Программа завершается
// после полного прохода (или отмены по Ctrl+C — следующая попытка докачает от
// последних записанных дней).
func runCollectMinutesCLI(stocks []Stock, years int, rps float64, top int, aiCfg aistrat.Config, forceFull bool) {
	if years <= 0 {
		years = 10
	}
	if rps <= 0 {
		rps = 4
	}
	if top > 0 && top < len(stocks) {
		stocks = stocks[:top]
	}
	if len(stocks) == 0 {
		log.Fatalf("[collect-minutes] пустой список акций")
	}
	ai := aistrat.NewAIStrategy(aiCfg, func(s string) { log.Print(s) })
	rawDir, err := aiCfg.Dir("raw")
	if err != nil {
		log.Fatalf("[collect-minutes] каталог raw: %v", err)
	}
	// Один клиент на весь проход: ретраи и RPS из блока данных. Контекст без
	// жёсткого дедлайна — сбор рассчитан на часы; каждый запрос имеет свой таймаут.
	client := moex.NewResilient(45*time.Second,
		datacenter.RetryOpts{Attempts: 6, BaseDelay: 400 * time.Millisecond, MaxDelay: 4 * time.Second}, rps)
	today := time.Now().In(minutesMSK)
	from := today.AddDate(-years, 0, 0)

	log.Printf("[collect-minutes] старт: %d бумаг, окно %s … %s (%d лет, RPS %.0f), raw %s",
		len(stocks), from.Format("2006-01-02"), today.Format("2006-01-02"), years, rps, rawDir)

	start := time.Now()
	var total, ok int
	for i, st := range stocks {
		// Лог ДО загрузки тикера: первый тикер поминутки за годы идёт ~15–25 минут,
		// без этой строки запуск выглядит как «ничего не происходит».
		log.Printf("[collect-minutes] %3d/%d %-6s — загрузка…", i+1, len(stocks), st.Ticker)
		n, cerr := collectMinutesForTicker(context.Background(), client, ai, st.Ticker, from, today, rawDir, forceFull)
		if cerr != nil {
			log.Printf("[collect-minutes] %3d/%d %-6s СБОЙ: %v — пропуск", i+1, len(stocks), st.Ticker, cerr)
			continue
		}
		ok++
		total += n
		log.Printf("[collect-minutes] %3d/%d %-6s баров %7d (кэш raw, докачка от последнего дня)",
			i+1, len(stocks), st.Ticker, n)
		// ETA по среднему времени на тикер (грубо: на первых минутах ещё неустойчиво).
		if i >= 2 {
			per := time.Since(start) / time.Duration(i+1)
			eta := per * time.Duration(len(stocks)-i-1)
			log.Printf("[collect-minutes] ETA %s (осталось %d тикеров, ~%s на тикер)", eta.Round(time.Minute), len(stocks)-i-1, per.Round(time.Second))
		}
	}
	log.Printf("[collect-minutes] готово: %d/%d тикеров, %d баров записано, размер кэша — см. du -sh %s", ok, len(stocks), total, rawDir)
}

// minArchivedHistory — «накопленной» история тикера в raw считается, только если
// она старше этого порога. Иначе в каталоге лишь пара недавних дней (например,
// от живого сбора/backfill) — при таком состоянии первичного наполнения за N лет
// ЕЩЁ не было, и докачка хвостом дала бы те же 2 дня вместо всей истории (баг,
// найдено на живом прогоне 09.10.2026: у 106 из 112 тикеров было по 2–4 дня).
const minArchivedHistory = 30 * 24 * time.Hour

// collectMinutesForTicker наполняет 1-минутными свечами тикера raw за [from, till].
// Режимы:
//   - forceFull — всегда ПОЛНЫЙ прогон всего диапазона (как закрыть дыры,
//     оставленные ранними версиями сборщика);
//   - история НЕ накоплена (в raw только свежие дни или вообще ничего) — ПОЛНЫЙ
//     прогон всего диапазона;
//   - история накоплена (охватывает >= minArchivedHistory) — ИНКРЕМЕНТАЛЬНАЯ
//     докачка хвоста от последнего записанного дня (канун — предыстория окон
//     индикаторов), записанные дни не пересчитываются.
//
// Возвращает число записанных баров. Загрузка идёт ПОРЦИЯМИ по календарным годам:
// каждая порция качается и СРАЗУ пишется в raw. Так raw-каталог растёт видимо по
// ходу сбора (а не одним куском после полного тикера — это 15–25 мин на 10 лет),
// и обрыв/`Ctrl+C` посреди тикера не теряет уже записанные годы.
func collectMinutesForTicker(ctx context.Context, client *moex.Client, ai *aistrat.AIStrategy, ticker string, from, till time.Time, rawDir string, forceFull bool) (int, error) {
	start := from
	skip := ""
	mode := "полный прогон"
	if !forceFull {
		last, found := lastRawBarTime(rawDir, ticker, from, till)
		if found {
			first, haveFirst := firstRawBarTime(rawDir, ticker, from, till)
			if haveFirst && last.Sub(first) >= minArchivedHistory {
				mode = "докачка"
				// Хвост, пересекающийся с уже записанным днём, нужен как ПРЕДЫСТОРИЯ
				// окна индикаторов: начинаем с кануна последнего записанного бара
				// (всего сутки с запасом на первые бары нового дня), а дни <= skip
				// не переписываются. В полном прогоне skip = "": старые дни пишутся
				// заново (иначе лексикографическое сравнение с skip вырезало бы из
				// записи весь ряд, что наступит позже — см. баг 10.10.2026: чанк
				// прошлых лет записывал только один крайний день).
				prev := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, last.Location()).AddDate(0, 0, -1)
				if prev.After(start) {
					start = prev
				}
				skip = last.Format("2006-01-02")
			}
		}
	}
	log.Printf("[collect-minutes] %s: %s (%s … %s)", ticker, mode, start.Format("2006-01-02"), till.Format("2006-01-02"))
	var total int
	chunk := start
	for !chunk.After(till) {
		end := time.Date(chunk.Year()+1, 1, 1, 0, 0, 0, 0, minutesMSK).AddDate(0, 0, -1) // 31.12 того же года
		if end.After(till) {
			end = till
		}
		cs, err := client.Candles(ctx, ticker, 1, chunk, end)
		log.Printf("[collect-minutes] %s: чанк %s: получено баров %d (err=%v)", ticker, chunk.Format("2006"), len(cs), err)
		if err != nil {
			if total > 0 {
				// Уже записанные порции не теряем: следующий запуск продолжит
				// от последнего записанного дня и добьёт остаток.
				log.Printf("[collect-minutes] %s: порция %s прервана (%v) — записано %d баров, продолжит от последнего дня", ticker, chunk.Format("2006"), err, total)
				return total, nil
			}
			return 0, fmt.Errorf("загрузка 1-мин: %w", err)
		}
		if len(cs) > 0 {
			n := ai.WriteRawBackfill(ticker, barsFromCandles(cs), skip)
			total += n
			log.Printf("[collect-minutes] %s: %s записано баров %7d (всего по тикеру %7d)", ticker, chunk.Format("2006"), n, total)
		}
		skip = "" // последующие порции — только новые дни (старые не перезаписывать уже не нужно)
		chunk = end.AddDate(0, 0, 1)
	}
	return total, nil
}

// firstRawBarTime находит время ПЕРВОГО (самого старого) бара тикера в raw-архиве:
// поднимается по календарным дням от from к anchor, читает первый баp первого
// найденного файла <тикер>.txt. ok=false — ни одного файла тикера в окне нет.
func firstRawBarTime(rawDir, ticker string, from, anchor time.Time) (time.Time, bool) {
	day := from
	for !day.After(anchor) {
		p := filepath.Join(rawDir, day.Format("2006"), day.Format("01"), day.Format("02"), ticker+".txt")
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			t, ok := readFirstRawBar(p)
			if ok {
				return t, true
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}, false
}

// readFirstRawBar читает первый бар raw-файла дня: парсит первую полную строку
// TSV (первая колонка — момент времени бара, RFC3339 в МСК).
func readFirstRawBar(path string) (time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	if !sc.Scan() {
		return time.Time{}, false
	}
	return rawBarTime(sc.Text())
}

// barsFromCandles — конвертация свечей MOEX в бары сбора aistrat (та же семантика
// полей, что использует cmd/aibackfill).
func barsFromCandles(cs []moex.Candle) []aistrat.Bar {
	bars := make([]aistrat.Bar, len(cs))
	for i := range cs {
		c := &cs[i]
		bars[i] = aistrat.Bar{Time: c.Begin, Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	return bars
}

// ── Поиск последнего записанного дня в raw-архиве ─────────────────────────────

// lastRawBarTime находит время последнего бара тикера в raw-архиве: спускается по
// календарным дням от anchor (сегодня) до from и читает хвост первого найденного
// файла <тикер>.txt. ok=false — ни одного файла тикера в окне нет (полный прогон).
func lastRawBarTime(rawDir, ticker string, from, anchor time.Time) (time.Time, bool) {
	day := anchor
	for !day.Before(from) {
		p := filepath.Join(rawDir, day.Format("2006"), day.Format("01"), day.Format("02"), ticker+".txt")
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			t, ok := readLastRawBar(p)
			if ok {
				return t, true
			}
		}
		day = day.AddDate(0, 0, -1)
	}
	return time.Time{}, false
}

// readLastRawBar читает последний бар из raw-файла дня: парсит последнюю полную
// строку TSV (первая колонка — момент времени бара, RFC3339 в МСК).
func readLastRawBar(path string) (time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return time.Time{}, false
	}
	const tail = 64 << 10
	off := st.Size() - tail
	if off < 0 {
		off = 0
	}
	buf := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil {
		return time.Time{}, false
	}
	// Последняя ПОЛНАЯ непустая строка (по завершающему '\n'); недописанный
	// хвост файла (обрыв на середине строки) игнорируется.
	rest := buf
	for {
		i := bytes.LastIndexByte(rest, '\n')
		if i < 0 {
			return time.Time{}, false
		}
		line := string(rest[i+1:])
		rest = rest[:i]
		if len(line) == 0 {
			continue
		}
		t, ok := rawBarTime(line)
		if !ok {
			return time.Time{}, false
		}
		return t, true
	}
}

// rawBarTime извлекает момент времени бара из TSV-строки raw (первое поле, RFC3339).
func rawBarTime(line string) (time.Time, bool) {
	for i := 0; i < len(line); i++ {
		if line[i] == '\t' {
			t, err := time.Parse(time.RFC3339, line[:i])
			return t, err == nil
		}
	}
	return time.Time{}, false
}
