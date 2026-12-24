package studio

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"sort"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

//go:embed project_lab_samples/*.json
var projectLabSamples embed.FS

// The registry is deliberately process-local and bounded. IDs are not paths.
// Builtin holdout bytes are looked up only at the frozen Verify boundary.
type projectLab struct {
	mu         sync.Mutex
	ctx        context.Context
	snapshot   al.Snapshot
	slots      chan struct{}
	projects   map[string]*projectLabProject
	datasets   map[string]projectLabDataset
	freezes    map[string]projectLabFreeze
	job        *projectLabJob
	serial     int64
	catalog    string
	readSample func(string) ([]byte, error)
}

type projectLabCandidate struct {
	ID            string `json:"id"`
	FormulaText   string `json:"formula_text"`
	FormulaSHA256 string `json:"formula_sha256"`
}
type projectLabDocument struct {
	Schema              int                   `json:"schema"`
	ID                  string                `json:"id"`
	Title               string                `json:"title"`
	SpecText            string                `json:"spec_text"`
	SpecSHA256          string                `json:"spec_sha256"`
	ScorerText          string                `json:"scorer_text"`
	ScorerSHA256        string                `json:"scorer_sha256"`
	Candidates          []projectLabCandidate `json:"candidates"`
	ValidationDatasetID string                `json:"validation_dataset_id"`
	HoldoutDatasetID    string                `json:"holdout_dataset_id"`
}
type projectLabProject struct {
	doc  projectLabDocument
	raw  []byte
	pin  string
	spec lab.BudgetedScoredExperimentSpec
}
type projectLabDataset struct {
	ID       string `json:"id"`
	Dataset  string `json:"dataset"`
	Revision string `json:"revision"`
	Role     string `json:"role"`
	SHA256   string `json:"sha256"`
	raw      []byte
	fixture  string
}
type projectLabBinding struct {
	Schema           int                                  `json:"schema"`
	ProjectID        string                               `json:"project_id"`
	ProjectSHA256    string                               `json:"project_sha256"`
	Dataset          string                               `json:"dataset"`
	Revision         string                               `json:"revision"`
	ValidationID     string                               `json:"validation_id"`
	ValidationSHA256 string                               `json:"validation_sha256"`
	HoldoutID        string                               `json:"holdout_id"`
	HoldoutSHA256    string                               `json:"holdout_sha256"`
	CatalogSHA256    string                               `json:"catalog_sha256"`
	Native           lab.FrozenBudgetedExperimentIdentity `json:"native"`
}
type projectLabFreeze struct {
	binding       projectLabBinding
	raw, artifact []byte
}
type projectLabJob struct {
	ID            int64   `json:"id"`
	ProjectID     string  `json:"project_id"`
	ProjectSHA256 string  `json:"project_sha256"`
	Kind          string  `json:"kind"`
	State         string  `json:"state"`
	Result        any     `json:"result,omitempty"`
	Code          al.Code `json:"code,omitempty"`
	cancel        context.CancelFunc
}

func projectLabKeys(m al.Inputs, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}
func projectLabText(text, pin string, limit int) ([]byte, error) {
	raw := []byte(text)
	if len(raw) == 0 || !labSplitPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > limit {
		return nil, al.Reject(al.Limit)
	}
	if studioExperimentDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if e := checkStructuredSampleOuterJSON(raw); e != nil {
		return nil, e
	}
	return raw, nil
}
func projectLabDecode(raw []byte) (al.Inputs, error) {
	if e := checkStructuredSampleOuterJSON(raw); e != nil {
		return nil, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, e
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}
func parseProjectLab(raw []byte) (*projectLabProject, error) {
	if len(raw) > 384<<10 {
		return nil, al.Reject(al.Limit)
	}
	m, e := projectLabDecode(raw)
	if e != nil {
		return nil, e
	}
	if !projectLabKeys(m, "schema", "id", "title", "spec_text", "spec_sha256", "scorer_text", "scorer_sha256", "candidates", "validation_dataset_id", "holdout_dataset_id") {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := m["candidates"].([]any)
	if !ok || len(rows) < 2 || len(rows) > lab.MaxExperimentCandidates {
		return nil, al.Reject(al.Invalid)
	}
	for _, row := range rows {
		r, ok := row.(al.Inputs)
		if !ok || !projectLabKeys(r, "id", "formula_text", "formula_sha256") {
			return nil, al.Reject(al.Invalid)
		}
	}
	var doc projectLabDocument
	if e = json.Unmarshal(raw, &doc); e != nil || doc.Schema != 1 || !authorID.MatchString(doc.ID) || !authorID.MatchString(doc.ValidationDatasetID) || !authorID.MatchString(doc.HoldoutDatasetID) || doc.ValidationDatasetID == doc.HoldoutDatasetID || len(doc.Title) == 0 || len(doc.Title) > 256 {
		return nil, al.Reject(al.Invalid)
	}
	specRaw, e := projectLabText(doc.SpecText, doc.SpecSHA256, 32<<10)
	if e != nil {
		return nil, e
	}
	spec, e := lab.ParseBudgetedScoredExperimentSpec(specRaw)
	if e != nil {
		return nil, e
	}
	if spec.Experiment.Scorer.SHA256 != doc.ScorerSHA256 || spec.Experiment.ValidationSHA256 == spec.Experiment.HoldoutSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	scorer, e := projectLabText(doc.ScorerText, doc.ScorerSHA256, lab.MaxDraftBytes)
	if e != nil {
		return nil, e
	}
	if e = lab.ValidateBudgetedExperimentDocument(scorer); e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	for _, c := range doc.Candidates {
		if !authorID.MatchString(c.ID) || seen[c.ID] || c.ID == "scorer" {
			return nil, al.Reject(al.Invalid)
		}
		seen[c.ID] = true
		f, e := projectLabText(c.FormulaText, c.FormulaSHA256, lab.MaxDraftBytes)
		if e != nil {
			return nil, e
		}
		if e = lab.ValidateBudgetedExperimentDocument(f); e != nil {
			return nil, e
		}
	}
	return &projectLabProject{doc, append([]byte(nil), raw...), studioExperimentDigest(raw), spec}, nil
}

func newProjectLab(ctx context.Context, s al.Snapshot, slots chan struct{}) *projectLab {
	raw, _ := json.Marshal(s.Catalog())
	p := &projectLab{ctx: ctx, snapshot: s, slots: slots, projects: map[string]*projectLabProject{}, datasets: map[string]projectLabDataset{}, freezes: map[string]projectLabFreeze{}, catalog: studioExperimentDigest(raw), readSample: projectLabSamples.ReadFile}
	for _, name := range []string{"calibration", "maintenance"} {
		b, e := p.readSample("project_lab_samples/" + name + "-project.json")
		if e != nil {
			continue
		}
		q, e := parseProjectLab(b)
		if e != nil {
			continue
		}
		p.projects[q.doc.ID] = q
		x := q.spec.Experiment
		for _, d := range []projectLabDataset{
			{ID: q.doc.ValidationDatasetID, Dataset: x.Dataset, Revision: x.Revision, Role: "validation", SHA256: x.ValidationSHA256, fixture: "project_lab_samples/" + name + "-validation.json"},
			{ID: q.doc.HoldoutDatasetID, Dataset: x.Dataset, Revision: x.Revision, Role: "holdout", SHA256: x.HoldoutSHA256, fixture: "project_lab_samples/" + name + "-holdout.json"},
		} {
			p.datasets[d.ID] = d
		}
	}
	return p
}

func projectLabCheckSplit(d projectLabDataset, raw []byte) ([]byte, error) {
	if len(raw) > lab.MaxExperimentSplitBytes {
		return nil, al.Reject(al.Limit)
	}
	if studioExperimentDigest(raw) != d.SHA256 {
		return nil, al.Reject(al.Conflict)
	}
	m, e := projectLabDecode(raw)
	if e != nil {
		return nil, e
	}
	if !projectLabKeys(m, "schema", "dataset", "revision", "split", "cases") || m["schema"] != int64(1) || m["dataset"] != d.Dataset || m["revision"] != d.Revision || m["split"] != d.Role {
		return nil, al.Reject(al.Conflict)
	}
	if _, ok := m["cases"].([]any); !ok {
		return nil, al.Reject(al.Invalid)
	}
	return raw, nil
}
func (p *projectLab) resolve(d projectLabDataset, provided string) ([]byte, error) {
	if d.fixture != "" {
		if provided != "" {
			return nil, al.Reject(al.Invalid)
		}
		b, e := p.readSample(d.fixture)
		if e != nil {
			return nil, al.Reject(al.Unavailable)
		}
		return projectLabCheckSplit(d, b)
	}
	if d.Role == "validation" {
		if provided != "" {
			return nil, al.Reject(al.Invalid)
		}
		return projectLabCheckSplit(d, d.raw)
	}
	// Custom holdout content is not retained or decoded by registration/selection.
	// It is supplied only at Verify after all frozen metadata checks.
	if provided == "" {
		return nil, al.Reject(al.Unavailable)
	}
	b, e := base64.StdEncoding.DecodeString(provided)
	if e != nil || base64.StdEncoding.EncodeToString(b) != provided {
		return nil, al.Reject(al.Invalid)
	}
	return projectLabCheckSplit(d, b)
}
func (p *projectLab) dataset(id, role, name, rev, pin string) (projectLabDataset, error) {
	d, ok := p.datasets[id]
	if !ok {
		return d, al.Reject(al.Unavailable)
	}
	if d.Role != role || d.Dataset != name || d.Revision != rev || d.SHA256 != pin {
		return d, al.Reject(al.Conflict)
	}
	return d, nil
}
func (p *projectLab) inspect(ctx context.Context, q *projectLabProject) (any, *projectLabFreeze, error) {
	rows := append([]projectLabCandidate(nil), q.doc.Candidates...)
	rows = append(rows, projectLabCandidate{"scorer", q.doc.ScorerText, q.doc.ScorerSHA256})
	docs := make([]any, 0, len(rows))
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		var f *al.Plan
		var e error
		if r.ID == "scorer" {
			f, e = lab.CompileBudgetedExperimentScorer(ctx, p.snapshot, q.spec.Experiment.Scorer, []byte(r.FormulaText))
		} else {
			f, e = lab.CompileBudgetedExperimentDocument(ctx, p.snapshot, q.spec.Experiment.Contract, []byte(r.FormulaText))
		}
		if e != nil {
			return nil, nil, e
		}
		if e = f.RequirePure(); e != nil {
			return nil, nil, e
		}
		docs = append(docs, al.Inputs{"id": r.ID, "document_sha256": r.FormulaSHA256, "plan_sha256": f.Hash(), "inputs": f.Inputs(), "graph": f.Explain()})
	}
	return al.Inputs{"project_id": q.doc.ID, "kind": "compile_only", "executed": false, "documents": docs}, nil, nil
}
func (p *projectLab) selectProject(ctx context.Context, q *projectLabProject, d projectLabDataset) (any, *projectLabFreeze, error) {
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	valid, e := p.resolve(d, "")
	if e != nil {
		return nil, nil, e
	}
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	candidates := make([]lab.ExperimentCandidate, 0, len(q.doc.Candidates))
	for _, c := range q.doc.Candidates {
		candidates = append(candidates, lab.ExperimentCandidate{ID: c.ID, SHA256: c.FormulaSHA256, Formula: []byte(c.FormulaText)})
	}
	report, artifact, e := lab.SelectBudgetedScoredExperiment(ctx, p.snapshot, q.spec, candidates, []byte(q.doc.ScorerText), valid)
	if e != nil {
		return nil, nil, e
	}
	reply := al.Inputs{"project_id": q.doc.ID, "kind": "aggregate_native_selection", "selection": report}
	if report.Status != "selected" {
		if len(artifact) != 0 {
			return nil, nil, al.Reject(al.Failed)
		}
		return reply, nil, nil
	}
	if len(artifact) == 0 || len(artifact) > maxStudioBudgetedArtifact {
		return nil, nil, al.Reject(al.Limit)
	}
	pin := studioExperimentDigest(artifact)
	f, e := lab.OpenBudgetedScoredExperiment(p.snapshot, artifact, pin)
	if e != nil {
		return nil, nil, e
	}
	identity, e := f.Identity()
	if e != nil {
		return nil, nil, e
	}
	x := q.spec.Experiment
	if identity.Winner != report.Winner || identity.HoldoutSHA256 != x.HoldoutSHA256 || identity.ScorerPlanSHA256 != x.Scorer.PlanSHA256 {
		return nil, nil, al.Reject(al.Conflict)
	}
	binding := projectLabBinding{1, q.doc.ID, q.pin, x.Dataset, x.Revision, q.doc.ValidationDatasetID, x.ValidationSHA256, q.doc.HoldoutDatasetID, x.HoldoutSHA256, p.catalog, identity}
	raw, e := json.Marshal(binding)
	if e != nil {
		return nil, nil, al.Reject(al.Failed)
	}
	reply["freeze_sha256"] = studioExperimentDigest(raw)
	reply["freeze_binding"] = binding
	reply["artifact_sha256"] = pin
	return reply, &projectLabFreeze{binding, raw, artifact}, nil
}
func (p *projectLab) verify(ctx context.Context, q *projectLabProject, freeze projectLabFreeze, d projectLabDataset, provided string) (any, *projectLabFreeze, error) {
	b := freeze.binding
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	f, e := lab.OpenBudgetedScoredExperiment(p.snapshot, freeze.artifact, b.Native.ArtifactSHA256)
	if e != nil {
		return nil, nil, e
	}
	identity, e := f.Identity()
	if e != nil {
		return nil, nil, e
	}
	if identity != b.Native || b.ProjectSHA256 != q.pin || b.CatalogSHA256 != p.catalog || b.HoldoutID != d.ID || b.HoldoutSHA256 != d.SHA256 || b.Dataset != d.Dataset || b.Revision != d.Revision {
		return nil, nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, nil, al.Reject(al.Canceled)
	}
	hold, e := p.resolve(d, provided)
	if e != nil {
		return nil, nil, e
	}
	report, e := f.Verify(ctx, hold)
	if e != nil {
		return nil, nil, e
	}
	return al.Inputs{"project_id": q.doc.ID, "kind": "aggregate_native_verification", "freeze_sha256": studioExperimentDigest(freeze.raw), "verification": report}, nil, nil
}

type projectLabWork func(context.Context) (any, *projectLabFreeze, error)

func (p *projectLab) start(q *projectLabProject, kind string, fn projectLabWork) (any, error) {
	// Caller holds p.mu; only one job per local server. Worker acquires the
	// existing Studio runtime semaphore after the request relinquishes its slot.
	if p.job != nil && p.job.State == "running" {
		return nil, al.Reject(al.Conflict)
	}
	p.serial++
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	j := &projectLabJob{ID: p.serial, ProjectID: q.doc.ID, ProjectSHA256: q.pin, Kind: kind, State: "running", cancel: cancel}
	p.job = j
	go func() {
		defer cancel()
		var result any
		var f *projectLabFreeze
		var e error
		select {
		case p.slots <- struct{}{}:
			func() {
				defer func() { <-p.slots }()
				defer func() {
					if recover() != nil {
						result = nil
						f = nil
						e = al.Reject(al.Failed)
					}
				}()
				if ctx.Err() != nil {
					e = al.Reject(al.Canceled)
					return
				}
				result, f, e = fn(ctx)
			}()
		case <-ctx.Done():
			e = al.Reject(al.Canceled)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if ctx.Err() != nil {
			j.State = "canceled"
			j.Code = al.Canceled
			return
		}
		if e != nil {
			j.State = "failed"
			j.Code = al.CodeOf(e)
			return
		}
		encoded, e := json.Marshal(result)
		if e != nil || len(encoded) > maxResponse-(8<<10) {
			j.State = "failed"
			j.Code = al.Limit
			return
		}
		if f != nil {
			pin := studioExperimentDigest(f.raw)
			if _, ok := p.freezes[pin]; !ok && len(p.freezes) >= 16 {
				j.State = "failed"
				j.Code = al.Limit
				return
			}
			p.freezes[pin] = *f
		}
		j.State = "completed"
		j.Result = result
	}()
	return al.Inputs{"schema": 1, "job_id": j.ID, "project_id": j.ProjectID, "project_sha256": j.ProjectSHA256}, nil
}

func (p *projectLab) list() any {
	ids := make([]string, 0, len(p.projects))
	for id := range p.projects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	rows := make([]any, 0, len(ids))
	for _, id := range ids {
		q := p.projects[id]
		rows = append(rows, al.Inputs{"id": id, "title": q.doc.Title, "project_sha256": q.pin, "candidate_count": len(q.doc.Candidates), "validation_dataset_id": q.doc.ValidationDatasetID, "holdout_dataset_id": q.doc.HoldoutDatasetID})
	}
	return al.Inputs{"schema": 1, "projects": rows, "storage": "memory_only"}
}
