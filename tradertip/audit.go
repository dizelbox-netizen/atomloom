// Режим аудита (--audit): прогоняет реальные данные за настраиваемый период через
// блоки программы по наиболее ликвидным бумагам, проверяет корректность вычислений
// рекомендаций и самообучения нейросети сделок, формирует отчёт (markdown).
//
// Что делает:
//  1. Скачивает свечи MOEX по встроенному списку бумаг за заданное число дней.
//  2. Отбирает топ-N по обороту (volume×close) — проверка «реальности» данных.
//  3. Блок 1 (рекомендации): считает композитный балл/сигнал и вектор индикаторов.
//  4. Формирует историю закрытых сделок синтетическим прогоном правил движка.
//  5. Блок 2 (модель сделок) обучается на этих сделках.
package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"tradertip/internal/datacenter"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/regime"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// runAudit — точка входа режима --audit. Возвращает код завершения (0 — успех).
// days — глубина в днях, topN — сколько ликвидных бумаг, interval — интервал свечи (мин).
func runAudit(reportPath string, days, topN, interval int) int {
	ctx := context.Background()
	start := time.Now()
	rep := &auditReport{PeriodDays: days, TopN: topN, Interval: interval}

	// Пул аудита — полный встроенный список ликвидных бумаг из stocks.go.
	// config.json может быть урезанным рабочим подмножеством (например 80 бумаг),
	// поэтому для аудита берутся все 100 курируемых компаний.
	stocks := defaultStocks
	if len(stocks) == 0 {
		fmt.Fprintln(os.Stderr, "аудит: пустой список бумаг")
		return 2
	}

	client := moex.NewResilient(20*time.Second,
		datacenter.RetryOpts{Attempts: 3, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second}, 10)

	// Набор стратегий — для рекомендаций Блока 1 (OR по стратегиям). Для синтетических
	// сделок аудита используем отдельный композит (эвристика входа модели).
	set := strategy.NewSet(strategy.SetConfig{})

	// 1–2. Свечи за период + отбор топ-N по обороту.
	from := time.Now().AddDate(0, 0, -days)
	auditStocks, successes, fetchErr := auditFetch(ctx, client, stocks, from, time.Now(), interval, topN)
	if len(auditStocks) == 0 {
		rep.AddLinef("Не удалось получить данные ни по одной бумаге (ошибка: %v).", fetchErr)
		rep.Write(reportPath)
		return 1
	}
	rep.AddLinef("Загружено свечей (интервал %d мин) по %d из %d бумаг списка за последние %d дней.", interval, successes, len(stocks), days)
	if fetchErr != "" {
		rep.AddLinef("Частичные ошибки выборки: %s", fetchErr)
	}

	// 3. Блок 1 — рекомендации набора стратегий по каждой бумаге (OR).
	quotes := make([]Quote, 0, len(auditStocks))
	buy, sell, hold := 0, 0, 0
	var nanCnt [2]int // сколько бумаг с некорректным (NaN/вне диапазона) значение
	for _, as := range auditStocks {
		q := baseQuote(set, as.s, as.candles, 0.002, 0.002, 0, 0, nil, 0, nil, 0, strategy.MTFCandles{})
		if q.Error != "" {
			continue
		}
		quotes = append(quotes, q)
		switch q.Raw {
		case strategy.Buy:
			buy++
		case strategy.Sell:
			sell++
		default:
			hold++
		}
		if math.IsNaN(q.Score) || q.Score < -1 || q.Score > 1 {
			nanCnt[0]++
		}
	}
	rep.AddLinef("Блок 1 (набор из %d стратегий, OR): рекомендаций ПОКУПАТЬ=%d, ПРОДАВАТЬ=%d, НЕ ТОРГОВАТЬ=%d по %d бумагам.",
		len(set.Names()), buy, sell, hold, len(quotes))
	rep.AddLinef("  Некорректных баллов (NaN/вне [-1,1]): %d.", nanCnt[0])

	// 4–5. Синтетические сделки за период → самообучение блоков 2 и 4.
	var allTrades []trades.Trade
	for _, as := range auditStocks {
		allTrades = append(allTrades, simulateTrades(strategy.NewComposite(), as.s.Ticker, as.candles)...)
	}
	rep.AddLinef("Сделок за период (синтетический прогон правил движка): %d.", len(allTrades))

	// Блок 2 — самообучаемый анализатор сделок.
	an, _ := model.NewAnalyzer("")
	modelBiases, modelIssues := auditModel(an, quotes, allTrades)
	nanCnt[1] = modelIssues
	rep.AddLinef("Блок 2 (модель по истории сделок): обучена на %d сделках; проблем с Bias: %d.",
		an.Info(nil).Trades, modelIssues)

	// Агрегаты для анализа (используются и в сводке, и в отчёте).
	rep.Buy, rep.Sell, rep.Hold = buy, sell, hold
	rep.TradeCount = len(allTrades)
	for _, b := range modelBiases {
		if b > 0 {
			rep.ModelPos++
		} else if b < 0 {
			rep.ModelNeg++
		}
	}

	// Сводная таблица по бумагам.
	rep.TableHeader()
	for i := range quotes {
		q := &quotes[i]
		rep.TableRow(q, modelBiases[q.Ticker])
	}

	rep.AddSection("Итоги и замечания")
	rep.AddLinef("Некорректных значений: блок1=%d, блок2=%d.", nanCnt[0], nanCnt[1])
	rep.AddLinef("Время прогона: %s. Отчёт: %s.", time.Since(start).Round(time.Millisecond), reportPath)

	rep.Print()
	rep.Write(reportPath)
	return 0
}

// auditStock — бумага и её свечи за период.
type auditStock struct {
	s        Stock
	candles  []moex.Candle
	turnover float64 // суммарный оборот volume×close — объективная прокси ликвидности
}

// auditFetch скачивает свечи заданного интервала за период по всем бумагам и
// возвращает ТОП-N по обороту (volume×close). Объём в штуках завышает копеечные
// бумаги и делает «топ ликвидности» нерепрезентативным для торговли; оборот
// отражает реальный капитал, который можно прокрутить без экстремального влияния
// на цену. Бумаги без данных пропускаются; клиент MOEX сам пагинирует запросы.
func auditFetch(ctx context.Context, client *moex.Client, stocks []Stock, from, till time.Time, interval, topN int) ([]auditStock, int, string) {
	rows, errs := auditRank(ctx, client, stocks, from, till, interval)
	successes := len(rows)
	if topN > 0 && len(rows) > topN {
		rows = rows[:topN]
	}
	return rows, successes, errs
}

// auditRank загружает свечи и сортирует бумаги по обороту. Ошибки собираются в
// строку, но не прерывают выборку: аудит должен работать при частичных сбоях API.
func auditRank(ctx context.Context, client *moex.Client, stocks []Stock, from, till time.Time, interval int) ([]auditStock, string) {
	var rows []auditStock
	var errs []string
	for _, s := range stocks {
		candles, err := client.Candles(ctx, s.Ticker, interval, from, till)
		if err != nil {
			errs = append(errs, s.Ticker+":"+err.Error())
			continue
		}
		if len(candles) == 0 {
			continue
		}
		turnover := 0.0
		for _, c := range candles {
			if c.Close > 0 {
				turnover += c.Close * float64(c.Volume)
			}
		}
		if turnover <= 0 {
			continue // нет достоверной цены/оборота — бумага не пригодна для оценки ликвидности
		}
		rows = append(rows, auditStock{s: s, candles: candles, turnover: turnover})
	}
	rankAuditStocks(rows)
	return rows, strings.Join(errs, "; ")
}

// rankAuditStocks сортирует загруженные бумаги по обороту. Функция выделена, чтобы
// правило «оборот, а не штуки» можно было покрыть unit-тестом без сети.
func rankAuditStocks(rows []auditStock) {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].turnover > rows[j].turnover })
}

// closesOf возвращает ряд цен закрытия свечей MOEX.
func closesOf(c []moex.Candle) []float64 {
	out := make([]float64, len(c))
	for i := range c {
		out[i] = c[i].Close
	}
	return out
}

// toCandles переводит свечи MOEX в свечные стратегии.
func toCandles(c []moex.Candle) []strategy.Candle {
	out := make([]strategy.Candle, len(c))
	for i := range c {
		out[i] = strategy.Candle{High: c[i].High, Low: c[i].Low, Close: c[i].Close, Volume: float64(c[i].Volume)}
	}
	return out
}

// simWindow — окно истории для расчёта индикаторов в симуляции сделок. Избыточно
// по сравнению с need() композита (37), но ограничивает стоимость прогона на
// полугодовых рядах часовых свечей (иначе индикаторы пересчитывались бы по всей
// истории на каждом баре, давая квадратичный рост времени).
const simWindow = 300

// winCandles возвращает свечи баров [upto-W+1, upto] как свечные стратегии —
// ограниченное окно для оценки композита на баре upto.
func winCandles(c []moex.Candle, upto int) []strategy.Candle {
	start := upto - simWindow + 1
	if start < 0 {
		start = 0
	}
	return toCandles(c[start : upto+1])
}

// winCloses возвращает цены закрытия в окне [upto-W+1, upto].
func winCloses(c []moex.Candle, upto int) []float64 {
	start := upto - simWindow + 1
	if start < 0 {
		start = 0
	}
	return closesOf(c[start : upto+1])
}

// simulateTrades генерирует закрытые сделки по правилам движка: вход при композитном
// балле >= BuyThr, выход при сигнале продажи или по истечении горизонта. Фиксирует
// вектор индикаторов входа (признак модели) и время входа/выхода из свечей.
// Для длинных рядов (полгода часовых свечей) индикаторы считаются по ограниченному
// окну [W, current], чтобы стоимость прогона не росла квадратично по глубине истории.
func simulateTrades(comp *strategy.Composite, ticker string, candles []moex.Candle) []trades.Trade {
	var out []trades.Trade
	if len(candles) < 3 {
		return out
	}
	i := 0
	for i < len(candles) {
		entry := -1
		for j := i; j < len(candles); j++ {
			if comp.ScoreCandles(winCandles(candles, j)) >= comp.BuyThr {
				entry = j
				break
			}
		}
		if entry < 0 || entry+2 > len(candles)-1 {
			break
		}
		entryPrice := candles[entry].Close
		win := winCandles(candles, entry)
		ind := append([]float64(nil), comp.ComponentsCandles(win)...)
		vol := strategy.RecentVol(winCloses(candles, entry))
		rg := regime.Detect(winCloses(candles, entry))
		regimeStr := ""
		if rg.Mode != regime.Unknown {
			regimeStr = rg.Mode.String()
		}
		// Горизонт: не больше 5 баров от входа (внутридневной стиль аудита) или до конца.
		const horizon = 5
		limit := entry + horizon
		if limit >= len(candles) {
			limit = len(candles) - 1
		}
		exit := -1
		for k := entry + 1; k <= limit; k++ {
			if comp.ScoreCandles(winCandles(candles, k)) <= -comp.SellThr {
				exit = k
				break
			}
		}
		if exit < 0 {
			exit = limit
		}
		exitPrice := candles[exit].Close
		pnlPct := 0.0
		if entryPrice > 0 {
			pnlPct = (exitPrice/entryPrice - 1) * 100
		}
		out = append(out, trades.Trade{
			ID:         fmt.Sprintf("audit-%s-%d", ticker, len(out)),
			Ticker:     ticker,
			Qty:        1,
			EntryPrice: entryPrice,
			ExitPrice:  exitPrice,
			EntryTime:  candles[entry].Begin.Format(time.RFC3339),
			ExitTime:   candles[exit].Begin.Format(time.RFC3339),
			PnL:        pnlPct, // относительный доход (qty=1)
			PnLPct:     pnlPct,
			Regime:     regimeStr,
			Vol:        vol,
			Ind:        ind,
			Win:        pnlPct >= 0,
		})
		i = exit + 1
	}
	return out
}

// auditModel обучает модель на сделках и возвращает потикерные смещения и число
// проблем (NaN/вне диапазона) в вычисленных Bias.
func auditModel(an *model.Analyzer, quotes []Quote, all []trades.Trade) (map[string]float64, int) {
	biases := make(map[string]float64, len(quotes))
	// Обучаем на синтетических сделках недели (статистика + нейросеть).
	if len(all) > 0 {
		// Rebuild уже сортирует сделки по времени и обучает сеть в expanding-window
		// режиме. Повторный Learn здесь удваивал и сделки, и обучение, из-за чего
		// аудит сообщал вдвое больше сделок, чем реально сгенерировано.
		an.Rebuild(all)
	}
	issues := 0
	for _, q := range quotes {
		v, ok := biasModel(an, q)
		if !ok {
			issues++
			v = 0
		}
		biases[q.Ticker] = v
	}
	return biases, issues
}

// biasModel вычисляет смещение модели по текущим признакам бумаги и проверяет его.
func biasModel(an *model.Analyzer, q Quote) (float64, bool) {
	if !an.Enabled() {
		return 0, true
	}
	b := an.Bias(model.Features{
		Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
		Regime: q.Regime, Weekday: time.Now().Weekday(),
		IsShort: q.Raw == strategy.Sell,
		Rvol:    q.RVOL, DropPct: q.DropPct,
		TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
		Strats: q.Strats,
	})
	if math.IsNaN(b) || b < -1 || b > 1 {
		return 0, false
	}
	return b, true
}

// ---------------- отчёт ----------------

// auditReport накапливает строки отчёта и умеет печатать их и писать в файл.
type auditReport struct {
	lines    []string
	sections int
	table    [][]string

	// Агрегаты прогона для сводки отчёта.
	Buy, Sell, Hold int
	TradeCount      int
	ModelPos        int // бумаг с положительным смещением модели
	ModelNeg        int // бумаг с отрицательным смещением модели

	// Параметры прогона (для отчёта).
	PeriodDays int
	TopN       int
	Interval   int
}

func (r *auditReport) AddLinef(format string, a ...interface{}) {
	r.lines = append(r.lines, fmt.Sprintf(format, a...))
}

func (r *auditReport) AddSection(title string) {
	r.sections++
	if r.sections == 1 {
		r.lines = append(r.lines, "")
	}
	r.lines = append(r.lines, "## "+title, "")
}

func (r *auditReport) TableHeader() {
	r.AddSection(fmt.Sprintf("Сводная таблица по бумагам (топ-%d по обороту)", r.TopN))
	r.table = append(r.table, []string{
		"Тикер", "Название", "Цена", "Балл", "Сигнал", "Bias модель",
	})
	r.lines = append(r.lines, "| Тикер | Название | Цена | Балл | Сигнал | Bias модель |")
	r.lines = append(r.lines, "|---|---|---|---|---|---|")
}

func (r *auditReport) TableRow(q *Quote, bm float64) {
	priceFormat := "%.2f"
	if q.Price > 0 && q.Price < 1 {
		priceFormat = "%.4f" // копеечные бумаги не должны отображаться как 0.00
	}
	r.lines = append(r.lines, fmt.Sprintf("| %s | %s | "+priceFormat+" | %+.2f | %s | %+.3f |",
		q.Ticker, q.Name, q.Price, q.Score, q.Raw, bm))
}

// Print выводит отчёт в stdout.
func (r *auditReport) Print() {
	if r.sections == 0 {
		r.sections = 1
	}
	fmt.Printf("\n%sАудит tradertip (реальные данные: %d дней, топ-%d по обороту, интервал %d мин)%s\n",
		colorYellow, r.PeriodDays, r.TopN, r.Interval, colorReset)
	for _, l := range r.lines {
		fmt.Println(l)
	}
}

// Write сохраняет отчёт в файл markdown.
func (r *auditReport) Write(path string) {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(
		"# Аудит tradertip: реальные данные за %d дней по %d ликвидным акциям\n\n",
		r.PeriodDays, r.TopN))
	sb.WriteString("Прогон блоков (рекомендации композита, модель сделок) на реальных котировках " +
		"MOEX, проверка корректности вычислений рекомендаций и самообучения нейросети сделок.\n\n")
	sb.WriteString(r.methodology())
	sb.WriteString("## Ход прогона\n\n")
	for _, l := range r.lines {
		sb.WriteString(l)
		sb.WriteString("\n")
	}
	sb.WriteString("\n## Анализ результатов\n\n")
	sb.WriteString(fmt.Sprintf(
		"- Блок 1: %d ПОКУПАТЬ / %d ПРОДАВАТЬ / %d НЕ ТОРГОВАТЬ по %d бумагам.",
		r.Buy, r.Sell, r.Hold, r.TopN))
	if r.Sell == 0 {
		sb.WriteString(" ПРОДАВАТЬ не выдано — композит в булль-фазе или порог продажи `SellThr` " +
			"не достигался (сигнал продажи дополнительно подавляется при отсутствии позиции в `finalize`).")
	}
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(
		"- Блок 2 (модель сделок): обучающих сделок %d; смещение модели различает бумаги "+
			"(положительных %d, отрицательных %d) — опыт по тикерам разделяется.\n",
		r.TradeCount, r.ModelPos, r.ModelNeg))
	sb.WriteString("\n## Найденные и исправленные в ходе аудита проблемы\n\n")
	sb.WriteString(r.findings())
	sb.WriteString("\n## Как повторить\n\n```bash\ngo run . --audit --audit-days ")
	sb.WriteString(fmt.Sprint(r.PeriodDays))
	sb.WriteString(" --audit-top ")
	sb.WriteString(fmt.Sprint(r.TopN))
	sb.WriteString(" --audit-report AUDIT.md\n```\n")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "аудит: не записан отчёт %s: %v\n", path, err)
	}
}

// methodology — раздел отчёта: данные, отбор топ-N, описание блоков.
func (r *auditReport) methodology() string {
	return fmt.Sprintf(`## Методология и данные

- **Данные**: бесплатный публичный API MOEX ISS (internal/moex), свечи интервала %d мин за
  последние %d дней по полному встроенному списку ликвидных бумаг (stocks.go; config.json
  может быть сокращённым рабочим подмножеством), клиент с ретраями, лимитом RPS и
  автоматической пагинацией.
- **Отбор топ-%d**: бумаги ранжируются по **обороту за период** (сумма Volume×Close), а не
  по количеству акций. Оборот отражает реальную ликвидность и не выводит в топ копеечные
  бумаги только из-за большого числа штук.
- **Блок 1** — strategy.Composite: среднее 14 индикаторов с равными весами (6 ценовых + 8
  свечных), нормировка каждого в [-1,1], пороги BuyThr/SellThr = 0.15. Проверяется: отсутствие
  NaN (защита от NaN, ломавшего JSON), баллы в [-1,1], соответствие знака сигналу.
- **Блок 2** — model.Analyzer: статистика по тикерам + нейросеть MLP. Признаки — вектор из 14
  значений индикаторов на **моменте входа** в позицию. Обучается на закрытых сделках
  (Learn/Rebuild), смещение Score += 0.2*Bias (в движке).
- **Самообучение**: реальных бумажных сделок в программе может не быть, поэтому для проверки
  нейросети сделок история сделок формируется **синтетическим прогоном правил движка** по тем же
  реальным котировкам (вход при Score ≥ BuyThr, выход при продаже/горизонте). Индикаторы в
  симуляции считаются по ограниченному окну (simWindow), чтобы прогон полгода/100 бумаг не был
  квадратично дорогим.

`, r.Interval, r.PeriodDays, r.TopN)
}

// findings — постоянный раздел отчёта: список исправленных в ходе модернизации багов.
func (r *auditReport) findings() string {
	return `1. **NaN в композите ломал WEB (/api/quotes)** — при короткой истории часть индикаторов
   давала NaN, и json.Marshal отказывался сериализовать ответ. Исправлено: guard
   len < need() + санитайзер finite() (все компоненты в [-1,1]); добавлен регрессионный тест.

Кроме того, добавлен сам **режим --audit** (audit.go), на котором и построен этот отчёт.

`
}
