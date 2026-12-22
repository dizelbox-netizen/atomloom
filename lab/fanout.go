package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxFanoutAtoms      = 12
	maxFanoutCandidates = 128
	maxFanoutCases      = 24
	maxFanoutSplitBytes = 1 << 20
	fanoutTime          = 15 * time.Second
)

// FanoutGoal describes two inputs (left, right), two named outputs of
// distinct kinds, and a reviewed list of exact atom versions. A binary atom
// produces one shared value; one unary atom per output consumes that value.
type FanoutGoal struct {
	Left          al.Kind  `json:"left"`
	Right         al.Kind  `json:"right"`
	Outputs       al.Ports `json:"outputs"`
	Allow         []string `json:"allow"`
	MaxCandidates int      `json:"max_candidates"`
}

type FanoutDraft struct {
	Document                                            al.Formula
	PlanHash, CatalogHash, TrainingHash, ValidationHash string
	Candidates, TrainingCases, ValidationCases          int
	choice                                              fanoutChoice
	excluded                                            []splitIdentity
}

type fanoutChoice struct {
	Producer   string `json:"producer"`
	LeftPort   string `json:"left_port"`
	RightPort  string `json:"right_port"`
	First      string `json:"first"`
	FirstPort  string `json:"first_port"`
	Second     string `json:"second"`
	SecondPort string `json:"second_port"`
}

type fanoutCatalog struct {
	choices []fanoutChoice
	outputs []string
	hash    string
}

func fanoutSpec(s al.Snapshot, g FanoutGoal) (fanoutCatalog, error) {
	var c fanoutCatalog
	if len(g.Allow) > maxFanoutAtoms || g.MaxCandidates > maxFanoutCandidates {
		return c, al.Reject(al.Limit)
	}
	if !isChainKind(g.Left) || !isChainKind(g.Right) || !draftPorts(g.Outputs) ||
		len(g.Outputs) != 2 || len(g.Allow) < 3 || g.MaxCandidates < 1 {
		return c, al.Reject(al.Invalid)
	}
	c.outputs = slices.Sorted(maps.Keys(g.Outputs))
	firstKind, secondKind := g.Outputs[c.outputs[0]], g.Outputs[c.outputs[1]]
	if firstKind == secondKind {
		return fanoutCatalog{}, al.Reject(al.Invalid)
	}
	var all, producers []al.Spec
	var first, second []edge
	keys := slices.Clone(g.Allow)
	slices.Sort(keys)
	for i, key := range keys {
		if !al.ValidOperationKey(key) || i > 0 && key == keys[i-1] {
			return fanoutCatalog{}, al.Reject(al.Invalid)
		}
		spec, ok := s.Lookup(key)
		if !ok {
			return fanoutCatalog{}, al.Reject(al.Version)
		}
		if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return fanoutCatalog{}, al.Reject(al.Denied)
		}
		all = append(all, spec)
		switch len(spec.Inputs) {
		case 1:
			for port, kind := range spec.Inputs {
				e := edge{key, port, kind, spec.Output}
				switch spec.Output {
				case firstKind:
					first = append(first, e)
				case secondKind:
					second = append(second, e)
				}
			}
		case 2:
			producers = append(producers, spec)
		default:
			return fanoutCatalog{}, al.Reject(al.Invalid)
		}
	}
	c.hash = Key(al.Inputs{"atoms": all})
	// The roots and port orientations, then first consumer, then second
	// consumer are in exact lexical order. The three role sets are
	// disjoint, so 12 allowlisted atoms imply at most 2*4*4*4 choices.
	for _, p := range producers {
		ports := slices.Sorted(maps.Keys(p.Inputs))
		for i, left := range ports {
			right := ports[1-i]
			if p.Inputs[left] != g.Left || p.Inputs[right] != g.Right {
				continue
			}
			for _, a := range first {
				if a.from != p.Output {
					continue
				}
				for _, b := range second {
					if b.from == p.Output {
						c.choices = append(c.choices, fanoutChoice{p.Key(), left, right, a.key, a.port, b.key, b.port})
					}
				}
			}
		}
	}
	if len(c.choices) > maxFanoutCandidates {
		return fanoutCatalog{}, al.Reject(al.Limit)
	}
	return c, nil
}

func fanoutInputs(g FanoutGoal) al.Ports { return al.Ports{"left": g.Left, "right": g.Right} }

func fanoutDocument(g FanoutGoal, c fanoutCatalog, d fanoutChoice) al.Formula {
	f := al.New("synthesized_fanout", fanoutInputs(g))
	shared := f.Add("shared", d.Producer, al.Args{d.LeftPort: al.Ref("inputs.left"), d.RightPort: al.Ref("inputs.right")})
	f.Outputs[c.outputs[0]] = f.Add("first", d.First, al.Args{d.FirstPort: shared})
	f.Outputs[c.outputs[1]] = f.Add("second", d.Second, al.Args{d.SecondPort: shared})
	return f
}

func fanoutSplit(ctx context.Context, examples []Scenario, goal FanoutGoal) ([]Scenario, error) {
	if len(examples) > maxFanoutCases {
		return nil, al.Reject(al.Limit)
	}
	if len(examples) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	inputs := fanoutInputs(goal)
	ids, families, seen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	copied := make([]Scenario, 0, len(examples))
	size := 0
	for _, ex := range examples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(ex.ID) > 256 || len(ex.Family) > 256 {
			return nil, al.Reject(al.Limit)
		}
		if ex.ID == "" || !utf8.ValidString(ex.ID) || ex.Family == "" || !utf8.ValidString(ex.Family) ||
			(ex.Schema != 0 && ex.Schema != 1) || len(ex.Observations) != 0 || len(ex.Allowed) != 0 ||
			ex.MaxSteps != 0 || ex.State != "" || !ex.AsOf.IsZero() {
			return nil, al.Reject(al.Invalid)
		}
		if ids[ex.ID] {
			return nil, al.Reject(al.Conflict)
		}
		in, n, err := draftData(ex.Input, inputs)
		if err != nil {
			return nil, err
		}
		out, m, err := draftData(ex.Expected, goal.Outputs)
		if err != nil {
			return nil, err
		}
		size += n + m + len(ex.ID) + len(ex.Family)
		if size > maxFanoutSplitBytes {
			return nil, al.Reject(al.Limit)
		}
		fingerprint := Key(in)
		if seen[fingerprint] {
			return nil, al.Reject(al.Conflict)
		}
		ids[ex.ID], families[ex.Family], seen[fingerprint] = true, true, true
		copied = append(copied, Scenario{ID: ex.ID, Family: ex.Family, Input: in, Expected: out})
	}
	if len(families) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	return copied, nil
}

func fanoutCase(ctx context.Context, p *al.Plan, ex Scenario) (bool, error) {
	out, err := p.Execute(ctx, ex.Input, al.Limits{Timeout: time.Second, Steps: 100, Bytes: 1 << 20})
	if ctx.Err() != nil {
		return false, al.Reject(al.Canceled)
	}
	if err != nil {
		return false, err
	}
	got, err := json.Marshal(out)
	if err != nil {
		return false, al.Reject(al.Invalid)
	}
	want, err := json.Marshal(ex.Expected)
	if err != nil {
		return false, al.Reject(al.Invalid)
	}
	return bytes.Equal(got, want), nil
}

func fanoutMatches(ctx context.Context, p *al.Plan, split []Scenario) bool {
	for _, ex := range split {
		if ctx.Err() != nil {
			return false
		}
		ok, err := fanoutCase(ctx, p, ex)
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// SynthesizeFanout finds the first fully matching typed candidate in a
// bounded lexical search. It uses no traces, literals, or holdout.
func SynthesizeFanout(ctx context.Context, snapshot al.Snapshot, goal FanoutGoal, train, validation []Scenario) (FanoutDraft, error) {
	ctx, cancel := context.WithTimeout(ctx, fanoutTime)
	defer cancel()
	var empty FanoutDraft
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	c, err := fanoutSpec(snapshot, goal)
	if err != nil {
		return empty, err
	}
	train, err = fanoutSplit(ctx, train, goal)
	if err != nil {
		return empty, err
	}
	validation, err = fanoutSplit(ctx, validation, goal)
	if err != nil {
		return empty, err
	}
	if err = Disjoint(train, validation); err != nil {
		return empty, err
	}
	for i, d := range c.choices {
		if ctx.Err() != nil {
			return empty, al.Reject(al.Canceled)
		}
		if i == goal.MaxCandidates {
			return empty, al.Reject(al.Limit)
		}
		doc := fanoutDocument(goal, c, d)
		plan, e := al.Compile(snapshot, doc)
		if e != nil {
			return empty, e
		}
		match := fanoutMatches(ctx, plan, train) && fanoutMatches(ctx, plan, validation)
		if ctx.Err() != nil {
			return empty, al.Reject(al.Canceled)
		}
		if match {
			accepted := FanoutDraft{
				Document: doc, PlanHash: plan.Hash(), CatalogHash: c.hash, TrainingHash: Key(al.Inputs{"examples": train}),
				ValidationHash: Key(al.Inputs{"examples": validation}), Candidates: i + 1,
				TrainingCases: len(train), ValidationCases: len(validation), choice: d,
			}
			for _, set := range [][]Scenario{train, validation} {
				for _, ex := range set {
					accepted.excluded = append(accepted.excluded, identify(ex))
				}
			}
			return accepted, nil
		}
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	return empty, al.Reject(al.Unavailable)
}
