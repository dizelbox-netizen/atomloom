package execution

import "testing"

func TestFillPriceBuyWorseThanMarket(t *testing.T) {
	m := CostModel{CommissionPct: 0.0005, SpreadPct: 0.001, SlippagePct: 0.0005}
	buy := m.FillPrice(100, true)
	sell := m.FillPrice(100, false)
	// Покупка дороже рынка, продажа дешевле.
	if !(buy > 100 && sell < 100) {
		t.Fatalf("покупка должна быть дороже рынка, продажа дешевле: buy=%.4f sell=%.4f", buy, sell)
	}
	// Симметрия: смещения цены по модулю равны (половина спреда).
	if !approx(buy-100, 100-sell, 1e-9) {
		t.Fatalf("смещение несимметрично: buy-100=%.6f 100-sell=%.6f", buy-100, 100-sell)
	}
}

func TestZeroCostNoChange(t *testing.T) {
	m := CostModel{}
	if m.FillPrice(100, true) != 100 || m.FillPrice(100, false) != 100 {
		t.Fatal("при нулевых издержках цена не должна меняться")
	}
	if m.Commission(1000) != 0 {
		t.Fatal("при нулевой комиссии комиссия = 0")
	}
}

func TestTotalCost(t *testing.T) {
	m := CostModel{CommissionPct: 0.001, SpreadPct: 0, SlippagePct: 0}
	fill, comm := m.TotalCost(100, 10, true)
	if fill != 100 || comm != 1 { // комиссия 0.1% от 1000 = 1
		t.Fatalf("неверные издержки: fill=%.2f comm=%.2f", fill, comm)
	}
}

func approx(a, b, eps float64) bool { d := a - b; return d < eps && d > -eps }
