package aistrat

import (
	"fmt"
	"time"
)

type parameterDay struct {
	Date    time.Time    `json:"date"`
	Weekday time.Weekday `json:"weekday"`
	Closes  []float64    `json:"closes"`
	Minutes []int        `json:"minutes"`
	Context []float64    `json:"context"`
}
type parameterPath struct {
	Horizons []int              `json:"horizons"`
	Mean     []float64          `json:"mean"`
	Std      []float64          `json:"std"`
	MeanY    map[int]float64    `json:"meanY"`
	Weights  map[int][]float64  `json:"weights"`
	Band     map[int][2]float64 `json:"band"`
	Rows     int                `json:"rows"`
}
type parameterShape struct {
	SelectionThrough string         `json:"selectionThrough,omitempty"` // absent in legacy v2 artifacts
	Ticker           string         `json:"ticker"`
	Step             int            `json:"step"`
	Buckets          int            `json:"buckets"`
	Count            int            `json:"count"`
	Days             []parameterDay `json:"days"`
	Mean             []float64      `json:"mean"`
	Sigma            []float64      `json:"sigma"`
	WeekPresent      [7]bool        `json:"weekPresent"`
	WeekMean         [7][]float64   `json:"weekMean"`
	WeekSigma        [7][]float64   `json:"weekSigma"`
	Path             *parameterPath `json:"path"`
}

func copyFloats(v []float64) []float64 {
	if v == nil {
		return nil
	}
	return append([]float64{}, v...)
}
func captureParameterShape(s *shapeProfile) (*parameterShape, error) {
	if s == nil {
		return nil, fmt.Errorf("nil shape dependency")
	}
	if len(s.days) > 10000 || len(s.mean) > 1440 || len(s.sigma) > 1440 {
		return nil, fmt.Errorf("shape capture over budget")
	}
	a := &parameterShape{Ticker: s.ticker, Step: s.step, Buckets: s.nb, Count: s.nDays, Days: []parameterDay{}, Mean: copyFloats(s.mean), Sigma: copyFloats(s.sigma), WeekPresent: s.dow}
	if !s.selectionThrough.IsZero() {
		a.SelectionThrough = s.selectionThrough.UTC().Format(time.RFC3339Nano)
	}
	for _, d := range s.days {
		if len(d.closes) > 1440 || len(d.mins) > 1440 || len(d.ctx) > 5 {
			return nil, fmt.Errorf("shape day capture over budget")
		}
		a.Days = append(a.Days, parameterDay{d.date.UTC().Round(0), d.dow, copyFloats(d.closes), append([]int{}, d.mins...), copyFloats(d.ctx)})
	}
	for i := 0; i < 7; i++ {
		a.WeekMean[i] = copyFloats(s.wMean[i])
		a.WeekSigma[i] = copyFloats(s.wSigma[i])
	}
	if p := s.pv; p != nil {
		if len(p.mu) > 4096 || len(p.horizons) > 1440 {
			return nil, fmt.Errorf("path capture over budget")
		}
		a.Path = &parameterPath{Horizons: append([]int{}, p.horizons...), Mean: copyFloats(p.mu), Std: copyFloats(p.sd), MeanY: map[int]float64{}, Weights: map[int][]float64{}, Band: map[int][2]float64{}, Rows: p.rows}
		for k, v := range p.meanY {
			a.Path.MeanY[k] = v
		}
		for k, v := range p.w {
			a.Path.Weights[k] = copyFloats(v)
		}
		for k, v := range p.band {
			a.Path.Band[k] = v
		}
	}
	return a, nil
}
func finiteVector(v []float64, n int, nonnegative bool) bool {
	if len(v) != n {
		return false
	}
	for _, x := range v {
		if !coreFinite(x) || nonnegative && x < 0 {
			return false
		}
	}
	return true
}
func validateParameterShape(key string, s *parameterShape) error {
	if s == nil || s.Ticker != key || s.Step <= 0 || s.Step > 1440 || 1440%s.Step != 0 || s.Buckets != 1440/s.Step || s.Count != len(s.Days) || s.Count < 1 || s.Count > 10000 || !finiteVector(s.Mean, s.Buckets, false) || !finiteVector(s.Sigma, s.Buckets, true) {
		return fmt.Errorf("invalid shape parameter dimensions")
	}
	var selectionThrough time.Time
	if s.SelectionThrough != "" {
		var err error
		selectionThrough, err = time.Parse(time.RFC3339Nano, s.SelectionThrough)
		if err != nil || selectionThrough.IsZero() || selectionThrough.UTC().Format(time.RFC3339Nano) != s.SelectionThrough {
			return fmt.Errorf("invalid shape selection time")
		}
	}
	var previous time.Time
	for _, d := range s.Days {
		if d.Date.IsZero() || !previous.IsZero() && !d.Date.After(previous) || d.Weekday != d.Date.In(mskZone).Weekday() || len(d.Closes) < 2 || len(d.Closes) > s.Buckets || len(d.Minutes) != len(d.Closes) || (len(d.Context) != 0 && len(d.Context) != 5) || !finiteVector(d.Context, len(d.Context), false) {
			return fmt.Errorf("invalid shape day")
		}
		for i, price := range d.Closes {
			if !coreFinite(price) || price <= 0 || d.Minutes[i] < 0 || d.Minutes[i] >= 1440 || d.Minutes[i]%s.Step != 0 || i > 0 && d.Minutes[i] <= d.Minutes[i-1] {
				return fmt.Errorf("invalid shape day prices or ordering")
			}
		}
		if !selectionThrough.IsZero() && shapeSelectionThrough([]dayL{{date: d.Date, mins: d.Minutes}}, s.Step).After(selectionThrough) {
			return fmt.Errorf("shape selection time precedes retained inputs")
		}
		previous = d.Date
	}
	for i, on := range s.WeekPresent {
		if on {
			if !finiteVector(s.WeekMean[i], s.Buckets, false) || !finiteVector(s.WeekSigma[i], s.Buckets, true) {
				return fmt.Errorf("invalid weekly shape")
			}
		}
		if !on && (len(s.WeekMean[i]) != 0 || len(s.WeekSigma[i]) != 0) {
			return fmt.Errorf("unbound weekly shape")
		}
	}
	if p := s.Path; p != nil {
		if len(p.Horizons) == 0 || len(p.Horizons) > s.Buckets || p.Rows <= 0 || len(p.Mean) == 0 || len(p.Mean) > 4096 || !finiteVector(p.Mean, len(p.Mean), false) || !finiteVector(p.Std, len(p.Mean), true) || len(p.MeanY) != len(p.Horizons) || len(p.Weights) != len(p.Horizons) || len(p.Band) != len(p.Horizons) {
			return fmt.Errorf("invalid shape path dimensions")
		}
		for _, sd := range p.Std {
			if sd <= 0 {
				return fmt.Errorf("invalid path standardization")
			}
		}
		for i, h := range p.Horizons {
			y, ok := p.MeanY[h]
			band, bok := p.Band[h]
			if h <= 0 || h >= s.Buckets || i > 0 && h <= p.Horizons[i-1] || !ok || !bok || !coreFinite(y) || !coreFinite(band[0]) || !coreFinite(band[1]) || band[0] > band[1] || !finiteVector(p.Weights[h], len(p.Mean), false) {
				return fmt.Errorf("invalid path horizon weights")
			}
		}
	}
	return nil
}
func restoreParameterShape(s *parameterShape) *shapeProfile {
	p := &shapeProfile{ticker: s.Ticker, step: s.Step, nb: s.Buckets, nDays: s.Count, mean: s.Mean, sigma: s.Sigma, dow: s.WeekPresent, wMean: s.WeekMean, wSigma: s.WeekSigma}
	if s.SelectionThrough != "" {
		p.selectionThrough, _ = time.Parse(time.RFC3339Nano, s.SelectionThrough)
	}
	for _, d := range s.Days {
		p.days = append(p.days, dayL{date: d.Date, dow: d.Weekday, closes: d.Closes, mins: d.Minutes, ctx: d.Context})
	}
	if v := s.Path; v != nil {
		p.pv = &pathModel{horizons: v.Horizons, mu: v.Mean, sd: v.Std, meanY: v.MeanY, w: v.Weights, band: v.Band, rows: v.Rows}
	}
	return p
}
