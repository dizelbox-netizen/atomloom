package sessioncalendar

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"tradertip/internal/strictjson"
)

const WindowsSchema = "session-observation-windows-v1"
const MaxWindowsBytes = 32 << 20
const MaxCoverageWindows = 200000

// ObservationWindows contains clocks only. Prices, strategy results and broker
// authority are deliberately not part of this research data-quality interface.
type ObservationWindows struct {
	Schema  string              `json:"schema"`
	Ticker  string              `json:"ticker"`
	Windows []ObservationWindow `json:"windows"`
}

type ObservationWindow struct {
	From        time.Time `json:"from"`
	Until       time.Time `json:"until"`
	AvailableAt time.Time `json:"availableAt"`
}

type CoverageOutcome struct {
	Clock string `json:"clock"`
	// Empty reasons from a supported declaration are rendered as "continuous".
	Reason string `json:"reason"`
	Mode   string `json:"mode"`
	Count  int    `json:"count"`
}

type CoverageDay struct {
	Day                         string `json:"day"`
	Windows                     int    `json:"windows"`
	DeclaredContinuousAtBegin   int    `json:"declaredContinuousAtBegin"`
	DeclaredContinuousAvailable int    `json:"declaredContinuousAtAvailable"`
	RevokedByAvailability       int    `json:"revokedByAvailability"`
	SupportedOnlyAtAvailability int    `json:"supportedOnlyAtAvailability"`
}

// CoverageReport describes consistency with an explicit declaration. Even full
// declared coverage does not attest the source, missing bars, historical truth,
// liquidity, eligibility to train a model, or permission to execute a trade.
type CoverageReport struct {
	Schema                      string            `json:"schema"`
	Status                      string            `json:"status"`
	CalendarID                  string            `json:"calendarID"`
	WindowsSHA256               string            `json:"windowsSHA256"`
	Ticker                      string            `json:"ticker"`
	Windows                     int               `json:"windows"`
	FirstFrom                   time.Time         `json:"firstFrom"`
	LastUntil                   time.Time         `json:"lastUntil"`
	LatestAvailableAt           time.Time         `json:"latestAvailableAt"`
	DeclaredContinuousAtBegin   int               `json:"declaredContinuousAtBegin"`
	DeclaredContinuousAvailable int               `json:"declaredContinuousAtAvailable"`
	RevokedByAvailability       int               `json:"revokedByAvailability"`
	SupportedOnlyAtAvailability int               `json:"supportedOnlyAtAvailability"`
	Days                        []CoverageDay     `json:"days"`
	Outcomes                    []CoverageOutcome `json:"outcomes"`
	SourceIndependentlyAttested bool              `json:"sourceIndependentlyAttested"`
	HistoricalCompleteness      bool              `json:"historicalCompletenessVerified"`
	ExecutionAuthorized         bool              `json:"executionAuthorized"`
	ValidatedOOS                bool              `json:"validatedOOS"`
	LiveApproved                bool              `json:"liveApproved"`
}

// AuditCoverage evaluates each window twice: a declaration available at From,
// and the closed-window declaration available at AvailableAt. A later revision
// can change the latter only; it never rewrites the former. This is neither an
// entry gate (no cutoff is applied) nor retroactive execution permission.
func AuditCoverage(c *Calendar, raw []byte) (CoverageReport, error) {
	var doc ObservationWindows
	if c == nil || len(raw) == 0 || len(raw) > MaxWindowsBytes || strictjson.Check(raw) != nil {
		return CoverageReport{}, fmt.Errorf("invalid calendar coverage inputs")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&doc) != nil || doc.Schema != WindowsSchema || !validTicker.MatchString(doc.Ticker) || len(doc.Windows) == 0 || len(doc.Windows) > MaxCoverageWindows {
		return CoverageReport{}, fmt.Errorf("calendar coverage schema rejected")
	}
	// Validate the entire input before returning any partial coverage.
	var previous time.Time
	for _, w := range doc.Windows {
		if w.From.IsZero() || !w.Until.After(w.From) || w.Until.Sub(w.From) > 24*time.Hour ||
			w.From.Second() != 0 || w.From.Nanosecond() != 0 || w.Until.Second() != 0 || w.Until.Nanosecond() != 0 ||
			w.AvailableAt.IsZero() || w.AvailableAt.Before(w.Until) || !previous.IsZero() && w.From.Before(previous) {
			return CoverageReport{}, fmt.Errorf("calendar coverage window clocks rejected")
		}
		previous = w.Until
	}
	report := CoverageReport{Schema: "declared-session-coverage-v1", Status: "DECLARATION_COVERAGE_ONLY",
		CalendarID: c.ID(), WindowsSHA256: digest(raw), Ticker: doc.Ticker, Windows: len(doc.Windows),
		FirstFrom: doc.Windows[0].From.UTC(), LastUntil: doc.Windows[len(doc.Windows)-1].Until.UTC(),
		Days: []CoverageDay{}, Outcomes: []CoverageOutcome{}}
	type outcomeKey struct{ clock, reason, mode string }
	counts := map[outcomeKey]int{}
	count := func(clock string, d Decision) {
		reason := d.Reason
		if d.Allowed {
			reason = "continuous"
		}
		counts[outcomeKey{clock, reason, d.Mode}]++
	}
	for _, w := range doc.Windows {
		begin := c.WindowFor(doc.Ticker, w.From, w.Until, w.From)
		available := c.ObservationFor(doc.Ticker, w.From, w.Until, w.AvailableAt)
		count("from", begin)
		count("availableAt", available)
		day := w.From.In(msk).Format("2006-01-02")
		if len(report.Days) == 0 || report.Days[len(report.Days)-1].Day != day {
			report.Days = append(report.Days, CoverageDay{Day: day})
		}
		d := &report.Days[len(report.Days)-1]
		d.Windows++
		if begin.Allowed {
			d.DeclaredContinuousAtBegin++
			report.DeclaredContinuousAtBegin++
		}
		if available.Allowed {
			d.DeclaredContinuousAvailable++
			report.DeclaredContinuousAvailable++
		}
		if begin.Allowed && !available.Allowed {
			d.RevokedByAvailability++
			report.RevokedByAvailability++
		}
		if !begin.Allowed && available.Allowed {
			d.SupportedOnlyAtAvailability++
			report.SupportedOnlyAtAvailability++
		}
		if w.AvailableAt.After(report.LatestAvailableAt) {
			report.LatestAvailableAt = w.AvailableAt.UTC()
		}
	}
	for key, n := range counts {
		report.Outcomes = append(report.Outcomes, CoverageOutcome{key.clock, key.reason, key.mode, n})
	}
	sort.Slice(report.Outcomes, func(i, j int) bool {
		a, b := report.Outcomes[i], report.Outcomes[j]
		if a.Clock != b.Clock {
			return a.Clock < b.Clock
		}
		if a.Reason != b.Reason {
			return a.Reason < b.Reason
		}
		return a.Mode < b.Mode
	})
	return report, nil
}
