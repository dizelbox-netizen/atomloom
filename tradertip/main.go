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
//	go run . --web --trade --broker paper         // автоторговля на бумажном портфеле
//	go run . --web --trade --broker tinkoff --live   // реальный брокерский счёт
//	go run . --backtest                           // бэктест по всем бумагам списка
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"tradertip/internal/ai"
	"tradertip/internal/backtest"
	"tradertip/internal/broker"
	"tradertip/internal/datacenter"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/news"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

const (
	// ANSI-цвета для сигналов.
	colorGreen  = "\033[32m"
	colorRed    = "\033[31m"
	colorYellow = "\033[33m"
	colorReset  = "\033[0m"
)

func main() {
	interval := flag.Int("interval", 60, "интервал свечи в минутах (1-5-10 — внутридневной, 60 — часовой, 1440 — дневной). МОЕХ нативно отдаёт 1/10/60/1440; 5-мин и другие внутридневные агрегируются из 1-минутных")
	refresh := flag.Int("refresh", 5, "период опроса в секундах (пересчёт рекомендаций)")
	daysBack := flag.Int("history", 1, "сколько дней назад начинать загрузку свечей")
	backtestFlag := flag.Bool("backtest", false, "прогнать бэктест по загруженным свечам и показать метрики")
	webFlag := flag.Bool("web", false, "запустить web-дашборд для списка акций")
	guiFlag := flag.Bool("gui", false, "графическая оболочка: нативное окно с дашбордом (сборка с -tags gui)")
	addr := flag.String("addr", "127.0.0.1:8080", "адрес HTTP-сервера дашборда")
	configPath := flag.String("config", "config.json", "путь к JSON-конфигу списка акций (отсутствует → встроенный список)")
	buyBuffer := flag.Float64("buy-buffer", 0.0001, "запас выше рынка для цены покупки — маркетибельная лимитка (доля, напр. 0.002 = 0.2%)")
	sellBuffer := flag.Float64("sell-buffer", 0.0001, "запас ниже рынка для цены продажи (доля)")
	portfolioPath := flag.String("portfolio", "", "путь к файлу локального хранилища портфеля и депозита (пусто → data/<аккаунт>/portfolio.json)")

	brokerKind := flag.String("broker", "paper", "брокер для автоторговли: paper | tinkoff")
	dataSource := flag.String("data-source", "auto", "источник рыночных данных (свечи для индикаторов): moex | tinkoff | auto (по умолч. auto: Т-Инвестиции на реальном счёте, иначе MOEX)")
	token := flag.String("token", "", "API-токен Т-Инвестиций (приоритет над файлом)")
	tokenFile := flag.String("token-file", "token", "путь к локальному файлу с API-токеном Т-Инвестиций")
	account := flag.String("account", "", "идентификатор счёта Т-Инвестиций (пусто → авто-выбор/новый в песочнице)")
	sandbox := flag.Bool("sandbox", true, "работать с песочницей Т-Инвестиций (виртуальные деньги)")
	live := flag.Bool("live", false, "боевой контур Т-Инвестиций (реальные заявки)")
	liveConfirm := flag.Bool("live-confirm", false, "явное подтверждение боевого реального счёта; без этого флага --live отклоняется")
	tradeFlag := flag.Bool("trade", false, "включить автоторговлю")
	debugFlag := flag.Bool("debug", false, "подробный лог: попытки создания заявок и детали расчётов")
	executeMode := flag.String("execute", "auto", "режим исполнения рекомендаций: auto (автоматически) | manual (вручную, с подтверждением)")
	cooldown := flag.Duration("cooldown", 10*time.Minute, "интервал повторной покупки по одной бумаге")
	takeProfit := flag.Bool("takeprofit", true, "продавать также при достижении целевой цены")
	maxShare := flag.Float64("max-share", 0.03, "максимальная доля свободного капитала на одну бумагу")
	shortFlag := flag.Bool("short", false, "разрешить маржинальную торговлю/шорты: открывать короткую позицию по сильной рекомендации продажи без бумаги (в т.ч. бэктест)")
	livePriceFlag := flag.Bool("live-price", true, "при выставлении заявки дотаскивать лимитную цену до живой биржевой котировки (best ask/bid), если расчётная цена из свечей не пересекает спред; при недоступности L1 — расчётная цена")
	maxOrderErrors := flag.Int("max-order-errors", 3, "после скольких подряд идущих ошибок размещения заявок брокером приостановить новые входы (0 — выключить)")
	orderErrorCooldown := flag.Duration("order-error-cooldown", 5*time.Minute, "через сколько пауза входов (из-за max-order-errors) снимется сама и движок попробует входить снова (0 — держать паузу до первой успешной заявки)")
	shortLeverage := flag.Float64("short-leverage", 1.0, "плечо при открытии шорта (маржа = notional/плечо)")
	figiCache := flag.String("figi-cache", "", "файл кэша FIGI (пусто → data/<аккаунт>/figi_cache.json; '' явно — без кэша)")
	journalPath := flag.String("journal", "", "файл журнала автоторговли (пусто → data/<аккаунт>/journal.json; '' явно — только в памяти)")

	// 🔁 Адаптивная обратная связь (рефлексия): по исходам закрытых сделок урезать
	// размер входа после серии убытков и блокировать устойчиво убыточные бумаги.
	adaptiveFlag := flag.Bool("adaptive", true, "включить адаптивную обратную связь (самоанализ: анти-мартингейл по серии убытков + блокировка убыточных тикеров)")
	advStreak := flag.Int("adv-streak", 2, "после скольких подряд убыточных сделок входить мельче (0 — только блокировка)")
	advScale := flag.Float64("adv-scale", 0.7, "множитель размера входа при активной серии убытков")
	advBlockWR := flag.Float64("adv-block-wr", 0.35, "блокировать тикер, если его Win Rate ниже этого значения (0 — выключено)")
	advMinTrades := flag.Int("adv-min-trades", 10, "мин. число УБЫТОЧНЫХ закрытых сделок тикера, чтобы блокировать его как устойчиво убыточный (лимит считается по сливам, а не по общему числу сделок)")

	// 🧠 Торговый ИИ-Модуль: реальные рыночные снимки, hindsight-разметка и обучение.
	aiFlag := flag.Bool("ai", false, "включить Торговый ИИ-Модуль (сбор stockdata, post-market обучение, рекомендации)")
	aiDataDir := flag.String("ai-data", "stockdata", "каталог ИИ-модуля: stockdata/ГГГГ/ММ/ДД/TICKER.json")
	aiConfigPath := flag.String("ai-config", "", "конфиг ИИ-модуля (пусто → stockdata/ai.json)")
	aiBackfillDays := flag.Int("ai-backfill", 0, "историческая загрузка N дней перед запуском/обучением (например 365)")
	aiTrainOnly := flag.Bool("ai-train-only", false, "выполнить разметку/обучение и завершиться (для cron)")
	aiBackfillPause := flag.Duration("ai-backfill-pause", 300*time.Millisecond, "пауза между бумагами при исторической загрузке")

	// 📈 Аналитика и самообучаемый анализатор.
	dataDir := flag.String("data", "data", "каталог хранения закрытых сделок (data/ГГГГ/ММ/ДД.json)")
	modelFlag := flag.Bool("model", true, "включить самообучаемый анализатор истории сделок (нейросеть)")

	// 📰 Анализатор новостного фона (РФ 80% / СНГ 10% / мир 10%).
	newsFlag := flag.Bool("news", true, "включить анализатор новостного фона (смещение к рекомендациям)")
	newsIndexFlag := flag.Bool("news-index", true, "включить индексатор новостей — сбор из агрегаторов (обычно одного запуска достаточно — в остальных укажите --news-index=false)")
	newsdataDir := flag.String("newsdata", "newsdata", "каталог хранения новостей и весов сети (newsdata/ГГГГ/ММ/ДД.json)")
	newsSources := flag.String("news-sources", "newsdata/sources.json", "файл конфигурации источников-агрегаторов")

	// 🔒 Блок рисков.
	riskPerTrade := flag.Float64("risk-per-trade", 0.008, "риск на сделку, доля капитала (0.01 => 1% при стопе)")
	riskMaxPosShare := flag.Float64("risk-max-pos-share", 0.05, "лимит суммы сделки по акции, доля общего депозита")
	riskMaxShortShare := flag.Float64("risk-max-short-share", 0.05, "лимит номинала шорт-позиции по акции, доля общего депозита; 0 — без отдельного лимита концентрации")
	riskUseVolStop := flag.Bool("risk-use-vol-stop", true, "стоп/тейк из волатильности вместо фикс. процентов")
	riskStopPct := flag.Float64("risk-stop-pct", 0.01, "стоп-лосс, доля цены (если не волатильный)")
	riskTakePct := flag.Float64("risk-take-pct", 0.15, "тейк-профит, доля цены (если не волатильный)")
	riskMaxDaily := flag.Float64("risk-max-daily-loss", 0.02, "дневная просадка, при которой робот останавливается (блокирует новые входы, не трогая открытые позиции)")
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
	avoidSideways := flag.Bool("avoid-sideways", false, "не входить в новых лонг/шорт при режиме рынка «боковик» (режим РАСПОЗНАЁТСЯ по котировке)")
	// Мягкий режим-фильтр «боковика» — опция (по умолч. ВЫКЛЮЧЕН, т.к. в наборе есть
	// профильная стратегия покупки в боковике — см. channel.go). Когда входы в боковике
	// разрешены (avoid-sideways=false), старый фильтр резал размер входа в RangeFactor раз
	// и требовал балл не ниже RangeMinScore; теперь это не мешает боковик-стратегии.
	// Мягкий режим-фильтр «боковика» (вкл. по умолч.): в режиме «боковик» контртрендовые
	// входы (которые остаются разрешёнными после sideways-trend-veto) режутся по размеру в
	// RangeFactor раз и требуют балл не ниже RangeMinScore. По живым данным боковик убыточен.
	rangeGuard := flag.Bool("range-guard", true, "в режиме «боковик» резать размер входа и требовать выше порог балла")
	rangeFactor := flag.Float64("range-factor", 0.4, "множитель размера входа в режиме «боковик» (0.4 = 40 %); 0 — не входить вовсе")
	rangeMinScore := flag.Float64("range-min-score", 0.65, "повышенный порог балла композита для входа в режиме «боковик» (0 — не повышать)")
	sidewaysTrendVeto := flag.Bool("sideways-trend-veto", true, "в режиме «боковик» не открывать входы ТРЕНДОВЫХ стратегий (моментум/объёмы/фибоначчи/пробой-ретест/пивот/отскок-тренд): во флэте они дают ложные пробои; контртрендовые (отскок-уровень, ложный-пробой, канал, паттерны) остаются")
	lastEntryMinute := flag.Int("last-entry", 930, "дедлайн НОВЫХ входов — минуты от 0:00 МСК (930 = 15:30); после него новые лонг/шорт не открываются, чтобы не уходить «жёстким резом» к закрытию; 0 — выключено")
	// 💤 Минимальный размер позиции: заявки, чья стоимость съедается спредом/комиссией,
	// не открываются вовсе (защита от фрагментации портфеля на «мелочь»).
	minPositionRub := flag.Float64("min-position-rub", 1000, "минимальная стоимость позиции (₽) для новых входов; меньше — вход пропускается (0 — выключено)")

	// ⏱ Блок внутридневной торговли (максимальный выход до закрытия дня).
	// Включён по умолчанию — робот торгует в течение дня и к закрытию максимально
	// выходит из позиций (прибыльные сметает, убыточные режет в последние минуты).
	intradayFlag := flag.Bool("intraday", true, "внутридневной режим: принудительный выход до закрытия торгового дня (--intraday=false — выключить)")
	intradayHold := flag.String("intraday-hold", "", "тикеры, которые можно держать через ночь (через запятую)")
	// 📈 Управление выходом «не в минус»: скользящий стоп и нижняя граница стопа.
	trailFlag := flag.Bool("trail", true, "скользящий стоп-лосс: стоп движется вверх за ценой, прибыль «защёлкивается»")
	minStopPct := flag.Float64("min-stop-pct", 0.02, "нижняя граница стопа, доля цены (защита от ложных стопов; 0.02 = 2% — суженный стоп, чтобы убытки не съедали мелкую прибыль)")
	// Трендовый фильтр новых покупок: не открывать длинные позиции ниже долгой SMA —
	// отсекает входы «в падающий нож», заметно снижает просадку (проверено на бэктестах).
	trendFilter := flag.Int("trend-filter", 20, "трендовый фильтр новых входов: >0 — лонг только при цене выше SMA(N), шорт — только при цене ниже; 0 — выключено")
	// ⏫ Старший таймфрейм (MTF, TrendSpider): подтверждение входа трендом дневного SMA.
	htfFilter := flag.Int("htf-filter", 0, "старший таймфрейм (MTF): >0 — новые лонги только при восходящем дневном тренде SMA(N), шорты — при нисходящем; 0 — выключено")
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
	manageWinPct := flag.Float64("manage-win-pct", 0.008, "допустимый откат от пика при контроле прибыли, доля цены (0 — 2×волатильности)")
	// 🛡 Защитная лимитная продажа после покупки (скачок в прибыль).
	protectTake := flag.Bool("protect-take", true, "после успешной покупки сразу выставлять защитную ЛИМИТНУЮ продажу по цене входа + --protect-pct: при скачке цены бумага мгновенно уходит в прибыль. Заявка НЕ снимается движком по времени и отменяется только при выходе из позиции (например по стоп-лоссу). Работает на реальном счёте Т-Инвестиций (--broker tinkoff)")
	protectPct := flag.Float64("protect-pct", 0.035, "надбавка к цене входа для защитной лимитной продажи после покупки (доля: 0.015 = +1.5%)")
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
	strategyInclude := flag.String("strategy", "композит,пробой-ретест,моментум", "включить ТОЛЬКО перечисленные стратегии набора (через запятую; имена: композит, пробой-ретест, отскок-уровень, ложный-пробой, канал, паттерны, объёмы, фибоначчи, пивот, отскок-тренд). По умолчанию только трендовые — контртрендовые (паттерны, канал, отскок-уровень, ложный-пробой, фибоначчи, пивот) отключены, потому что на падающем рынке они «ловят падающие ножи»")
	strategyExclude := flag.String("no-strategy", "", "исключить перечисленные стратегии из набора (через запятую)")
	// 💰 Топ-N ротация, ребаланс и RVOL-подтверждение (Trade Ideas/Scanz/TrendSpider).
	maxPositions := flag.Int("max-positions", 0, "лимит одновременных длинных позиций (топ-N по силе); 0 — без ограничения")
	maxShorts := flag.Int("max-shorts", 0, "лимит одновременных шортов; 0 — без ограничения")
	rebalance := flag.Bool("rebalance", true, "ребаланс: подрезать перевесы позиций к целевому весу (частичный выход)")
	trimThresh := flag.Float64("trim-thresh", 1.5, "множитель целевого веса позиции, после которого ребаланс начинает урезать")
	inverseVol := flag.Bool("inverse-vol", false, "риск-парити: распределять капитал обратно пропорционально волатильности (Composer). Свип бэктестов показал, что по умолчанию отключает — режет прибыль (по умолч. false)")
	rvol := flag.Float64("rvol", 1.2, "подтверждение входов объёмом: RVOL >= этого значения (относительный объём, ~1.5 +); 0 — выключено (по умолч. выкл: на бэктест-свипе порог 1.5 понижал Calmar)")
	knifePct := flag.Float64("knife-pct", 0.05, "страж «падающего ножа»: не открывать лонг, если цена резко упала за последние ~10 свечей на эту долю (имнульс, напр. 0.02=2%); шорты — не на резкий рост; 0 — выключено")
	peakPct := flag.Float64("peak-pct", 0.03, "страж «пика» (зеркало ножа): не открывать лонг, если цена резко ВЫРОСЛА за последние ~10 свечей на эту долю (имнульс, напр. 0.03=3%) — защита от «покупки вершины» разогретого имнульса; 0 — выключено")
	maxVol := flag.Float64("max-vol", 0.2, "кап волатильности для НОВЫХ входов (доля: 0.2=20%): при волатильности выше порога новый лонг/шорт не открывается (защита от «взвинченных» бумаг и разрыва стопа); 0 — выключено")
	afterLossCooldown := flag.Duration("after-loss-cooldown", 60*time.Minute, "пауза повторного входа в тикер после убыточного закрытия (стоп-лосс): новые заявки по этой бумаге не создаются, пока не прошло это время (защита от «покупки падающего ножа»); 0 — выключено")
	minScore := flag.Float64("min-score", 0.6, "минимальный балл композита для НОВЫХ входов (длинных и шортов): входы со score слабее этого порога не открываются; 0 — выключено. По дневным данным score почти не отличает прибыльные входы от убыточных, поэтому порог отсекает в основном мелкие стопы и экономит комиссии")
	// ⚖️ «Конфликт-вето»: не входить, если хоть одна стратегия набора даёт ПРОТИВОПОЛОЖНЫЙ
	// сигнал заметной силы (например композит Buyer при медвежьем «отскок-уровне») — вход
	// по «оспоренному» композиту слабый и часто убыточный. Порог — |score| противоположной
	// стратегии; 0 — выключено.
	conflictThr := flag.Float64("conflict-thr", 0.35, "конфликт-вето: если хоть одна стратегия набора даёт противоположный сигнал с |балл| ≥ порога — новый вход блокируется (слабый «оспоренный» композит не открываем); 0 — выключено")
	momentumGate := flag.Bool("momentum-gate", true, "«моментум-гейт»: стратегия «моментум» как префильтр новых лонгов — лонги прочих стратегий открываются только при бычьей структуре моментума (цена > SMA(30), SMA(30) растёт, EMA(10) > EMA(30)); входы самой «моментум» не ограничены (она по построению входит только в подтверждённый восходящий тренд); false — выключено")
	breadthMin := flag.Float64("breadth-min", 0.6, "рыночная широта как риск-он/риск-офф фильтр НОВЫХ лонгов: доля бумаг списка выше своего тренда (цена > SMA(20)); если доля ниже порога — большинство рынка падает, новые лонги гасятся; 0 — выключено")

	// 📡 Блок данных/исполнения.
	retries := flag.Int("retries", 3, "число попыток запроса к API")
	rps := flag.Float64("rps", 10, "максимум запросов в секунду к бирже")

	// 🔁 Блок бэктеста/валидации.
	backtestBasketFlag := flag.Bool("backtest-basket", false, "корзинный бэктест по правилам реального движка (risk-размер, trailing, внутридневной выход, комиссии). Свечи: интервал --interval, глубина --history")
	csBacktestFlag := flag.Bool("cs-backtest", false, "кросс-секционный long-short по относительной силе: ранжируем ВЕСЬ список по доходности за --cs-lookback, держим TopK сильнейших (лонг) и BottomK слабейших (шорт). Проверка другого класса альфы. Свечи: --interval, --history")
	csLookback := flag.Int("cs-lookback", 20, "баров для расчёта силы (trailing return) в --cs-backtest")
	csRebalance := flag.Int("cs-rebalance", 5, "через сколько баров ребаланс в --cs-backtest")
	csTopK := flag.Int("cs-topk", 5, "сколько сильнейших держать в лонге в --cs-backtest")
	csBottomK := flag.Int("cs-bottomk", 5, "сколько слабейших держать в шорте в --cs-backtest (0 — только лонги)")
	csGrid := flag.Bool("cs-grid", false, "сетка конфигураций кросс-секционного long-short (лонг-только/лонг-шорт × lookback) за одну загрузку данных")
	csOOS := flag.Bool("cs-oos", false, "out-of-sample раскол: прогнать сетку на РАННЕЙ и ПОЗДНЕЙ половинах истории независимо (проверка устойчивости lookback)")
	overnightFlag := flag.Bool("overnight-backtest", false, "overnight/intraday декомпозиция: держим только close→open (overnight) или только open→close (intraday) по всей вселенной; вывод по всему окну и по ранней/поздней половинам (OOS)")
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

	// 🔍 Аудит: прогон всех 4 блоков на реальных данных по встроенному списку.
	auditFlag := flag.Bool("audit", false, "аудит: прогнать реальные данные за период по встроенному списку акций через все 4 блока, проверить корректность и сформировать отчёт")
	auditReport := flag.String("audit-report", "AUDIT.md", "путь к файлу отчёта аудита (markdown)")
	auditDays := flag.Int("audit-days", 180, "глубина аудита в днях (по умолчанию 180 — полгода)")
	auditTopN := flag.Int("audit-top", 100, "сколько наиболее ликвидных бумаг участвует в аудите")
	auditInterval := flag.Int("audit-interval", 5, "интервал свечи в минутах для аудита (60 — часовые, 1440 — дневные)")
	flag.Parse()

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
		{"--max-share", *maxShare, true},
	}
	for _, f := range fractions {
		if f.value < 0 || (!f.allow && f.value == 0) || f.value > 1 {
			fmt.Fprintf(os.Stderr, "некорректное значение %s=%.4g: ожидалось число от 0 до 1%s\n",
				f.name, f.value, map[bool]string{true: " (>0)", false: ""}[f.allow])
			os.Exit(2)
		}
	}
	if *shortLeverage < 1 {
		fmt.Fprintf(os.Stderr, "некорректное значение --short-leverage=%.4g: минимум 1\n", *shortLeverage)
		os.Exit(2)
	}
	if *scaleFirst < 0 || *scaleFirst > 1 {
		fmt.Fprintf(os.Stderr, "некорректное значение --scale-first=%.4g: ожидалась доля от 0 до 1\n", *scaleFirst)
		os.Exit(2)
	}
	if *interval <= 0 {
		fmt.Fprintf(os.Stderr, "некорректное значение --interval=%d: должно быть > 0 минут\n", *interval)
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

	// Защита от случайного боевого контура: --live без явного подтверждения запрещён.
	// Это отдельный флаг, а не просто двойное --live, чтобы решение было осознанным.
	if *live && !*liveConfirm {
		fmt.Fprintln(os.Stderr, "боевой режим --live запрещён без явного подтверждения: добавьте --live-confirm, если понимаете риск реальных заявок")
		os.Exit(2)
	}

	// --sweep-wf — specialized режим внутри свипа. Разрешаем запуск только с этим
	// флагом: иначе пользователь получал «Укажите режим работы», хотя флаг описан
	// как самостоятельный режим валидации.
	if *sweepWF {
		*sweepFlag = true
	}

	// Идентификатор счёта обязателен: по нему разделяется хранение сделок
	// (data/<аккаунт>/…) и статистика «Аналитики».
	if *account == "" {
		fmt.Fprintln(os.Stderr, "параметр --account обязателен: укажите идентификатор счёта (например --account main или --account sandbox)")
		os.Exit(2)
	}

	debugEnabled = *debugFlag // включаем подробный лог, если задан --debug

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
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
		idayCfg := intraday.DefaultConfig()
		for _, t := range strings.Split(*intradayHold, ",") {
			if t = strings.TrimSpace(t); t != "" {
				idayCfg.HoldOvernight = append(idayCfg.HoldOvernight, t)
			}
		}
		iday = intraday.New(idayCfg)
	}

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
	ind := strategy.NewSet(strategy.SetConfig{Composite: composite, Enabled: strategyFlagSet(*strategyInclude, *strategyExclude)})

	// Список акций грузим всегда: по нему работают web-дашборд, автоторговля и бэктест.
	stocks, err := loadStocks(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("%sОнлайн-советник tradertip%s\n", colorYellow, colorReset)
	fmt.Printf("Бумаг в списке: %d | интервал свечи: %d мин | стратегий: %d (%s) | опрос каждые %d с\n\n",
		len(stocks), *interval, len(ind.Names()), strings.Join(ind.Names(), ", "), *refresh)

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

	// В debug-режиме весь консольный лог (не только [debug], но и [engine]/[web]/…)
	// дублируем в файл аккаунта data/<аккаунт>/debug.log, чтобы его можно было смотреть
	// без прокрутки терминала. Как и раньше, события по-прежнему идут и в консоль.
	if *debugFlag {
		InitDebugLog(filepath.Join(accountPath, "debug.log"))
		defer CloseDebugLog()
	}

	portfolioFile := *portfolioPath
	if portfolioFile == "" {
		portfolioFile = filepath.Join(accountPath, "portfolio.json")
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
		pf, err = NewPortfolio(portfolioFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	if *tradeFlag || needLive {
		jn = broker.NewJournal(journalFile)
		switch *brokerKind {
		case "paper":
			if pf == nil {
				pf, err = NewPortfolio(portfolioFile)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
			}
			pb := &paperBroker{pf: pf}
			pb.SetCost(costModel)
			pb.SetLeverage(*shortLeverage)
			br = pb
			// Разрешение шортов в бумажном портфеле синхронизируем со стартовым флагом.
			if *shortFlag {
				pf.SetShort(true)
			}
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
				Watchlist: refs, FigiCache: figiCacheFile, FigiCacheSave: true,
				RPS: *rps,
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				if *tradeFlag {
					os.Exit(1)
				}
			}
		default:
			fmt.Printf("неизвестный брокер %q (допустимо: paper, tinkoff)\n", *brokerKind)
			os.Exit(2)
		}
	}

	// Источник рыночных данных (свечи для индикаторов и дашборда): MOEX ISS по
	// умолчанию; при реальной торговле по токену (--data-source auto) — Т-Инвестиции.
	src, srcName := resolveDataSource(*dataSource, br, client)
	if src == nil {
		fmt.Fprintln(os.Stderr, srcName)
		os.Exit(2)
	}
	fmt.Printf("Источник рыночных данных: %s\n", srcName)

	// Один общий справочник лотов MOEX: нужен и бумажному портфелю, и бэктестам.
	// Ошибка не останавливает программу, но делает предупреждение — дешевле, чем
	// фрагментировать позиции по одной штуке там, где реальный лот 1000 шт.
	lotSizes, lotErr := client.LotSizes(ctx)
	if lotErr != nil {
		fmt.Fprintf(os.Stderr, "предупреждение: не получены лоты MOEX (%v) — paper/бэктест могут быть неточными\n", lotErr)
	}
	if pb, ok := br.(*paperBroker); ok {
		pb.SetLots(lotSizes)
	}

	engCfg := EngineConfig{
		TakeProfit:  *takeProfit,
		Cooldown:    *cooldown,
		MaxShare:    *maxShare,
		Trailing:    *trailFlag,
		MinStopPct:  *minStopPct,
		Manual:      *executeMode != "auto",
		TrendBars:   *trendFilter,
		HTFBars:     *htfFilter,
		MTFBreakout: *mtfBreakout,
		Short:       *shortFlag,
		// Плечо в EngineConfig оставлено для совместимости; источник истины — riskCfg.
		Leverage:           riskCfg.ShortLeverage,
		LivePrice:          *livePriceFlag,
		MaxOrderErrors:     *maxOrderErrors,
		OrderErrorCooldown: *orderErrorCooldown,
		GuardExitProfit:    *guardExitProfit,
		MinExitProfit:      *minExitProfit,
		EarlyExitLoss:      *earlyExitLoss,
		ScaleOut:           *scaleOut,
		ScaleFirst:         *scaleFirst,
		ManageWinners:      *manageWinners,
		ManageWinPct:       *manageWinPct,
		SignalTPPct:        *signalTP,
		SignalSLPct:        *signalSL,
		SignalHorizon:      *signalHorizon,
		RVOLMin:            *rvol,
		KnifePct:           *knifePct,
		PeakPct:            *peakPct,
		MaxVol:             *maxVol,
		AvoidSideways:      *avoidSideways,
		RangeGuard:         *rangeGuard,
		RangeFactor:        *rangeFactor,
		RangeMinScore:      *rangeMinScore,
		SidewaysTrendVeto:  *sidewaysTrendVeto,
		LastEntryMinute:    *lastEntryMinute,
		MinPositionValue:   *minPositionRub,
		AfterLossCooldown:  *afterLossCooldown,
		MinEntryScore:      *minScore,
		ContradictThr:      *conflictThr,
		MomentumGate:       *momentumGate,
		BreadthMin:         *breadthMin,
		MaxPositions:       *maxPositions,
		MaxShorts:          *maxShorts,
		Rebalance:          *rebalance,
		TrimThresh:         *trimThresh,
		InverseVol:         *inverseVol,
		ProtectTake:        *protectTake,
		ProtectPct:         *protectPct,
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
	if *modelFlag {
		if accountTS == nil {
			fmt.Fprintln(os.Stderr, "предупреждение: --model требует указанный --data (хранилище недоступно)")
		} else {
			an, err = model.NewAnalyzer(filepath.Join(*dataDir, "model.json"))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Самообучаемый анализатор включён (нейросеть + статистика).\n")
			// Фоновая дообучение модели на данных ВСЕХ аккаунтов.
			go learnLoop(ctx, allTS, an)
		}
	}

	// 📰 Анализатор новостного фона (фоновый процесс): собирает новости с агрегаторов
	// РФ/СНГ/мир, сопоставляет с бумагами/отраслями/рынком и даёт смещение рекомендациям.
	var nan *news.Analyzer
	if *newsFlag {
		newsStore, nerr := news.NewStore(*newsdataDir)
		if nerr != nil {
			fmt.Fprintln(os.Stderr, nerr)
			os.Exit(1)
		}
		cfg, nerr := news.LoadConfig(*newsSources)
		if nerr != nil {
			fmt.Fprintln(os.Stderr, nerr)
			os.Exit(1)
		}
		mapper := news.NewMapper(toListedStocks(stocks))
		nan, nerr = news.NewAnalyzer(newsStore, mapper, cfg, filepath.Join(*newsdataDir, "net.json"))
		if nerr != nil {
			fmt.Fprintln(os.Stderr, nerr)
			os.Exit(1)
		}
		rf, _ := news.RegionWeights(cfg)
		fmt.Fprintf(os.Stderr, "Анализатор новостного фона включён (РФ %.0f%% / СНГ %.0f%% / мир %.0f%%).\n",
			rf["ru"]*100, rf["cis"]*100, rf["world"]*100)
		httpClient := &http.Client{Timeout: 15 * time.Second}
		if *newsIndexFlag {
			// Индексатор: качает новости из агрегаторов и пишет в newsdata/.
			// Обычно достаточно одного такого запуска (одного инстанса).
			fmt.Fprintf(os.Stderr, "Индексатор новостей включён: сбор новостей из агрегаторов.\n")
			go newsLoop(ctx, nan, httpClient)
		} else {
			// Только анализ: периодически перечитываем newsdata/, собранное
			// индексатором в другом запуске (без обращения к сети).
			go newsReloadLoop(ctx, nan)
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

	// 🧠 Инициализация ИИ-модуля.
	// По умолчанию конфиг ИИ хранится вместе с его данными: stockdata/ai.json.
	if *aiConfigPath == "" {
		*aiConfigPath = filepath.Join(*aiDataDir, "ai.json")
	}
	var aiSvc *ai.Service
	if *aiFlag || *aiTrainOnly || *aiBackfillDays > 0 {
		// ИИ-цикл не должен делить rate-limiter с основным дашбордом: иначе при
		// большом списке бумаг он забирает все запросы и UI остаётся в «загрузке».
		aiSource := src
		if _, isMOEX := src.(*moex.Client); isMOEX {
			aiSource = moex.NewResilient(20*time.Second,
				datacenter.RetryOpts{Attempts: *retries, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second},
				math.Max(1, *rps/4))
		}
		aiSvc, err = ai.NewService(*aiDataDir, *aiConfigPath, ai.Config{CandleInterval: *interval})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(aiSvc.Config().Tickers) == 0 {
			tickers := make([]string, 0, len(stocks))
			for _, x := range stocks {
				tickers = append(tickers, x.Ticker)
			}
			svc := aiSvc
			svc.SetTickers(tickers)
		}
		// «Торговый ИИ-Модуль» как 12-я strategy набора: его BUY/SELL (с уверенностью)
		// участвуют в OR-агрегации рекомендации к покупке/продаже. Провайдер вешается на
		// общий *strategy.Set (ind), чтобы сигнал был виден и движку, и дашборду.
		ind.SetAIProvider(func(ticker string) strategy.Result {
			rec := aiSvc.Recommend(ticker, time.Now())
			if rec.ID == "" {
				return strategy.Result{Name: "ai", Signal: strategy.Hold}
			}
			r := strategy.Result{
				Name:   "ai",
				Detail: fmt.Sprintf("ИИ-модуль %s (уверенность %.0f%%)", rec.Action, rec.Confidence*100),
			}
			switch rec.Action {
			case "BUY":
				r.Signal, r.Score, r.Fired = strategy.Buy, rec.Confidence, true
			case "SELL":
				r.Signal, r.Score, r.Fired = strategy.Sell, -rec.Confidence, true
			}
			return r
		})
		aiLoopStarted := false
		if *aiBackfillDays > 0 {
			// В интерактивных режимах backfill/обучение не блокирует запуск UI:
			// дашборд начинает отвечать сразу, а ИИ работает в фоне.
			if wantDash || *guiFlag || *tradeFlag {
				go func() {
					if err := aiBackfillAndTrain(ctx, aiSource, stocks, aiSvc, *aiBackfillDays, *interval, *spreadPct, *aiBackfillPause); err != nil {
						log.Printf("[ai-backfill] завершено с ошибкой: %v", err)
						return
					}
					runAILoop(ctx, aiSource, stocks, aiSvc, *interval, *refresh, *spreadPct)
				}()
				aiLoopStarted = true
			} else if err := aiBackfillAndTrain(ctx, aiSource, stocks, aiSvc, *aiBackfillDays, *interval, *spreadPct, *aiBackfillPause); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		} else if *aiTrainOnly {
			if _, err := aiSvc.LabelAll(ctx); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if _, err := aiSvc.Train(ctx); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
		// ИИ-цикл запускаем только в интерактивных/торговых режимах. В бэктестах,
		// walk-forward и sweep он создал бы лишний сетевой/файловый шум и исказил бы замеры.
		if !aiLoopStarted && (*webFlag || *guiFlag || *tradeFlag) {
			go runAILoop(ctx, aiSource, stocks, aiSvc, *interval, *refresh, *spreadPct)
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
			brokerLine = "paper — бумажный портфель"
		}
	}
	intraDesc := "выключен"
	if iday != nil && *intradayFlag {
		// Summary уже начинается с «внутридневной режим: …» — не дублируем.
		intraDesc = strings.TrimPrefix(iday.Summary(), "внутридневной режим: ")
	}

	fmt.Println("───────────────────────────")
	fmt.Printf("%s██ Стартовая конфигурация%s\n", colorYellow, colorReset)
	fmt.Printf("Режим: %s\n", mode)
	fmt.Printf("Индикатор: композит всех (14), равные веса | свеча: %d мин | история: %d дн | опрос: %d с\n",
		*interval, *daysBack, *refresh)
	fmt.Printf("Бумаг в списке: %d | конфиг: %s\n", len(stocks), *configPath)
	fmt.Printf("Брокер: %s | исполнение: %s\n", brokerLine, execDesc)
	fmt.Printf("Комиссия: %.3f%% | спред: %.3f%% | скольжение: %.3f%%\n",
		*commissionPct*100, *spreadPct*100, *slippagePct*100)
	fmt.Printf("Риски: риск/сделку %.1f%% | лимит позиции %.1f%% | лимит шорта %.1f%% | плечо шорта %.1fx | дневной стоп %.1f%% | доля на бумагу %.1f%%\n",
		*riskPerTrade*100, *riskMaxPosShare*100, *riskMaxShortShare*100, *shortLeverage, *riskMaxDaily*100, *maxShare*100)
	fmt.Printf("Стоп/тейк: %s | пауза между покупками: %v\n",
		volStopDesc(*riskUseVolStop, *riskStopPct, *riskTakePct), *cooldown)
	fmt.Printf("Внутридневной режим: %s\n", intraDesc)
	if ad != nil {
		fmt.Printf("Адаптивная обратная связь: серия убытков ≥%d → вход ×%.0f%% | блокировка тикеров WinRate<%d%% после %d убыточных сделок\n",
			*advStreak, *advScale*100, int(*advBlockWR*100), *advMinTrades)
	}
	if accountTS != nil {
		fmt.Printf("Счёт: %s | сделки аккаунта: %s | модель (все счета): %s\n",
			*account, accountTS.Dir(), filepath.Join(*dataDir, "model.json"))
		fmt.Printf("Персистентность: снапшот дашборда %s | состояние движка %s | портфель %s | журнал %s | кэш FIGI %s\n",
			snapPath, statePath, portfolioFile, journalFile, figiCacheFile)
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
	if aiSvc != nil {
		onFlags = append(onFlags, "Торговый ИИ-Модуль")
	}
	if *newsFlag && nan != nil {
		onFlags = append(onFlags, "анализатор новостного фона")
	}
	if *newsIndexFlag && nan != nil {
		onFlags = append(onFlags, "индексатор новостей (сбор)")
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
		fmt.Printf("Включено: %s\n", strings.Join(onFlags, ", "))
	}
	fmt.Println("───────────────────────────")

	// Режим дашборда (web или графическая оболочка): список акций из конфига,
	// HTTP-сервер с теми же «контроллерами».
	if wantDash {
		var eng *Engine
		if *tradeFlag && br != nil {
			eng = NewEngine(engCfg, br, jn, riskEng, costModel, *regimeFlag)
			eng.SetIntraday(iday)
			eng.SetTrades(accountTS)
			eng.SetAllTradesStore(allTS)
			eng.SetAdaptive(ad)
			eng.SetModel(an)
			eng.SetNewsAnalyzer(nan)
			eng.SetSignalTracker(NewSignalTracker(filepath.Join(*dataDir, sanitizeAccount(*account), "signals.json")))
			if pf != nil {
				eng.SetDepositBase(pf.GetDeposit())
			}
			// Персистентность: восстанавливаем внутреннее состояние движка (открытые
			// позиции для P/L, стопы, cooldown, серию убытков) после рестарта.
			eng.SetStatePath(statePath)
			eng.RestoreState()
			// Подгружаем активные заявки брокера, уже выставленные на счёт (после
			// перезапуска), — чтобы учитывать зарезервированные ими средства.
			if err := eng.SyncWorking(ctx); err != nil {
				log.Printf("[main] синхронизация заявок брокера: %v", err)
			}
			go runTrade(ctx, src, ind, stocks, eng,
				time.Duration(*refresh)*time.Second, *interval, *daysBack, *buyBuffer, *sellBuffer)
		}
		// Для графической оболочки иной порт по умолчанию, чтобы не конфликтовать
		// с одновременным --web (8080); явный --addr уважается.
		appAddr := *addr
		if *guiFlag && !flagSet("addr") {
			appAddr = "127.0.0.1:8090"
		}
		d := newDashboard(stocks, src, ind, pf, br, jn, eng, *account, *refresh, *interval, *daysBack, *trendFilter, *htfFilter, *minStopPct, *inverseVol, *intradayFlag, *buyBuffer, *sellBuffer, appAddr)
		d.SetTradesStore(accountTS)
		d.SetAllTradesStore(allTS)
		d.SetNewsAnalyzer(nan)
		d.SetModel(an)
		d.SetAI(aiSvc)
		// Отдельный источник для графика истории: для MOEX — свежий клиент, не делящий
		// rate-limiter с циклом опроса (иначе /api/history «голодает»); для Т-Инвестиций —
		// тот же брокерский источник.
		if _, isMoex := src.(*moex.Client); isMoex {
			d.SetHistoryClient(moex.New(20 * time.Second))
		} else {
			d.SetHistoryClient(src)
		}
		// Каждую закрытую сделку движок передаёт дашборду: она уходит в SSE-поток
		// ("trade") и в метрики сессии "/metrics".
		if eng != nil {
			eng.SetOnClosed(d.publishTrade)
		}
		// Персистентность дашборда: восстанавливаем снапшот (котировки/баллы/индикаторы)
		// из прошлого запуска, чтобы карта была заполнена сразу, до первого цикла.
		d.SetSnapshotPath(snapPath)
		d.LoadSnapshot()
		if *guiFlag {
			runGUI(ctx, d)
		} else {
			runWeb(ctx, d)
		}
		return
	}

	// Режим чистого автотрейдера (без web-интерфейса).
	if *tradeFlag && br != nil {
		eng := NewEngine(engCfg, br, jn, riskEng, costModel, *regimeFlag)
		eng.SetIntraday(iday)
		eng.SetTrades(accountTS)
		eng.SetAllTradesStore(allTS)
		eng.SetAdaptive(ad)
		eng.SetModel(an)
		eng.SetNewsAnalyzer(nan)
		eng.SetSignalTracker(NewSignalTracker(filepath.Join(*dataDir, sanitizeAccount(*account), "signals.json")))
		if pf != nil {
			eng.SetDepositBase(pf.GetDeposit())
		}
		// Персистентность: восстанавливаем внутреннее состояние движка после рестарта.
		eng.SetStatePath(statePath)
		eng.RestoreState()
		// Подгружаем активные заявки брокера, уже выставленные на счёт (после
		// перезапуска), — чтобы учитывать зарезервированные ими средства.
		if err := eng.SyncWorking(ctx); err != nil {
			log.Printf("[main] синхронизация заявок брокера: %v", err)
		}
		runTrade(ctx, src, ind, stocks, eng,
			time.Duration(*refresh)*time.Second, *interval, *daysBack, *buyBuffer, *sellBuffer)
		return
	}

	// Режим бэктеста/валидации по всему списку: дневные свечи по каждой бумаге,
	// комиссии, OOS, сводка по списку и Monte Carlo по агрегированным сделкам.
	if *backtestFlag {
		from := time.Now().AddDate(0, 0, -365**btYears)
		type btOut struct {
			ticker, name string
			label        string // ошибка загрузки/пустые данные
			res          *backtest.Result
			candles      int
		}
		outs := make([]btOut, len(stocks))
		var wg sync.WaitGroup
		for i, s := range stocks {
			wg.Add(1)
			i, s := i, s
			go func() {
				defer wg.Done()
				outs[i].ticker, outs[i].name = s.Ticker, s.Name
				candles, err := src.Candles(ctx, s.Ticker, 1440, from, time.Now())
				if err != nil {
					outs[i].label = "ошибка: " + err.Error()
					return
				}
				params := backtest.Params{
					Initial:  100_000,
					Cost:     execution.CostModel{CommissionPct: *commissionPct, SpreadPct: *spreadPct, SlippagePct: *slippagePct},
					Short:    *shortFlag,
					Leverage: *shortLeverage,
				}
				if *btOOS > 0 {
					params.OOSFrac = *btOOS
				}
				// --backtest всегда работает на дневных свечах (интервал 1440), поэтому
				// внутридневной режим (принудительный выход в конце дня) к нему не
				// применяется: на дневном баре он вырождал торговлю в мгновенные
				// «купил-продал» с двойной комиссией. Intraday осмыслен только в
				// корзинном бэктесте --backtest-basket на внутридневном интервале.
				outs[i].res = backtest.Run(ind, candles, params)
				outs[i].candles = len(candles)
			}()
		}
		wg.Wait()

		var rets []float64
		var allTrades []backtest.Trade
		totalTrades, done := 0, 0
		var retSum float64
		for _, o := range outs {
			if o.res == nil || o.candles == 0 {
				fmt.Printf("\n%s── %s (%s): %s%s\n", colorYellow, o.ticker, o.name, o.label, colorReset)
				continue
			}
			fmt.Printf("\n%s═══════ %s (%s) ═══════%s\n", colorYellow, o.ticker, o.name, colorReset)
			printReport(o.res.Full)
			if o.res.OOS.Trades > 0 {
				printReport(o.res.OOS)
			}
			done++
			retSum += o.res.Full.TotalRetPct
			totalTrades += o.res.Full.Trades
			rets = append(rets, o.res.Full.TotalRetPct)
			allTrades = append(allTrades, o.res.Trades...)
		}

		// Сводка по рынку: средняя/медианная доходность стратегии и доля прибыльных.
		if done > 0 {
			sort.Float64s(rets)
			avg := retSum / float64(done)
			med := rets[len(rets)/2]
			if len(rets)%2 == 0 {
				med = (rets[len(rets)/2-1] + rets[len(rets)/2]) / 2
			}
			prof := 0
			for _, r := range rets {
				if r > 0 {
					prof++
				}
			}
			fmt.Printf("\n%s─── Сводка по рынку (%d бумаг) ───%s\n", colorYellow, done, colorReset)
			fmt.Printf("Средняя доходность стратегии: %+.2f%% | медиана: %+.2f%%\n", avg, med)
			fmt.Printf("Прибыльных стратегий: %d из %d (%.0f%%)\n", prof, done, float64(prof)/float64(done)*100)
			fmt.Printf("Суммарно сделок: %d\n", totalTrades)
		} else {
			fmt.Println("\nБэктест: данные не получены ни по одной бумаге.")
		}

		if *btMC > 0 && len(allTrades) > 0 {
			mc := backtest.MonteCarlo(allTrades, 100_000.0, *btMC, 0.3, 42)
			fmt.Printf("\n%sMonte Carlo (%d симуляций по %d сделкам всего списка, bootstrap)%s\n",
				colorYellow, mc.Runs, len(allTrades), colorReset)
			fmt.Printf("Слив депозита (финал <= 30%% старта): %.2f%%\n", mc.RuinPct)
			fmt.Printf("Макс. просадка: 5-й перцентиль %.2f%% | 95-й перцентиль (худший случай) %.2f%%\n",
				mc.MCDD5*100, mc.MCDD95*100)
			fmt.Printf("Медианная итоговая доходность: %+.2f%%\n", mc.MedRet)
		} else if *btMC > 0 {
			fmt.Println("\nMonte Carlo пропущен: нет закрытых сделок.")
		}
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
	basketBase := func() backtest.BasketParams {
		cooldownBars := 0
		if *interval > 0 && *cooldown > 0 {
			cooldownBars = int((*cooldown).Minutes() / float64(*interval))
		}
		lossCooldownBars := 0
		if *interval > 0 && *afterLossCooldown > 0 {
			lossCooldownBars = int((*afterLossCooldown).Minutes() / float64(*interval))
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
			Intraday:        *intradayFlag && *interval != 1440,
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
			MaxVol:          *maxVol,
			KnifePct:        *knifePct,
			PeakPct:         *peakPct,
			MinExitProfit:   *minExitProfit,
			EarlyExitLoss:   *earlyExitLoss,
			LossCooldown:    lossCooldownBars,
			MinPositionRub:  *minPositionRub,
			ContradictThr:   *conflictThr,
			MomentumGate:    *momentumGate,
			BreadthMin:      *breadthMin,
		}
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

		fmt.Printf("%s──⏭─ Rolling walk-forward (%d бумаг, интервал %d мин, %d дней, %d окон, train %.0f%%)%s\n",
			colorYellow, len(all), *interval, *daysBack, len(folds), *wfTrain*100, colorReset)
		base := basketBase()
		var reports []backtest.Report
		compound := 1.0
		worst := math.Inf(1)
		positive := 0
		for _, fold := range folds {
			res := backtest.RunBasket(ind, fold.Stocks, base)
			fmt.Printf("\n%s%s%s\n", colorYellow, fold.Name, colorReset)
			printReport(res.Full)
			fmt.Printf("Шагов: %d | сделок: %d\n", res.Dates, len(res.Trades))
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
		fmt.Printf("\n%s─── Итог walk-forward ───%s\n", colorYellow, colorReset)
		fmt.Printf("Положительных окон: %d из %d | среднее окно: %+.2f%% | худшее: %+.2f%% | компаунд-оценка: %+.2f%% | сделок: %d\n",
			positive, len(reports), avg, worst, (compound-1)*100, totalTrades)
		if totalTrades == 0 {
			fmt.Printf("%s⚠️ ВЕРДИКТ: walk-forward не дал сделок — валидация недостаточна, автотрейдер включать нельзя.%s\n",
				colorRed, colorReset)
		} else if worst <= 0 {
			fmt.Printf("%s⚠️ ВЕРДИКТ: есть отрицательное walk-forward окно (%.2f%%). Автотрейдер включать нельзя.%s\n",
				colorRed, worst, colorReset)
		} else {
			fmt.Printf("%s✅ ВЕРДИКТ: все walk-forward окна положительные (худшее %.2f%%). Повторите на свежих данных и других наборах.%s\n",
				colorGreen, worst, colorReset)
		}
		return
	}

	// Корзинный бэктест по правилам реального движка: общий капитал, риск-размер,
	// trailing-стоп, внутридневной выход к закрытию дня, комиссии. Свечи берутся
	// с интервалом --interval и глубиной --history (для сравнения внутридневной
	// и длинной торговли).
	if *backtestBasketFlag {
		bsp := loadBasketStocks(ctx, src, stocks, *interval, *daysBack, lotSizes)
		fmt.Printf("%s──▣─ Корзинный бэктест по правилам движка (%d бумаг, интервал %d мин, %d дней)%s\n",
			colorYellow, len(bsp), *interval, *daysBack, colorReset)
		res := backtest.RunBasket(ind, bsp, basketBase())
		printReport(res.Full)
		fmt.Printf("Просимуллировано шагов: %d | сделок: %d\n", res.Dates, len(res.Trades))
		if len(res.Trades) > 0 && *btMC > 0 {
			mc := backtest.MonteCarlo(res.Trades, 100_000.0, *btMC, 0.3, 42)
			fmt.Printf("Monte Carlo (%d): слив депозита %.2f%% | медианная доходность %+.2f%% | просадка 5–95: %.0f%%..%.0f%%\n",
				mc.Runs, mc.RuinPct, mc.MedRet, mc.MCDD5*100, mc.MCDD95*100)
		}
		return
	}

	// Кросс-секционный long-short по относительной силе — отдельный класс альфы
	// (состояние всего списка, а не одного тикера). Другие данные/условия для
	// проверки, даёт ли cross-sectional momentum устойчивый перевес.
	if *csBacktestFlag {
		bsp := loadBasketStocks(ctx, src, stocks, *interval, *daysBack, lotSizes)
		fmt.Printf("%s──▣─ Кросс-секционный long-short (%d бумаг, интервал %d мин, %d дней)%s\n",
			colorYellow, len(bsp), *interval, *daysBack, colorReset)
		mkCS := func(lb, reb, top, bot int, lw, sw float64) backtest.CSCfg {
			return backtest.CSCfg{
				Lookback: lb, Rebalance: reb, TopK: top, BottomK: bot,
				LongW: lw, ShortW: sw,
				CommissionPct: *commissionPct, SpreadPct: *spreadPct, SlippagePct: *slippagePct,
			}
		}
		if *csGrid {
			type csRow struct {
				label string
				cfg   backtest.CSCfg
			}
			var rows []csRow
			for _, lb := range []int{5, 10, 20, 40} {
				rows = append(rows,
					csRow{fmt.Sprintf("лонг-только LB=%d R=%d", lb, *csRebalance), mkCS(lb, *csRebalance, 3, 0, 0.5, 0)},
					csRow{fmt.Sprintf("лонг-шорт LB=%d R=%d", lb, *csRebalance), mkCS(lb, *csRebalance, 3, 3, 0.5, 0.5)},
				)
			}
			fmt.Printf("%s──▣─ Сетка кросс-секционного long-short (%d бумаг, интервал %d мин) — // B&H за период — //%s\n",
				colorYellow, len(bsp), *interval, colorReset)
			fmt.Printf("%-28s %10s %8s %8s %10s %9s\n", "конфиг", "капитал", "дох-ть", "B&H", "просадка", "Sharp")
			for _, r := range rows {
				rep := backtest.RunCrossSectional(bsp, r.cfg).Full
				fmt.Printf("%-28s %10.0f %8.2f%% %8.2f%% %9.2f%% %9.2f\n",
					r.label, rep.Capital, rep.TotalRetPct, rep.BuyHoldPct, rep.MaxDrawdown*100, rep.Sharpe)
			}
			return
		}
		if *csOOS {
			type oosRow struct {
				label string
				cfg   backtest.CSCfg
			}
			var oRows []oosRow
			for _, lb := range []int{10, 20, 40} {
				oRows = append(oRows,
					oosRow{fmt.Sprintf("лонг-только LB=%d", lb), mkCS(lb, *csRebalance, 3, 0, 0.5, 0)},
					oosRow{fmt.Sprintf("лонг-шорт LB=%d", lb), mkCS(lb, *csRebalance, 3, 3, 0.5, 0.5)},
				)
			}
			fmt.Printf("%s──▣─ OOS-раскол кросс-секции (%d бумаг) — ранняя(0-50%%) vs поздняя(50-100%%) половины%s\n",
				colorYellow, len(bsp), colorReset)
			fmt.Printf("%-26s %12s %12s\n", "конфиг", "ранняя дох-ть", "поздняя дох-ть")
			for _, r := range oRows {
				early := backtest.CrossOnRange(bsp, r.cfg, 0, 0.5).Full
				late := backtest.CrossOnRange(bsp, r.cfg, 0.5, 1.0).Full
				fmt.Printf("%-26s %10.2f%% %12.2f%%  // %-19s: +%.2f%%/B&H %.2f%% | мин+%.2f%%/B&H %.2f%%\n",
					r.label, early.TotalRetPct, late.TotalRetPct, r.label,
					early.TotalRetPct-early.BuyHoldPct, early.BuyHoldPct,
					late.TotalRetPct-late.BuyHoldPct, late.BuyHoldPct)
			}
			return
		}
		res := backtest.RunCrossSectional(bsp, mkCS(*csLookback, *csRebalance, *csTopK, *csBottomK, 0.5, 0.5))
		printReport(res.Full)
		fmt.Printf("Лонг TopK=%d (вес 50%%) | Шорт BottomK=%d (вес 50%%)\n", *csTopK, *csBottomK)
		return
	}

	// Overnight/intraday декомпозиция — микроструктура границ сессий, структурно
	// другой класс альфы, чем тренд/моментум по close. Печатаем по всему окну и по
	// ранней/поздней половинам (OOS): устойчив ли overnight-перевес над intraday.
	if *overnightFlag {
		bsp := loadBasketStocks(ctx, src, stocks, *interval, *daysBack, lotSizes)
		costPct := *commissionPct + *spreadPct + *slippagePct
		priner := func(label string, r *backtest.OVResult) {
			fmt.Printf("%-14s overnight gross %8.2f%% / net %8.2f%% (Sharp %.2f, DD %.0f%%) | intraday gross %8.2f%% / net %8.2f%% | B&H %8.2f%% | дней=%d o>i=%4.1f%%\n",
				label, r.OverRetPct, r.OverNetPct, r.OverSharpe, r.OverDD*100, r.IntrRetPct, r.IntrNetPct,
				r.FullRetPct, r.NDays, r.OverWinRate)
		}
		fmt.Printf("%s──▣─ Overnight vs Intraday (%d бумаг, интервал %d мин, издержки/сделку %.3f%%)%s\n",
			colorYellow, len(bsp), *interval, costPct*100, colorReset)
		priner("весь период", backtest.RunOvernight(bsp, 100_000, costPct))
		early := backtest.RunOvernight(backtest.RangeSlice(bsp, 0, 0.5), 100_000, costPct)
		late := backtest.RunOvernight(backtest.RangeSlice(bsp, 0.5, 1.0), 100_000, costPct)
		fmt.Printf("%sOOS-раскол: ранняя(0-50%%) / поздняя(50-100%%)%s\n", colorYellow, colorReset)
		priner("ранняя(0-50%)", early)
		priner("поздняя(50-100%)", late)
		// Разбивка overnight по дням недели: если ночная прибыль концентрируется на
		// одном дне, недельная селекция (оборот раз в неделю) может пережить издержки.
		fmt.Printf("%sOvernight по дням недели (недельный оборот, издержки %.3f%%/сделку)%s\n",
			colorYellow, costPct*100, colorReset)
		wd := backtest.RunOvernightByWeekday(bsp, 100_000, costPct)
		fmt.Printf("%-9s %10s %12s %6s\n", "день", "gross дох-ть", "net дох-ть", "дней")
		for _, w := range wd {
			fmt.Printf("%-9s %10.2f%% %12.2f%% %6d\n", w.Weekday, w.GrossPct, w.NetPct, w.NDays)
		}
		// Break-even по издержкам: net-доходность overnight при разной стоимости сделки.
		fmt.Printf("%sOvernight: net-доходность при уровне издержек/сделка (весь период)%s\n", colorYellow, colorReset)
		fmt.Printf("%-14s %10s %12s %12s\n", "cost/сделка", "net overnight", "net intraday", "best день net")
		for _, c := range []float64{0.0, 0.0002, 0.00035, 0.0005, 0.00075, 0.001, 0.0015} {
			r := backtest.RunOvernight(bsp, 100_000, c)
			wds := backtest.RunOvernightByWeekday(bsp, 100_000, c)
			bestWeek := -1e18 // лучший по net день недели (недельный оборот)
			for _, w := range wds {
				if w.NetPct > bestWeek {
					bestWeek = w.NetPct
				}
			}
			fmt.Printf("%-14s %+10.2f%% %12.2f%% %12.2f%%\n",
				fmt.Sprintf("%.2f%%", c*100), r.OverNetPct, r.IntrNetPct, bestWeek)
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
			betterTrain := func(a, b backtest.Report) bool {
				if a.Calmar != b.Calmar {
					return a.Calmar > b.Calmar
				}
				return a.TotalRetPct > b.TotalRetPct
			}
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
				bestR := backtest.RunBasket(makeBasketInd(cur.comp), fold.Train, cur.bp).Full
				for round := 1; round <= 4; round++ {
					moved := false
					for _, ax := range axes {
						var bi int = -1
						var be backtest.Report
						for i := range ax.cands {
							c := cloneCfg(cur)
							ax.cands[i].apply(c)
							r := backtest.RunBasket(makeBasketInd(c.comp), fold.Train, c.bp).Full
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
				oosR := backtest.RunBasket(makeBasketInd(cfg.comp), fold.Stocks, cfg.bp).Full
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

			fmt.Printf("\n%s═══════ ROLLING WALK-FORWARD ПОДБОР (%d бумаг, интервал %d мин, %d дней, %d окон)═══════%s\n",
				colorYellow, len(all), *interval, *daysBack, len(runs), colorReset)
			fmt.Printf("Конфиг последнего train-фолда (для текущего рынка): %s\n", cfgLabel(recommended))
			fmt.Printf("Кворум: --agree-min %d --agree-thr %.2f --veto %s\n",
				recommended.comp.MinAgree, recommended.comp.AgreeThr, recommended.comp.Veto)
			fmt.Printf("Фильтры: | --trend-filter %d | --min-stop-pct %.4f | --rvol %g | --inverse-vol %v | --max-positions %d | --rebalance %v --trim-thresh %.1f\n",
				recommended.bp.TrendBars, recommended.bp.MinStopPct, recommended.bp.RVOLMin,
				recommended.bp.InverseVol, recommended.bp.MaxPositions, recommended.bp.Rebalance, recommended.bp.TrimThresh)
			fmt.Printf("\n%s── OOS-окна (каждое со своим train-подбором) ───%s\n", colorYellow, colorReset)
			for _, run := range runs {
				fmt.Printf("  %-24s | train Calmar %6s | OOS доход %+.2f%% | Шарп %.3f | просадка %.2f%% | сделок %d | Calmar %s | %s\n",
					run.fold.Name, calmarStr(run.train.Calmar), run.oos.TotalRetPct, run.oos.Sharpe,
					run.oos.MaxDrawdown*100, run.oos.Trades, calmarStr(run.oos.Calmar), cfgLabel(run.cfg))
			}
			fmt.Printf("  %-24s: доход %+.2f%% (худшее) | среднее %+.2f%% | худший Calmar %s | сделок %d\n",
				"итог", worst, avg, calmarStr(worstCalmar), totalTrades)
			if totalTrades == 0 {
				fmt.Printf("%s⚠️ ВЕРДИКТ: walk-forward OOS не дал сделок — валидация недостаточна, автотрейдер включать нельзя.%s\n",
					colorRed, colorReset)
			} else if worst <= 0 {
				fmt.Printf("%s⚠️ ВЕРДИКТ: есть отрицательное walk-forward OOS (%.2f%%). Автотрейдер включать нельзя.%s\n",
					colorRed, worst, colorReset)
			} else {
				fmt.Printf("%s✅ ВЕРДИКТ: все walk-forward OOS положительные (худшее %.2f%%). Повторите на свежих данных и других наборах.%s\n",
					colorGreen, worst, colorReset)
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
			rr := backtest.RunBasket(makeBasketInd(c.comp), trainB, cappedParams(c)).Full
			return trainEval{report: rr, trades: rr.Trades}
		}
		betterTrain := func(a, b trainEval) bool {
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
			if bestCfg == nil || betterTrain(e, bestTrain) {
				bestCfg, bestTrain = res, e
			}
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
				rr := backtest.RunBasket(makeBasketInd(c.comp), bk, cappedParams(c)).Full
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
		trainReport := backtest.RunBasket(makeBasketInd(bestCfg.comp), trainB, cappedParams(bestCfg)).Full

		fmt.Printf("\n%s═══════ РОБАСТНЫЙ НАБОР ПАРАМЕТРОВ (%d бумаг, интервал %d мин, %d дней)═══════%s\n",
			colorYellow, len(bsp), *interval, *daysBack, colorReset)
		fmt.Printf("Метрика отбора: train Calmar. OOS-окна используются только для финальной проверки.\n")
		fmt.Printf("Конфиг: %s\n", label(bestCfg))
		fmt.Printf("Кворум: --agree-min %d --agree-thr %.2f --veto %s\n", bestCfg.comp.MinAgree, bestCfg.comp.AgreeThr, bestCfg.comp.Veto)
		fmt.Printf("Фильтры: | --trend-filter %d | --min-stop-pct %.4f | --rvol %g | --inverse-vol %v | --max-positions %d | --rebalance %v --trim-thresh %.1f\n",
			bestCfg.bp.TrendBars, bestCfg.bp.MinStopPct, bestCfg.bp.RVOLMin,
			bestCfg.bp.InverseVol, bestCfg.bp.MaxPositions, bestCfg.bp.Rebalance, bestCfg.bp.TrimThresh)
		fmt.Printf("Риски: | --risk-per-trade %.4f | --risk-max-pos-share %.4f | --risk-max-daily-loss %.4f\n",
			bestCfg.bp.Risk.PerTradeRisk, bestCfg.bp.Risk.MaxPosShare, bestCfg.bp.Risk.MaxDailyLoss)

		// Итог: train — результат отбора, OOS — честная проверка.
		fmt.Printf("\n%s── Метрики окон (OOS не использовались в подборе)%s\n", colorYellow, colorReset)
		rr := trainReport
		fmt.Printf("  %-26s: доход %+.2f%% | Шарп %.3f | просадка %.2f%% | сделок %d | Calmar %s\n",
			"train (подбор)", rr.TotalRetPct, rr.Sharpe, rr.MaxDrawdown*100, rr.Trades, calmarStr(rr.Calmar))
		oosNames := []string{"OOS-1 (среднее окно)", "OOS-2 (последнее окно)"}
		for i, name := range oosNames {
			rr = bestOOS.reps[i]
			fmt.Printf("  %-26s: доход %+.2f%% | Шарп %.3f | просадка %.2f%% | сделок %d | Calmar %s\n",
				name, rr.TotalRetPct, rr.Sharpe, rr.MaxDrawdown*100, rr.Trades, calmarStr(rr.Calmar))
		}
		fmt.Printf("  %-26s: доход %+.2f%% (худшее OOS) | среднее OOS %+.2f%% | сделок OOS %d\n",
			"итог", bestOOS.worst, bestOOS.avg, bestOOS.trades)

		// Явный вердикт: отрицательный OOS — это не «настройка», а причина не торговать.
		if bestOOS.trades == 0 {
			fmt.Printf("%s⚠️ ВЕРДИКТ: OOS-окна не дали сделок — валидация недостаточна, включать автоторговлю нельзя.%s\n",
				colorRed, colorReset)
		} else if bestOOS.worst <= 0 {
			fmt.Printf("%s⚠️ ВЕРДИКТ: худшее OOS-окно отрицательное (%.2f%%). Включать автоторговлю нельзя: сначала нужен устойчивый профит на новых данных.%s\n",
				colorRed, bestOOS.worst, colorReset)
		} else {
			fmt.Printf("%s✅ ВЕРДИКТ: худшее OOS-окно положительное (%.2f%%). Перед боем повторите на свежих данных и других наборах.%s\n",
				colorGreen, bestOOS.worst, colorReset)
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
}
