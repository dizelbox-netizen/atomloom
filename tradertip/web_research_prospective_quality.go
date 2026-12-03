package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const pqCapturePolicy = "d26fa90433049cf7335002902c2f4a6ad259dab34de9bc929f00bf9585e20e92"
const pqQuotePolicy = "f4e7b1e2804e6b6ce66c3996146dac6776210f14f1a958ed5774e3fac0127371"
const pqProtocol = "7a594a240af0e23c54a5198af82934c5a4d665976b1ee59c80692b233544bd81"

// The Python publisher hashes compact sorted JSON followed by a newline.
const pqProducerSourceID = "1c358d89c00d90ebd731323ca19bd806b020a83fddcce0d4b046c2fb2ed93ecf"

// Older readers bound the identical pinned source map using indented JSON.
const pqLegacyProducerSourceID = "d48a99527a7ddab4f380ed4864095858dd7c75278f7157e990b0b85da2b6854c"
const pqStaleSeconds = 615 // observation freshness, never a trading risk limit

type pqDateRange struct{ first, last string }

type pqRegistration struct {
	reportPath, capturePolicy, protocol, sourceID, legacySourceID string
	ranges                                                        []pqDateRange
}

var pqArchivedWindow = pqRegistration{
	reportPath: "research/prospective-quality/status.json", capturePolicy: pqCapturePolicy, protocol: pqProtocol,
	sourceID: pqProducerSourceID, legacySourceID: pqLegacyProducerSourceID,
	ranges: []pqDateRange{{"2026-11-12", "2026-12-23"}},
}

var pqORBCurrentWindow = pqRegistration{
	reportPath:    "research/prospective-quality-orbcf1-v2/status.json",
	capturePolicy: "8ca01686efc248b6510c168f54c4aab9c4b34ca3c4fd8b2e792268b97e9401c3",
	protocol:      "e2097a9612630d570227bd1375f2dd69dea75ad7debd3092c141c4ee63419f0f",
	sourceID:      "4e10eecab8b4a57a7ebd4a34f842f6c16615e09a3da7a0436cd82a55bde70696",
	ranges:        []pqDateRange{{"2026-11-30", "2026-12-25"}, {"2027-01-11", "2027-01-22"}},
}

var pqHash = regexp.MustCompile(`^[a-f0-9]{64}$`)
var pqReason = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,95}$`)

type pqAuthority struct {
	SessionCoverageAttested bool `json:"sessionCoverageAttested"`
	MicrostructureAvailable bool `json:"microstructureAvailable"`
	TrainingEligible        bool `json:"trainingEligible"`
	ExecutionAuthorized     bool `json:"executionAuthorized"`
	ValidatedOOS            bool `json:"validatedOOS"`
	LiveApproved            bool `json:"liveApproved"`
}
type pqJobs struct {
	Captured    int `json:"captured"`
	Failed      int `json:"failed"`
	Unavailable int `json:"unavailable"`
	Pending     int `json:"pending"`
}
type pqSymbol struct {
	Ticker                        string `json:"ticker"`
	Rows                          int    `json:"rows"`
	DeclaredWindowMinutes         int    `json:"declaredWindowMinutes"`
	ObservedDeclaredMinutes       int    `json:"observedDeclaredMinutes"`
	MissingDeclaredMinutes        int    `json:"missingDeclaredMinutes"`
	MissingRawEnvelopeMinutes     int    `json:"missingRawEnvelopeMinutes"`
	MissingOutsideDeclaredMinutes int    `json:"missingOutsideDeclaredMinutes"`
	ZeroVolumeDeclaredMinutes     int    `json:"zeroVolumeDeclaredMinutes"`
	DeclaredWindowObserved        bool   `json:"declaredWindowObserved"`
}
type pqDay struct {
	pqAuthority
	Day               string     `json:"day"`
	Status            string     `json:"status"`
	Reason            *string    `json:"reason"`
	Jobs              *pqJobs    `json:"jobs"`
	Symbols           []pqSymbol `json:"symbols"`
	PreopenMetadata   string     `json:"preopenMetadata"`
	MetadataWitnesses *int       `json:"metadataWitnesses,omitempty"`
	CheckedAt         *string    `json:"checkedAt"`
	EvidenceID        *string    `json:"evidenceID"`
	InputSetID        *string    `json:"inputSetID"`
	SourceID          *string    `json:"sourceID"`
}
type pqWindow struct {
	From     string `json:"fromInclusive"`
	Until    string `json:"untilExclusive"`
	Timezone string `json:"timezone"`
	Minutes  int    `json:"minutes"`
}
type pqReport struct {
	pqAuthority
	Schema                      string            `json:"schema"`
	Status                      string            `json:"status"`
	Decision                    string            `json:"decision"`
	ObservedAt                  string            `json:"observedAt"`
	CapturePolicySHA256         string            `json:"capturePolicySHA256"`
	QuotePolicySHA256           string            `json:"quotePolicySHA256"`
	ProtocolSHA256              string            `json:"protocolSHA256"`
	FirstDeclaredDay            string            `json:"firstDeclaredDay"`
	LastDeclaredDay             string            `json:"lastDeclaredDay"`
	PlannedDays                 int               `json:"plannedDays"`
	EligibleDays                int               `json:"eligibleDays"`
	CheckedDays                 int               `json:"checkedDays"`
	ReviewDays                  int               `json:"reviewDays"`
	PendingDays                 int               `json:"pendingDays"`
	DeclaredWindow              pqWindow          `json:"declaredWindow"`
	Days                        []pqDay           `json:"days"`
	InputFiles                  int               `json:"inputFiles"`
	InputBytes                  int               `json:"inputBytes"`
	InputSetID                  string            `json:"inputSetID"`
	InputSetScope               string            `json:"inputSetScope"`
	ProcessedDay                *string           `json:"processedDay"`
	ProducerSourceSHA256        map[string]string `json:"producerSourceSHA256"`
	ImputedRows                 int               `json:"imputedRows"`
	NewHTTPRequests             int               `json:"newHTTPRequests"`
	NewFinancialRuns            int               `json:"newFinancialRuns"`
	EvidenceID                  string            `json:"evidenceID"`
	CachedSummariesIncluded     bool              `json:"cachedSummariesIncluded"`
	MaximumDatesReplayedPerPass int               `json:"maximumDatesReplayedPerPass"`
}
type pqView struct {
	Schema            string    `json:"schema"`
	ReadOnly          bool      `json:"readOnly"`
	Available         bool      `json:"available"`
	Status            string    `json:"status"`
	Stale             *bool     `json:"stale"`
	StaleAfterSeconds int       `json:"staleAfterSeconds"`
	Report            *pqReport `json:"report"`
	ReportSHA256      *string   `json:"reportSHA256"`
}

// Every field is required unless explicitly tagged omitempty. Only pointer
// fields permit null. This prevents missing/null counters becoming zero and
// missing authority flags becoming false through ordinary typed decoding.
func pqShape(raw json.RawMessage, kind reflect.Type) error {
	if kind.Kind() == reflect.Pointer {
		if strings.TrimSpace(string(raw)) == "null" {
			return nil
		}
		return pqShape(raw, kind.Elem())
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return fmt.Errorf("null quality field")
	}
	switch kind.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return fmt.Errorf("quality object required")
		}
		var visit func(reflect.Type) error
		visit = func(t reflect.Type) error {
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if f.Anonymous {
					if err := visit(f.Type); err != nil {
						return err
					}
					continue
				}
				tag := strings.Split(f.Tag.Get("json"), ",")
				value, ok := fields[tag[0]]
				if !ok {
					if len(tag) == 2 && tag[1] == "omitempty" {
						continue
					}
					return fmt.Errorf("missing quality field")
				}
				if err := pqShape(value, f.Type); err != nil {
					return err
				}
				delete(fields, tag[0])
			}
			return nil
		}
		if err := visit(kind); err != nil {
			return err
		}
		if len(fields) != 0 {
			return fmt.Errorf("unknown quality field")
		}
	case reflect.Slice:
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			return fmt.Errorf("quality list required")
		}
		if len(values) > 32 {
			return fmt.Errorf("quality list exceeds bound")
		}
		for _, value := range values {
			if err := pqShape(value, kind.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

func pqTime(value string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || !strings.ContainsAny(value, "TZ+") {
		return time.Time{}, fmt.Errorf("quality timestamp required")
	}
	return at, nil
}
func (p pqRegistration) completedDates(before string) []string {
	var days []string
	for _, window := range p.ranges {
		start, _ := time.Parse(time.DateOnly, window.first)
		for at := start; at.Format(time.DateOnly) < before && at.Format(time.DateOnly) <= window.last; at = at.AddDate(0, 0, 1) {
			if at.Weekday() != time.Saturday && at.Weekday() != time.Sunday {
				days = append(days, at.Format(time.DateOnly))
			}
		}
	}
	return days
}
func pqSourceID(sources map[string]string) string {
	raw, _ := json.Marshal(sources)
	return qualityHash(append(raw, '\n'))
}

func decodeProspectiveQuality(raw []byte, now time.Time, registration pqRegistration) (pqReport, error) {
	var report pqReport
	bad := func() (pqReport, error) { return pqReport{}, fmt.Errorf("prospective quality unavailable") }
	if len(raw) > 512<<10 || strictjson.Check(raw) != nil || pqShape(raw, reflect.TypeOf(report)) != nil || json.Unmarshal(raw, &report) != nil {
		return bad()
	}
	at, err := pqTime(report.ObservedAt)
	first, last := registration.ranges[0].first, registration.ranges[len(registration.ranges)-1].last
	if err != nil || at.After(now) || report.Schema != "prospective-data-quality-v1" || report.Decision != "NO_TRADE" || report.pqAuthority != (pqAuthority{}) ||
		report.CapturePolicySHA256 != registration.capturePolicy || report.QuotePolicySHA256 != pqQuotePolicy || report.ProtocolSHA256 != registration.protocol ||
		report.FirstDeclaredDay != first || report.LastDeclaredDay != last || report.PlannedDays != 30 ||
		report.DeclaredWindow != (pqWindow{"10:00", "18:40", "Europe/Moscow", 520}) || report.InputSetScope != "CURRENT_PROCESSED_DATE_ONLY" ||
		!report.CachedSummariesIncluded || report.MaximumDatesReplayedPerPass != 1 || report.ImputedRows != 0 || report.NewHTTPRequests != 0 || report.NewFinancialRuns != 0 ||
		report.InputFiles < 1 || report.InputFiles > 4096 || report.InputBytes < 1 || report.InputBytes > 128<<20 || !pqHash.MatchString(report.InputSetID) || !pqHash.MatchString(report.EvidenceID) {
		return bad()
	}
	expectedSources := []string{"prospective_quality.py", "prospective_inputs.py", "experiment_queue.py", "lab_supervisor.py", "native_market_inputs.py"}
	if len(report.ProducerSourceSHA256) != len(expectedSources) {
		return bad()
	}
	for _, name := range expectedSources {
		if !pqHash.MatchString(report.ProducerSourceSHA256[name]) {
			return bad()
		}
	}
	if pqSourceID(report.ProducerSourceSHA256) != registration.sourceID {
		return bad()
	}
	days := registration.completedDates(at.UTC().Format(time.DateOnly))
	if report.EligibleDays != len(days) || len(report.Days) != len(days) {
		return bad()
	}
	checked, review, pending := 0, 0, 0
	processed := false
	for i, row := range report.Days {
		if row.Day != days[i] || row.pqAuthority != (pqAuthority{}) || row.Reason != nil && !pqReason.MatchString(*row.Reason) {
			return bad()
		}
		if row.Status == "NOT_CHECKED_YET" {
			if row.CheckedAt != nil || row.EvidenceID != nil || row.InputSetID != nil || row.SourceID != nil || row.Jobs != nil || len(row.Symbols) != 0 || row.PreopenMetadata != "UNKNOWN" || row.Reason != nil || row.MetadataWitnesses != nil {
				return bad()
			}
			pending++
			continue
		}
		if row.CheckedAt == nil || row.EvidenceID == nil || row.InputSetID == nil || row.SourceID == nil || !pqHash.MatchString(*row.EvidenceID) || !pqHash.MatchString(*row.InputSetID) ||
			(*row.SourceID != registration.sourceID && (registration.legacySourceID == "" || *row.SourceID != registration.legacySourceID)) {
			return bad()
		}
		check, err := pqTime(*row.CheckedAt)
		if err != nil || check.After(at) || row.Day >= check.UTC().Format("2006-01-02") {
			return bad()
		}
		if report.ProcessedDay != nil && row.Day == *report.ProcessedDay {
			processed = true
			if *row.CheckedAt != report.ObservedAt || *row.EvidenceID != report.EvidenceID || *row.InputSetID != report.InputSetID {
				return bad()
			}
		}
		if row.Status == "INPUT_REVIEW_REQUIRED" {
			if row.Jobs != nil || len(row.Symbols) != 0 || row.PreopenMetadata != "UNKNOWN" || row.Reason == nil || *row.Reason != "SOURCE_VALIDATION_FAILED" {
				return bad()
			}
			review++
			continue
		}
		j := row.Jobs
		if j == nil || j.Captured < 0 || j.Captured > 3 || j.Failed < 0 || j.Failed > 3 || j.Unavailable < 0 || j.Unavailable > 3 || j.Pending < 0 || j.Pending > 3 || j.Captured+j.Failed+j.Unavailable+j.Pending != 3 || len(row.Symbols) != j.Captured {
			return bad()
		}
		seen := map[string]bool{}
		missing := 0
		for _, s := range row.Symbols {
			if (s.Ticker != "SBER" && s.Ticker != "GAZP" && s.Ticker != "LKOH") || seen[s.Ticker] || s.Rows < 1 || s.Rows > 1440 || s.DeclaredWindowMinutes != 520 ||
				s.ObservedDeclaredMinutes < 0 || s.MissingDeclaredMinutes < 0 || s.ObservedDeclaredMinutes+s.MissingDeclaredMinutes != 520 || s.Rows < s.ObservedDeclaredMinutes ||
				s.MissingRawEnvelopeMinutes < 0 || s.MissingRawEnvelopeMinutes > 1440-s.Rows || s.MissingOutsideDeclaredMinutes < 0 || s.MissingOutsideDeclaredMinutes > s.MissingRawEnvelopeMinutes ||
				s.MissingRawEnvelopeMinutes-s.MissingOutsideDeclaredMinutes > s.MissingDeclaredMinutes || s.ZeroVolumeDeclaredMinutes < 0 || s.ZeroVolumeDeclaredMinutes > s.ObservedDeclaredMinutes || s.DeclaredWindowObserved != (s.MissingDeclaredMinutes == 0) {
				return bad()
			}
			seen[s.Ticker] = true
			missing += s.MissingDeclaredMinutes
		}
		switch row.Status {
		case "OBSERVED_WINDOW_ONLY":
			if j.Captured != 3 || missing != 0 || row.Reason != nil || row.PreopenMetadata != "OBSERVED_PREOPEN" || row.MetadataWitnesses == nil || *row.MetadataWitnesses != 3 {
				return bad()
			}
			checked++
		case "DATA_REVIEW_REQUIRED":
			if row.Reason == nil || (row.PreopenMetadata != "NOT_CHECKED" && row.PreopenMetadata != "REVIEW_REQUIRED") || row.MetadataWitnesses != nil {
				return bad()
			}
			review++
		case "WAITING_FOR_CAPTURE":
			if j.Pending != 3 || row.PreopenMetadata != "NOT_CHECKED" || row.Reason != nil || row.MetadataWitnesses != nil {
				return bad()
			}
			pending++
		case "CAPTURE_IN_PROGRESS":
			if j.Pending < 1 || j.Failed+j.Unavailable != 0 || row.PreopenMetadata != "NOT_CHECKED" || row.Reason != nil || row.MetadataWitnesses != nil {
				return bad()
			}
			pending++
		default:
			return bad()
		}
	}
	expectedStatus := "OBSERVING_REGISTERED_DATES"
	if len(days) == 0 {
		expectedStatus = "WAITING_FOR_COMPLETED_DATE"
	} else if review > 0 {
		expectedStatus = "DATA_REVIEW_REQUIRED"
	}
	if report.Status != expectedStatus || report.CheckedDays != checked || report.ReviewDays != review || report.PendingDays != pending ||
		(len(days) == 0 && report.ProcessedDay != nil) || (len(days) > 0 && !processed) {
		return bad()
	}
	return report, nil
}

func pqSavedView(raw []byte, now time.Time, registration pqRegistration) pqView {
	view := pqView{Schema: "prospective-quality-view-v1", ReadOnly: true, Status: "UNKNOWN", StaleAfterSeconds: pqStaleSeconds}
	if report, err := decodeProspectiveQuality(raw, now, registration); err == nil {
		at, _ := pqTime(report.ObservedAt)
		stale := now.Sub(at) > pqStaleSeconds*time.Second
		digest := qualityHash(raw)
		view.Available = true
		view.Status = report.Status
		view.Report = &report
		view.Stale = &stale
		view.ReportSHA256 = &digest
	}
	return view
}

func (d *dashboard) apiResearchProspectiveQualityHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", 405)
		return
	}
	registration := pqArchivedWindow
	switch r.URL.RawQuery {
	case "":
	case "window=orb-current":
		registration = pqORBCurrentWindow
	default:
		http.Error(w, "unknown quality observation window", http.StatusBadRequest)
		return
	}
	view := pqView{Schema: "prospective-quality-view-v1", ReadOnly: true, Status: "UNKNOWN", StaleAfterSeconds: pqStaleSeconds}
	root := d.researchRoot
	if root == "" && d.researchReportPath != "" {
		root = filepath.Dir(filepath.Dir(d.researchReportPath))
	}
	raw, err := readResearchLocal(filepath.Join(root, registration.reportPath), 512<<10)
	if err == nil {
		view = pqSavedView(raw, time.Now().UTC(), registration)
	}
	if !view.Available {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(view)
}
