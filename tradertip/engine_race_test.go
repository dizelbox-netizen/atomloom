package main

import (
	"sync"
	"testing"
	"time"

	"tradertip/internal/execution"
)

// TestGateCtxRaceDecideVsWeb — регресс фатального concurrent map read/write:
// торговый цикл пишет в ЖИВУЮ карту e.gateCtx (decide → gateRec), web-цикл
// читает через снимок (applyModelToQuotes → snapshotGateCtx). Без замков
// детектор гонок ловит одновременные запись/чтение одной карты.
func TestGateCtxRaceDecideVsWeb(t *testing.T) {
	e := NewEngine(EngineConfig{MaxShare: 0.5, MinEntryScore: 0.1}, nil, nil, nil, execution.CostModel{}, false)
	now := time.Now()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // «торговый цикл»: записи в карту
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			// Как в decide: записи идут в ЖИВУЮ карту e.gateCtx под замком.
			e.gateMu.Lock()
			gateRec(e.gateCtx, "AFLT", "peak", now, gateCtxWindow)
			gateRec(e.gateCtx, "FLOT", "knife", now, gateCtxWindow)
			e.gateMu.Unlock()
		}
	}()
	go func() { // «web-цикл»: снапшот + чтение
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			snap := e.snapshotGateCtx()
			gateCtxFloat(snap, "AFLT", "peak", now, gateCtxWindow)
		}
	}()
	time.Sleep(200 * time.Millisecond)
	close(stop)
	wg.Wait()
}
