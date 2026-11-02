package main

// Файл engine_ledger.go — позиции и запись сделок: средневзвешенный леджер, фиксация
// признаков входа (включая фильтры) и формирование записи закрытой сделки для самообучения.

import (
	"fmt"
	"log"
	"math"
	"strings"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/model"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

type ledgerPos struct {
	qty        int
	opened     int // сколько штук куплено за время жизни позиции (для размера сделки)
	avg        float64
	entryTime  time.Time
	lastAdd    time.Time // время последней догруппы (наращивания позиции): от него идёт time-stop
	realized   float64   // накопленный реализованный P/L открытой позиции (без комиссий)
	commission float64   // накопленные комиссии всех филлов позиции
	// Индикаторы на момент открытия позиции — заносятся в сделку при закрытии, чтобы
	// модель видела те же признаки, что при формировании рекомендации.
	entryInd    []float64 // значения всех 14 индикаторов-компонентов на входе
	entryStrats []float64 // сила каждой стратегии набора на входе (для модели)
	entryStrat  string    // имя сильнейшей сработавшей стратегии на входе (аналитика)
	entryVol    float64
	entryRegime string
	// Показатели-фильтры на момент входа — идут в сделку и самообучаемую модель
	// (см. trades.Trade): RVOL, имнульс (нож) и трендовые фильтры.
	entryRvol    float64
	entryDrop    float64
	entryVwap    float64 // сессионный VWAP на входе (проактивный модуль, этап 0)
	entryVwapPct float64 // отклонение цены входа от VWAP, %
	entryTrendOK bool
	entryHTFOK   bool
	entryHTFDown bool
	// Контекст защитных отклонений прямо перед входом (gateCounts, окно 10 мин):
	// сколько циклов гейты блокировали вход — модель учится, при каком «горячем»
	// контексте сетап был убыточным (IRKT 01.10: 3 отклонения пика перед входом).
	entryGatePeak, entryGateKnife, entryGateWall int
	// Ветка проактивного контура «план сессии», через которую открыта позиция
	// (ID ветки плана дня), и множитель размера контура на входе: по ветке
	// применяются exit-правила (флет-выход, всплеск объёма против позиции);
	// множитель — в статистику Full/Soft и телеметрию закрытий.
	proactBranch string
	proactMul    float64
	// Контекст рынка на момент входа (атрибуция, этап самонастройки): ликвидность
	// ленты ₽/мин и рыночная широта [0..1]. entryBreadthOK отличает «широты не было»
	// (0 бумаг с данными) от честной широты 0.
	entryTurnover  float64
	entryBreadth   float64
	entryBreadthOK bool
	entryTuneVer   string // версия активного профиля самонастройки НА МОМЕНТ ВХОДА
	// entryCaptured — карточка входа зафиксирована через setEntry (покупка/продажа
	// прошла applyFill). Позиции, принятые от брокера через reconcile, setEntry не
	// проходят, и при закрытии поля до-заполняются последним состоянием цикла.
	entryCaptured bool
	// Атрибуция входов для UI портфеля: кто и по какой стратегии наращивал позицию.
	// Несколько входов (движок/агент/владелец, разные стратегии) — несколько записей;
	// сбрасывается при полном закрытии позиции (resetPos).
	buyers []entryStamp
}

// entryStamp — один вход-наращивание позиции: источник и стратегия.
type entryStamp struct {
	who   string // ИИ-агент | владелец | движок
	strat string // имя стратегии входа (пусто — не определялась: агент, ручной вход)
	qty   int
	at    time.Time
}

// entryOwner — источник заявки по её reason: агент, владелец или торговый движок.
func entryOwner(reason string) string {
	switch {
	case isAgentReason(reason):
		return "ИИ-агент"
	case strings.Contains(reason, "ручн"):
		return "владелец"
	default:
		return "движок"
	}
}

// stampBuyer фиксирует вход-наращивание позиции (кто, стратегия, объём, время).
func (lp *ledgerPos) stampBuyer(who, strat string, qty int, t time.Time) {
	if qty <= 0 {
		return
	}
	lp.buyers = append(lp.buyers, entryStamp{who: who, strat: strat, qty: qty, at: t})
}

// applyFill обновляет средневзвешенную позицию при фактическом исполнении заявки
// (покупка или продажа). Позиция знаковая: qty<0 — шорт. Покупка при шорте покрывает
// его (прибыль при падении цены), продажа без позиции открывает шорт. При полном
// закрытии позиции формирует сделку (реализованный P/L по средней цене входа), а
// также передаёт её самообучаемому анализатору.

// applyFill применяет фактическое исполнение к позиции. entryStrategy/entryStrats —
// стратегия входа и вектор силы стратегий, зафиксированные НА МОМЕНТ РЕШЕНИЯ (заявки):
// передаются в setEntry, чтобы запись сделки сохранила стратегию даже если филл пришёл
// позже и живая котировка тикера к тому моменту уже не имела данных стратегий. Пустые —
// берётся последнее состояние цикла (prevStrat/prevStrats).
func (e *Engine) applyFill(ticker string, isBuy bool, shares int, price, commission float64, reason, entryStrategy string, entryStrats []float64, t time.Time, noShortOpen bool) {
	if price <= 0 || shares <= 0 {
		return
	}
	e.mu.Lock()
	// Sanity-защита от битой цены исполнения (инцидент 15.09: брокер/конвертация
	// вернула fill ≈ 0.01..0.5 при рыночной цене 10–1716 — 12 сделок записались с
	// P/L ≈ −100%). Если цена исполнения аномально далека от последней известной
	// котировки тикера (prevPrice, из свечей), берём котировку вместо случайного
	// fill: иначе битый fill портит среднюю входа, защитные стопы, учёт P/L и
	// самообучение модели. Порог 0.5×..2× — внутридневное исполнение всегда близко
	// к текущей рыночной цене; отклонение в разы означает ошибку данных.
	if ref := e.prevPrice[ticker]; ref > 0 && (price < ref*0.5*0.98 || price > ref*2.0*1.02) {
		log.Printf("[engine] SANITY %s: цена исполнения %.6f нереалистична (котировка %.6f) — беру котировку", ticker, price, ref)
		price = ref
	}
	lp := e.ledger[ticker]
	if lp == nil {
		lp = &ledgerPos{}
		e.ledger[ticker] = lp
	}
	// Снапшот ветки проактивного контура ДО возможного resetPos: закрытие
	// позиции отчитывается в контролёр (реестр веток) по ветке, которой открыта.
	prevBranch, prevMul := lp.proactBranch, lp.proactMul
	var closed *trades.Trade
	if isBuy {
		switch {
		case lp.qty < 0:
			// Покупка при шорте = ПОКРЫТИЕ. Прибыль — при падении цены: (entry - exit).
			cover := shares
			if cover > -lp.qty {
				cover = -lp.qty
			}
			lp.realized += (lp.avg - price) * float64(cover)
			lp.commission += commission * float64(cover) / float64(shares)
			remain := shares - cover
			newQ := lp.qty + cover
			switch {
			case newQ == 0 && remain > 0:
				// Полностью покрыли шорт и докупили сверх → закрываем шорт-сделку и
				// открываем новую длинную позицию на излишек.
				closed = makeClosedTrade(e, ticker, lp, price, true, reason, t, e.ShortLeverageLocked())
				entryCommission := commission * float64(remain) / float64(shares)
				lp.resetPos()
				delete(e.stops, ticker)
				delete(e.shortStops, ticker)
				delete(e.entryStops, ticker)
				delete(e.scaled, ticker)  // старый шорт закрыт — каскадный тейк начинается заново
				delete(e.winPeak, ticker) // и контроль прибыли не наследуется лонгом
				delete(e.protectScaled, ticker)
				e.proactScaledDrop(ticker)
				e.s2PeakDrop(ticker)
				e.proactBranchDrop(ticker, lp)
				delete(e.reentry, ticker) // разворот в лонг — прежняя метка не действует
				lp.setEntry(e, ticker, entryStrategy, entryStrats, t)
				lp.avg, lp.qty, lp.opened = price, remain, remain
				lp.commission = entryCommission
				e.recordEntrySignal("long", ticker, price, t)
				lp.stampBuyer(entryOwner(reason), entryStrategy, remain, t)
			case newQ == 0:
				closed = makeClosedTrade(e, ticker, lp, price, true, reason, t, e.ShortLeverageLocked())
				lp.resetPos()
				delete(e.stops, ticker)
				delete(e.shortStops, ticker)
				delete(e.entryStops, ticker)
				delete(e.scaled, ticker)  // позиция закрыта — каскадный тейк начинается заново
				delete(e.winPeak, ticker) // и контроль прибыли сбрасывается
				delete(e.protectScaled, ticker)
				e.proactScaledDrop(ticker)
				e.s2PeakDrop(ticker)
				e.proactBranchDrop(ticker, lp)
			default:
				lp.qty = newQ // частичное покрытие: средняя открытия шорта не меняется
			}
		case lp.qty == 0:
			// Открываем длинную позицию: фиксируем индикаторы входа для самообучаемой модели.
			delete(e.reentry, ticker) // метка повторного входа исполнена — сбрасываем
			lp.setEntry(e, ticker, entryStrategy, entryStrats, t)
			lp.avg, lp.qty, lp.opened = price, shares, shares
			lp.commission += commission
			e.recordEntrySignal("long", ticker, price, t)
			lp.stampBuyer(entryOwner(reason), entryStrategy, shares, t)
			// Ветка проактивного контура от заявки входа (см. proactBranchPending).
			e.proactStampPending(ticker, lp)
		default:
			// Усреднение длинной позиции вверх.
			delete(e.reentry, ticker) // докупка исполнена — метка повторного входа погашена
			newQty := lp.qty + shares
			lp.avg = (lp.avg*float64(lp.qty) + price*float64(shares)) / float64(newQty)
			lp.qty = newQty
			lp.opened += shares
			lp.commission += commission
			// Догруппа обновляет время старта time-stop (позиция должна прожить свой
			// срок от последнего усреднения, а не умереть через минуты после него).
			lp.lastAdd = t
			lp.stampBuyer(entryOwner(reason), entryStrategy, shares, t)
		}
	} else {
		// Продажа.
		if lp.qty <= 0 {
			if noShortOpen {
				// Защитная/выходная продажа при отсутствии длинной позиции: заявка
				// исполнилась уже после закрытия позиции (напр. NMTP-шорт в 19:11 — висящая
				// старая защита сработала по закрытому лонгу). Шорт открывает только явный
				// рыночный вход (noShortOpen=false), поэтому филл просто игнорируем —
				// случайный шорт не создаём.
				log.Printf("[engine] %s: продажа %d шт без длинной позиции — шорт не открывается (филл игнорирован)", ticker, shares)
				e.jn.Add(broker.Entry{Ticker: ticker, IsBuy: false, Shares: shares,
					Price: price, Status: statusCanceled, Message: reason + " — без позиции, шорт не открыт"})
			} else {
				wasShort := lp.qty < 0     // наращивание существующего шорта (не разворот лонга)
				openedShort := lp.qty == 0 // из отсутствия позиции — это новый шорт-вход
				// Продажа при отсутствии/шорте = ОТКРЫТИЕ или НАРАЩИВАНИЕ шорта.
				// Если была длинная позиция, а продали сверх — остаток становится шортом.
				if lp.qty > 0 {
					lp.realized += (price - lp.avg) * float64(lp.qty)
					lp.qty = 0
				}
				newQ := lp.qty - shares
				if -newQ > 0 {
					cur := -lp.qty
					lp.avg = (lp.avg*float64(cur) + price*float64(shares)) / float64(-newQ)
				}
				lp.qty = newQ
				if wasShort {
					// Догруппа шорта обновляет старт time-stop (симметрично лонгу).
					lp.lastAdd = t
				}
				lp.opened += shares
				lp.commission += commission
				// Открыли шорт после полного/частичного разворота: старая стоп-дистанция
				// лонга не должна использоваться для шорта.
				if openedShort {
					delete(e.stops, ticker)
					delete(e.entryStops, ticker)
				}
				if openedShort || wasShort {
					lp.stampBuyer(entryOwner(reason), entryStrategy, shares, t)
				}
				if openedShort {
					e.recordEntrySignal("short", ticker, price, t)
				}
				if lp.entryTime.IsZero() {
					lp.setEntry(e, ticker, entryStrategy, entryStrats, t)
				}
			}
		} else {
			// Продажа может закрыть лонг и открыть шорт одним филлом (ручной
			// разворот). Сначала фиксируем закрытие длинной части, затем открываем
			// новую короткую позицию только на излишек. Комиссию делим пропорционально
			// фактическим частям, чтобы не искажать P/L обеих сделок.
			requested := shares
			closeQty := shares
			if closeQty > lp.qty {
				closeQty = lp.qty
			}
			closeComm := commission * float64(closeQty) / float64(requested)
			lp.realized += (price - lp.avg) * float64(closeQty)
			lp.commission += closeComm
			lp.qty -= closeQty
			if lp.qty <= 0 {
				closed = makeClosedTrade(e, ticker, lp, price, false, reason, t, e.ShortLeverageLocked())
				shortComm := commission - closeComm
				remain := requested - closeQty
				// Для защитной/выходной продажи излишек НЕ разворачиваем в шорт (шорт —
				// только явный вход): фиксируем закрытие лонга целиком.
				if remain > 0 && !noShortOpen {
					lp.resetPos()
					lp.qty, lp.opened, lp.avg, lp.commission = -remain, remain, price, shortComm
					lp.setEntry(e, ticker, entryStrategy, entryStrats, t)
					e.recordEntrySignal("short", ticker, price, t)
					lp.stampBuyer(entryOwner(reason), entryStrategy, remain, t)
				} else {
					lp.resetPos()
					if remain > 0 {
						log.Printf("[engine] %s: излишек продажи %d шт сверх позиции — шорт не открывается", ticker, remain)
					}
				}
				delete(e.stops, ticker) // позиция закрыта — её скользящий стоп больше не нужен
				delete(e.shortStops, ticker)
				delete(e.entryStops, ticker)
				delete(e.scaled, ticker)
				delete(e.winPeak, ticker)
				delete(e.protectScaled, ticker)
				e.proactScaledDrop(ticker)
				e.s2PeakDrop(ticker) // scale-out защиты — для новой жизни позиции
				e.proactBranchDrop(ticker, lp)
				// Прибыльный выход (контроль прибыли/тейк) — точка повторного входа:
				// если цена вернётся выше, повторный вход не блокируется «боковиком»
				// и кулдауном тикера (UWGN 13.10: grind-выход в ноль, затем +3.6%).
				e.markReentry(ticker, price, t, reason, closed.PnL)
			}
		}
	}
	e.mu.Unlock()

	if closed != nil {
		// Дневная статистика для сайдбара консоли (TUI): реализованный P/L и счётчик
		// сделок за торговый день (МСК), сброс на смене даты.
		e.setConsoleStats(func(s *ConStats) {
			day := t.In(risk.MSK).Format("2006-01-02")
			if s.Day != day {
				s.Day = day
				s.DayPnL, s.DayTrades, s.DayWins = 0, 0, 0
			}
			s.DayPnL += closed.PnL
			s.DayTrades++
			if closed.PnL >= 0 {
				s.DayWins++
			}
		})
		// Проактивный контур «план сессии» (живая интеграция 14.10.2026): результат
		// закрытия — в дневной риск-бюджет контролёра (все сделки) и в статистику/
		// реестр ветки (позиции, открытые через ветку плана, mul ≥ 0).
		if pl := e.cfg.Proactive; pl != nil {
			pl.AddDayPnL(closed.PnL)
			e.mu.Lock()
			day := t.In(risk.MSK).Format("2006-01-02")
			if e.proactDay != day {
				e.proactDay, e.proactDayPnL = day, 0
			}
			e.proactDayPnL += closed.PnL
			e.mu.Unlock()
			if prevMul > 0 {
				// Мягкий вход (ветки нет) — только статистика Full/Soft; веточный —
				// ещё и строка реестра (OnClose пишет в branches.jsonl сам).
				pl.OnClose(closed.Ticker, t.In(risk.MSK).Format("2006-01-02"), closed.PnL,
					pl.BranchByID(closed.Ticker, prevBranch), prevMul)
			}
		}
		// Запоминаем время убыточного закрытия (обычно стоп-лосс): повторный вход в
		// этот тикер блокируется на AfterLossCooldown (защита от «покупки ножа»).
		if closed.PnL < 0 {
			e.mu.Lock()
			e.lastLoss[closed.Ticker] = t
			// Уровень входа убыточной позиции — для запрета повторного входа в «падающий нож»,
			// пока цена не вернулась к этому уровню (LossRecoverPct).
			if e.cfg.AfterLossCooldown > 0 && closed.EntryPrice > 0 {
				e.lastLossPrice[closed.Ticker] = closed.EntryPrice
			}
			// Дневной circuit breaker (MaxDailyLosers, кейс 28.09: −75k ₽ за день
			// на ~50 входах в падающее дно): при пороге убыточных закрытий новые
			// входы останавливаются до конца дня. CRITICAL — при достижении порога.
			if e.cfg.MaxDailyLosers > 0 {
				day := t.In(risk.MSK).Format("2006-01-02")
				if e.dayLosersDay != day {
					e.dayLosersDay = day
					e.dayLosers = 0
				}
				e.dayLosers++
				if e.dayLosers == e.cfg.MaxDailyLosers {
					log.Printf("[engine] CRITICAL circuit breaker: %d убыточных выходов за день (порог %d) — новые входы остановлены до конца дня", e.dayLosers, e.cfg.MaxDailyLosers)
				}
			}
			e.mu.Unlock()
		}
		if e.trades != nil {
			if err := e.trades.Add(*closed); err != nil {
				log.Printf("[engine] сохранение сделки %s: %v", closed.Ticker, err)
			}
		}
		// Самоокупаемость (этап 6): каждая закрытая сделка идёт в роллинг-метрики
		// (окно 20 торговых дней: P/L, PF, Sharpe, DD, R) — при потере
		// самоокупаемости контур сам спускается в observe и откатывает пакет.
		if e.tuneP != nil {
			e.tuneP.Report(t, closed.PnL, closed.RMultiple)
		}
		// Контур самонастройки (этап 4): исход сделки учитывается бандитом ячеек
		// контекста (--auto-tune observe|apply). Только сделки с ЖИВЫМ снимком
		// контекста входа (setEntry): восстановленные постфактум (raw-replay) и
		// принятые от брокера ("") в обучение не идут — не выдумывать данные.
		if e.tuneP != nil && closed.ContextSource == "snapshot" {
			if et, perr := time.Parse(time.RFC3339, closed.EntryTime); perr == nil {
				ctx := tune.EntryCtx{
					Hour:     et.In(risk.MSK).Hour(),
					Regime:   closed.Regime,
					Turnover: closed.EntryTurnover,
					Vol:      closed.Vol,
					Score:    closed.Score,
					RVOL:     closed.EntryRvol,
				}
				out := tune.Outcome{TradeID: closed.ID, PnL: closed.PnL, Win: closed.Win,
					Notional: closed.EntryPrice * float64(closed.Qty)}
				e.tuneP.Observe(ctx, out, t)
			}
		}
		if e.model != nil {
			e.model.Learn(*closed, e.modelFeatures(*closed))
		}
		// Адаптивная обратная связь (рефлексия): учесть исход в серии убытков и
		// статистике по тикеру, чтобы гасить серии потерь и блокировать убыточные бумаги.
		if e.ad != nil {
			e.ad.account(*closed)
			if debugEnabled {
				as := e.ad.status()
				state := "серия убытков не активна"
				if as.LossStreak >= as.LossStreakMax {
					state = fmt.Sprintf("серия убытков %d (порог %d) — размер входа ×%.0f%%", as.LossStreak, as.LossStreakMax, as.Scale*100)
				}
				if e.ad.blocked(closed.Ticker) {
					state += fmt.Sprintf("; %s заблокирован как убыточный", closed.Ticker)
				}
				debugf("[адаптация] учтена сделка %s: P/L %.2f → %s", closed.Ticker, closed.PnL, state)
			}
		}
		if e.onClosed != nil {
			e.onClosed(*closed)
		}
		dir := "продажа"
		if closed.IsShort {
			dir = "покрытие"
		}
		log.Printf("[engine] закрыта сделка %s: %s %d шт, P/L %.2f (%.2f%%)",
			closed.Ticker, dir, closed.Qty, closed.PnL, closed.PnLPct)
	}
}

// ledgerPos.setEntry фиксирует признаки рынка на момент открытия позиции — для
// самообучаемой модели (индикаторы, волатильность, режим).

func (lp *ledgerPos) setEntry(e *Engine, ticker, strategy string, strats []float64, t time.Time) {
	lp.entryTime = t
	lp.entryInd = append([]float64(nil), e.prevInd[ticker]...)
	// Стратегия и вектор силы, зафиксированные на момент решения заявки, приоритетны:
	// живой prevStrat/prevStrats к моменту позднего филла может уже не содержать данных
	// (котировка тикера на миг без данных перезаписывает их пустыми).
	if len(strats) == 0 {
		strats = e.prevStrats[ticker]
	}
	lp.entryStrats = append([]float64(nil), strats...)
	if strategy == "" {
		strategy = e.prevStrat[ticker]
	}
	lp.entryStrat = strategy
	lp.entryVol = e.prevVol[ticker]
	lp.entryRegime = e.prevRegime[ticker]
	lp.entryRvol = e.prevRvol[ticker]
	lp.entryDrop = e.prevDrop[ticker]
	lp.entryVwap = e.prevVwap[ticker]
	lp.entryVwap = e.prevVwap[ticker]
	if e.prevPrice[ticker] > 0 && lp.entryVwap > 0 {
		lp.entryVwapPct = (e.prevPrice[ticker]/lp.entryVwap - 1) * 100
	}
	lp.entryTrendOK = e.prevTrendOK[ticker]
	lp.entryHTFOK = e.prevHTFOK[ticker]
	lp.entryHTFDown = e.prevHTFDown[ticker]
	// Контекст защитных отклонений на момент входа (снимок счётчиков окна).
	// Окно проверяется так же, как в вето gateHot: протухшие счётчики (последнее
	// отклонение старше окна) пишутся нулями — иначе сделка выглядела бы
	// «горячей» задним числом (SIBN 02.10: entryGatePeak=3 при холодном
	// контексте), и модель училась на ложном признаке.
	e.gateMu.RLock()
	if gc := e.gateCtx[ticker]; gc != nil && !gc.last.IsZero() && t.Sub(gc.last) <= e.gateWindow() {
		lp.entryGatePeak, lp.entryGateKnife, lp.entryGateWall = gc.peak, gc.knife, gc.wall
	}
	e.gateMu.RUnlock()
	// Контекст рынка на входе: ликвидность ленты тикера и широта рынка последнего
	// цикла (снимок для атрибуции сделок, этап самонастройки).
	lp.entryTurnover = e.prevTurnover[ticker]
	if e.prevBreadthOK {
		lp.entryBreadth, lp.entryBreadthOK = e.prevBreadth, true
	}
	// Версия профиля самонастройки на момент входа (ретроспектива: «сделка была
	// на старых параметрах, они уже исправлены»); observe-режим помечает "observe".
	if e.tuneP != nil {
		lp.entryTuneVer = e.tuneP.Version()
		// Метка активного ослабления простоя (IdleRelax): сделка снята на
		// ослабленных порогах — атрибуция без выкапывания param_journal.
		if rl, ok := e.tuneP.(interface{ RelaxCount() int }); ok {
			if n := rl.RelaxCount(); n > 0 {
				lp.entryTuneVer += fmt.Sprintf("+осл%d", n)
			}
		}
	}
	lp.entryCaptured = true
}

// backfillEntry до-заполняет признаки входа, если позиция открыта БЕЗ их фиксации
// (например, принята от брокера через reconcile, где setEntry не вызывается). Тогда
// при закрытии сделка не потеряла бы regime/score/vol/ind и показатели-фильтры,
// и нейросеть/UI получили бы пустой набор. Подставляется последнее состояние цикла —
// то же, что setEntry взял бы в момент открытия (сделка в этом случае всё равно закрытие
// позиции, открытой вне этого процесса). Позиции, карточка которых зафиксирована
// (entryCaptured), не трогаются — их признаки входа отражают момент ВХОДА, а не закрытия.
func (lp *ledgerPos) backfillEntry(e *Engine, ticker string) {
	if lp.entryCaptured {
		return
	}
	lp.entryStrat = e.prevStrat[ticker]
	lp.entryStrats = append([]float64(nil), e.prevStrats[ticker]...)
	lp.entryInd = append([]float64(nil), e.prevInd[ticker]...)
	lp.entryVol = e.prevVol[ticker]
	lp.entryRegime = e.prevRegime[ticker]
	lp.entryRvol = e.prevRvol[ticker]
	lp.entryDrop = e.prevDrop[ticker]
	lp.entryVwap = e.prevVwap[ticker]
	lp.entryVwap = e.prevVwap[ticker]
	if e.prevPrice[ticker] > 0 && lp.entryVwap > 0 {
		lp.entryVwapPct = (e.prevPrice[ticker]/lp.entryVwap - 1) * 100
	}
	lp.entryTrendOK = e.prevTrendOK[ticker]
	lp.entryHTFOK = e.prevHTFOK[ticker]
	lp.entryHTFDown = e.prevHTFDown[ticker]
}

// makeClosedTrade собирает запись закрытой сделки по состоянию леджера lp (вызывается
// под e.mu). isShort — сделка была открыта как шорт. Прибыль шорта — при падении цены.

func makeClosedTrade(e *Engine, ticker string, lp *ledgerPos, exitPrice float64, isShort bool, reason string, t time.Time, leverage float64) *trades.Trade {
	// Позиция могла быть открыта вне капсулы признаков (принята от брокера через
	// reconcile) — до-заполняем пустые признаки входа состоянием последнего цикла,
	// чтобы запись сделки и обучение модели всегда шли с полным набором данных.
	lp.backfillEntry(e, ticker)
	// Чистый P/L учитывает комиссии всех филлов позиции: вход, выход и частичные
	// закрытия. Доходность считается от номинала открытия, поэтому обучение модели
	// не завышает результат при комиссиях.
	pnl := lp.realized - lp.commission
	notional := lp.avg * float64(lp.opened)
	pnlPct := 0.0
	// Для шортов доходность считаем на задействованную маржу, а не на номинал:
	// при плече процентный результат на капитал отличается от доходности номинала.
	denominator := notional
	if isShort && leverage >= 1 {
		denominator /= leverage
	}
	if notional > 0 {
		pnlPct = pnl / denominator * 100
	}
	// Финальная страховка (п.3) от фантомного P/L: внутридневная сделка ликвидной
	// бумаги рабочего списка не может реализовать скачок |P/L| в десятки процентов за
	// сессию. Такой |pnlPct| — признак битой цены филла, проскочившей мимо коридорных
	// sanity-проверок (реальный случай: филл в ПОЛОВИНУ лимита — PHOR 5043→2521.5,
	// LKOH 23.09 5429→2715.75). Не даём фантомному убытку уйти в историю сделок и
	// обучить модель: возвращаем цену выхода к последней известной котировке и
	// пересчитываем P/L. Порог 30% недостижим для ликвидных бумаг за один день, поэтому
	// легитимные сделки не затрагиваются.
	const pnlMaxAbsPct = 30.0
	if math.Abs(pnlPct) > pnlMaxAbsPct {
		if ref := e.prevPrice[ticker]; ref > 0 {
			log.Printf("[engine] CRITICAL %s: реализован P/L %.1f%% — невозможен за день (выход %.4f vs котировка %.4f), возвращаю цену к котировке",
				ticker, pnlPct, exitPrice, ref)
			exitPrice = ref
			pnl = (ref - lp.avg) * float64(lp.opened)
			if isShort {
				pnl = (lp.avg - ref) * float64(lp.opened)
			}
			pnl -= lp.commission
			pnlPct = 0.0
			if denominator > 0 {
				pnlPct = pnl / denominator * 100
			}
		} else {
			// Котировки нет — фантомную величину не скрываем, но и не даём ей учить
			// модель: явно помечаем через Reason для разбора.
			log.Printf("[engine] CRITICAL %s: реализован P/L %.1f%% — невозможен за день, котировки для коррекции нет", ticker, pnlPct)
		}
	}
	// Реальное время входа: у позиции, принятой от брокера через reconcile (а не открытой
	// движком), entryTime неизвестен (см. reconcile — мы не фабрикуем общий штамп). Чтобы
	// запись сделки и признаки модели не уезжали в нулевую дату «0001-01-01» и не получали
	// фиктивное «открытие разом», фолбэчимся на момент закрытия t (для внутридневной сделки
	// день недели входа эквивалентен дню выхода).
	entryT := lp.entryTime
	if entryT.IsZero() {
		// Позиция принята от брокера через reconcile — реальное время входа неизвестно.
		// Раньше фолбэчились на момент закрытия t: в UI это выглядело «вход == выход,
		// напр. 22:42», путая с открытием позиции под самый жёсткий рез (инцидент SBER
		// 24.09). НЕ фабрикуем точный мгновенный штамп — ставим начало того же торгового
		// дня (10:00 МСК): честно «открыта когда-то в этот день», день недели входа для
		// самообучения модели сохраняется (тот же день).
		entryT = time.Date(t.Year(), t.Month(), t.Day(), 10, 0, 0, 0, t.Location())
		// Инвариант «вход не позже выхода»: позиция могла быть открыта в ПРЕДЫДУЩЕЙ
		// сессии (перенос через вечерний рез/выходные), и утренний фолбэк 10:00 того же
		// дня ложился ПОСЛЕ закрытия (AVAN 12.10: выход 09:53, вход «10:00» — запись
		// сделки с выходом раньше входа ломает аналитику удержания). Честный минимум —
		// вечерняя сессия предыдущего дня (19:00 МСК): «открыта когда-то до этого»,
		// но заведомо не позже выхода.
		if entryT.After(t) {
			prev := t.AddDate(0, 0, -1)
			entryT = time.Date(prev.Year(), prev.Month(), prev.Day(), 19, 0, 0, 0, prev.Location())
		}
	}
	// R-multiple (Van Tharp): измеряем исход в единицах начального риска, а не в
	// процентах. R (в рублях) = дистанция стопа входа (доля цены) × цена входа × объём.
	// e.entryStops[ticker] хранит зафиксированную при открытии позиции дистанцию стопа
	// (устанавливается в trailStops при появлении позиции и удаляется при закрытии).
	// Если дистанции нет (позиция принята от брокера через reconcile) — R не определён.
	rMult := rMultiple(pnl, e.entryStops[ticker], lp.avg, lp.opened)
	return &trades.Trade{
		ID:         fmt.Sprintf("%s-%d", ticker, time.Now().UnixNano()),
		Ticker:     ticker,
		Qty:        lp.opened,
		EntryPrice: lp.avg,
		ExitPrice:  exitPrice,
		EntryTime:  entryT.Format(time.RFC3339),
		ExitTime:   t.Format(time.RFC3339),
		PnL:        pnl,
		PnLPct:     pnlPct,
		Commission: lp.commission,
		RMultiple:  rMult,
		Reason:     reason,
		Regime:     lp.entryRegime,
		Score:      meanOf(lp.entryInd), // композит = среднее индикаторов входа
		Vol:        lp.entryVol,
		Ind:        lp.entryInd,
		EntryRvol:  lp.entryRvol, EntryDrop: lp.entryDrop,
		EntryVwap: lp.entryVwap, EntryVwapPct: lp.entryVwapPct,
		EntryTrendOK: lp.entryTrendOK, EntryHTFOK: lp.entryHTFOK, EntryHTFDown: lp.entryHTFDown,
		EntryGatePeak: lp.entryGatePeak, EntryGateKnife: lp.entryGateKnife, EntryGateWall: lp.entryGateWall,
		EntryStrats: lp.entryStrats,
		// Контекст рынка на входе (атрибуция). Источник — честный: "snapshot" только
		// для позиций, открытых движком (карточка зафиксирована setEntry в момент
		// входа). Позициям от брокера (reconcile) turnover/breadth НЕ до-заполняются
		// последним состоянием цикла — это состояние закрытия, а не входа; такие
		// сделки остаются без контекста (ContextSource "") и в обучение самонастройки
		// не идут (ограничение «не выдумывать данные»).
		EntryTurnover:  lp.entryTurnover,
		EntryBreadth:   lp.entryBreadth,
		ContextSource:  snapshotSource(lp.entryCaptured),
		ProfileVersion: lp.entryTuneVer,
		Strategy:       lp.entryStrat,
		Win:            pnl >= 0,
		IsShort:        isShort,
		// Выход искажён ошибками брокера, если по тикеру к моменту закрытия брокер уже
		// отклонял защитные/выходные продажи (protectStreak>0 — backoff не сброшен после
		// успеха) или выход шёл рыночной эскалацией после серии отказов. Такие исходы не
		// отражают качество входа и не должны утяжелять «негативный опыт» по тикеру.
		ExitDistorted: e.protectStreakLocked(ticker) > 0 ||
			strings.Contains(reason, "застревание выхода") ||
			strings.Contains(reason, "рыночная продажа после"),
	}
}

// snapshotSource — происхождение снимка контекста сделки: карточка зафиксирована
// setEntry в момент входа → "snapshot"; иначе пусто (без контекста).

func snapshotSource(captured bool) string {
	if captured {
		return "snapshot"
	}
	return ""
}

// rMultiple считает результат сделки в единицах начального риска R (Van Tharp):
// RMultiple = pnl / (entryPct × entryPrice × qty), где entryPct — дистанция стопа
// входа (доля цены), зафиксированная при открытии позиции. R=+1 — исход равен
// ровно начальному риску (стоп), R=-0.5 — выиграно/потеряно вдвое меньше R.
// Возвращает 0, если начальный риск не определён (нет цены/объёма/дистанции стопа).
func rMultiple(pnl, entryPct, entryPrice float64, qty int) float64 {
	if entryPct <= 0 || entryPrice <= 0 || qty <= 0 {
		return 0
	}
	riskR := entryPct * entryPrice * float64(qty)
	if riskR <= 0 {
		return 0
	}
	return pnl / riskR
}

// ledgerPos.resetPos обнуляет состояние позиции после полного закрытия.

func (lp *ledgerPos) resetPos() {
	lp.qty, lp.opened, lp.avg, lp.realized, lp.commission, lp.entryTime, lp.lastAdd = 0, 0, 0, 0, 0, time.Time{}, time.Time{}
	lp.entryInd, lp.entryVol, lp.entryRegime = nil, 0, ""
	lp.entryStrats, lp.entryStrat = nil, ""
	lp.entryRvol, lp.entryDrop, lp.entryTrendOK, lp.entryHTFOK, lp.entryHTFDown = 0, 0, false, false, false
	lp.entryGatePeak, lp.entryGateKnife, lp.entryGateWall = 0, 0, 0
	lp.entryTurnover, lp.entryBreadth, lp.entryBreadthOK = 0, 0, false
	lp.entryTuneVer = ""
	lp.entryCaptured = false
	lp.buyers = nil
}

// EntryBuyer — атрибуция входа в позицию для UI портфеля: кто и по какой стратегии.
type EntryBuyer struct {
	Who   string `json:"who"`             // ИИ-агент | владелец | движок
	Strat string `json:"strat,omitempty"` // имя стратегии входа (пусто — агент/ручной вход)
	Qty   int    `json:"qty,omitempty"`   // суммарный объём входов этого источника
	At    string `json:"at,omitempty"`    // RFC3339, время последнего входа
}

// EntryBuyersAll — снимок атрибуции входов по всем открытым позициям (для /api/portfolio).
// Повторные входы одного источника сливаются: объём суммируется, время — последнее.
// Порядок — хронологический (по первому входу источника).
func (e *Engine) EntryBuyersAll() map[string][]EntryBuyer {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string][]EntryBuyer, len(e.ledger))
	for t, lp := range e.ledger {
		if lp == nil || len(lp.buyers) == 0 {
			continue
		}
		type key struct{ who, strat string }
		var order []key
		merged := map[key]*entryStamp{}
		for i := range lp.buyers {
			b := lp.buyers[i]
			k := key{b.who, b.strat}
			if m, ok := merged[k]; ok {
				m.qty += b.qty
				if b.at.After(m.at) {
					m.at = b.at
				}
				continue
			}
			cp := b
			merged[k] = &cp
			order = append(order, k)
		}
		list := make([]EntryBuyer, 0, len(order))
		for _, k := range order {
			m := merged[k]
			eb := EntryBuyer{Who: m.who, Strat: m.strat, Qty: m.qty}
			if !m.at.IsZero() {
				eb.At = m.at.Format(time.RFC3339)
			}
			list = append(list, eb)
		}
		if len(list) > 0 {
			out[t] = list
		}
	}
	return out
}

// OpenPosition — открытая позиция движка с данными входа (для отрисовки на графике дня:
// «покупка есть, а продажа ещё не совершена»).
type OpenPosition struct {
	Ticker    string
	Qty       int // знак: >0 лонг, <0 шорт
	AvgPrice  float64
	EntryTime time.Time // нулевая — вход неизвестен (позиция принята от брокера)
}

// OpenPositions возвращает открытые позиции движка (из ledger) с ценой и временем входа.
func (e *Engine) OpenPositions() []OpenPosition {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []OpenPosition
	for ticker, lp := range e.ledger {
		if lp == nil || lp.qty == 0 {
			continue
		}
		out = append(out, OpenPosition{Ticker: ticker, Qty: lp.qty, AvgPrice: lp.avg, EntryTime: lp.entryTime})
	}
	return out
}

// modelFeatures — признаковая карточка сделки для самообучаемого анализатора.
// Признаки берутся из индикаторов, зафиксированных на момент ВХОДА в позицию:
// значения ВСЕХ 14 индикаторов (Ind), режим, волатильность и день входа (Weekday),
// чтобы обучение совпало с моментом рекомендации. Vol масштабируется в vec().

func (e *Engine) modelFeatures(tr trades.Trade) model.Features {
	f := model.Features{Ticker: tr.Ticker, Regime: tr.Regime, Ind: tr.Ind, Vol: tr.Vol, IsShort: tr.IsShort,
		Rvol: tr.EntryRvol, DropPct: tr.EntryDrop,
		TrendOK: tr.EntryTrendOK, HTFOK: tr.EntryHTFOK, HTFDown: tr.EntryHTFDown,
		GatePeak: float64(tr.EntryGatePeak), GateKnife: float64(tr.EntryGateKnife), GateWall: float64(tr.EntryGateWall),
		Strats: tr.EntryStrats}
	if entry, err := time.Parse(time.RFC3339, tr.EntryTime); err == nil {
		f.Weekday = entry.Weekday()
	}
	return f
}

// meanOf возвращает среднее арифметическое вектора (0 для пустого).

func meanOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// regimeFor возвращает режим рынка тикера последнего цикла (без блокировок — вызов
// под e.mu).

func (e *Engine) regimeFor(ticker string) string { return e.prevRegime[ticker] }

// reconcile сверяет средневзвешенные позиции движка с фактическими позициями
// брокера: для открытых позиций принимает брокерские qty/avg как источник истины,
// отсутствующие у брокера позиции убирает из леджера. Защищает от дрейфа (частичные
// исполнения, ручные сделки в UI), не пересчитывая P/L уже закрытых сделок.

func (e *Engine) reconcile(ps []broker.Position) {
	e.mu.Lock()
	defer e.mu.Unlock()
	brokerQty := map[string]int{}
	for _, p := range ps {
		brokerQty[p.Ticker] = p.Qty
		if lp := e.ledger[p.Ticker]; lp != nil {
			// Брокер — источник истины по средней цене даже при том же объеме:
			// корпоративные действия и ручные операции могут менять avg.
			if p.AvgPrice > 0 && lp.avg != p.AvgPrice {
				lp.avg = p.AvgPrice
			}
		}
		if lp := e.ledger[p.Ticker]; lp != nil && lp.qty != p.Qty {
			if p.Qty == 0 {
				delete(e.ledger, p.Ticker)
				delete(e.scaled, p.Ticker) // позиция закрыта/продана — сброс каскадного тейка
				delete(e.winPeak, p.Ticker)
				continue
			}
			// Если знак позиции изменился, это разворот: старые realized/commission
			// и признаки входа другой стороны не должны попасть в новую сделку.
			if (lp.qty > 0 && p.Qty < 0) || (lp.qty < 0 && p.Qty > 0) {
				lp.resetPos() // resetPos обнуляет entryTime — реальное время входа новой ноги неизвестно
				delete(e.stops, p.Ticker)
				delete(e.shortStops, p.Ticker)
				delete(e.entryStops, p.Ticker)
				delete(e.scaled, p.Ticker)
				delete(e.winPeak, p.Ticker)
				// Намеренно НЕ ставим здесь time.Now(): это фабриковало бы общий «момент
				// открытия» для развернувшихся позиций, сбивая отчёт и день недели входа
				// модели. Пустой entryTime подхватит фолбэк в makeClosedTrade.
			}
			lp.qty = p.Qty
			// opened — размер (положительный) позиции для записи сделки.
			opened := p.Qty
			if opened < 0 {
				opened = -opened
			}
			lp.opened = opened
			// Некоторые брокеры не отдают среднюю по позиции (или отдают 0 при
			// транзиентной ошибке). Ноль нельзя записывать: он обнуляет P/L и стопы.
			if p.AvgPrice > 0 {
				lp.avg = p.AvgPrice
			}
			// Внимание: НЕ подставляем entryTime=time.Now(), даже если он пуст. Позиция
			// могла быть открыта давно (и перенесена от брокера / после рестарта), и
			// штамп текущего reconcile для всех таких позиций давал бы ОДИНАКОВУЮ фиктивную
			// «дату открытия», искажая отчёт и день входа в самообучение модели. Реальное
			// время входа, если оно есть (открыто движком / восстановлено из состояния),
			// сохраняется; при неизвестном — остаётся пустым и фолбэчится в makeClosedTrade.
		}
		if e.ledger[p.Ticker] == nil && p.Qty != 0 {
			// Позиция могла появиться вручную/в другом клиенте или потеряться
			// после рестарта. Создаем леджер, иначе продажа будет ошибочно
			// понята как открытие шорта, а не выход из лонга.
			opened := p.Qty
			if opened < 0 {
				opened = -opened
			}
			e.ledger[p.Ticker] = &ledgerPos{
				// entryTime осознанно пуст: реальное время входа внешней/восстановленной
				// позиции неизвестно, не фабрикуем общий штамп reconcile (фолбэк — makeClosedTrade).
				qty: p.Qty, opened: opened, avg: p.AvgPrice,
			}
		}
	}
	// Убираем из леджера только позиции, которых вовсе нет у брокера (qty==0).
	// Короткая (отрицательная) валидна — её держим.
	for ticker, lp := range e.ledger {
		if lp.qty == 0 || brokerQty[ticker] == 0 {
			delete(e.ledger, ticker)
			delete(e.scaled, ticker)
			delete(e.winPeak, ticker)
			delete(e.protectScaled, ticker)
			e.proactScaledDrop(ticker)
			e.s2PeakDrop(ticker)
		}
	}
	// Санитизация битой комиссии. reconcile выравнивает qty/avg по брокеру, но
	// накопившийся счётчик комиссии на перевёрнутой/ошибочной позиции мог раздуться
	// (напр. многократно применённый филл висящей защитной продажи — шорты NMTP/AFLT
	// с «комиссией» 19 644 и 11 747 ₽). Реальная комиссия — доли процента от номинала;
	// всё, что заметно больше, — артефакт, и он не должен искажать P/L и самообучение.
	if !e.ledgerSanitized {
		const maxCommissionPct = 0.15
		for ticker, lp := range e.ledger {
			n := lp.qty
			if n < 0 {
				n = -n
			}
			if lp.avg <= 0 || n == 0 {
				continue
			}
			notional := lp.avg * float64(n)
			if lp.commission > notional*maxCommissionPct && lp.commission > 0 {
				log.Printf("[engine] сброс нереальной комиссии %s: было %.2f (%.1f%% номинала) — битая учётная запись", ticker, lp.commission, lp.commission/notional*100)
				lp.commission = 0
			}
		}
		e.ledgerSanitized = true
	}
	// Восстановление реального времени входа для принятых/переоткрытых позиций, чей
	// entryTime пуст (см. выше). Два источника РЕАЛЬНЫХ штампов (не фабрикация):
	// 1) lastTrade — вход открыт этим процессом в ТЕКУЩИЙ день (быстрый путь);
	// 2) журнал автоторговли (Journal) — исполненная покупка тикера, время из записи
	//    о реальном филле, в том числе ПРОШЛЫХ дней (позиция пережила рестарт: AKRN
	//    30.09 вход 11:14 → после рестарта 01.10 время входа терялось, и аналитика
	//    показывала фиктивное «10:00» фолбэка makeClosedTrade).
	// Иначе все такие сделки получали бы фиктивное «открытие 10:00» (makeClosedTrade) —
	// артефакт, ломавший отчёт и аналитику (29.09: ВСЕ входы «в 10:00», хотя реально ~11:30 и 16:20).
	now := time.Now()
	for _, p := range ps {
		reconcileEntryTimeLocked(e, p.Ticker, p.Qty, now)
	}
}

// reconcileEntryTimeLocked до-заполняет реальное время входа позиции, принятой от
// брокера через reconcile (entryTime пуст). Работает только для ЛОНГОВ. Источники:
// lastTrade (покупка текущего дня из состояния движка) и журнал автоторговли —
// последняя исполненная покупка тикера (в т.ч. прошлых дней). Время из журнала —
// фактический момент филла, не фабрикация; для позиций, открытых вручную в другом
// клиенте (журнала нет), время остаётся пустым и честно фолбэчится в makeClosedTrade.
// Вызывается под e.mu (как reconcile), блокировок не берёт.
func reconcileEntryTimeLocked(e *Engine, ticker string, qty int, now time.Time) {
	if qty <= 0 {
		return // для шортов время входа по журналу покупок не определить
	}
	lp := e.ledger[ticker]
	if lp == nil || !lp.entryTime.IsZero() {
		return
	}
	// Быстрый путь: покупка текущего дня (lastTrade восстанавливается из состояния).
	if bt, ok := e.lastTrade[ticker]; ok && !bt.IsZero() &&
		bt.Year() == now.Year() && bt.YearDay() == now.YearDay() {
		lp.entryTime = bt
		return
	}
	// Журнал автоторговли: ПЕРВАЯ исполненная покупка тикера, укладывающаяся в среднюю
	// позиции (раньше брали ПОСЛЕДНЮЮ — время входа показывало докупку, VSEH 01.10:
	// вход 14:19 записывался как 14:29). Средняя позиции усредняет доборы, поэтому
	// цена филла сверяется с avg с широким допуском — покупка от другой ноги (цена
	// в разы отличается) временем входа не считается.
	if e.jn == nil {
		return
	}
	entries := e.jn.Snapshot()
	for i := 0; i < len(entries); i++ {
		en := entries[i]
		if en.Time.IsZero() || !en.IsBuy || en.Ticker != ticker || en.Status != statusFilled {
			continue
		}
		if lp.avg > 0 && en.Price > 0 && math.Abs(en.Price-lp.avg)/lp.avg > 0.05 {
			continue // покупка не от текущей позиции (усреднение/другая нога)
		}
		lp.entryTime = en.Time
		return
	}
}

// RiskState возвращает копию текущего состояния рискового движка.
