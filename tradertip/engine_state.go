package main

// Файл engine_state.go — персистентность состояния движка: сохранение и
// восстановление открытых позиций, стопов и «контроля прибыли» между запусками.

import (
	"log"
	"time"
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
	e.mu.Lock()
	defer e.mu.Unlock()
	for t, j := range st.Ledger {
		lp := &ledgerPos{
			qty: j.Qty, opened: j.Opened, avg: j.Avg, entryTime: j.EntryTime,
			realized: j.Realized, commission: j.Commission,
			entryInd: j.EntryInd, entryVol: j.EntryVol,
			entryRegime: j.EntryRegime, entryNews: j.EntryNews,
			entryRvol: j.EntryRvol, entryDrop: j.EntryDrop,
			entryTrendOK: j.EntryTrendOK, entryHTFOK: j.EntryHTFOK, entryHTFDown: j.EntryHTFDown,
			entryStrats: j.EntryStrats, entryStrat: j.EntryStrat,
		}
		// После рестарта короткая позиция может существовать у брокера, но trades.Store
		// содержит только закрытые сделки. В этом случае общий адаптивный контур не
		// может восстановить текущую серию; сохраненное per-account состояние —
		// единственный источник, поэтому разрешаем его восстановление для шортов.
		if e.adStoreLoaded && lp.qty >= 0 {
			continue
		}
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
	debugf("[персистентность] состояние движка восстановлено: позиций %d, стопов %d, защищено от потери после рестарта", len(st.Ledger), len(st.Stops))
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
	for t := range e.scaled {
		st.Scaled = append(st.Scaled, t)
	}
	for t, tm := range e.lastTrade {
		st.LastTrade[t] = tm
	}
	for t, tm := range e.lastLoss {
		st.LastLoss[t] = tm
	}
	for t, lp := range e.ledger {
		st.Ledger[t] = ledgerPosJSON{
			Qty: lp.qty, Opened: lp.opened, Avg: lp.avg, EntryTime: lp.entryTime,
			Realized: lp.realized, Commission: lp.commission,
			EntryInd: lp.entryInd, EntryVol: lp.entryVol,
			EntryRegime: lp.entryRegime, EntryNews: lp.entryNews,
			EntryRvol: lp.entryRvol, EntryDrop: lp.entryDrop,
			EntryTrendOK: lp.entryTrendOK, EntryHTFOK: lp.entryHTFOK, EntryHTFDown: lp.entryHTFDown,
			EntryStrats: lp.entryStrats, EntryStrat: lp.entryStrat,
		}
	}
	if rs := e.rk.State(); !rs.Day.IsZero() {
		st.RiskState = &rs
	}
	if e.ad != nil {
		a := e.ad.stateJSON()
		st.Adaptive = &a
	}
	if err := SaveEngineState(e.statePath, st); err != nil {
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

// SetModel подключает самообучаемый анализатор (nil — выключен).
