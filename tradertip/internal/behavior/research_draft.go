package behavior

// A research artifact is never written to the active stock-behavior.json path.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/strictjson"
)

const StudyDraftSchema = "behavior-study-draft-v1"
const StudyDraftMaxBytes = 16 << 20

type StudyInput struct {
	Source string `json:"source"`
	Status string `json:"status"`
	SHA256 string `json:"normalizedBarsSHA256"`
	Rows   int    `json:"rows"`
	First  string `json:"first"`
	Last   string `json:"last"`
}
type StudyDraftReceipt struct {
	ID                  string `json:"id"`
	Schema              string `json:"schema"`
	Status              string `json:"status"`
	DatasetID           string `json:"datasetID"`
	PolicyID            string `json:"policyID"`
	SummarySHA256       string `json:"summarySHA256"`
	Tickers             int    `json:"tickers"`
	TrainingEligible    bool   `json:"trainingEligible"`
	ExecutionAuthorized bool   `json:"executionAuthorized"`
	ValidatedOOS        bool   `json:"validatedOOS"`
	LiveApproved        bool   `json:"liveApproved"`
}
type studyDraft struct {
	Schema              string                  `json:"schema"`
	Scope               string                  `json:"scope"`
	Rules               *File                   `json:"candidateRules"`
	GapDescriptions     map[string][][2]float64 `json:"gapDescriptions"`
	Inputs              map[string]StudyInput   `json:"inputs"`
	DatasetID           string                  `json:"datasetID"`
	Policy              json.RawMessage         `json:"policy"`
	PolicyID            string                  `json:"policyID"`
	Report              string                  `json:"reportMarkdown"`
	Summary             json.RawMessage         `json:"summary"`
	TrainingEligible    bool                    `json:"trainingEligible"`
	ExecutionAuthorized bool                    `json:"executionAuthorized"`
	ValidatedOOS        bool                    `json:"validatedOOS"`
	LiveApproved        bool                    `json:"liveApproved"`
}

// Reject restricted names lexically before the first filesystem observation.
// Existing parents are inspected from root to child without following links.
func studySafePath(name string, createDirectories bool) (string, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return "", fmt.Errorf("behavior research: INVALID_PATH")
	}
	var parts []string
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") {
			return "", fmt.Errorf("behavior research: RESTRICTED_PATH")
		}
		parts = append(parts, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	for _, part := range []string{"Library/Keychains", "Library/Cookies", "Library/Safari", "Library/Messages", "Library/Mail", "Library/Preferences/jetbrains", "Library/Caches/JetBrains", "Library/Logs/JetBrains", "Library/Application Support/Google/Chrome", "Library/Application Support/Firefox", "Library/Application Support/BraveSoftware", "Library/Application Support/Microsoft Edge", "Library/Application Support/Code", "Library/Application Support/JetBrains"} {
		if strings.Contains(filepath.ToSlash(abs), "/"+part) {
			return "", fmt.Errorf("behavior research: RESTRICTED_PATH")
		}
	}
	for i := len(parts) - 1; i >= 0; i-- {
		info, e := os.Lstat(parts[i])
		if os.IsNotExist(e) && createDirectories {
			e = os.Mkdir(parts[i], 0700)
			if e == nil {
				info, e = os.Lstat(parts[i])
			}
		}
		if e != nil {
			return "", e
		}
		if info.Mode()&os.ModeSymlink != 0 || (i > 0 || createDirectories) && !info.IsDir() {
			return "", fmt.Errorf("behavior research: UNSAFE_PATH")
		}
	}
	return abs, nil
}

func ReadStudyMember(path string, maximum int64) (raw []byte, err error) {
	abs, err := studySafePath(path, false)
	if err != nil {
		return nil, err
	}
	before, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > maximum {
		return nil, fmt.Errorf("behavior research: SOURCE_SIZE_OR_TYPE")
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer func() {
		if e := f.Close(); err == nil && e != nil {
			err = e
		}
	}()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(before, opened) {
		return nil, fmt.Errorf("behavior research: SOURCE_CHANGED")
	}
	raw, err = io.ReadAll(io.LimitReader(f, maximum+1))
	if err != nil || int64(len(raw)) > maximum {
		return nil, fmt.Errorf("behavior research: SOURCE_READ_OR_BUDGET")
	}
	after, e := f.Stat()
	_, pathErr := studySafePath(abs, false)
	if pathErr != nil {
		return nil, fmt.Errorf("behavior research: SOURCE_CHANGED")
	}
	named, e2 := os.Lstat(abs)
	if e != nil || pathErr != nil || e2 != nil || !os.SameFile(before, after) || !os.SameFile(before, named) || before.Size() != int64(len(raw)) || before.Size() != after.Size() || before.Size() != named.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(named.ModTime()) {
		return nil, fmt.Errorf("behavior research: SOURCE_CHANGED")
	}
	return raw, nil
}

func studyDraftReceipt(d studyDraft, id string) StudyDraftReceipt {
	return StudyDraftReceipt{ID: id, Schema: StudyDraftSchema, Status: "RESEARCH_ONLY", DatasetID: d.DatasetID, PolicyID: d.PolicyID, SummarySHA256: parametersHash(d.Summary), Tickers: len(d.Rules.Tickers)}
}

func validateStudyDraft(d studyDraft) error {
	bad := func() error { return fmt.Errorf("behavior research: INVALID_DRAFT") }
	if d.Schema != StudyDraftSchema || d.Scope != "research_only" || d.TrainingEligible || d.ExecutionAuthorized || d.ValidatedOOS || d.LiveApproved || d.Rules == nil || d.Rules.Schema != Schema || d.Rules.Built.IsZero() || len(d.Rules.Tickers) == 0 || len(d.Rules.Tickers) > 8192 || len(d.Inputs) > 8192 || len(d.Report) > 1<<20 || len(d.Summary) == 0 || len(d.Summary) > 2<<20 || strictjson.Check(d.Summary) != nil || len(d.GapDescriptions) != len(d.Rules.Tickers) {
		return bad()
	}
	policy, _ := json.Marshal(PolicySnapshot())
	inputs, e := json.Marshal(d.Inputs)
	if e != nil || !bytes.Equal(policy, d.Policy) || parametersHash(policy) != d.PolicyID || parametersHash(inputs) != d.DatasetID {
		return bad()
	}
	for ticker, s := range d.Rules.Tickers {
		input, ok := d.Inputs[ticker]
		if !ok || input.Status != "STUDIED" || s.ValidateAt(ticker, d.Rules.Built) != nil || input.Rows != s.Days || input.First != s.First.Format("2006-01-02") || input.Last != s.Last.Format("2006-01-02") || len(input.SHA256) != 64 || len(d.GapDescriptions[ticker]) != len(s.Gaps) {
			return bad()
		}
		for _, c := range input.SHA256 {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return bad()
			}
		}
		if input.Source != "DAILY_CACHE" && input.Source != "RAW_AGGREGATE_UNATTESTED" {
			return bad()
		}
	}
	for ticker, input := range d.Inputs {
		if d.Rules.Tickers[ticker] == nil && (input.Status != "MISSING" && input.Status != "INSUFFICIENT") {
			return bad()
		}
	}
	return nil
}

func SaveStudyDraft(dataDir string, f *File, inputs map[string]StudyInput, report, summary []byte) (StudyDraftReceipt, error) {
	policy, _ := json.Marshal(PolicySnapshot())
	inputRaw, err := json.Marshal(inputs)
	if err != nil {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: INPUT_ENCODING")
	}
	d := studyDraft{Schema: StudyDraftSchema, Scope: "research_only", Rules: f, GapDescriptions: map[string][][2]float64{}, Inputs: inputs, DatasetID: parametersHash(inputRaw), Policy: policy, PolicyID: parametersHash(policy), Report: string(report), Summary: append(json.RawMessage(nil), summary...)}
	if f != nil {
		for ticker, s := range f.Tickers {
			if s != nil {
				d.GapDescriptions[ticker] = make([][2]float64, len(s.Gaps))
				for i, g := range s.Gaps {
					d.GapDescriptions[ticker][i] = [2]float64{g.Lo, g.Hi}
				}
			}
		}
	}
	if err := validateStudyDraft(d); err != nil {
		return StudyDraftReceipt{}, err
	}
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > StudyDraftMaxBytes {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_ENCODING_OR_BUDGET")
	}
	id := parametersHash(raw)
	parent, err := studySafePath(filepath.Join(dataDir, "behavior", "research-drafts"), true)
	if err != nil {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_DIRECTORY_UNAVAILABLE_OR_UNSAFE")
	}
	path := filepath.Join(parent, id+".json")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		existing, e := ReadStudyMember(path, StudyDraftMaxBytes)
		if e != nil || !bytes.Equal(raw, existing) {
			return StudyDraftReceipt{}, fmt.Errorf("behavior research: EXISTING_DRAFT_DIFFERS")
		}
	} else {
		if err != nil {
			return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_CREATE")
		}
		n, e := file.Write(raw)
		var syncErr error
		if e == nil && n == len(raw) {
			syncErr = file.Sync()
		}
		closeErr := file.Close()
		if e != nil || n != len(raw) || syncErr != nil || closeErr != nil {
			return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_WRITE_SYNC_OR_CLOSE")
		}
	}
	dir, err := os.Open(parent)
	if err != nil {
		return StudyDraftReceipt{}, err
	}
	err = dir.Sync()
	closed := dir.Close()
	if err != nil {
		return StudyDraftReceipt{}, err
	}
	if closed != nil {
		return StudyDraftReceipt{}, closed
	}
	return studyDraftReceipt(d, id), nil
}

func InspectStudyDraft(dataDir, id string) (StudyDraftReceipt, error) {
	if len(id) != 64 {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_ID")
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_ID")
		}
	}
	raw, err := ReadStudyMember(filepath.Join(dataDir, "behavior", "research-drafts", id+".json"), StudyDraftMaxBytes)
	if err != nil || parametersHash(raw) != id || strictjson.Check(raw) != nil {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_BYTES_INVALID")
	}
	var d studyDraft
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || validateStudyDraft(d) != nil {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_INVALID")
	}
	canonical, _ := json.Marshal(d)
	if !bytes.Equal(raw, canonical) {
		return StudyDraftReceipt{}, fmt.Errorf("behavior research: DRAFT_NONCANONICAL")
	}
	return studyDraftReceipt(d, id), nil
}
