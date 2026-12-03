package reconciliation

import (
	"fmt"
	"math/big"
	"time"

	"tradertip/internal/filljournal"
)

type EquityMark struct {
	At     time.Time                 `json:"at"`
	Equity float64                   `json:"equity"`
	Prices map[string]InstrumentMark `json:"prices,omitempty"`
}

type InstrumentMark struct {
	At    time.Time `json:"at"`
	Price string    `json:"price"`
}

// CheckWithValuations checks each supplied mark against the reconciled cash and
// holdings after all operations at its timestamp. Prices are supplied evidence.
func CheckWithValuations(x Export, marks []EquityMark) (Report, error) {
	if err := checkValuationTimes(x, marks); err != nil {
		return Report{}, err
	}
	for _, mark := range marks {
		if !filljournal.Finite(mark.Equity) || mark.Equity <= 0 {
			return Report{}, fmt.Errorf("некорректное значение в ряду капитала")
		}
	}
	return check(x, &valuationReview{from: x.Opening.At, remaining: marks})
}

// BuildValuations runs the same accountant on a time grid and prices read
// from an external archive. The callback runs only for open holdings.
func BuildValuations(x Export, times []time.Time, price func(string, time.Time) (InstrumentMark, bool)) ([]EquityMark, error) {
	if price == nil || len(times) > 200000 {
		return nil, fmt.Errorf("нужен ограниченный ряд времени и источник цен позиций")
	}
	marks := make([]EquityMark, len(times))
	for i, at := range times {
		marks[i].At = at
	}
	if err := checkValuationTimes(x, marks); err != nil {
		return nil, err
	}
	r, err := check(x, &valuationReview{from: x.Opening.At, remaining: marks, price: price})
	if err != nil {
		return nil, err
	}
	if r.Status != "EXPORT_CONSISTENT" {
		return nil, fmt.Errorf("исполнения, комиссии, деньги или позиции в отчёте не сходятся")
	}
	return marks, nil
}

func checkValuationTimes(x Export, marks []EquityMark) error {
	if len(marks) < 2 || len(marks) > 200000 || !marks[0].At.Equal(x.Opening.At) || !marks[len(marks)-1].At.Equal(x.Closing.At) {
		return fmt.Errorf("оценки капитала должны покрывать границы денежного журнала")
	}
	for i := 1; i < len(marks); i++ {
		if !marks[i].At.After(marks[i-1].At) {
			return fmt.Errorf("некорректное время в ряду капитала")
		}
	}
	for _, op := range x.Operations {
		if op.At.Equal(x.Opening.At) {
			return fmt.Errorf("первая оценка капитала должна предшествовать операциям")
		}
	}
	return nil
}

type valuationReview struct {
	from      time.Time
	remaining []EquityMark
	price     func(string, time.Time) (InstrumentMark, bool)
}

func (v *valuationReview) verifyBefore(until time.Time, cash *big.Rat, positions map[string]int64) error {
	if v == nil {
		return nil
	}
	for len(v.remaining) > 0 {
		mark := &v.remaining[0]
		if !until.IsZero() && !mark.At.Before(until) {
			break
		}
		if v.price != nil && len(positions) != 0 {
			mark.Prices = make(map[string]InstrumentMark, len(positions))
			for instrument := range positions {
				ref, ok := v.price(instrument, mark.At)
				if !ok {
					return fmt.Errorf("нет цены позиции %s на %s", instrument, mark.At.Format(time.RFC3339Nano))
				}
				mark.Prices[instrument] = ref
			}
		}
		if len(mark.Prices) != len(positions) {
			return fmt.Errorf("для оценки капитала на %s нужны цены всех открытых позиций", mark.At.Format(time.RFC3339Nano))
		}
		expected := new(big.Rat).Set(cash)
		for instrument, quantity := range positions {
			ref, ok := mark.Prices[instrument]
			price, err := money(ref.Price)
			if !ok || ref.At.Before(v.from) || ref.At.After(mark.At) || err != nil || price.Sign() <= 0 {
				return fmt.Errorf("некорректная цена позиции %s на %s", instrument, mark.At.Format(time.RFC3339Nano))
			}
			expected.Add(expected, price.Mul(price, new(big.Rat).SetInt64(quantity)))
		}
		value, _ := expected.Float64()
		if v.price != nil {
			if !filljournal.Finite(value) || value <= 0 {
				return fmt.Errorf("некорректное рассчитанное значение в ряду капитала")
			}
			mark.Equity = value
		} else if !filljournal.SameAmount(mark.Equity, value) {
			return fmt.Errorf("оценка капитала на %s расходится с деньгами и открытыми позициями", mark.At.Format(time.RFC3339Nano))
		}
		v.remaining = v.remaining[1:]
	}
	return nil
}
