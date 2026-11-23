package main

// Фаза 4 (07.10.2026): A/B-реплей режимозависимого размера позиции.
// Гипотеза атрибуции: «смена режима» — крупнейшая статья убытков (240 сделок,
// −111k ₽). Вместо порогов входа — режимозависимый размер: режим бумаги на баре
// входа отличается от режима 30 баров назад → размер ×RegimeSizeScale.
// Прогон: одна и та же корзина на одних данных дважды — без масштаба и с ним
// (--regime-ab=0.5). Честный вывод в CLAUDE.md по фактическим цифрам.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// runRegimeABCLI — A/B: базовая корзина против той же с режимозависимым размером.
func runRegimeABCLI(days, top int, scale float64) {
	if err := requireBasketResearchDeclaration(); err != nil {
		fmt.Println(err)
		return
	}
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil || len(stocks) == 0 {
		log.Fatalf("[regime-ab] config.json не читается или пуст")
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join("data", "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		_ = json.Unmarshal(b, &lm)
		for tk, m := range lm {
			lots[tk] = m.Lot
		}
	}
	type loaded struct {
		ticker string
		lot    int
		cs     []moex.Candle
		turn   float64
	}
	var uni []loaded
	for _, s := range stocks {
		minutes := parseRawMinutes(s.Ticker, days+3)
		if len(minutes) < 500 {
			continue
		}
		cs := aggregate5mBars(minutes)
		turn := 0.0
		for _, c := range cs {
			turn += float64(c.Volume) * c.Close
		}
		uni = append(uni, loaded{s.Ticker, lots[s.Ticker], cs, turn})
	}
	if len(uni) == 0 {
		log.Fatalf("[regime-ab] нет данных raw за %d дней", days)
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].turn > uni[j].turn })
	if len(uni) > top {
		uni = uni[:top]
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.cs, IntervalMinutes: 5, WarmupBars: 240})
	}
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	base := gridParamsOf(gridBaseCombo())
	base.Signals = precomputeBasketResearchSignals(ind, bsp, base)
	pa := base
	pa.RegimeSizeScale = 0
	pb := base
	pb.RegimeSizeScale = scale
	ra := runBasketExperiment(ind, bsp, pa)
	rb := runBasketExperiment(ind, bsp, pb)
	pnlOf := func(r *backtest.BasketResult) float64 { return r.Full.Capital - gridPortfolio }
	fmt.Println("════════ A/B: режимозависимый размер в «смене режима» (фаза 4) ════════")
	fmt.Printf("бумаг %d, дней %d, масштаб смены режима ×%.2f\n", len(bsp), days, scale)
	fmt.Printf("A (без):  сделок %4d, P/L %+.0f ₽, PF %.2f, DD %.2f%%\n",
		ra.Full.Trades, pnlOf(ra), ra.Full.ProfitFactor, ra.Full.MaxDrawdown*100)
	fmt.Printf("B (масштаб): сделок %4d, P/L %+.0f ₽, PF %.2f, DD %.2f%%\n",
		rb.Full.Trades, pnlOf(rb), rb.Full.ProfitFactor, rb.Full.MaxDrawdown*100)
	fmt.Printf("эффект: ΔP/L %+.0f ₽, ΔDD %+.2f п.п.\n", pnlOf(rb)-pnlOf(ra), (rb.Full.MaxDrawdown-ra.Full.MaxDrawdown)*100)
}
