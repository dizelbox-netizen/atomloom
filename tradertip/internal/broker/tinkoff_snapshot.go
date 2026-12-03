package broker

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

// Narrow SDK read contract keeps account parsing and failure behavior testable
// without opening a connection or constructing an order service.
type accountOperations interface {
	GetPortfolioContext(context.Context, string, pb.PortfolioRequest_CurrencyRequest) (*investgo.PortfolioResponse, error)
	GetPositionsContext(context.Context, string) (*investgo.PositionsResponse, error)
}

func checkedMoney(m *pb.MoneyValue, currency string) (float64, error) {
	if m == nil || m.Currency != currency || m.Nano <= -1e9 || m.Nano >= 1e9 ||
		(m.Units > 0 && m.Nano < 0) || (m.Units < 0 && m.Nano > 0) {
		return 0, fmt.Errorf("missing or malformed %s amount", currency)
	}
	return moneyToFloat(m, currency), nil
}

func checkedShares(q *pb.Quotation) (int, error) {
	// Stocks are counted in whole shares. Reject truncation and float overflow.
	if q == nil || q.Nano != 0 || q.Units > 1<<53-1 || q.Units < -(1<<53-1) || int64(int(q.Units)) != q.Units {
		return 0, fmt.Errorf("missing, fractional or overflowing share quantity")
	}
	return int(q.Units), nil
}

func portfolioPositions(pf *pb.PortfolioResponse, tickers map[string]string) ([]Position, error) {
	if pf == nil || len(pf.VirtualPositions) != 0 {
		return nil, fmt.Errorf("portfolio missing or contains unsupported virtual positions")
	}
	out := make([]Position, 0, len(pf.Positions))
	seen := map[string]bool{}
	for _, p := range pf.Positions {
		if p == nil || p.Quantity == nil {
			return nil, fmt.Errorf("incomplete portfolio position")
		}
		if p.InstrumentType == "currency" {
			continue // currencies are valued by the broker; only RUB cash is spendable
		}
		qty, err := checkedShares(p.Quantity)
		if err != nil {
			return nil, err
		}
		if qty == 0 {
			continue
		}
		ticker := tickers[p.Figi]
		if ticker == "" || p.InstrumentType != "share" || seen[ticker] {
			return nil, fmt.Errorf("unsupported, duplicate or out-of-universe position; reconciliation required")
		}
		avg, err := checkedMoney(p.AveragePositionPrice, "rub")
		if err != nil || avg <= 0 {
			return nil, fmt.Errorf("position %s has no valid RUB entry price", ticker)
		}
		seen[ticker] = true
		out = append(out, Position{Ticker: ticker, Qty: qty, AvgPrice: avg})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ticker < out[j].Ticker })
	return out, nil
}

func rubCash(ps *pb.PositionsResponse, account string) (cash, blocked float64, err error) {
	if ps == nil || ps.LimitsLoadingInProgress {
		return 0, 0, fmt.Errorf("cash limits unavailable or still loading")
	}
	if ps.AccountId != "" && ps.AccountId != account {
		return 0, 0, fmt.Errorf("cash limits account mismatch")
	}
	for i, list := range [][]*pb.MoneyValue{ps.Money, ps.Blocked} {
		seen := map[string]bool{}
		for _, m := range list {
			if m == nil || m.Currency == "" || seen[m.Currency] {
				return 0, 0, fmt.Errorf("incomplete or duplicate currency balance")
			}
			seen[m.Currency] = true
			v, e := checkedMoney(m, m.Currency)
			if e != nil || (i == 1 && v < 0) {
				return 0, 0, fmt.Errorf("invalid currency balance")
			}
			if m.Currency == "rub" {
				if i == 0 {
					cash = v
				} else {
					blocked = v
				}
			}
		}
	}
	return cash, blocked, nil
}

// The SDK v1.40.1 describes Securities.Balance as UNBLOCKED quantity. A sell
// reservation must be added back before comparing with Portfolio.Quantity.
func matchPositions(pf *pb.PortfolioResponse, ps *pb.PositionsResponse) error {
	if len(ps.Futures) != 0 || len(ps.Options) != 0 {
		return fmt.Errorf("unsupported derivatives in account")
	}
	want := map[string]int64{}
	for _, p := range pf.Positions {
		if p.InstrumentType != "currency" && p.Quantity.Units != 0 {
			want[p.Figi] = p.Quantity.Units
		}
	}
	seen := map[string]bool{}
	for _, p := range ps.Securities {
		if p == nil || p.Figi == "" || seen[p.Figi] || p.Blocked < 0 ||
			p.Balance > math.MaxInt64-p.Blocked {
			return fmt.Errorf("invalid security balance")
		}
		seen[p.Figi] = true
		if want[p.Figi] != p.Balance+p.Blocked {
			return fmt.Errorf("portfolio and position quantities differ; retry after reconciliation")
		}
		delete(want, p.Figi)
	}
	if len(want) != 0 {
		return fmt.Errorf("portfolio positions missing from cash-limits response")
	}
	return nil
}

func portfolioMarketPrices(pf *pb.PortfolioResponse, ps *pb.PositionsResponse, tickers map[string]string) map[string]float64 {
	for _, amounts := range [][]*pb.MoneyValue{ps.Money, ps.Blocked} {
		for _, amount := range amounts {
			if amount.Currency != "rub" && (amount.Units != 0 || amount.Nano != 0) {
				return nil
			}
		}
	}
	prices := make(map[string]float64)
	for _, position := range pf.Positions {
		if position.InstrumentType == "currency" || position.Quantity.Units == 0 {
			continue
		}
		price, err := checkedMoney(position.CurrentPrice, "rub")
		if err != nil || price <= 0 {
			return nil
		}
		prices[tickers[position.Figi]] = price
	}
	return prices
}

func decodeAccountSnapshot(pf *pb.PortfolioResponse, ps *pb.PositionsResponse, account string, tickers map[string]string, started time.Time) (AccountSnapshot, error) {
	s := AccountSnapshot{AccountID: account, RetrievedAt: started, Valuation: "broker_market"}
	if pf == nil || account == "" || pf.AccountId != account {
		return AccountSnapshot{}, fmt.Errorf("portfolio account mismatch or missing response")
	}
	var err error
	if s.Positions, err = portfolioPositions(pf, tickers); err != nil {
		return AccountSnapshot{}, err
	}
	if s.Equity, err = checkedMoney(pf.TotalAmountPortfolio, "rub"); err != nil {
		return AccountSnapshot{}, err
	}
	if s.Cash, s.BlockedCash, err = rubCash(ps, account); err != nil {
		return AccountSnapshot{}, err
	}
	if err = matchPositions(pf, ps); err != nil {
		return AccountSnapshot{}, err
	}
	s.AvailableCash = math.Max(0, s.Cash-s.BlockedCash)
	if err = s.Validate(time.Now()); err != nil {
		return AccountSnapshot{}, err
	}
	s.MarketPricesRUB = portfolioMarketPrices(pf, ps, tickers)
	if !s.ReconcileMarkedEquity() {
		s.MarketPricesRUB = nil
	}
	return s, nil
}

func (t *Tinkoff) cashPositions() (*investgo.PositionsResponse, error) {
	return t.cashPositionsContext(context.Background())
}

func (t *Tinkoff) AccountSnapshot() (AccountSnapshot, error) {
	return t.AccountSnapshotContext(context.Background())
}
