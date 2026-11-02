package main

// Файл engine_state.go — персистентность состояния движка: сохранение и
// восстановление открытых позиций, стопов, рабочих заявок (включая защитные)
// и «контроля прибыли» между запусками.

import (
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	"tradertip/internal/broker"
)

func (e *Engine) RestoreState() {
	if e.statePath == "" {
		return
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil {
		log.Printf("[engine] восстановление состояния: %v", err)
		return
	}
	if st == nil {
		return
	}
	// Автосверка ledger с журналом сделок (24.10.2026, фантом FESH): позиция,
	// за которой в журнале стоит ПОЛНАЯ исполненная продажа ПОЗЖЕ последней
	// исполненной покупки от этой позиции (или покупки от неё нет вовсе при
	// расходящейся средней), закрыта — запись ledger это фантом. Раньше фантом
	// жил в engine_state.json неделями: движок считал, что держит FESH 9 шт
	// (проданы 21.10 22:02), с трейлинг-стопом 72.04 — риск двойного учёта
	// после рестарта. Брокерский reconcile всё равно выравнивает факты, но
	// баннер и чистая запись — честнее. Проверяем до восстановления карт
	// (стопы/пики восстанавливаются только при lp.qty != 0 и уберутся сами).
	if e.jn != nil {
		phantoms := phantomLedgerTickers(st, e.jn.Snapshot())
		for _, tk := range phantoms {
			log.Printf("[engine] автосверка: фантомная позиция %s снята — в журнале исполненная продажа закрывает её, а покупки от этой позиции нет (рассинхрон state/журнал)", tk)
			delete(st.Ledger, tk)
			delete(st.Stops, tk)
			delete(st.ShortStops, tk)
			delete(st.EntryStops, tk)
			delete(st.WinPeak, tk)
			delete(st.ProactPeak, tk)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for t, j := range st.Ledger {
		// Атрибуция входов восстанавливается вместе с позицией: подстрока
		// «Купили: …» в портфеле должна жить и после рестарта (30.10.2026).
		var buyers []entryStamp
		for _, b := range j.Buyers {
			buyers = append(buyers, entryStamp{who: b.Who, strat: b.Strat, qty: b.Qty, at: b.At})
		}
		lp := &ledgerPos{
			qty: j.Qty, opened: j.Opened, avg: j.Avg, entryTime: j.EntryTime,
			lastAdd:  j.LastAdd,
			realized: j.Realized, commission: j.Commission,
			entryInd: j.EntryInd, entryVol: j.EntryVol,
			entryRegime: j.EntryRegime,
			entryRvol:   j.EntryRvol, entryDrop: j.EntryDrop,
			entryTrendOK: j.EntryTrendOK, entryHTFOK: j.EntryHTFOK, entryHTFDown: j.EntryHTFDown,
			entryGatePeak: j.EntryGatePeak, entryGateKnife: j.EntryGateKnife, entryGateWall: j.EntryGateWall,
			entryStrats: j.EntryStrats, entryStrat: j.EntryStrat,
			proactBranch: j.ProactBranch, proactMul: j.ProactMul,
			buyers: buyers,
		}
		// Позиция восстанавливается из состояния ВСЕГДА (и лонг, и шорт): в state лежат
		// признаки входа (entryCaptured-эквивалент: entryInd/entryStrats/entryTime/…),
		// потеря которых заставляла backfillEntry при закрытии подменять их признаками
		// МОМЕНТА ЗАКРЫТИЯ (VSEH 01.10: вход 14:19 от «ИИ-модуля» записался как
		// «моментум» последнего цикла, время входа — докупка 14:29). Расхождение
		// qty/avg с брокером всё равно выравнивает reconcile сразу после рестарта.
		// После рестарта короткая позиция может существовать у брокера, но trades.Store
		// содержит только закрытые сделки. В этом случае общий адаптивный контур не
		// может восстановить текущую серию; сохраненное per-account состояние —
		// единственный источник, поэтому разрешаем его восстановление для шортов.
		// Скользящие стопы восстанавливаем только по тикерам с открытой позицией,
		// чтобы не «оживлять» стопы закрытых позиций.
		if lp.qty != 0 {
			if v, ok := st.Stops[t]; ok && v > 0 {
				e.stops[t] = v
			}
			if v, ok := st.ShortStops[t]; ok && v > 0 {
				e.shortStops[t] = v
			}
			if v, ok := st.EntryStops[t]; ok && v > 0 {
				e.entryStops[t] = v
			}
		}
		e.ledger[t] = lp
	}
	e.scaled = map[string]bool{}
	for _, t := range st.Scaled {
		// Каскадный тейк относится к конкретной жизни позиции. Если после
		// сохранения позиция закрылась и тикер открылся заново, stale scaled=true
		// не должен блокировать первую фиксацию прибыли.
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.scaled[t] = true
		}
	}
	// Контроль прибыли: восстанавливаем только по пикам с открытой позицией — как scaled.
	e.winPeak = map[string]float64{}
	for t, v := range st.WinPeak {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.winPeak[t] = v
		}
	}
	// Scale-out защиты: восстанавливаем только для позиций с открытой позицией.
	e.protectScaled = map[string]bool{}
	for _, t := range st.ProtectScaled {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.protectScaled[t] = true
		}
	}
	// Частичные выходы по проактивному правилу S2 (этап 3 ТЗ) — аналогично.
	e.proactScaled = map[string]bool{}
	for _, t := range st.ProactScaled {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.proactScaled[t] = true
		}
	}
	// Владелец позиции (ИИ-агент) переживает рестарт: без этого агентские позиции
	// после рестарта числились «engine», и движок начинал вести их сам — снимал
	// агентские тейки («замена защитной продажи» 22.10) и вешал свои защиты.
	e.agentOwned = map[string]bool{}
	for _, t := range st.AgentOwned {
		if t != "" {
			e.agentOwned[t] = true
		}
	}
	// Пик S2 (с момента входа) — только для живых позиций.
	e.s2Peak = map[string]float64{}
	for t, v := range st.ProactPeak {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 && v > 0 {
			e.s2Peak[t] = v
		}
	}
	// Ветки проактивного контура (живая интеграция): exit-правила позиции
	// применяются и после рестарта — только для живых позиций.
	if e.cfg.ProactBranches == nil {
		e.cfg.ProactBranches = map[string]string{}
	}
	for t, id := range st.ProactBranches {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 && id != "" {
			e.cfg.ProactBranches[t] = id
			// pending из state не восстанавливаем: заявка входа уже исполнилась.
			lp.proactBranch = id
		}
	}
	e.entryStops = map[string]float64{}
	for t, v := range st.EntryStops {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 && v > 0 {
			e.entryStops[t] = v
		}
	}
	e.lastTrade = map[string]time.Time{}
	for t, tm := range st.LastTrade {
		e.lastTrade[t] = tm
	}
	// Cooldown после убыточного стопа тоже переживает рестарт: без этого новая
	// сессия могла сразу вернуться в тикер, который только что дал стоп.
	e.lastLoss = map[string]time.Time{}
	for t, tm := range st.LastLoss {
		e.lastLoss[t] = tm
	}
	// Контур адаптации не восстанавливаем из persisted-состояния, если он уже загружен
	// из хранилища сделок (SetAdaptive → loadRecent по всем аккаунтам за 2 недели): иначе
	// сохранённое per-account состояние (например пустое у нового аккаунта) перезаписало
	// бы только что агрегированные данные и блок «Адаптивная обратная связь» опустел бы.
	if st.RiskState != nil {
		e.rk.SetState(*st.RiskState)
	}
	if e.ad != nil && st.Adaptive != nil && !e.adStoreLoaded {
		e.ad.restore(*st.Adaptive)
	}
	// Рабочие заявки восстанавливаем как есть (с признаком Protect): syncOrders
	// подбирает с брокера только заявки, которых нет в pending по биржевому ID,
	// поэтому восстановленные записи не задвоятся. Эвристика опознания защиты по
	// цене в syncOrders остаётся запасным путём для заявок, не попавших в снапшот.
	restored := 0
	for _, j := range st.Pending {
		if j.OrderID == "" {
			continue // заявка не дошла до биржи — восстановить её не из чего
		}
		dup := false
		for _, p := range e.pending {
			if p.OrderID == j.OrderID {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		e.nextOrdID++
		e.pending = append(e.pending, &PendingOrder{
			ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: j.Created,
			Ticker: j.Ticker, IsBuy: j.IsBuy, Short: j.Short, Cover: j.Cover,
			Shares: j.Shares, Price: j.Price, Reason: j.Reason, Filled: j.Filled,
			Status: j.Status, Protect: j.Protect, Updated: j.Updated,
			OrderID: j.OrderID, ErrMsg: j.ErrMsg, Strategy: j.Strategy, Strats: j.Strats,
		})
		restored++
	}
	debugf("[персистентность] состояние движка восстановлено: позиций %d, стопов %d, заявок %d — защищено от потери после рестарта", len(st.Ledger), len(st.Stops), restored)
}

// saveState сохраняет текущее внутреннее состояние движка на диск (no-op, если
// персистентность выключена). Мутекс не захватывается — вызывается вне e.mu.

func (e *Engine) saveState() {
	if e.statePath == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	st := engineStateJSON{
		Ledger:     make(map[string]ledgerPosJSON, len(e.ledger)),
		Stops:      copyFMap(e.stops),
		ShortStops: copyFMap(e.shortStops),
		EntryStops: copyFMap(e.entryStops),
		Scaled:     make([]string, 0, len(e.scaled)),
		WinPeak:    copyFMap(e.winPeak),
		LastTrade:  make(map[string]time.Time, len(e.lastTrade)),
		LastLoss:   make(map[string]time.Time, len(e.lastLoss)),
	}
	// Ветки проактивного контура: только позиции с открытой позицией.
	if len(e.cfg.ProactBranches) > 0 {
		st.ProactBranches = map[string]string{}
		for t, id := range e.cfg.ProactBranches {
			if lp := e.ledger[t]; lp != nil && lp.qty != 0 && id != "" {
				st.ProactBranches[t] = id
			}
		}
	}
	for t := range e.scaled {
		st.Scaled = append(st.Scaled, t)
	}
	st.ProtectScaled = make([]string, 0, len(e.protectScaled))
	for t := range e.protectScaled {
		st.ProtectScaled = append(st.ProtectScaled, t)
	}
	// Проактивные частичные выходы (этап 3 ТЗ): только для живых позиций.
	st.ProactScaled = make([]string, 0, len(e.proactScaled))
	for t := range e.proactScaled {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			st.ProactScaled = append(st.ProactScaled, t)
		}
	}
	st.ProactPeak = copyFMap(e.s2Peak)
	// Владелец позиции (ИИ-агент) переживает рестарт: без этого агентские
	// позиции после рестарта числились «engine», и движок снимал их защиты.
	st.AgentOwned = make([]string, 0, len(e.agentOwned))
	for t, on := range e.agentOwned {
		if on {
			st.AgentOwned = append(st.AgentOwned, t)
		}
	}
	sort.Strings(st.AgentOwned)
	for t, tm := range e.lastTrade {
		st.LastTrade[t] = tm
	}
	for t, tm := range e.lastLoss {
		st.LastLoss[t] = tm
	}
	for t, lp := range e.ledger {
		row := ledgerPosJSON{
			Qty: lp.qty, Opened: lp.opened, Avg: lp.avg, EntryTime: lp.entryTime,
			LastAdd:  lp.lastAdd,
			Realized: lp.realized, Commission: lp.commission,
			EntryInd: lp.entryInd, EntryVol: lp.entryVol,
			EntryRegime: lp.entryRegime,
			EntryRvol:   lp.entryRvol, EntryDrop: lp.entryDrop,
			EntryTrendOK: lp.entryTrendOK, EntryHTFOK: lp.entryHTFOK, EntryHTFDown: lp.entryHTFDown,
			EntryGatePeak: lp.entryGatePeak, EntryGateKnife: lp.entryGateKnife, EntryGateWall: lp.entryGateWall,
			EntryStrats: lp.entryStrats, EntryStrat: lp.entryStrat,
			ProactBranch: lp.proactBranch, ProactMul: lp.proactMul,
		}
		// Атрибуция входов переживает рестарт: без этого после перезапуска
		// портфель показывал строки позиций без «Купили: …» (бага 30.10.2026).
		if len(lp.buyers) > 0 {
			buyers := make([]entryStampJSON, 0, len(lp.buyers))
			for _, b := range lp.buyers {
				buyers = append(buyers, entryStampJSON{Who: b.who, Strat: b.strat, Qty: b.qty, At: b.at})
			}
			row.Buyers = buyers
		}
		st.Ledger[t] = row
	}
	// Рабочие заявки («в работе»/«частично исполнена») сохраняем вместе с признаком
	// Protect/Short/Cover и стратегией: после рестарта движок сразу знает, что заявка
	// защитная, и не путает её с обычным выходом (иначе — см. engineStateJSON.Pending).
	for _, p := range e.pending {
		if p.Status != statusWorking && p.Status != statusPartial {
			continue // исполненные/отменённые/ошибки — история, её не восстанавливаем
		}
		st.Pending = append(st.Pending, pendingOrderJSON{
			ID: p.ID, Created: p.Created, Ticker: p.Ticker, IsBuy: p.IsBuy,
			Short: p.Short, Cover: p.Cover, Shares: p.Shares, Price: p.Price,
			Reason: p.Reason, Filled: p.Filled, Status: p.Status, Protect: p.Protect,
			Updated: p.Updated, OrderID: p.OrderID, ErrMsg: p.ErrMsg,
			Strategy: p.Strategy, Strats: p.Strats,
		})
	}
	if rs := e.rk.State(); !rs.Day.IsZero() {
		st.RiskState = &rs
	}
	if e.ad != nil {
		a := e.ad.stateJSON()
		st.Adaptive = &a
	}
	if err := SaveEngineStateIfChanged(e.statePath, st, &e.stateCache); err != nil {
		log.Printf("[engine] сохранение состояния: %v", err)
	} else if debugEnabled && len(e.ledger) > 0 {
		debugf("[персистентность] состояние движка сохранено (%d позиций), переживёт рестарт", len(e.ledger))
	}
}

// copyFMap — копия карты float64-значений (для безопасного сохранения).

func copyFMap(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// phantomLedgerTickers — тикеры из state-леджера, закрытые по журналу: ЛОНГ,
// за которым в журнале стоит исполненная продажа объёмом ≥ позиции ПОЗЖЕ
// последней исполненной покупки (либо покупок от этой позиции нет вовсе —
// средняя расходится со всеми покупками журнала). Журнал — источник фактов
// об исполнении: полная продажа после покупки закрывает позицию, и оставшаяся
// в engine_state.json запись — фантом (кейс FESH 9 шт @ 58.77 при проданных
// 21.10 9 шт; средняя 58.77 не совпадает ни с одной журнальной покупкой).
// Шорты не проверяем: для них закрывающая покупка неотличима от докупки лонга
// по журналу, а шорт-позиции рестартуют редко и выравниваются reconcile.
func phantomLedgerTickers(st *engineStateJSON, entries []broker.Entry) []string {
	var out []string
	for tk, lp := range st.Ledger {
		if lp.Qty <= 0 {
			continue // только лонги; шорты — на совести брокерского reconcile
		}
		var lastBuy, lastSell broker.Entry
		for _, en := range entries {
			if en.Ticker != tk || en.Status != statusFilled {
				continue
			}
			if en.IsBuy {
				// Покупка «от этой позиции»: цена совпадает со средней в допуске
				// (зеркало допуска reconcileEntryTimeLocked). Копеечные ошибки
				// округления гасим порогом 5%.
				if lp.Avg > 0 && en.Price > 0 && math.Abs(en.Price-lp.Avg)/lp.Avg > 0.05 {
					continue
				}
				if lastBuy.Time.Before(en.Time) {
					lastBuy = en
				}
			} else if en.Shares >= lp.Qty && lastSell.Time.Before(en.Time) {
				lastSell = en
			}
		}
		if lastSell.Time.IsZero() {
			continue
		}
		if lastBuy.Time.IsZero() || lastSell.Time.After(lastBuy.Time) {
			out = append(out, tk)
		}
	}
	sort.Strings(out)
	return out
}

// busyTrading — есть ли у движка «живая» работа: открытая позиция или
// заявка в работе. Используется ночным пропуском холостых циклов (runTrade):
// без позиций и заявок при закрытой бирже полный Cycle бессмысленен.
func (e *Engine) busyTrading() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, lp := range e.ledger {
		if lp != nil && lp.qty != 0 {
			return true
		}
	}
	for _, p := range e.pending {
		if p != nil && (p.Status == statusWorking || p.Status == statusPartial) {
			return true
		}
	}
	return false
}

// SetModel подключает самообучаемый анализатор (nil — выключен).
