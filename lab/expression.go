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

const (
	maxExpressionInputs     = 4
	maxExpressionAtoms      = 12
	maxExpressionCalls      = 4
	maxExpressionStates     = 4096
	maxExpressionCandidates = 128
	maxExpressionCases      = 24
	maxExpressionSplitBytes = 1 << 20
	expressionTime          = 15 * time.Second
)

// ExpressionGoal requests a result kind from named inputs without prescribing
// a topology. Only pure unary/binary calls and references to these inputs
// can form the synthesized tree. Every declared input must occur in it.
type ExpressionGoal struct {
	Inputs        al.Ports `json:"inputs"`
	Output        al.Kind  `json:"output"`
	Allow         []string `json:"allow"`
	MaxCalls      int      `json:"max_calls"`
	MaxStates     int      `json:"max_states"`
	MaxCandidates int      `json:"max_candidates"`
}

type ExpressionDraft struct {
	Document                                            al.Formula
	PlanHash, CatalogHash, TrainingHash, ValidationHash string
	Calls, Candidates, SearchStates                     int
	TrainingCases, ValidationCases                      int
	excluded                                            []splitIdentity
}

// ExpressionScore is count-only. It contains no example identities, values,
// timing or handler errors.
type ExpressionScore struct {
	Cases      int `json:"cases"`
	Correct    int `json:"correct"`
	Wrong      int `json:"wrong"`
	Missing    int `json:"missing"`
	Violations int `json:"violations"`
}

type expressionAtom struct {
	key   string
	ports []string
	in    al.Ports
	out   al.Kind
}

type expressionCatalog struct {
	atoms  []expressionAtom
	inputs []string
	hash   string
}

func expressionSpec(snapshot al.Snapshot, goal ExpressionGoal) (expressionCatalog, error) {
	var c expressionCatalog
	if len(goal.Inputs) > maxExpressionInputs || len(goal.Allow) > maxExpressionAtoms ||
		goal.MaxCalls > maxExpressionCalls || goal.MaxStates > maxExpressionStates ||
		goal.MaxCandidates > maxExpressionCandidates {
		return c, al.Reject(al.Limit)
	}
	if !draftPorts(goal.Inputs) || len(goal.Inputs) < 2 || !isChainKind(goal.Output) || len(goal.Allow) == 0 ||
		goal.MaxCalls < 1 || goal.MaxStates < 1 || goal.MaxCandidates < 1 {
		return c, al.Reject(al.Invalid)
	}
	c.inputs = slices.Sorted(maps.Keys(goal.Inputs))
	keys := slices.Clone(goal.Allow)
	slices.Sort(keys)
	specs := make([]al.Spec, 0, len(keys))
	for i, key := range keys {
		if !al.ValidOperationKey(key) || i > 0 && key == keys[i-1] {
			return expressionCatalog{}, al.Reject(al.Invalid)
		}
		spec, ok := snapshot.Lookup(key)
		if !ok {
			return expressionCatalog{}, al.Reject(al.Version)
		}
		if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return expressionCatalog{}, al.Reject(al.Denied)
		}
		if len(spec.Inputs) < 1 || len(spec.Inputs) > 2 {
			return expressionCatalog{}, al.Reject(al.Invalid)
		}
		c.atoms = append(c.atoms, expressionAtom{key, slices.Sorted(maps.Keys(spec.Inputs)), spec.Inputs, spec.Output})
		specs = append(specs, spec)
	}
	c.hash = Key(al.Inputs{"atoms": specs})
	return c, nil
}

// For each exact call count and output kind, bitmap bits enumerate the
// reachable input-dependency masks. With <=4 inputs there are 16 masks.
// Calls always decrease on recursion; this type-level table uses no values.
type expressionReach []map[al.Kind]uint16

func (r expressionReach) has(calls int, kind al.Kind, mask int) bool {
	return r[calls][kind]&(1<<mask) != 0
}

func expressionReachable(g ExpressionGoal, c expressionCatalog) expressionReach {
	r := make(expressionReach, g.MaxCalls+1)
	for i := range r {
		r[i] = make(map[al.Kind]uint16)
	}
	full := 1<<len(c.inputs) - 1
	for i, name := range c.inputs {
		r[0][g.Inputs[name]] |= 1 << (1 << i)
	}
	for calls := 1; calls <= g.MaxCalls; calls++ {
		for _, a := range c.atoms {
			leftKind := a.in[a.ports[0]]
			if len(a.ports) == 1 {
				r[calls][a.out] |= r[calls-1][leftKind]
				continue
			}
			rightKind := a.in[a.ports[1]]
			for lc := 0; lc < calls; lc++ {
				rc := calls - 1 - lc
				for lm := 1; lm <= full; lm++ {
					if !r.has(lc, leftKind, lm) {
						continue
					}
					for rm := 1; rm <= full; rm++ {
						if r.has(rc, rightKind, rm) {
							r[calls][a.out] |= 1 << (lm | rm)
						}
					}
				}
			}
		}
	}
	return r
}

type expressionTerm struct {
	input string
	atom  expressionAtom
	args  []*expressionTerm // named-port order from the verified registry
}

type expressionRank struct{ calls, candidates, states int }

type expressionSearch struct {
	ctx   context.Context
	goal  ExpressionGoal
	cat   expressionCatalog
	reach expressionReach
	rank  expressionRank
	err   error
}

func (w *expressionSearch) step() bool {
	if w.ctx.Err() != nil {
		w.err = al.Reject(al.Canceled)
		return false
	}
	if w.rank.states == w.goal.MaxStates {
		w.err = al.Reject(al.Limit)
		return false
	}
	w.rank.states++
	return true
}

// Every reachable subproblem and feasible operator/partition branch consumes
// a search state. No allocation grows with the full set of expressions.
func (w *expressionSearch) terms(calls int, kind al.Kind, mask int, emit func(*expressionTerm) bool) bool {
	if !w.step() {
		return false
	}
	if calls == 0 {
		for i, name := range w.cat.inputs {
			if 1<<i == mask && w.goal.Inputs[name] == kind {
				return emit(&expressionTerm{input: name})
			}
		}
		w.err = al.Reject(al.Conflict) // inconsistent reachability invariant
		return false
	}

	for _, a := range w.cat.atoms {
		if a.out != kind {
			continue
		}
		leftKind := a.in[a.ports[0]]
		if len(a.ports) == 1 {
			if !w.reach.has(calls-1, leftKind, mask) {
				continue
			}
			if !w.step() || !w.terms(calls-1, leftKind, mask, func(x *expressionTerm) bool {
				return emit(&expressionTerm{atom: a, args: []*expressionTerm{x}})
			}) {
				return false
			}
			continue
		}
		rightKind := a.in[a.ports[1]]
		for lc := 0; lc < calls; lc++ {
			rc := calls - 1 - lc
			for lm := 1; lm <= mask; lm++ {
				if lm&mask != lm || !w.reach.has(lc, leftKind, lm) {
					continue
				}
				for rm := 1; rm <= mask; rm++ {
					if lm|rm != mask || !w.reach.has(rc, rightKind, rm) {
						continue
					}
					if !w.step() || !w.terms(lc, leftKind, lm, func(x *expressionTerm) bool {
						return w.terms(rc, rightKind, rm, func(y *expressionTerm) bool {
							return emit(&expressionTerm{atom: a, args: []*expressionTerm{x, y}})
						})
					}) {
						return false
					}
				}
			}
		}
	}
	return true
}

// Visit complete candidates in increasing structural call count, then
// exact atom key, cost and mask splits, and recursively named-port order.
func walkExpressions(ctx context.Context, goal ExpressionGoal, cat expressionCatalog,
	visit func(*expressionTerm, expressionRank) (bool, error),
) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	w := expressionSearch{ctx: ctx, goal: goal, cat: cat, reach: expressionReachable(goal, cat)}
	full := 1<<len(cat.inputs) - 1
	for calls := 1; calls <= goal.MaxCalls; calls++ {
		if !w.reach.has(calls, goal.Output, full) {
			continue
		}
		w.rank.calls = calls
		if !w.terms(calls, goal.Output, full, func(term *expressionTerm) bool {
			if w.rank.candidates == goal.MaxCandidates {
				w.err = al.Reject(al.Limit)
				return false
			}
			w.rank.candidates++
			stop, err := visit(term, w.rank)
			w.err = err
			return err == nil && !stop
		}) {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			return w.err
		}
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return al.Reject(al.Unavailable)
}

func expressionDocument(g ExpressionGoal, root *expressionTerm) al.Formula {
	f := al.New("synthesized_expression", maps.Clone(g.Inputs))
	var lower func(*expressionTerm) al.Expr
	lower = func(x *expressionTerm) al.Expr {
		if x.input != "" {
			return al.Ref("inputs." + x.input)
		}
		args := al.Args{}
		for i, port := range x.atom.ports {
			args[port] = lower(x.args[i])
		}
		return f.Add(fmt.Sprintf("step%d", len(f.Steps)+1), x.atom.key, args)
	}
	f.Outputs["result"] = lower(root)
	return f
}

func expressionSplit(ctx context.Context, examples []Scenario, goal ExpressionGoal) ([]Scenario, error) {
	if len(examples) > maxExpressionCases {
		return nil, al.Reject(al.Limit)
	}
	if len(examples) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	out := al.Ports{"result": goal.Output}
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
		input, n, err := draftData(ex.Input, goal.Inputs)
		if err != nil {
			return nil, err
		}
		expected, m, err := draftData(ex.Expected, out)
		if err != nil {
			return nil, err
		}
		size += n + m + len(ex.ID) + len(ex.Family)
		if size > maxExpressionSplitBytes {
			return nil, al.Reject(al.Limit)
		}
		key := Key(input)
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		ids[ex.ID], families[ex.Family], seen[key] = true, true, true
		copied = append(copied, Scenario{ID: ex.ID, Family: ex.Family, Input: input, Expected: expected})
	}
	if len(families) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	return copied, nil
}

func expressionCase(ctx context.Context, p *al.Plan, ex Scenario) (bool, error) {
	actual, err := p.Execute(ctx, ex.Input, al.Limits{Timeout: time.Second, Steps: 100, Bytes: 1 << 20})
	if ctx.Err() != nil {
		return false, al.Reject(al.Canceled)
	}
	if err != nil {
		return false, err
	}
	got, err := json.Marshal(actual)
	if err != nil {
		return false, al.Reject(al.Invalid)
	}
	want, err := json.Marshal(ex.Expected)
	if err != nil {
		return false, al.Reject(al.Invalid)
	}
	return bytes.Equal(got, want), nil
}

func expressionMatches(ctx context.Context, p *al.Plan, split []Scenario) bool {
	for _, ex := range split {
		if ctx.Err() != nil {
			return false
		}
		match, err := expressionCase(ctx, p, ex)
		if err != nil || !match {
			return false
		}
	}
	return true
}

// SynthesizeExpression selects the shortest complete match to both supplied
// splits in deterministic order. It accepts neither supplied lineage nor holdout.
func SynthesizeExpression(ctx context.Context, s al.Snapshot, goal ExpressionGoal, train, validation []Scenario) (ExpressionDraft, error) {
	ctx, cancel := context.WithTimeout(ctx, expressionTime)
	defer cancel()
	var draft ExpressionDraft
	if ctx.Err() != nil {
		return draft, al.Reject(al.Canceled)
	}
	cat, err := expressionSpec(s, goal)
	if err != nil {
		return draft, err
	}
	train, err = expressionSplit(ctx, train, goal)
	if err != nil {
		return draft, err
	}
	validation, err = expressionSplit(ctx, validation, goal)
	if err != nil {
		return draft, err
	}
	if err = Disjoint(train, validation); err != nil {
		return draft, err
	}
	err = walkExpressions(ctx, goal, cat, func(term *expressionTerm, rank expressionRank) (bool, error) {
		doc := expressionDocument(goal, term)
		p, err := al.Compile(s, doc)
		if err != nil {
			return false, err
		}
		if !expressionMatches(ctx, p, train) || !expressionMatches(ctx, p, validation) {
			return false, nil
		}
		draft = ExpressionDraft{
			Document: doc, PlanHash: p.Hash(), CatalogHash: cat.hash,
			TrainingHash: Key(al.Inputs{"examples": train}), ValidationHash: Key(al.Inputs{"examples": validation}),
			Calls: rank.calls, Candidates: rank.candidates, SearchStates: rank.states,
			TrainingCases: len(train), ValidationCases: len(validation),
		}
		for _, split := range [][]Scenario{train, validation} {
			for _, ex := range split {
				draft.excluded = append(draft.excluded, identify(ex))
			}
		}
		return true, nil
	})
	if err != nil {
		return ExpressionDraft{}, err
	}
	return draft, nil
}
