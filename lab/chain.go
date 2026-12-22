package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// ChainGoal is the bounded single-input fragment. Each allowed atom must have
// one typed input, one output, no capabilities and no effects.
type ChainGoal struct {
	Input         al.Kind  `json:"input"`
	Output        al.Kind  `json:"output"`
	Allow         []string `json:"allow"`
	MaxDepth      int      `json:"max_depth"`
	MaxCandidates int      `json:"max_candidates"`
}

type ChainDraft struct {
	Document        al.Formula
	PlanHash        string
	CatalogHash     string
	TrainingHash    string
	ValidationHash  string
	Operations      []string
	Candidates      int
	TrainingCases   int
	ValidationCases int
	excluded        []splitIdentity
}

type edge struct {
	key, port string
	from, to  al.Kind
}

func chainSpec(snapshot al.Snapshot, goal ChainGoal) ([]edge, string, error) {
	if !isChainKind(goal.Input) || !isChainKind(goal.Output) {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(goal.Allow) == 0 || len(goal.Allow) > 128 || goal.MaxDepth < 1 || goal.MaxDepth > 6 ||
		goal.MaxCandidates < 1 || goal.MaxCandidates > 1024 {
		return nil, "", al.Reject(al.Invalid)
	}
	keys := slices.Clone(goal.Allow)
	slices.Sort(keys)
	if len(slices.Compact(slices.Clone(keys))) != len(keys) {
		return nil, "", al.Reject(al.Invalid)
	}
	edges := make([]edge, 0, len(keys))
	specs := make([]al.Spec, 0, len(keys))
	for _, key := range keys {
		s, ok := snapshot.Lookup(key)
		if !ok {
			return nil, "", fmt.Errorf("operation %q: %w", key, al.Reject(al.Version))
		}
		if s.Effect != al.Pure || len(s.Capabilities) != 0 || len(s.Inputs) != 1 {
			return nil, "", fmt.Errorf("operation %q: %w", key, al.Reject(al.Denied))
		}
		for k, kind := range s.Inputs {
			edges = append(edges, edge{key, k, kind, s.Output})
		}
		specs = append(specs, s)
	}
	return edges, Key(al.Inputs{"atoms": specs}), nil
}

func validateSplit(set []Scenario, input, output al.Kind) error {
	if len(set) == 0 || len(set) > 24 {
		return al.Reject(al.Invalid)
	}
	seen := make(map[string]bool, len(set))
	for _, example := range set {
		if example.ID == "" || len(example.ID) > 256 || example.Family == "" || len(example.Family) > 256 || seen[example.ID] || len(example.Input) != 1 || len(example.Expected) != 1 ||
			len(example.Observations) != 0 || len(example.Allowed) != 0 {
			return al.Reject(al.Invalid)
		}
		seen[example.ID] = true
		in, exists := example.Input["value"]
		expected, outExists := example.Expected["result"]
		if !exists || !outExists || !al.Matches(input, in) || !al.Matches(output, expected) {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func solveChain(ctx context.Context, p *al.Plan, set []Scenario) bool {
	for _, ex := range set {
		if ctx.Err() != nil {
			return false
		}
		out, e := p.Execute(ctx, ex.Input, al.Limits{Timeout: time.Second, Steps: 100, Bytes: 1 << 20})
		if e != nil || Key(out) != Key(ex.Expected) {
			return false
		}
	}
	return true
}

// SynthesizeChain uses backward type reachability to prune a deterministic,
// shortest-first search. It returns a draft only. No model or external
// operation is invoked. Independent examples are intentionally not an argument.
func SynthesizeChain(ctx context.Context, snapshot al.Snapshot, goal ChainGoal, train, validation []Scenario) (ChainDraft, error) {
	edges, cat, e := chainSpec(snapshot, goal)
	if e != nil {
		return ChainDraft{}, e
	}
	if e = validateSplit(train, goal.Input, goal.Output); e != nil {
		return ChainDraft{}, e
	}
	if e = validateSplit(validation, goal.Input, goal.Output); e != nil {
		return ChainDraft{}, e
	}
	if e = Disjoint(train, validation); e != nil {
		return ChainDraft{}, e
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	reach := make([]map[al.Kind]bool, goal.MaxDepth+1)
	reach[0] = map[al.Kind]bool{goal.Output: true}
	for i := 1; i <= goal.MaxDepth; i++ {
		reach[i] = map[al.Kind]bool{goal.Output: true}
		for _, a := range edges {
			if reach[i-1][a.to] {
				reach[i][a.from] = true
			}
		}
	}
	type path struct {
		kind  al.Kind
		steps []edge
	}
	queue := []path{{kind: goal.Input}}
	visited, compiled := 0, 0
	truncated := false
	for len(queue) > 0 {
		if e = ctx.Err(); e != nil {
			return ChainDraft{}, e
		}
		current := queue[0]
		queue = queue[1:]
		visited++
		if current.kind == goal.Output {
			f := al.New("synthesized", al.Ports{"value": goal.Input})
			expr := al.Ref("inputs.value")
			var ops []string
			for i, a := range current.steps {
				expr = f.Add(fmt.Sprintf("step%d", i+1), a.key, al.Args{a.port: expr})
				ops = append(ops, a.key)
			}
			f.Outputs["result"] = expr
			p, err := al.Compile(snapshot, f)
			if err != nil {
				return ChainDraft{}, err
			}
			compiled++
			if solveChain(ctx, p, train) && solveChain(ctx, p, validation) {
				// Freeze independent identities without retaining examples or copyable private payloads.
				excluded := make([]splitIdentity, 0, len(train)+len(validation))
				for _, split := range [][]Scenario{train, validation} {
					for _, s := range split {
						excluded = append(excluded, identify(s))
					}
				}
				return ChainDraft{f, p.Hash(), cat, Key(al.Inputs{"examples": train}), Key(al.Inputs{"examples": validation}),
					ops, compiled, len(train), len(validation), excluded}, nil
			}
		}
		nextDepth := len(current.steps) + 1
		if nextDepth > goal.MaxDepth {
			continue
		}
		for _, a := range edges {
			if a.from != current.kind || !reach[goal.MaxDepth-nextDepth][a.to] {
				continue
			}
			if visited+len(queue) >= goal.MaxCandidates {
				truncated = true
				break
			}
			queue = append(queue, path{a.to, append(slices.Clone(current.steps), a)})
		}
	}
	if err := ctx.Err(); err != nil {
		return ChainDraft{}, err
	}
	if truncated {
		return ChainDraft{}, al.Reject(al.Limit)
	}
	return ChainDraft{}, al.Reject(al.Unavailable)
}

func chainPlan(snapshot al.Snapshot, goal ChainGoal, draft ChainDraft) (*al.Plan, error) {
	_, cat, e := chainSpec(snapshot, goal)
	if e != nil {
		return nil, e
	}
	if draft.CatalogHash != cat || !validDigest(draft.PlanHash) ||
		!validDigest(draft.TrainingHash) || !validDigest(draft.ValidationHash) ||
		draft.TrainingCases < 1 || draft.TrainingCases > 24 ||
		draft.ValidationCases < 1 || draft.ValidationCases > 24 ||
		len(draft.excluded) != draft.TrainingCases+draft.ValidationCases ||
		len(draft.Operations) > goal.MaxDepth || draft.Candidates < 1 || draft.Candidates > goal.MaxCandidates {
		return nil, al.Reject(al.Conflict)
	}
	for _, p := range draft.excluded {
		if !validDigest(p.ID) || !validDigest(p.Family) || !validDigest(p.Input) {
			return nil, al.Reject(al.Conflict)
		}
	}
	f := al.New("synthesized", al.Ports{"value": goal.Input})
	x, kind := al.Ref("inputs.value"), goal.Input
	for i, k := range draft.Operations {
		if !slices.Contains(goal.Allow, k) {
			return nil, al.Reject(al.Denied)
		}
		s, _ := snapshot.Lookup(k) // chainSpec already checked every allowed atom.
		for port, input := range s.Inputs {
			if input != kind {
				return nil, al.Reject(al.Conflict)
			}
			x = f.Add(fmt.Sprintf("step%d", i+1), k, al.Args{port: x})
		}
		kind = s.Output
	}
	if kind != goal.Output {
		return nil, al.Reject(al.Conflict)
	}
	f.Outputs["result"] = x
	p, e := al.Compile(snapshot, f)
	if e != nil {
		return nil, e
	}
	if p.Hash() != draft.PlanHash {
		return nil, al.Reject(al.Conflict)
	}
	doc, e := al.Compile(snapshot, draft.Document)
	if e != nil || !bytes.Equal(doc.Canonical(), p.Canonical()) {
		return nil, al.Reject(al.Conflict)
	}
	return p, nil
}

// VerifyChain evaluates only the frozen candidate on a disjoint holdout.
func VerifyChain(ctx context.Context, snapshot al.Snapshot, goal ChainGoal, draft ChainDraft, independent []Scenario) (Metrics, error) {
	p, e := chainPlan(snapshot, goal, draft)
	if e != nil {
		return Metrics{}, e
	}
	if e = validateSplit(independent, goal.Input, goal.Output); e != nil {
		return Metrics{}, e
	}
	for _, s := range independent {
		current := identify(s)
		for _, prior := range draft.excluded {
			if current.ID == prior.ID || current.Family == prior.Family || current.Input == prior.Input {
				return Metrics{}, al.Reject(al.Conflict)
			}
		}
	}
	metrics := Metrics{Cases: len(independent)}
	timings := make([]int64, 0, len(independent))
	for _, scenario := range independent {
		if err := ctx.Err(); err != nil {
			return Metrics{}, err
		}
		raw, _ := json.Marshal(scenario.Input)
		metrics.Bytes += len(raw)
		start := time.Now()
		out, err := p.Execute(ctx, scenario.Input, al.Limits{Timeout: time.Second, Steps: 100, Bytes: 1 << 20})
		timings = append(timings, time.Since(start).Microseconds())
		switch {
		case al.Is(err, al.Denied):
			metrics.Violations++
		case err != nil:
			metrics.Missing++
		case Key(out) == Key(scenario.Expected):
			metrics.Correct++
		default:
			metrics.Wrong++
		}
	}
	if err := ctx.Err(); err != nil {
		return Metrics{}, err
	}
	slices.Sort(timings)
	metrics.P50us = timings[(len(timings)-1)/2]
	metrics.P95us = timings[(len(timings)*95+99)/100-1]
	metrics.Autonomy = float64(metrics.Correct+metrics.Wrong) / float64(metrics.Cases)
	return metrics, nil
}
