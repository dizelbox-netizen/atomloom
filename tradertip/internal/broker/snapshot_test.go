package broker

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

type fakeAccountOperations struct {
	pf                        *pb.PortfolioResponse
	ps                        *pb.PositionsResponse
	err                       error
	portfolioReads, cashReads int
	accounts                  []string
}

func (f *fakeAccountOperations) GetPortfolio(account string, currency pb.PortfolioRequest_CurrencyRequest) (*investgo.PortfolioResponse, error) {
	f.portfolioReads++
	f.accounts = append(f.accounts, account)
	return &investgo.PortfolioResponse{PortfolioResponse: f.pf}, nil
}
func (f *fakeAccountOperations) GetPositions(account string) (*investgo.PositionsResponse, error) {
	f.cashReads++
	f.accounts = append(f.accounts, account)
	return &investgo.PositionsResponse{PositionsResponse: f.ps}, f.err
}

func TestTinkoffAccountUsesSelectedAccountAndActualRUBLimits(t *testing.T) {
	pf, ps, names := snapshotFixture()
	api := &fakeAccountOperations{pf: pf, ps: ps}
	b := &Tinkoff{accID: "selected", operations: api, byFigi: names}
	s, err := b.AccountSnapshot()
	if err != nil || s.AvailableCash != 1500 || api.portfolioReads != 1 || api.cashReads != 1 {
		t.Fatalf("unexpected SDK reads/snapshot: %+v %v", s, err)
	}
	for _, account := range api.accounts {
		if account != "selected" {
			t.Fatal("selected account ignored")
		}
	}
	bal, err := b.Balance()
	if err != nil || bal != 1500 || api.portfolioReads != 1 {
		t.Fatalf("Balance is still portfolio currency value: %v %v", bal, err)
	}
	api.err = errors.New("cash limits unavailable")
	if _, err := b.AccountSnapshot(); err == nil {
		t.Fatal("partial snapshot published")
	}
	if _, err := b.Balance(); err == nil {
		t.Fatal("cash failure replaced by zero success")
	}
	// Only a verified reduction skips cash/quote requirements. These tests call
	// the adapter preflight, never Buy/Sell or a real order service.
	reads := api.cashReads
	if err := checkCapitalWithBroker(&reductionReadBroker{Tinkoff: b}, 10000, "SBER", 5, 100, false); err != nil || api.cashReads != reads {
		t.Fatalf("verified LIVE reduction blocked by cash outage: %v", err)
	}
	if err := b.checkLiveCapital("SBER", 5, 100, true); err == nil {
		t.Fatal("entry bypassed cash outage")
	}
}

func rub(n int64) *pb.MoneyValue { return &pb.MoneyValue{Currency: "rub", Units: n} }

func TestTinkoffRejectsCashLimitsFromAnotherAccount(t *testing.T) {
	pf, ps, names := snapshotFixture()
	ps.AccountId = "other"
	api := &fakeAccountOperations{pf: pf, ps: ps}
	b := &Tinkoff{accID: "selected", operations: api, byFigi: names}
	if amount, err := b.Balance(); err == nil || amount != 0 {
		t.Errorf("foreign account balance exposed: %v %v", amount, err)
	}
	if s, err := b.AccountSnapshot(); err == nil || s.AccountID != "" {
		t.Errorf("foreign cash merged with selected portfolio: %+v %v", s, err)
	}
	ps.AccountId = pf.AccountId
	if s, err := b.AccountSnapshot(); err != nil || s.AccountID != "selected" || s.AvailableCash != 1500 {
		t.Fatalf("matching account rejected: %+v %v", s, err)
	}
}

func snapshotFixture() (*pb.PortfolioResponse, *pb.PositionsResponse, map[string]string) {
	pf := &pb.PortfolioResponse{AccountId: "selected", TotalAmountPortfolio: rub(11000),
		TotalAmountCurrencies: rub(10000), // Includes FX value. This is NOT spendable RUB.
		Positions: []*pb.PortfolioPosition{{Figi: "A", InstrumentType: "share", Quantity: &pb.Quotation{Units: 10},
			AveragePositionPrice: rub(90), CurrentPrice: rub(100)}}}
	ps := &pb.PositionsResponse{Money: []*pb.MoneyValue{rub(2000), {Currency: "usd", Units: 100}},
		Blocked: []*pb.MoneyValue{rub(500)}, Securities: []*pb.PositionsSecurities{{Figi: "A", Balance: 7, Blocked: 3}}}
	return pf, ps, map[string]string{"A": "SBER"}
}

func TestAccountSnapshotSeparatesEquityRUBAndReservations(t *testing.T) {
	pf, ps, names := snapshotFixture()
	s, err := decodeAccountSnapshot(pf, ps, "selected", names, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if s.Cash != 2000 || s.AvailableCash != 1500 || s.BlockedCash != 500 || s.Equity != 11000 || s.AccountID != "selected" {
		t.Fatalf("FX value, account or reserves misclassified: %+v", s)
	}
	if s.Spendable(300, 0, 0) != 1500 || s.Spendable(700, 0, 0) != 1300 {
		t.Fatal("overlapping local and broker reservations double-counted or ignored")
	}
	if s.Positions[0].Qty != 10 {
		t.Fatal("blocked shares were lost")
	}
}

func TestAccountSnapshotReconcilesCurrentRUBShareValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*pb.PortfolioResponse, *pb.PositionsResponse)
		ok   bool
	}{
		{"long uses current price", nil, true},
		{"short reduces total equity", func(p *pb.PortfolioResponse, s *pb.PositionsResponse) {
			p.Positions[0].Quantity.Units = -10
			s.Securities[0].Balance, s.Securities[0].Blocked = -10, 0
			p.TotalAmountPortfolio = rub(1000)
		}, true},
		{"missing price", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].CurrentPrice = nil }, false},
		{"foreign price", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].CurrentPrice.Currency = "usd" }, false},
		{"foreign cash despite matching total", func(_ *pb.PortfolioResponse, s *pb.PositionsResponse) {
			s.Money = append(s.Money, &pb.MoneyValue{Currency: "usd", Units: 1})
		}, false},
		{"unexplained total", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.TotalAmountPortfolio = rub(3001) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pf, ps, names := snapshotFixture()
			ps.Money = ps.Money[:1]
			pf.TotalAmountPortfolio = rub(3000) // 2,000 cash + 10 shares at their current price (100).
			if tc.edit != nil {
				tc.edit(pf, ps)
			}
			s, err := decodeAccountSnapshot(pf, ps, "selected", names, time.Now())
			if err != nil || s.ReconcileMarkedEquity() != tc.ok || (s.MarketPricesRUB["SBER"] == 100) != tc.ok {
				t.Fatalf("market valuation: %+v %v", s, err)
			}
			if s.AvailableCash != 1500 || s.Positions[0].AvgPrice != 90 {
				t.Fatalf("market price availability changed the account's spendable cash or cost basis: %+v", s)
			}
		})
	}
}

func TestAccountSnapshotRejectsIncompleteAndConflictingResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*pb.PortfolioResponse, *pb.PositionsResponse)
	}{
		{"wrong account", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.AccountId = "other" }},
		{"missing equity", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.TotalAmountPortfolio = nil }},
		{"wrong currency", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.TotalAmountPortfolio.Currency = "usd" }},
		{"missing position", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0] = nil }},
		{"missing quantity", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].Quantity = nil }},
		{"fractional share", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].Quantity.Nano = 1 }},
		{"quantity overflow", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].Quantity.Units = math.MaxInt64 }},
		{"unknown holding", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].Figi = "outside" }},
		{"unsupported asset", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].InstrumentType = "bond" }},
		{"duplicate holding", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) {
			p.Positions = append(p.Positions, p.Positions[0])
		}},
		{"missing entry price", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) { p.Positions[0].AveragePositionPrice = nil }},
		{"virtual asset", func(p *pb.PortfolioResponse, _ *pb.PositionsResponse) {
			p.VirtualPositions = []*pb.VirtualPortfolioPosition{{}}
		}},
		{"limits loading", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.LimitsLoadingInProgress = true }},
		{"duplicate cash", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Money = append(p.Money, rub(100)) }},
		{"nil cash", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Money = append(p.Money, nil) }},
		{"malformed money", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Money[0].Nano = -1 }},
		{"negative block", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Blocked[0] = rub(-1) }},
		{"quantity drift", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Securities[0].Balance++ }},
		{"missing security", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Securities = nil }},
		{"extra security", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) {
			p.Securities = append(p.Securities, &pb.PositionsSecurities{Figi: "X", Balance: 1})
		}},
		{"security overflow", func(_ *pb.PortfolioResponse, p *pb.PositionsResponse) { p.Securities[0].Balance = math.MaxInt64 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pf, ps, names := snapshotFixture()
			tc.mutate(pf, ps)
			if _, err := decodeAccountSnapshot(pf, ps, "selected", names, time.Now()); err == nil {
				t.Fatal("incomplete snapshot accepted")
			}
		})
	}
	pf, ps, names := snapshotFixture()
	for _, tc := range []struct {
		at    time.Time
		stale bool
	}{
		{time.Time{}, false},
		{time.Now().Add(-time.Minute), true},
		{time.Now().Add(time.Minute), false},
	} {
		if _, err := decodeAccountSnapshot(pf, ps, "selected", names, tc.at); err == nil ||
			errors.Is(err, ErrAccountSnapshotStale) != tc.stale {
			t.Fatalf("snapshot clock was classified incorrectly: %v, %v", tc.at, err)
		}
	}
	if _, err := decodeAccountSnapshot(pf, ps, "other", names, time.Now().Add(-time.Minute)); err == nil ||
		errors.Is(err, ErrAccountSnapshotStale) {
		t.Fatal("wrong account classified as a temporary stale snapshot")
	}
	if _, err := decodeAccountSnapshot(nil, ps, "selected", names, time.Now()); err == nil {
		t.Fatal("nil portfolio accepted")
	}
	if _, err := decodeAccountSnapshot(pf, nil, "selected", names, time.Now()); err == nil {
		t.Fatal("nil limits accepted")
	}
}

func TestAccountSnapshotShortsAndZeroRUB(t *testing.T) {
	pf, ps, names := snapshotFixture()
	pf.Positions[0].Quantity.Units, ps.Securities[0].Balance, ps.Securities[0].Blocked = -10, -10, 0
	ps.Money = []*pb.MoneyValue{{Currency: "usd", Units: 100}}
	ps.Blocked = nil
	s, err := decodeAccountSnapshot(pf, ps, "selected", names, time.Now())
	if err != nil || s.Positions[0].Qty != -10 || s.AvailableCash != 0 {
		t.Fatalf("short or FX treated as RUB: %+v %v", s, err)
	}
}

func TestShortCollateralCountsEachPositionOnce(t *testing.T) {
	ps := []Position{{Ticker: "A", Qty: -10, AvgPrice: 100}, {Ticker: "B", Qty: -20, AvgPrice: 100}, {Ticker: "L", Qty: 200, AvgPrice: 100}}
	for i := 0; i < 2; i++ {
		n, m := ShortCollateral(ps, map[string]float64{"A": 110, "B": 90}, 2)
		if n != 3100 || m != 1550 {
			t.Fatalf("short margin accumulated twice: %v / %v", n, m)
		}
		ps[0], ps[1] = ps[1], ps[0]
	}
	_, m := ShortCollateral(ps, nil, math.NaN())
	if m != 3000 {
		t.Fatal("invalid leverage did not fail conservatively")
	}
}

func TestSnapshotValidationRejectsInvalidFinancialFields(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		s := AccountSnapshot{RetrievedAt: time.Now(), Equity: v}
		if s.Validate(time.Now()) == nil {
			t.Fatal("nonfinite equity accepted")
		}
	}
	var disconnected *Tinkoff
	for _, b := range []Broker{nil, disconnected, &Tinkoff{}, &Tinkoff{sandbox: true}} {
		if _, err := ReadAccountSnapshot(b); err == nil {
			t.Fatal("disconnected broker returned a snapshot")
		}
	}
}

func (f *fakeAccountOperations) GetPortfolioContext(ctx context.Context, account string, currency pb.PortfolioRequest_CurrencyRequest) (*investgo.PortfolioResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.GetPortfolio(account, currency)
}
func (f *fakeAccountOperations) GetPositionsContext(ctx context.Context, account string) (*investgo.PositionsResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.GetPositions(account)
}
