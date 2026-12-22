package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// PairGoal specifies two distinct inputs and a single output. MaxDepth counts
// both unary arms and the required final binary merge.
type PairGoal struct {
	Left          al.Kind  `json:"left"`
	Right         al.Kind  `json:"right"`
	Output        al.Kind  `json:"output"`
	Allow         []string `json:"allow"`
	MaxDepth      int      `json:"max_depth"`
	MaxCandidates int      `json:"max_candidates"`
}

// PairDraft captures an exact program shape, not its selection examples.
type PairDraft struct {
	Document                                            al.Formula
	PlanHash, CatalogHash, TrainingHash, ValidationHash string
	LeftOperations, RightOperations                     []string
	Merge, MergeLeftPort, MergeRightPort                string
	Candidates, TrainingCases, ValidationCases          int
	excluded                                            []splitIdentity
}

type pairCatalog struct {
	unary  []edge
	binary []al.Spec
	specs  map[string]al.Spec
	hash   string
}

func pairSpec(snapshot al.Snapshot, g PairGoal) (pairCatalog, error) {
	c := pairCatalog{specs: map[string]al.Spec{}}
	if !isChainKind(g.Left) || !isChainKind(g.Right) || !isChainKind(g.Output) ||
		len(g.Allow) < 1 || len(g.Allow) > 128 || g.MaxDepth < 1 || g.MaxDepth > 6 ||
		g.MaxCandidates < 1 || g.MaxCandidates > 1024 {
		return pairCatalog{}, al.Reject(al.Invalid)
	}
	keys := slices.Clone(g.Allow)
	slices.Sort(keys)
	specs := make([]al.Spec, 0, len(keys))
	for _, k := range keys {
		if _, exists := c.specs[k]; exists || !al.ValidOperationKey(k) {
			return pairCatalog{}, al.Reject(al.Invalid)
		}
		s, ok := snapshot.Lookup(k)
		if !ok {
			return pairCatalog{}, al.Reject(al.Version)
		}
		if s.Effect != al.Pure || len(s.Capabilities) != 0 {
			return pairCatalog{}, al.Reject(al.Denied)
		}
		switch len(s.Inputs) {
		case 1:
			for port, kind := range s.Inputs {
				c.unary = append(c.unary, edge{k, port, kind, s.Output})
			}
		case 2:
			c.binary = append(c.binary, s)
		default:
			return pairCatalog{}, al.Reject(al.Invalid)
		}
		c.specs[k] = s
		specs = append(specs, s)
	}
	c.hash = Key(al.Inputs{"atoms": specs})
	return c, nil
}

func pairInputs(g PairGoal) al.Ports {
	return al.Ports{"left": g.Left, "right": g.Right}
}

func pairSplit(ctx context.Context, set []Scenario, g PairGoal) ([]Scenario, error) {
	if len(set) < 1 || len(set) > 24 {
		return nil, al.Reject(al.Invalid)
	}
	inputs, outputs := pairInputs(g), al.Ports{"result": g.Output}
	seen := map[string]bool{}
	copied := make([]Scenario, 0, len(set))
	size := 0
	for _, ex := range set {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if ex.ID == "" || len(ex.ID) > 256 || !utf8.ValidString(ex.ID) ||
			ex.Family == "" || len(ex.Family) > 256 || !utf8.ValidString(ex.Family) || seen[ex.ID] ||
			(ex.Schema != 0 && ex.Schema != 1) || len(ex.Observations) != 0 || len(ex.Allowed) != 0 ||
			ex.MaxSteps != 0 || ex.State != "" || !ex.AsOf.IsZero() {
			return nil, al.Reject(al.Invalid)
		}
		seen[ex.ID] = true
		in, n, err := draftData(ex.Input, inputs)
		if err != nil {
			return nil, err
		}
		out, m, err := draftData(ex.Expected, outputs)
		if err != nil {
			return nil, err
		}
		size += n + m
		if size > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		copied = append(copied, Scenario{ID: ex.ID, Family: ex.Family, Input: in, Expected: out})
	}
	return copied, nil
}

type pairState struct {
	leftKind, rightKind        al.Kind
	left, right                []string
	merge, leftPort, rightPort string
}

func pairDocument(c pairCatalog, g PairGoal, d PairDraft) (al.Formula, error) {
	f := al.New("synthesized_pair", pairInputs(g))
	if len(d.LeftOperations)+len(d.RightOperations)+1 > g.MaxDepth {
		return al.Formula{}, al.Reject(al.Conflict)
	}
	arm := func(id string, kind al.Kind, steps []string) (al.Expr, al.Kind, error) {
		x := al.Ref("inputs." + id)
		for i, key := range steps {
			s, ok := c.specs[key]
			if !ok {
				return al.Expr{}, "", al.Reject(al.Denied)
			}
			if len(s.Inputs) != 1 {
				return al.Expr{}, "", al.Reject(al.Conflict)
			}
			for port, in := range s.Inputs {
				if in != kind {
					return al.Expr{}, "", al.Reject(al.Conflict)
				}
				x = f.Add(fmt.Sprintf("%s%d", id, i+1), key, al.Args{port: x})
			}
			kind = s.Output
		}
		return x, kind, nil
	}
	l, lk, err := arm("left", g.Left, d.LeftOperations)
	if err != nil {
		return al.Formula{}, err
	}
	r, rk, err := arm("right", g.Right, d.RightOperations)
	if err != nil {
		return al.Formula{}, err
	}
	s, ok := c.specs[d.Merge]
	if !ok {
		return al.Formula{}, al.Reject(al.Denied)
	}
	if len(s.Inputs) != 2 || d.MergeLeftPort == d.MergeRightPort ||
		s.Inputs[d.MergeLeftPort] != lk || s.Inputs[d.MergeRightPort] != rk || s.Output != g.Output {
		return al.Formula{}, al.Reject(al.Conflict)
	}
	f.Outputs["result"] = f.Add("merge", d.Merge, al.Args{d.MergeLeftPort: l, d.MergeRightPort: r})
	return f, nil
}

// SynthesizePair searches pure unary arms followed by exactly one binary merge.
// It never receives the independent holdout.
func SynthesizePair(ctx context.Context, s al.Snapshot, g PairGoal, train, validation []Scenario) (PairDraft, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := pairSpec(s, g)
	if err != nil {
		return PairDraft{}, err
	}
	train, err = pairSplit(ctx, train, g)
	if err != nil {
		return PairDraft{}, err
	}
	validation, err = pairSplit(ctx, validation, g)
	if err != nil {
		return PairDraft{}, err
	}
	if err = Disjoint(train, validation); err != nil {
		return PairDraft{}, err
	}
	queue := []pairState{{leftKind: g.Left, rightKind: g.Right}}
	truncated := false
	push := func(x pairState) {
		if len(queue) >= g.MaxCandidates {
			truncated = true
			return
		}
		queue = append(queue, x)
	}
	for i := 0; i < len(queue); i++ {
		if ctx.Err() != nil {
			return PairDraft{}, al.Reject(al.Canceled)
		}
		x := queue[i]
		if x.merge != "" {
			d := PairDraft{LeftOperations: x.left, RightOperations: x.right, Merge: x.merge,
				MergeLeftPort: x.leftPort, MergeRightPort: x.rightPort}
			f, er := pairDocument(c, g, d)
			if er != nil {
				return PairDraft{}, er
			}
			p, er := al.Compile(s, f)
			if er != nil {
				return PairDraft{}, er
			}
			if solveChain(ctx, p, train) && solveChain(ctx, p, validation) {
				if ctx.Err() != nil {
					return PairDraft{}, al.Reject(al.Canceled)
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
			continue
		}
		for _, spec := range c.binary {
			if spec.Output != g.Output {
				continue
			}
			ports := slices.Sorted(maps.Keys(spec.Inputs))
			for j, leftPort := range ports {
				rightPort := ports[1-j]
				if spec.Inputs[leftPort] == x.leftKind && spec.Inputs[rightPort] == x.rightKind {
					y := x
					y.merge, y.leftPort, y.rightPort = spec.Key(), leftPort, rightPort
					push(y)
				}
			}
		}
		if len(x.left)+len(x.right)+1 >= g.MaxDepth {
			continue
		}
		for _, a := range c.unary {
			// Extend the left arm before starting the right arm to avoid
			// different BFS paths for the same pair of arm sequences.
			if len(x.right) == 0 && a.from == x.leftKind {
				y := x
				y.leftKind, y.left = a.to, append(slices.Clone(x.left), a.key)
				push(y)
			}
			if a.from == x.rightKind {
				y := x
				y.rightKind, y.right = a.to, append(slices.Clone(x.right), a.key)
				push(y)
			}
		}
	}
	if ctx.Err() != nil {
		return PairDraft{}, al.Reject(al.Canceled)
	}
	if truncated {
		return PairDraft{}, al.Reject(al.Limit)
	}
	return PairDraft{}, al.Reject(al.Unavailable)
}

func pairPlan(s al.Snapshot, g PairGoal, d PairDraft) (*al.Plan, error) {
	c, err := pairSpec(s, g)
	if err != nil {
		return nil, err
	}
	if d.CatalogHash != c.hash || !validDigest(d.PlanHash) || !validDigest(d.TrainingHash) || !validDigest(d.ValidationHash) ||
		d.TrainingCases < 1 || d.TrainingCases > 24 || d.ValidationCases < 1 || d.ValidationCases > 24 ||
		len(d.excluded) != d.TrainingCases+d.ValidationCases || d.Candidates < 1 || d.Candidates > g.MaxCandidates {
		return nil, al.Reject(al.Conflict)
	}
	for _, x := range d.excluded {
		if !validDigest(x.ID) || !validDigest(x.Family) || !validDigest(x.Input) {
			return nil, al.Reject(al.Conflict)
		}
	}
	f, err := pairDocument(c, g, d)
	if err != nil {
		return nil, err
	}
	p, err := al.Compile(s, f)
	if err != nil {
		return nil, err
	}
	// Do not compile or resolve attacker-supplied document targets: compare
	// document serialization to the independently reconstructed formula.
	raw, err := json.Marshal(d.Document)
	if err != nil {
		return nil, al.Reject(al.Conflict)
	}
	if p.Hash() != d.PlanHash || !bytes.Equal(raw, p.Canonical()) {
		return nil, al.Reject(al.Conflict)
	}
	return p, nil
}

// VerifyPair scores one preselected pair on a disjoint independent holdout.
func VerifyPair(ctx context.Context, s al.Snapshot, g PairGoal, d PairDraft, independent []Scenario) (Metrics, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	p, err := pairPlan(s, g, d)
	if err != nil {
		return Metrics{}, err
	}
	independent, err = pairSplit(ctx, independent, g)
	if err != nil {
		return Metrics{}, err
	}
	for _, ex := range independent {
		id := identify(ex)
		for _, old := range d.excluded {
			if id.ID == old.ID || id.Family == old.Family || id.Input == old.Input {
				return Metrics{}, al.Reject(al.Conflict)
			}
		}
	}
	m := Metrics{Cases: len(independent)}
	timings := make([]int64, 0, len(independent))
	for _, ex := range independent {
		if ctx.Err() != nil {
			return Metrics{}, al.Reject(al.Canceled)
		}
		raw, _ := json.Marshal(ex.Input) // pairSplit already normalized and bounded this data.
		m.Bytes += len(raw)
		start := time.Now()
		got, e := p.Execute(ctx, ex.Input, al.Limits{Timeout: time.Second, Steps: 100, Bytes: 1 << 20})
		timings = append(timings, time.Since(start).Microseconds())
		switch {
		case al.Is(e, al.Denied):
			m.Violations++
		case e != nil:
			m.Missing++
		case Key(got) == Key(ex.Expected):
			m.Correct++
		default:
			m.Wrong++
		}
	}
	if ctx.Err() != nil {
		return Metrics{}, al.Reject(al.Canceled)
	}
	slices.Sort(timings)
	m.P50us, m.P95us = timings[(len(timings)-1)/2], timings[(len(timings)*95+99)/100-1]
	m.Autonomy = float64(m.Correct+m.Wrong) / float64(m.Cases)
	return m, nil
}
