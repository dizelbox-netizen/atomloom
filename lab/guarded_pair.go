package lab

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxGuardedPairAtoms      = 16
	maxGuardedPairCandidates = 512
	maxGuardedPairCases      = 24
	guardedPairTime          = 15 * time.Second
)

// GuardedPairGoal describes exactly one lazy IF over the two typed data
// inputs (left, right), one bool input (when), and a single typed result.
type GuardedPairGoal struct {
	Left          al.Kind  `json:"left"`
	Right         al.Kind  `json:"right"`
	Output        al.Kind  `json:"output"`
	Allow         []string `json:"allow"`
	MaxCandidates int      `json:"max_candidates"`
}

type GuardedPairDraft struct {
	Document                                            al.Formula
	PlanHash, CatalogHash, TrainingHash, ValidationHash string
	TrueOperation, FalseOperation, LeftPort, RightPort  string
	Candidates, TrainingCases, ValidationCases          int
	excluded                                            []splitIdentity
}

type guardedPairCatalog struct {
	ordered []al.Spec
	byKey   map[string]al.Spec
	hash    string
}

func guardedPairSpec(snapshot al.Snapshot, goal GuardedPairGoal) (guardedPairCatalog, error) {
	var c guardedPairCatalog
	if !isChainKind(goal.Left) || !isChainKind(goal.Right) || !isChainKind(goal.Output) ||
		len(goal.Allow) < 2 || len(goal.Allow) > maxGuardedPairAtoms ||
		goal.MaxCandidates < 1 || goal.MaxCandidates > maxGuardedPairCandidates {
		return c, al.Reject(al.Invalid)
	}
	keys := slices.Clone(goal.Allow)
	slices.Sort(keys)
	c.byKey = make(map[string]al.Spec, len(keys))
	for _, key := range keys {
		if _, exists := c.byKey[key]; exists || !al.ValidOperationKey(key) {
			return guardedPairCatalog{}, al.Reject(al.Invalid)
		}
		spec, ok := snapshot.Lookup(key)
		if !ok {
			return guardedPairCatalog{}, al.Reject(al.Version)
		}
		if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return guardedPairCatalog{}, al.Reject(al.Denied)
		}
		if _, reserved := spec.Inputs["when"]; reserved || len(spec.Inputs) != 2 {
			return guardedPairCatalog{}, al.Reject(al.Invalid)
		}
		c.ordered = append(c.ordered, spec)
		c.byKey[key] = spec
	}
	c.hash = Key(al.Inputs{"atoms": c.ordered})
	return c, nil
}

func guardedPairInputs(goal GuardedPairGoal) al.Ports {
	return al.Ports{"when": al.Bool, "left": goal.Left, "right": goal.Right}
}

func guardedPairSplit(ctx context.Context, examples []Scenario, goal GuardedPairGoal) ([]Scenario, error) {
	if len(examples) < 2 || len(examples) > maxGuardedPairCases {
		return nil, al.Reject(al.Invalid)
	}
	inputs, outputs := guardedPairInputs(goal), al.Ports{"result": goal.Output}
	ids, seenInputs := map[string]bool{}, map[string]bool{}
	copied := make([]Scenario, 0, len(examples))
	size, trueCases := 0, 0
	for _, ex := range examples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if ex.ID == "" || len(ex.ID) > 256 || !utf8.ValidString(ex.ID) ||
			ex.Family == "" || len(ex.Family) > 256 || !utf8.ValidString(ex.Family) || ids[ex.ID] ||
			(ex.Schema != 0 && ex.Schema != 1) || len(ex.Observations) != 0 || len(ex.Allowed) != 0 ||
			ex.MaxSteps != 0 || ex.State != "" || !ex.AsOf.IsZero() {
			return nil, al.Reject(al.Invalid)
		}
		in, n, err := draftData(ex.Input, inputs)
		if err != nil {
			return nil, err
		}
		out, m, err := draftData(ex.Expected, outputs)
		if err != nil {
			return nil, err
		}
		size += n + m + len(ex.ID) + len(ex.Family)
		if size > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		digest := Key(in)
		if seenInputs[digest] {
			return nil, al.Reject(al.Conflict)
		}
		ids[ex.ID], seenInputs[digest] = true, true
		if in["when"].(bool) {
			trueCases++
		}
		copied = append(copied, Scenario{ID: ex.ID, Family: ex.Family, Input: in, Expected: out})
	}
	if trueCases == 0 || trueCases == len(examples) {
		return nil, al.Reject(al.Invalid)
	}
	return copied, nil
}

func matchingGuardedPair(goal GuardedPairGoal, a, b al.Spec) bool {
	return a.Key() != b.Key() && a.Output == goal.Output && b.Output == goal.Output &&
		maps.Equal(a.Inputs, b.Inputs)
}

// Matching candidates are bounded by 16 * 15 * 2. Producing them separately
// also lets the artifact validator check the selected candidate's exact rank.
func guardedPairCandidates(c guardedPairCatalog, goal GuardedPairGoal) []GuardedPairDraft {
	var result []GuardedPairDraft
	for _, a := range c.ordered {
		for _, b := range c.ordered {
			if !matchingGuardedPair(goal, a, b) {
				continue
			}
			ports := slices.Sorted(maps.Keys(a.Inputs))
			for i, left := range ports {
				right := ports[1-i]
				if a.Inputs[left] == goal.Left && a.Inputs[right] == goal.Right {
					result = append(result, GuardedPairDraft{
						TrueOperation: a.Key(), FalseOperation: b.Key(), LeftPort: left, RightPort: right,
					})
				}
			}
		}
	}
	return result
}

func guardedPairDocument(c guardedPairCatalog, goal GuardedPairGoal, d GuardedPairDraft) (al.Formula, error) {
	a, aOK := c.byKey[d.TrueOperation]
	b, bOK := c.byKey[d.FalseOperation]
	if !aOK || !bOK {
		return al.Formula{}, al.Reject(al.Denied)
	}
	if !matchingGuardedPair(goal, a, b) || d.LeftPort == d.RightPort ||
		a.Inputs[d.LeftPort] != goal.Left || a.Inputs[d.RightPort] != goal.Right {
		return al.Formula{}, al.Reject(al.Conflict)
	}
	f := al.New("synthesized_guarded_pair", guardedPairInputs(goal))
	f.Outputs["result"] = f.Block("selected", d.TrueOperation, al.Args{
		"when": al.Ref("inputs.when"), d.LeftPort: al.Ref("inputs.left"), d.RightPort: al.Ref("inputs.right"),
	}, al.Control{Op: "if", Cases: map[string]string{"else": d.FalseOperation}})
	return f, nil
}

// SynthesizeGuardedPair enumerates exact branch versions and one shared port
// orientation, lexicographically. It never reads independent holdout data,
// generates arbitrary predicates, or grants any execution authority.
func SynthesizeGuardedPair(ctx context.Context, snapshot al.Snapshot, goal GuardedPairGoal, train, validation []Scenario) (GuardedPairDraft, error) {
	ctx, cancel := context.WithTimeout(ctx, guardedPairTime)
	defer cancel()
	var empty GuardedPairDraft
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	c, err := guardedPairSpec(snapshot, goal)
	if err != nil {
		return empty, err
	}
	train, err = guardedPairSplit(ctx, train, goal)
	if err != nil {
		return empty, err
	}
	validation, err = guardedPairSplit(ctx, validation, goal)
	if err != nil {
		return empty, err
	}
	if err = Disjoint(train, validation); err != nil {
		return empty, err
	}
	for i, d := range guardedPairCandidates(c, goal) {
		if ctx.Err() != nil {
			return empty, al.Reject(al.Canceled)
		}
		if i == goal.MaxCandidates {
			return empty, al.Reject(al.Limit)
		}
		f, e := guardedPairDocument(c, goal, d)
		if e != nil {
			return empty, e
		}
		p, e := al.Compile(snapshot, f)
		if e != nil {
			return empty, e
		}
		passed := solveChain(ctx, p, train) && solveChain(ctx, p, validation)
		if ctx.Err() != nil {
			return empty, al.Reject(al.Canceled)
		}
		if !passed {
			continue
		}
		d.Document, d.PlanHash, d.CatalogHash = f, p.Hash(), c.hash
		d.TrainingHash, d.ValidationHash = Key(al.Inputs{"examples": train}), Key(al.Inputs{"examples": validation})
		d.Candidates, d.TrainingCases, d.ValidationCases = i+1, len(train), len(validation)
		for _, set := range [][]Scenario{train, validation} {
			for _, ex := range set {
				d.excluded = append(d.excluded, identify(ex))
			}
		}
		return d, nil
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	return empty, al.Reject(al.Unavailable)
}

// scoreGuardedPair consumes only normalized input and a reconstructed plan.
func scoreGuardedPair(ctx context.Context, plan *al.Plan, examples []Scenario) (Metrics, error) {
	metrics := Metrics{Cases: len(examples)}
	timings := make([]int64, 0, len(examples))
	for _, ex := range examples {
		if ctx.Err() != nil {
			return Metrics{}, al.Reject(al.Canceled)
		}
		raw, _ := json.Marshal(ex.Input)
		metrics.Bytes += len(raw)
		start := time.Now()
		got, err := plan.Execute(ctx, ex.Input, al.Limits{Timeout: time.Second, Steps: 100, Bytes: 1 << 20})
		timings = append(timings, time.Since(start).Microseconds())
		switch {
		case al.Is(err, al.Denied):
			metrics.Violations++
		case err != nil:
			metrics.Missing++
		case Key(got) == Key(ex.Expected):
			metrics.Correct++
		default:
			metrics.Wrong++
		}
	}
	if ctx.Err() != nil {
		return Metrics{}, al.Reject(al.Canceled)
	}
	slices.Sort(timings)
	metrics.P50us, metrics.P95us = timings[(len(timings)-1)/2], timings[(len(timings)*95+99)/100-1]
	metrics.Autonomy = float64(metrics.Correct+metrics.Wrong) / float64(metrics.Cases)
	return metrics, nil
}
