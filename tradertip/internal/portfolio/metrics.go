package portfolio

import (
	"math"
	"time"
)

type Metrics struct {
	Return             float64  `json:"return"`
	MaxDrawdown        float64  `json:"max_drawdown"`
	Trades             int      `json:"trades"`
	WinRate            float64  `json:"win_rate"`
	ProfitFactor       *float64 `json:"profit_factor"`
	Realized           float64  `json:"realized"`
	Unrealized         float64  `json:"unrealized"`
	Fees               float64  `json:"fees"`
	FinalEquity        float64  `json:"final_equity"`
	CashScenarioReturn float64  `json:"cash_scenario_return"`
	CashScenarioAnnual float64  `json:"cash_scenario_annual"`
	// A scenario is not the historical money-market total-return benchmark.
	Status string `json:"status"`
}

func (s *State) Metrics(cashAnnual float64) Metrics {
	m := Metrics{FinalEquity: s.equity().Rubles(), Trades: len(s.Trades), Status: "research_only", CashScenarioAnnual: cashAnnual}
	m.Return = m.FinalEquity/s.Config.Capital - 1
	peak := s.Config.Capital
	for _, p := range s.Curve {
		peak = math.Max(peak, p.Equity)
		m.MaxDrawdown = math.Max(m.MaxDrawdown, 1-p.Equity/peak)
	}
	wins, profits, losses := 0, 0., 0.
	for _, t := range s.Trades {
		p := t.Net.Rubles()
		m.Realized += p
		if p > 0 {
			wins++
			profits += p
		} else {
			losses -= p
		}
	}
	if len(s.Trades) > 0 {
		m.WinRate = float64(wins) / float64(len(s.Trades))
	}
	if losses > 0 {
		x := profits / losses
		m.ProfitFactor = &x
	}
	for _, f := range s.Fills {
		m.Fees += f.Fee.Rubles()
	}
	for _, p := range s.Positions {
		m.Unrealized += (p.Mark-p.Entry).Rubles()*float64(p.Shares) - p.Fee.Rubles()
	}
	if len(s.Curve) > 1 {
		a, _ := time.Parse("2006-01-02", s.Curve[0].Day)
		b, _ := time.Parse("2006-01-02", s.Curve[len(s.Curve)-1].Day)
		m.CashScenarioReturn = math.Pow(1+cashAnnual, b.Sub(a).Hours()/24/365.25) - 1
	}
	return m
}
