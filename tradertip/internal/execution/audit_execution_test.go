package execution

// Файл audit_execution_test.go — Фаза 3 аудита: МОДЕЛЬ ИЗДЕРЖЕК (internal/execution)
// против независимой ре-деривации на решётке входов (допуск 1e-9). Это база
// измерения «edge» по ТЗ аудита: средняя будущая доходность против CostModel,
// поэтому сверяется отдельно и жёстко.
//
// Тесты не ходят в сеть — чистая арифметика.

import (
	"math"
	"testing"
)

func refFillPrice(c CostModel, price float64, isBuy bool) float64 {
	factor := c.SpreadPct + c.SlippagePct
	if isBuy {
		return price * (1 + factor)
	}
	return price * (1 - factor)
}

func refRound(v float64) float64 { return math.Round(v*100) / 100 }

func TestAuditCostModelGrid(t *testing.T) {
	for _, comm := range []float64{0, 0.0005, 0.001} {
		for _, spread := range []float64{0, 0.0005, 0.002} {
			for _, slip := range []float64{0, 0.0005, 0.001} {
				m := CostModel{CommissionPct: comm, SpreadPct: spread, SlippagePct: slip}
				for _, price := range []float64{0.01, 0.5, 57.25, 3499.9} {
					for _, isBuy := range []bool{true, false} {
						// FillPrice.
						wantF := refFillPrice(m, price, isBuy)
						if got := m.FillPrice(price, isBuy); math.Abs(got-wantF) > 1e-9*math.Max(1, math.Abs(wantF)) {
							t.Errorf("FillPrice(price=%.3g buy=%v): got=%.12g want=%.12g", price, isBuy, got, wantF)
						}
						// Commission.
						wantC := price * comm
						if got := m.Commission(price); math.Abs(got-wantC) > 1e-9*math.Max(1, math.Abs(wantC)) {
							t.Errorf("Commission(%.3g): got=%.12g want=%.12g", price, got, wantC)
						}
						// TotalCost: филл по спреду+скольжению, комиссия от суммы филла.
						for _, shares := range []int{1, 10, 137} {
							wantFill := refFillPrice(m, price, isBuy)
							wantComm := wantFill * float64(shares) * comm
							fill, total := m.TotalCost(price, shares, isBuy)
							if math.Abs(fill-wantFill) > 1e-9*math.Max(1, math.Abs(wantFill)) ||
								math.Abs(total-wantComm) > 1e-9*math.Max(1, math.Abs(wantComm)) {
								t.Errorf("TotalCost(price=%.3g sh=%d buy=%v): fill got=%.12g want=%.12g; comm got=%.12g want=%.12g",
									price, shares, isBuy, fill, wantFill, total, wantComm)
							}
						}
					}
				}
			}
		}
	}
}

func TestAuditRoundReference(t *testing.T) {
	for _, v := range []float64{0, 0.001, 0.044, 0.045, 0.049, 57.255, -1.005, 7.999} {
		want := refRound(v)
		if got := Round(v); got != want {
			t.Errorf("Round(%.9g): got=%.9g want=%.9g", v, got, want)
		}
	}
}
