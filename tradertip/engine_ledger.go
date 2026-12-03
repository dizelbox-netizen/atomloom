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
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

type ledgerPos struct {
	cashFlow                            *trades.LifecycleCash
	initialRisk                         *trades.InitialRiskBasis
	proactExit                          *proactive.EntryExit
	entryDecision                       *trades.EntryDecision
	entryDecisionIssue                  string
	entryPolicyID, entryPolicyContextID string
	commissionEstimated                 bool
	qty                                 int
	opened                              int // сколько штук куплено за время жизни позиции (для размера сделки)
	avg                                 float64
	sizingStop                          float64 // absolute long stop floor from executed sizing declarations
	entryTime                           time.Time
	lastAdd                             time.Time // время последней догруппы (наращивания позиции): от него идёт time-stop
	realized                            float64   // накопленный реализованный P/L открытой позиции (без комиссий)
	commission                          float64   // накопленные комиссии всех филлов позиции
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
	// entryCaptured requires a valid original decision. A broker execution or
	// imported holding alone cannot supply entry-time features.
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
// позже. Недостающий снимок не восстанавливается из текущего состояния.
// Caller holds fillMu, keeping the pending watermark and ledger checkpoint atomic.
func (e *Engine) applyFillSerial(ticker string, isBuy bool, shares int, price, commission float64, reason, entryStrategy string, entryStrats []float64, t time.Time, noShortOpen bool, feeSources ...string) {
	feeSource := "estimated"
	if len(feeSources) > 0 {
		feeSource = feeSources[0]
	}
	e.applyFillRecordedSerial(ticker, isBuy, shares, price, commission, reason, entryStrategy, entryStrats, t, noShortOpen, feeSource, nil)
}

// Broker paths supply a copied order watermark, captured under e.mu while
// fillMu protects the fill/checkpoint transaction. Legacy callers have no ID.
func (e *Engine) applyFillRecordedSerial(ticker string, isBuy bool, shares int, price, commission float64, reason, entryStrategy string, entryStrats []float64, t time.Time, noShortOpen bool, feeSource string, order *orderFillEvidence, fixtures ...*trades.EntryDecision) {
	var decision *trades.EntryDecision
	if order != nil {
		decision = order.EntryDecision
	} else if len(fixtures) > 0 {
		decision = fixtures[0]
	}
	if price <= 0 || shares <= 0 || math.IsNaN(price) || math.IsInf(price, 0) || math.IsNaN(commission) || math.IsInf(commission, 0) {
		e.mu.Lock()
		e.accountingHaltLocked(ticker, "invalid execution; reconciliation required")
		e.mu.Unlock()
		return
	}
	e.mu.Lock()
	if ref := e.prevPrice[ticker]; ref > 0 && (price < ref*0.49 || price > ref*2.04) {
		e.accountingHaltLocked(ticker, fmt.Sprintf("fill %.6f differs from quote %.6f; reconciliation required", price, ref))
	}
	if err := e.appendFillLocked(ticker, isBuy, shares, price, commission, feeSource, reason, t, order); err != nil {
		e.accountingHaltLocked(ticker, "fill journal: "+err.Error())
	}
	lp := e.ledger[ticker]
	if lp == nil {
		lp = &ledgerPos{}
		e.ledger[ticker] = lp
	}
	// Capture the pre-fill cost basis before reductions/reversals reset it.
	// Unknown positive outcomes never replenish the entry risk budget.
	budgetGross, budgetProfitKnown := proactiveFillGross(lp, isBuy, shares, price, feeSource, t, order)
	lp.commissionEstimated = lp.commissionEstimated || feeSource != "broker"
	if !isBuy && noShortOpen && shares > max(0, lp.qty) {
		e.accountingHaltLocked(ticker, "reduce-only sell executed beyond long position")
		noShortOpen = false // Broker fact is recorded; a flag cannot undo an executed sale.
	}
	// Снапшот ветки проактивного контура ДО возможного resetPos: закрытие
	// позиции отчитывается в контролёр (реестр веток) по ветке, которой открыта.
	prevExit, prevMul := proactive.CopyEntryExit(lp.proactExit), lp.proactMul
	prevQty := lp.qty
	var closed *trades.Trade
	if isBuy {
		switch {
		case lp.qty < 0:
			// Покупка при шорте = ПОКРЫТИЕ. Прибыль — при падении цены: (entry - exit).
			cover := shares
			if cover > -lp.qty {
				cover = -lp.qty
			}
			e.recordLifecycleCashLocked(ticker, lp, true, false, cover, price, commission*float64(cover)/float64(shares), shares, commission, feeSource, t, order)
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
				lp.setEntry(e, ticker, entryStrategy, entryStrats, t, decision)
				e.recordLifecycleCashLocked(ticker, lp, false, true, remain, price, entryCommission, shares, commission, feeSource, t, order)
				lp.avg, lp.qty, lp.opened = price, remain, remain
				lp.commission = entryCommission
				lp.commissionEstimated = feeSource != "broker"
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
			lp.setEntry(e, ticker, entryStrategy, entryStrats, t, decision)
			e.recordLifecycleCashLocked(ticker, lp, false, true, shares, price, commission, shares, commission, feeSource, t, order)
			lp.avg, lp.qty, lp.opened = price, shares, shares
			lp.commission += commission
			e.recordEntrySignal("long", ticker, price, t)
			lp.stampBuyer(entryOwner(reason), entryStrategy, shares, t)
		default:
			// Усреднение длинной позиции вверх.
			delete(e.reentry, ticker) // докупка исполнена — метка повторного входа погашена
			e.recordLifecycleCashLocked(ticker, lp, false, true, shares, price, commission, shares, commission, feeSource, t, order)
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
				e.recordLifecycleCashLocked(ticker, lp, true, true, shares, price, commission, shares, commission, feeSource, t, order)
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
					lp.setEntry(e, ticker, entryStrategy, entryStrats, t, decision)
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
			e.recordLifecycleCashLocked(ticker, lp, false, false, closeQty, price, closeComm, requested, commission, feeSource, t, order)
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
					e.recordLifecycleCashLocked(ticker, lp, true, true, remain, price, shortComm, requested, commission, feeSource, t, order)
					lp.qty, lp.opened, lp.avg, lp.commission = -remain, remain, price, shortComm
					lp.commissionEstimated = feeSource != "broker"
					lp.setEntry(e, ticker, entryStrategy, entryStrats, t, decision)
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
	e.checkLifecycleCashLocked(ticker, lp, t)
	if lp.qty != 0 && (prevQty == 0 || (prevQty < 0) != (lp.qty < 0)) {
		e.stampProactiveFillLocked(ticker, isBuy, shares, lp, order, t)
	}
	if lp.qty != 0 && (prevQty == 0 || (prevQty < 0) != (lp.qty < 0)) && order != nil {
		lp.entryPolicyID, lp.entryPolicyContextID = order.PolicyID, order.PolicyContextID
	}
	if (isBuy && prevQty > 0 && lp.qty > prevQty) || (!isBuy && prevQty < 0 && lp.qty < prevQty) {
		lp.recordAdditionDecision(ticker, isBuy, t, decision, order)
	}
	if isBuy && lp.qty > 0 {
		e.recordInitialLongRiskLocked(ticker, lp, prevQty, shares, price, t, order)
	}
	e.bindFilledLongStopLocked(ticker, isBuy, lp, order)
	e.advanceAgentPositionLocked(ticker, prevQty, lp, reason)
	e.positionChangedLocked(ticker, prevQty, lp.qty)
	e.advanceExitContinuationLocked(ticker, prevQty, lp.qty)
	if pl := e.cfg.Proactive; pl != nil {
		delta := budgetGross - commission
		if !budgetProfitKnown || e.accountingIssues[ticker] != "" || e.accountingIssues["*"] != "" || e.submissionHoldLocked(ticker) || closed != nil && trades.LearningOutcomeExclusion(*closed, t) != "" {
			delta = math.Min(0, budgetGross) - math.Max(0, commission)
		}
		pl.ObserveCash(t.In(risk.MSK).Format("2006-01-02"), delta)
	}
	closeQueued := closed != nil && e.trades != nil
	if closeQueued {
		e.closedOutbox = append(e.closedOutbox, *closed)
		e.invalidateKellyControlLocked()
	}
	if closed != nil && closed.PnL < 0 {
		e.recordLosingCloseLocked(closed, t)
	}
	policyProvider := e.tuneP
	e.mu.Unlock()

	if closed != nil {
		learningEligible := trades.LearningOutcomeExclusion(*closed, t) == ""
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
			if closed.PnL > 0 {
				s.DayWins++
			}
		})
		// Cash was recorded once above, including partial fills and entry fees.
		// Completed outcomes update strategy statistics without another cash delta.
		if pl := e.cfg.Proactive; pl != nil {
			if prevMul > 0 && learningEligible && closed.ContextSource != multipleConfirmedEntryDecisions {
				// Мягкий вход (ветки нет) — только статистика Full/Soft; веточный —
				// ещё и строка реестра (OnClose пишет в branches.jsonl сам).
				if prevExit != nil {
					pl.OnCloseOriginal(closed.Ticker, t.In(risk.MSK).Format("2006-01-02"), closed.PnL, prevExit, prevMul)
				} else {
					pl.OnCloseSettled(closed.Ticker, t.In(risk.MSK).Format("2006-01-02"), closed.PnL, 0, nil, prevMul)
				}
			}
		}
		if e.saveStateSerial() != nil || !e.flushClosedOutboxSerial() {
			return // no learning from a trade whose history is not committed
		}
		// With a history store the durable reporter consumed this close before
		// acknowledgement. Keep compatibility for numeric reporters and engines
		// without a store on the live fill path.
		tuneEligible := learningEligible
		if policyProvider != nil && learningEligible {
			if reporter, ok := policyProvider.(tune.FinancialTradeReporter); ok {
				if !closeQueued {
					tuneEligible = e.reportPolicyTrade(reporter, *closed, t)
				}
			} else {
				policyProvider.Report(t, closed.PnL, closed.RMultiple)
				e.latchPolicyFailure(policyProvider)
			}
		}
		// Контур самонастройки (этап 4): исход сделки учитывается бандитом ячеек
		// контекста (--auto-tune observe|apply). Только сделки с ЖИВЫМ снимком
		// контекста входа (setEntry): восстановленные постфактум (raw-replay) и
		// принятые от брокера ("") в обучение не идут — не выдумывать данные.
		if policyProvider != nil && closed.ContextSource == "snapshot" && tuneEligible {
			if et := trades.DecisionTime(*closed); !et.IsZero() {
				ctx := tune.EntryCtx{
					Hour:     et.In(risk.MSK).Hour(),
					Regime:   closed.Regime,
					Turnover: closed.EntryTurnover,
					Vol:      closed.Vol,
					Score:    closed.Score,
					RVOL:     closed.EntryRvol,
					Ticker:   closed.Ticker,
				}
				out := tune.Outcome{TradeID: closed.ID, PnL: closed.PnL, Win: closed.Win,
					Notional: closed.EntryPrice * float64(closed.Qty)}
				policyProvider.Observe(ctx, out, t)
			}
		}
		if researcher := e.Model(); researcher != nil && learningEligible && closed.ContextSource == "snapshot" {
			// Only a notification crosses this boundary. Training and checkpoint
			// I/O run in learnLoop, outside fillMu/orderMu and execution state.
			researcher.RequestRebuild()
		}
		// Адаптивная обратная связь (рефлексия): учесть исход в серии убытков и
		// статистике по тикеру, чтобы гасить серии потерь и блокировать убыточные бумаги.
		// Configured history stores deliver admission from the durable outbox
		// before acknowledgement. Do not deliver it a second time here. Keep
		// the existing in-memory controller API for engines without a store.
		if !closeQueued {
			e.accountAdaptiveOutcome(*closed)
		}
		if learningEligible {
			ad := e.adaptiveSource()
			if ad != nil {
				if debugEnabled {
					as := ad.status()
					state := "серия убытков не активна"
					if as.LossStreak >= as.LossStreakMax {
						state = fmt.Sprintf("серия убытков %d (порог %d) — размер входа ×%.0f%%", as.LossStreak, as.LossStreakMax, as.Scale*100)
					}
					if ad.blocked(closed.Ticker) {
						state += fmt.Sprintf("; %s заблокирован как убыточный", closed.Ticker)
					}
					debugf("[адаптация] учтена сделка %s: P/L %.2f → %s", closed.Ticker, closed.PnL, state)
				}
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
	// Opening and partial fills also require a checkpoint before the next order.
	e.saveStateSerial()
}

// Commit the loss fence under the same lock as the closing fill.
func (e *Engine) recordLosingCloseLocked(closed *trades.Trade, at time.Time) {
	if !at.IsZero() && !at.Before(e.lastLoss[closed.Ticker]) {
		e.lastLoss[closed.Ticker] = at
		if e.cfg.AfterLossCooldown > 0 && closed.EntryPrice > 0 {
			e.lastLossPrice[closed.Ticker] = closed.EntryPrice
		}
	}
	if e.cfg.MaxDailyLosers <= 0 {
		return
	}
	day := at.In(risk.MSK).Format("2006-01-02")
	if at.IsZero() || day < e.dayLosersDay {
		e.accountingHaltLocked("*", "closing fill has an unknown or earlier day than the daily losing-trade counter")
		return
	}
	if day > e.dayLosersDay {
		e.dayLosersDay, e.dayLosers = day, 0
	}
	if e.dayLosers < math.MaxInt {
		e.dayLosers++
		if e.dayLosers == e.cfg.MaxDailyLosers {
			log.Printf("[engine] дневной лимит убыточных закрытий достигнут (%d)", e.dayLosers)
		}
	}
}

// proactiveFillGross returns only the quantity reduced by this execution. A
// reversal realizes the old side; the new side contributes its fee, not P/L.
func proactiveFillGross(lp *ledgerPos, buy bool, shares int, price float64, feeSource string, at time.Time, order *orderFillEvidence) (float64, bool) {
	gross := 0.0
	if lp.qty > 0 && !buy {
		gross = (price - lp.avg) * math.Min(float64(shares), float64(lp.qty))
	} else if lp.qty < 0 && buy {
		gross = (lp.avg - price) * math.Min(float64(shares), -float64(lp.qty))
	}
	known := feeSource == "broker" && !lp.commissionEstimated && lp.entryCaptured && lp.entryDecisionIssue == "" &&
		lp.entryDecision != nil && lp.entryDecision.Validate() == nil && !lp.entryTime.IsZero() && !at.Before(lp.entryTime)
	remaining := lp.qty
	if remaining < 0 {
		remaining = -remaining
	}
	cash := lp.cashFlow
	known = known && cash != nil && cash.Issue == "" && !cash.UnconfirmedFees && cash.Events > 0 && cash.NativeEvents == cash.Events &&
		cash.Position(cash.Ticker, lp.qty < 0, lp.opened, remaining, lp.avg, lp.realized, lp.commission, at) == nil &&
		order != nil && order.OrderID != "" && order.Ticker == cash.Ticker && order.Buy == buy && order.RequestedShares >= shares && order.CumulativeShares >= shares && order.CumulativeShares <= order.RequestedShares
	return gross, known
}

// makeClosedTrade собирает запись закрытой сделки по состоянию леджера lp (вызывается
// под e.mu). isShort — сделка была открыта как шорт. Прибыль шорта — при падении цены.

func makeClosedTrade(e *Engine, ticker string, lp *ledgerPos, exitPrice float64, isShort bool, reason string, t time.Time, _ float64) *trades.Trade {
	// Чистый P/L учитывает комиссии всех филлов позиции: вход, выход и частичные
	// закрытия. Доходность считается от номинала открытия, поэтому обучение модели
	// не завышает результат при комиссиях.
	pnl := lp.realized - lp.commission
	entryPrice := lp.avg
	notional := lp.avg * float64(lp.opened)
	pnlPct := 0.0
	basis := trades.LegacyUnverifiedReturn
	if notional > 0 {
		pnlPct = pnl / notional * 100
	}
	// Trade return uses all entered execution notionals, independent of the
	// remaining-position average or current leverage. Portfolio return is separate.
	if lp.cashFlow != nil {
		entry, exit, pct, err := lp.cashFlow.Closed(ticker, isShort, lp.opened, lp.realized, lp.commission, t)
		if err == nil {
			entryPrice, exitPrice, pnlPct, basis = entry, exit, pct, trades.LifecycleNotionalReturn
		} else if lp.cashFlow.Issue == "" || lp.cashFlow.Position(ticker, isShort, lp.opened, 0, 0, lp.realized, lp.commission, t) != nil {
			e.accountingHaltLocked(ticker, "closed lifecycle cash differs from ledger; actual amounts preserved")
		}
	}
	if math.Abs(pnlPct) > 30 {
		e.accountingHaltLocked(ticker, fmt.Sprintf("unusual realized return %.2f%%; amounts preserved", pnlPct))
	}
	// Unknown entry time remains unknown. Closing-time features are never entry features.
	entryTime := ""
	if !lp.entryTime.IsZero() {
		entryTime = lp.entryTime.Format(time.RFC3339Nano)
	}
	// The denominator is the sum of original entry-execution nominal risks.
	// Later protection and the remaining-position average cannot rewrite it.
	// Legacy/imported/incomplete sources keep R unspecified, never backfilled.
	rMult := 0.0
	if initial, err := lp.initialRisk.Denominator(ticker, lp.opened, t); err == nil && fillNumber(pnl/initial) {
		rMult = pnl / initial
	}
	accountingIssue := e.accountingIssues[ticker]
	if accountingIssue == "" && e.submissionHoldLocked(ticker) {
		accountingIssue = submissionRecoveryReason
	}
	if accountIssue := e.accountingIssues["*"]; accountIssue != "" {
		if accountingIssue != "" {
			accountingIssue += "; "
		}
		accountingIssue += "account: " + accountIssue
	}
	entry := lp
	contextSource := snapshotSource(lp.entryCaptured && lp.entryDecision != nil && lp.entryDecisionIssue == "")
	if lp.entryDecisionIssue == multipleConfirmedEntryDecisions && lp.entryDecision != nil && lp.entryDecision.Validate() == nil {
		// Cash and initial risk still come from the entire position. Individual
		// entry contexts remain attached to their original executions.
		entry = &ledgerPos{}
		contextSource = multipleConfirmedEntryDecisions
	}
	score := meanOf(entry.entryInd)
	if entry.entryDecision != nil {
		score = entry.entryDecision.Score
	}
	return &trades.Trade{
		CashFlow:      trades.CopyLifecycleCash(lp.cashFlow),
		PnLPctBasis:   basis,
		InitialRisk:   trades.CopyInitialRisk(lp.initialRisk),
		EntryDecision: trades.CopyEntryDecision(entry.entryDecision), EntryDecisionIssue: entry.entryDecisionIssue,
		PolicyID: entry.entryPolicyID, PolicyContextID: entry.entryPolicyContextID,
		ID:               fmt.Sprintf("%s-%d", ticker, time.Now().UnixNano()),
		Ticker:           ticker,
		Qty:              lp.opened,
		EntryPrice:       entryPrice,
		ExitPrice:        exitPrice,
		EntryTime:        entryTime,
		AccountingIssue:  accountingIssue,
		CommissionSource: commissionSource(lp),
		ExitTime:         t.Format(time.RFC3339Nano),
		PnL:              pnl,
		PnLPct:           pnlPct,
		Commission:       lp.commission,
		RMultiple:        rMult,
		Reason:           reason,
		Regime:           entry.entryRegime,
		Score:            score, // actual decision score when its sealed record exists
		Vol:              entry.entryVol,
		Ind:              entry.entryInd,
		EntryRvol:        entry.entryRvol, EntryDrop: entry.entryDrop,
		EntryVwap: entry.entryVwap, EntryVwapPct: entry.entryVwapPct,
		EntryTrendOK: entry.entryTrendOK, EntryHTFOK: entry.entryHTFOK, EntryHTFDown: entry.entryHTFDown,
		EntryGatePeak: entry.entryGatePeak, EntryGateKnife: entry.entryGateKnife, EntryGateWall: entry.entryGateWall,
		EntryStrats: entry.entryStrats,
		// Only a captured original decision supplies snapshot context.
		EntryTurnover:  entry.entryTurnover,
		EntryBreadth:   entry.entryBreadth,
		ContextSource:  contextSource,
		ProfileVersion: entry.entryTuneVer,
		Strategy:       entry.entryStrat,
		Win:            pnl > 0,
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

// Legacy single-entry arithmetic helper; it does not establish provenance.
// Closed trades use the recorded sum of original execution risks above.
func rMultiple(pnl, entryPct, entryPrice float64, qty int) float64 {
	if !fillNumber(pnl) || !fillNumber(entryPct) || !fillNumber(entryPrice) || entryPct <= 0 || entryPrice <= 0 || qty <= 0 {
		return 0
	}
	riskR := entryPct * entryPrice * float64(qty)
	if !fillNumber(riskR) || riskR <= 0 || !fillNumber(pnl/riskR) {
		return 0
	}
	return pnl / riskR
}

// ledgerPos.resetPos обнуляет состояние позиции после полного закрытия.

func (lp *ledgerPos) resetPos() {
	lp.cashFlow = nil
	lp.initialRisk = nil
	lp.proactExit = nil
	lp.entryDecision = nil
	lp.entryDecisionIssue, lp.entryPolicyID, lp.entryPolicyContextID = "", "", ""
	lp.commissionEstimated = false
	lp.sizingStop = 0
	lp.qty, lp.opened, lp.avg, lp.realized, lp.commission, lp.entryTime, lp.lastAdd = 0, 0, 0, 0, 0, time.Time{}, time.Time{}
	lp.entryInd, lp.entryVol, lp.entryRegime = nil, 0, ""
	lp.entryStrats, lp.entryStrat = nil, ""
	lp.entryRvol, lp.entryDrop, lp.entryTrendOK, lp.entryHTFOK, lp.entryHTFDown = 0, 0, false, false, false
	lp.entryVwap, lp.entryVwapPct = 0, 0
	lp.entryGatePeak, lp.entryGateKnife, lp.entryGateWall = 0, 0, 0
	lp.entryTurnover, lp.entryBreadth, lp.entryBreadthOK = 0, 0, false
	lp.entryTuneVer = ""
	lp.entryCaptured = false
	lp.buyers = nil
}

func commissionSource(lp *ledgerPos) string {
	if lp.commissionEstimated {
		return "estimated_or_unknown"
	}
	return "broker"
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
	return model.FeaturesFromTrade(tr)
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

// reconcile compares endpoint positions with the execution ledger. Known
// quantities and cost basis change only through attributed executions; a
// discrepancy is evidence requiring reconciliation, never an implicit fill.
func (e *Engine) reconcile(ps []broker.Position) error {
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	if e.fillRecoveryBlocked() {
		return fmt.Errorf("fill checkpoint requires reconciliation")
	}
	e.mu.Lock()
	err := e.reconcilePositionsLocked(ps)
	if err != nil {
		e.mu.Unlock()
		if saveErr := e.saveStateSerial(); saveErr != nil {
			return fmt.Errorf("%v; checkpoint: %w", err, saveErr)
		}
		return err
	}
	// Preserve the recorded amount and require reconciliation, never erase a cost.
	for ticker, lp := range e.ledger {
		notional := lp.avg * math.Abs(float64(lp.qty))
		if notional > 0 && lp.commission > notional*0.15 {
			e.accountingHaltLocked(ticker, "commission exceeds 15% of current notional; preserved for reconciliation")
		}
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
	e.mu.Unlock()
	return e.saveStateSerial()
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
