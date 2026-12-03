// Command tradertip — консольное приложение, которое в реальном времени
// рассчитывает и показывает рекомендации по торговле акциями российского рынка
// (по списку бумаг, по умолчанию — встроенный список ликвидных компаний) на основе технических
// индикаторов.
//
// Данные берутся из бесплатного публичного API Московской биржи (MOEX ISS),
// поэтому приложение работает без регистрации и платных ключей.
//
// Опционально можно включить автоторговлю через API Т-Инвестиций (--trade):
// приложение выполняет заявки по сигналам стратегии и мониторит позиции по всем
// бумагам из списка. Заявки по сигналам выставляются автоматически (--execute auto —
// режим по умолчанию). Для ручного подтверждения каждой заявки в веб-интерфейсе
// используйте --execute manual (или переключатель режима в UI).
//
// Примеры запуска:
//
//	go run . --web                                // дашборд по списку акций
//	go run . --web --trade --broker tinkoff --sandbox // виртуальная торговля у брокера
//	go run . --web --trade --broker tinkoff --live   // реальный брокерский счёт
//	go run . --backtest                           // бэктест по всем бумагам списка
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/broker"
	"tradertip/internal/console"
	"tradertip/internal/datacenter"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/pairs"
	"tradertip/internal/proactive"
	"tradertip/internal/replay"
	"tradertip/internal/risk"
	"tradertip/internal/runtimelease"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
	"tradertip/internal/tunehist"
)

const (
	// ANSI-цвета для сигналов и стартовой конфигурации — единая палитра OpenCode
	// из пакета internal/console (256 цветов: приглушённые серые + бронзовый акцент).
	colorGreen   = console.Green
	colorRed     = console.Red
	colorYellow  = console.Yellow
	colorBlue    = "\033[38;5;110m"
	colorMagenta = "\033[38;5;176m"
	colorCyan    = console.Cyan
	colorDim     = console.Faint
	colorBold    = console.Bold
	colorReset   = console.Reset

	// Семантические (карточки стартовой конфигурации, метки, статусы).
	colorMuted  = console.Muted  // тусклый серый текст (метки, пути)
	colorText   = console.Text   // основной текст значений
	colorAccent = console.Accent // акцент (заголовки секций, бренд-бар)
	colorGood   = console.Green  // включено/позитивно
	colorWarn   = console.Yellow // частично/предупреждение
	colorBad    = console.Red    // критично
)

// cfgRow — строка цветной таблицы параметров запуска: метка, значение и ANSI-цвет значения
// (пустой — обычный цвет). Метки не красятся — по ним идёт выравнивание колонки.
type cfgRow struct {
	label string
	val   string
	color string
}

// cfgBool — подпись значения-переключателя в стиле Claude Code: «вкл» зелёным, «выкл» серым.
func cfgBool(on bool) string {
	if on {
		return colorGood + "вкл" + colorReset
	}
	return colorMuted + "выкл" + colorReset
}

// printCfg печатает одну карточку параметров в стиле Claude Code: открытая аккуратная
// рамка `┌─ … │ … └─`, заголовок приглушённым акцентом, строки колонкой «метка → значение»
// с выравниванием по самой длинной метке. Значения раскрашены приглушённо (зелёный —
// включено, серый — выключено/пути, жёлтый — частично/предупреждение, обычный — числа).
func printCfg(title string, rows []cfgRow) {
	kvs := make([]console.KVRow, 0, len(rows))
	for i := range rows {
		r := rows[i]
		col := r.color
		if col != "" && !strings.HasPrefix(col, "\033") {
			col = clr(col) // семантическое имя ("good"/"muted"/…) → ANSI
		}
		kvs = append(kvs, console.KVRow{Key: r.label, Val: r.val, Color: col})
	}
	console.Card(title, kvs)
}

// onColor — приглушённая раскраска значения по условию: включено — зелёный, иначе серый.
func onColor(on bool) string {
	if on {
		return colorGood
	}
	return colorMuted
}

// clr — сокращение для семантических имён цвета карточки конфигурации: "good"|"warn"|
// "bad"|"muted"|"accent" → ANSI-код (иначе — обычный текст).
// pctColor — цвет числового процента по знаку (значение уже в процентах).
func pctColor(v float64) string {
	switch {
	case v > 0:
		return console.Green
	case v < 0:
		return console.Red
	}
	return colorMuted
}

// warnIfPos — цвет значения, где любое положительное — плохо (проценты слива).
func warnIfPos(v float64) string {
	if v > 50 {
		return console.Red
	}
	if v > 0 {
		return console.Yellow
	}
	return console.Green
}

// posNegColor — цвет доли «X из Y» (доля положительных окон).
func posNegColor(x, y float64) string {
	if y > 0 && x/y >= 0.75 {
		return console.Green
	}
	if y > 0 && x/y >= 0.5 {
		return console.Yellow
	}
	return console.Red
}

func clr(name string) string {
	switch name {
	case "good":
		return colorGood
	case "warn":
		return colorWarn
	case "bad":
		return colorBad
	case "muted":
		return colorMuted
	case "accent":
		return colorAccent
	}
	return ""
}

// tuneGateLadder — разбор --tune-gates: "all" → все ступени, "" → пустая лестница
// (прежнее поведение), иначе — перечисленные имена (неизвестные пишутся в лог).
func tuneGateLadder(spec string, logf func(string, ...any)) []string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil
	}
	if strings.EqualFold(spec, "all") {
		return tune.GateRungNames()
	}
	var names []string
	known := map[string]bool{}
	for _, n := range tune.GateRungNames() {
		known[n] = true
	}
	for _, part := range strings.Split(spec, ",") {
		n := strings.TrimSpace(part)
		if n == "" {
			continue
		}
		if !known[n] {
			logf("[auto-tune] --tune-gates: неизвестная ступень %q (пропущена; см. --help)", n)
			continue
		}
		names = append(names, n)
	}
	return names
}

// tuneNightLoop — фоновый контур 2 (этап 5): ночью по МСК, не чаще раза в
// сутки, гоняет координатный спуск по свежим сделкам и предлагает прошедшего
// walk-forward гейт кандидата на shadow-канарейку. Никогда не блокирует
// торговый цикл: собственная горутина, тяжёлая часть — чтение enriched-архива
// и фильтрация сделок (доли секунды).
func tuneNightLoop(ctx context.Context, dataDir string, tp *tune.LiveProvider, bases tune.Bases) {
	const nightFrom, nightTo = 0, 5 // окно ночи МСК [00:00..05:00)
	var lastRun time.Time
	metaNights := 0
	tk := time.NewTicker(30 * time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		if tp.Mode() != tune.ModeApply {
			continue // режим off/observe — ночной подбор не запускается
		}
		msk := time.Now().In(risk.MSK)
		if msk.Hour() < nightFrom || msk.Hour() >= nightTo {
			continue
		}
		if !lastRun.IsZero() && time.Since(lastRun) < 20*time.Hour {
			continue
		}
		lastRun = time.Now()
		all, err := tune.LoadEnriched(dataDir)
		if err != nil {
			// Архива может не быть (движок только после --tune-enrich) — не ошибка цикла.
			log.Printf("[tune-night] enriched-архив недоступен (%v) — ночь пропущена", err)
			continue
		}
		// Экономика адаптера (4.2) и decay/kill-switch (4.4) — каждую ночь.
		econ := tp.CheckEconomics(all, time.Now())
		for i, w := range econ.Windows {
			log.Printf("[tune-night] экономика окно %d (%s…%s): вклад %+.0f₽, блокировано %d (из них прибыльных %d)",
				i+1, w.From, w.To, w.Contribution, w.BlockedN, w.BlockedWinners)
		}
		if econ.Action != "" {
			log.Printf("[tune-night] экономика: %s; %s (диагностика не меняет профиль)", econ.Action, econ.Reason)
		}
		if msg := tp.CheckDecay(time.Now()); msg != "" {
			log.Printf("[tune-night] %s — требуется внимание пользователя", msg)
		}
		// Оффлайн-ожидание PF для следующей сверки decay: метрики дефолтного профиля
		// на свежих данных (реплей нулевых порогов по архиву).
		baseCand := tune.NightSweepIdentity(all, bases)
		log.Printf("[tune-night] диагностическая база: N=%d PF=%.2f data=%s; не используется как независимое ожидание для kill-switch", baseCand.Cand.N, baseCand.Cand.PF, baseCand.Evidence.DataSHA256)
		// Ежедневный отчёт самоокупаемости (4.5).
		log.Print(tp.DailyReport(time.Now()))
		// Метанаблюдатель (этап 7): раз в 7 ночных прогонов — еженедельная сводка.
		metaNights++
		if metaNights >= 7 {
			metaNights = 0
			rep := tune.MetaObserve(all, bases, tp.SnapshotTable(), filepath.Join(dataDir, "tune", "param_journal.jsonl"), time.Now())
			var mb strings.Builder
			tune.PrintMeta(rep, &mb)
			for _, line := range strings.Split(strings.TrimRight(mb.String(), "\n"), "\n") {
				log.Printf("[meta] %s", line)
			}
		}

		cand := tune.NightSweep(all, bases, tune.DefaultSweepGrid, 3)
		if path, err := tune.SaveNightDiagnostic(dataDir, cand); err != nil {
			log.Printf("[tune-night] diagnostic persistence failed: %v; candidate not proposed", err)
			continue
		} else {
			log.Printf("[tune-night] diagnostic saved: %s", path)
		}
		if !cand.WFOk {
			log.Printf("[tune-night] кандидат отклонён walk-forward: %s", cand.String(bases))
			continue
		}
		if err := tp.ProposeCandidate(cand, time.Now()); err != nil {
			log.Printf("[tune-night] кандидат не предложен: %v", err)
			continue
		}
		log.Printf("[tune-night] диагностическое наблюдение кандидата (%d завершённых торг. дней), без автоприменения: %s", tune.ShadowDays, cand.String(bases))
	}
}

// startTunePurgeStale — фоновая чистка устаревших запретов контура 1 при старте
// программы (13.10.2026, решение пользователя): бандит, ужесточавший ячейки на
// статистике прошлой эпохи, оставляет запертыми уже прибыльные контексты, а
// спуск в observe и мораторий фазы 5 старые запреты не снимают. Свежие
// (< суток) ужесточения чистка не трогает; критерии — в tune.PurgeStale.
// Горутина ничего не блокирует: результат — в журнал параметров (source "purge")
// и на страницу /auto-tune; при нечего чистить — тихо.
func startTunePurgeStale(tp *tune.LiveProvider) {
	go func() {
		tp.PurgeStale(time.Now())
		if review := tp.SnapshotTable().PolicyReview; review != nil && review.Source == "purge" {
			log.Printf("[auto-tune] исследование устаревших запретов: кандидат %s; ошибка %s; действующие ограничения сохранены", review.ID, review.Error)
		}
	}()
}

func applicationSignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

var errGUIUnavailable = errors.New("графическая оболочка не включена в эту сборку: соберите с -tags gui")

func main() {
	if code := runTraderTip(); code != 0 {
		os.Exit(code)
	}
}

func runTraderTip() (exitCode int) {
	if len(os.Args) > 1 && os.Args[1] == "--dashboard-preview" {
		ctx, stop := applicationSignalContext()
		defer stop()
		if err := runDashboardPreview(ctx, os.Args[2:], os.Stderr); err != nil && err != flag.ErrHelp {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--portfolio-release" {
		if err := runPortfolioRelease(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--collect-entry-orders" {
		ctx, stop := applicationSignalContext()
		defer stop()
		if err := runCollectEntryOrders(ctx, os.Args[2:], os.Stdout, os.Stderr); err != nil && err != flag.ErrHelp {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--accounting-journal-check" {
		if err := runAccountingOriginalCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--adaptive-journal-check" {
		if err := runAdaptiveSourceCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--runtime-chain-check" {
		if err := runRuntimeChainCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--research-basket-task" {
		if err := runResearchBasketTask(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--engine-checkpoint-check" {
		if err := runEngineCheckpointCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--entry-preflight-check" {
		if err := runEntryPreflightCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--execution-control-audit-check" {
		if err := runExecutionControlAuditCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--audit-parameters-check" {
		if err := runDecisionParameterAuditCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--decision-parameters-check" {
		if err := runDecisionParametersCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--proactive-runtime-check" {
		if e := runProactiveRuntimeCheck(os.Args[2:], os.Stdout, os.Stderr); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--ai2-runtime-check" {
		if err := runAI2RuntimeCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--forecast-buffer-check" {
		if err := runForecastBufferCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--decision-schema" {
		if err := describeDecisionSchema(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--platform-component-check" {
		if err := runPlatformComponentCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--behavior-source-check" {
		if err := runBehaviorSourceCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--behavior-decision-check" {
		if err := runBehaviorDecisionCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--orb-observation-check" {
		if err := runSandboxORBObservationCheck(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--research-console" {
		if err := runResearchConsole(os.Args[2:], os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	interval := flag.Int("interval", 5, "интервал свечи в минутах (1-5-10 — внутридневной, 60 — часовой, 1440 — дневной). МОЕХ нативно отдаёт 1/10/60/1440; 5-мин и другие внутридневные агрегируются из 1-минутных")
	refresh := flag.Int("refresh", 5, "период опроса в секундах (пересчёт рекомендаций)")
	daysBack := flag.Int("history", 1, "сколько дней назад начинать загрузку свечей")
	backtestFlag := flag.Bool("backtest", false, "прогнать бэктест по загруженным свечам и показать метрики")
	webFlag := flag.Bool("web", false, "запустить web-дашборд для списка акций")
	guiFlag := flag.Bool("gui", false, "графическая оболочка: нативное окно с дашбордом (сборка с -tags gui)")
	addr := flag.String("addr", "127.0.0.1:8080", "адрес HTTP-сервера дашборда")
	researchRoot := flag.String("research-root", ".", "каталог TraderTip с опубликованными отчётами для страницы лаборатории")
	sandboxObservers := flag.Bool("sandbox-research-observers", false, "вести исследования ИИ и опыта сделок для веб-панели песочницы независимо от подключения их к движку")
	configPath := flag.String("config", "config.json", "путь к JSON-конфигу списка акций (отсутствует → встроенный список)")
	riskConfigPath := flag.String("risk-config", defaultRiskConfigPath, "JSON-конфиг лимитов риска; затем --profile и явные CLI-параметры; пусто — встроенные значения")
	showRiskConfig := flag.Bool("show-risk-config", false, "показать итоговые параметры риска и завершиться без брокера, ключей и торговли")
	buyBuffer := flag.Float64("buy-buffer", 0.0001, "запас выше рынка для цены покупки — маркетибельная лимитка (доля, напр. 0.002 = 0.2%)")
	sellBuffer := flag.Float64("sell-buffer", 0.0001, "запас ниже рынка для цены продажи (доля)")
	portfolioPath := flag.String("portfolio", "", "путь к кэшу брокерского портфеля (пусто → data/<аккаунт>/broker_portfolio.json)")

	brokerKind := flag.String("broker", "tinkoff", "брокер: tinkoff (по умолчанию песочница; локальный PAPER удалён)")
	dataSource := flag.String("data-source", "auto", "источник рыночных данных (свечи для индикаторов): moex | tinkoff | raw | auto (по умолч. auto: Т-Инвестиции на реальном счёте, иначе MOEX; raw — локальные бары ИИ-модуля из --raw-dir, офлайн-бэктесты)")
	candleVolumeConfig := flag.String("candle-volume-config", "", "явная конфигурация нормализации объёмов и квитанций только для Sandbox")
	rawDir := flag.String("raw-dir", "ai_strategy_data/raw", "каталог локального хранилища 1-минутных баров ИИ-модуля для --data-source raw")
	token := flag.String("token", "", "API-токен Т-Инвестиций (приоритет над файлом)")
	tokenFile := flag.String("token-file", "token", "путь к локальному файлу с API-токеном Т-Инвестиций")
	account := flag.String("account", "", "идентификатор счёта Т-Инвестиций (пусто → авто-выбор/новый в песочнице)")
	dashboardLockFD := flag.Int("dashboard-lock-fd", 0, "дескриптор блокировки счёта от запускателя панели")
	sandbox := flag.Bool("sandbox", true, "работать с песочницей Т-Инвестиций (виртуальные деньги)")
	live := flag.Bool("live", false, "боевой контур Т-Инвестиций (реальные заявки)")
	liveCapital := flag.Float64("live-capital-limit", 0, "явный предел общей экспозиции LIVE в рублях; по умолчанию реальные заявки запрещены")
	liveConfirm := flag.Bool("live-confirm", false, "явное подтверждение боевого реального счёта; без этого флага --live отклоняется")
	tradeFlag := flag.Bool("trade", false, "включить автоторговлю")
	debugFlag := flag.Bool("debug", false, "подробный лог: попытки создания заявок и детали расчётов")
	executeMode := flag.String("execute", "auto", "режим исполнения рекомендаций: auto (автоматически) | manual (вручную входы и сигнальные выходы; срочные защиты автоматически)")
	cooldown := flag.Duration("cooldown", 10*time.Minute, "интервал повторной покупки по одной бумаге")
	takeProfit := flag.Bool("takeprofit", true, "продавать также при достижении целевой цены")
	maxShare := flag.Float64("max-share", 0.005, "максимальная доля капитала на одну заявку (вход/докупку)")
	shortFlag := flag.Bool("short", false, "разрешить маржинальную торговлю/шорты: открывать короткую позицию по сильной рекомендации продажи без бумаги (в т.ч. бэктест)")
	livePriceFlag := flag.Bool("live-price", true, "при выставлении заявки дотаскивать лимитную цену до живой биржевой котировки (best ask/bid), если расчётная цена из свечей не пересекает спред; при недоступности L1 — расчётная цена")
	maxOrderErrors := flag.Int("max-order-errors", 3, "после скольких подряд идущих ошибок размещения заявок брокером приостановить новые входы (0 — выключить)")
	orderErrorCooldown := flag.Duration("order-error-cooldown", 5*time.Minute, "через сколько пауза входов (из-за max-order-errors) снимется сама и движок попробует входить снова (0 — держать паузу до первой успешной заявки)")
	shortLeverage := flag.Float64("short-leverage", 1.0, "плечо при открытии шорта (маржа = notional/плечо)")
	figiCache := flag.String("figi-cache", "", "файл кэша FIGI (пусто → data/<аккаунт>/figi_cache.json; '' явно — без кэша)")
	instrumentMetadataMaxAge := flag.Duration("instrument-metadata-max-age", broker.DefaultInstrumentMetadataMaxAge, "максимальный возраст справочника лотов и шага цены; перед отправкой заявки справочник проверяется заново")
	journalPath := flag.String("journal", "", "файл журнала автоторговли (пусто → data/<аккаунт>/journal.json; '' явно — только в памяти)")

	// 🔁 Адаптивная обратная связь (рефлексия): по исходам закрытых сделок урезать
	// размер входа после серии убытков и блокировать устойчиво убыточные бумаги.
	adaptiveFlag := flag.Bool("adaptive", true, "включить адаптивную обратную связь (самоанализ: анти-мартингейл по серии убытков + блокировка убыточных тикеров)")
	advStreak := flag.Int("adv-streak", 2, "после скольких подряд убыточных сделок входить мельче (0 — только блокировка)")
	advScale := flag.Float64("adv-scale", 0.7, "множитель размера входа при активной серии убытков")
	advBlockWR := flag.Float64("adv-block-wr", 0.30, "блокировать тикер, если его Win Rate ниже этого значения (05.10.2026: 0.4 → 0.30 — блокировка только явно проигрышных бумаг; 0 — выключено)")
	advMinTrades := flag.Int("adv-min-trades", 7, "мин. число УБЫТОЧНЫХ закрытых сделок тикера, чтобы блокировать его как устойчиво убыточный (05.10.2026: 5 → 7 — больше доказательств до блокировки; лимит считается по сливам, а не по общему числу сделок)")
	advTrialScore := flag.Float64("adv-trial-score", 0.8, "пробный вход при блокировке: сильный сетап с баллом ≥ порога допускается урезанным размером (--adv-trial-size), чтобы адаптация получила доказательства и по сильным сигналам (0 — блокировать всегда)")
	advTrialSize := flag.Float64("adv-trial-size", 0.25, "доля обычного размера пробного входа при блокировке тикера адаптацией (0.25 = четверть)")

	// 📈 Аналитика и самообучаемый анализатор.
	dataDir := flag.String("data", "data", "каталог хранения закрытых сделок (data/ГГГГ/ММ/ДД.json)")
	brokerEvidence := flag.Bool("broker-evidence", true, "сохранять сырые операции, комиссии и снимки счёта при подключении брокера: только чтение, каждые 15 минут, окно 7 дней")
	collectEvidence := flag.Bool("collect-broker-evidence", false, "однократно сохранить историю операций и снимки брокера без торгового движка; несовместимо с --trade")
	evidenceFrom := flag.String("evidence-from", "", "начало запрашиваемой истории RFC3339 с часовым поясом, для --collect-broker-evidence")
	evidenceTo := flag.String("evidence-to", "", "конец запрашиваемой истории RFC3339; один запрос охватывает не более 31 дня")
	modelFlag := flag.Bool("model", true, "исследовать опыт сделок; брокерские входы требуют независимого выпуска полного профиля")

	// 🔒 Блок рисков.
	riskPerTrade := flag.Float64("risk-per-trade", 0.008, "риск на сделку, доля капитала (0.01 => 1% при стопе)")
	riskMaxPosShare := flag.Float64("risk-max-pos-share", 0.05, "лимит суммы сделки по акции, доля общего депозита")
	riskMaxShortShare := flag.Float64("risk-max-short-share", 0.05, "лимит номинала шорт-позиции по акции, доля общего депозита; 0 — без отдельного лимита концентрации")
	riskUseVolStop := flag.Bool("risk-use-vol-stop", true, "стоп/тейк из волатильности вместо фикс. процентов")
	riskStopPct := flag.Float64("risk-stop-pct", 0.01, "стоп-лосс, доля цены (если не волатильный)")
	riskTakePct := flag.Float64("risk-take-pct", 0.15, "тейк-профит, доля цены (если не волатильный)")
	riskMaxDaily := flag.Float64("risk-max-daily-loss", 0.02, "дневная просадка, при которой робот останавливается (блокирует новые входы, не трогая открытые позиции)")
	riskMaxDrawdown := flag.Float64("risk-max-drawdown", 0, "предел просадки от сохранённого пика капитала; 0 — не задан, LIVE запрещён; срабатывание требует отдельной сверки")
	maxEntryAttempts := flag.Int("max-entry-attempts-day", 0, "лимит попыток входа на весь счёт за день МСК, включая отказы брокера; 0 — не задан, LIVE запрещён")
	minEntryInterval := flag.Duration("min-entry-interval", 0, "минимальный интервал между попытками входа на всём счёте; 0 — не задан, LIVE запрещён")
	tradeOnGap := flag.Bool("trade-on-gap", false, "разрешить вход вне торговых часов")
	blackoutFile := flag.String("blackout-dates", "", "файл «чёрных» дат (строки YYYY-MM-DD): не открывать новые позиции")

	// 📊 Блок исполнения (комиссии/спред/скольжение).
	commissionPct := flag.Float64("commission", 0.0005, "комиссия брокера, доля от суммы (0.0005 => 0.05%)")
	spreadPct := flag.Float64("spread", 0.0005, "половина спреда, доля цены")
	slippagePct := flag.Float64("slippage", 0.0005, "проскальзывание, доля цены")

	// 🌊 Блок адаптации.
	regimeFlag := flag.Bool("regime", true, "учитывать режим рынка (тренд/боковик/волатильность)")
	// 🛑 Качество входов: не открывать новые позиции в «боковике» (режим рынка с
	// минимальной направленностью — там входы чаще всего сливаются шумом и спредом).
	avoidSideways := flag.Bool("avoid-sideways", true, "не входить в новых лонг/шорт при режиме рынка «боковик» (режим РАСПОЗНАЁТСЯ по котировке)")
	// Мягкий режим-фильтр «боковика» — опция (по умолч. ВЫКЛЮЧЕН, т.к. в наборе есть
	// профильная стратегия покупки в боковике — см. channel.go). Когда входы в боковике
	// разрешены (avoid-sideways=false), старый фильтр резал размер входа в RangeFactor раз
	// и требовал балл не ниже RangeMinScore; теперь это не мешает боковик-стратегии.
	// Мягкий режим-фильтр «боковика» (вкл. по умолч.): в режиме «боковик» контртрендовые
	// входы (которые остаются разрешёнными после sideways-trend-veto) режутся по размеру в
	// RangeFactor раз и требуют балл не ниже RangeMinScore. По живым данным боковик убыточен.
	rangeGuard := flag.Bool("range-guard", true, "в режиме «боковик» резать размер входа и требовать выше порог балла")
	rangeFactor := flag.Float64("range-factor", 0.4, "множитель размера входа в режиме «боковик» (0.4 = 40 %); 0 — не входить вовсе")
	rangeMinScore := flag.Float64("range-min-score", 0.50, "повышенный порог балла композита для входа в режиме «боковик» (0 — не повышать)")
	aiEarlyEntry := flag.Float64("ai-early-entry", 0.5, "ранний вход «перед ростом» по сильному сигналу ИИ-модуля — доля размера (0.5 = 50 %; 0 — выключено): когда победитель набора — «ИИ-модуль» с BUY уверенности ≥0.9, вход проходит гейты боковика (--avoid-sideways/--range-guard), конфликт-вето (--conflict-thr), тренд/HTF-фильтры, моментум-гейт, RVOL/«слабый вход» и утренний гейт — рост часто начинается до подтверждения трендом/объёмом (SBER 01.10: ИИ BUY 100% в 10:57 при 273.89 в боковике → +1.1% к 11:59, движок не вошёл). Только НОВЫЕ входы: докупки в позицию не байпасят гейты (усреднение по ai-early запрещено — VSEH 01.10). Жёсткие защиты остаются (композит-гейт, нож/пик, кап-vol, широта, копеечные/фантомные котировки, дедлайн, cooldown, вето реверса ИИ-прогноза --ai-early-rev-veto, минимальный объём --ai-early-min-rvol); шорты не затрагиваются. Продажа «после роста» — обычные цели/тейки движка")
	aiEarlyMinRvol := flag.Float64("ai-early-min-rvol", 1.0, "минимальный RVOL для раннего входа по ИИ (05.10.2026: 0.8 → 1.0 — пограничные «сухие» входы систематически убыточны: VSEH 01.10 RVOL 0.73 → стоп −0.98%, GAZP 06.10 RVOL 0.82 → стоп −1.08%; 0 — полное снятие требования объёма)")
	aiEarlyConflictHard := flag.Float64("ai-early-conflict-hard", 0.5, "«явный консенсус против» — порог балла противоположных стратегий, который НЕ байпасится даже ai-early (05.10.2026, GAZP: паттерны −0.75, отскок −0.59, канал −0.51 при ai-early → стоп −1.08%; 0 — выключено)")
	aiEarlyConflictN := flag.Int("ai-early-conflict-n", 2, "сколько противоположных стратегий с баллом ≥ --ai-early-conflict-hard блокируют ai-early вход")
	exitSignalStrong := flag.Float64("exit-signal-strong", 1.0, "ранний выход по сильному единичному сигналу ПРОТИВ позиции (06.10.2026, SMLT 11:30–11:35: канал −1.00 на пике): одна стратегия с |баллом| ≥ порога при прибыли ≥ --exit-signal-profit закрывает позицию, не дожидаясь агрегата/сползания. 0 — выкл")
	exitSignalProfit := flag.Float64("exit-signal-profit", 0.01, "минимальная нереализованная прибыль для раннего выхода по сильному сигналу (доля цены; 0.01 = 1%)")
	aiEarlyRelaxSize := flag.Float64("ai-early-relax-gate", 0.5, "противофоновые входы по ИИ (06.10.2026, OZON 10:25): сильный сигнал ИИ (модуль ≥0.9 или ИИ-прогноз/ИИ2) проходит сквозь композит-гейт/конфликт/консенсус/weak/RVOL с размером ×флага; не более одного на тикер в день; нож/пик/вола/широта/обороты/лимиты не смягчаются. 0 — выкл")
	contrarianMinComp := flag.Float64("contrarian-min-comp", 0.15, "минимальный техкомпозит для противофоновых входов по ИИ (0.15; 0 — прежнее поведение): байпас гейтов фона разрешён только при композите ≥ порога. Статистика «сухих» ИИ-входов (RVOL<1, 190 сделок до 13.10.2026): композит < 0 — win 26–33%, −32.9k₽; ≥ 0.15 — win 71%, +9.6k₽. 12.10.2026: SMLT/BANEP/CHMF противофоновые ×50% → все стопы")
	trendPilotSize := flag.Float64("trend-pilot-size", 0.25, "пилот-тренд входы ([пилот-тренд]; решение владельца 22.10.2026): кандидаты режима «тренд» (0.3% кандидатов 19–22.10) с пониженным порогом фона (min-score/ai-min-композит) входят урезанным размером ×флага (0.25; 0 — выкл). RVOL/вола/нож/пик/поведение/сессия/дедлайн/план-дня не смягчаются")
	trendPilotMaxDay := flag.Int("trend-pilot-max-day", 2, "максимум пилот-тренд входов за день ([пилот-тренд]; 2; 0 — без лимита)")
	trendPilotNanoSize := flag.Float64("trend-pilot-nano-size", 0.10, "каскад размеров пилот-тренда (24.10.2026, разбор дня 23.10 — 0 сделок при 84 сетапах ниже порога): балл в [trend-pilot-nano-floor, trend-pilot-soft-floor) входит микро-размером ×флага (0.10; 0 — каскад выкл, работает только обычный пилот ×0.25)")
	trendPilotSoftFloor := flag.Float64("trend-pilot-soft-floor", 0.60, "нижняя граница обычного пилот-тренда в каскаде (24.10.2026): score ниже этой границы платит нано-размером вместо обычного (0.60)")
	trendPilotNanoFloor := flag.Float64("trend-pilot-nano-floor", 0.40, "нижняя граница нано-каскада пилот-тренда (24.10.2026): score ниже порога — шум, не торгуем вовсе (0.40; 0 — торгуем всё ниже soft-floor нано-размером)")
	sidePilotSize := flag.Float64("side-pilot-size", 0.25, "пилот-боковик mean-reversion входы ([пилот-боковик]; 23.10.2026, разбор дня 23.10 — 52k отклонений «боковик», 0 сделок): контртрендовые стратегии в режимах «боковик»/«волатильность» входят урезанным размером ×флага (0.25; 0 — выкл). Трендовые стратегии по-прежнему гасит боковик-вето; нож/пик/вола/сессия/дедлайн/план-дня не смягчаются")
	sidePilotMaxDay := flag.Int("side-pilot-max-day", 2, "максимум пилот-боковик входов за день ([пилот-боковик]; 2; 0 — без лимита)")
	aiPilotConfirmSize := flag.Float64("ai-pilot-confirm-size", 0.25, "пилот «двойного подтверждения» ([ИИ-конфирм]; 27.10.2026, T287): лонг по «ИИ-прогноз» (≥ --ai-pilot-confirm-min-prog), когда «ИИ-модуль» тоже сильный (≥ --ai-pilot-confirm-min-ai), проходит боковик-вето и запрет ячейки самонастройки урезанным размером ×флага (0.25; 0 — выкл). Месячная проверка T287: единственный поднабор сильных отклонённых сигналов с неотрицательным EV (+2.6% за октябрь при капе 2/день); композит-гейт/нож/пик/ai-гейт/сессия/план-дня/дедлайн не смягчаются")
	aiPilotConfirmMaxDay := flag.Int("ai-pilot-confirm-max-day", 2, "максимум ИИ-конфирм входов за день ([ИИ-конфирм]; 2; 0 — без лимита)")
	aiPilotConfirmMinAI := flag.Float64("ai-pilot-confirm-min-ai", 0.9, "минимальная сила «ИИ-модуля» для ИИ-конфирм (0.9)")
	aiPilotConfirmMinProg := flag.Float64("ai-pilot-confirm-min-prog", 0.85, "минимальная сила «ИИ-прогноза» для ИИ-конфирм (0.85)")
	shortPilotSize := flag.Float64("short-pilot-size", 0.5, "пилотный ШОРТ по сильному SELL ИИ ([шорт-пилот]; 27.10.2026, T287 — SBER 13:50 ИИ SELL 100% + ИИ2 SELL 85% на пике пропущен из-за shorts=false): при включённых шортах (--short / переключатель /api/short) сильный медвежий сигнал ИИ (ИИ-модуль ≤ −0.9 или ИИ2-модуль ≤ −0.85) при не-медвежьем технофоне (композит ≥ --short-pilot-min-comp) и объёме (RVOL ≥ --ai-early-min-rvol) проходит боковик/запрет ячейки/конфликт урезанным размером ×флага (0.5; 0 — выкл). Нож/пик/вола/широта/обороты/сессия/дедлайн/план-дня не смягчаются. Пока шорты выключены — пилот спит")
	shortPilotMaxDay := flag.Int("short-pilot-max-day", 2, "максимум шорт-пилот входов за день ([шорт-пилот]; 2; 0 — без лимита)")
	shortPilotMinComp := flag.Float64("short-pilot-min-comp", 0.15, "минимальный техкомпозит для шорт-пилота (0.15): шорт против явно бычьего технофона не открываем даже на сильном SELL ИИ")
	// Гейты обходных входов (T320, 29.10.2026, разбор SBERP −307₽: ai-early ×50%
	// + пилот-боковик ×25% + вне плана ×75% при композите −0.03 и R:R 0.43).
	bypassMinRR := flag.Float64("bypass-min-rr", 1.5, "R:R-гейт обходных входов ([T320]; 29.10.2026, SBERP: ai-early цель +0.43% при стопе −1.0% → стоп −307₽): обходной вход (ai-early/пилот/проба) запрещён, если ИИ-цель дальше входа, чем стоп движка, менее чем в --bypass-min-rr раз (риск больше цели — математически проигрышно в боковике); 0 — выкл")
	aiEarlyMinComp := flag.Float64("ai-early-min-comp", 0.01, "мин. техкомпозит для раннего ИИ-входа в боковике ([T320]; SBERP 29.10: вход ai-early при композите −0.03 → стоп −307₽): ai-early/ИИ-конфирм обходит боковик-вето только при согласном фоне (композит ≥ порога); 0 — выкл")
	bypassResistATR := flag.Float64("bypass-resist-atr", 0.5, "мин. дистанция до сопротивления для обходного входа в боковике ([T320]; SBERP 29.10: вход 298.31 под сопротивлением 298.65): не покупаем ближе --bypass-resist-atr ×ATR к уровню плана сессии сверху (вчерашний хай, узлы объёма); ATR из плана сессии, фолбэк — среднедневной ход; 0 — выкл")
	bypassStackMax := flag.Int("bypass-stack-max", 2, "запрет «стека» обходов ([T320]): обходных механизмов на одном входе не больше лимита (ранний ИИ / пилотная проба / пробный вход / мягкий проход вне плана — 1 балл каждый); ≥ лимита — вход запрещён, а не урезан в очередной раз (SBERP 29.10: 3 обхода подряд); 0 — выкл")
	aiEarlyMinAcc := flag.Float64("ai-early-min-acc", 0.5, "мин. историческая точность ИИ по тикеру для байпасов сильного ИИ ([T320] пункт 5, уточнение «Сделать»; 29.10.2026): точность направленных прогнозов ИИ-модуля по бумаге копится на отложенной выборке после каждого обучения (models/ticker_accuracy.json, затухание 0.7/обучение); ниже порога (и ≥ --ai-acc-min-samples прогнозов) ai-early/ИИ-конфирм по тикеру запрещены; 0 — выкл")
	aiAccMinSamples := flag.Int("ai-acc-min-samples", 10, "минимум направленных прогнозов ИИ по тикеру, после которого исторической точности можно доверять ([T320] пункт 5); меньше — тикер «без данных», байпасы без штрафа")
	revMinRvol := flag.Float64("rev-min-rvol", 0.5, "минимальный RVOL для реверс-входов «ИИ-прогноз» (0.5; 0 — без ограничения): реверс-фильтр снимает RVOL-гейт целиком, но «сухое дно» при падающем ходе — не отскок, а перекат ножа (IRKT 01.10: реверс-вход при RVOL 0.17 → стоп −1.3% за 11 минут)")
	revMinComp := flag.Float64("rev-min-comp", 0.15, "фон-гейт реверс-входов «ИИ-прогноз»: техкомпозит не глубже −порога (шорт — не выше +порога; 0.15; 0 — выкл). Реверс снимает конфликт-вето, композит-гейт 0.25 молчит на умеренно медвежьем фоне — TRMK/BELU 14.10 куплены при композите −0.17…−0.19 («падающая звезда» −0.75) и обе в минусе; класс «сухих» ИИ-входов против композита < 0 — win 26–33%, −32.9k₽")
	revMinCompPos := flag.Float64("rev-min-comp-pos", 0.10, "требование ПОДДЕРЖИВАЮЩЕГО фона для реверс-входов «ИИ-прогноз» ([rev-фон+]; 15.10.2026, разбор PHOR/VSEH/RNFT 14.10): реверс разрешён только при техкомпозите ≥ +порога (шорт зеркально — ≤ −порога); нейтральный фон (+0.06…+0.18) — не основание для реверса. Замер класса 13.10: композит ≥ +0.15 — win 71% (+9.6k₽), < 0 — win 26–33% (−32.9k₽). 0 — выкл")
	revMinBias := flag.Float64("rev-min-bias", -0.35, "вето самообучаемой модели против реверс-входа ([rev-bias]; 15.10.2026): реверс блокируется при bias нейросети сделок ≤ порога (лонг) / ≥ −порога (шорт) — все три убыточных входа 14.10 (VSEH/PHOR/RNFT) шли при bias −0.36…−0.47, который лишь снижал балл, но не блокировал. Модель не обучена (bias 0) — гейт молчит. 0 и выше — выкл")
	nearPeakPct := flag.Float64("near-peak-pct", 0.2, "гейт «не покупать верх имнульса» ([у-верха]; 0.2 = в 0.2% от 30-мин верха; 0 — выкл): лонг блокируется, когда цена у верха 30-минутного диапазона, разгон за 10 свечей ≥ --near-peak-run и композит против — покупка вершины разогретого хода (GEMC 14.10: вход −0.11% от 30-мин хая, разгон +0.4%, композит −0.12 → −1.2% за 25 минут). Класс на истории: 9 сделок, −7.5k₽, win 11%")
	nearPeakRun := flag.Float64("near-peak-run", 0.3, "минимальный разгон вверх за 10 свечей (%, DropPct) для гейта «у-верха» (0.3; шорт зеркально — разгон вниз)")
	nearPeakComp := flag.Float64("near-peak-comp", 0, "порог техкомпозита для гейта «у-верха»: блок при композите ≤ порога (0 — «против фона»; пробойные входы с бычьим фоном не задеваются)")
	aiEntryStop := flag.Bool("ai-entry-stop", false, "ставить ИИ-входам первичный стоп-якорь от собственного стопа ИИ-модуля (--ai-entry-stop): стоп ИИ применяется, только если он не мельче min-stop-pct от входа — более мелкий ИИ-стоп (IRKT: −0.25%) игнорируется, чтобы не выбивать позицию микрошагом")
	aiGateVeto := flag.Int("ai-gate-veto", 3, "вето «горячего защитного контекста» для входов по ИИ-модулю: если прямо перед сигналом защитные гейты отклоняли вход ≥ N раз за окно (--ai-gate-veto-window, дефолт 10 минут; фильтр-пик, нож, «сухой» вход, боковик, широта и др.) — сетап слабый, ИИ-сигнал игнорируется (IRKT 01.10: 3 цикла [фильтр-пик] подряд перед покупкой → стоп −1.3% за 11 минут). Контекст также пишется в признаки сделки (entryGate*) и учитывается моделью; 0 — выключено")
	aiGateVetoWindow := flag.Duration("ai-gate-veto-window", 5*time.Minute, "окно «горячего» контекста защитных отклонений для вето --ai-gate-veto, например 15m0s (0 — дефолт): отклонение гейта старше окна протухает — вето его не считает, в снимок сделки пишется 0. 05.10.2026: 20м → 5м — при 20-минутном окне контекст был «горячим» весь день (гейты отклоняли бумагу каждые пару минут), вето блокировало даже вызревшие к вечеру сетапы; слишком короткое окно пропускает входы после затухшего импульса (SIBN 02.10) — контролируется канарейкой автонастройки")
	aiEarlyRevVeto := flag.Float64("ai-early-rev-veto", 0.35, "вето раннего входа по ИИ против разворота shape-прогноза (0.35; 0 — выкл): ai-early обходит конфликт-вето, но если стратегия «ИИ-прогноз» уже сигнализирует ПРОТИВ направления с силой ≥ порога (откат от внутридневного пика после роста), ранний вход блокируется — не покупаем против прогноза разворота собственной нейросети (ALRS 01.10: докупки 14:14/14:24 шли при реверсе −0.36 после пика 18.54 и были срезаны time-stop'ом 10 минут спустя)")
	sidewaysTrendVeto := flag.Bool("sideways-trend-veto", true, "в режиме «боковик» не открывать входы ТРЕНДОВЫХ стратегий (моментум/объёмы/фибоначчи/пробой-ретест/пивот/отскок-тренд): во флэте они дают ложные пробои; контртрендовые (отскок-уровень, ложный-пробой, канал, паттерны) остаются")
	lastEntryMinute := flag.Int("last-entry", 1080, "дедлайн НОВЫХ входов — минуты от 0:00 МСК (930 = 15:30); после него новые лонг/шорт не открываются, чтобы не уходить «жёстким резом» к закрытию (по умолчанию 1080 = 18:00 МСК — вечерние входы систематически убыточны; 0 — выключено)")
	noEntryFirst := flag.Int("no-entry-first", 5, "утренний гейт: НЕ открывать новые входы первые N минут основной сессии (10:00 МСК + N) — входы на открытии систематически убыточны (сентябрь 2026: 10:00–10:30 = −47k₽ на 197 сделках, win 36%); выходы/стопы не затрагиваются; 0 — выключено")
	minPrice := flag.Float64("min-price", 1.0, "минимальная цена бумаги (₽) для НОВЫХ входов: у копеечных акций спред и комиссия в процентах цены огромны, а котировки чаще искажаются (сентябрь 2026: бумаги <2.5₽ дали −34k₽ на 130 сделках); 0 — выключено")
	minTurnover := flag.Float64("min-turnover", 20000, "пол абсолютной ликвидности ленты для НОВЫХ входов — медианный оборот бара ₽/мин: RVOL относителен и на пустой ленте даёт фантомы «+22×» от базы 1-10 акций (NKNC 02.10: 72 акции за полдня при норме 163 тыс., «объёмы» BUY 1.0 → вход 73 тыс. ₽ = 22× дневного оборота → падение сразу после входа); по замерам: синие фишки 300k-36M ₽/мин, мёртвая лента (NKNC/LSNG/FEES) 19-43 ₽/мин; 0 — выключено")
	maxOrderShare := flag.Float64("max-order-share", 0.10, "кап доли дневного оборота бумаги, которую может занять наш ордер (0.10 = 10%): ордер дороже доли не размещается — на пустой ленте цену после входа диктует наш собственный выход (NKNC 02.10: вход 73 тыс. ₽ при обороте 3 тыс. ₽ к моменту входа); 0 — выключено")
	grindPct := flag.Float64("grind-pct", 0.003, "«медленное сползание» в контроле прибыли — доля (0.003 = 0.3%): позиция под доведением ещё в прибыли, но цена устойчиво падает ≥ доли за --grind-mins минут (не пробивая допуск от пика) — фиксируем остаток прибыли, не дожидаясь, пока сползание съест навар; 0 — выключено")
	grindMins := flag.Int("grind-mins", 30, "период оценки «медленного сползания» в контроле прибыли, минут (падение ≥ --grind-pct за этот период фиксирует остаток прибыли; 0 — выключено)")
	panicStop := flag.Float64("panic-stop", 0.02, "«панический стоп» — жёсткий кэп убытка позиции, доля цены (0.02 = 2%): при превышении немедленный РЫНОЧНЫЙ выход, не дожидаясь широкого волатильного стопа/гэпа (сентябрь 2026: 39 сделок глубже −2% = −47k₽); 0 — выключено")
	stopVetoComp := flag.Float64("stop-veto-comp", 0, "устаревший параметр совместимости: игнорируется; сработавший стоп не откладывается")
	stopVetoDepth := flag.Float64("stop-veto-depth", 0, "устаревший параметр совместимости: игнорируется; сработавший стоп не откладывается")
	quoteJump := flag.Float64("quote-jump", 0.30, "гард «фантомных» котировок — доля (0.30 = 30%): цена, отличающаяся от последней валидной сильнее порога, считается битой (глюк источника/сплит) — входы блокируются, решения по последней валидной цене; после 3 циклов подряд новый уровень принимается; 0 — выключено")
	tuiFlag := flag.Bool("tui", true, "полноэкранная консоль в стиле OpenCode для автоторговли: лог-панель + правый сайдбар (счёт, позиции с P/L, итоги дня, риски, кривая капитала); вне терминала не включается; --tui=false — обычный лог")
	maxEntriesDay := flag.Int("max-entries-day", 50, "дневной лимит НОВЫХ входов (лонг+шорт): сентябрь 2026 — 46 сделок/день при PF 0.31; лимит режет шумовые входы и комиссии; счётчик — успешно размещённые заявки входа, сброс на смене дня; 0 — выключено")
	maxDailyLosers := flag.Int("max-daily-losers", 8, "дневной circuit breaker по убыточным выходам: при N закрытых убыточных сделках за день (МСК) новые входы останавливаются до конца дня (аудит, кейс 28.09: ~50 входов в падающее дно, −75k ₽); защитные выходы/стопы не трогаются; 0 — выключено")
	exitRejectHalt := flag.Int("exit-reject-halt", 3, "kill-switch выходов: после N подряд отклонений брокером заявок на выход по тикеру (напр. 30079 «инструмент недоступен для торгов») повторы выхода останавливаются до конца дня, позиция «заморожена» (аудит, AVAN: шторм 3171 заявок 05–11.10); 0 — выключено")
	// 💤 Минимальный размер позиции: заявки, чья стоимость съедается спредом/комиссией,
	// не открываются вовсе (защита от фрагментации портфеля на «мелочь»).
	minPositionRub := flag.Float64("min-position-rub", 1000, "минимальная стоимость позиции (₽) для новых входов; меньше — вход пропускается (0 — выключено)")

	// 🤖 ИИ-модуль (Блоки 1-5): автономный сбор данных, пост-анализ дня, ML-модель
	// и реально-временные рекомендации. Работает независимым фоном рядом с движком
	// (см. main_aistrat.go); страница отчёта/графиков — /ai-strategy на дашборде.
	aiStrategy := flag.Bool("ai-strategy", true, "включить ИИ-модуль: сбор данных, обучение модели, рекомендации и страница отчёта /ai-strategy")
	aiConfigPath := flag.String("ai-config", "", "конфигурация ИИ: только чтение JSON; явный отсутствующий/непригодный файл блокирует запуск. Создание defaults отдельно: go run ./cmd/aiconfig defaults --out NEW_FILE")
	aiChartResearchFlag := flag.Bool("ai-chart-research", false, "показывать исследовательские модели прогноза цены и классификации")
	sandboxORBObservation := flag.Bool("sandbox-orb-observe", false, "наблюдать сигналы ORB по закрытым M5 из подтверждённых M1 в Sandbox")
	aiRefresh := flag.Int("ai-refresh", 30, "период обновления ИИ-модуля, сек (для бар-интервала 1м ставьте ≤30, чтобы не пропускать закрытые бары)")
	aiInterval := flag.Int("ai-interval", 1, "бар-интервал ИИ-модуля, мин (своя гранулярность сбора/разметки: 1 — сбор каждую минуту)")
	noAICatchup := flag.Bool("no-ai-catchup", false, "отключить фоновую стартовую сверку недоученных дней и дообучение нейросетей (разметка+обучение на старте)")
	// ИИ2 — внешний python-ансамбль (trading_system/): питон обучается на тех же
	// собранных данных (экспорт raw→M15 CSV) и пишет predictions.json, движок
	// подставляет его как 14-ю/15-ю стратегии набора («ИИ2-модуль»/«ИИ2-прогноз»).
	ai2Flag := flag.Bool("ai2", true, "включить ИИ2: экспорт CSV для python-ансамбля и стратегии «ИИ2-модуль»/«ИИ2-прогноз» из predictions.json (если файла нет — стратегии молчат)")
	ai2Dir := flag.String("ai2-dir", "./ai_strategy_data/ai2", "каталог ИИ2: csv-complete/ (закрытые интервалы M15) и predictions.json")
	ai2SharedRead := flag.Bool("ai2-shared-read", false, "показывать общие прогнозы ИИ2 из predictions.sandbox.json без экспорта, обучения и подключения к торговле")
	ai2ExportDays := flag.Int("ai2-export-days", 400, "глубина экспорта CSV для ИИ2, календарных дней")
	ai2MaxUnc := flag.Float64("ai2-max-unc", 0.10, "гейт входов по ширине конуса неопределённости ИИ2 (path_uncertainty — полоса 10–90% на гор.сигнала, доля цены): прогноз с более широким конусом «не видит» ход и не ведёт к входам «ИИ2-модуль»/«ИИ2-прогноз» (0 — выкл)")
	// Автозапуск питон-ансамбля ИИ2: Go сам гоняет trading_system/main.py фоном
	// (см. main_ai2py.go), вручную запускать не нужно.
	ai2Py := flag.Bool("ai2-py", true, "автоматически обновлять свечи и запускать ансамбль ИИ2")
	ai2PyPeriod := flag.Int("ai2-py-period", 5, "интервал обновления свечей и проверки новых входных данных ИИ2, мин")
	ai2ISSHistory := flag.String("ai2-iss-history", "", "проверенный архив MOEX ISS для исследовательских расчётов ИИ2 со свежими M15 Sandbox")
	ai2PyDir := flag.String("ai2-py-dir", "trading_system", "каталог python-ансамбля ИИ2 с main.py (venv создаётся автоматически при первом запуске)")
	ai2PyArgs := flag.String("ai2-py-args", "--quick", "доп. аргументы python-ансамбля ИИ2 (по умолчанию \"--quick\": прогон ~10-15 мин, прогнозы не стареют; полный режим с walk-forward — передайте пустую строку --ai2-py-args=\"\" либо свои аргументы)")
	retrainWindowDays := flag.Int("retrain-window-days", 0, "окно обучения модели сделок ИИ-модуля, календарных дней (дефолт конфига — 730, два года; увеличивает объём размеченных данных для обучения, но и расход памяти/времени дообучения); 0 — использовать значение из конфига")
	forecastRetrainDays := flag.Int("forecast-retrain-days", 0, "окно (календарных дней) сырых данных для живого дообучения нейросети прогноза графика (дефолт конфига — 730, два года; шире охват режимов, но дольше фоновое переобучение после закрытия дня); 0 — использовать значение из конфига")

	// ⏱ Блок внутридневной торговли (максимальный выход до закрытия дня).
	// Включён по умолчанию — робот торгует в течение дня и к закрытию максимально
	// выходит из позиций (прибыльные сметает, убыточные режет в последние минуты).
	sessionScheduleFile := flag.String("session-schedule", "session-schedule.json", "проверенное расписание TQBR в JSON для режима --trade; без актуального расписания новые входы закрыты")
	intradayFlag := flag.Bool("intraday", true, "внутридневной режим: принудительный выход до закрытия торгового дня (--intraday=false — выключить)")
	registerIntradayMargins(flag.CommandLine)
	intradayHold := flag.String("intraday-hold", "", "тикеры, которые можно держать через ночь (через запятую)")
	// 📈 Управление выходом «не в минус»: скользящий стоп и нижняя граница стопа.
	trailFlag := flag.Bool("trail", true, "скользящий стоп-лосс: стоп движется вверх за ценой, прибыль «защёлкивается»")
	minStopPct := flag.Float64("min-stop-pct", 0.01, "нижняя граница защитного стопа, доля цены (0.01 = 1% — суженный стоп: при падении выходим с минимальным убытком, а при росте скользящий стоп фиксирует прибыль)")
	// Свинг-профиль фазы 8.4 (1440м): два новых флага-поведения, по умолчанию выключены,
	// включаются только через пресет --profile (дефолты движка не меняются).
	takeAnchor := flag.Bool("take-anchor", false, "фиксированная цель от СРЕДНЕЙ ВХОДА в режиме без трейлинга (--trail=false): цель avg×(1+2×ширины стопа), а не плавающая от текущей цены — свинг-профиль 1440м (фаза 8.4); по умолч. выключено — поведение не меняется")
	dayCloseEntry := flag.Bool("day-close-entry", false, "на дневном ТФ (--interval=1440) решать только по ЗАКРЫТЫМ дневным барам: формирующаяся дневная свеча (Begin = текущие сутки МСК, закрывается вечерней сессией) исключается из расчёта индикаторов, сигнала и живой цены — сигнал по вчерашнему закрытию, вход исполняется на следующей сессии (свинг-профиль фазы 8.4; устраняет lookahead «вход по закрытию дневного бара»); по умолч. выключено — поведение не меняется")
	// Трендовый фильтр новых покупок: не открывать длинные позиции ниже долгой SMA —
	// отсекает входы «в падающий нож», заметно снижает просадку (проверено на бэктестах).
	trendFilter := flag.Int("trend-filter", 20, "трендовый фильтр новых входов: >0 — лонг только при цене выше SMA(N), шорт — только при цене ниже; 0 — выключено")
	// ⏫ Старший таймфрейм (MTF, TrendSpider): подтверждение входа трендом дневного SMA.
	htfFilter := flag.Int("htf-filter", 0, "старший таймфрейм (MTF): >0 — новые лонги только при восходящем дневном тренде SMA(N), шорты — при нисходящем; 0 — выключено")
	h1Filter := flag.Int("h1-filter", 0, "часовой таймфрейм (MTF-H1): >0 — «чёткий» тренд по EMA(N) на часовых закрытиях (положение цены + наклон EMA); против «чёткого нисходящего» H1 новые лонги не открываются, против «восходящего» — шорты, даже если минутные индикаторы кричат «покупай» (в т.ч. ai-early и реверсы «ИИ-прогноз» — это и есть ловля ножа); 0 — выключено")
	h1Mode := flag.String("h1-mode", "блок", "реакция h1-фильтра на вход против «чёткого» часового тренда: «блок» — отклонить; «подтверждение» — пропустить только при объёмном подтверждении (RVOL ≥ --h1-confirm-rvol) с пониженным приоритетом в ротации (штраф −0.1)")
	h1ConfirmRvol := flag.Float64("h1-confirm-rvol", 1.2, "минимальный RVOL для входа против часового тренда в мягком режиме --h1-mode=подтверждение")
	// 🪜 Трёхшаговый «пробой и ретест» по трём таймфреймам (дневной → 15м → 5м): стратегия
	// «пробой-ретест» отрабатывает по дневному диапазону (вчерашние High/Low), закрытию
	// 15-м за границей и ретесту уровня 5-м с разворотной свечой (молот/звезда/поглощение).
	mtfBreakout := flag.Bool("mtf-breakout", true, "трёхшаговый «пробой-ретест» по трём таймфреймам (вкл); выключите, чтобы не качать лишние ТФ — тогда стратегия работает на одном рабочем ТФ")
	// 🧮 Каскадный тейк-профит (StockHero) и защита выхода по развороту сигнала.
	guardExitProfit := flag.Bool("guard-exit-profit", true, "выходить по разворотному сигналу только если сделка уже в прибыли после издержек (StockHero «Minimum Profit»); убыточной дать дожить до стопа")
	minExitProfit := flag.Float64("min-exit-profit", 0.01, "мин. нереализованная прибыль, доля цены, для выхода по разворотному сигналу: ниже неё сигнал игнорируется (победителя не режем на шуме); 0 — выключено")
	earlyExitLoss := flag.Float64("early-exit-loss", 0.01, "порог убытка, доля цены: при превышении выходить по разворотному сигналу рано, не дожидаясь полного стопа; 0 — выключено")
	scaleOut := flag.Bool("scale-out", true, "каскадный тейк-профит: при первом тейке фиксировать --scale-first позиции (выход частями), остаток ехать дальше по скользящему стопу/сигналу")
	scaleFirst := flag.Float64("scale-first", 0.5, "доля позиции на первую фиксацию каскадного тейка (0..1)")
	manageWinners := flag.Bool("manage-winners", true, "контроль прибыли: при достижении тейк-профита не продавать сразу, а вести позицию по скользящему пику, пока бумага растёт; фиксировать прибыль, когда рост завершится (откат от пика на --manage-win-pct). Вместе с --takeprofit")
	manageWinPct := flag.Float64("manage-win-pct", 0.009, "допустимый откат от пика при контроле прибыли, доля цены (0 — 2×волатильности)")
	profitLockAfter := flag.Int("profit-lock-after", 10, "прибыль-фиксатор: час МСК, с которого прибыльная позиция (даже без достигнутого тейк-профита) берётся на контроль по скользящему пику, пока растёт; продаст при откате от пика сверх допустимых колебаний. По умолчанию 10 — с открытия торгов (ALRS 01.10: пик +0.5% в 11:44 не дотянул до тейка 18.55 и растаял; с фиксатором с 10:00 позиция была бы под контролем с первого плюса). 0 — выключено. Нужны --manage-winners и --takeprofit")
	// 🛡 Защитная лимитная продажа после покупки (скачок в прибыль).
	protectTake := flag.Bool("protect-take", true, "после успешной покупки сразу выставлять защитную ЛИМИТНУЮ продажу по цене входа + --protect-pct: при скачке цены бумага мгновенно уходит в прибыль. Заявка НЕ снимается движком по времени и отменяется только при выходе из позиции (например по стоп-лоссу). Работает на реальном счёте Т-Инвестиций (--broker tinkoff)")
	protectPct := flag.Float64("protect-pct", 0.018, "надбавка к цене входа для защитной лимитной продажи после покупки (доля: 0.015 = +1.5%)")
	protectScale := flag.Float64("protect-scale", 0.5, "доля позиции, которую закрывает защитный тейк (scale-out: 0.5 = половина); остаток ведёт обычная механика движка — трейлинг-стоп, контроль прибыли, вечерняя фиксация. Сильные ходы после первого тейка продолжаются (13.10.2026: AFLT/NLMK/MAGN после тейка +1.8% дали ещё +0.3…+1.9%). 0 или ≥1 — закрывать всю позицию (прежнее поведение)")
	// Проактивная торговля («ведение по ветвям», этапы 1–4 ТЗ 13.10.2026) —
	// Один флаг подключает план и явно выпущенные правила. Майнинг пишет
	// отдельные immutable drafts и не меняет активную конфигурацию.
	proactiveOn := flag.Bool("proactive", true, "план сессии и фильтры проактивного модуля; явные правила из data/tune/proactive.json. Исследовательские черновики сохраняются отдельно и автоматически не применяются; флаг не выдаёт торговый допуск")
	// Мягкий проход план-уровневых отказов контура «план сессии» (поручение
	// владельца 26.10.2026): сигнал вне ветки/плана — не отказ, а урезанный
	// размер (как у пилот-тренда). 0 — старое жёсткое отклонение.
	proactivePlanSoftMul := flag.Float64("proactive-plan-soft-mul", 0.5, "мягкий проход план-уровневых отказов контура «план сессии» (26.10.2026): сигнал вне ветки/плана дня («бумага вне плана дня», «ветка: ничего не делать») — не отказ, а вход урезанным размером ×N (как у пилот-тренда; A/B-замеры: фильтр уровней не отбирает). Структурные отказы (запрещённые окна, лимит сделок/бюджет дня) остаются жёсткими. 0 — старое жёсткое отклонение")
	// 📡 Forward-метрики качества сигналов (Tickeron): точность/средний выигрыш/проигрыш.
	signalTP := flag.Float64("signal-tp", 0.02, "целевая прибыль хита forward-метрик сигналов (доля цены; Tickeron: +2%)")
	signalSL := flag.Float64("signal-sl", 0.02, "запас стопа-мисса forward-метрик сигналов (доля цены)")
	signalHorizon := flag.Duration("signal-horizon", 6*time.Hour, "горизонт forward-проверки сигнала (мисс, если цель не достигнута за это время)")
	// 🗳 Кворум индикаторов и мандаторное вето (StockHero): сигнал только при согласии сильных компонентов.
	agreeMin := flag.Int("agree-min", 5, "кворум: сигнал Buy/Sell засчитывается, только если минимум N компонентов согласны (балл >= --agree-thr); 0 — выключено")
	agreeThr := flag.Float64("agree-thr", 0.55, "порог согласия компонента для кворума (0..1)")
	veto := flag.String("veto", "тренд", "список обязательных компонентов-вето через запятую (например \"тренд,RSI2\"), каждый обязан согласоваться с направлением (для тренда); пусто — выключено")
	oscVeto := flag.String("osc-veto", "RSI2", "защитное вето осциллятора перекупленности/перепроданности (список имён компонентов через запятую — RSI2/StochRSI/CCI/бол/RSI): БЛОК покупки при сильном значении осциллятора ПРОТИВ направления (для лонга — осциллятор ≤ −--osc-veto-thr, т.е. рыночная вершина; для шорта — ≥ +порога, т.е. перепроданное дно); пусто — выключено")
	oscVetoThr := flag.Float64("osc-veto-thr", 0.6, "порог силы защитного вето осциллятора (0..1): блок входа, если осциллятор отклонился против направления на |балл| >= порог")
	// 🎯 Состав набора стратегий: по умолчанию включены все; --strategy — только
	// перечисленные, --no-strategy — исключить (имена см. в логе на старте).
	strategyInclude := flag.String("strategy", "", "включить только перечисленные стратегии (через запятую; неизвестное имя — ошибка). Имена: "+strings.Join(strategy.AvailableNames(), ", "))
	strategyExclude := flag.String("no-strategy", "", "исключить перечисленные стратегии, в том числе из --strategy (через запятую; неизвестное имя — ошибка)")
	// 💰 Топ-N ротация, ребаланс и RVOL-подтверждение (Trade Ideas/Scanz/TrendSpider).
	maxPositions := flag.Int("max-positions", 0, "лимит одновременных длинных позиций (топ-N по силе); 0 — без ограничения")
	maxShorts := flag.Int("max-shorts", 0, "лимит одновременных шортов; 0 — без ограничения")
	rebalance := flag.Bool("rebalance", true, "ребаланс: подрезать перевесы позиций к целевому весу (частичный выход)")
	trimThresh := flag.Float64("trim-thresh", 1.5, "множитель целевого веса позиции, после которого ребаланс начинает урезать")
	inverseVol := flag.Bool("inverse-vol", false, "риск-парити: распределять капитал обратно пропорционально волатильности (Composer). Свип бэктестов показал, что по умолчанию отключает — режет прибыль (по умолч. false)")
	rvol := flag.Float64("rvol", 0.7, "подтверждение входов объёмом: RVOL >= этого значения (относительный объём, ~1.5 +); 0 — выключено (05.10.2026: 0.9 → 0.7 — порог 0.9 резал кандидатов дня; объёмное подтверждение остаётся на rvols-стратегиях и ai-мин-rvol)")
	weakRvol := flag.Float64("weak-rvol", 1.0, "комбинированный гейт «слабый объём И противный фон»: новый лонг блокируется, когда RVOL < этого порога ОДНОВРЕМЕННО с отрицательным техкомпозитом (--weak-comp) — «сухой» вход без объёма и против фона (30.09: ALRS RVOL 0.37 при композите −0.43 → −1.8%); 0 — выключено")
	weakComposite := flag.Float64("weak-comp", 0.0, "порог техкомпозита для гейта --weak-rvol: блок, когда композит ниже этого значения (по умолч. 0 — отрицательный)")
	knifePct := flag.Float64("knife-pct", 0.05, "страж «падающего ножа»: не открывать лонг, если цена резко упала за последние ~10 свечей на эту долю (имнульс, напр. 0.02=2%); шорты — не на резкий рост; 0 — выключено")
	peakPct := flag.Float64("peak-pct", 0.12, "страж «пика» (зеркало ножа): не открывать лонг, если цена резко ВЫРОСЛА за последние ~10 свечей на эту долю (имнульс, напр. 0.03=3%) — защита от «покупки вершины» разогретого имнульса; 0 — выключено (дефолт ослаблен до 0.12 — не блокировать на мелких +0.2–0.4% имнульсах)")
	maxVol := flag.Float64("max-vol", 0.2, "кап волатильности для НОВЫХ входов (доля: 0.2=20%): при волатильности выше порога новый лонг/шорт не открывается (защита от «взвинченных» бумаг и разрыва стопа); 0 — выключено")
	afterLossCooldown := flag.Duration("after-loss-cooldown", 60*time.Minute, "пауза повторного входа в тикер после убыточного закрытия (стоп-лосс): новые заявки по этой бумаге не создаются, пока не прошло это время (защита от «покупки падающего ножа»); 0 — выключено")
	minScore := flag.Float64("min-score", 0.65, "минимальный балл композита для НОВЫХ входов (длинных и шортов): входы со score слабее этого порога не открываются; 0 — выключено. По дневным данным score почти не отличает прибыльные входы от убыточных, поэтому порог отсекает в основном мелкие стопы и экономит комиссии (05.10.2026: ослаблен 0.75 → 0.65 — профиль входа не должен простаивать днями в тихом рынке)")
	// ⚖️ «Конфликт-вето»: не входить, если хоть одна стратегия набора даёт ПРОТИВОПОЛОЖНЫЙ
	// сигнал заметной силы (например композит Buyer при медвежьем «отскок-уровне») — вход
	// по «оспоренному» композиту слабый и часто убыточный. Порог — |score| противоположной
	// стратегии; 0 — выключено.
	conflictThr := flag.Float64("conflict-thr", 0.35, "конфликт-вето: если хоть одна стратегия набора (включая саму стратегию-победителя) даёт противоположный сигнал с |балл| ≥ порога — новый вход блокируется (слабый «оспоренный» композит, «покупка против мастера» — напр. лонг при уверенном SELL ИИ-модуля); 0 — выключено")
	// «Композит-гейт»: не входить против технического фона. Лонг блокируется, если
	// технический композит (среднее 14 индикаторов) ≤ −порога, шорт — если ≥ +порога.
	// Защищает от входа по сильной, но нестабильной рекомендации ИИ-модуля, когда
	// большинство технических индикаторов против (напр. MOEX 23.09: лонг по ИИ BUY 100%
	// при композите −0.17 → убыток). 0 — выключено.
	compositeGate := flag.Float64("composite-gate", 0.25, "композит-гейт: не входить в лонг при техническом композите ≤ −порога и в шорт при ≥ +порога (защита от «входа против технофона» по нестабильной рекомендации ИИ); 0 — выключено. Применяется и к реверс-входам (SBER 28.09: реверс-лонг по ИИ BUY 100% при композите −0.27…−0.41 → −1.1%). 05.10.2026: ослаблен 0.15 → 0.25 — гейт блокирует только ЯВНО медвежий фон")
	aiCascade := flag.Bool("ai-cascade", true, "каскад размера вместо жёсткого вето для сильного сигнала ИИ-модуля (≥0.9, ai-early) [27.10.2026, SBER 11:06: ИИ BUY 100% при композите −0.31 → вето при +1.2% хода]: вето консенсуса ai-early и композит-гейт не блокируют вход, а урезают размер (противофоновый, ×ai-early-entry, ≤1/тикер/день). false — прежнее жёсткое вето")
	compositeGateBreadth := flag.Float64("composite-gate-breadth", 0.40, "ослабленный порог композит-гейта в трендовые дни ([breadth-ослаб]; 27.10.2026: breadth 0.81, SBER −0.31 → вето при +1.2% хода): при рыночной широте ≥ --composite-breadth-min гейт работает от −этого порога; применяется только если порог СЛАБЕЕ базового; 0 — выкл")
	compositeBreadthMin := flag.Float64("composite-breadth-min", 0.70, "порог рыночной широты для --composite-gate-breadth (0.70); 0 — ослабление выкл")
	cellPilotQuota := flag.Int("cell-pilot-quota", 3, "дневная квота пилотных проб запрещённых ячеек самонастройки ([квота ячеек]; 27.10.2026: 23.6k блоков auto-tune за день при breadth 0.81): входы пилот-тренда через запрещённую ячейку урезанным размером ×trend-pilot-size, не более лимита за сутки; 0 — выкл")
	bounceRelax := flag.Float64("bounce-relax", 0, "условное смягчение композит-гейта ДЛЯ ОТСКОКОВ: НОВЫЙ лонг по «отскок-уровень»/«ложный-пробой» при жёстком подтверждении отскока (RVOL ≥ 1.2 И RSI(2) < 15 И HTFOK) допускается при техкомпозите до −порога (вместо −composite-gate). Включите только если бэктест/walk-forward показал, что покупка отскоков от дна с объёмом переживает OOS-выборку. Должен быть ≥ composite-gate, иначе не смягчает; 0 — выключено")
	aiConfirm := flag.Int("ai-confirm", 2, "стабильность ИИ-модуля: сколько ЦИКЛОВ подряд ИИ-модуль должен держать один и тот же сигнал (BUY для лонга, SELL для шорта), чтобы движок открыл НОВЫЙ вход (защита от «мигающего» 100%BUY↔100%SELL — вход на нестабильном флипе, SBER 28.09); 0 — выключено")
	// Усиленные фильтры ТОЛЬКО для входов по стратегии «ИИ-модуль» (не трогают остальные
	// стратегии). Лечат «слабый технофон + сильный ИИ» (SMLT 30.09: ИИ BUY при техкомпозите
	// +0.064, RVOL 0.39, волатильности ~23% → полный стоп −1.93%): сильный ИИ-сигнал не должен
	// вести в позицию при нейтральном/отрицательном фоне и без подтверждения объёмом.
	// 0 — на вход по ИИ действует только общий фильтр соответствующего типа (или ничего).
	aiMinComposite := flag.Float64("ai-min-composite", 0, "мин. техкомпозит для входа по стратегии «ИИ-модуль»: вход по ИИ не открывается, если техкомпозит (среднее 14 индикаторов) НИЖЕ порога (нейтральный/отрицательный фон — исторически убыточен: MOEX 23.09, SBER/SMLT 28–30.09); 0 — выключено. 05.10.2026: 0.1 → 0 — требование бычьего фона для ИИ-входа простаивало днями (единственные кандидаты дня резались им); фон по-прежнему защищает композит-гейт")
	aiMinRvol := flag.Float64("ai-min-rvol", 1.2, "мин. RVOL для входа по стратегии «ИИ-модуль»: вход по ИИ не открывается без подтверждения объёмом (q.RVOL < порога отсекает «сухие» входы, SMLT RVOL 0.39); 0 — выключено")
	aiMaxVol := flag.Float64("ai-max-vol", 0.15, "кап волатильности для входа по стратегии «ИИ-модуль» (доля: 0.15=15%): не открывать вход по ИИ в «взвинченных» тикерах (защита от разрыва стопа, SMLT ~23%); 0 — выключено")
	// «Слой наблюдения» (trade execution layer): рекомендация не исполняется сразу, а
	// берётся под наблюдение и исполняется после подтверждения — N циклов подряд И
	// минимальное время удержания. Применяется к новым входам (лонг/шорт) и к сигнальным
	// выходам (продажа лонга / покрытие шорта по сигналу). Защитные действия (стоп,
	// тейк-профит, контроль прибыли, жёсткий рез к закрытию, time-stop, rebalance)
	// исполняются всегда сразу — их не задерживаем.
	execConfirm := flag.Int("exec-confirm", 3, "слой наблюдения: сколько ЦИКЛОВ ПОДРЯД рекомендация (новый лонг/шорт или сигнальный выход) должна приходить от движка, прежде чем будет исполнена; 0 — выключено. Слой активен только вместе с --exec-hold (оба должны быть > 0)")
	// По умолчанию 2 МИНУТЫ, не 2 наносекунды: flag.Duration с целочисленным литералом `2`
	// трактует его как наносекунды (time.Duration(2) = 2ns). 2ns делало «минимальное время
	// наблюдения» тривиально выполненным сразу — слой гейтился лишь по exec-confirm.
	execHold := flag.Duration("exec-hold", 2*time.Minute, "слой наблюдения: минимальное время, в течение которого рекомендация должна удерживаться под наблюдением, прежде чем будет исполнена (например 5m); 0 — выключено. Слой активен только вместе с --exec-confirm (оба должны быть > 0)")
	lossRecoverPct := flag.Float64("loss-recover-pct", 0.0, "повторный вход в тикер после убыточного закрытия разрешён, только когда цена вернулась выше (для лонга) / ниже (для шорта) уровня прежнего убыточного входа на эту долю (0 — достаточно просто подняться выше уровня; работает при включённом --after-loss-cooldown; SBER 28.09 — повторный вход 273.08 при убыточном входе 276.01)")
	rvolCompGate := flag.Bool("rvol-comp-gate", true, "«объёмный всплеск против слабого композита»: не входить в НОВий лонг, если RVOL ≥ --rvol-comp-rvol (по умолч. 3.0) при техническом композите ≤ --rvol-comp-comp (по умолч. 0) — не покупать объёмный разгон против нейтрально-медвежьего технофона (AFLT 28.09: RVOL 3.35 при композите −0.10 → откат −1.5%); для шорта зеркально; 3.0/0 по умолчанию включено (убыточные входа разгона против фона 30.09: VKCO/NKNCP), false — выключено")
	rvolCompRvol := flag.Float64("rvol-comp-rvol", 3.0, "порог RVOL для гейта --rvol-comp-gate")
	rvolCompComp := flag.Float64("rvol-comp-comp", 0.0, "порог композита для гейта --rvol-comp-gate")
	// «Разогретый нож»: не входить в разогретую волатильную бумагу с огромным RVOL сразу
	// после свежего имнульса против входа (пример ROSN: RVOL 5.7, vol 17%, −1.1% до входа →
	// затем ещё −1.7%). Гейт: RVOL ≥ hot-rvol + режим «волатильность» + vol ≥ hot-vol + имнульс.
	hotRvol := flag.Float64("hot-rvol", 3.0, "«разогретый нож»: мин. относительный объём (RVOL), при котором новый лонг/шорт в волатильной бумаге блокируется после свежего имнульса против входа; 0 — выключено")
	hotDrop := flag.Float64("hot-drop", 1.0, "«разогретый нож»: свежий имнульс в % за ~10 свечей, при котором (вместе с hot-rvol и режимом волатильности) новый вход блокируется")
	hotVol := flag.Float64("hot-vol", 10.0, "«разогретый нож»: мин. волатильность в %, при которой действует защита от разогретого ножа")
	momentumGate := flag.Bool("momentum-gate", false, "«моментум-гейт»: стратегия «моментум» как префильтр новых лонгов — лонги прочих стратегий открываются только при бычьей структуре моментума (цена > SMA(30), SMA(30) растёт, EMA(10) > EMA(30)); входы самой «моментум» не ограничены (она по построению входит только в подтверждённый восходящий тренд); false — выключено (дефолт ослаблен — гейт выключен, не пережимать лонги)")
	breadthMin := flag.Float64("breadth-min", 0.35, "рыночная широта как риск-он/риск-офф фильтр НОВЫХ лонгов: доля бумаг списка выше своего тренда (цена > SMA(20)); если доля ниже порога — большинство рынка падает, новые лонги гасятся; 0 — выключено (05.10.2026: 0.45 → 0.35 — порог 0.45 держал весь список в risk-off на граничных 44.95% и простаивал днями)")
	vwapFilter := flag.Bool("vwap-filter", false, "VWAP-фильтр направления НОВЫХ входов: лонг только при цене не ниже сессионного VWAP (не покупать против слабости ниже средневзвешенной цены дня), шорт — только при цене не выше VWAP; false — выключено (по умолчанию выкл — анкер исполнения, включать после OOS-проверки)")
	kellyCap := flag.Bool("kelly-cap", false, "«Kelly-кап» размера позиции: предел размера входа дробной долей (0.25×) оптимального риска Келли по фактическим R-мультиплям недавних сделок — уменьшает размер при слабом/отрицательном эдже, никогда не увеличивает; false — выключено (по умолчанию)")
	timeStop := flag.Duration("time-stop", 3*time.Hour, "время удержания позиции, после которого она принудительно закрывается рыночной ценой (time-stop: срез «зависших» позиций без хода, не дожидаясь стопа); 0 — выключено. НЕ режет позиции под контролем прибыли (winPeak) и в прибыли после издержек — доведение по пику приоритетнее (ALRS 01.10: контроль держал ход в плато, time-stop срезал в −0.23%). Включён по умолчанию (3ч; 13.10.2026): SBERP 12.10 висел в −0.5% с 10:40 до жёсткого реза 22:40 — 12 часов без хода")

	rebalanceQuiet := flag.Duration("rebalance-quiet", 15*time.Minute, "«тишина» ребаланса после входа: тикер, в который был вход в пределах этого интервала, не подрезается ребалансом — вход, выведший позицию за долю, не срезается тут же самим движком (VSEH 01.10: докупка → срез через 40 с); 0 — выключено")
	// 📡 Блок данных/исполнения.
	retries := flag.Int("retries", 3, "число попыток запроса к API")
	rps := flag.Float64("rps", 10, "максимум запросов в секунду к бирже")
	aiRPS := flag.Float64("ai-rps", 8, "максимум запросов в секунду ИИ-модуля к бирже (свой rate-limiter, отдельный от цикла опроса дашборда)")

	// 🔁 Блок бэктеста/валидации.
	backtestBasketFlag := flag.Bool("backtest-basket", false, "корзинный бэктест по правилам реального движка (risk-размер, trailing, внутридневной выход, комиссии). Свечи: интервал --interval, глубина --history")
	swingBasket := flag.Bool("swing-basket", false, "корзинный бэктест свинг-профиля ПО КЭШУ фазы 8.2 (фаза 8.4, шаг 4): вместо сети загружаются свечи data/cache/edge-tf/1440 (750 торговых дней, топ-20 по обороту ₽) — «те же данные», что у референса 8.2/8.3; метрики движковой корзины с --profile сравниваются с 8.3. Требует интервала 1440 и предварительного --edge-tf-hist=750 --edge-tf=1440")
	maxHoldDays := flag.Int("max-hold-days", 0, "горизонт удержания позиции в БАРАХ (0 — без горизонта): закрытие по закрытию бара при достижении срока. Для свинг-профиля 1440м = торговые дни («до 20 торговых дней» из ТЗ фазы 8.4); профиль задаёт 20")
	swingIntrabar := flag.Bool("swing-intrabar", false, "внутрибаровая семантика стоп/цели корзины для свинг-референса фазы 8.4 (шаг 4): касание OHLC исполняется по цене уровня, при гэпе — по открытию, стоп приоритетнее цели в одном баре — ровно как симулятор 8.3 (иначе корзина выходит по ЗАКРЫТИЮ бара и расхождение с 8.3 превращает референс в «пессимистичную» оценку). Применяется профилем; прежнее поведение корзины не меняет")
	flag.Bool("cs-backtest", false, "устаревший симулятор отключён из-за ошибок учёта; используйте --research-basket-task с кандидатом RELATIVE и явными условиями исследования")
	flag.Int("cs-lookback", 20, "устаревший параметр отключённого --cs-backtest; автоматического переноса настроек нет")
	flag.Int("cs-rebalance", 5, "устаревший параметр отключённого --cs-backtest")
	flag.Int("cs-topk", 5, "устаревший параметр отключённого --cs-backtest")
	flag.Int("cs-bottomk", 5, "устаревший параметр отключённого --cs-backtest; шорты не включаются")
	flag.Bool("cs-grid", false, "устаревшая сетка отключена; эксперименты требуют зарегистрированного плана")
	flag.Bool("cs-oos", false, "устаревший раскол отключён; параметры и независимый период задаются в плане исследования")
	overnightFlag := flag.Bool("overnight-backtest", false, "описательная дневная декомпозиция overnight/intraday по МСК; требуется --interval=1440; ранний и поздний периоды не являются независимой валидацией")
	sweepFlag := flag.Bool("sweep", false, "поиск параметров для трейдинга: координатный спуск по фильтрам движка (кворум/veto, тренд-SMA, min-стоп, RVOL, инверсия, топ-N, ребаланс) на одних и тех же данных → лучший по Sharpe набор параметров. Свечи: --interval, --history")
	sweepStocks := flag.Int("sweep-stocks", 50, "сколько бумаг из списка брать в --sweep (0 — все)")
	sweepOOS := flag.Float64("sweep-oos", 0.2, "доля истории, отводимая под КАЖДОЕ out-of-sample окно (всего 2): тренируемся на ранних (1−2·oos), проверяем на двух поздних holdout-окнах")
	sweepWF := flag.Bool("sweep-wf", false, "rolling walk-forward подбор параметров: каждый фолд обучается на префиксе и проверяется на следующем OOS-окне")
	walkForwardFlag := flag.Bool("walk-forward", false, "rolling walk-forward валидация текущей конфигурации: история делится на последовательные OOS-окна с прогревом индикаторов")
	wfFolds := flag.Int("wf-folds", 4, "число walk-forward OOS-окон (мин. 2)")
	wfTrain := flag.Float64("wf-train", 0.6, "доля истории до первого walk-forward окна (0.2..0.9)")
	wfWarmup := flag.Int("wf-warmup", 200, "число баров прогрева перед каждым walk-forward окном без новых входов")
	wfStocks := flag.Int("wf-stocks", 50, "сколько бумаг брать в --walk-forward (0 — все)")
	btYears := flag.Int("backtest-years", 10, "глубина бэктеста в годах (дневные свечи, --backtest)")
	btOOS := flag.Float64("bt-oos", 0.2, "доля истории для out-of-sample проверки")
	btMC := flag.Int("monte-carlo", 1000, "число Monte Carlo симуляций (0 = выкл)")
	btTrend := flag.Int("bt-trend", 20, "трендовый фильтр новых входов в корзинном бэктесте: >0 — покупать только выше SMA(N); по умолчанию 20, как в live; 0 — выключено")

	// Парный трейдинг (статарбитраж) — рыночно-нейтральный класс альфы.
	pairsFlag := flag.String("pairs", "", "парный трейдинг: две связанные бумаги через запятую (напр. SBER,SBERP · TATN,TATNP · SNGS,SNGSP); z-score спреда, вход |z|≥порога, дневные свечи")
	pairsYears := flag.Int("pairs-years", 5, "глубина истории пары в годах (--pairs)")
	pairsWindow := flag.Int("pairs-window", 60, "окно z-score спреда, торговых баров (--pairs)")
	pairsEntry := flag.Float64("pairs-entry", 2.0, "порог входа |z| (--pairs)")
	pairsCost := flag.Float64("pairs-cost", 0.4, "полная круговая издержка обеих ног, % (--pairs)")

	// Поток решений и реплей (честная эмуляция на записанной истории).
	recordStream := flag.Bool("record-stream", true, "записывать «поток решений» (снимки котировок и решений каждого цикла) в data/<акк>/quotes/ — сырьё для детерминистического реплея и перебора конфигураций; плюс часовые снимки model.json/predictions.json/tune-live.json")
	decisionAuditDir := flag.String("decision-audit-dir", "", "новый каталог полного журнала решений v2; выключено по умолчанию, только песочница")
	decisionCodeID := flag.String("decision-code-id", "", "SHA256 манифеста исходников для полного журнала решений")
	decisionAuditMiB := flag.Int("decision-audit-mib", 256, "лимит полного журнала решений, MiB (1–1024)")
	decisionAuditRotate := flag.Bool("decision-audit-rotate", false, "новый сегмент журнала Sandbox при смене даты МСК или приближении к лимиту")
	decisionBookTickers := flag.String("decision-book-tickers", "", "тикеры через запятую для записи стакана в журнал решений Sandbox")
	replayStream := flag.String("replay-stream", "", "диагностика legacy-потока за ГГГГ-ММ-ДД или диапазон дней: сравнение направления и количества; неполные снимки не подтверждают точный replay")
	replayCfg := flag.String("replay-config", "", "JSON-пороги для диагностического --replay-stream: {\"MinEntryScore\":0.9,\"RVOLMin\":1.2}; изменение решений и цены через 4ч, не P/L портфеля")

	// 🔍 Аудит: прогон всех 4 блоков на реальных данных по встроенному списку.
	auditFlag := flag.Bool("audit", false, "аудит: прогнать реальные данные за период по встроенному списку акций через все 4 блока, проверить корректность и сформировать отчёт")
	tuneEnrich := flag.Bool("tune-enrich", false, "обогащение истории сделок снимками контекста (система самонастройки, этап 1): для сделок без живого снимка восстановить ликвидность ленты и рыночную широту по 1-минутным raw-барам; результат — обогащённый архив data/<аккаунт>/tune/enriched/ГГГГ/ММ/ДД.json (исходные файлы сделок не изменяются); сделки без raw-данных помечаются «без контекста» и исключаются из обучения")
	autoTune := flag.String("auto-tune", "apply", "контур самонастройки порогов входа (система самонастройки, этап 4): off — выключено; observe — диагностика: бандит копирует статистику ячеек контекста и ПРЕДЛАГАЕТ изменения в param_journal.jsonl, пороги не трогает; apply — живая корректировка порогов (min-score/rvol/обороты/запрет ячейки) по бандит-правилам: один шаг за раз, окно наблюдения 12ч и ≥2 сделок ячейки, ослабление по TTL 7 дней. Замороженные риск-параметры (max-daily-loss, max-pos-share, panic-stop, плечо) не подстраиваются никогда; флаги запуска остаются жёстким дефолтом — конфиг может только ужесточать активную копию")
	tuneMeta := flag.Bool("tune-meta", false, "еженедельная сводка метанаблюдателя (система самонастройки, этап 7): ячейки контекста, улучшившиеся/ухудшевшиеся неделя-к-неделе (винрейт/P·L), список изменений параметров за неделю с причинами и откатами (из param_journal.jsonl), вклад корректировок против дефолтных флагов и вердикт «окупились ли изменения»")
	tuneGates := flag.String("tune-gates", "all", "какие гейты входа включает в расширенную лестницу самонастройки (контур 1, ужесточение по ячейкам контекста): all — все; список имён через запятую: composite-gate, conflict, breadth, max-vol, peak, knife, min-price, no-entry-first, entries-day, cooldown, weak-rvol, weak-comp, ai-min-composite, ai-min-rvol, ai-max-vol, ai-confirm, ai-gate-veto; пустое значение — прежнее поведение (только min-score/rvol/обороты/запрет ячейки). Ужесточаются только ВКЛЮЧЁННЫЕ флаги (порог 0 — параметр вне тюнинга)")
	tuneOpt := flag.Int("tune-opt", 0, "слоёный оптимизатор на N завершённых календарных днях МСК до --tune-opt-asof. Версии отчёта сохраняются в tune/opt-runs внутри выбранного --data")
	tuneOptAsOf := flag.String("tune-opt-asof", "", "верхняя граница исторических данных подбора в RFC3339. По умолчанию используются дни до текущей даты МСК")
	tuneOptArchive := flag.String("tune-opt-archive", "", "каталог зарегистрированного архива свечей для расширенного веб-подбора")
	tuneDiag := flag.Int("tune-diag", 0, "диагностический прогон автонастройки (шаг 1 переработки, 06.10.2026): «только сигналы, без сделок» — распределения значений фильтров на кандидатах входа за N торговых дней, уровни порогов квантилями (10/30/50/70/90%), сырое ожидание сигналов. Отчёт печатается и сохраняется в data/tune/diag-report.json; программа после отчёта завершается")
	tuneDiagTop := flag.Int("tune-diag-top", 12, "сколько самых ликвидных бумаг взять в диагностику (--tune-diag)")
	tuneDiagHorizon := flag.Int("tune-diag-horizon", 30, "горизонт сырого ожидания сигнала в 5-мин барах для --tune-diag (30 = 2.5 часа)")
	tuneMine := flag.Int("tune-mine", 0, "майнинг прибыльных ячеек контекста (07.10.2026): перебор ячеек «тикер × час × RVOL × воля × обороты × широта × VWAP × нож/пик» (1D+2D) на всех кандидатах входа за N торговых дней с сырым форвардом NET издержек; устойчивость — ожидание нужного знака в ≥2 из 3 walk-forward окон и |t|≥1. Отчёт печатается и сохраняется в data/tune/mining-report.json (кнопка «Майнинг ячеек» на /auto-tune — то же самое); программа после отчёта завершается")
	stockTune := flag.Int("stock-tune", 0, "исследование индивидуальных порогов: выбор по development, два последующих диагностических окна forward labels; результаты сохраняются как гипотезы без изменения торгового профиля и без подтверждения портфельной доходности")
	stockTuneDaily := flag.Bool("stock-tune-daily", true, "ежедневное исследование индивидуальных профилей: сохраняет кандидатов без изменения действующих правил; false — только ручной CLI")
	stockTuneDailyDays := flag.Int("stock-tune-daily-days", 60, "глубина истории еженощного пересчёта stock-tune, торговых дней")
	behaviorFetch := flag.Int("behavior-fetch", 0, "сбор 10-летней ДНЕВНОЙ истории по рабочему списку (N торговых дней, ≈2500 = 10 лет) в кэш data/behavior/cache/ — данные для поведенческого слоя (--behavior-study); инкрементально, после отчёта программа завершается")
	behaviorStudy := flag.Bool("behavior-study", false, "исследование поведения бумаг по кэшу data/behavior/cache/ (--behavior-fetch=2500 сначала): гэпы, серии дней, просадки, день недели — пер-бумажные паспорта + неизменяемый research-only кандидат и отчёт в <data>/behavior/research-drafts; активные правила не меняются (гейты: N≥100/150/60 событий, знак эффекта одинаков во всех третях истории); после отчёта программа завершается")
	behaviorOn := flag.Bool("behavior", true, "поведенческий слой (15.10.2026): движок применяет измеренные за 10 лет правила поведения каждой бумаги (реакция дня на гэп, продолжение серий, поведение в просадках) как ужесточение min-score и вето направлений; только ужесточение, причина отсечения — «поведение: …»; при включённом фильтре отсутствующий/повреждённый файл <data>/behavior/stock-behavior.json запрещает новые входы, сокращения сохранены")
	tunePurgeStale := flag.Bool("tune-purge-stale", false, "сохранить исследовательское предложение по устаревшим ограничениям без снятия запретов; затем завершить программу")
	tuneMineTop := flag.Int("tune-mine-top", 12, "сколько самых ликвидных бумаг взять в майнинг (--tune-mine)")
	tuneMineHorizon := flag.Int("tune-mine-horizon", 30, "горизонт форварда в 5-мин барах для --tune-mine")
	regimeSizeScale := flag.Float64("regime-size-scale", 0, "режимозависимый размер позиции в «смене режима» (фаза 4 переработки, 07.10.2026): режим бумаги изменился с прошлого известного → размер входа ×масштаб (например 0.5 = 50%); крупнейшая статья убытков атрибуции — «смена режима» (240 сделок, −111k₽). 0 — выкл")
	regimeAB := flag.Int("regime-ab", 0, "A/B-реплей режимозависимого размера позиции (фаза 4): одна корзина на одних данных дважды — без масштаба и с --regime-size-scale; N — глубина истории в торговых днях")
	edgeReport := flag.Int("edge-report", 0, "диагностика эджа сигнального слоя (фаза 1 переработки, 07.10.2026): все точки срабатывания стратегий на истории raw за N торговых дней (пороги входа НЕ применяются) + закрытые сделки аккаунта «как торговались»; форварды 1ч/6ч/EOD, expectancy брутто, t-статистика, доля положительных, разбивки тикер/час/ячейка, издержки агрессивного и пассивного входа. Артефакты: EDGE.md (корень) + data/edge/edge-report.json; после отчёта программа завершается")
	edgeTop := flag.Int("edge-report-top", 20, "сколько самых ликвидных бумаг (по обороту ₽) взять в edge-отчёт")
	edgeTF := flag.Int("edge-tf", 5, "таймфрейм edge-отчёта в минутах: 5 (базовый), 60 или 1440 (фаза 3 — гипотеза «на старшем ТФ эдж есть»)")
	edgeTFHist := flag.Int("edge-tf-hist", 0, "замер сигнального слоя на старших таймфреймах (фаза 8.2 аудита): N торговых дней истории (60м ≥ 250, 1440м ≥ 750), данные из API MOEX ISS (internal/moex) с дисковым кэшем data/cache/edge-tf/ и инкрементальной докачкой; форварды по ТОРГОВЫМ дням (60м: 1/3/5 дней, 1440м: 5/10/20 дней) + «худший путь» внутри горизонта, дисциплина n<30 и Bonferroni |t|≥3.2 (36 проверок), сюррогат-контроль методики, разбивки тикер/год, целостность данных. Артефакты: EDGE-TF.md (корень) + data/edge/edge-tf.json; после отчёта программа завершается")
	edgeTFHistTop := flag.Int("edge-tf-hist-top", 20, "сколько самых ликвидных бумаг (по обороту ₽ за окно) взять в замер --edge-tf-hist; 0 — без ограничения (все бумаги списка)")
	allShares := flag.Bool("all-shares", false, "использовать список акций Московской биржи (доска TQBR, качается с MOEX ISS; только обыкновенные/привилегированные — без ETF/ПИФов) вместо встроенных 112/конфига — для CLI-режимов сбора (--edge-tf-hist, --collect-minutes); список отсортирован по обороту ₽ за последнюю сессию (самые ликвидные — первыми), так что --minutes-top=N / --edge-tf-hist-top=N дают топ-N ликвидных; без лимита — весь рынок акций")
	collectShares := flag.Bool("collect-shares", false, "скачать с MOEX ISS список акций основной доски (TQBR, без ETF/ПИФов) и записать его в --config рабочим списком (существующие поля sector/priority/tinkoff/lot сохраняются); программа завершается")
	collectMinutes := flag.Int("collect-minutes", 0, "сбор ПОМИНУТНЫХ (1 мин) свечей за N календарных лет по рабочему списку НАПРЯМУЮ в raw-архив ИИ-модула ai_strategy_data/raw/<ГГГГ>/<ММ>/<ДД>/<тикер>.txt (полный формат: время|O|H|L|C|V|14 индикаторов|выходы стратегий — как encodeLine; каталог — через --ai-config, default ./ai_strategy_data): собранные годы сразу читаются ИИ-модулом (обучение/переобучение) и ИИ-прогнозом. Инкрементальная докачка от последнего записанного дня (записанные дни не пересчитываются), сохранение после каждого тикера (обрыв/перезапуск не теряет готовое). Объём ~1.3–1.8 млн баров/тикер (~15–25 мин/тикер при RPS 4, десятки ГБ на весь рынок) — считать по одному тикеру и повторным запуском докачивать. Список бумаг: --all-shares или конфиг/дефолт. После прохода программа завершается")
	minutesRPS := flag.Float64("minutes-rps", 4, "запросов в секунду к MOEX ISS при --collect-minutes (лимит бесплатного API)")
	minutesTop := flag.Int("minutes-top", 0, "сколько бумаг списка взять в --collect-minutes (0 — все; с --all-shares без явного лимита дефолт — топ-112 ликвидных по обороту ₽, см. --all-shares)")
	minutesForceFull := flag.Bool("minutes-force-full", false, "при --collect-minutes качать КАЖДЫЙ тикер полным прогоном от начала окна (без инкрементальной докачки): использовать, чтобы закрыть дыры/артефакты, оставленные ранними версиями сборщика")
	profilePath := flag.String("profile", "", "применить пресет параметров из JSON-файла: flags переопределяют дефолты и уступают явным CLI-флагам; режим, счёт, ключи и пути состояния задаются только CLI; обязательные LIVE-лимиты должны быть явно заданы владельцем в CLI")
	portfolioProfile := flag.Bool("portfolio-profile", false, "загрузить выбранную проверенную версию торгового профиля при запуске песочницы")
	portfolioKey := flag.String("portfolio-profile-key", "", "открытый ключ Ed25519 независимой проверки профиля в hex")
	edgeExit := flag.Bool("edge-exit", false, "замер ПРАВИЛ ВЫХОДА на живой паре фазы 8.2 (фаза 8.3 аудита): входы ЗАМОРОЖЕНЫ (кэш data/cache/edge-tf/, тот же CollectTFLong, окно 400 — сеть не используется), перебор выходов поэтапный A→B→C (стопы 4×ATR+3 фикс-%, цели 1–3R на лучшем стопе, трейлинг 0.5–2×ATR на лучшем стопе+цели), дисциплина n<30 и Bonferroni |t|≥3.7 (165 проверок), сюррогат-база вычитается, устойчивость по годам/месяцам, walk-forward (60м: 60 ТД, 1440м: 250 ТД), пассивный вход полспреда 0.15%%. Артефакты: EDGE-EXIT.md (корень) + data/edge/edge-exit.json; после отчёта программа завершается")
	swingRef := flag.Bool("swing-ref", false, "свинг-профиль 1440м — референсный тайминг входа (фаза 8.4, шаг 3): на тех же данных и точках, что 8.3 (кэш data/cache/edge-tf/1440, три живые пары — моментум/отскок-тренд/композит на 20д), три стратегии выхода «стоп 8% + цель 2R» гоняются ДВАЖДЫ: по допущению 8.3 (вход по закрытию сигнального бара) и по реальному таймингу (вход по ОТКРЫТИЮ следующего торгового дня — сигнал по дневному закрытию формируется только после торгов). Разница net-ожиданий — «цена допущения» (гэпы D→D+1) отдельной строкой; пассивный вход полспреда — доля исполнения. Артефакт: data/edge/edge-swing-ref.json; после отчёта программа завершается")
	swingMargin := flag.Bool("swing-margin", false, "свинг-профиль 1440м — шорт-эдж под плату за перенос (фаза 8.5, шаг 3): по шорт-сделкам референса (8.3/8.4, вход по open D+1) вычитается пер-сделочная маржинальная плата fee = ставка×держание/365 на занятый объём (12/18/25% годовых) и пересчитывается нетто expectancy/t/PF/win против бэктеста. Показывает, выживает ли шорт-эдж после платы за заём бумаги. Артефакт: data/edge/edge-swing-margin.json; после отчёта программа завершается")
	proactiveAB := flag.Int("proactive-ab", 0, "A/B-бэктест проактивного контура (ТЗ Часть B, шаг 4): прогон A без контура против B с контуром (план сессии B1 + ветки уровней B2 на статических правилах) по walk-forward окнам 20+7 со сдвигом; вердикт по ТЗ Часть C: B лучше A по ожиданию минимум на 2 окнах и контрфактика отклонённых хуже одобренных, иначе СТОП. N — глубина истории в торговых днях; отчёт в data/tune/proactive-ab.json")
	ruleAB := flag.Int("rule-ab", 0, "A/B-замер правила S2_scale_out на корзине (этап 4 ТЗ 13.10.2026): A — база, B — база + правило (частичная фиксация 50% при «раздаче на пике»); три walk-forward окна 12+5 сдвиг 5. Критерий: B лучше A на ≥2 окнах и не хуже на третьем. N — глубина истории в днях; отчёт data/tune/rule-ab.json")
	filterAudit := flag.Int("filter-audit", 0, "аудит фильтров входа по журналу кандидатов (этап 2а/2б ТЗ 13.10.2026): контрфактический P&L каждого отклонённого кандидата (вход по сигнальной цене, стоп ATR14 не уже min-stop-pct, тейк 2R, time-stop 3ч, издержки по модели раздела 8), группировка по причине отказа и ячейкам бандита; правило отложенного входа 2б с гейтом. N — глубина журнала в днях; отчёт data/tune/filter-audit.json")
	branchMine := flag.Int("branch-mine", 0, "майнинг правил ведения позиции по ветвям («ведение по ветвям», 13.10.2026): по закрытым сделкам и минутным барам измеряет, в каких состояниях позиции выход сейчас был бы лучше фактического держания; правила-кандидаты с walk-forward гейтом (знак на 2+ из 3 окон). N — глубина истории в днях; отчёт в data/tune/branch-manage.json и на странице /proactive")
	proactiveABTop := flag.Int("proactive-ab-top", 15, "сколько самых ликвидных бумаг взять в A/B (--proactive-ab)")
	tuneNight := flag.Bool("tune-night", false, "ночной автоподбор контура 2 (система самонастройки, этап 5): координатный спуск по глобальным порогам (min-score/rvol/обороты) на свежих сделках, метрика Calmar после издержек, walk-forward гейт (худшее OOS-окно отрицательное → конфиг не применяется), дифф кандидата против текущего профиля с ожидаемым эффектом. В живом движке (--auto-tune=apply) та же проверка запускается фоновой горутиной в ночном окне МСК, прошедший гейт кандидат едет на однодневную shadow-канарейку")
	tuneSimDays := flag.Int("tune-sim-days", 0, "офлайн-исследование за N полных календарных дней МСК до даты --tune-sim-asof (по умолчанию сегодня): отдельный40-дневный прогрев не входит в сделки/метрики; требуется basket-research-profile и реестр. Полный отчёт выбирается атомарно в data/tune/simulation-reports; предложения не применяются к торговле автоматически")
	tuneReplay := flag.Bool("tune-replay", false, "оффлайн-реплей адаптера самонастройки (система самонастройки, этап 3): прокручивает историю сделок по дням, адаптер каждый день видит только ранее закрытые сделки и фильтрует входы дня; метрики против замороженного дефолта (net P/L, PF, max DD, Sharpe, число сделок) + walk-forward по 4 фолдам; вердикт «применим/остаётся в наблюдении»; заодно пишет начальную таблицу data/tune/tune-config.json (статус bootstrap-proposed, движку не применяется)")
	tuneReport := flag.Bool("tune-report", false, "отчёт атрибуции сделок (система самонастройки, этап 2): каждая закрытая сделка разбирается по снимку контекста входа (час МСК, режим, ликвидность, волатильность, широта, гейты) и получает диагноз одной из категорий: «вход слишком рано», «вход слишком поздно», «вход не нужен был вообще», «типер-специфика», «смена режима рынка»; плюс проверка известных эффектов (вечерние входы, копеечные бумаги, утро). Ничего не корректирует; перед отчётом обновляет обогащённый архив (как --tune-enrich)")
	auditReport := flag.String("audit-report", "AUDIT.md", "путь к файлу отчёта аудита (markdown)")
	auditDays := flag.Int("audit-days", 180, "глубина аудита в днях (по умолчанию 180 — полгода)")
	auditTopN := flag.Int("audit-top", 100, "сколько наиболее ликвидных бумаг участвует в аудите")
	auditInterval := flag.Int("audit-interval", 5, "интервал свечи в минутах для аудита (60 — часовые, 1440 — дневные)")
	flag.Parse()
	if err := retainDashboardAccountLock(*dashboardLockFD); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := rejectLegacyCrossSectionalFlags(flag.CommandLine); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := validateOvernightDiagnosticFlags(*overnightFlag, *interval); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *candleVolumeConfig != "" && (*live || !*sandbox) {
		fmt.Fprintln(os.Stderr, "конфигурация объёмов разрешена только в Sandbox")
		os.Exit(2)
	}
	ownerStartupFlags := explicitStartupFlags(flag.CommandLine)
	regimeSizeScaleGlobal = *regimeSizeScale // зеркало флага в корзинную эмуляцию (фаза 4)
	if err := applyStartupRiskConfig(*riskConfigPath, ownerStartupFlags["risk-config"], ownerStartupFlags); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	// Пресет параметров (фаза 8.4): применяется сразу после разбора флагов, чтобы
	// все ветки (автоторговля, бэктесты, офлайн-инструменты) видели профильные
	// значения. Профиль не меняет дефолты: он работает только когда --profile задан
	// явно и уступает явным флагам командной строки (см. applyProfile).
	if *profilePath != "" {
		if err := applyStartupProfile(*profilePath, ownerStartupFlags); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	var selectedPortfolio *selectedPortfolioProfile
	if *portfolioProfile {
		if *profilePath != "" || !*tradeFlag || !*sandbox || *live || *brokerKind != "tinkoff" {
			fmt.Fprintln(os.Stderr, "проверенный профиль применяется в песочнице Т-Инвестиций с --trade")
			os.Exit(2)
		}
		store, err := newPortfolioReleaseStore(*dataDir, *account, *portfolioKey)
		if err == nil {
			selectedPortfolio, err = store.loadSelected(time.Now())
		}
		if err == nil {
			err = applyPortfolioPreset(selectedPortfolio.Preset(), ownerStartupFlags)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if selectedPortfolio.RecoveryOnly() {
			log.Printf("[auto-tune] профиль %s загружен для восстановления. Новые входы закрыты", selectedPortfolio.ID())
		} else {
			log.Printf("[auto-tune] выбран проверенный профиль %s", selectedPortfolio.ID())
		}
	}
	idayCfg, err := readIntradayMargins(nil, flag.CommandLine)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *sandboxObservers && (!*webFlag || !*sandbox || *live || *brokerKind != "tinkoff" || !*tradeFlag) {
		fmt.Fprintln(os.Stderr, "наблюдение требует веб-панель и торговый движок в песочнице Т-Инвестиций")
		os.Exit(2)
	}
	if *showRiskConfig {
		if err := writeStartupRiskConfiguration(os.Stdout, flag.CommandLine); err != nil {
			fmt.Fprintln(os.Stderr, "не удалось показать конфигурацию риска")
			os.Exit(2)
		}
		return
	}
	strategyEnabled, strategyErr := strategyFlagSet(*strategyInclude, *strategyExclude)
	if err := validateStartupExecutionMode(*executeMode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if strategyErr != nil {
		fmt.Fprintln(os.Stderr, strategyErr)
		os.Exit(2)
	}
	openingRangeMode := false
	for name, enabled := range strategyEnabled {
		openingRangeMode = openingRangeMode || (enabled && strategy.IsOpeningRange(name))
	}
	if openingRangeMode && (selectedPortfolio == nil || *interval != 1 || *candleVolumeConfig == "" || (*execConfirm > 0 && *execHold > 0)) {
		fmt.Fprintln(os.Stderr, "Для ORB нужен выбранный проверенный профиль Sandbox с закрытыми M1 и выключенным повторным подтверждением входа")
		os.Exit(2)
	}
	if err := validateDecisionAuditOptions(*decisionAuditDir, *decisionCodeID, *sandbox, *live, *tradeFlag, *brokerKind, *decisionAuditMiB); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *decisionAuditRotate && (*decisionAuditDir == "" || *decisionAuditMiB > runtimeChainMaxBytes>>20) {
		fmt.Fprintln(os.Stderr, "--decision-audit-rotate требует --decision-audit-dir и лимит сегмента до 256 MiB")
		os.Exit(2)
	}
	if *decisionBookTickers != "" && *decisionAuditDir == "" {
		fmt.Fprintln(os.Stderr, "--decision-book-tickers требует --decision-audit-dir")
		os.Exit(2)
	}

	if *backtestFlag || *walkForwardFlag || *backtestBasketFlag || *sweepFlag {
		if err := requireBasketResearchDeclaration(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	startupAI := newStartupAIConfiguration(*aiConfigPath)
	if !*collectEvidence {
		if err := startupAI.Preflight(*aiStrategy || *sandboxObservers); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	optMarket := optimizerMarketInputs{rawDir: *rawDir, lotCache: *figiCache}
	if *tuneOptAsOf != "" {
		at, err := time.Parse(time.RFC3339Nano, *tuneOptAsOf)
		if err != nil || at.After(time.Now()) {
			fmt.Fprintln(os.Stderr, "Нужна дата --tune-opt-asof в RFC3339 до текущего времени.")
			os.Exit(2)
		}
		optMarket.asOf = at
	}
	if optMarket.lotCache == "" && *account != "" && !flagSet("figi-cache") {
		optMarket.lotCache = filepath.Join(*dataDir, sanitizeAccount(*account), "figi_cache.json")
	}
	// Слоёный оптимизатор: полный цикл и выход (шаги 3-4 переработки, 06.10.2026).
	if *tuneOpt > 0 {
		var aiOpt *aistrat.AIStrategy
		if *aiStrategy {
			if aiCfg, err := startupAI.Load(); err == nil {
				aiOpt = aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
				if err := aiOpt.LoadModelOnly(); err != nil {
					log.Printf("[tune-opt] модель нейросети не загружена (%v) — симуляция по технабору", err)
					aiOpt = nil
				}
			}
		}
		if err := runTuneOptCLI(*tuneOpt, 12, aiOpt, *dataDir, *configPath, optMarket); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}

	// Диагностический прогон автонастройки: отчёт и выход (шаг 1 переработки, 06.10.2026).
	if *tuneDiag > 0 {
		var aiDiag *aistrat.AIStrategy
		if *aiStrategy {
			if aiCfg, err := startupAI.Load(); err == nil {
				aiDiag = aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
				if err := aiDiag.LoadModelOnly(); err != nil {
					log.Printf("[tune-diag] модель нейросети не загружена (%v) — диагностика по технабору", err)
					aiDiag = nil
				}
			}
		}
		runTuneDiagCLI(*tuneDiag, *tuneDiagTop, *tuneDiagHorizon, aiDiag)
		return
	}

	// Чистка устаревших запретов контура 1: отчёт и выход (13.10.2026).
	if *tunePurgeStale {
		tp, err := tune.NewLiveProvider(*dataDir, tune.ModeApply, true)
		if err != nil {
			log.Fatalf("[tune-purge] провайдер самонастройки: %v", err)
		}
		tp.PurgeStale(time.Now())
		if review := tp.SnapshotTable().PolicyReview; review != nil && review.Source == "purge" {
			log.Printf("[tune-purge] кандидат %s; ошибка %s; торговые ограничения сохранены", review.ID, review.Error)
		} else {
			log.Printf("[tune-purge] новых кандидатов на проверку нет; торговые ограничения сохранены")
		}
		tp.Close()
		return
	}

	// Майнинг прибыльных ячеек контекста: отчёт и выход (07.10.2026).
	if *tuneMine > 0 {
		var aiMine *aistrat.AIStrategy
		if *aiStrategy {
			if aiCfg, err := startupAI.Load(); err == nil {
				aiMine = aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
				if err := aiMine.LoadModelOnly(); err != nil {
					log.Printf("[tune-mine] модель нейросети не загружена (%v) — майнинг по технабору", err)
					aiMine = nil
				}
			}
		}
		runTuneMineCLI(*tuneMine, *tuneMineTop, *tuneMineHorizon, aiMine)
		return
	}

	// Индивидуальная самонастройка бумаг (14.10.2026): паспорта + пер-тикерная
	// калибровка порогов по их собственной истории; отчёт и выход.
	if *stockTune > 0 {
		var aiMine *aistrat.AIStrategy
		if *aiStrategy {
			if aiCfg, err := startupAI.Load(); err == nil {
				aiMine = aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
				if err := aiMine.LoadModelOnly(); err != nil {
					log.Printf("[stock-tune] модель нейросети не загружена (%v) — калибровка по технабору", err)
					aiMine = nil
				}
			}
		}
		runStockTuneCLI(*stockTune, *tuneMineTop, *tuneMineHorizon, *dataDir, aiMine)
		return
	}

	// A/B режимозависимого размера в «смене режима» (фаза 4, 07.10.2026).
	if *regimeAB > 0 {
		regimeSizeScaleGlobal = *regimeSizeScale
		runRegimeABCLI(*regimeAB, 15, *regimeSizeScale)
		return
	}

	// Сбор 10-летней дневной истории для поведенческого слоя.
	if *behaviorFetch > 0 {
		stocks, err := loadStocks(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		runBehaviorFetchCLIAt(behaviorPaths{Data: *dataDir, Raw: simRawRoot}, *behaviorFetch, stocks)
		return
	}

	// Исследование поведения бумаг: отчёт + файл правил.
	if *behaviorStudy {
		stocks, err := loadStocks(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cfg, err := startupAI.Load()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		runBehaviorStudyCLIAt(behaviorPaths{Data: *dataDir, Raw: filepath.Join(cfg.BaseDir(), "raw")}, stocks)
		return
	}

	// Диагностика эджа сигнального слоя: отчёт и выход (фаза 1, 07.10.2026).
	if *edgeReport > 0 {
		runEdgeReportCLI(*edgeReport, *edgeTop, *edgeTF)
		return
	}

	// Скачать полный список акций MOEX и записать его рабочим списком в конфиг.
	if *collectShares {
		if err := collectSharesToConfig(*configPath); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// Сбор ПОМИНУТНЫХ (1 мин) свечей за N лет в raw-архив ИИ-модула с инкрементальной докачкой.
	if *collectMinutes > 0 {
		var stocks []Stock
		var err error
		if *allShares {
			stocks, err = allSharesStocks()
		} else {
			stocks, err = loadStocks(*configPath)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		aiCfg, aierr := startupAI.Load()
		if aierr != nil {
			fmt.Fprintln(os.Stderr, aierr)
			os.Exit(1)
		}
		top := *minutesTop
		if top == 0 || (*allShares && !flagSet("minutes-top")) {
			top = len(stocks) // 0 или --all-shares без лимита — все бумаги списка
		}
		runCollectMinutesCLI(stocks, *collectMinutes, *minutesRPS, top, aiCfg, *minutesForceFull)
		return
	}

	// Замер старших ТФ на длинной истории (фаза 8.2 аудита): отчёт и выход.
	// Список бумаг: весь рынок (--all-shares, качается с MOEX) или конфиг/дефолт.
	if *edgeTFHist > 0 {
		var stocks []Stock
		var err error
		if *allShares {
			stocks, err = allSharesStocks()
		} else {
			stocks, err = loadStocks(*configPath)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		top := *edgeTFHistTop
		if top == 0 || (*allShares && !flagSet("edge-tf-hist-top")) {
			top = len(stocks) // 0 или --all-shares без лимита — все бумаги списка
		}
		runEdgeTFHistCLI(*edgeTFHist, top, *edgeTF, stocks)
		return
	}

	// Правила выхода на живой паре фазы 8.2 (фаза 8.3 аудита): отчёт и выход.
	if *edgeExit {
		runEdgeExitCLI()
		return
	}

	// Свинг-профиль 1440м — референсный тайминг входа (фаза 8.4, шаг 3): отчёт и выход.
	if *swingRef {
		runSwingRefCLI()
		return
	}

	// Свинг-профиль 1440м — шорт-эдж под плату за перенос (фаза 8.5, шаг 3): отчёт и выход.
	if *swingMargin {
		runSwingMarginCLI()
		return
	}

	// A/B проактивного контура: отчёт и выход (шаг 4, 06.10.2026).
	if *proactiveAB > 0 {
		var aiAB *aistrat.AIStrategy
		if *aiStrategy {
			if aiCfg, err := startupAI.Load(); err == nil {
				aiAB = aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
				if err := aiAB.LoadModelOnly(); err != nil {
					log.Printf("[proactive-ab] модель нейросети не загружена (%v) — A/B по технабору", err)
					aiAB = nil
				}
			}
		}
		runProactiveABCLI(*proactiveAB, *proactiveABTop, aiAB)
		return
	}

	if *branchMine > 0 {
		runBranchMineCLI(*dataDir, *branchMine)
		return
	}

	if *filterAudit > 0 {
		runFilterAuditCLI(*dataDir, *filterAudit)
		return
	}

	if *ruleAB > 0 {
		var aiAB *aistrat.AIStrategy
		if *aiStrategy {
			if aiCfg, err := startupAI.Load(); err == nil {
				aiAB = aistrat.NewAIStrategy(aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
				if err := aiAB.LoadModelOnly(); err != nil {
					log.Printf("[rule-ab] модель нейросети не загружена (%v) — прогон по технабору", err)
					aiAB = nil
				}
			}
		}
		runRuleABCLI(*ruleAB, *proactiveABTop, aiAB)
		return
	}

	// Консоль в стиле OpenAI (Codex CLI) с первого же лога: dim-время HH:MM:SS и
	// совместимость со спиннером (console_openai.go). До InitDebugLog — тот маршрутит
	// вывод через oai-обёртку и в файл debug.log.
	oaiInitConsole()

	// Быстрая валидация экономически значимых флагов. Отрицательные комиссии или
	// лимиты могут превратить бэктест в фантастику, а риск — в неуправляемый.
	type fraction struct {
		name  string
		value float64
		allow bool // допустимо ли значение 0
	}
	fractions := []fraction{
		{"--commission", *commissionPct, true},
		{"--spread", *spreadPct, true},
		{"--slippage", *slippagePct, true},
		{"--risk-per-trade", *riskPerTrade, false},
		{"--risk-max-pos-share", *riskMaxPosShare, false},
		{"--risk-max-short-share", *riskMaxShortShare, true},
		{"--risk-max-daily-loss", *riskMaxDaily, true},
		{"--risk-max-drawdown", *riskMaxDrawdown, true},
		{"--max-share", *maxShare, true},
	}
	for _, f := range fractions {
		if !validFractionFlag(f.value, f.allow) {
			fmt.Fprintf(os.Stderr, "некорректное значение %s=%.4g: ожидалось число от 0 до 1%s\n",
				f.name, f.value, map[bool]string{false: " (>0)", true: ""}[f.allow])
			os.Exit(2)
		}
	}
	if math.IsNaN(*shortLeverage) || math.IsInf(*shortLeverage, 0) || *shortLeverage < 1 {
		fmt.Fprintf(os.Stderr, "некорректное значение --short-leverage=%.4g: минимум 1\n", *shortLeverage)
		os.Exit(2)
	}
	if !validFractionFlag(*scaleFirst, true) {
		fmt.Fprintf(os.Stderr, "некорректное значение --scale-first=%.4g: ожидалась доля от 0 до 1\n", *scaleFirst)
		os.Exit(2)
	}
	if *interval <= 0 {
		fmt.Fprintf(os.Stderr, "некорректное значение --interval=%d: должно быть > 0 минут\n", *interval)
		os.Exit(2)
	}
	if *maxEntriesDay < 0 || *maxEntryAttempts < 0 || *minEntryInterval < 0 {
		fmt.Fprintln(os.Stderr, "лимиты количества и частоты входов не могут быть отрицательными")
		os.Exit(2)
	}
	captureFrom, captureTo, captureErr := validateEvidenceCaptureRequest(*collectEvidence, *tradeFlag, *evidenceFrom, *evidenceTo)
	if captureErr != nil {
		fmt.Fprintln(os.Stderr, captureErr)
		os.Exit(2)
	}
	if *daysBack <= 0 {
		fmt.Fprintf(os.Stderr, "некорректное значение --history=%d: должно быть > 0 дней\n", *daysBack)
		os.Exit(2)
	}
	if *btYears <= 0 {
		fmt.Fprintf(os.Stderr, "некорректное значение --backtest-years=%d: должно быть > 0\n", *btYears)
		os.Exit(2)
	}
	if *auditDays <= 0 || *auditTopN < 0 || *auditInterval <= 0 {
		fmt.Fprintln(os.Stderr, "некорректные параметры аудита: --audit-days и --audit-interval должны быть > 0, --audit-top >= 0")
		os.Exit(2)
	}

	// Аудит — автономный режим: работает без --account и без настройки брокера,
	// так как сам скачивает данные, синтезирует сделки и обучает обе нейросети.
	if *auditFlag {
		os.Exit(runAudit(*auditReport, *auditDays, *auditTopN, *auditInterval))
	}

	// Обогащение истории сделок снимками контекста (система самонастройки, этап 1):
	// автономный режим без брокера — читает data/<аккаунт>/ГГГГ/ММ/ДД.json,
	// восстанавливает контекст старых сделок по 1-минутным raw-барам и пишет
	// обогащённый архив в data/<аккаунт>/tune/enriched/… (исходники не меняются).
	if *tuneEnrich {
		rawRoot := "ai_strategy_data/raw"
		st, err := tunehist.Enrich(*dataDir, rawRoot, log.Printf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tune-enrich: %v\n", err)
			os.Exit(1)
		}
		log.Printf("[tune-enrich] файлов %d, сделок %d: со снимком %d, восстановлено %d, без контекста %d (архив: %s/tune/enriched)",
			st.Files, st.Trades, st.Snapshotted, st.Restored, st.NoContext, *dataDir)
		return
	}

	// Отчёт атрибуции сделок (система самонастройки, этап 2): разбирает каждую
	// закрытую сделку по снимку контекста входа, ставит диагноз одной из категорий
	// («рано»/«поздно»/«не нужен»/«типер»/«смена режима») и проверяет воспроизведение
	// известных эффектов. Ничего не корректирует — только группирует и печатает.
	if *tuneReport {
		rawRoot := "ai_strategy_data/raw"
		if st, err := tunehist.Enrich(*dataDir, rawRoot, log.Printf); err != nil {
			fmt.Fprintf(os.Stderr, "tune-report: обогащение не удалось: %v\n", err)
			os.Exit(1)
		} else {
			log.Printf("[tune-report] обогащение: файлов %d, сделок %d, восстановлено %d, без контекста %d",
				st.Files, st.Trades, st.Restored, st.NoContext)
		}
		all, err := tune.LoadEnriched(*dataDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tune-report: %v\n", err)
			os.Exit(1)
		}
		tune.Report(all, os.Stdout)
		return
	}

	// Оффлайн-реплей адаптера (система самонастройки, этап 3): прокручивает
	// историю по дням, в каждый день адаптер видит только сделки, закрытые ранее,
	// строит таблицы политик и фильтрует входы дня. Сравнение с замороженным
	// прогоном дефолтов (net P/L, PF, DD, Sharpe, число сделок) + walk-forward
	// по фолдам. Вердикт: адаптер включается в бой только если на реплее его
	// корректировки улучшали результат; иначе остаётся в наблюдении.
	if *tuneSimDays > 0 {
		if _, err := os.Stat(*rawDir); err != nil {
			fmt.Fprintf(os.Stderr, "tune-sim: нет каталога raw-данных %s\n", *rawDir)
			os.Exit(1)
		}
		if err := runTuneSim(*dataDir, *tuneSimDays); err != nil {
			fmt.Fprintf(os.Stderr, "tune-sim: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Грид-перебор комбинаций порогов входа (поиск прибыльной конфигурации):
	// train-окно перебирает, тестовое окно выносит вердикт. См. tune_grid.go.
	if *tuneGridDays > 0 {
		if _, err := os.Stat(simRawRoot); err != nil {
			fmt.Fprintf(os.Stderr, "tune-grid: нет каталога raw-данных %s\n", simRawRoot)
			os.Exit(1)
		}
		if err := runTuneGrid(*dataDir, *tuneGridDays); err != nil {
			fmt.Fprintf(os.Stderr, "tune-grid: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if *tuneReplay {
		all, err := tune.LoadEnriched(*dataDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tune-replay: %v\n", err)
			os.Exit(1)
		}
		res := tune.Replay(all, 4, tune.DefaultBootstrap)
		tune.PrintReplay(res, os.Stdout)
		// Артефакт bootstrap: стартовая таблица по ВСЕЙ истории (предложение,
		// движку не применяется — включение таблиц решает этап 4 с его окнами
		// наблюдения и самоокупаемостью).
		tablePath := filepath.Join(*dataDir, "tune", "tune-config.json")
		tbl := tune.BuildTable(all, tune.DefaultBootstrap)
		if err := tbl.SaveJSON(tablePath); err != nil {
			log.Printf("[tune-replay] таблица не сохранена: %v", err)
		} else {
			log.Printf("[tune-replay] начальная таблица: %s (%d ячеек, %d осей, статус %s)", tablePath, len(tbl.Cells), len(tbl.Axes), tbl.Status)
		}
		return
	}

	// Валидация режима самонастройки (этап 4): off | observe | apply.
	if *autoTune != tune.ModeOff && *autoTune != tune.ModeObserve && *autoTune != tune.ModeApply {
		fmt.Fprintf(os.Stderr, "недопустимый --auto-tune %q: доступно off|observe|apply\n", *autoTune)
		os.Exit(2)
	}

	// Ночной автоподбор контура 2 (система самонастройки, этап 5) — ручной запуск:
	// координатный спуск по глобальным порогам на свежих сделках, walk-forward гейт,
	// дифф кандидата против текущего профиля. Фоновый запуск делает та же функция
	// из живого движка (--auto-tune=apply, ночное окно МСК).
	if *tuneNight {
		if st, err := tunehist.Enrich(*dataDir, "ai_strategy_data/raw", log.Printf); err != nil {
			fmt.Fprintf(os.Stderr, "tune-night: обогащение не удалось: %v\n", err)
			os.Exit(1)
		} else {
			log.Printf("[tune-night] обогащение: файлов %d, сделок %d, восстановлено %d", st.Files, st.Trades, st.Restored)
		}
		all, err := tune.LoadEnriched(*dataDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tune-night: %v\n", err)
			os.Exit(1)
		}
		bases := tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover}
		cand := tune.NightSweep(all, bases, tune.DefaultSweepGrid, 3)
		if path, err := tune.SaveNightDiagnostic(*dataDir, cand); err != nil {
			fmt.Fprintf(os.Stderr, "tune-night: diagnostic persistence failed: %v\n", err)
			os.Exit(1)
		} else {
			fmt.Printf("Диагностический артефакт: %s\n", path)
		}
		fmt.Printf("═══ НОЧНОЙ АВТОПОДБОР (контур 2) ═══\nсделок %d, окон walk-forward %d\n", len(all), len(cand.Folds))
		for i, f := range cand.Folds {
			fmt.Printf("  OOS-окно %d %s…%s: base P/L %+.0f₽ PF %.2f | кандидат P/L %+.0f₽ PF %.2f | Δ %+.0f₽\n",
				i+1, f.TestFrom, f.TestTo, f.Base.PnL, f.Base.PF, f.Adapt.PnL, f.Adapt.PF, f.Adapt.PnL-f.Base.PnL)
		}
		fmt.Printf("Кандидат: %s\n", cand.String(bases))
		if cand.WFOk {
			fmt.Println("ВЕРДИКТ: диагностическое сравнение окон пройдено. Это не VALIDATED_OOS; автоприменения нет. Нужны независимая проверка портфеля и контролируемый выпуск.")
		} else {
			fmt.Printf("ВЕРДИКТ: диагностическое сравнение не пройдено; конфиг не применяется: %s\n", cand.Evidence.Reason)
		}
		return
	}

	// Еженедельная сводка метанаблюдателя (система самонастройки, этап 7):
	// какие ячейки контекста улучшились/ухудшились неделя-к-неделе, какие
	// параметры система меняла (из param_journal.jsonl) и окупились ли
	// изменения (вклад корректировок против дефолтов). Бесстатен: источники —
	// enriched-архив и журнал.
	if *tuneMeta {
		all, err := tune.LoadEnriched(*dataDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tune-meta: %v\n", err)
			os.Exit(1)
		}
		bases := tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover}
		tbl, _ := tune.LoadTable(filepath.Join(*dataDir, "tune", "tune-live.json"))
		if tbl == nil {
			tbl = &tune.LiveTable{Cells: map[string]*tune.CellState{}, Axes: map[string]*tune.CellState{}}
		}
		rep := tune.MetaObserve(all, bases, tbl, filepath.Join(*dataDir, "tune", "param_journal.jsonl"), time.Now())
		tune.PrintMeta(rep, os.Stdout)
		return
	}

	if err := validateTradingMode(*brokerKind, *live, *sandbox, *liveConfirm, *liveCapital); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := validateLiveFlagProvenance(*live || !*sandbox, ownerStartupFlags); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := validateLiveRiskLimits(*live || !*sandbox, liveRiskLimits{
		DailyLoss: *riskMaxDaily, Drawdown: *riskMaxDrawdown, PositionShare: *riskMaxPosShare, PerTradeRisk: *riskPerTrade,
		EntriesDay: *maxEntriesDay, AttemptsDay: *maxEntryAttempts, MinInterval: *minEntryInterval,
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	// --sweep-wf — specialized режим внутри свипа. Разрешаем запуск только с этим
	// флагом: иначе пользователь получал «Укажите режим работы», хотя флаг описан
	// как самостоятельный режим валидации.
	if *sweepWF {
		*sweepFlag = true
	}
	var startupProactive proactive.Settings
	var proactiveStartupBlocked bool
	if !*collectEvidence {
		var err error
		startupProactive, proactiveStartupBlocked, err = proactiveSettingsForRuntime(*dataDir, *proactiveOn, *webFlag || *guiFlag, *sandbox, *live)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if proactiveStartupBlocked {
			log.Printf("[proactive] %s / %s; Sandbox dashboard will start with new entries held and this module disconnected", startupProactive.Evidence.Status, startupProactive.Evidence.Reason)
		}
	}

	// Идентификатор счёта обязателен: по нему разделяется хранение сделок
	// (data/<аккаунт>/…) и статистика «Аналитики».
	if *account == "" {
		fmt.Fprintln(os.Stderr, "параметр --account обязателен: укажите идентификатор счёта (например --account main или --account sandbox)")
		os.Exit(2)
	}

	startupBehavior := newStartupBehaviorConfiguration(*dataDir, *behaviorOn && (*tradeFlag || *webFlag || *guiFlag) && !*collectEvidence, time.Now())
	behaviorSource := startupBehavior.Evidence() // one read, before broker/model I/O
	if behaviorSource.EntryBlocked {
		log.Printf("[behavior] %s: %s; startup will hold new entries", behaviorSource.Status, behaviorSource.Reason)
	}

	debugEnabled = *debugFlag // включаем подробный лог, если задан --debug

	ctx, stop := applicationSignalContext()
	defer stop()

	// Блок данных/исполнения: устойчивый клиент к бирже (таймаут + ретраи + RPS).
	client := moex.NewResilient(20*time.Second,
		datacenter.RetryOpts{Attempts: *retries, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second},
		*rps)

	// Блок рисков: конфиг из флагов + «чёрные» даты.
	riskCfg := risk.DefaultConfig()
	riskCfg.PerTradeRisk = *riskPerTrade
	riskCfg.MaxPosShare = *riskMaxPosShare
	riskCfg.MaxShortShare = *riskMaxShortShare
	riskCfg.UseVolStop = *riskUseVolStop
	riskCfg.StopPct = *riskStopPct
	riskCfg.TakePct = *riskTakePct
	riskCfg.MaxDailyLoss = *riskMaxDaily
	riskCfg.MaxDrawdown = *riskMaxDrawdown
	// Плечо шорта должно быть одинаковым в расчёте размера и в контроле маржи корзины;
	// иначе --short-leverage менял бюджет только на одном этапе.
	riskCfg.ShortLeverage = *shortLeverage
	// Рыночное гейтирование входов (блок «рынок закрыт») привязано к внутридневному
	// режиму: при --intraday=false торговые часы не ограничивают создание заявок по
	// рекомендациям (вход разрешён и вне сессии 10:00–22:45). Явный --trade-on-gap
	// по-прежнему работает.
	riskCfg.TradeOnGap = *tradeOnGap || !*intradayFlag
	if *blackoutFile != "" {
		riskCfg.Blackouts = readDates(*blackoutFile)
	}
	riskEng := risk.New(riskCfg)

	// Блок исполнения: модель комиссий/спреда/скольжения.
	costModel := execution.CostModel{CommissionPct: *commissionPct, SpreadPct: *spreadPct, SlippagePct: *slippagePct}

	// Блок внутридневной торговли: принудительный выход до закрытия торгового дня.
	var iday *intraday.Session
	if *intradayFlag {
		for _, t := range strings.Split(*intradayHold, ",") {
			if t = strings.TrimSpace(t); t != "" {
				idayCfg.HoldOvernight = append(idayCfg.HoldOvernight, t)
			}
		}
		iday = intraday.New(idayCfg)
	}

	var tradingSchedule *runtimeSessionSchedule

	// Набор стратегий: композит (среднее 14 индикаторов) + отдельные торговые
	// стратегии (пробой-ретест, отскок от уровня, ложный пробой, канал, паттерны,
	// объёмы, Фибоначчи, пивот, отскок по тренду). Итог — OR: если сработала любая
	// стратегия, её сигнал становится рекомендацией.
	composite := strategy.NewComposite()
	// Кворум индикаторов и мандаторное вето (StockHero) — по умолчанию выключены.
	composite.MinAgree = *agreeMin
	composite.AgreeThr = *agreeThr
	composite.Veto = *veto
	composite.OscVeto = *oscVeto
	composite.OscVetoThr = *oscVetoThr
	ind := strategy.NewSet(strategy.SetConfig{Composite: composite, Enabled: strategyEnabled})

	// Список акций грузим всегда: по нему работают web-дашборд, автоторговля и бэктест.
	stocks, err := loadStocks(*configPath)
	if err == nil && openingRangeMode {
		stocks, err = portfolioStocks(stocks, selectedPortfolio.Universe())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Стартовый вывод в стиле OpenAI (Codex CLI): бренд-бар `▌` + dim-строка параметров.
	oaiBanner("tradertip — онлайн-советник",
		fmt.Sprintf("бумаг в списке: %d | интервал свечи: %d мин | стратегий: %d | опрос каждые %d с",
			len(stocks), *interval, len(ind.Names()), *refresh))
	console.Hint("стратегии: %s\n", strings.Join(ind.Names(), ", "))

	var br broker.Broker
	var jn *broker.Journal
	var pf *Portfolio
	// «Нужен дашборд» — общий для web и графической оболочки. По нему поднимается
	// портфель, брокер, хранилище сделок и перебор котировок.
	wantDash := *webFlag || *guiFlag
	needLive := *tradeFlag || (wantDash && *brokerKind == "tinkoff")

	// Все локальные файлы аккаунта живут в едином каталоге data/<аккаунт>/:
	// portfolio.json, figi_cache.json, journal.json, snapshot.json,
	// engine_state.json, signals.json и закрытые сделки. Каталог создаём заранее,
	// чтобы журнал, кэш FIGI и портфель могли создавать в нём свои файлы с первого
	// запуска. Явные --portfolio/--figi-cache/--journal имеют приоритет над
	// расположением по умолчанию.
	accountPath := filepath.Join(*dataDir, sanitizeAccount(*account))
	_ = os.MkdirAll(accountPath, 0o755)

	if *collectEvidence {
		endpoint := broker.EndpointSandbox
		if *live || !*sandbox {
			endpoint = broker.EndpointProd
		}
		tok, _ := resolveToken(*token, *tokenFile, os.Getenv("TINKOFF_TOKEN"))
		reader, err := broker.NewEvidenceClient(ctx, broker.EvidenceConfig{
			Token: tok, Endpoint: endpoint, AccountID: *account, RPS: *rps,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		path, collectErr := collectBrokerEvidence(ctx, reader, filepath.Join(accountPath, "broker-evidence"), captureFrom, captureTo)
		closeErr := reader.Close()
		if path != "" {
			fmt.Println("Сохранено наблюдение брокера:", path)
		}
		if collectErr != nil || closeErr != nil {
			if collectErr != nil {
				fmt.Fprintln(os.Stderr, collectErr)
			} else {
				fmt.Fprintln(os.Stderr, "evidence connection close failed")
			}
			os.Exit(2)
		}
		fmt.Println("Только чтение: торговый движок не запущен, учёт и блокировки не изменены.")
		return
	}

	// A broker-backed dashboard can also submit manual operations. Both it and
	// automated trading must own the local account before journal/cache/SDK I/O.
	// The read-only evidence collector returned above and does not take ownership.
	if needLive && *brokerKind == "tinkoff" {
		environment := "sandbox"
		if *live || !*sandbox {
			environment = "production"
		}
		ownership, err := runtimelease.Acquire(runtimelease.Config{
			Broker: *brokerKind, Endpoint: environment, Account: *account, Directory: accountPath,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "торговый процесс: "+err.Error())
			os.Exit(2)
		}
		defer ownership.Close()
		if *tradeFlag {
			tradingSchedule = openAccountSessionSchedule(*sessionScheduleFile, accountPath)
			tradingSchedule.orbAbsoluteClock = openingRangeMode
			// A signed portfolio keeps the window used for its financial evaluation.
			tradingSchedule.reviewedSessionHours = *sandbox && !*live && *candleVolumeConfig != "" && selectedPortfolio == nil
			tradingSchedule.refresh()
			if w := tradingSchedule.decision(iday, "", time.Now()); !w.EntryAllowed {
				log.Printf("[расписание TQBR] новые входы закрыты: %s", w.entryError())
			}
		}
	}

	// В debug-режиме весь консольный лог (не только [debug], но и [engine]/[web]/…)
	// дублируем в файл аккаунта data/<аккаунт>/debug.log, чтобы его можно было смотреть
	// без прокрутки терминала. Как и раньше, события по-прежнему идут и в консоль.
	if *debugFlag {
		InitDebugLog(filepath.Join(accountPath, "debug.log"))
		defer CloseDebugLog()
	}

	portfolioFile := *portfolioPath
	if portfolioFile == "" {
		portfolioFile = filepath.Join(accountPath, "broker_portfolio.json")
	}
	// Уважаем явный пустой флаг: oн отключает кэш FIGI / журнал (в отличие от
	// неназначенного флага, который подставляет значение по умолчанию в каталог).
	figiCacheFile := *figiCache
	if !flagSet("figi-cache") && figiCacheFile == "" {
		figiCacheFile = filepath.Join(accountPath, "figi_cache.json")
	}
	journalFile := *journalPath
	if !flagSet("journal") && journalFile == "" {
		journalFile = filepath.Join(accountPath, "journal.json")
	}

	if wantDash {
		pf = NewBrokerPortfolio(portfolioFile)
	}

	if *tradeFlag || needLive {
		jn = broker.NewJournal(journalFile)
		switch *brokerKind {
		case "tinkoff":
			endpoint := broker.EndpointSandbox
			if *live || !*sandbox {
				endpoint = broker.EndpointProd
			}
			tok, src := resolveToken(*token, *tokenFile, os.Getenv("TINKOFF_TOKEN"))
			fmt.Fprintf(os.Stderr, "Токен Т-Инвестиций: %s\n", src)
			if tok == "" {
				fmt.Fprintln(os.Stderr, "токен не найден: задайте --token, --token-file или TINKOFF_TOKEN")
			}
			refs := make([]broker.Ref, 0, len(stocks))
			for _, s := range stocks {
				refs = append(refs, broker.Ref{Ticker: s.Ticker, Tinkoff: s.TinkoffTicker()})
			}
			br, err = broker.NewTinkoff(ctx, broker.TinkoffConfig{
				Token: tok, Endpoint: endpoint, AccountID: *account,
				LiveAuthorized: *live && *liveConfirm, LiveCapitalLimit: *liveCapital,
				Watchlist: refs, FigiCache: figiCacheFile, FigiCacheSave: true,
				RPS: *rps, InstrumentMetadataMaxAge: *instrumentMetadataMaxAge,
			})
			if err != nil {
				br = nil // failed connection cannot masquerade as a broker-backed account
				fmt.Fprintln(os.Stderr, err)
				if *tradeFlag {
					os.Exit(1)
				}
			}
		default:
			fmt.Printf("неизвестный брокер %q (допустимо: tinkoff)\n", *brokerKind)
			os.Exit(2)
		}
	}

	if *sandboxObservers && executionEnvironment(br) != "SANDBOX" {
		fmt.Fprintln(os.Stderr, "наблюдение требует подтверждённое подключение к Sandbox")
		os.Exit(2)
	}

	if *brokerEvidence && br != nil {
		if reader, ok := br.(broker.EvidenceReader); ok {
			go brokerEvidenceLoop(ctx, reader, filepath.Join(accountPath, "broker-evidence"))
		}
	}

	// Источник рыночных данных (свечи для индикаторов и дашборда): MOEX ISS по
	// умолчанию; при реальной торговле по токену (--data-source auto) — Т-Инвестиции.
	src, srcName := resolveDataSource(*dataSource, br, client, *rawDir)
	if src == nil {
		fmt.Fprintln(os.Stderr, srcName)
		os.Exit(2)
	}
	brokerCandles, _ := br.(CandleSource)
	src, tradingSource, closeVolumeSource, volumeErr := configureRuntimeCandleSources(ctx, src, brokerCandles, *candleVolumeConfig, *tradeFlag, *interval)
	if volumeErr != nil {
		fmt.Fprintln(os.Stderr, volumeErr)
		os.Exit(2)
	}
	defer closeVolumeSource()
	if market, ok := src.(*moex.Client); ok && *tradeFlag {
		market.EnableRuntimeCandleHistory()
	}
	console.Status("info", "Источник рыночных данных: "+srcName)
	if _, split := tradingSource.(*sandboxTradingCandles); split {
		console.Status("info", "Свечи торгового цикла: M5 и M15 из Sandbox, старшие интервалы из MOEX ISS")
	}

	// ИИ-модулю — СОБСТВЕННЫЙ источник свечей с отдельным rate-limiter, когда данные
	// идут из MOEX. Иначе его фоновый цикл (последовательный опрос 112 тикеров каждые
	// ~30 с) делит один общий лимитер с циклом опроса дашборда (параллельно 112×/5с) и
	// движком — при насыщении запись баров и ИИ-графики отстают волнами и «замирают»
	// (последний бар на графике застывал, хотя сборщик жив). Отдельный лимитер гарантирует
	// ИИ-циклу свою квоту. Аналог уже сделанного отдельного клиента для графика истории
	// (/api/history); для Т-Инвестиций — тот же брокерский источник, как и там.
	aiSrc := src
	if _, isMoex := src.(*moex.Client); isMoex {
		aiMarket := moex.NewResilient(20*time.Second,
			datacenter.RetryOpts{Attempts: *retries, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second},
			*aiRPS)
		aiMarket.EnableRuntimeCandleHistory()
		aiSrc = aiMarket
	}
	aiSources := aiCollector{raw: aiSrc}
	if sandbox, ok := tradingSource.(*sandboxTradingCandles); ok {
		aiSources.sandbox = sandbox
		aiSources.sandboxGate = &aiSandboxFallbackGate{schedule: tradingSchedule, lastRead: make(map[string]time.Time)}
	}

	// Один общий справочник лотов MOEX для расчётов и бэктестов.
	// Ошибка не останавливает программу, но делает предупреждение — дешевле, чем
	// фрагментировать позиции по одной штуке там, где реальный лот 1000 шт.
	lotSizes, lotErr := client.LotSizes(ctx)
	if lotErr != nil {
		console.Status("warn", fmt.Sprintf("не получены лоты MOEX (%v) — бэктесты могут быть неточными", lotErr))
		// Офлайн (--data-source raw) справочник берём из кэша FIGI аккаунта:
		// там уже лежат лоты 110+ бумаг, собранные живым брокером.
		if *dataSource == "raw" {
			lotSizes = loadLotsFromFigiCache(figiCacheFile)
			if len(lotSizes) > 0 {
				fmt.Fprintf(os.Stderr, "лоты из кэша FIGI (%s): %d бумаг\n", figiCacheFile, len(lotSizes))
			}
		}
	}

	// Контур «план сессии» (B1/B2) — второй слой того же флага --proactive:
	// планы дней из предыдущих торговых дней, ветки уровней, мягкая подстройка
	// размера, риск-бюджет дня, MC-гейт. Реестр веток — в каталоге аккаунта.
	var proactCtrl *proactive.Controller
	var proactCfg *proactive.Cfg
	if *proactiveOn && !proactiveStartupBlocked {
		pcfg := startupProactive.SessionConfig(tradingSchedule != nil && tradingSchedule.reviewedSessionHours)
		pcfg.RegistryPath = filepath.Join(accountPath, "proactive", "branches.jsonl")
		proactCtrl = proactive.New(pcfg)
		if err := proactCtrl.LoadRegistry(); err != nil {
			log.Printf("[proactive] история исходов недоступна или требует проверки; статистика не восстановлена: %v", err)
		}
		proactCfg = &pcfg
		log.Printf("[proactive] контур «план сессии» включён: реестр веток %s", pcfg.RegistryPath)
	}

	engCfg := EngineConfig{
		TakeProfit:          *takeProfit,
		Cooldown:            *cooldown,
		MaxEntryAttemptsDay: *maxEntryAttempts,
		MinEntryInterval:    *minEntryInterval,
		MaxShare:            *maxShare,
		Trailing:            *trailFlag,
		MinStopPct:          *minStopPct,
		// Settings and explicit rules came from one checked startup read.
		// Research drafts are never consumed. A rejected Sandbox dashboard source
		// leaves this module disconnected and latches an entry-only hold below.
		ProactiveRules:       startupProactive.Rules,
		Proactive:            proactCtrl,
		ProactiveCfg:         proactCfg,
		ProactivePlanSoftMul: *proactivePlanSoftMul,
		ProactBranches:       map[string]string{},
		StepMins:             *interval,
		Manual:               *executeMode != "auto",
		TrendBars:            *trendFilter,
		HTFBars:              *htfFilter,
		H1Bars:               *h1Filter,
		H1Mode:               *h1Mode,
		H1ConfirmRvol:        *h1ConfirmRvol,
		MTFBreakout:          *mtfBreakout,
		Short:                *shortFlag,
		// Плечо в EngineConfig оставлено для совместимости; источник истины — riskCfg.
		Leverage:              riskCfg.ShortLeverage,
		LivePrice:             *livePriceFlag,
		MaxOrderErrors:        *maxOrderErrors,
		OrderErrorCooldown:    *orderErrorCooldown,
		ExitRejectHalt:        *exitRejectHalt,
		GuardExitProfit:       *guardExitProfit,
		MinExitProfit:         *minExitProfit,
		EarlyExitLoss:         *earlyExitLoss,
		ScaleOut:              *scaleOut,
		ScaleFirst:            *scaleFirst,
		ManageWinners:         *manageWinners,
		ManageWinPct:          *manageWinPct,
		ProfitLockAfterHour:   *profitLockAfter,
		SignalTPPct:           *signalTP,
		SignalSLPct:           *signalSL,
		SignalHorizon:         *signalHorizon,
		RVOLMin:               *rvol,
		WeakRvol:              *weakRvol,
		WeakComposite:         *weakComposite,
		KnifePct:              *knifePct,
		PeakPct:               *peakPct,
		MaxVol:                *maxVol,
		AvoidSideways:         *avoidSideways,
		RangeGuard:            *rangeGuard,
		RangeFactor:           *rangeFactor,
		RangeMinScore:         *rangeMinScore,
		SidewaysTrendVeto:     *sidewaysTrendVeto,
		LastEntryMinute:       *lastEntryMinute,
		NoEntryFirstMin:       *noEntryFirst,
		MinEntryPrice:         *minPrice,
		MinTurnover:           *minTurnover,
		MaxOrderShare:         *maxOrderShare,
		GrindPct:              *grindPct,
		GrindMins:             *grindMins,
		PanicStopPct:          *panicStop,
		StopVetoComp:          *stopVetoComp,
		StopVetoDepth:         *stopVetoDepth,
		QuoteJumpPct:          *quoteJump,
		MaxEntriesDay:         *maxEntriesDay,
		MaxDailyLosers:        *maxDailyLosers,
		MinPositionValue:      *minPositionRub,
		AfterLossCooldown:     *afterLossCooldown,
		LossRecoverPct:        *lossRecoverPct,
		MinAIConfirm:          *aiConfirm,
		ExecConfirm:           *execConfirm,
		ExecHold:              *execHold,
		MinEntryScore:         *minScore,
		ContradictThr:         *conflictThr,
		CompositeGate:         *compositeGate,
		BounceRelaxGate:       *bounceRelax,
		AIMinComposite:        *aiMinComposite,
		AIEarlyEntry:          *aiEarlyEntry,
		RegimeSizeScale:       *regimeSizeScale,
		AIEarlyRevVeto:        *aiEarlyRevVeto,
		AIEarlyMinRvol:        *aiEarlyMinRvol,
		AIEarlyConflictHard:   *aiEarlyConflictHard,
		AIEarlyConflictN:      *aiEarlyConflictN,
		AIEarlyRelaxSize:      *aiEarlyRelaxSize,
		ExitSignalStrong:      *exitSignalStrong,
		ExitSignalProfit:      *exitSignalProfit,
		AdvTrialScore:         *advTrialScore,
		AdvTrialSize:          *advTrialSize,
		RevMinRvol:            *revMinRvol,
		RevMinComp:            *revMinComp,
		RevMinCompPos:         *revMinCompPos,
		RevMinBias:            *revMinBias,
		NearPeakPct:           *nearPeakPct,
		NearPeakRun:           *nearPeakRun,
		NearPeakComp:          *nearPeakComp,
		AIEntryStop:           *aiEntryStop,
		AIGateVeto:            *aiGateVeto,
		GateVetoWindow:        *aiGateVetoWindow,
		AIMinRvol:             *aiMinRvol,
		AIMaxVol:              *aiMaxVol,
		RvolCompGate:          *rvolCompGate,
		RvolCompRvol:          *rvolCompRvol,
		RvolCompComp:          *rvolCompComp,
		HotKnifeRvol:          *hotRvol,
		HotKnifeDropPct:       *hotDrop,
		HotKnifeVolPct:        *hotVol,
		MomentumGate:          *momentumGate,
		BreadthMin:            *breadthMin,
		VWAPFilter:            *vwapFilter,
		KellyCap:              *kellyCap,
		TimeStop:              *timeStop,
		RebalanceQuiet:        *rebalanceQuiet,
		MaxPositions:          *maxPositions,
		MaxShorts:             *maxShorts,
		Rebalance:             *rebalance,
		TrimThresh:            *trimThresh,
		InverseVol:            *inverseVol,
		ProtectTake:           *protectTake,
		ProtectPct:            *protectPct,
		ProtectScale:          *protectScale,
		ContrarianMinComp:     *contrarianMinComp,
		AICascade:             *aiCascade,
		CompositeGateBreadth:  *compositeGateBreadth,
		CompositeBreadthMin:   *compositeBreadthMin,
		CellPilotQuota:        *cellPilotQuota,
		TrendPilotSize:        *trendPilotSize,
		TrendPilotMaxDay:      *trendPilotMaxDay,
		TrendPilotNanoSize:    *trendPilotNanoSize,
		TrendPilotSoftFloor:   *trendPilotSoftFloor,
		TrendPilotNanoFloor:   *trendPilotNanoFloor,
		SidePilotSize:         *sidePilotSize,
		SidePilotMaxDay:       *sidePilotMaxDay,
		AIPilotConfirmSize:    *aiPilotConfirmSize,
		AIPilotConfirmMaxDay:  *aiPilotConfirmMaxDay,
		AIPilotConfirmMinAI:   *aiPilotConfirmMinAI,
		AIPilotConfirmMinProg: *aiPilotConfirmMinProg,
		ShortPilotSize:        *shortPilotSize,
		ShortPilotMaxDay:      *shortPilotMaxDay,
		ShortPilotMinComp:     *shortPilotMinComp,
		BypassMinRR:           *bypassMinRR,
		AIEarlyMinComp:        *aiEarlyMinComp,
		BypassResistATR:       *bypassResistATR,
		BypassStackMax:        *bypassStackMax,
		AIEarlyMinAcc:         *aiEarlyMinAcc,
		AIAccMinSamples:       *aiAccMinSamples,
		TakeAnchor:            *takeAnchor,
		DayCloseEntry:         *dayCloseEntry,
	}

	// При запуске с брокером Т-Инвестиций (реальный токен) синхронизируем
	// локальный профиль portfolio.json с фактическими позициями и балансом счёта,
	// чтобы список купленных бумаг в профиле соответствовал реальному.
	if pf != nil {
		if tk, ok := br.(*broker.Tinkoff); ok {
			if err := syncPortfolioFromBroker(pf, tk); err != nil {
				fmt.Fprintf(os.Stderr, "предупреждение: синхронизация профиля: %v\n", err)
			} else {
				fmt.Fprintf(os.Stderr, "Профиль синхронизирован со счётом %s: %d позиций, баланс %.2f ₽\n",
					tk.Name(), len(pf.Snapshot()), pf.GetDeposit())
			}
		}
	}

	// 📈 Хранилища закрытых сделок и самообучаемый анализатор истории.
	// Сделки каждого аккаунта хранятся отдельно: data/<аккаунт>/ГГГГ/ММ/ДД.json.
	//  - accountTS — сделки ЗАПУЩЕННОГО аккаунта (учёт и страница «Аналитика»);
	//  - allTS — ВСЕ аккаунты (data/), источник для обучения модели и нейросети.
	// Хранилища создаём и в web-режиме (даже без --trade) — для просмотра накопленной
	// аналитики и обучения модели.
	var accountTS, allTS *trades.Store
	accountDir := sanitizeAccount(*account)
	snapPath := filepath.Join(*dataDir, accountDir, "snapshot.json")
	statePath := filepath.Join(*dataDir, accountDir, "engine_state.json")
	bufPath := filepath.Join(*dataDir, accountDir, "aibuf.json") // буферные заявки ИИ-прогноза
	if wantDash || *tradeFlag {
		acct := sanitizeAccount(*account)
		accountTS, err = trades.NewStore(filepath.Join(*dataDir, acct))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		allTS, err = trades.NewStore(*dataDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	var an *model.Analyzer
	if *modelFlag || *sandboxObservers {
		if accountTS == nil {
			fmt.Fprintln(os.Stderr, "предупреждение: --model требует указанный --data (хранилище недоступно)")
		} else {
			an, err = model.NewAnalyzer(filepath.Join(accountTS.Dir(), "model.json"))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if *modelFlag {
				console.Status("ok", "Исследование опыта сделок включено. До независимого выпуска профиля новые брокерские входы запрещены; сокращения позиций сохранены.")
			} else {
				console.Status("ok", "Модель опыта изучает сделки этого счёта только для панели песочницы.")
			}
			// Исследовательская модель учится только на истории выбранного аккаунта.
			go learnLoop(ctx, accountTS, an)
		}
	}

	// 🔁 Контур адаптивной обратной связи (рефлексия): создаётся один раз и может
	// подключаться и в дашборд-режиме, и в консольном автотрейдере.
	var ad *adaptive
	if *adaptiveFlag {
		ad = NewAdaptive(adaptiveConfig{Streak: *advStreak, Scale: *advScale, BlockWR: *advBlockWR, MinTrades: *advMinTrades})
		if !ad.Enabled() {
			ad = nil
		}
	}

	// ── Подробный отчёт о запущенной конфигурации ───────────────────────────
	// Печатаем в лог сразу после старта: режим, брокер, стратегия, риски,
	// исполнение, внутридневной режим и анализаторы — чтобы было видно, с какими
	// флагами запущена программа.
	mode := "завершение (нет активного режима)"
	switch {
	case wantDash && *tradeFlag:
		mode = "дашборд + автоторговля"
	case *guiFlag:
		mode = "графическая оболочка (дашборд в окне)"
	case *webFlag:
		mode = "веб-дашборд (карта рынка)"
	case *tradeFlag:
		mode = "автотрейдер (без веб-интерфейса)"
	case *walkForwardFlag:
		mode = "rolling walk-forward валидация"
	case *sweepFlag && *sweepWF:
		mode = "rolling walk-forward подбор параметров"
	case *sweepFlag:
		mode = "робастный подбор параметров"
	case *backtestBasketFlag:
		mode = "корзинный бэктест по правилам движка"
	case *backtestFlag:
		mode = "бэктест по бумагам"
	}
	execDesc := "автоматическое"
	if *executeMode != "auto" {
		execDesc = "вручную (с подтверждением)"
	}
	brokerLine := *brokerKind + " — брокер не задействован в этом режиме"
	if br != nil {
		switch *brokerKind {
		case "tinkoff":
			if *live {
				brokerLine = "Т-Инвестиции: боевой контур (реальные заявки)"
			} else {
				brokerLine = "Т-Инвестиции: песочница (виртуальные деньги)"
			}
		default:
			brokerLine = "брокер не подключён — торговля недоступна"
		}
	}
	intraDesc := "выключен"
	if iday != nil && *intradayFlag {
		// Summary уже начинается с «внутридневной режим: …» — не дублируем.
		intraDesc = strings.TrimPrefix(iday.Summary(), "внутридневной режим: ")
	}

	printCfg("Основное", []cfgRow{
		{"Режим", mode, "accent"},
		{"Свеча / история / опрос", fmt.Sprintf("%d мин / %d дн / %d с", *interval, *daysBack, *refresh), ""},
		{"Бумаг в списке", fmt.Sprintf("%d", len(stocks)), ""},
		{"Конфиг-файл", *configPath, "muted"},
		{"Брокер", brokerLine, ""},
		{"Исполнение заявок", execDesc, onColor(execDesc == "автоматическое")},
	})

	printCfg("Издержки", []cfgRow{
		{"Комиссия", fmt.Sprintf("%.3f%%", *commissionPct*100), ""},
		{"Спред (половина)", fmt.Sprintf("%.3f%%", *spreadPct*100), ""},
		{"Скольжение", fmt.Sprintf("%.3f%%", *slippagePct*100), ""},
	})

	printCfg("Риски", []cfgRow{
		{"Риск на сделку", fmt.Sprintf("%.1f%% капитала", *riskPerTrade*100), ""},
		{"Лимит позиции", fmt.Sprintf("%.1f%% депозита", *riskMaxPosShare*100), ""},
		{"Лимит шорта", fmt.Sprintf("%.1f%% (плечо %.1fx)", *riskMaxShortShare*100, *shortLeverage), ""},
		{"Дневной стоп", fmt.Sprintf("%.1f%% (блок входов)", *riskMaxDaily*100), ""},
		{"Доля на бумагу", fmt.Sprintf("%.1f%%", *maxShare*100), ""},
	})

	printCfg("Выходы", []cfgRow{
		{"Стоп / тейк", volStopDesc(*riskUseVolStop, *riskStopPct, *riskTakePct), ""},
		{"Пауза между покупками", cooldown.String(), ""},
		{"Внутридневной режим", intraDesc, onColor(iday != nil && *intradayFlag)},
	})

	// Слой наблюдения (trade execution layer): заявка не исполняется сразу, а берётся
	// под наблюдение и исполняется после N циклов подтверждения и выдержки времени hold.
	execLayer := "выключен (0/0)"
	layerCol := colorMuted
	switch {
	case *execConfirm > 0 && *execHold > 0:
		execLayer = fmt.Sprintf("включён — подтверждение %d циклов подряд + наблюдение ≥ %v (защитные стоп/тейк — сразу)", *execConfirm, *execHold)
		layerCol = colorGood
	case *execConfirm > 0 || *execHold > 0:
		execLayer = "ЧАСТИЧНО — нужны ОБА: --exec-confirm и --exec-hold"
		layerCol = colorWarn
	}
	printCfg("Слой исполнения (execution layer)", []cfgRow{
		{"Подтверждение наблюдением", execLayer, layerCol},
		{"Пауза входов при ошибках", fmt.Sprintf("после %d ошибок, восстановление через %v", *maxOrderErrors, *orderErrorCooldown), ""},
		{"Живые лимитки при заявках", cfgBool(*livePriceFlag), ""},
	})

	if ad != nil {
		printCfg("Адаптивная обратная связь", []cfgRow{
			{"Серия убытков", fmt.Sprintf("≥%d сделок → размер входа ×%.0f%%", *advStreak, *advScale*100), "warn"},
			{"Блокировка тикеров", fmt.Sprintf("WinRate <%d%% после %d убыточных", int(*advBlockWR*100), *advMinTrades), "warn"},
		})
	}
	if accountTS != nil {
		printCfg("Счёт и данные", []cfgRow{
			{"Счёт", *account, "muted"},
			{"Сделки аккаунта", accountTS.Dir(), "muted"},
			{"Исследовательская модель счёта", filepath.Join(accountTS.Dir(), "model.json"), "muted"},
			{"Портфель / журнал", portfolioFile + " / " + journalFile, ""},
		})
	}

	var onFlags []string
	if *tradeFlag {
		onFlags = append(onFlags, "автоторговля")
	}
	if *takeProfit {
		onFlags = append(onFlags, "тейк-профит")
	}
	if *trailFlag {
		onFlags = append(onFlags, fmt.Sprintf("скользящий стоп (мин %.2f%%)", *minStopPct*100))
	}
	if *modelFlag && an != nil {
		onFlags = append(onFlags, "самообучаемый анализатор сделок")
	}
	if *sandbox && *brokerKind == "tinkoff" {
		onFlags = append(onFlags, "песочница")
	}
	if *conflictThr > 0 {
		onFlags = append(onFlags, fmt.Sprintf("конфликт-вето (противоположный сигнал набора ≥%.2f → блок входа)", *conflictThr))
	}
	if *peakPct > 0 {
		onFlags = append(onFlags, fmt.Sprintf("страж «пика» (не входить в лонг при росте ≥%.0f%%)", *peakPct*100))
	}
	if *oscVeto != "" {
		onFlags = append(onFlags, fmt.Sprintf("защитное вето осциллятора (%s, порог ≥%.0f%%)", *oscVeto, *oscVetoThr*100))
	}
	if len(onFlags) > 0 {
		printCfg("Включено дополнительно", []cfgRow{{"Опции", strings.Join(onFlags, ", "), "good"}})
	}

	captureTradeAI := *decisionAuditDir != "" || selectedPortfolio != nil
	// 🤖 ИИ-модуль (Блоки 4/5): создаём заранее (до веток дашборда и автотрейдера),
	// чтобы подключить и к дашборду, и к движку (лого рекомендаций). Фоновый цикл
	// runAI запускаем внутри соответствующей ветки — только в живых режимах, чтобы
	// не грузить MBAией бэктест/свип за ненадобностью.
	behaviorResearchPaths := behaviorPaths{Data: *dataDir, Raw: simRawRoot}
	var aiMod *aistrat.AIStrategy
	var aiChartArchive *aistrat.AIStrategy
	var aiCatchUpOnStart bool
	// fbuf — буфер заявок ИИ-прогноза (engine_aibuf.go): отложенные вход/выход по времени
	// прогноза. Создаём только в автоторговле, чтобы не менять поведение дашборда без движка.
	var fbuf *forecastBuffer
	var ai2Store *AI2
	if *ai2Flag && *ai2SharedRead && wantDash {
		ai2Store = newSandboxAI2(filepath.Join(*ai2Dir, "predictions.json"), *ai2MaxUnc)
	}
	if (*aiStrategy || *sandboxObservers) && (wantDash || (*tradeFlag && br != nil)) {
		aiCfg, aierr := startupAI.Load()
		if aierr != nil {
			fmt.Fprintln(os.Stderr, aierr)
			os.Exit(2)
		}
		// Окна обучения ИИ-модуля можно переопределить флагами, не правя JSON-конфиг
		// (и наоборот — 0 оставляет значения из конфига; см. --retrain-window-days,
		// --forecast-retrain-days).
		if *retrainWindowDays > 0 {
			aiCfg.Model.RetrainWindowDays = *retrainWindowDays
		}
		if *forecastRetrainDays > 0 {
			aiCfg.Model.ForecastRetrainDays = *forecastRetrainDays
		}
		behaviorResearchPaths.Raw = filepath.Join(aiCfg.BaseDir(), "raw")
		var startupErr error
		aiMod, startupErr = aistrat.StartAIStrategyContext(ctx, aiCfg, func(s string) { log.Printf("[ai-strategy] %s", s) })
		if startupErr != nil {
			log.Printf("[ai-strategy] запуск не завершён; состояние доступно для диагностики: %v", startupErr)
		}
		if wantDash && errors.Is(startupErr, aistrat.ErrDailyResearchReview) {
			archive, archiveErr := aistrat.LoadAIStrategyArchive(ctx, aiCfg, func(s string) { log.Printf("[ai-archive] %s", s) })
			if archiveErr == nil {
				aiChartArchive = archive
			} else {
				log.Printf("[ai-archive] сохранённая модель недоступна: %v", archiveErr)
			}
		}
		if *aiStrategy {
			if admissionErr := loadAISandboxGeneration(ctx, aiMod, br, *brokerKind, *sandbox, *live); admissionErr != nil {
				log.Printf("[ai-strategy] торговое поколение ИИ не подключено; исследования доступны: %v", admissionErr)
			}
			aiMod.SetRecommendationAudit(captureTradeAI)
		}
		// Стартовая сверка недоученности: проверяем, за какой период нейросети не дообучены
		// (сырые дни без размеченных/обученных точек), и в фоне размечаем + дообучаем их
		// (см. internal/aistrat/catchup.go). Не блокирует запуск web/циклов.
		aiCatchUpOnStart = aiCfg.Model.CatchUpOnStart && !*noAICatchup
		// ИИ2 (python-ансамбль trading_system/): 14-я стратегия «ИИ2-модуль» (направление
		// мета-модели) и 15-я «ИИ2-прогноз» (ожидаемая доходность + путь прогноза для
		// розовой линии на графиках). Прогнозы читаются из predictions.json; если файла
		// нет или --ai2=false, стратегии молчат. Экспорт CSV запускается фоном.
		if *ai2Flag && !*ai2SharedRead {
			predictionPath := filepath.Join(*ai2Dir, "predictions.json")
			ai2Store = NewAI2(predictionPath, *ai2MaxUnc)

			tickers := make([]string, 0, len(stocks))
			for _, s := range stocks {
				tickers = append(tickers, s.Ticker)
			}
			// Сырые бары лежат в <BaseDir>/raw/ГГГГ/ММ/ДД — передаём именно raw-каталог.
			rawDir := filepath.Join(aiCfg.BaseDir(), "raw")
			csvDir := filepath.Join(*ai2Dir, ai2.CompleteCSVDir)
			// Автозапуск питон-ансамбля: после экспорта CSV Go сам гоняет
			// trading_system/main.py, который пишет predictions.json.
			if *ai2Py {
				var supplementalDir string
				var supplement func(context.Context)
				var rangeCalendar func() ai2RangeCalendar
				if *ai2ISSHistory != "" && executionEnvironment(br) == "SANDBOX" {
					dir := filepath.Join(*ai2Dir, "csv-sandbox-iss")
					supplement = sandboxAI2Refresh(tradingSource, tradingSchedule, tickers, *ai2ISSHistory, dir)
					if supplement != nil {
						supplementalDir = dir
						// Use the broker's closed M15 and reconciled ISS history for both
						// Sandbox strategies and charts. This source alone grants no entry.
						ai2Store = newSandboxAI2(predictionPath, *ai2MaxUnc)
						rangeCalendar = func() ai2RangeCalendar {
							tradingSchedule.refresh()
							return sandboxAI2RangeCalendar(tradingSchedule, tickers, time.Now())
						}
					}
				}
				go runAI2PythonLoop(ctx, *ai2PyDir, csvDir, supplementalDir, predictionPath, time.Duration(*ai2PyPeriod)*time.Minute, *ai2PyArgs,
					func() {
						if supplement != nil {
							supplement(ctx)
						}
						exportAI2Candles(rawDir, csvDir, *ai2ExportDays, tickers)
					}, rangeCalendar, tradingSource)
			} else {
				go runAI2Export(ctx, rawDir, csvDir, *ai2ExportDays, tickers)
			}
			if _, err := os.Stat(ai2Store.path); err != nil {
				log.Printf("[ai2] прогнозов пока нет (%s): питон-ансамбль запустится автоматически после первого экспорта CSV (стратегии «ИИ2-модуль»/«ИИ2-прогноз» появятся после первого прогноза)", ai2Store.path)
			}
		}
		// В автоторговле создаём буфер заявок ИИ-прогноза и подключаем к движку: движок
		// наполняет его новыми рекомендациями (не чаще 15 мин по тикеру), а провайдер
		// 13-й стратегии предлагает вход, когда наступает время входа по прогнозу.
		if *aiStrategy && *tradeFlag && br != nil {
			fbuf = newForecastBuffer()
			// Персистентность буфера: отложенные «вход/выход по времени прогноза»
			// переживают рестарт (time-заявки и троттлинг пополнения).
			fbuf.SetStatePath(bufPath)
			fbuf.restore()
		}
		// Capture the initialized buffer pointer. Registering this callback before
		// buffer creation permanently captures nil and silently bypasses its entries.
		if *aiStrategy {
			ind.SetNativeAISignal(aiStrategySignal(aiMod, captureTradeAI))
			ind.SetNativeAIProgSignal(aiProgSignal(aiMod, fbuf, captureTradeAI), fbuf != nil)
			if ai2Store != nil && !*ai2SharedRead {
				ind.SetNativeAI2Signals(ai2Signals(ai2Store, captureTradeAI))
			}
		}
	}

	// Режим дашборда (web или графическая оболочка): список акций из конфига,
	// HTTP-сервер с теми же «контроллерами».
	if wantDash {
		var aiChartResearch *aistrat.ResearchChartForecast
		if *aiChartResearchFlag {
			var err error
			aiChartResearch, err = aistrat.LoadResearchChartForecast()
			if err != nil {
				log.Fatalf("[ai-forecast] %v", err)
			}
		}
		var eng *Engine
		if *tradeFlag && br != nil {
			eng = newRuntimeEngine(statePath, engCfg, br, jn, riskEng, costModel, *regimeFlag)
			if err := configureDecisionAudit(eng, *decisionAuditDir, *decisionCodeID, int64(*decisionAuditMiB)<<20); err != nil {
				log.Fatal(err)
			}
			if err := eng.configureDecisionBookSamples(*decisionAuditDir, *decisionBookTickers); err != nil {
				log.Fatal(err)
			}
			eng.enableRejectedEntryLearning(accountPath)
			if *decisionAuditRotate {
				eng.decisionAudit.enableRotation(*decisionAuditDir, time.Now())
			}
			defer func() {
				if err := eng.closeDecisionAudit(); err != nil {
					log.Printf("[decision-audit] %v", err)
				}
			}()
			eng.sessionSchedule = tradingSchedule
			eng.SetIntraday(iday)
			eng.SetTrades(accountTS)
			eng.SetAdaptive(ad)
			if *modelFlag {
				eng.SetModel(an)
			}
			// Поток решений: снимок каждого цикла в data/<акк>/quotes/ГГГГ/ММ/ДД.jsonl.gz —
			// сырьё для детерминистического реплея и перебора конфигураций на истории.
			if *recordStream {
				sw := replay.NewWriter(filepath.Join(accountPath, "quotes"))
				eng.SetStreamRecorder(sw)
				defer func() { _ = sw.Close() }()
				go archiveLoop(ctx, *dataDir, accountPath)
			}
			eng.SetSignalTracker(NewSignalTracker(filepath.Join(*dataDir, sanitizeAccount(*account), "signals.json")))
			// Провайдер самонастройки создаётся ВСЕГДА (и в off — инертен):
			// страница /auto-tune дашборда им управляет без рестарта, режим
			// переключается на горячую (SetMode), статистика копится с нуля.
			eng.policyRequired = true
			if tp, terr := tune.NewLiveProvider(*dataDir, *autoTune, true); terr != nil {
				eng.HoldNewEntries("cannot initialize trading policy: " + terr.Error())
				log.Printf("[auto-tune] policy unavailable: %v; entries held, position reductions remain available", terr)
			} else {
				bases := tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover}
				if err := tp.SetBases(bases); err != nil {
					eng.HoldNewEntries("invalid execution bases: " + err.Error())
					log.Printf("[auto-tune] bases unavailable: %v", err)
				}
				// Индивидуальная самонастройка бумаг (14.10.2026): правила из
				// data/tune/stock-tune.json (пишет --stock-tune) → оси «тикер X»
				// (только ужесточение против уже стоящих ступеней; оси действуют
				// поверх контекстных ячеек — паспорт бумаги важнее часа/режима).
				if rules := tune.LoadStockTune(*dataDir); len(rules) > 0 {
					if proposal, err := tp.ProposeStockTune(rules, time.Now()); err != nil {
						log.Printf("[stock-tune] кандидат не сохранён: %v", err)
					} else {
						log.Printf("[stock-tune] кандидат %s; торговый профиль не изменён", proposal.ID)

					}
				}
				// Ежедневное перестроение индивидуальных правил (19.10.2026):
				// 00:30 МСК — пересчёт по свежим raw и горячая замена осей
				// (запрет-«вампир» без живой статистики иначе не снимается).
				if *stockTuneDaily {
					go stockTuneDailyLoop(*dataDir, *aiConfigPath, *stockTuneDailyDays, *tuneMineTop, *tuneMineHorizon, tp)
					log.Printf("[stock-tune-daily] еженощное перестроение включено (00:30 МСК, глубина %d торг. дней; управление — /auto-tune)", *stockTuneDailyDays)
				}
				if gl := tuneGateLadder(*tuneGates, log.Printf); len(gl) > 0 {
					tp.SetGateLadder(gl)
					log.Printf("[auto-tune] расширенная лестница гейтов: %d ступеней (%s)", len(gl), strings.Join(gl, ","))
				}
				eng.SetParamProvider(tp)
				defer tp.Close()
				startTunePurgeStale(tp) // фоновая чистка устаревших запретов при старте
				go tuneNightLoop(ctx, *dataDir, tp, bases)
				if *autoTune != tune.ModeOff {
					log.Printf("[auto-tune] контур самонастройки в режиме %s (таблица data/tune/tune-live.json, журнал data/tune/param_journal.jsonl; управление — /auto-tune)", *autoTune)
				}
			}
			if pf != nil {
				eng.SetDepositBase(pf.GetDeposit())
			}
			// Персистентность: восстанавливаем внутреннее состояние движка (открытые
			// позиции для P/L, стопы, cooldown, серию убытков) после рестарта.
			eng.RestoreState()
			if err := applyStartupExecutionMode(ctx, eng, *executeMode, ownerStartupFlags["execute"]); err != nil {
				fmt.Fprintln(os.Stderr, "не удалось сохранить явный режим исполнения; торговля не запущена")
				os.Exit(2)
			}
			startupBehavior.Apply(eng)
			applyStartupProactiveSafety(eng, startupProactive, proactiveStartupBlocked)
			// Подгружаем активные заявки брокера, уже выставленные на счёт (после
			// перезапуска), — чтобы учитывать зарезервированные ими средства.
			if err := eng.SyncWorking(ctx); err != nil {
				log.Printf("[main] синхронизация заявок брокера: %v", err)
			}
			if *aiStrategy && aiMod != nil {
				eng.SetAI(aiMod) // рекомендации ИИ видны в debug-логе движка
			}
			if fbuf != nil {
				eng.SetForecastBuffer(fbuf) // буфер заявок ИИ-прогноза (отложенные вход/выход)
				if ai2Store != nil && !*ai2SharedRead {
					eng.SetAI2Store(ai2Store) // ИИ2-планы — второй источник буфера
				}
			}
			if err := eng.bindPortfolioProfile(*dataDir, selectedPortfolio, ind, portfolioPipeline(stocks, *interval, *daysBack, *buyBuffer, *sellBuffer)); err != nil {
				log.Fatalf("[auto-tune] запуск профиля отклонён: %v", err)
			}
		}
		// Для графической оболочки иной порт по умолчанию, чтобы не конфликтовать
		// с одновременным --web (8080); явный --addr уважается.
		appAddr := *addr
		if *guiFlag && !flagSet("addr") {
			appAddr = "127.0.0.1:8090"
		}
		// ИИ-модуль: запускаем фоновый цикл (сбор данных + рекомендации + дообучение
		// в конце дня) и передаём дашборду ссылку — страница /ai-strategy читает
		// рекомендации/метрики модели, а блок «подготовка заявок» показывает сигнал ИИ.
		if aiMod != nil {
			aiSources.reuseSandboxM5(eng, *aiInterval, aiMod.Config().AnalysisIntervalMin)
			stopAI := startAIPolling(ctx, aiSources, stocks, aiMod, *aiInterval, time.Duration(*aiRefresh)*time.Second, aiCatchUpOnStart)
			defer stopAI()
		}
		d := newDashboard(stocks, src, ind, pf, br, jn, eng, *account, *refresh, *interval, *daysBack, *trendFilter, *htfFilter, *minStopPct, *inverseVol, *intradayFlag, *buyBuffer, *sellBuffer, appAddr)
		d.tuneDataDir = *dataDir
		if runID, err := recoverOptimizerRun(*dataDir); err != nil {
			log.Printf("[tune-opt] проверка прерванного отчёта: %v", err)
		} else if runID != "" {
			log.Printf("[tune-opt] восстановлен отчёт %s", runID)
		}
		d.optMarket = optMarket
		d.optMarket.lotCache = figiCacheFile
		if archive, err := loadOptimizerArchive(*tuneOptArchive, *decisionCodeID, time.Now()); err != nil {
			d.optArchiveIssue = err.Error()
			log.Printf("[tune-opt] архив не подключён: %v", err)
		} else {
			d.optArchive = archive
		}
		d.marketMap.client = moex.New(marketMapRequestTimeout)
		d.setResearchRoot(*researchRoot)
		d.behPaths = &behaviorResearchPaths
		d.behStartup = startupBehavior
		if proactiveStartupBlocked {
			d.proactiveStartupIssue = startupProactive.Evidence.Reason
		}
		if ai2Store != nil {
			d.SetAI2(ai2Store) // прогнозы ИИ2 — на графиках дашборда (розовая линия)
		}
		d.SetTradesStore(accountTS)
		d.SetAllTradesStore(allTS)
		d.SetModel(an)
		// Отдельный источник для графика истории: для MOEX — свежий клиент, не делящий
		// rate-limiter с циклом опроса (иначе /api/history «голодает»); для Т-Инвестиций —
		// тот же брокерский источник.
		if _, isMoex := src.(*moex.Client); isMoex {
			d.SetHistoryClient(moex.New(20 * time.Second))
		} else {
			d.SetHistoryClient(src)
		}
		// ИИ-модуль привязываем к дашборду: страница /ai-strategy читает рекомендации,
		// метрики модели и количество размеченного датасета.
		if aiMod != nil {
			d.SetAI(aiMod)
		}
		d.aiChartArchive = aiChartArchive
		d.aiChartResearch = aiChartResearch
		if aiChartResearch != nil && aiMod != nil {
			var err error
			d.aiClassifierResearch, err = aistrat.LoadResearchClassifier()
			if err != nil {
				log.Fatalf("[ai-strategy] %v", err)
			}
		}
		// Каждую закрытую сделку движок передаёт дашборду: она уходит в SSE-поток
		// ("trade") и в метрики сессии "/metrics".
		if eng != nil {
			eng.SetOnClosed(d.publishTrade)
		}
		// Страница /auto-tune: управление контуром самонастройки из интерфейса.
		// Провайдер берётся из движка (--trade); без движка создаётся отдельный
		// экземпляр над тем же tune-live.json — страница остаётся полностью
		// рабочей (офлайн-инструменты + горячее переключение режима для
		// следующего запуска движка).
		if eng != nil && eng.tuneP != nil {
			if tp, ok := eng.tuneP.(*tune.LiveProvider); ok {
				d.SetTune(tp, *dataDir, tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover})
			}
		} else {
			if tp, terr := tune.NewLiveProvider(*dataDir, *autoTune, true); terr != nil {
				log.Printf("[auto-tune] провайдер дашборда не создан: %v", terr)
			} else {
				if err := tp.SetBases(tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover}); err != nil {
					log.Printf("[auto-tune] dashboard bases unavailable: %v", err)
				}
				d.SetTune(tp, *dataDir, tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover})
				startTunePurgeStale(tp) // фоновая чистка устаревших запретов при старте
				defer tp.Close()
			}
		}
		// Карта может показать цены прошлого запуска до первого торгового цикла.
		d.SetSnapshotPath(snapPath)
		if _, split := tradingSource.(*sandboxTradingCandles); split && eng != nil {
			d.sandboxCycleQuotes = make(chan sandboxQuoteSnapshot, 1)
			eng.onSandboxCycleQuotes = d.enqueueSandboxCycleQuotes
			if *sandboxORBObservation && executionEnvironment(br) == "SANDBOX" {
				d.sandboxORB = newSandboxORBFeed(tradingSource, eng.sessionSchedule, d.tradingStocks(), filepath.Join(accountPath, "orb-observations-v1"))
				if d.sandboxORB != nil {
					d.sandboxORB.archive, _ = loadSandboxORBReceiptArchive(*candleVolumeConfig)
					d.sandboxORB.bookReader, _ = br.(researchSandboxBookReader)
					stop := d.sandboxORB.start(ctx)
					defer stop()
				}
			}
			if aiChartResearch != nil && aiMod != nil && executionEnvironment(br) == "SANDBOX" {
				d.m5RangeJournal = newM5RangeJournal(filepath.Join(*dataDir, "m5-range-journal"), aiChartResearch, aiMod, eng.sessionSchedule)
				d.m5RangeJournal.closeRecovery = &m5RangeCloseRecovery{
					source: tradingSource, stocks: d.tradingStocks(), marketOpen: eng.tradingMarketOpen,
				}
				if model := d.aiClassifierResearch; model != nil {
					d.m5RangeJournal.classifier = &classifierJournal{
						root: filepath.Join(*dataDir, "classifier-journal"), candidateID: model.View("").ModelSHA256,
						clock: d.m5RangeJournal.clock, phaseIDs: d.m5RangeJournal.phaseIDs,
						observe: func(ticker string, at time.Time) (aistrat.ClassifierResearchObservation, bool) {
							return aiMod.ResearchClassifierObservation(model, ticker, at)
						},
					}
				}
				share := eng.onSandboxRangeCandles
				eng.onSandboxRangeCandles = func(quotes []Quote, candles map[string][]moex.Candle) {
					if share != nil {
						share(quotes, candles)
					}
					d.m5RangeJournal.enqueue(quotes, candles)
				}
				stop := d.m5RangeJournal.start(ctx)
				defer stop()
			}
			if *sandboxObservers && !*aiStrategy && !*proactiveOn && !*behaviorOn && *interval == 5 {
				d.startSandboxDashboardObservers(ctx, tradingSource, tradingSchedule != nil && tradingSchedule.reviewedSessionHours)
			}
		}
		d.LoadSnapshot()
		var trade func(context.Context)
		if eng != nil {
			trade = func(ctx context.Context) {
				runTrade(ctx, tradingSource, ind, stocks, eng,
					time.Duration(*refresh)*time.Second, *interval, *daysBack, *buyBuffer, *sellBuffer)
			}
		}
		var dashboardErr error
		if *guiFlag {
			dashboardErr = runGUI(ctx, d, trade)
		} else {
			dashboardErr = runWeb(ctx, d, trade)
		}
		if dashboardErr != nil {
			fmt.Fprintln(os.Stderr, dashboardErr)
			exitCode = 1
			if errors.Is(dashboardErr, errGUIUnavailable) {
				exitCode = 2
			}
		}
		return
	}

	// Режим чистого автотрейдера (без web-интерфейса).
	if *tradeFlag && br != nil {
		eng := newRuntimeEngine(statePath, engCfg, br, jn, riskEng, costModel, *regimeFlag)
		if err := configureDecisionAudit(eng, *decisionAuditDir, *decisionCodeID, int64(*decisionAuditMiB)<<20); err != nil {
			log.Fatal(err)
		}
		if err := eng.configureDecisionBookSamples(*decisionAuditDir, *decisionBookTickers); err != nil {
			log.Fatal(err)
		}
		eng.enableRejectedEntryLearning(accountPath)
		if *decisionAuditRotate {
			eng.decisionAudit.enableRotation(*decisionAuditDir, time.Now())
		}
		defer func() {
			if err := eng.closeDecisionAudit(); err != nil {
				log.Printf("[decision-audit] %v", err)
			}
		}()
		eng.sessionSchedule = tradingSchedule
		eng.SetIntraday(iday)
		eng.SetTrades(accountTS)
		eng.SetAdaptive(ad)
		if *modelFlag {
			eng.SetModel(an)
		}
		eng.SetSignalTracker(NewSignalTracker(filepath.Join(*dataDir, sanitizeAccount(*account), "signals.json")))
		// Провайдер самонастройки создаётся ВСЕГДА (см. комментарий в web-ветке).
		eng.policyRequired = true
		if tp, terr := tune.NewLiveProvider(*dataDir, *autoTune, true); terr != nil {
			eng.HoldNewEntries("cannot initialize trading policy: " + terr.Error())
			log.Printf("[auto-tune] policy unavailable: %v; entries held, position reductions remain available", terr)
		} else {
			bases := tune.Bases{MinScore: *minScore, RVOLMin: *rvol, MinTurnover: *minTurnover}
			if err := tp.SetBases(bases); err != nil {
				eng.HoldNewEntries("invalid execution bases: " + err.Error())
				log.Printf("[auto-tune] bases unavailable: %v", err)
			}
			if gl := tuneGateLadder(*tuneGates, log.Printf); len(gl) > 0 {
				tp.SetGateLadder(gl)
				log.Printf("[auto-tune] расширенная лестница гейтов: %d ступеней (%s)", len(gl), strings.Join(gl, ","))
			}
			eng.SetParamProvider(tp)
			defer tp.Close()
			startTunePurgeStale(tp) // фоновая чистка устаревших запретов при старте
			go tuneNightLoop(ctx, *dataDir, tp, bases)
			if *autoTune != tune.ModeOff {
				log.Printf("[auto-tune] контур самонастройки в режиме %s (таблица data/tune/tune-live.json, журнал data/tune/param_journal.jsonl; управление — /auto-tune)", *autoTune)
			}
		}
		if pf != nil {
			eng.SetDepositBase(pf.GetDeposit())
		}
		// Персистентность: восстанавливаем внутреннее состояние движка после рестарта.
		eng.RestoreState()
		if err := applyStartupExecutionMode(ctx, eng, *executeMode, ownerStartupFlags["execute"]); err != nil {
			fmt.Fprintln(os.Stderr, "не удалось сохранить явный режим исполнения; торговля не запущена")
			os.Exit(2)
		}
		startupBehavior.Apply(eng)
		applyStartupProactiveSafety(eng, startupProactive, proactiveStartupBlocked)
		// Подгружаем активные заявки брокера, уже выставленные на счёт (после
		// перезапуска), — чтобы учитывать зарезервированные ими средства.
		if err := eng.SyncWorking(ctx); err != nil {
			log.Printf("[main] синхронизация заявок брокера: %v", err)
		}
		if aiMod != nil {
			eng.SetAI(aiMod) // рекомендации ИИ видны в debug-логе движка
			aiSources.reuseSandboxM5(eng, *aiInterval, aiMod.Config().AnalysisIntervalMin)
			stopAI := startAIPolling(ctx, aiSources, stocks, aiMod, *aiInterval, time.Duration(*aiRefresh)*time.Second, aiCatchUpOnStart)
			defer stopAI()
		}
		if fbuf != nil {
			eng.SetForecastBuffer(fbuf)
			if ai2Store != nil && !*ai2SharedRead {
				eng.SetAI2Store(ai2Store)
			}
		}
		// Полноэкранная консоль в стиле OpenCode (--tui, console_tui.go): сайдбар
		// получает снимок состояния движка; при выходе экран восстанавливается.
		// debug.log (если включён) продолжает получать все строки через зеркальный писатель.
		var mirror io.Writer
		if debugLog != nil {
			mirror = debugLog
		}
		if *tuiFlag {
			if t := tuiStart(func() tuiInfo {
				cs := eng.ConsoleSnapshot()
				info := tuiInfo{
					Mode: mode, Broker: brokerLine, Account: *account,
					Free: cs.Free, Total: cs.Total,
					Invested: cs.Total - cs.Free,
					DayPnL:   cs.DayPnL, DayTrades: cs.DayTrades, DayWins: cs.DayWins,
					Entries: cs.Entries, MaxEnries: cs.MaxEnries,
					ErrStreak: cs.ErrStreak, Phantoms: cs.Phantoms,
					SanityBlocks: cs.SanityBlocks,
					CycleDur:     cs.CycleDur, LastCycle: cs.LastCycle,
					TrendShare: cs.TrendShare,
					Refresh:    time.Duration(*refresh) * time.Second,
				}
				for i := range cs.PosTick {
					info.Positions = append(info.Positions, ConPos{
						Ticker: cs.PosTick[i], Qty: cs.PosQty[i],
						Avg: cs.PosAvg[i], Price: cs.PosPx[i],
					})
				}
				return info
			}, mirror); t != nil {
				defer t.Stop()
			}
		}
		if err := eng.bindPortfolioProfile(*dataDir, selectedPortfolio, ind, portfolioPipeline(stocks, *interval, *daysBack, *buyBuffer, *sellBuffer)); err != nil {
			log.Fatalf("[auto-tune] запуск профиля отклонён: %v", err)
		}
		runTrade(ctx, tradingSource, ind, stocks, eng,
			time.Duration(*refresh)*time.Second, *interval, *daysBack, *buyBuffer, *sellBuffer)
		return
	}

	// basketBase — единая точка сборки конфига корзинного бэктеста. Она нужна
	// обычному бэктесту, walk-forward валидации и свипу, чтобы тестировался один и тот
	// же набор фильтров и рисков.
	// В live-движке работает Set из 10 стратегий, включая конфликт-вето.
	// Свипы не должны оценивать "голый" Composite, иначе отберут конфигурацию,
	// которая на реальном механизме будет выглядеть иначе.
	enabledStrategies := map[string]bool{}
	for _, name := range ind.Names() {
		enabledStrategies[name] = true
	}
	makeBasketInd := func(comp *strategy.Composite) interface{} {
		return strategy.NewSet(strategy.SetConfig{Composite: comp, Enabled: enabledStrategies})
	}
	basketBaseForInterval := func(intervalMinutes int) backtest.BasketParams {
		cooldownBars := 0
		if intervalMinutes > 0 && *cooldown > 0 {
			cooldownBars = int((*cooldown).Minutes() / float64(intervalMinutes))
		}
		lossCooldownBars := 0
		if intervalMinutes > 0 && *afterLossCooldown > 0 {
			lossCooldownBars = int((*afterLossCooldown).Minutes() / float64(intervalMinutes))
		}
		var hold []string
		for _, t := range strings.Split(*intradayHold, ",") {
			if t = strings.ToUpper(strings.TrimSpace(t)); t != "" {
				hold = append(hold, t)
			}
		}
		// В корзину передаем копию риска с учетом --max-share: иначе live мог быть
		// ограничен 3%, а бэктест торговал по 5% и давал нереалистичный вывод.
		basketRisk := riskCfg
		if *maxShare > 0 && (basketRisk.MaxPosShare <= 0 || *maxShare < basketRisk.MaxPosShare) {
			basketRisk.MaxPosShare = *maxShare
		}
		if *maxShare > 0 && (basketRisk.MaxShortShare <= 0 || *maxShare < basketRisk.MaxShortShare) {
			basketRisk.MaxShortShare = *maxShare
		}
		return backtest.BasketParams{
			Initial:       100_000,
			Cost:          costModel,
			Risk:          basketRisk,
			Trailing:      *trailFlag,
			MinStopPct:    *minStopPct,
			TakeProfit:    *takeProfit,
			ManageWinners: *manageWinners,
			ManageWinPct:  *manageWinPct,
			ScaleOut:      *scaleOut,
			ScaleFirst:    *scaleFirst,
			// На дневных свечах EOD-выход вырождается в «закрыл на следующий день»;
			// внутридневная логика имеет смысл только на внутридневных интервалах.
			Intraday:        *intradayFlag && intervalMinutes != 1440,
			HoldOvernight:   hold,
			BuyBias:         *buyBuffer,
			SellBias:        *sellBuffer,
			Cooldown:        cooldownBars,
			TrendBars:       *btTrend,
			RVOLMin:         *rvol,
			MinScore:        *minScore,
			Regime:          *regimeFlag,
			Short:           *shortFlag,
			Leverage:        *shortLeverage,
			MaxPositions:    *maxPositions,
			MaxShorts:       *maxShorts,
			Rebalance:       *rebalance,
			TrimThresh:      *trimThresh,
			InverseVol:      *inverseVol,
			AvoidSideways:   *avoidSideways,
			RangeGuard:      *rangeGuard,
			RangeFactor:     *rangeFactor,
			RangeMinScore:   *rangeMinScore,
			LastEntryMinute: *lastEntryMinute,
			NoEntryFirstMin: *noEntryFirst,
			MinEntryPrice:   *minPrice,
			MinTurnover:     *minTurnover,
			MaxOrderShare:   *maxOrderShare,
			GrindPct:        *grindPct,
			GrindMins:       *grindMins,
			PanicStopPct:    *panicStop,
			MaxVol:          *maxVol,
			KnifePct:        *knifePct,
			PeakPct:         *peakPct,
			MinExitProfit:   *minExitProfit,
			EarlyExitLoss:   *earlyExitLoss,
			LossCooldown:    lossCooldownBars,
			MinPositionRub:  *minPositionRub,
			ContradictThr:   *conflictThr,
			CompositeGate:   *compositeGate,
			BounceRelaxGate: *bounceRelax,
			RvolCompGate:    *rvolCompGate,
			RvolCompRvol:    *rvolCompRvol,
			RvolCompComp:    *rvolCompComp,
			MomentumGate:    *momentumGate,
			BreadthMin:      *breadthMin,
			VWAPFilter:      *vwapFilter,
			// Горизонт удержания свинг-профиля (фаза 8.4): «до 20 торговых дней» из ТЗ.
			// На 1440 1 бар = 1 торговый день, поэтому число дней = бар.
			MaxHoldBars: *maxHoldDays,
			// Референсный режим свинг-профиля (шаг 4): стоп/цель по касанию OHLC,
			// как в симуляторе 8.3 (иначе close-основанные выходы корзины дают
			// систематическое расхождение с 8.3).
			IntraBarStopTake: *swingIntrabar,
		}
	}

	basketBase := func() backtest.BasketParams { return basketBaseForInterval(*interval) }

	if *backtestFlag {
		runSingleBacktests(ctx, src, ind, stocks, lotSizes, basketBaseForInterval(1440), *btYears, *btOOS, *btMC > 0)
		return
	}

	// Rolling walk-forward: каждое окно — новый OOS-тест, а не один отрезок в конце.
	// Это более строгая проверка, чем один статический OOS, и она ловит смену режима рынка.
	if *walkForwardFlag {
		slist := stocks
		if *wfStocks > 0 && len(slist) > *wfStocks {
			slist = slist[:*wfStocks]
		}
		all := loadBasketStocks(ctx, src, slist, *interval, *daysBack, lotSizes)
		if len(all) == 0 {
			fmt.Println("Walk-forward: нет данных для бэктеста.")
			return
		}
		folds := walkForwardFolds(all, *wfTrain, *wfFolds, *wfWarmup)
		if len(folds) == 0 {
			fmt.Printf("Walk-forward: слишком мало данных для %d окон. Увеличьте --history.\n", *wfFolds)
			return
		}

		console.Section(fmt.Sprintf("Rolling walk-forward · %d бумаг · интервал %d мин · %d дней · %d окон · train %.0f%%",
			len(all), *interval, *daysBack, len(folds), *wfTrain*100))
		base := basketBase()
		var reports []backtest.Report
		compound := 1.0
		worst := math.Inf(1)
		positive := 0
		for _, fold := range folds {
			res := runBasketExperiment(ind, fold.Stocks, base)
			if res.Full.InputError != "" {
				console.Status("error", res.Full.InputError)
				continue
			}
			fmt.Printf("\n  %s\n", console.Ac(console.Bold+fold.Name))
			printReport(res.Full)
			console.Hint("шагов: %d | сделок: %d", res.Dates, len(res.Trades))
			reports = append(reports, res.Full)
			compound *= 1 + res.Full.TotalRetPct/100
			if res.Full.TotalRetPct > 0 {
				positive++
			}
			if res.Full.TotalRetPct < worst {
				worst = res.Full.TotalRetPct
			}
		}
		if len(reports) == 0 {
			fmt.Println("Walk-forward: нет валидных окон.")
			return
		}
		var avg float64
		totalTrades := 0
		for _, r := range reports {
			avg += r.TotalRetPct
			totalTrades += r.Trades
		}
		avg /= float64(len(reports))
		console.Section("Итог walk-forward")
		console.Card("сводка окон", []console.KVRow{
			{Key: "положительных окон", Val: fmt.Sprintf("%d из %d", positive, len(reports)), Color: posNegColor(float64(positive), float64(len(reports)))},
			{Key: "среднее окно", Val: console.NumPct(avg/100, 2)},
			{Key: "худшее окно", Val: console.NumPct(worst/100, 2)},
			{Key: "компаунд-оценка", Val: console.NumPct(compound-1, 2)},
			{Key: "сделок", Val: strconv.Itoa(totalTrades)},
		})
		if totalTrades == 0 {
			console.Verdict("err", "ВЕРДИКТ: walk-forward не дал сделок — валидация недостаточна, автотрейдер включать нельзя.")
		} else if worst <= 0 {
			console.Verdict("err", fmt.Sprintf("ВЕРДИКТ: есть отрицательное walk-forward окно (%.2f%%). Автотрейдер включать нельзя.", worst))
		} else {
			console.Verdict("ok", fmt.Sprintf("ВЕРДИКТ: все walk-forward окна положительные (худшее %.2f%%). Повторите на свежих данных и других наборах.", worst))
		}
		return
	}

	// Корзинный бэктест по правилам реального движка: общий капитал, риск-размер,
	// trailing-стоп, внутридневной выход к закрытию дня, комиссии. Свечи берутся
	// с интервалом --interval и глубиной --history (для сравнения внутридневной
	// и длинной торговли). Фаза 8.4 (--swing-basket): те же данные, что у референса
	// 8.2/8.3 — кэш 1440м, без сети.
	if *backtestBasketFlag {
		var bsp []backtest.BasketStock
		srcDesc := fmt.Sprintf("сеть MOEX · интервал %d мин · %d дней", *interval, *daysBack)
		if *swingBasket && *interval == 1440 {
			cm, tks, err := readEdgeTFCache(1440, 750, 20)
			if err != nil || len(cm) == 0 {
				fmt.Fprintf(os.Stderr, "--swing-basket: кэш 1440 не найден — сначала фаза 8.2 (--edge-tf-hist=750 --edge-tf=1440): %v\n", err)
				os.Exit(1)
			}
			bsp = cachedBasketStocks(cm, tks, 1440, lotSizes)
			srcDesc = fmt.Sprintf("кэш фазы 8.2 (data/cache/edge-tf/1440) · %d бумаг · 750 торговых дней", len(bsp))
		} else {
			bsp = loadBasketStocks(ctx, src, stocks, *interval, *daysBack, lotSizes)
		}
		console.Section(fmt.Sprintf("Корзинный бэктест по правилам движка · %s", srcDesc))
		res := runBasketExperiment(ind, bsp, basketBase())
		printReport(res.Full)
		console.Hint("просимуллировано шагов: %d | сделок: %d", res.Dates, len(res.Trades))
		if len(res.Trades) > 0 && *btMC > 0 {
			mc := backtest.MonteCarlo(res.Trades, 100_000.0, *btMC, 0.3, 42)
			console.Status("info", fmt.Sprintf("Monte Carlo (%d): слив депозита %.2f%% | медианная доходность %s | просадка 5–95: %.0f%%..%.0f%%",
				mc.Runs, mc.RuinPct, console.NumPct(mc.MedRet/100, 2), mc.MCDD5*100, mc.MCDD95*100))
		}
		return
	}

	// Парный трейдинг (статарбитраж): z-score спреда двух связанных бумаг,
	// вход при расхождении, выход на возврате. Метрики + halves-проверка
	// устойчивости (ранняя/поздняя половины) + deflated Sharpe.
	if *pairsFlag != "" {
		parts := strings.Split(*pairsFlag, ",")
		if len(parts) != 2 {
			fmt.Fprintln(os.Stderr, "pairs: укажите ровно две бумаги через запятую, напр. --pairs SBER,SBERP")
			os.Exit(1)
		}
		tkA, tkB := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		from := time.Now().AddDate(-*pairsYears, 0, 0)
		// Дневные свечи: сначала MOEX, при недоступности — локальные raw-бары.
		loadDaily := func(tk string) []moex.Candle {
			if c, err := src.Candles(ctx, tk, 1440, from, time.Now()); err == nil && len(c) > 100 {
				return c
			}
			return localDailyFromRaw(tk, *pairsYears*365+40)
		}
		ca, cb := loadDaily(tkA), loadDaily(tkB)
		if len(ca) < 100 || len(cb) < 100 {
			fmt.Fprintf(os.Stderr, "pairs: не удалось загрузить дневные свечи пары %s/%s (нет сети MOEX и локальных raw-баров)\n", tkA, tkB)
			os.Exit(1)
		}
		p := pairs.Default
		p.Window, p.Entry, p.CostPct = *pairsWindow, *pairsEntry, *pairsCost
		console.Section(fmt.Sprintf("Парный трейдинг · %s / %s · дневные свечи %d г. · окно z=%d · вход |z|≥%.1f · издержки %.2f%%",
			tkA, tkB, *pairsYears, p.Window, p.Entry, p.CostPct))
		res := pairs.Run(ca, cb, p)
		if !res.OK {
			fmt.Println("pairs: недостаточно корректных OHLCV или параметры/хедж непригодны для диагностики")
			return
		}
		tbl := [][]console.Cell{
			{console.Str("β хеджа (OLS)"), console.Str(fmt.Sprintf("%.3f", res.HedgeRatio))},
			{console.Str("половина жизни спреда, баров"), console.Str(fmt.Sprintf("%.1f", res.HalfLife))},
			{console.Str("сделок"), console.Str(fmt.Sprintf("%d", len(res.Trades)))},
			{console.Str("суммарная доходность"), {S: fmt.Sprintf("%+.2f%%", res.TotalRetPct), C: pctColor(res.TotalRetPct)}},
			{console.Str("средняя сделка"), {S: fmt.Sprintf("%+.3f%%", res.AvgPct), C: pctColor(res.AvgPct)}},
			{console.Str("винрейт"), console.Str(fmt.Sprintf("%.0f%%", res.WinPct))},
			{console.Str("profit factor"), console.Str(pfStr(res.PF))},
			{console.Str("макс. просадка"), console.Str(fmt.Sprintf("%.1f%%", res.MaxDD))},
		}
		console.Table([]string{"МЕТРИКА", "ЗНАЧЕНИЕ"}, []bool{false, true}, tbl)
		// Descriptive subsamples, not independent validation or a new held-out test.
		half := len(ca) / 2
		early := pairs.Run(ca[:half], cb[:half], p)
		late := pairs.Run(ca[half-30:], cb[half-30:], p) // перекрытие 30 баров на прогрев окна
		var rows [][]console.Cell
		addHalf := func(label string, r *pairs.Result) {
			s := "данных мало"
			if r.OK {
				s = fmt.Sprintf("n=%d %+.2f%% PF %.2f", len(r.Trades), r.TotalRetPct, r.PF)
			}
			rows = append(rows, []console.Cell{console.Str(label), console.Str(s)})
		}
		addHalf("ранняя половина", early)
		addHalf("поздняя половина", late)
		console.Table([]string{"ПОЛОВИНА ИСТОРИИ", "СДЕЛКИ / ИТОГ"}, []bool{false, true}, rows)
		console.Hint("DIAGNOSTIC_NOT_VALIDATED: дробные объёмы обеих ног, нет исторической стоимости/доступности шорта, лотов, глубины и внутрисвечных просадок. Расчёт не подтверждает прибыльность и не входит в текущий long-only допуск.")
		return
	}

	// Реплей потока решений: валидатор детерминизма (совпадение повторного
	// decide() с живыми действиями) и контрфактика --replay-config. См. replay_stream.go.
	if *replayStream != "" {
		if err := runReplayStream(*dataDir, sanitizeAccount(*account), *replayStream, *replayCfg); err != nil {
			fmt.Fprintf(os.Stderr, "replay-stream: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Descriptive daily-session decomposition; no execution or strategy admission.
	if *overnightFlag {
		bsp := loadBasketStocks(ctx, src, stocks, *interval, *daysBack, lotSizes)
		costs := execution.CostModel{CommissionPct: *commissionPct, SpreadPct: *spreadPct, SlippagePct: *slippagePct}
		if err := writeOvernightDiagnostic(os.Stdout, bsp, 100_000, costs); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}

	// Поиск параметров для трейдинга (координатный спуск): прогоняет корзинный бэктест
	// по фильтрам движка (кворум/вето, тренд-SMA, min-стоп, RVOL, инверсия, топ-N,
	// ребаланс) на одних и тех же данных и перебирает параметры по осям — в том числе
	// float (min-stop, agree-thr, trim-thresh, rvol) — оставляя лучший по Sharpe (на
	// коротком окне Calmar нестабилен). Оптимизируем прибыль на единицу риска.
	if *sweepFlag {
		slist := stocks
		limit := *sweepStocks
		// В rolling sweep набор OOS-фолдов задается --wf-stocks; не игнорируем его
		// только потому, что включен --sweep-wf. Иначе пользователь просит 10 бумаг,
		// а подбор выполняется на 50 и итог несопоставим с обычным walk-forward.
		if *sweepWF && *wfStocks > 0 && (limit <= 0 || *wfStocks < limit) {
			limit = *wfStocks
		}
		if limit > 0 && len(slist) > limit {
			slist = slist[:limit]
		}
		all := loadBasketStocks(ctx, src, slist, *interval, *daysBack, lotSizes)
		if len(all) == 0 {
			fmt.Println("Свип: нет данных для бэктеста.")
			return
		}
		if *sweepWF {
			wfWindows := walkForwardFolds(all, *wfTrain, *wfFolds, *wfWarmup)
			if len(wfWindows) < 2 {
				fmt.Printf("Свип walk-forward: слишком мало данных для %d окон. Увеличьте --history.\n", *wfFolds)
				return
			}
			base := basketBase()
			if base.TrimThresh <= 0 {
				base.TrimThresh = 1.5
			}

			type wfCfg struct {
				comp *strategy.Composite
				bp   backtest.BasketParams
			}
			cloneCfg := func(c *wfCfg) *wfCfg {
				cc := *c.comp
				return &wfCfg{comp: &cc, bp: c.bp}
			}
			cfgLabel := func(c *wfCfg) string {
				return fmt.Sprintf("кворум %d/%.2f veto=%q | SMA %d | stop %.3f | rvol %g | inv %v | topN %d | reb %v/%.1f",
					c.comp.MinAgree, c.comp.AgreeThr, c.comp.Veto, c.bp.TrendBars, c.bp.MinStopPct,
					c.bp.RVOLMin, c.bp.InverseVol, c.bp.MaxPositions, c.bp.Rebalance, c.bp.TrimThresh)
			}
			// Строгое rolling walk-forward: каждый OOS-фолд получает свою конфигурацию,
			// найденную только на его train-префиксе. Общий конфиг между фолдами не
			// передаем: иначе подбор по поздним префиксам «подглядывал» бы в данные,
			// которые для раннего OOS еще были будущим.
			betterTrain := betterBasketResearchReport
			setComp := func(ma int, thr float64, veto string) func(*wfCfg) {
				return func(c *wfCfg) { c.comp.MinAgree, c.comp.AgreeThr, c.comp.Veto = ma, thr, veto }
			}
			type cand struct {
				desc  string
				apply func(*wfCfg)
			}
			type axis struct {
				name  string
				cands []cand
			}
			axes := []axis{
				{"кворум", []cand{
					{"согласие 0", setComp(0, 0.5, "")},
					{"согласие 2", setComp(2, 0.5, "тренд")},
					{"согласие 3", setComp(3, 0.5, "тренд")},
					{"согласие 4", setComp(4, 0.5, "тренд")},
				}},
				{"veto", []cand{
					{"без veto", func(c *wfCfg) { c.comp.Veto = "" }},
					{"veto тренд", func(c *wfCfg) { c.comp.Veto = "тренд" }},
				}},
				{"agreeThr", []cand{
					{"0.35", func(c *wfCfg) { c.comp.AgreeThr = 0.35 }},
					{"0.50", func(c *wfCfg) { c.comp.AgreeThr = 0.5 }},
					{"0.65", func(c *wfCfg) { c.comp.AgreeThr = 0.65 }},
				}},
				{"тренд SMA", []cand{
					{"выкл", func(c *wfCfg) { c.bp.TrendBars = 0 }},
					{"10", func(c *wfCfg) { c.bp.TrendBars = 10 }},
					{"20", func(c *wfCfg) { c.bp.TrendBars = 20 }},
					{"50", func(c *wfCfg) { c.bp.TrendBars = 50 }},
				}},
				{"minStop", []cand{
					{"0.004", func(c *wfCfg) { c.bp.MinStopPct = 0.004 }},
					{"0.008", func(c *wfCfg) { c.bp.MinStopPct = 0.008 }},
					{"0.012", func(c *wfCfg) { c.bp.MinStopPct = 0.012 }},
					{"0.02", func(c *wfCfg) { c.bp.MinStopPct = 0.02 }},
				}},
				{"rvol", []cand{
					{"выкл", func(c *wfCfg) { c.bp.RVOLMin = 0 }},
					{"1.2", func(c *wfCfg) { c.bp.RVOLMin = 1.2 }},
					{"1.5", func(c *wfCfg) { c.bp.RVOLMin = 1.5 }},
					{"2.0", func(c *wfCfg) { c.bp.RVOLMin = 2.0 }},
				}},
				{"топ-N", []cand{
					{"0", func(c *wfCfg) { c.bp.MaxPositions, c.bp.MaxShorts = 0, 0 }},
					{"2", func(c *wfCfg) { c.bp.MaxPositions, c.bp.MaxShorts = 2, 2 }},
					{"5", func(c *wfCfg) { c.bp.MaxPositions, c.bp.MaxShorts = 5, 5 }},
					{"10", func(c *wfCfg) { c.bp.MaxPositions, c.bp.MaxShorts = 10, 10 }},
				}},
				{"инверсия", []cand{
					{"выкл", func(c *wfCfg) { c.bp.InverseVol = false }},
					{"вкл", func(c *wfCfg) { c.bp.InverseVol = true }},
				}},
			}
			mkStart := func(ma int, thr float64, veto string, sma int, stop, rvol float64, iv bool, topN int, reb bool, trim float64) *wfCfg {
				c := strategy.NewComposite()
				c.MinAgree, c.AgreeThr, c.Veto = ma, thr, veto
				p := base
				p.TrendBars = sma
				p.MinStopPct = stop
				p.RVOLMin = rvol
				p.InverseVol = iv
				p.MaxPositions, p.MaxShorts = topN, topN
				p.Rebalance = reb
				p.TrimThresh = trim
				return &wfCfg{comp: c, bp: p}
			}
			// Стартовые конфигурации клонируем: иначе один спуск мог изменить
			// общий Composite в basketBase и повлиять на последующие старты.
			starts := []*wfCfg{
				mkStart(*agreeMin, *agreeThr, *veto, 0, *minStopPct, 0, false, 0, true, 1.5),
				mkStart(0, 0.5, "", 0, 0.008, 0, false, 0, false, 1.5),
				mkStart(4, 0.5, "тренд", 20, 0.008, 1.5, true, 5, true, 1.5),
			}
			descentOnFold := func(fold walkFold, start *wfCfg) (*wfCfg, backtest.Report) {
				cur := cloneCfg(start)
				bestR := runBasketExperiment(makeBasketInd(cur.comp), fold.Train, cur.bp).Full
				for round := 1; round <= 4; round++ {
					moved := false
					for _, ax := range axes {
						var bi int = -1
						var be backtest.Report
						for i := range ax.cands {
							c := cloneCfg(cur)
							ax.cands[i].apply(c)
							r := runBasketExperiment(makeBasketInd(c.comp), fold.Train, c.bp).Full
							if betterTrain(r, bestR) && (bi < 0 || betterTrain(r, be)) {
								bi, be = i, r
							}
						}
						if bi >= 0 {
							ax.cands[bi].apply(cur)
							bestR = be
							moved = true
							fmt.Printf("  %s раунд %d: %s → %s (Calmar %s, доход %+.2f%%)\n",
								fold.Name, round, ax.name, ax.cands[bi].desc, calmarStr(bestR.Calmar), bestR.TotalRetPct)
						}
					}
					if !moved {
						break
					}
				}
				return cur, bestR
			}
			optimizeFold := func(fold walkFold) (*wfCfg, backtest.Report) {
				var bestCfg *wfCfg
				var bestTrain backtest.Report
				for _, st := range starts {
					cfg, trainR := descentOnFold(fold, st)
					if !basketResearchReportUsable(trainR) {
						continue
					}
					if bestCfg == nil || betterTrain(trainR, bestTrain) {
						bestCfg, bestTrain = cfg, trainR
					}
				}
				return bestCfg, bestTrain
			}

			type wfRun struct {
				fold  walkFold
				cfg   *wfCfg
				train backtest.Report
				oos   backtest.Report
			}
			var runs []wfRun
			for _, fold := range wfWindows {
				cfg, trainR := optimizeFold(fold)
				if cfg == nil {
					console.Status("error", "нет исследовательского прогона с корректным профилем исполнения")
					return
				}
				oosR := runBasketExperiment(makeBasketInd(cfg.comp), fold.Stocks, cfg.bp).Full
				if oosR.InputError != "" {
					console.Status("error", oosR.InputError)
					return
				}
				runs = append(runs, wfRun{fold: fold, cfg: cfg, train: trainR, oos: oosR})
			}
			if len(runs) == 0 {
				fmt.Println("Свип walk-forward: нет валидных OOS-окон.")
				return
			}

			recommended := runs[len(runs)-1].cfg
			worst := math.Inf(1)
			var avg float64
			worstCalmar := math.Inf(1)
			var avgCalmar float64
			positive, totalTrades := 0, 0
			for _, run := range runs {
				rr := run.oos
				avg += rr.TotalRetPct
				avgCalmar += rr.Calmar
				totalTrades += rr.Trades
				if rr.TotalRetPct > 0 {
					positive++
				}
				if rr.TotalRetPct < worst {
					worst = rr.TotalRetPct
				}
				if rr.Calmar < worstCalmar {
					worstCalmar = rr.Calmar
				}
			}
			avg /= float64(len(runs))
			avgCalmar /= float64(len(runs))

			console.Section(fmt.Sprintf("Rolling walk-forward подбор · %d бумаг · интервал %d мин · %d дней · %d окон",
				len(all), *interval, *daysBack, len(runs)))
			console.Card("конфиг последнего train-фолда (для текущего рынка)", []console.KVRow{
				{Key: "конфиг", Val: console.Wh(cfgLabel(recommended))},
				{Key: "кворум", Val: fmt.Sprintf("--agree-min %d --agree-thr %.2f --veto %s",
					recommended.comp.MinAgree, recommended.comp.AgreeThr, recommended.comp.Veto)},
				{Key: "фильтры", Val: fmt.Sprintf("--trend-filter %d | --min-stop-pct %.4f | --rvol %g | --inverse-vol %v | --max-positions %d | --rebalance %v --trim-thresh %.1f",
					recommended.bp.TrendBars, recommended.bp.MinStopPct, recommended.bp.RVOLMin,
					recommended.bp.InverseVol, recommended.bp.MaxPositions, recommended.bp.Rebalance, recommended.bp.TrimThresh)},
			})
			console.Hint("OOS-окна (каждое со своим train-подбором):")
			tbl := make([][]console.Cell, 0, len(runs))
			for _, run := range runs {
				tbl = append(tbl, []console.Cell{
					console.Str(run.fold.Name),
					console.Str(calmarStr(run.train.Calmar)),
					{S: fmt.Sprintf("%+.2f%%", run.oos.TotalRetPct), C: pctColor(run.oos.TotalRetPct)},
					console.Str(fmt.Sprintf("%.3f", run.oos.Sharpe)),
					{S: fmt.Sprintf("%.2f%%", run.oos.MaxDrawdown*100), C: pctColor(-run.oos.MaxDrawdown * 100)},
					console.Str(fmt.Sprintf("%d", run.oos.Trades)),
					console.Str(calmarStr(run.oos.Calmar)),
					{S: cfgLabel(run.cfg), C: console.Muted},
				})
			}
			console.Table([]string{"ОКНО", "TRAIN CALMAR", "OOS ДОХОД", "ШАРП", "ПРОСАДКА", "СДЕЛОК", "CALMAR", "КОНФИГ"},
				[]bool{false, true, true, true, true, true, true, false}, tbl)
			fmt.Printf("  %-24s: доход %+.2f%% (худшее) | среднее %+.2f%% | худший Calmar %s | сделок %d\n",
				"итог", worst, avg, calmarStr(worstCalmar), totalTrades)
			if totalTrades == 0 {
				console.Verdict("err", "ВЕРДИКТ: walk-forward OOS не дал сделок — валидация недостаточна, автотрейдер включать нельзя.")
			} else if worst <= 0 {
				console.Verdict("err", fmt.Sprintf("ВЕРДИКТ: есть отрицательное walk-forward OOS (%.2f%%). Автотрейдер включать нельзя.", worst))
			} else {
				console.Verdict("ok", fmt.Sprintf("ВЕРДИКТ: все walk-forward OOS положительные (худшее %.2f%%). Повторите на свежих данных и других наборах.", worst))
			}
			return
		}

		// Мульти-окно + OOS: делим каждую историю на train (ранние свечи) и два
		// holdout-окна (поздние). Оптимизируем на train, обобщение проверяем на
		// двух разных OOS-окнах — устойчиво к переобучению на один режим рынка.
		oos := *sweepOOS
		if oos <= 0 || oos >= 0.4 {
			oos = 0.2
		}
		// OOS-окна получают прогрев из предыдущих баров, но торговать в нём нельзя:
		// без прогрева RSI2/Ichimoku/ADX возвращают нули и первая часть OOS теряется.
		const sweepWarmup = 200
		var trainB, oos1B, oos2B []backtest.BasketStock
		for _, s := range all {
			n := len(s.Candles)
			if n < 40 { // слишком мало свечей — не разделить на окна
				continue
			}
			i1 := int(float64(n) * (1 - 2*oos))
			i2 := int(float64(n) * (1 - oos))
			if i1 < 15 {
				continue
			}
			cp := func(lo, hi, warm int) backtest.BasketStock {
				c := s
				c.Candles = s.Candles[lo:hi]
				c.WarmupBars = warm
				return c
			}
			trainB = append(trainB, cp(0, i1, 0))
			from1 := i1 - sweepWarmup
			if from1 < 0 {
				from1 = 0
			}
			oos1B = append(oos1B, cp(from1, i2, i1-from1))
			from2 := i2 - sweepWarmup
			if from2 < 0 {
				from2 = 0
			}
			oos2B = append(oos2B, cp(from2, n, i2-from2))
		}
		if len(trainB) < 5 {
			fmt.Printf("Свип: слишком мало данных для OOS-разбиения (train из %d бумаг). Используйте --history побольше.\n", len(trainB))
			return
		}
		bsp := trainB
		// Базовая конфигурация корзинного бэктеста: одинаковая для всех вариантов.
		base := basketBase()
		if base.TrimThresh <= 0 {
			base.TrimThresh = 1.5
		}
		if *interval > 0 && *cooldown > 0 {
			base.Cooldown = int((*cooldown).Minutes() / float64(*interval))
		}
		if *interval > 0 && *afterLossCooldown > 0 {
			base.LossCooldown = int((*afterLossCooldown).Minutes() / float64(*interval))
		}
		base.AvoidSideways = *avoidSideways
		base.RangeGuard = *rangeGuard
		base.RangeFactor = *rangeFactor
		base.RangeMinScore = *rangeMinScore
		base.LastEntryMinute = *lastEntryMinute
		base.MaxVol = *maxVol
		base.KnifePct = *knifePct
		base.PeakPct = *peakPct
		base.MinPositionRub = *minPositionRub
		base.ContradictThr = *conflictThr
		base.CompositeGate = *compositeGate
		base.BounceRelaxGate = *bounceRelax
		base.RvolCompGate = *rvolCompGate
		base.RvolCompRvol = *rvolCompRvol
		base.RvolCompComp = *rvolCompComp

		// scfg — один оцениваемый конфиг: композит (кворум/вето) + настройки корзины.
		type scfg struct {
			comp *strategy.Composite
			bp   backtest.BasketParams
		}
		clone := func(c *scfg) *scfg {
			cc := *c.comp
			return &scfg{comp: &cc, bp: c.bp}
		}
		label := func(c *scfg) string {
			return fmt.Sprintf("кворум %d/%.2f veto=%q | SMA %d | stop %.3f | rvol %g | inv %v | topN %d | reb %v/%.1f",
				c.comp.MinAgree, c.comp.AgreeThr, c.comp.Veto, c.bp.TrendBars, c.bp.MinStopPct,
				c.bp.RVOLMin, c.bp.InverseVol, c.bp.MaxPositions, c.bp.Rebalance, c.bp.TrimThresh)
		}
		// Обучение координатного спуска — только по train-окну. OOS-окна не должны
		// участвовать в отборе, иначе это уже не out-of-sample, а утечка данных.
		cappedParams := func(c *scfg) backtest.BasketParams {
			bp := c.bp
			if *maxShare > 0 {
				if bp.Risk.MaxPosShare <= 0 || bp.Risk.MaxPosShare > *maxShare {
					bp.Risk.MaxPosShare = *maxShare
				}
				if bp.Risk.MaxShortShare <= 0 || bp.Risk.MaxShortShare > *maxShare {
					bp.Risk.MaxShortShare = *maxShare
				}
			}
			return bp
		}
		type trainEval struct {
			report backtest.Report
			trades int
		}
		evalTrain := func(c *scfg) trainEval {
			rr := runBasketExperiment(makeBasketInd(c.comp), trainB, cappedParams(c)).Full
			return trainEval{report: rr, trades: rr.Trades}
		}
		betterTrain := func(a, b trainEval) bool {
			if !basketResearchReportUsable(a.report) {
				return false
			}
			if !basketResearchReportUsable(b.report) {
				return true
			}
			// На train-firstOOS отборе сначала риск-скорректированный результат,
			// затем доходность и число сделок как tie-breaker.
			if a.report.Calmar != b.report.Calmar {
				return a.report.Calmar > b.report.Calmar
			}
			if a.report.TotalRetPct != b.report.TotalRetPct {
				return a.report.TotalRetPct > b.report.TotalRetPct
			}
			return a.trades < b.trades
		}
		// Список осей: каждый кандидат меняет один параметр конфига.
		type cand struct {
			desc  string
			apply func(*scfg)
		}
		type axis struct {
			name  string
			cands []cand
		}
		setComp := func(ma int, thr float64, veto string) func(*scfg) {
			return func(c *scfg) { c.comp.MinAgree, c.comp.AgreeThr, c.comp.Veto = ma, thr, veto }
		}
		axes := []axis{
			{"кворум", []cand{
				{"согласие 0", setComp(0, 0.5, "")},
				{"согласие 2", setComp(2, 0.5, "тренд")},
				{"согласие 3", setComp(3, 0.5, "тренд")},
				{"согласие 4", setComp(4, 0.5, "тренд")},
			}},
			{"veto", []cand{
				{"без veto", func(c *scfg) { c.comp.Veto = "" }},
				{"veto тренд", func(c *scfg) { c.comp.Veto = "тренд" }},
			}},
			{"agreeThr", []cand{
				{"порог 0.35", func(c *scfg) { c.comp.AgreeThr = 0.35 }},
				{"порог 0.50", func(c *scfg) { c.comp.AgreeThr = 0.5 }},
				{"порог 0.65", func(c *scfg) { c.comp.AgreeThr = 0.65 }},
			}},
			{"тренд SMA", []cand{
				{"выкл", func(c *scfg) { c.bp.TrendBars = 0 }},
				{"SMA 10", func(c *scfg) { c.bp.TrendBars = 10 }},
				{"SMA 20", func(c *scfg) { c.bp.TrendBars = 20 }},
				{"SMA 50", func(c *scfg) { c.bp.TrendBars = 50 }},
			}},
			{"minStop", []cand{
				{"0.004", func(c *scfg) { c.bp.MinStopPct = 0.004 }},
				{"0.008", func(c *scfg) { c.bp.MinStopPct = 0.008 }},
				{"0.012", func(c *scfg) { c.bp.MinStopPct = 0.012 }},
				{"0.02", func(c *scfg) { c.bp.MinStopPct = 0.02 }},
			}},
			{"rvol", []cand{
				{"выкл", func(c *scfg) { c.bp.RVOLMin = 0 }},
				{"1.2", func(c *scfg) { c.bp.RVOLMin = 1.2 }},
				{"1.5", func(c *scfg) { c.bp.RVOLMin = 1.5 }},
				{"2.0", func(c *scfg) { c.bp.RVOLMin = 2.0 }},
			}},
			{"инверсия", []cand{
				{"выкл", func(c *scfg) { c.bp.InverseVol = false }},
				{"вкл", func(c *scfg) { c.bp.InverseVol = true }},
			}},
			{"топ-N", []cand{
				{"0", func(c *scfg) { c.bp.MaxPositions, c.bp.MaxShorts = 0, 0 }},
				{"5", func(c *scfg) { c.bp.MaxPositions, c.bp.MaxShorts = 5, 5 }},
				{"10", func(c *scfg) { c.bp.MaxPositions, c.bp.MaxShorts = 10, 10 }},
			}},
			{"ребаланс", []cand{
				{"выкл", func(c *scfg) { c.bp.Rebalance = false }},
				{"вкл", func(c *scfg) { c.bp.Rebalance = true }},
			}},
			{"trimThresh", []cand{
				{"1.3", func(c *scfg) { c.bp.TrimThresh = 1.3 }},
				{"1.5", func(c *scfg) { c.bp.TrimThresh = 1.5 }},
				{"2.0", func(c *scfg) { c.bp.TrimThresh = 2.0 }},
			}},
		}

		// Стартовые точки (несколько, чтобы не застрять в локальном максимуме).
		mkStart := func(ma int, thr float64, veto string, sma int, stop, rvol float64, iv bool, topN int, reb bool, trim float64) *scfg {
			c := strategy.NewComposite()
			c.MinAgree, c.AgreeThr, c.Veto = ma, thr, veto
			p := base
			p.TrendBars = sma
			p.MinStopPct = stop
			p.RVOLMin = rvol
			p.InverseVol = iv
			p.MaxPositions, p.MaxShorts = topN, topN
			p.Rebalance = reb
			p.TrimThresh = trim
			return &scfg{comp: c, bp: p}
		}
		starts := []*scfg{
			mkStart(*agreeMin, *agreeThr, *veto, 0, *minStopPct, 0, false, 0, true, 1.5), // текущие дефолты
			mkStart(0, 0.5, "", 0, 0.008, 0, false, 0, false, 1.5),                       // консервативно (всё выкл)
			mkStart(4, 0.5, "тренд", 20, 0.008, 1.5, true, 5, true, 1.5),                 // агрессивно (все фильтры)
		}

		// Генераторы плотных сеток для тонкой настройки float/ints.
		floats := func(name string, lo, hi, step float64, set func(c *scfg, v float64)) axis {
			var cs []cand
			for v := lo; v <= hi+1e-9; v += step {
				v := v
				cs = append(cs, cand{fmt.Sprintf("%.3g", v), func(c *scfg) { set(c, v) }})
			}
			return axis{name, cs}
		}
		ints := func(name string, vals []int, set func(c *scfg, v int)) axis {
			var cs []cand
			for _, v := range vals {
				v := v
				cs = append(cs, cand{fmt.Sprintf("%d", v), func(c *scfg) { set(c, v) }})
			}
			return axis{name, cs}
		}

		// descent — один проход координатного спуска от start по всем осям до сходимости.
		// Целевая метрика — только train: OOS остается чистым для финальной проверки.
		descent := func(start *scfg, axl []axis, rounds int, tag string) *scfg {
			cur := clone(start)
			curE := evalTrain(cur)
			fmt.Printf("%s── Спуск %s: старт %s%s\n train Calmar %s | доход %+.2f%% | сделок %d\n",
				colorYellow, tag, label(cur), colorReset, calmarStr(curE.report.Calmar),
				curE.report.TotalRetPct, curE.trades)
			bestE := curE
			for round := 1; round <= rounds; round++ {
				moved := false
				for _, ax := range axl {
					var bi int = -1
					var be trainEval
					for i := range ax.cands {
						c := clone(cur)
						ax.cands[i].apply(c)
						e := evalTrain(c)
						fmt.Printf("  [%s/%s=%s] train Calmar %s | доход %+.2f%% | сделок %d\n",
							ax.name, ax.cands[i].desc, label(c), calmarStr(e.report.Calmar),
							e.report.TotalRetPct, e.trades)
						if betterTrain(e, bestE) && (bi < 0 || betterTrain(e, be)) {
							bi, be = i, e
						}
					}
					if bi >= 0 {
						ax.cands[bi].apply(cur)
						bestE = be
						curE = be
						moved = true
						fmt.Printf("    ✔ ось %s → %s (train Calmar %s, доход %+.2f%%)\n",
							ax.name, ax.cands[bi].desc, calmarStr(bestE.report.Calmar), bestE.report.TotalRetPct)
					}
				}
				if !moved {
					break
				}
				fmt.Printf("  ─ раунд %d закрыт, train Calmar %s | доход %+.2f%%\n",
					round, calmarStr(bestE.report.Calmar), bestE.report.TotalRetPct)
			}
			fmt.Printf("%s── Результат спуска %s: %s%s\n   train Calmar %s | доход %+.2f%% | сделок %d\n",
				colorYellow, tag, label(cur), colorReset, calmarStr(bestE.report.Calmar),
				bestE.report.TotalRetPct, bestE.trades)
			return cur
		}

		var bestCfg *scfg
		var bestTrain trainEval
		for si, st := range starts {
			res := descent(st, axes, 6, fmt.Sprintf("#%d", si+1))
			e := evalTrain(res)
			if !basketResearchReportUsable(e.report) {
				continue
			}
			if bestCfg == nil || betterTrain(e, bestTrain) {
				bestCfg, bestTrain = res, e
			}
		}

		if bestCfg == nil {
			console.Status("error", "нет исследовательского прогона с корректным профилем исполнения")
			return
		}
		// Тонкая настройка (маленький шаг по float-осям) вокруг лучшего грубого конфига:
		// плотные сетки agreeThr / minStop / trimThresh / rvol и перебор minAgree/topN
		// — чтобы не застрять между узлами грубой сетки. OOS по-прежнему не участвует.
		fineAxes := []axis{
			floats("agreeThr", 0.30, 0.85, 0.05, func(c *scfg, v float64) { c.comp.AgreeThr = v }),
			floats("minStop", 0.004, 0.024, 0.002, func(c *scfg, v float64) { c.bp.MinStopPct = v }),
			floats("trimThresh", 1.1, 2.4, 0.1, func(c *scfg, v float64) { c.bp.TrimThresh = v }),
			floats("rvol", 0.0, 2.4, 0.1, func(c *scfg, v float64) { c.bp.RVOLMin = v }),
			ints("minAgree", []int{0, 1, 2, 3, 4, 5, 6}, func(c *scfg, v int) {
				if v >= 2 {
					c.comp.Veto = "тренд"
				}
				c.comp.MinAgree = v
			}),
			ints("topN", []int{0, 2, 4, 6, 8, 10, 15, 20}, func(c *scfg, v int) { c.bp.MaxPositions, c.bp.MaxShorts = v, v }),
			// Оси РИСКА (риск-менеджмент движка): размер позиции и circuit breaker.
			floats("риск/сделку", 0.005, 0.030, 0.005, func(c *scfg, v float64) { c.bp.Risk.PerTradeRisk = v }),
			floats("лимит поз.", 0.03, 0.10, 0.01, func(c *scfg, v float64) { c.bp.Risk.MaxPosShare = v }),
			floats("дневной стоп", 0.015, 0.06, 0.015, func(c *scfg, v float64) { c.bp.Risk.MaxDailyLoss = v }),
		}
		fine := descent(bestCfg, fineAxes, 3, fmt.Sprintf("файн-тюн (#%d)", len(starts)+1))
		if fe := evalTrain(fine); betterTrain(fe, bestTrain) {
			bestCfg, bestTrain = fine, fe
		}

		// OOS считаем только после завершения всего подбора.
		type oosEval struct {
			reps        [2]backtest.Report
			worst       float64
			avg         float64
			worstCalmar float64
			avgCalmar   float64
			trades      int
		}
		evalOOS := func(c *scfg) oosEval {
			var e oosEval
			e.worst = math.Inf(1)
			e.worstCalmar = math.Inf(1)
			windows := [][]backtest.BasketStock{oos1B, oos2B}
			for i, bk := range windows {
				rr := runBasketExperiment(makeBasketInd(c.comp), bk, cappedParams(c)).Full
				e.reps[i] = rr
				e.trades += rr.Trades
				if rr.TotalRetPct < e.worst {
					e.worst = rr.TotalRetPct
				}
				if rr.Calmar < e.worstCalmar {
					e.worstCalmar = rr.Calmar
				}
				e.avg += rr.TotalRetPct
				e.avgCalmar += rr.Calmar
			}
			e.avg /= 2
			e.avgCalmar /= 2
			return e
		}
		bestOOS := evalOOS(bestCfg)
		trainReport := runBasketExperiment(makeBasketInd(bestCfg.comp), trainB, cappedParams(bestCfg)).Full

		console.Section(fmt.Sprintf("Робастный набор параметров · %d бумаг · интервал %d мин · %d дней",
			len(bsp), *interval, *daysBack))
		console.Card("конфиг (метрика отбора: train Calmar; OOS-окна — только финальная проверка)", []console.KVRow{
			{Key: "конфиг", Val: console.Wh(label(bestCfg))},
			{Key: "кворум", Val: fmt.Sprintf("--agree-min %d --agree-thr %.2f --veto %s",
				bestCfg.comp.MinAgree, bestCfg.comp.AgreeThr, bestCfg.comp.Veto)},
			{Key: "фильтры", Val: fmt.Sprintf("--trend-filter %d | --min-stop-pct %.4f | --rvol %g | --inverse-vol %v | --max-positions %d | --rebalance %v --trim-thresh %.1f",
				bestCfg.bp.TrendBars, bestCfg.bp.MinStopPct, bestCfg.bp.RVOLMin,
				bestCfg.bp.InverseVol, bestCfg.bp.MaxPositions, bestCfg.bp.Rebalance, bestCfg.bp.TrimThresh)},
			{Key: "риски", Val: fmt.Sprintf("--risk-per-trade %.4f | --risk-max-pos-share %.4f | --risk-max-daily-loss %.4f",
				bestCfg.bp.Risk.PerTradeRisk, bestCfg.bp.Risk.MaxPosShare, bestCfg.bp.Risk.MaxDailyLoss)},
		})

		// Итог: train — результат отбора, OOS — честная проверка.
		console.Section("Метрики окон (OOS не использовались в подборе)")
		mrow := func(name string, rr backtest.Report) []console.Cell {
			return []console.Cell{
				console.Str(name),
				{S: fmt.Sprintf("%+.2f%%", rr.TotalRetPct), C: pctColor(rr.TotalRetPct)},
				console.Str(fmt.Sprintf("%.3f", rr.Sharpe)),
				{S: fmt.Sprintf("%.2f%%", rr.MaxDrawdown*100), C: pctColor(-rr.MaxDrawdown * 100)},
				console.Str(fmt.Sprintf("%d", rr.Trades)),
				console.Str(calmarStr(rr.Calmar)),
			}
		}
		rows := [][]console.Cell{mrow("train (подбор)", trainReport)}
		oosNames := []string{"OOS-1 (среднее окно)", "OOS-2 (последнее окно)"}
		for i, name := range oosNames {
			rows = append(rows, mrow(name, bestOOS.reps[i]))
		}
		rows = append(rows, []console.Cell{
			console.Str("итог"),
			{S: fmt.Sprintf("%+.2f%%", bestOOS.worst), C: pctColor(bestOOS.worst)},
			console.Str("-"),
			console.Str("-"),
			console.Str(fmt.Sprintf("%d", bestOOS.trades)),
			{S: fmt.Sprintf("среднее OOS %+.2f%%", bestOOS.avg), C: console.Muted},
		})
		console.Table([]string{"ОКНО", "ДОХОД", "ШАРП", "ПРОСАДКА", "СДЕЛОК", "CALMAR"},
			[]bool{false, true, true, true, true, true}, rows)

		// Явный вердикт: отрицательный OOS — это не «настройка», а причина не торговать.
		if bestOOS.trades == 0 {
			console.Verdict("err", "ВЕРДИКТ: OOS-окна не дали сделок — валидация недостаточна, включать автоторговлю нельзя.")
		} else if bestOOS.worst <= 0 {
			console.Verdict("err", fmt.Sprintf("ВЕРДИКТ: худшее OOS-окно отрицательное (%.2f%%). Включать автоторговлю нельзя: сначала нужен устойчивый профит на новых данных.", bestOOS.worst))
		} else {
			console.Verdict("ok", fmt.Sprintf("ВЕРДИКТ: худшее OOS-окно положительное (%.2f%%). Перед боем повторите на свежих данных и других наборах.", bestOOS.worst))
		}
		return
	}

	// Если ни web, ни автоторговля, ни бэктест не заданы — петли одной бумаги
	// больше нет: все режимы работают по списку акций.
	fmt.Println("Укажите режим работы:")
	fmt.Println("  --web          — веб-дашборд по всем бумагам списка")
	fmt.Println("  --trade        — автоторговля (по всем бумагам), обычно вместе с --web")
	fmt.Println("  --backtest     — бэктест по всем бумагам списка")
	fmt.Println("Список бумаг: --config <file.json> (по умолчанию — встроенный список ликвидных компаний).")
	return
}
