package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

type researchQualityInterval struct {
	Start   string `json:"start"`
	End     string `json:"end_exclusive"`
	Minutes int    `json:"minutes"`
	Cause   string `json:"cause"`
}
type researchQualitySymbol struct {
	Attempt       *int                      `json:"attempt"`
	First         *time.Time                `json:"first"`
	Last          *time.Time                `json:"last"`
	Flat          *int                      `json:"flat_range_rows"`
	JobStatus     string                    `json:"job_status"`
	Peer          []researchQualityInterval `json:"missing_against_observed_union"`
	PeerCount     *int                      `json:"missing_against_observed_union_minutes"`
	Internal      []researchQualityInterval `json:"missing_within_observed_span"`
	InternalCount *int                      `json:"missing_within_observed_span_minutes"`
	Span          *int                      `json:"observed_span_minutes"`
	Rows          *int                      `json:"rows"`
	ZeroVolume    *int                      `json:"zero_volume_rows"`
}
type researchQualityDocument struct {
	Overlap           *int                             `json:"all_symbols_overlap_minutes"`
	AnalysisID        string                           `json:"analysis_id"`
	AsOf              string                           `json:"as_of"`
	Calendar          *bool                            `json:"calendar_used"`
	CodeID            string                           `json:"code_id"`
	Collection        string                           `json:"collection_status"`
	DailySHA          string                           `json:"daily_report_sha256"`
	Decision          string                           `json:"decision"`
	Execution         *bool                            `json:"execution_authorized"`
	Expected          json.RawMessage                  `json:"expected_trading_minutes"`
	Gaps              *bool                            `json:"has_unexplained_gaps"`
	Imputed           *int                             `json:"imputed_rows"`
	Inputs            map[string]string                `json:"input_sha256"`
	Live              *bool                            `json:"live_approved"`
	ObservedAt        *time.Time                       `json:"observed_at"`
	Observed          []string                         `json:"observed_symbols"`
	Schema            string                           `json:"schema"`
	Coverage          string                           `json:"session_coverage"`
	Sources           map[string]string                `json:"source_sha256"`
	Status            string                           `json:"status"`
	Symbols           map[string]researchQualitySymbol `json:"symbols"`
	Training          *bool                            `json:"training_eligible"`
	UnionMissing      []researchQualityInterval        `json:"union_missing_within_observed_span"`
	UnionMissingCount *int                             `json:"union_missing_within_observed_span_minutes"`
	UnionCount        *int                             `json:"union_observed_minutes"`
	OOS               *bool                            `json:"validated_oos"`
}
type researchQualityView struct {
	Available       bool                             `json:"available"`
	ReadOnly        bool                             `json:"readOnly"`
	Status          string                           `json:"status"`
	Stale           *bool                            `json:"stale"`
	AsOf            string                           `json:"asOf,omitempty"`
	ReportSHA       string                           `json:"reportSHA256,omitempty"`
	CodeID          string                           `json:"codeID,omitempty"`
	Symbols         map[string]researchQualitySymbol `json:"symbols,omitempty"`
	UnionCount      *int                             `json:"unionMinutes"`
	Overlap         *int                             `json:"overlapMinutes"`
	CommonGaps      []researchQualityInterval        `json:"commonGaps"`
	SessionCoverage string                           `json:"sessionCoverage"`
	Training        bool                             `json:"trainingEligible"`
	Execution       bool                             `json:"executionAuthorized"`
	OOS             bool                             `json:"validatedOOS"`
	Live            bool                             `json:"liveApproved"`
}

func qualityHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

// Reads only explicit research paths. No execution, broker or network capability.
func readResearchLocal(path string, limit int64) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") && filepath.Base(p) != "." {
			return nil, fmt.Errorf("hidden research path")
		}
		info, e := os.Lstat(p)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("research artifact unavailable")
		}
		if p == abs && (!info.Mode().IsRegular() || info.Size() > limit) {
			return nil, fmt.Errorf("research artifact exceeds limit")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, fmt.Errorf("research artifact exceeds limit")
	}
	return raw, nil
}

func decodeResearchQuality(raw []byte) (researchQualityDocument, error) {
	var doc researchQualityDocument
	if strictjson.Check(raw) != nil {
		return doc, fmt.Errorf("invalid quality JSON")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return doc, fmt.Errorf("invalid quality object")
	}
	t := reflect.TypeOf(doc)
	if len(fields) != t.NumField() {
		return doc, fmt.Errorf("incomplete quality object")
	}
	for i := 0; i < t.NumField(); i++ {
		if _, ok := fields[t.Field(i).Tag.Get("json")]; !ok {
			return doc, fmt.Errorf("missing quality field")
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	err := d.Decode(&doc)
	return doc, err
}

func validQualityInput(name, day string) bool {
	if map[string]bool{"report.json": true, "started.json": true, "source-manifest.json": true, "capture-status.json": true, "capture/registration.json": true, "capture/events.jsonl": true}[name] {
		return true
	}
	for _, source := range []string{"daily_research.py", "lab_supervisor.py", "research_memory.py", "local_advisor.py", "trading_audit.py"} {
		if name == "sources/"+source {
			return true
		}
	}
	for _, source := range []string{"capture_minutes.py", "decade_data.py", "intraday_screen.py", "lab_supervisor.py"} {
		if name == "capture/sources/"+source {
			return true
		}
	}
	for _, symbol := range []string{"SBER", "GAZP", "LKOH"} {
		pattern := `^capture/attempts/` + symbol + `-` + regexp.QuoteMeta(day) + `-` + regexp.QuoteMeta(day) + `--0[12]/capture/(report\.json|page-000[0-4]\.json|` + symbol + `\.json)$`
		if regexp.MustCompile(pattern).MatchString(name) {
			return true
		}
	}
	return false
}

func qualityMinute(at time.Time, day string, allowEnd bool) (int, error) {
	msk := time.FixedZone("MSK", 10800)
	start, err := time.ParseInLocation("2006-01-02", day, msk)
	_, offset := at.Zone()
	delta := at.Sub(start)
	if err != nil || offset != 10800 || at.Second() != 0 || at.Nanosecond() != 0 || delta < 0 || delta > 24*time.Hour || (!allowEnd && delta == 24*time.Hour) {
		return 0, fmt.Errorf("quality interval clock")
	}
	return int(delta / time.Minute), nil
}

func qualityIntervals(rows []researchQualityInterval, day string) (map[int]bool, error) {
	if len(rows) > 1440 {
		return nil, fmt.Errorf("quality interval budget")
	}
	out := map[int]bool{}
	previous := -1
	for _, r := range rows {
		a, e := time.Parse(time.RFC3339, r.Start)
		b, f := time.Parse(time.RFC3339, r.End)
		lo, g := qualityMinute(a, day, false)
		hi, h := qualityMinute(b, day, true)
		if e != nil || f != nil || g != nil || h != nil || hi <= lo || lo <= previous || r.Minutes != hi-lo || r.Cause != "UNKNOWN" {
			return nil, fmt.Errorf("invalid quality intervals")
		}
		for m := lo; m < hi; m++ {
			out[m] = true
		}
		previous = hi - 1
	}
	return out, nil
}

func validateQualityDocument(q researchQualityDocument, daily *researchDailyObservation) error {
	bad := fmt.Errorf("quality evidence differs")
	if daily == nil || q.Schema != "daily-market-quality-v1" || q.AsOf != daily.AsOf || q.DailySHA != daily.ReportSHA256 || q.Decision != "NO_TRADE" || q.Collection != daily.CollectionStatus || q.Coverage != "UNKNOWN" || string(q.Expected) != "null" || q.Imputed == nil || *q.Imputed != 0 || q.UnionCount == nil || len(q.Symbols) != 3 {
		return bad
	}
	for _, flag := range []*bool{q.Calendar, q.Execution, q.Live, q.Training, q.OOS} {
		if !archiveFalse(flag) {
			return bad
		}
	}
	if (q.ObservedAt == nil) != (daily.ObservedAt == nil) || (q.ObservedAt != nil && !q.ObservedAt.Equal(*daily.ObservedAt)) {
		return bad
	}
	names := []string{"daily_quality.py", "daily_research.py", "lab_supervisor.py", "research_memory.py", "local_advisor.py", "trading_audit.py", "capture_minutes.py", "decade_data.py", "intraday_screen.py"}
	if len(q.Sources) != len(names) {
		return bad
	}
	for _, name := range names {
		if !validResearchHash(q.Sources[name]) {
			return bad
		}
	}
	encoded, _ := json.Marshal(q.Sources)
	if qualityHash(append(encoded, '\n')) != q.CodeID {
		return bad
	}
	if len(q.AnalysisID) != 27 || !strings.HasPrefix(q.AnalysisID, "DQ-") {
		return bad
	}
	union := map[int]bool{}
	observed := map[string]map[int]bool{}
	rows := 0
	counts := map[string]int{}
	for _, symbol := range []string{"SBER", "GAZP", "LKOH"} {
		r, ok := q.Symbols[symbol]
		if !ok || r.Rows == nil || *r.Rows < 0 || *r.Rows > 1440 {
			return bad
		}
		counts[r.JobStatus]++
		if r.JobStatus != "CAPTURED" {
			if r.JobStatus != "NOT_REQUESTED" && !map[string]bool{"DATA_UNAVAILABLE": true, "FAILED": true, "QUEUED": true, "STARTED": true, "INTERRUPTED": true}[r.JobStatus] {
				return bad
			}
			if *r.Rows != 0 || r.First != nil || r.Last != nil || r.Span != nil || r.InternalCount != nil || r.PeerCount != nil || r.ZeroVolume != nil || r.Flat != nil || r.Internal != nil || r.Peer != nil {
				return bad
			}
			continue
		}
		if r.First == nil || r.Last == nil || r.Span == nil || r.InternalCount == nil || r.PeerCount == nil || r.ZeroVolume == nil || r.Flat == nil || r.Attempt == nil || *r.Attempt < 1 || *r.Attempt > 2 || *r.Rows < 1 || *r.ZeroVolume < 0 || *r.ZeroVolume > *r.Rows || *r.Flat < 0 || *r.Flat > *r.Rows || r.Internal == nil || r.Peer == nil {
			return bad
		}
		lo, e := qualityMinute(*r.First, q.AsOf, false)
		hi, f := qualityMinute(*r.Last, q.AsOf, false)
		missing, g := qualityIntervals(r.Internal, q.AsOf)
		if e != nil || f != nil || g != nil || hi < lo || *r.Span != hi-lo+1 || *r.InternalCount != len(missing) || *r.Rows+len(missing) != *r.Span {
			return bad
		}
		minutes := map[int]bool{}
		for m := lo; m <= hi; m++ {
			if !missing[m] {
				minutes[m] = true
				union[m] = true
			}
		}
		if len(minutes) != *r.Rows || !minutes[lo] || !minutes[hi] {
			return bad
		}
		observed[symbol] = minutes
		rows += *r.Rows
	}
	if daily.Rows == nil || rows != *daily.Rows || *q.UnionCount != len(union) || len(q.Observed) != len(observed) {
		return bad
	}
	seen := map[string]bool{}
	for _, symbol := range q.Observed {
		if observed[symbol] == nil || seen[symbol] {
			return bad
		}
		seen[symbol] = true
	}
	if daily.Requested != nil && *daily.Requested {
		if len(counts) != len(daily.Statuses) {
			return bad
		}
		for k, n := range counts {
			if daily.Statuses[k] != n {
				return bad
			}
		}
	} else if counts["NOT_REQUESTED"] != 3 {
		return bad
	}
	hasGaps := false
	overlap := 0
	for symbol, minutes := range observed {
		peer, e := qualityIntervals(q.Symbols[symbol].Peer, q.AsOf)
		if e != nil || q.Symbols[symbol].PeerCount == nil || len(peer) != *q.Symbols[symbol].PeerCount {
			return bad
		}
		for m := 0; m < 1440; m++ {
			if peer[m] != (union[m] && !minutes[m]) {
				return bad
			}
		}
		hasGaps = hasGaps || len(peer) > 0
	}
	lo, hi := 1440, -1
	for m := range union {
		if m < lo {
			lo = m
		}
		if m > hi {
			hi = m
		}
		all := len(observed) == 3
		for _, minutes := range observed {
			all = all && minutes[m]
		}
		if all {
			overlap++
		}
	}
	if len(observed) == 3 {
		if q.Overlap == nil || *q.Overlap != overlap {
			return bad
		}
	} else if q.Overlap != nil {
		return bad
	}
	if len(union) > 0 {
		common, e := qualityIntervals(q.UnionMissing, q.AsOf)
		if e != nil || q.UnionMissingCount == nil || *q.UnionMissingCount != len(common) || q.UnionMissing == nil {
			return bad
		}
		for m := 0; m < 1440; m++ {
			if common[m] != (m >= lo && m <= hi && !union[m]) {
				return bad
			}
		}
		hasGaps = hasGaps || len(common) > 0
		if q.Gaps == nil || *q.Gaps != hasGaps {
			return bad
		}
	} else if q.Gaps != nil || q.UnionMissingCount != nil || q.UnionMissing != nil {
		return bad
	}
	status := "NO_VERIFIED_OBSERVATIONS"
	if len(observed) > 0 {
		status = "PARTIAL_OBSERVATION"
	}
	if len(observed) == 3 {
		status = "OBSERVED_SCOPE_ONLY"
	}
	if hasGaps {
		status = "GAPS_REQUIRE_REVIEW"
	}
	if q.Status != status {
		return bad
	}
	return nil
}

func (d *dashboard) researchQualityView(report researchDashboardReport) researchQualityView {
	unknown := researchQualityView{ReadOnly: true, Status: "UNKNOWN", SessionCoverage: "UNKNOWN"}
	if report.DailyObservation == nil || report.snapshotSHA256 == "" {
		return unknown
	}
	root := d.researchRoot
	if root == "" {
		root = "."
	}
	day := report.DailyObservation.AsOf
	files, err := filepath.Glob(filepath.Join(root, "research/scheduled/release-runs", day+"-*/report.json"))
	if err != nil || len(files) > 64 {
		return unknown
	}
	var selected []byte
	path, digest := "", ""
	for _, file := range files {
		raw, e := readResearchLocal(file, 1<<20)
		if e != nil || strictjson.Check(raw) != nil {
			return unknown
		}
		var r struct {
			Version  int    `json:"version"`
			Snapshot string `json:"snapshot_sha256"`
			AsOf     string `json:"as_of"`
			Path     string `json:"daily_quality_path"`
			SHA      string `json:"daily_quality_sha256"`
			Code     string `json:"daily_quality_code_id"`
			Trading  *bool  `json:"trading_authority"`
			OOS      *bool  `json:"validated_oos"`
			Live     *bool  `json:"live_approved"`
		}
		if json.Unmarshal(raw, &r) != nil {
			return unknown
		}
		if r.Snapshot != report.snapshotSHA256 {
			continue
		}
		// v6 retains the v4 observation/quality schemas. This view verifies
		// quality only; the separate diagnostic review is not trading authority.
		if selected != nil || (r.Version != 4 && r.Version != 6 && r.Version != 7 && r.Version != 8 && r.Version != 9) || r.AsOf != day || !validResearchHash(r.SHA) || !validResearchHash(r.Code) || !archiveFalse(r.Trading) || !archiveFalse(r.OOS) || !archiveFalse(r.Live) {
			return unknown
		}
		if (r.Version == 7 || r.Version == 8) && !validResearchStudyReceipt(file, raw, report) {
			return unknown
		}
		if r.Version == 9 {
			if _, err := readResearchDiagnosticReceipt(file, raw, report); err != nil {
				return unknown
			}
		}
		expected := "research/daily-quality/" + day + "/" + r.Code
		if r.Path != expected {
			return unknown
		}
		selected = raw
		path = filepath.Join(root, filepath.FromSlash(expected))
		digest = r.SHA
	}
	if selected == nil {
		return unknown
	}
	raw, err := readResearchLocal(filepath.Join(path, "report.json"), 256<<10)
	if err != nil || qualityHash(raw) != digest {
		return unknown
	}
	q, err := decodeResearchQuality(raw)
	if err != nil || validateQualityDocument(q, report.DailyObservation) != nil {
		return unknown
	}
	budget := 0
	for name, hash := range q.Sources {
		b, e := readResearchLocal(filepath.Join(path, "sources", name), 1<<20)
		budget += len(b)
		if e != nil || qualityHash(b) != hash {
			return unknown
		}
	}
	if len(q.Inputs) < 8 || len(q.Inputs) > 64 || q.Inputs["report.json"] != q.DailySHA {
		return unknown
	}
	for name, hash := range q.Inputs {
		if !validQualityInput(name, day) || name == "" || filepath.ToSlash(filepath.Clean(name)) != name || strings.Contains(name, "\\") || filepath.IsAbs(name) || !validResearchHash(hash) {
			return unknown
		}
		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, ".") {
				return unknown
			}
		}
		if ext := filepath.Ext(name); ext != ".json" && ext != ".jsonl" && ext != ".py" {
			return unknown
		}
		b, e := readResearchLocal(filepath.Join(root, "research/daily-observations", day, filepath.FromSlash(name)), 2<<20)
		budget += len(b)
		if e != nil || budget > 16<<20 || qualityHash(b) != hash {
			return unknown
		}
	}
	stale, _ := researchDailyFreshness(report.DailyObservation, time.Now())
	return researchQualityView{Available: true, ReadOnly: true, Status: q.Status, Stale: stale, AsOf: q.AsOf, ReportSHA: digest, CodeID: q.CodeID, Symbols: q.Symbols, UnionCount: q.UnionCount, Overlap: q.Overlap, CommonGaps: q.UnionMissing, SessionCoverage: "UNKNOWN"}
}
