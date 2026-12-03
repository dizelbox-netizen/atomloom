package portfolio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

// State is the complete checkpoint. One writer owns an instance. A repeated
// session is idempotent; changed data for an already consumed session is an error.
type State struct {
	Version     string                `json:"version"`
	Config      Config                `json:"config"`
	Instruments map[string]Instrument `json:"instruments"`
	Cash        Money                 `json:"cash"`
	Peak        Money                 `json:"peak"`
	Positions   map[string]Position   `json:"positions"`
	History     map[string][]Bar      `json:"history"`
	Pending     []Intent              `json:"pending"`
	Fills       []Fill                `json:"fills"`
	Trades      []Trade               `json:"trades"`
	Curve       []Point               `json:"curve"`
	Decisions   []Decision            `json:"decisions"`
	LastDay     string                `json:"last_day"`
	LastDigest  string                `json:"last_digest"`
	Halt        string                `json:"halt,omitempty"`
}

func New(c Config, instruments map[string]Instrument) (*State, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if len(instruments) == 0 {
		return nil, fmt.Errorf("empty instrument universe")
	}
	copyInst := make(map[string]Instrument, len(instruments))
	for t, i := range instruments {
		if t == "" || i.Lot < 1 || i.Lot > 1000000 || i.Sector == "" {
			return nil, fmt.Errorf("invalid lot/sector for %s", t)
		}
		for _, d := range []string{i.From, i.Until} {
			if d != "" {
				if _, err := time.Parse("2006-01-02", d); err != nil {
					return nil, err
				}
			}
		}
		if i.From != "" && i.Until != "" && i.From > i.Until {
			return nil, fmt.Errorf("invalid listing dates")
		}
		copyInst[t] = i
	}
	return &State{Version: Version, Config: c, Instruments: copyInst, Cash: RUB(c.Capital), Peak: RUB(c.Capital), Positions: map[string]Position{}, History: map[string][]Bar{}}, nil
}

func keys[T any](m map[string]T) []string {
	k := make([]string, 0, len(m))
	for t := range m {
		k = append(k, t)
	}
	sort.Strings(k)
	return k
}
func (s *State) equity() Money {
	v := s.Cash
	for _, p := range s.Positions {
		v += p.Mark * Money(p.Shares)
	}
	return v
}
func (s *State) drawdownHalt(eq Money) {
	if eq > s.Peak {
		s.Peak = eq
	}
	if eq <= Money(float64(s.Peak)*(1-s.Config.MaxDrawdown)) {
		s.Halt = "equity drawdown limit: explicit review required"
	}
}

func (s *State) Step(day string, bars map[string]Bar) error {
	if s.Version != Version {
		return fmt.Errorf("incompatible state version")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return err
	}
	if len(bars) == 0 {
		return fmt.Errorf("empty session")
	}
	for t, b := range bars {
		if _, ok := s.Instruments[t]; !ok {
			return fmt.Errorf("unknown instrument %s", t)
		}
		if b.Day != day {
			return fmt.Errorf("mixed session dates")
		}
		if err := b.Validate(); err != nil {
			return fmt.Errorf("%s %s: %w", day, t, err)
		}
	}
	raw, _ := json.Marshal(bars)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if day == s.LastDay {
		if hash == s.LastDigest {
			return nil
		}
		return fmt.Errorf("consumed session was revised: %s", day)
	}
	if day < s.LastDay {
		return fmt.Errorf("out-of-order session")
	}
	startEquity := s.equity()
	// Mark all available holdings at the open before reserving capital for entries.
	missing := false
	for t, p := range s.Positions {
		if b, ok := bars[t]; ok {
			p.Mark = RUB(b.Open)
			s.Positions[t] = p
		} else {
			missing = true
		}
	}
	openEquity := s.equity()
	s.drawdownHalt(openEquity)
	dailyHalt := openEquity <= Money(float64(startEquity)*(1-s.Config.DailyLoss))
	closedAtOpen := map[string]bool{}
	// Gap stops and previously scheduled strategy exits execute first at the open.
	for _, t := range keys(s.Positions) {
		p := s.Positions[t]
		b, ok := bars[t]
		if !ok {
			continue
		}
		if RUB(b.Open) <= p.Stop {
			s.sell(t, b.Open, day, "stop_gap")
			closedAtOpen[t] = true
		}
	}
	for _, in := range s.Pending {
		if in.Buy {
			continue
		}
		if b, ok := bars[in.Ticker]; ok {
			if _, held := s.Positions[in.Ticker]; held {
				s.sell(in.Ticker, b.Open, day, in.Reason)
				closedAtOpen[in.Ticker] = true
			}
		}
	}
	s.drawdownHalt(s.equity())
	if s.equity() <= Money(float64(startEquity)*(1-s.Config.DailyLoss)) {
		dailyHalt = true
	}
	if !dailyHalt && !missing && s.Halt == "" {
		for _, in := range s.Pending {
			if !in.Buy || closedAtOpen[in.Ticker] {
				continue
			}
			b, ok := bars[in.Ticker]
			if !ok {
				continue
			}
			d, _ := time.Parse("2006-01-02", day)
			signal, _ := time.Parse("2006-01-02", in.SignalDay)
			if !d.After(signal) || d.Sub(signal) > 7*24*time.Hour {
				continue
			}
			s.buy(in, b.Open, day)
		}
	}
	s.Pending = nil
	// Intrabar protection follows all open executions. Stops are frozen from
	// yesterday: today's high/close cannot improve a stop used earlier today.
	for _, t := range keys(s.Positions) {
		p := s.Positions[t]
		b, ok := bars[t]
		if !ok {
			continue
		}
		if RUB(b.Low) <= p.Stop {
			s.sell(t, math.Min(b.Open, p.Stop.Rubles()), day, "stop")
			continue
		}
		p.Mark = RUB(b.Close)
		s.Positions[t] = p
	}
	eq := s.equity()
	s.drawdownHalt(eq)
	if eq <= Money(float64(startEquity)*(1-s.Config.DailyLoss)) {
		dailyHalt = true
	}
	for t, b := range bars {
		h := append(s.History[t], b)
		if len(h) > 300 {
			h = h[len(h)-300:]
		}
		s.History[t] = h
	}
	s.Decisions = nil
	var candidates []Intent
	for _, t := range keys(bars) {
		h := s.History[t]
		inst := s.Instruments[t]
		_, held := s.Positions[t]
		r := decide(s.Config, h, held)
		d := Decision{Ticker: t, AsOf: day, Action: "HOLD", Reason: "no setup", ValidFor: "next observed session"}
		if r.exit && held {
			s.Pending = append(s.Pending, Intent{Ticker: t, SignalDay: day, Reason: "strategy_exit"})
			d.Action = "EXIT"
			d.Reason = "strategy exit rule"
		}
		if r.veto != "" {
			d.Action = "NO_BUY"
			d.Reason = r.veto
		}
		if (inst.From != "" && day < inst.From) || (inst.Until != "" && day >= inst.Until) {
			r.buy = false
			d.Action = "NO_BUY"
			d.Reason = "outside instrument availability"
		}
		if s.Config.Start != "" && day < s.Config.Start {
			r.buy = false
			d.Action = "NO_BUY"
			d.Reason = "history warmup"
		}
		if s.Halt != "" || dailyHalt || missing {
			r.buy = false
			d.Action = "NO_BUY"
			d.Reason = "risk halt or missing held instrument"
		}
		if s.Config.Strategy == "momentum" && s.LastDay != "" && day[:7] == s.LastDay[:7] {
			r.buy = false
		}
		if r.buy && !held {
			candidates = append(candidates, Intent{Ticker: t, Buy: true, SignalDay: day, StopDistance: r.distance, Score: r.score, Reason: s.Config.Strategy})
			d.Action = "BUY_CANDIDATE"
			d.Reason = s.Config.Strategy
		}
		// Trail only after the bar closes; activation starts next session.
		if p, ok := s.Positions[t]; ok && r.distance > 0 {
			next := RUB(bars[t].Close - r.distance)
			if next > p.Stop {
				p.Stop = next
				s.Positions[t] = p
			}
		}
		s.Decisions = append(s.Decisions, d)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score == candidates[j].Score {
			return candidates[i].Ticker < candidates[j].Ticker
		}
		return candidates[i].Score > candidates[j].Score
	})
	if s.Config.Strategy == "momentum" && len(candidates) > 5 {
		candidates = candidates[:5]
	}
	s.Pending = append(s.Pending, candidates...)
	if s.Config.Start == "" || day >= s.Config.Start {
		halt := s.Halt
		if dailyHalt && halt == "" {
			halt = "daily loss: no new entries this session"
		}
		if missing && halt == "" {
			halt = "missing held instrument: valuation stale"
		}
		s.Curve = append(s.Curve, Point{Day: day, Equity: eq.Rubles(), Exposure: (eq - s.Cash).Rubles(), Halt: halt})
	}
	s.LastDay, s.LastDigest = day, hash
	return nil
}

func (s *State) fee(notional Money) Money {
	return Money(math.Ceil(float64(notional) * s.Config.Commission))
}
func (s *State) buy(in Intent, open float64, day string) {
	if _, ok := s.Positions[in.Ticker]; ok || len(s.Positions) >= s.Config.MaxPositions {
		return
	}
	inst := s.Instruments[in.Ticker]
	if (inst.From != "" && day < inst.From) || (inst.Until != "" && day >= inst.Until) {
		return
	}
	price := RUB(open * (1 + s.Config.Slippage))
	stop := RUB(price.Rubles() - in.StopDistance)
	if stop <= 0 || stop >= price {
		return
	}
	eq := s.equity().Rubles()
	riskUsed, sector := 0., 0.
	for t, p := range s.Positions {
		riskUsed += math.Max(0, (p.Mark-p.Stop).Rubles())*float64(p.Shares) + (p.Mark.Rubles()+p.Stop.Rubles())*float64(p.Shares)*(s.Config.Commission+s.Config.Slippage)
		if s.Instruments[t].Sector == inst.Sector {
			sector += p.Mark.Rubles() * float64(p.Shares)
		}
	}
	unitRisk := (price - stop).Rubles() + (price.Rubles()+stop.Rubles())*(s.Config.Commission+s.Config.Slippage)
	riskBudget := math.Min(eq*s.Config.RiskPerTrade, eq*s.Config.PortfolioRisk-riskUsed)
	nominal := math.Min(eq*s.Config.MaxWeight, eq*s.Config.MaxSector-sector)
	qty := math.Min(riskBudget/unitRisk, nominal/price.Rubles())
	qty = math.Min(qty, s.Cash.Rubles()/(price.Rubles()*(1+s.Config.Commission)))
	if h := s.History[in.Ticker]; len(h) >= 201 {
		_, _, _, vol := indicators(h)
		qty = math.Min(qty, vol*s.Config.MaxParticipation)
	} else {
		return
	}
	n := int(math.Floor(qty/float64(inst.Lot))) * inst.Lot
	if n <= 0 || n > 1000000000 {
		return
	}
	notional := price * Money(n)
	fee := s.fee(notional)
	if notional+fee > s.Cash {
		return
	}
	s.Cash -= notional + fee
	s.Positions[in.Ticker] = Position{Shares: n, Entry: price, Fee: fee, Stop: stop, Mark: RUB(open), Day: day}
	s.Fills = append(s.Fills, Fill{ID: day + ":" + in.Ticker + ":buy", Ticker: in.Ticker, Day: day, Buy: true, Shares: n, Price: price, Fee: fee, Reason: in.Reason})
}

func (s *State) sell(ticker string, raw float64, day, reason string) {
	p := s.Positions[ticker]
	price := RUB(raw * (1 - s.Config.Slippage))
	notional := price * Money(p.Shares)
	fee := s.fee(notional)
	s.Cash += notional - fee
	s.Fills = append(s.Fills, Fill{ID: day + ":" + ticker + ":sell", Ticker: ticker, Day: day, Shares: p.Shares, Price: price, Fee: fee, Reason: reason})
	s.Trades = append(s.Trades, Trade{Ticker: ticker, EntryDay: p.Day, ExitDay: day, Net: (price-p.Entry)*Money(p.Shares) - p.Fee - fee, Fees: p.Fee + fee, Reason: reason})
	delete(s.Positions, ticker)
}
