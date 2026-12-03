package aistrat

import (
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"tradertip/internal/strategy"
)

// BarCoverage describes arithmetic coverage of the supplied source, not an
// official MOEX calendar/session certificate or a guarantee of feed freshness.
type BarCoverage struct {
	SourceMinutes     int       `json:"sourceMinutes"`
	TargetMinutes     int       `json:"targetMinutes"`
	ObservedAt        time.Time `json:"observedAt"`
	Input             int       `json:"input"`
	ClosedSource      int       `json:"closedSource"`
	FormingOrFuture   int       `json:"formingOrFuture"`
	Complete          int       `json:"complete"`
	Incomplete        int       `json:"incomplete"`
	LatestBegin       time.Time `json:"latestBegin"`
	LatestAvailableAt time.Time `json:"latestAvailableAt"`
}

func historicalCoverageEnd(bars []Bar, sourceMinutes int) time.Time {
	if len(bars) == 0 || sourceMinutes <= 0 {
		return time.Time{}
	}
	return bars[len(bars)-1].Time.Add(time.Duration(sourceMinutes) * time.Minute)
}

func marketBucket(at time.Time, minutes int) time.Time {
	t := at.In(mskZone)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, mskZone)
	return day.Add(time.Duration((t.Hour()*60+t.Minute())/minutes*minutes) * time.Minute)
}

// ResampleClosed accepts explicit source granularity and an observation clock.
// A later bar never proves that an earlier bucket had all required slots.
// Missing slots are not manufactured. Unknown/invalid input fails closed.
func ResampleClosed(bars []Bar, sourceMinutes, targetMinutes int, asOf time.Time) ([]Bar, BarCoverage, error) {
	r := BarCoverage{SourceMinutes: sourceMinutes, TargetMinutes: targetMinutes, ObservedAt: asOf, Input: len(bars)}
	if sourceMinutes <= 0 || targetMinutes <= 0 || sourceMinutes > 1440 || targetMinutes > 1440 || targetMinutes%sourceMinutes != 0 || 1440%sourceMinutes != 0 || 1440%targetMinutes != 0 || asOf.IsZero() {
		return nil, r, fmt.Errorf("unsupported bar interval or observation clock")
	}
	sourceStep := time.Duration(sourceMinutes) * time.Minute
	targetStep := time.Duration(targetMinutes) * time.Minute
	var out []Bar
	var current Bar
	var bucket, previous, timeOfLast time.Time
	count := 0
	contiguous := false
	flush := func() {
		if count == 0 {
			return
		}
		if contiguous && count == targetMinutes/sourceMinutes && timeOfLast.Add(sourceStep).Equal(bucket.Add(targetStep)) && !bucket.Add(targetStep).After(asOf) {
			current.Time = bucket
			out = append(out, current)
			r.Complete++
			r.LatestBegin = bucket
			r.LatestAvailableAt = bucket.Add(targetStep)
		} else {
			r.Incomplete++
		}
	}
	for _, b := range bars {
		if b.Time.IsZero() {
			return nil, r, fmt.Errorf("source bar time missing")
		}
		if b.Time.Add(sourceStep).After(asOf) {
			r.FormingOrFuture++
			continue
		}
		if !validObservationBar(b) || b.DurationMinutes != 0 && b.DurationMinutes != sourceMinutes || !b.Time.Equal(marketBucket(b.Time, sourceMinutes)) || !previous.IsZero() && !b.Time.After(previous) {
			return nil, r, fmt.Errorf("invalid, misaligned or unordered closed source bars")
		}
		b.DurationMinutes = targetMinutes
		previous = b.Time
		r.ClosedSource++
		key := marketBucket(b.Time, targetMinutes)
		if count == 0 || !key.Equal(bucket) {
			flush()
			bucket = key
			current = b
			count = 1
			contiguous = b.Time.Equal(key)
			timeOfLast = b.Time
			continue
		}
		contiguous = contiguous && b.Time.Equal(timeOfLast.Add(sourceStep))
		if b.High > current.High {
			current.High = b.High
		}
		if b.Low < current.Low {
			current.Low = b.Low
		}
		current.Close = b.Close
		current.Volume += b.Volume
		if !coreFinite(current.Volume) {
			return nil, r, fmt.Errorf("aggregate volume overflows")
		}
		count++
		timeOfLast = b.Time
	}
	flush()
	return out, r, nil
}

func (s *AIStrategy) analyzeAt(ticker string, bars []Bar, sourceMinutes int, asOf time.Time, isolated bool) ([]BarRecord, BarCoverage, error) {
	aggregated, report, err := ResampleClosed(bars, sourceMinutes, s.cfg.AnalysisIntervalMin, asOf)
	if err != nil {
		return nil, report, err
	}
	set := s.stratSet()
	if isolated {
		set = strategy.NewSet(strategy.SetConfig{})
	}
	return s.makeRecordsWith(ticker, aggregated, set), report, nil
}

func sourceInterval(bars []Bar) int {
	if len(bars) > 0 && bars[0].DurationMinutes > 0 {
		return bars[0].DurationMinutes
	}
	return 1 // documented legacy input is a sequence of minute observations
}

// A failed source replaces the previous recommendation with an explicit HOLD.
func (s *AIStrategy) observationHold(ticker, reason string, at time.Time, coverage BarCoverage) *Recommendation {
	return s.observationHoldWithVolumeReceipt(ticker, reason, at, coverage, "")
}
func (s *AIStrategy) observationHoldWithVolumeReceipt(ticker, reason string, at time.Time, coverage BarCoverage, receiptID string) *Recommendation {
	r := Recommendation{SourceVolumeReceiptID: receiptID, Ticker: ticker, Time: at, Action: "HOLD", Source: "ai-strategy", VetoReason: reason, Coverage: coverage}
	s.mu.Lock()
	r.Trained = s.mdl.Trained()
	delete(s.last, ticker)
	s.forgetRecommendationLocked(ticker)
	s.forecastMu.Lock()
	s.recs[ticker] = r
	s.forecastMu.Unlock()
	s.mu.Unlock()
	return &r
}

// InvalidateObservation does not retain a cached directional recommendation
// after a collector error. The public reason contains no broker/API details.
func (s *AIStrategy) InvalidateObservation(ticker string, at time.Time) *Recommendation {
	return s.observationHold(ticker, "Источник свечей недоступен или вернул пустые данные", at, BarCoverage{})
}

func (s *AIStrategy) ProcessCandlesAt(ticker string, bars []Bar, sourceMinutes int, at time.Time) *Recommendation {
	return s.ProcessCandlesWithVolumeReceiptAt(ticker, bars, sourceMinutes, at, "")
}

func validVolumeReceiptID(id string) bool {
	if id == "" {
		return true
	}
	raw, err := hex.DecodeString(id)
	return err == nil && len(raw) == 32 && strings.ToLower(id) == id
}

// Provenance accompanies this input invocation, never a later shared lookup.
// An ID is not source attestation, classifier validation or trading permission.
func (s *AIStrategy) ProcessCandlesWithVolumeReceiptAt(ticker string, bars []Bar, sourceMinutes int, at time.Time, receiptID string) *Recommendation {
	return s.ProcessCandleWindow(ticker, CandleWindow{Bars: bars, Minutes: sourceMinutes, Through: at, At: at, ReceiptID: receiptID}, nil)
}

type CandleWindow struct {
	Bars        []Bar
	Minutes     int
	Through, At time.Time
	ReceiptID   string
	KnownClose  *Bar // Earlier minute observation, used only to reconcile a research recommendation.
}

// ProcessCandleWindow excludes any candle still forming at the request cutoff,
// even when the response arrives after that candle's close.
// A native research window can supply missing analysis bars without mixing
// sources in one feature vector or writing native bars into the raw archive.
func (s *AIStrategy) ProcessCandleWindow(ticker string, window CandleWindow, native func() CandleWindow) *Recommendation {
	at, receiptID := window.At, window.ReceiptID
	if !validVolumeReceiptID(receiptID) {
		return s.observationHold(ticker, "Некорректная квитанция источника", at, BarCoverage{})
	}
	if window.Through.After(at) {
		return s.observationHoldWithVolumeReceipt(ticker, "Некорректное время запроса свечей", at, BarCoverage{}, receiptID)
	}
	source, _, err := ResampleClosed(window.Bars, window.Minutes, window.Minutes, window.Through)
	if err != nil {
		return s.observationHoldWithVolumeReceipt(ticker, "Некорректные исходные свечи", at, BarCoverage{}, receiptID)
	}
	for _, r := range rawObservations(ticker, source) {
		s.rec.recordBar(r)
	}
	recs, coverage, err := s.analyzeAt(ticker, window.Bars, window.Minutes, window.Through, false)
	coverage.ObservedAt = at
	if err != nil {
		return s.observationHoldWithVolumeReceipt(ticker, "Несовместимый интервал или порядок свечей", at, coverage, receiptID)
	}
	if len(recs) > 0 && at.Sub(coverage.LatestAvailableAt) < time.Duration(s.cfg.AnalysisIntervalMin)*time.Minute {
		return s.recommendObservedWithVolumeReceipt(recs[len(recs)-1], at, coverage, receiptID)
	}
	if native != nil {
		comparison := source
		if window.KnownClose != nil {
			// The collector only supplies a close already observed for the
			// current analysis slot, including when its last read regressed.
			comparison = []Bar{*window.KnownClose}
		}
		if r := s.nativeResearchRecommendation(ticker, comparison, window.Minutes, at, native); r != nil {
			return r
		}
	}
	if len(window.Bars) == 0 {
		return s.InvalidateObservationWithVolumeReceipt(ticker, at, receiptID)
	}
	reason := "Нет свежей завершённой свечи анализа"
	if len(recs) == 0 {
		reason = "Недостаточно полных свечей для прогноза"
	}
	return s.observationHoldWithVolumeReceipt(ticker, reason, at, coverage, receiptID)
}

// ProcessSharedNativeResearch evaluates the verified native window without
// persisting it as minute data or supplying an execution observation.
func (s *AIStrategy) ProcessSharedNativeResearch(ticker string, window CandleWindow, minuteClose *Bar, rawMinutes int) *Recommendation {
	if r := s.RecommendationByTicker(ticker); RecommendationFreshAt(r, s.cfg, window.At) &&
		r.Coverage.SourceMinutes != window.Minutes {
		return nil
	}
	var comparison []Bar
	if minuteClose != nil {
		comparison = []Bar{*minuteClose}
	}
	return s.nativeResearchRecommendation(ticker, comparison, rawMinutes, window.At, func() CandleWindow { return window })
}

func (s *AIStrategy) nativeResearchRecommendation(ticker string, raw []Bar, rawMinutes int, at time.Time, read func() CandleWindow) *Recommendation {
	minutes := s.cfg.AnalysisIntervalMin
	if r := s.RecommendationByTicker(ticker); RecommendationFreshAt(r, s.cfg, at) &&
		r.Coverage.SourceMinutes == minutes && r.SourceVolumeReceiptID != "" {
		if issue := nativeResearchCloseIssue(raw, rawMinutes, r.DataAvailableAt, r.Price); issue != "" {
			coverage := r.Coverage
			coverage.ObservedAt = at
			return s.observationHoldWithVolumeReceipt(ticker, issue, at, coverage, r.SourceVolumeReceiptID)
		}
		return r
	}
	native := read()
	if native.Minutes != minutes || native.ReceiptID == "" || !validVolumeReceiptID(native.ReceiptID) ||
		native.At.Before(at) || native.Through.After(native.At) {
		return nil
	}
	recs, coverage, err := s.analyzeAt(ticker, native.Bars, minutes, native.Through, false)
	if err != nil || len(recs) == 0 || native.At.Sub(coverage.LatestAvailableAt) >= time.Duration(minutes)*time.Minute {
		return nil
	}
	coverage.ObservedAt = native.At
	last := recs[len(recs)-1]
	if issue := nativeResearchCloseIssue(raw, rawMinutes, coverage.LatestAvailableAt, last.Bar.Close); issue != "" {
		return s.observationHoldWithVolumeReceipt(ticker, issue, native.At, coverage, native.ReceiptID)
	}
	return s.publishObservedRecommendation(last, native.At, coverage, native.ReceiptID, false)
}

func nativeResearchCloseIssue(raw []Bar, minutes int, at time.Time, sandboxPrice float64) string {
	begin := at.Add(-time.Duration(minutes) * time.Minute)
	index := sort.Search(len(raw), func(i int) bool { return !raw[i].Time.Before(begin) })
	if index >= len(raw) || !raw[index].Time.Equal(begin) || raw[index].Volume <= 0 || raw[index].Close == sandboxPrice {
		return ""
	}
	moexPrice := raw[index].Close
	// The broker adds whole rubles and nanorubles after binary conversion.
	// This can differ from parsing the same decimal price by one float step.
	if math.Nextafter(moexPrice, sandboxPrice) == sandboxPrice && math.Abs(moexPrice-sandboxPrice) < .5e-9 {
		return ""
	}
	return fmt.Sprintf("Цены закрытия расходятся. MOEX %g ₽, Sandbox %g ₽", moexPrice, sandboxPrice)
}
func (s *AIStrategy) InvalidateObservationWithVolumeReceipt(ticker string, at time.Time, receiptID string) *Recommendation {
	if !validVolumeReceiptID(receiptID) {
		receiptID = ""
	}
	return s.observationHoldWithVolumeReceipt(ticker, "Источник свечей недоступен или вернул пустые данные", at, BarCoverage{}, receiptID)
}
