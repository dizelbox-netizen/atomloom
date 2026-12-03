package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"unicode"

	"tradertip/internal/strictjson"
)

var researchDiagnosticID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,160}$`)
var researchQuestionID = regexp.MustCompile(`^H-[a-f0-9]{24}$`)

type researchDiagnosticReference struct {
	ID       string `json:"id"`
	Evidence string `json:"evidence_sha256"`
	Review   string `json:"review_id"`
}

type researchQuestionSource struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Diagnostic  string `json:"diagnostic_id"`
	Environment string `json:"environment"`
	Status      string `json:"status"`
	Statement   string `json:"statement"`
	Next        string `json:"next_action"`
	Stop        string `json:"stop_rule"`
	Context     string `json:"source_context_id"`
	Execution   *bool  `json:"execution_authorized"`
}

type researchQuestionRole struct {
	JobID     string `json:"jobID"`
	Role      string `json:"role"`
	ReportSHA string `json:"reportSHA256"`
}

type researchQuestionView struct {
	ID         string                 `json:"id"`
	Kind       string                 `json:"kind"`
	Diagnostic string                 `json:"diagnosticID"`
	Statement  string                 `json:"statement"`
	Next       string                 `json:"nextAction"`
	Stop       string                 `json:"stopRule"`
	Context    string                 `json:"sourceContextID"`
	Roles      []researchQuestionRole `json:"roles"`
}

type researchWorkDiagnostics struct {
	Schema     string                        `json:"schema"`
	Available  bool                          `json:"available"`
	ContextSHA string                        `json:"contextSHA256,omitempty"`
	ReceiptSHA string                        `json:"receiptSHA256,omitempty"`
	References []researchDiagnosticReference `json:"references,omitempty"`
	Questions  []researchQuestionView        `json:"questions"`
	Training   bool                          `json:"trainingEligible"`
	Execution  bool                          `json:"executionAuthorized"`
	OOS        bool                          `json:"validatedOOS"`
	Live       bool                          `json:"liveApproved"`
}

type researchDiagnosticPublication struct {
	ContextSHA          string                        `json:"context_sha256"`
	Schema              string                        `json:"schema"`
	Decision            string                        `json:"decision"`
	References          []researchDiagnosticReference `json:"references"`
	Reviews             []json.RawMessage             `json:"reviews"`
	Open                []json.RawMessage             `json:"open_questions"`
	Execution           *bool                         `json:"execution_authorized"`
	Training            *bool                         `json:"training_eligible"`
	OOS                 *bool                         `json:"validated_oos"`
	Live                *bool                         `json:"live_approved"`
	Runs                *int                          `json:"new_financial_runs"`
	receiptSHA, fileSHA string
}

func researchDiagnosticJSON(raw []byte) bool {
	if strictjson.Check(raw) != nil {
		return false
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	var walk func(any, int) bool
	walk = func(value any, depth int) bool {
		if depth > 64 {
			return false
		}
		switch node := value.(type) {
		case map[string]any:
			for key, child := range node {
				switch key {
				case "execution_authorized", "training_eligible", "validated_oos", "live_approved", "live_authorized", "executionAuthorized", "trainingEligible", "validatedOOS", "liveApproved":
					if child != false {
						return false
					}
				}
				if !walk(child, depth+1) {
					return false
				}
			}
		case []any:
			for _, child := range node {
				if !walk(child, depth+1) {
					return false
				}
			}
		}
		return true
	}
	return walk(value, 0)
}

// This verifies a retained publication binding. Hashes do not authenticate the
// producer or make its data eligible for training, execution or OOS promotion.
func readResearchDiagnosticReceipt(file string, raw []byte, report researchDashboardReport) (*researchDiagnosticPublication, error) {
	bad := fmt.Errorf("diagnostic publication unavailable")
	var receipt struct {
		Version    int                           `json:"version"`
		Context    string                        `json:"diagnostic_context_sha256"`
		References []researchDiagnosticReference `json:"diagnostic_refs"`
		Count      *int                          `json:"diagnostic_count"`
		Snapshot   string                        `json:"snapshot_sha256"`
		Day        string                        `json:"as_of"`
		Runs       *int                          `json:"new_experiment_runs"`
		Trading    *bool                         `json:"trading_authority"`
		OOS        *bool                         `json:"validated_oos"`
		Live       *bool                         `json:"live_approved"`
	}
	if !researchDiagnosticJSON(raw) || json.Unmarshal(raw, &receipt) != nil || receipt.Version != 9 || report.DailyObservation == nil ||
		receipt.Snapshot != report.snapshotSHA256 || receipt.Day != report.DailyObservation.AsOf || !validResearchHash(receipt.Context) ||
		receipt.Count == nil || *receipt.Count < 1 || *receipt.Count > 32 || *receipt.Count != len(receipt.References) ||
		receipt.Runs == nil || *receipt.Runs != 0 || !archiveFalse(receipt.Trading) || !archiveFalse(receipt.OOS) || !archiveFalse(receipt.Live) {
		return nil, bad
	}
	context, err := readResearchLocal(filepath.Join(filepath.Dir(file), "diagnostic-context.json"), 4<<20)
	if err != nil || qualityHash(context) != receipt.Context || !researchDiagnosticJSON(context) {
		return nil, bad
	}
	var saved researchDiagnosticPublication
	if json.Unmarshal(context, &saved) != nil || saved.Decision != "NO_TRADE" || !validResearchHash(saved.ContextSHA) ||
		!reflect.DeepEqual(saved.References, receipt.References) || len(saved.Reviews) != len(saved.References) || len(saved.Open) > 128 ||
		saved.Runs == nil || *saved.Runs != 0 || !archiveFalse(saved.Execution) || !archiveFalse(saved.Training) || !archiveFalse(saved.OOS) || !archiveFalse(saved.Live) {
		return nil, bad
	}
	if len(report.ResearchOutcomes) > 0 {
		if !validResearchStudyReceipt(file, raw, report) {
			return nil, bad
		}
	} else if saved.Schema != "price-diagnostic-context-v1" {
		return nil, bad
	}
	seen := map[string]bool{}
	for _, ref := range saved.References {
		if !researchDiagnosticID.MatchString(ref.ID) || seen[ref.ID] || !validResearchHash(ref.Evidence) || !strings.HasPrefix(ref.Review, "DR-") || !validResearchHash(strings.TrimPrefix(ref.Review, "DR-")) {
			return nil, bad
		}
		seen[ref.ID] = true
	}
	saved.receiptSHA, saved.fileSHA = qualityHash(raw), receipt.Context
	return &saved, nil
}

func researchQuestionText(value string, limit int) bool {
	if value == "" || len(value) > limit {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

func volumeQuestions(publication *researchDiagnosticPublication) ([]researchQuestionSource, bool) {
	refs := map[string]researchDiagnosticReference{}
	for _, ref := range publication.References {
		refs[ref.ID] = ref
	}
	open := map[string]json.RawMessage{}
	for _, raw := range publication.Open {
		var id struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &id) != nil || !researchQuestionID.MatchString(id.ID) || open[id.ID] != nil {
			return nil, false
		}
		open[id.ID] = raw
	}
	questions := []researchQuestionSource{}
	questionSeen := map[string]bool{}
	seen := map[string]bool{}
	for _, raw := range publication.Reviews {
		var review struct {
			ID         string            `json:"diagnostic_id"`
			Kind       string            `json:"kind"`
			Evidence   string            `json:"evidence_sha256"`
			Context    string            `json:"source_context_id"`
			Status     string            `json:"status"`
			Decision   string            `json:"decision"`
			Hypotheses []json.RawMessage `json:"hypotheses"`
			Gates      []string          `json:"gate_reasons"`
		}
		if json.Unmarshal(raw, &review) != nil {
			return nil, false
		}
		ref, registered := refs[review.ID]
		if !registered || ref.Evidence != review.Evidence || seen[review.ID] || review.Decision != "NO_TRADE" {
			return nil, false
		}
		seen[review.ID] = true
		if review.Kind != "VOLUME_SOURCE" {
			continue
		}
		gates := map[string]bool{}
		for _, gate := range review.Gates {
			gates[gate] = true
		}
		if review.Status != "RECORDED_DIAGNOSTIC" || !validResearchHash(review.Context) || len(review.Hypotheses) < 1 || len(review.Hypotheses) > 4 ||
			!gates["HISTORICAL_AVAILABILITY_UNVERIFIED"] || !gates["LEGACY_UNITS_UNVERIFIED"] || !gates["CALENDAR_LIQUIDITY_UNVERIFIED"] || !gates["INDEPENDENT_EDGE_UNVALIDATED"] {
			return nil, false
		}
		for _, raw := range review.Hypotheses {
			var question researchQuestionSource
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&question) != nil || questionSeen[question.ID] || !researchQuestionID.MatchString(question.ID) || question.Diagnostic != review.ID || question.Context != review.Context ||
				question.Status != "PROPOSED" || question.Environment != "OFFLINE_REGISTERED_RESEARCH" || !archiveFalse(question.Execution) ||
				!researchQuestionText(question.Kind, 80) || !researchQuestionText(question.Statement, 1024) || !researchQuestionText(question.Next, 4096) || !researchQuestionText(question.Stop, 4096) {
				return nil, false
			}
			var a, b any
			if json.Unmarshal(raw, &a) != nil || json.Unmarshal(open[question.ID], &b) != nil || !reflect.DeepEqual(a, b) {
				return nil, false
			}
			questionSeen[question.ID] = true
			questions = append(questions, question)
		}
	}
	return questions, len(questions) > 0 && len(questions) <= 32
}

func readResearchWorkDiagnostics(root string, report researchDashboardReport, tasks []researchWorkTask) *researchWorkDiagnostics {
	unknown := &researchWorkDiagnostics{Schema: "research-work-diagnostic-view-v1", Questions: []researchQuestionView{}}
	type roleEvidence struct {
		Task       researchWorkTask
		Context    string                        `json:"diagnostic_context_sha256"`
		References []researchDiagnosticReference `json:"diagnostic_references"`
		Questions  []json.RawMessage             `json:"diagnostic_questions"`
	}
	evidence := []roleEvidence{}
	volume := false
	for _, task := range tasks {
		if task.ReportSHA == nil {
			continue
		}
		raw, err := readResearchLocal(filepath.Join(root, "research/lab-work/results", task.ID, "report.json"), 256<<10)
		var value roleEvidence
		if err != nil || !researchDiagnosticJSON(raw) || json.Unmarshal(raw, &value) != nil || qualityHash(raw) != *task.ReportSHA {
			return unknown
		}
		value.Task = task
		if len(value.Questions) > 128 || len(value.Questions) > 0 && !validResearchHash(value.Context) {
			return unknown
		}
		for _, raw := range value.Questions {
			var q struct {
				Kind string `json:"kind"`
			}
			if json.Unmarshal(raw, &q) != nil {
				return unknown
			}
			if q.Kind == "legacy_volume_provenance" || q.Kind == "historical_availability_calendar_liquidity" || q.Kind == "volume_source_disagreement" || q.Kind == "volume_nonzero_observation" {
				volume = true
			}
		}
		evidence = append(evidence, value)
	}
	if !volume {
		return nil
	}
	if report.DailyObservation == nil {
		return unknown
	}
	files, err := filepath.Glob(filepath.Join(root, "research/scheduled/release-runs", report.DailyObservation.AsOf+"-*/report.json"))
	if err != nil || len(files) > 64 {
		return unknown
	}
	var publication *researchDiagnosticPublication
	for _, file := range files {
		raw, err := readResearchLocal(file, 1<<20)
		var header struct {
			Snapshot string `json:"snapshot_sha256"`
		}
		if err != nil || strictjson.Check(raw) != nil || json.Unmarshal(raw, &header) != nil {
			return unknown
		}
		if header.Snapshot != report.snapshotSHA256 {
			continue
		}
		if publication != nil {
			return unknown
		}
		publication, err = readResearchDiagnosticReceipt(file, raw, report)
		if err != nil {
			return unknown
		}
	}
	if publication == nil {
		return unknown
	}
	questions, ok := volumeQuestions(publication)
	if !ok {
		return unknown
	}
	view := &researchWorkDiagnostics{Schema: unknown.Schema, Available: true, ContextSHA: publication.fileSHA, ReceiptSHA: publication.receiptSHA, References: publication.References, Questions: []researchQuestionView{}}
	for _, question := range questions {
		item := researchQuestionView{ID: question.ID, Kind: question.Kind, Diagnostic: question.Diagnostic, Statement: question.Statement, Next: question.Next, Stop: question.Stop, Context: question.Context, Roles: []researchQuestionRole{}}
		for _, role := range evidence {
			// The worker retains older jobs. Only the current publication contributes
			// question provenance; historical task summaries remain visible separately.
			if role.Context != publication.ContextSHA {
				continue
			}
			if !reflect.DeepEqual(role.References, publication.References) || len(role.Questions) != len(publication.Open) {
				return unknown
			}
			for i := range role.Questions {
				var actual, expected any
				if json.Unmarshal(role.Questions[i], &actual) != nil || json.Unmarshal(publication.Open[i], &expected) != nil || !reflect.DeepEqual(actual, expected) {
					return unknown
				}
			}
			item.Roles = append(item.Roles, researchQuestionRole{role.Task.ID, role.Task.Role, *role.Task.ReportSHA})
		}
		if len(item.Roles) == 0 {
			return unknown
		}
		view.Questions = append(view.Questions, item)
	}
	return view
}
