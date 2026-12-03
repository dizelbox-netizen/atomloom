package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/durablefile"
)

const sandboxCandidateSchema = "ai-sandbox-candidate-v1"
const sandboxReviewSchema = "ai-sandbox-technical-review-v1"
const sandboxObservationScope = "BROKER_SANDBOX_OBSERVATION_ONLY"

var ErrSandboxModelNotAdmitted = errors.New("AI model not admitted for broker sandbox observation")

type SandboxCandidateOptions struct {
	Tickers    []string `json:"tickers"`
	Classifier bool     `json:"require_classifier"`
	Forecast   bool     `json:"require_forecast"`
}
type sandboxCandidateAnchor struct {
	Day     string `json:"day"`
	Attempt string `json:"attempt"`
	Start   string `json:"start"`
}
type sandboxCandidateDocument struct {
	Schema     string                  `json:"schema"`
	Scope      string                  `json:"scope"`
	Parameters string                  `json:"parameters"`
	Options    SandboxCandidateOptions `json:"options"`
	Anchor     *sandboxCandidateAnchor `json:"anchor,omitempty"`
}
type SandboxCandidateInfo struct {
	ID                  string                  `json:"id"`
	ParametersID        string                  `json:"parameters_id"`
	Scope               string                  `json:"scope"`
	Options             SandboxCandidateOptions `json:"options"`
	NativeAttemptBound  bool                    `json:"native_attempt_bound"`
	ValidatedOOS        bool                    `json:"validated_oos"`
	ExecutionAuthorized bool                    `json:"execution_authorized"`
	LiveApproved        bool                    `json:"live_approved"`
}
type SandboxTechnicalReview struct {
	Schema                  string    `json:"schema"`
	Scope                   string    `json:"scope"`
	CandidateID             string    `json:"candidate_id"`
	ParametersID            string    `json:"parameters_id"`
	At                      time.Time `json:"at"`
	EligibleForObservation  bool      `json:"eligible_for_observation"`
	Rejections              []string  `json:"rejections"`
	MissingEconomicEvidence []string  `json:"missing_economic_evidence"`
	ValidatedOOS            bool      `json:"validated_oos"`
	ExecutionAuthorized     bool      `json:"execution_authorized"`
	LiveApproved            bool      `json:"live_approved"`
}

func sandboxCandidateRoot(cfg Config) string { return filepath.Join(cfg.BaseDir(), "model-candidates") }
func sandboxObjectPath(cfg Config, id string) string {
	return filepath.Join(sandboxCandidateRoot(cfg), "objects", id[:2], id)
}
func sandboxReadObject(ctx context.Context, cfg Config, id string, limit int64) ([]byte, error) {
	if !trainingDigest(id) {
		return nil, fmt.Errorf("invalid sandbox object reference")
	}
	raw, err := trainingReadContext(ctx, sandboxObjectPath(cfg, id), limit)
	if err != nil {
		return nil, err
	}
	if trainingHash(raw) != id {
		return nil, fmt.Errorf("sandbox model object unavailable or changed")
	}
	return raw, nil
}
func sandboxPutObject(ctx context.Context, cfg Config, raw []byte) (string, error) {
	if len(raw) == 0 || len(raw) > ParametersMaxBytes {
		return "", fmt.Errorf("sandbox object outside byte boundary")
	}
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	id := trainingHash(raw)
	path := sandboxObjectPath(cfg, id)
	if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
		return "", err
	}
	old, err := trainingReadContext(ctx, path, ParametersMaxBytes)
	if err == nil {
		if trainingHash(old) != id {
			return "", fmt.Errorf("sandbox object corrupted")
		}
		return id, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if err := trainingMkdir(filepath.Dir(path)); err != nil {
		return "", err
	}
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		return "", err
	}
	return id, nil
}
func normalizeSandboxOptions(v SandboxCandidateOptions) (SandboxCandidateOptions, error) {
	if !v.Classifier && !v.Forecast || len(v.Tickers) == 0 || len(v.Tickers) > 4096 {
		return v, fmt.Errorf("explicit minimum model requirements and ticker universe required")
	}
	v.Tickers = append([]string(nil), v.Tickers...)
	sort.Strings(v.Tickers)
	for i, t := range v.Tickers {
		if !trainingTicker(t) || i > 0 && v.Tickers[i-1] == t {
			return v, fmt.Errorf("invalid or duplicate sandbox ticker")
		}
	}
	return v, nil
}

// Importing an immutable research artifact is useful for virtual experiments.
// Its missing native origin/economic evidence remains explicit. Training never
// calls this import or selects a generation, and this API grants no LIVE right.
func (s *AIStrategy) StageSandboxResearchCandidateContext(parent context.Context, parameters []byte, options SandboxCandidateOptions) (SandboxCandidateInfo, error) {
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return SandboxCandidateInfo{}, err
	}
	defer cancel()
	ctx = withResearchCapture(ctx, nil)
	return stageSandboxCandidateContext(ctx, s.cfg, parameters, options, nil)
}
func stageSandboxCandidateContext(ctx context.Context, cfg Config, parameters []byte, options SandboxCandidateOptions, anchor *sandboxCandidateAnchor) (SandboxCandidateInfo, error) {
	p, err := ParseParameters(parameters)
	if err != nil {
		return SandboxCandidateInfo{}, err
	}
	options, err = normalizeSandboxOptions(options)
	if err != nil {
		return SandboxCandidateInfo{}, err
	}
	if anchor != nil && (!dailyAttemptIdentity(anchor.Attempt) || !trainingDigest(anchor.Start)) {
		return SandboxCandidateInfo{}, fmt.Errorf("invalid candidate attempt anchor")
	}
	object, err := sandboxPutObject(ctx, cfg, parameters)
	if err != nil {
		return SandboxCandidateInfo{}, err
	}
	doc := sandboxCandidateDocument{Schema: sandboxCandidateSchema, Scope: sandboxObservationScope, Parameters: object, Options: options, Anchor: anchor}
	raw, err := json.Marshal(doc)
	if err != nil {
		return SandboxCandidateInfo{}, err
	}
	id, err := sandboxPutObject(ctx, cfg, raw)
	if err != nil {
		return SandboxCandidateInfo{}, err
	}
	return SandboxCandidateInfo{ID: id, ParametersID: p.id, Scope: sandboxObservationScope, Options: options, NativeAttemptBound: anchor != nil}, nil
}
func readSandboxCandidateContext(ctx context.Context, cfg Config, id string) (sandboxCandidateDocument, *ParametersSnapshot, error) {
	var doc sandboxCandidateDocument
	raw, err := sandboxReadObject(ctx, cfg, id, 1<<20)
	if err != nil {
		return doc, nil, err
	}
	if trainingJSON(raw, &doc) != nil || doc.Schema != sandboxCandidateSchema || doc.Scope != sandboxObservationScope || !trainingDigest(doc.Parameters) {
		return doc, nil, fmt.Errorf("invalid sandbox candidate")
	}
	normalized, err := normalizeSandboxOptions(doc.Options)
	if err != nil {
		return doc, nil, err
	}
	canonical, err := json.Marshal(normalized)
	original, _ := json.Marshal(doc.Options)
	if err != nil || string(canonical) != string(original) {
		return doc, nil, fmt.Errorf("noncanonical sandbox options")
	}
	if doc.Anchor != nil {
		d, e := time.ParseInLocation("2006-01-02", doc.Anchor.Day, mskZone)
		if e != nil || forecastDate(d).Format("2006-01-02") != doc.Anchor.Day || !dailyAttemptIdentity(doc.Anchor.Attempt) || !trainingDigest(doc.Anchor.Start) {
			return doc, nil, fmt.Errorf("invalid sandbox native anchor")
		}
	}
	parameters, err := sandboxReadObject(ctx, cfg, doc.Parameters, ParametersMaxBytes)
	if err != nil {
		return doc, nil, err
	}
	p, err := ParseParameters(parameters)
	return doc, p, err
}

// Independent of a trainer's success flags or validation summaries: read the
// serialized candidate again, check its causal availability and native input
// receipts, and record the remaining economic gaps. This is a technical screen
// for virtual observation, never a profitability/OOS or money authorization.
func (s *AIStrategy) ReviewSandboxCandidateContext(parent context.Context, id string, at time.Time) (SandboxTechnicalReview, error) {
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return SandboxTechnicalReview{}, err
	}
	defer cancel()
	return reviewSandboxCandidateContext(withResearchCapture(ctx, nil), s.cfg, id, at)
}
func reviewSandboxCandidateContext(ctx context.Context, cfg Config, id string, at time.Time) (SandboxTechnicalReview, error) {
	r := SandboxTechnicalReview{Schema: sandboxReviewSchema, Scope: sandboxObservationScope, CandidateID: id, At: at.UTC(), Rejections: []string{}, MissingEconomicEvidence: []string{"registered_economic_backtest", "walk_forward_evaluation", "untouched_out_of_sample", "prolonged_broker_sandbox_observation", "owner_live_approval"}}
	if at.IsZero() || at.After(time.Now()) {
		return r, fmt.Errorf("explicit observed nonfuture review time required")
	}
	doc, p, err := readSandboxCandidateContext(ctx, cfg, id)
	if err != nil {
		return r, err
	}
	r.ParametersID = p.id
	r.MissingEconomicEvidence = append(r.MissingEconomicEvidence, p.Info().MissingBindings...)
	if err := p.CheckDeclaredAvailability(at); err != nil {
		r.Rejections = append(r.Rejections, "parameters_not_available_at_review")
	}
	if doc.Options.Classifier && !p.Info().ClassifierTrained {
		r.Rejections = append(r.Rejections, "classifier_untrained")
	}
	if fit := p.core.model.fit; doc.Options.Classifier && fit != nil && fit.RawInputsFileCount != 0 {
		if _, err := fit.readRawInputs(ctx, cfg); err != nil {
			r.Rejections = append(r.Rejections, "classifier_raw_receipt_unavailable")
		}
	}
	if doc.Options.Forecast {
		for _, ticker := range doc.Options.Tickers {
			source, err := p.ForecastSourceAt(at, ticker, at)
			if err != nil || source.Issue != "" {
				r.Rejections = append(r.Rejections, "forecast_source_unavailable")
				break
			}
		}
	}
	if doc.Anchor == nil {
		r.MissingEconomicEvidence = append(r.MissingEconomicEvidence, "native_attempt_and_input_provenance")
	} else if err := verifySandboxCandidateAttempt(ctx, cfg, id, p, doc.Anchor, at); err != nil {
		if workCheck(ctx) != nil {
			return r, workCheck(ctx)
		}
		r.Rejections = append(r.Rejections, "native_attempt_evidence_unavailable")
	}
	if err := workCheck(ctx); err != nil {
		return r, err
	}
	r.EligibleForObservation = len(r.Rejections) == 0
	return r, nil
}
func verifySandboxCandidateAttempt(ctx context.Context, cfg Config, id string, p *ParametersSnapshot, a *sandboxCandidateAnchor, at time.Time) error {
	day, _ := time.ParseInLocation("2006-01-02", a.Day, mskZone)
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || view == nil {
		return fmt.Errorf("candidate job unavailable")
	}
	eventID := view.head.Last
	var terminal *dailyJobEvent
	for eventID != "" {
		event, err := readDailyJobObject(ctx, dailyJobRoot(cfg, day), eventID)
		if err != nil {
			return err
		}
		if event.Attempt == a.Attempt {
			if event.Kind == "terminal" {
				terminal = event
			}
			if event.Kind == "start" {
				if eventID != a.Start || terminal == nil || terminal.At.After(at) || terminal.End.Status != "completed" || !terminal.End.InputsComplete || terminal.End.SandboxCandidateID != id || terminal.End.SandboxParametersID != p.id {
					return fmt.Errorf("candidate outcome differs from declared attempt")
				}
				if err := p.CheckDeclaredAvailability(terminal.At); err != nil {
					return err
				}
				if err := verifyResearchReceipt(ctx, cfg, terminal.End.InputsSHA256); err != nil {
					return err
				}
				if event.Start.InputCheckpointVersion == 1 {
					_, head, headID, err := readResearchCheckpointContext(ctx, cfg, day, event.Attempt, eventID)
					if err != nil || headID != terminal.End.InputCheckpointSHA256 || head.Receipt != terminal.End.InputsSHA256 {
						return fmt.Errorf("candidate checkpoint binding unavailable")
					}
				}
				return nil
			}
		}
		eventID = event.Parent
	}
	return fmt.Errorf("candidate attempt not found")
}
