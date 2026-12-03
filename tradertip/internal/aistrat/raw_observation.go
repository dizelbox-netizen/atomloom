package aistrat

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"tradertip/internal/rawdata"
)

// RawOHLCVSchema stores source observations, not model features. Indicators are
// regenerated causally from the archive only after enough history is available.
const RawOHLCVSchema = rawdata.RawSharesSchema

type rawObservationMetadata struct {
	Schema          string `json:"schema"`
	IntervalMinutes int    `json:"intervalMinutes"`
}

func (r BarRecord) validateRawObservation() error {
	n := r.Bar.DurationMinutes
	if r.Bar.Volume != math.Trunc(r.Bar.Volume) || r.Bar.Volume > 1<<53 {
		return fmt.Errorf("raw share volume must be an exact integer")
	}
	if !trainingTicker(r.Ticker) || !validObservationBar(r.Bar) || n <= 0 || n > 1440 || 1440%n != 0 || !r.Bar.Time.Equal(marketBucket(r.Bar.Time, n)) {
		return fmt.Errorf("invalid raw OHLCV observation")
	}
	if r.Observation != (ObservationContext{Schema: RawOHLCVSchema, IntervalMinutes: n}) || len(r.Ind) != 0 || len(r.IndN) != 0 || len(r.Strats) != 0 || r.KnifeLows != 0 || r.RangePos != 0 || r.MinDistPct != 0 || r.MaxDistPct != 0 || r.BarsFromMin != 0 || r.CtxRets != [6]float64{} || r.GapPct != 0 || r.RetDayPct != 0 || r.RetWeekPct != 0 || r.PosDay != 0 {
		return fmt.Errorf("raw OHLCV cannot carry model features")
	}
	return nil
}

// Callers pass the validated closed source from ResampleClosed. This conversion
// has no indicator warmup, strategy state or access to prices outside that input.
func rawObservations(ticker string, closed []Bar) []BarRecord {
	out := make([]BarRecord, 0, len(closed))
	for _, b := range closed {
		out = append(out, BarRecord{Ticker: ticker, Bar: b, Observation: ObservationContext{Schema: RawOHLCVSchema, IntervalMinutes: b.DurationMinutes}})
	}
	return out
}

func encodeRawObservation(r BarRecord) string {
	if r.validateRawObservation() != nil {
		return "invalid_raw_observation\n"
	}
	parts := []string{r.Bar.Time.Format(time.RFC3339Nano)}
	for _, v := range []float64{r.Bar.Open, r.Bar.High, r.Bar.Low, r.Bar.Close, r.Bar.Volume} {
		parts = append(parts, strconv.FormatFloat(v, 'g', -1, 64))
	}
	meta, _ := json.Marshal(rawObservationMetadata{Schema: RawOHLCVSchema, IntervalMinutes: r.Bar.DurationMinutes})
	return strings.Join(append(parts, "@raw:"+string(meta)), "\t") + "\n"
}

func decodeRawObservation(r BarRecord, parts []string) (BarRecord, bool) {
	if len(parts) != 7 || !strings.HasPrefix(parts[6], "@raw:") {
		return BarRecord{}, false
	}
	var meta rawObservationMetadata
	if trainingJSON([]byte(strings.TrimPrefix(parts[6], "@raw:")), &meta) != nil || meta.Schema != RawOHLCVSchema {
		return BarRecord{}, false
	}
	values := []*float64{&r.Bar.Open, &r.Bar.High, &r.Bar.Low, &r.Bar.Close, &r.Bar.Volume}
	for i, v := range values {
		x, err := strconv.ParseFloat(parts[i+1], 64)
		if err != nil {
			return BarRecord{}, false
		}
		*v = x
	}
	r.Bar.DurationMinutes = meta.IntervalMinutes
	r.Observation = ObservationContext{Schema: meta.Schema, IntervalMinutes: meta.IntervalMinutes}
	return r, r.validateRawObservation() == nil
}
