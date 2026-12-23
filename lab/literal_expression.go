package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxLiteralExpressionGoalBytes = 16 << 10
	maxLiteralExpressionLiterals  = 4
	maxLiteralExpressionCalls     = 3
)

// LiteralExpressionGoal describes a two-input typed expression tree containing
// at least one use of a single chosen scalar literal. Leaves may repeat;
// mixed literal values, arbitrary shared-node DAGs and evaluation are outside
// this bounded fragment.
type LiteralExpressionGoal struct {
	Schema        int                   `json:"schema"`
	Inputs        al.Ports              `json:"inputs"`
	Output        al.Kind               `json:"output"`
	Allow         []string              `json:"allow"`
	Literals      []LiteralChainLiteral `json:"literals"`
	MaxCalls      int                   `json:"max_calls"`
	MaxStates     int                   `json:"max_states"`
	MaxCandidates int                   `json:"max_candidates"`
}

type LiteralExpressionReport struct {
	Schema        int                     `json:"schema"`
	CatalogSHA256 string                  `json:"catalog_sha256"`
	SearchStates  int                     `json:"search_states"`
	Candidates    []LiteralChainCandidate `json:"candidates"`
}

func literalExpressionLimits(g LiteralExpressionGoal) error {
	if len(g.Inputs) > 2 || len(g.Allow) > maxExpressionAtoms || len(g.Literals) > maxLiteralExpressionLiterals ||
		g.MaxCalls > maxLiteralExpressionCalls || g.MaxStates > maxExpressionStates || g.MaxCandidates > MaxExperimentCandidates {
		return al.Reject(al.Limit)
	}
	if g.Schema != 1 || len(g.Inputs) != 2 || !draftPorts(g.Inputs) || !isChainKind(g.Output) ||
		len(g.Allow) == 0 || len(g.Literals) == 0 || g.MaxCalls < 1 || g.MaxStates < 1 || g.MaxCandidates < 1 {
		return al.Reject(al.Invalid)
	}
	return nil
}

func ParseLiteralExpressionGoal(raw []byte) (LiteralExpressionGoal, error) {
	var g LiteralExpressionGoal
	fail := func(c al.Code) (LiteralExpressionGoal, error) { return LiteralExpressionGoal{}, al.Reject(c) }
	if len(raw) > MaxLiteralExpressionGoalBytes {
		return fail(al.Limit)
	}
	if e := literalChainScalarJSON(string(raw)); e != nil {
		return g, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return g, e
	}
	m, ok := v.(al.Inputs)
	if !ok || !experimentKeys(m, "schema", "inputs", "output", "allow", "literals", "max_calls", "max_states", "max_candidates") {
		return fail(al.Invalid)
	}
	schema, a := m["schema"].(int64)
	inputs, b := m["inputs"].(al.Inputs)
	output, c := m["output"].(string)
	calls, d := m["max_calls"].(int64)
	states, f := m["max_states"].(int64)
	candidates, h := m["max_candidates"].(int64)
	allow, i := m["allow"].([]any)
	literals, j := m["literals"].([]any)
	if !a || !b || !c || !d || !f || !h || !i || !j || schema != 1 || calls < 1 || states < 1 || candidates < 1 {
		return fail(al.Invalid)
	}
	if len(inputs) > 2 || len(allow) > maxExpressionAtoms || len(literals) > maxLiteralExpressionLiterals || calls > maxLiteralExpressionCalls ||
		states > maxExpressionStates || candidates > MaxExperimentCandidates {
		return fail(al.Limit)
	}
	g = LiteralExpressionGoal{Schema: 1, Inputs: al.Ports{}, Output: al.Kind(output), MaxCalls: int(calls), MaxStates: int(states), MaxCandidates: int(candidates)}
	for name, x := range inputs {
		kind, ok := x.(string)
		if !ok {
			return fail(al.Invalid)
		}
		g.Inputs[name] = al.Kind(kind)
	}
	for _, x := range allow {
		key, ok := x.(string)
		if !ok {
			return fail(al.Invalid)
		}
		g.Allow = append(g.Allow, key)
	}
	for _, x := range literals {
		l, ok := x.(al.Inputs)
		if !ok || !experimentKeys(l, "kind", "value") {
			return fail(al.Invalid)
		}
		kind, ok := l["kind"].(string)
		if !ok {
			return fail(al.Invalid)
		}
		g.Literals = append(g.Literals, LiteralChainLiteral{Kind: al.Kind(kind), Value: l["value"]})
	}
	if e = literalExpressionLimits(g); e != nil {
		return LiteralExpressionGoal{}, e
	}
	if _, e = literalChainChoices(LiteralChainGoal{Literals: g.Literals}); e != nil {
		return LiteralExpressionGoal{}, e
	}
	return g, nil
}

// The virtual input only participates in the existing reachability mask.
// Choose a fresh name even if a caller uses the same prefix.
func literalExpressionVirtual(inputs al.Ports) string {
	for i := 0; ; i++ {
		name := fmt.Sprintf("loom_literal%d", i)
		if _, ok := inputs[name]; !ok {
			return name
		}
	}
}

func literalExpressionDocument(g LiteralExpressionGoal, root *expressionTerm, virtual string, literal any) (al.Formula, []string) {
	f := al.New("literal_expression", maps.Clone(g.Inputs))
	ops := []string{}
	var lower func(*expressionTerm) al.Expr
	lower = func(x *expressionTerm) al.Expr {
		if x.input == virtual {
			return al.Value(literal)
		}
		if x.input != "" {
			return al.Ref("inputs." + x.input)
		}
		args := al.Args{}
		for i, port := range x.atom.ports {
			args[port] = lower(x.args[i])
		}
		ops = append(ops, x.atom.key)
		return f.Add(fmt.Sprintf("step%d", len(f.Steps)+1), x.atom.key, args)
	}
	f.Outputs["result"] = lower(root)
	return f, ops
}

// GenerateLiteralExpressionCandidates reuses the existing type-directed term
// enumerator without any example/oracle evaluation. It returns a complete
// bounded set or a whole-result refusal.
func GenerateLiteralExpressionCandidates(ctx context.Context, s al.Snapshot, g LiteralExpressionGoal) (LiteralExpressionReport, error) {
	fail := func(c al.Code) (LiteralExpressionReport, error) { return LiteralExpressionReport{}, al.Reject(c) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if e := literalExpressionLimits(g); e != nil {
		return fail(al.CodeOf(e))
	}
	literals, e := literalChainChoices(LiteralChainGoal{Literals: g.Literals})
	if e != nil {
		return fail(al.CodeOf(e))
	}
	virtual := literalExpressionVirtual(g.Inputs)
	searches := make([]expressionSearch, len(literals))
	report := LiteralExpressionReport{Schema: 1, Candidates: []LiteralChainCandidate{}}
	for i, l := range literals {
		in := maps.Clone(g.Inputs)
		in[virtual] = l.kind
		typed := ExpressionGoal{Inputs: in, Output: g.Output, Allow: g.Allow, MaxCalls: g.MaxCalls, MaxStates: g.MaxStates, MaxCandidates: g.MaxCandidates}
		cat, e := expressionSpec(s, typed)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		report.CatalogSHA256 = cat.hash
		searches[i] = expressionSearch{ctx: ctx, goal: typed, cat: cat, reach: expressionReachable(typed, cat)}
	}
	seen := map[string]string{}
	// Search is ordered by call count then canonical literal, then existing
	// exact atom/port/cost/dependency traversal. Every search uses the same
	// state counter, not an independent budget per literal.
	for calls := 1; calls <= g.MaxCalls; calls++ {
		for i, l := range literals {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			w := &searches[i]
			full := 1<<len(w.cat.inputs) - 1
			if !w.reach.has(calls, g.Output, full) {
				continue
			}
			w.rank.states = report.SearchStates
			ok := w.terms(calls, g.Output, full, func(root *expressionTerm) bool {
				f, ops := literalExpressionDocument(g, root, virtual, l.value)
				p, e := al.Compile(s, f)
				if e != nil {
					w.err = e
					return false
				}
				if e = p.RequirePure(); e != nil {
					w.err = e
					return false
				}
				doc := p.Canonical()
				if len(doc) > MaxDraftBytes {
					w.err = al.Reject(al.Limit)
					return false
				}
				digest := chainDigest(doc)
				if prior, ok := seen[p.Hash()]; ok {
					if prior != digest {
						w.err = al.Reject(al.Conflict)
						return false
					}
					return true
				}
				if len(report.Candidates) == g.MaxCandidates {
					w.err = al.Reject(al.Limit)
					return false
				}
				seen[p.Hash()] = digest
				report.Candidates = append(report.Candidates, LiteralChainCandidate{ID: fmt.Sprintf("candidate%d", len(report.Candidates)+1),
					FormulaSHA256: digest, PlanSHA256: p.Hash(), FormulaJSON: string(doc), Operations: ops})
				return true
			})
			if !ok {
				if ctx.Err() != nil {
					return fail(al.Canceled)
				}
				if w.err == nil {
					return fail(al.Conflict)
				}
				return fail(al.CodeOf(w.err))
			}
			report.SearchStates = w.rank.states
		}
	}
	wire, e := json.Marshal(report)
	if e != nil {
		return fail(al.Failed)
	}
	if len(wire) > maxLiteralChainReplyBytes-256 {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
