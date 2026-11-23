// Пакет execution — блок проскальзывания и исполнения. Учитывает комиссии,
// спред и проскальзывание, чтобы стратегия, прибыльная «на бумаге», не уходила
// в минус в реальной торговле. Использует лимитные заявки (меньше проскальзывания).
package execution

import "math"

// CostModel — модель издержек исполнения (доли от цены/объёма).
type CostModel struct {
	CommissionPct float64 // комиссия брокера, доля от суммы сделки (0.0005 => 0.05%)
	SpreadPct     float64 // половина спреда в долях цены (влияет на цену исполнения)
	SlippagePct   float64 // дополнительное проскальзывание в долях цены
}

// Default — умеренная модель издержек для российского рынка.
func Default() CostModel {
	return CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005}
}

// FillPrice возвращает ожидаемую цену исполнения лимитной заявки в худшем случае:
// для покупки цена выше рынка (спред+скольжение), для продажи — ниже.
// При нулевых издержках цена не меняется (совместимость со старым поведением).
func (m CostModel) FillPrice(price float64, isBuy bool) float64 {
	factor := m.SpreadPct + m.SlippagePct
	if isBuy {
		return price * (1 + factor)
	}
	return price * (1 - factor)
}

// Commission — комиссия брокера с суммы сделки.
func (m CostModel) Commission(amount float64) float64 { return amount * m.CommissionPct }

// TotalCost считает полную стоимость сделки: цена исполнения с учётом спреда и
// проскальзывания + комиссия. Возвращает цену исполнения на одну акцию и общие
// издержки сделки в рублях (комиссия).
func (m CostModel) TotalCost(price float64, shares int, isBuy bool) (fillPrice, commission float64) {
	fillPrice = m.FillPrice(price, isBuy)
	commission = m.Commission(fillPrice * float64(shares))
	return
}

// ProjectedExitNet estimates the net result of closing the remaining signed
// quantity. bookedNet includes prior partial exits and all fees already paid.
// exitPrice and exitCommission are estimates for the remaining quantity.
func ProjectedExitNet(qty int, average, bookedNet, exitPrice, exitCommission float64) (net float64, profitable bool) {
	net = bookedNet + (exitPrice-average)*float64(qty) - exitCommission
	return net, qty != 0 && average > 0 && exitPrice > 0 && net > 0 && !math.IsInf(net, 0)
}

// BookCosts decomposes the fill's deviation from the observed midpoint. The
// slippage component is signed and may reflect execution inside the spread.
// Callers validate the quote, quantity, and market clocks separately.
func BookCosts(bid, ask, fillPrice, shares float64, isBuy bool) (spread, slippage float64) {
	spread = shares * (ask - bid) / 2
	if isBuy {
		return spread, shares * (fillPrice - ask)
	}
	return spread, shares * (bid - fillPrice)
}

// Round округляет цену до 2 знаков (рубли и копейки).
func Round(v float64) float64 { return math.Round(v*100) / 100 }
