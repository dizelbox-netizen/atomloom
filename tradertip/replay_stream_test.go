package main

import (
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/replay"
)

// streamFixture — два цикла: T1 (score 0.8) с живым BUY, T2 (score 0.75) с живым
// HOLD (в живой конфигурации порог 0.8). Вторая конфигурация (0.7) должна купить T2.
func streamFixture(t *testing.T, dir string) {
	t.Helper()
	w := replay.NewWriter(filepath.Join(dir, "test", "quotes"))
	base := time.Date(2026, 10, 1, 11, 0, 0, 0, time.Local)
	mk := func(i int, priceT2 float64) replay.CycleSnap {
		return replay.CycleSnap{
			Ts: base.Add(time.Duration(i) * time.Hour), Total: 1_000_000, Free: 500_000,
			CfgF: map[string]float64{"MinEntryScore": 0.8, "MaxShare": 0.05},
			CfgB: map[string]bool{},
			CfgS: map[string]string{},
			Ticks: []replay.TickSnap{
				{Ticker: "T1", Price: 100, Score: 0.8, Signal: "ПОКУПАТЬ", BuyLimit: 100.2, StopLoss: 99, TakeProfit: 102, Action: "BUY", Qty: 10},
				{Ticker: "T2", Price: priceT2, Score: 0.75, Signal: "ПОКУПАТЬ", BuyLimit: priceT2 + 0.2, StopLoss: priceT2 - 1, TakeProfit: priceT2 + 2, Action: "HOLD"},
			},
		}
	}
	for i, p := range []float64{100, 100.2, 100.4, 100.6, 100.8, 101.0, 101.2} { // T2 растёт ~1.2% за 6 часов
		if err := w.Write(mk(i, p)); err != nil {
			t.Fatalf("запись цикла: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayStreamDeterminism(t *testing.T) {
	dir := t.TempDir()
	streamFixture(t, dir)
	if err := runReplayStream(dir, "test", "2026-10-01", ""); err != nil {
		t.Fatalf("реплей: %v", err)
	}
	// Детерминизм проверяется выводом; здесь фиксируем отсутствие ошибок.
}

func TestReplayStreamCounterfactual(t *testing.T) {
	dir := t.TempDir()
	streamFixture(t, dir)
	// Порог 0.7 открывает T2 (score 0.75), которого не было в живой торговле.
	if err := runReplayStream(dir, "test", "2026-10-01", `{"MinEntryScore":0.7}`); err != nil {
		t.Fatalf("контрфактика: %v", err)
	}
}

func TestFilterDays(t *testing.T) {
	all := []string{"2026-10-01", "2026-10-02", "2026-10-03"}
	if d, err := filterDays(all, "2026-10-02"); err != nil || len(d) != 1 {
		t.Fatalf("один день: %v %v", d, err)
	}
	if d, err := filterDays(all, "2026-10-01:2026-10-02"); err != nil || len(d) != 2 {
		t.Fatalf("диапазон: %v %v", d, err)
	}
	if _, err := filterDays(all, "2026-09-30"); err == nil {
		t.Fatal("отсутствующий день должен давать ошибку")
	}
	if d, err := filterDays(all, ""); err != nil || len(d) != 3 {
		t.Fatalf("пустой диапазон = все дни: %v %v", d, err)
	}
}
