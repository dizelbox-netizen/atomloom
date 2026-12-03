package backtest

import "testing"

func TestBasketNetForecastRanksTechnicalEntriesAndRejectsUnavailable(t *testing.T) {
	minimum := 0.0
	p := clockParams()
	p.MaxPositions, p.MinForecastNetReturn = 1, &minimum
	tape := clockTape(15)
	a, b := clockStock("A", tape), clockStock("B", tape)
	a.NetForecasts = []BasketNetForecast{{Return: .01, Available: true}, {}, {}}
	b.NetForecasts = []BasketNetForecast{{Return: .02, Available: true}, {}, {}}
	run := func(buy bool) *BasketResult {
		t.Helper()
		ind := &clockControl{Buy: map[int]bool{1: buy}, Sell: map[int]bool{2: true}}
		return clockRun(t, ind, []BasketStock{a, b}, p)
	}
	if r := run(true); len(r.Clock.Orders) != 1 || r.Clock.Orders[0].Ticker != "B" || len(r.Trades) != 1 {
		t.Fatal("forecast did not rank the technical entries or allowed exit to depend on it", r.Clock.Orders, r.ExitExecution)
	}
	if r := run(false); len(r.Clock.Orders) != 0 {
		t.Fatal("return forecast opened a trade without a strategy signal")
	}
	a.NetForecasts[0] = BasketNetForecast{Available: true}
	b.NetForecasts[0] = BasketNetForecast{}
	if r := run(true); len(r.Clock.Orders) != 0 || r.Admission.Rejected["net_return_forecast_below_minimum"] != 1 ||
		r.Admission.Rejected["net_return_forecast_unavailable"] != 1 {
		t.Fatal("zero and missing forecasts did not preserve separate refusals", r.Admission.Rejected)
	}
}
