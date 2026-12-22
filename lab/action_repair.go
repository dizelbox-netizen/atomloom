package lab

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxActionRepairPlans includes the incumbent. A search never samples or
// truncates an oversized neighborhood, which could conceal a second winner.
const MaxActionRepairPlans = 32

// ActionRepairPort grants permission to replace one existing reference.
// Operation keys, literal arguments, outputs and explicit waits stay fixed.
type ActionRepairPort struct {
	Step string `json:"step"`
	Port string `json:"port"`
}

type ActionRepairSpec struct {
	IncumbentPlan string             `json:"incumbent_plan_sha256"`
	HistorySHA256 string             `json:"history_sha256"`
	HoldoutSHA256 string             `json:"holdout_sha256"`
	Ports         []ActionRepairPort `json:"ports"`
	MaxEdits      int                `json:"max_edits"`
}

type ActionRewire struct {
	ActionRepairPort
	From string `json:"from"`
	To   string `json:"to"`
}

type ActionRepairTrial struct {
	Edits           []ActionRewire `json:"edits"`
	PlanHash        string         `json:"plan_sha256"`
	Counterexamples []int          `json:"counterexamples"`
}

type ActionRepairReport struct {
	Status         string              `json:"status"`
	Incumbent      ActionReport        `json:"incumbent"`
	Trials         []ActionRepairTrial `json:"trials"`
	Winner         *ActionRepairTrial  `json:"winner,omitempty"`
	Document       json.RawMessage     `json:"document,omitempty"`
	ArtifactSHA256 string              `json:"artifact_sha256,omitempty"`
}

func actionCounterexamples(report ActionReport) []int {
	failed := []int{}
	for _, row := range report.Traces {
		if row.Status != "correct" && row.Status != "proper_review" {
			failed = append(failed, row.CaseIndex)
		}
	}
	return failed
}

type actionVariant struct {
	edits    []ActionRewire
	document []byte
}

// Enumerate sources in the incumbent's compiled topological order. Every
// edit points strictly backwards in that order, including paired edits.
func actionVariants(p *al.Plan, spec ActionRepairSpec) ([]actionVariant, error) {
	raw := p.Canonical()
	view := p.Explain()
	if len(raw) > MaxDraftBytes || len(spec.Ports) > 16 || len(view.Nodes) > draftSteps {
		return nil, al.Reject(al.Limit)
	}
	if len(spec.Ports) == 0 || spec.MaxEdits < 1 || spec.MaxEdits > 2 {
		return nil, al.Reject(al.Invalid)
	}
	f, err := al.Parse(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	sites := map[ActionRepairPort]bool{}
	for _, site := range spec.Ports {
		if len(site.Step) > 64 || len(site.Port) > 64 || sites[site] {
			return nil, al.Reject(al.Invalid)
		}
		sites[site] = true
	}
	args := map[string]al.Args{}
	for _, step := range f.Steps {
		args[step.ID] = step.With
	}
	sources := map[al.Kind][]string{}
	for _, name := range slices.Sorted(maps.Keys(f.Inputs)) {
		kind := f.Inputs[name]
		sources[kind] = append(sources[kind], "inputs."+name)
	}
	var singles []ActionRewire
	for _, n := range view.Nodes {
		for _, port := range slices.Sorted(maps.Keys(n.Atom.Inputs)) {
			site := ActionRepairPort{n.ID, port}
			if !sites[site] {
				continue
			}
			delete(sites, site)
			// A guard can change whether an effect is requested. Its direct
			// payload and target may not be rewired by this search.
			if n.Atom.Effect != al.Pure && !(port == "when" && n.Control != nil && n.Control.Op == "if") {
				return nil, al.Reject(al.Denied)
			}
			var link struct {
				Ref string `json:"ref"`
			}
			data, err := args[n.ID][port].MarshalJSON()
			if err != nil || json.Unmarshal(data, &link) != nil || link.Ref == "" {
				return nil, al.Reject(al.Invalid)
			}
			for _, ref := range sources[n.Atom.Inputs[port]] {
				if ref == link.Ref {
					continue
				}
				singles = append(singles, ActionRewire{site, link.Ref, ref})
				if len(singles) >= MaxActionRepairPlans {
					return nil, al.Reject(al.Limit)
				}
			}
		}
		sources[n.Atom.Output] = append(sources[n.Atom.Output], "steps."+n.ID)
	}
	if len(sites) > 0 {
		return nil, al.Reject(al.Invalid)
	}

	var variants []actionVariant
	total := len(raw)
	add := func(edits ...ActionRewire) error {
		if len(variants)+1 >= MaxActionRepairPlans {
			return al.Reject(al.Limit)
		}
		for _, e := range edits {
			args[e.Step][e.Port] = al.Ref(e.To)
		}
		data, err := json.Marshal(f)
		for _, e := range edits {
			args[e.Step][e.Port] = al.Ref(e.From)
		}
		if err != nil {
			return al.Reject(al.Invalid)
		}
		total += len(data)
		if len(data) > MaxDraftBytes || total > 1<<20 {
			return al.Reject(al.Limit)
		}
		variants = append(variants, actionVariant{edits, data})
		return nil
	}
	for _, a := range singles {
		if err := add(a); err != nil {
			return nil, err
		}
	}
	if spec.MaxEdits == 2 {
		for i, a := range singles {
			for _, b := range singles[i+1:] {
				if a.ActionRepairPort != b.ActionRepairPort {
					if err := add(a, b); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	return variants, nil
}

// SearchActionRepair tests a bounded set of typed reference substitutions
// against a pinned historical action suite. Only a unique shortest exact
// repair produces a review artifact. Holdout bytes are never accepted here.
func SearchActionRepair(ctx context.Context, atoms al.Snapshot, spec ActionRepairSpec, incumbent, history []byte) (ActionRepairReport, []byte, error) {
	fail := func(code al.Code) (ActionRepairReport, []byte, error) {
		return ActionRepairReport{}, nil, al.Reject(code)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(incumbent) > MaxDraftBytes || len(history) > MaxDraftBytes {
		return fail(al.Limit)
	}
	if len(spec.HoldoutSHA256) != 64 || !validDigest(spec.HoldoutSHA256) || spec.HoldoutSHA256 == spec.HistorySHA256 ||
		chainDigest(history) != spec.HistorySHA256 {
		return fail(al.Conflict)
	}
	compiler := al.Compiler{Atoms: atoms, Allow: map[al.Effect]bool{al.Read: true, al.Write: true, al.External: true}}
	p, err := compiler.CompileJSON(incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if p.Hash() != spec.IncumbentPlan {
		return fail(al.Conflict)
	}
	variants, err := actionVariants(p, spec)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	suite, excluded, err := repairActionSuite(atoms, history)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	before, err := suite.Evaluate(ctx, p.Canonical())
	if err != nil {
		return fail(al.CodeOf(err))
	}
	report := ActionRepairReport{Status: "no_repair", Incumbent: before, Trials: []ActionRepairTrial{}}
	if len(actionCounterexamples(before)) == 0 {
		report.Status = "healthy"
		return report, nil, nil
	}
	if len(variants) == 0 {
		report.Status = "no_alternative"
		return report, nil, nil
	}
	winner := -1
	tied := false
	for i, v := range variants {
		score, err := suite.Evaluate(ctx, v.document)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		trial := ActionRepairTrial{v.edits, score.PlanHash, actionCounterexamples(score)}
		report.Trials = append(report.Trials, trial)
		if len(trial.Counterexamples) > 0 {
			continue
		}
		if winner < 0 {
			winner = i
		} else if len(v.edits) == len(variants[winner].edits) {
			tied = true
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if tied {
		report.Status = "ambiguous"
		return report, nil, nil
	}
	if winner < 0 {
		return report, nil, nil
	}
	report.Status = "review_only"
	report.Winner = &report.Trials[winner]
	report.Document = variants[winner].document
	evidence, err := json.Marshal(report)
	if err != nil {
		return fail(al.Invalid)
	}
	artifact, err := json.Marshal(actionRepairWire{1, "action_repair", spec, p.Canonical(), report.Document, chainDigest(evidence), excluded})
	if err != nil {
		return fail(al.Invalid)
	}
	report.ArtifactSHA256 = chainDigest(artifact)
	return report, artifact, nil
}
