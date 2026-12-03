package behavior

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

const RuntimeSchema = "behavior-runtime-v1"
const RuntimeMaxBytes = 32 << 20

type RuntimeRecord struct {
	Status  string    `json:"status"`
	Issue   string    `json:"issue"`
	At      time.Time `json:"at"`
	Context string    `json:"context"`
}

type runtimeDocument struct {
	Schema     string                   `json:"schema"`
	Scope      string                   `json:"scope"`
	Parameters string                   `json:"parameters"`
	Records    map[string]RuntimeRecord `json:"records"`
}
type RuntimeSnapshot struct {
	raw, id    string
	parameters *ParametersSnapshot
	records    map[string]RuntimeRecord
	contexts   map[string]*ContextSnapshot
}

var runtimeIssue = regexp.MustCompile(`^[a-z][a-z0-9_]{0,95}$`)

func CaptureRuntime(p *ParametersSnapshot, records map[string]RuntimeRecord) (*RuntimeSnapshot, error) {
	return CaptureRuntimeWithContexts(p, records, nil)
}

// CaptureRuntimeWithContexts reuses in-process contexts verified at capture.
// Any record with only wire bytes is fully checked against the passport.
func CaptureRuntimeWithContexts(p *ParametersSnapshot, records map[string]RuntimeRecord, checked map[string]*ContextSnapshot) (*RuntimeSnapshot, error) {
	if p == nil || p.raw == "" {
		return nil, fmt.Errorf("behavior_runtime_parameters_missing")
	}
	owned := map[string]RuntimeRecord{}
	for ticker := range records {
		if p.passports[ticker] == nil {
			return nil, fmt.Errorf("behavior_runtime_extra_symbols")
		}
	}
	for _, ticker := range p.Info().Tickers {
		r, ok := records[ticker]
		if !ok {
			r = RuntimeRecord{Status: "UNOBSERVED"}
		}
		if context := checked[ticker]; context != nil {
			if r.Context != "" && r.Context != context.raw {
				return nil, fmt.Errorf("behavior_runtime_context_transplanted")
			}
			r.Context = context.raw
		}
		owned[ticker] = r
	}
	for ticker := range checked {
		if _, exists := owned[ticker]; !exists {
			return nil, fmt.Errorf("behavior_runtime_extra_symbols")
		}
	}
	doc := runtimeDocument{RuntimeSchema, "captured_context_and_parameters", p.raw, owned}
	return sealRuntime(doc, p, checked)
}
func ParseRuntime(raw []byte) (*RuntimeSnapshot, error) {
	var doc runtimeDocument
	if e := strictContextJSON(raw, &doc, RuntimeMaxBytes); e != nil {
		return nil, e
	}
	if doc.Schema != RuntimeSchema || doc.Scope != "captured_context_and_parameters" {
		return nil, fmt.Errorf("behavior_runtime_schema_invalid")
	}
	p, e := ParseParameters([]byte(doc.Parameters))
	if e != nil {
		return nil, e
	}
	view, e := sealRuntime(doc, p, nil)
	if e != nil {
		return nil, e
	}
	if view.raw != string(raw) {
		return nil, fmt.Errorf("behavior_runtime_noncanonical")
	}
	return view, nil
}

func sealRuntime(doc runtimeDocument, p *ParametersSnapshot, checked map[string]*ContextSnapshot) (*RuntimeSnapshot, error) {
	tickers := p.Info().Tickers
	if len(doc.Records) != len(tickers) {
		return nil, fmt.Errorf("behavior_runtime_symbols_missing")
	}
	contexts := map[string]*ContextSnapshot{}
	for _, ticker := range tickers {
		r, ok := doc.Records[ticker]
		if !ok || r.Issue != "" && !runtimeIssue.MatchString(r.Issue) {
			return nil, fmt.Errorf("behavior_runtime_record_invalid")
		}
		switch r.Status {
		case "CONTEXT_READY":
			if r.Issue != "" || r.At.IsZero() || r.Context == "" {
				return nil, fmt.Errorf("behavior_runtime_ready_without_inputs")
			}
			c := checked[ticker]
			if c == nil {
				var e error
				c, e = ParseContext([]byte(r.Context), p)
				if e != nil {
					return nil, e
				}
			}
			ev := c.evidence
			if c.raw != r.Context || ev == nil || ev.Ticker != ticker || !ev.At.Equal(r.At) || ev.PassportID != p.PassportID(ticker) {
				return nil, fmt.Errorf("behavior_runtime_context_transplanted")
			}
			contexts[ticker] = c
		case "CONTEXT_BLOCKED":
			if r.Context != "" || r.At.IsZero() {
				return nil, fmt.Errorf("behavior_runtime_block_invalid")
			}
		case "UNOBSERVED":
			if r.Context != "" || r.Issue != "" || !r.At.IsZero() {
				return nil, fmt.Errorf("behavior_runtime_unobserved_invalid")
			}
		default:
			return nil, fmt.Errorf("behavior_runtime_status_invalid")
		}
	}
	raw, e := json.Marshal(doc)
	if e != nil || len(raw) > RuntimeMaxBytes {
		return nil, fmt.Errorf("behavior runtime exceeds budget")
	}
	return &RuntimeSnapshot{string(raw), parametersHash(raw), p, doc.Records, contexts}, nil
}
func (s *RuntimeSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *RuntimeSnapshot) ID() string {
	if s == nil {
		return ""
	}
	return s.id
}
func (s *RuntimeSnapshot) Parameters() *ParametersSnapshot {
	if s == nil {
		return nil
	}
	return s.parameters
}
func (s *RuntimeSnapshot) Context(ticker string) *ContextSnapshot {
	if s == nil {
		return nil
	}
	return s.contexts[ticker]
}
func (s *RuntimeSnapshot) PriorsAt(at time.Time) (map[string]Prior, map[string]string, error) {
	if s == nil || at.IsZero() {
		return nil, nil, fmt.Errorf("behavior_runtime_observation_missing")
	}
	priors := map[string]Prior{}
	states := map[string]string{}
	for _, ticker := range s.parameters.Info().Tickers {
		r := s.records[ticker]
		if r.At.After(at) {
			return nil, nil, fmt.Errorf("behavior_runtime_observation_before_source")
		}
		c := s.contexts[ticker]
		if r.Status == "CONTEXT_READY" && c != nil && c.evidence.ValidateAt(ticker, at) == nil {
			b := c.evidence
			priors[ticker] = Prior{MinScoreAdd: b.MinScoreAdd, VetoLong: b.VetoLong, VetoShort: b.VetoShort, Why: b.Why}
			states[ticker] = b.StateID
		} else {
			issue := r.Issue
			if issue == "" {
				issue = "behavior_context_missing_or_expired"
			}
			priors[ticker] = Prior{VetoLong: true, VetoShort: true, Why: "поведение: контекст не подтверждён (" + issue + ")"}
			states[ticker] = ""
		}
	}
	return priors, states, nil
}
func (s *RuntimeSnapshot) HoldsAt(at time.Time) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("behavior_runtime_missing")
	}
	if e := s.parameters.CheckAvailableAt(at); e != nil {
		return nil, e
	}
	_, states, e := s.PriorsAt(at)
	if e != nil {
		return nil, e
	}
	holds := []string{"behavior_source_and_session_attestation_missing", "behavior_passport_input_provenance_unverified"}
	for _, state := range states {
		if state == "" {
			holds = append(holds, "behavior_context_no_trade")
			break
		}
	}
	return holds, nil
}
