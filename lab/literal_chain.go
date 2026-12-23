package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	// Complete candidate set fits the existing independent experiment API.
	MaxLiteralChainGoalBytes     = 16 << 10
	maxLiteralChainAtoms         = 12
	maxLiteralChainLiterals      = 8
	maxLiteralChainLiteralString = 256
	maxLiteralChainLiteralBytes  = 4 << 10
	maxLiteralChainDepth         = 3
	maxLiteralChainStates        = 4096
	maxLiteralChainReplyBytes    = 64 << 10
)

// LiteralChainGoal requests one dynamic value and one result, via a linear
// chain of pure unary calls or binary calls with exactly one dynamic port and
// one explicitly supplied scalar literal. It contains no examples or oracle.
type LiteralChainGoal struct {
	Schema        int                   `json:"schema"`
	Input         al.Kind               `json:"input"`
	Output        al.Kind               `json:"output"`
	Allow         []string              `json:"allow"`
	Literals      []LiteralChainLiteral `json:"literals"`
	MaxDepth      int                   `json:"max_depth"`
	MaxStates     int                   `json:"max_states"`
	MaxCandidates int                   `json:"max_candidates"`
}

type LiteralChainLiteral struct {
	Kind  al.Kind `json:"kind"`
	Value any     `json:"value"`
}

type LiteralChainCandidate struct {
	ID            string `json:"id"`
	FormulaSHA256 string `json:"formula_sha256"`
	PlanSHA256    string `json:"plan_sha256"`
	// Write these exact UTF-8 bytes, not a reformatted JSON object, to use
	// FormulaSHA256 in the existing experiment-select command.
	FormulaJSON string   `json:"formula_json"`
	Operations  []string `json:"operations"`
}

// LiteralChainReport is compile-only evidence, not an experiment score.
type LiteralChainReport struct {
	Schema        int                     `json:"schema"`
	CatalogSHA256 string                  `json:"catalog_sha256"`
	SearchStates  int                     `json:"search_states"`
	Candidates    []LiteralChainCandidate `json:"candidates"`
}

type literalChainEdge struct {
	operation, dynamicPort, literalPort string
	from, to                            al.Kind
	literal                             any
}

type literalChainChoice struct {
	kind  al.Kind
	value any
	wire  string
}

func literalChainLimits(g LiteralChainGoal) error {
	if len(g.Allow) > maxLiteralChainAtoms || len(g.Literals) > maxLiteralChainLiterals ||
		g.MaxDepth > maxLiteralChainDepth || g.MaxStates > maxLiteralChainStates ||
		g.MaxCandidates > MaxExperimentCandidates {
		return al.Reject(al.Limit)
	}
	if g.Schema != 1 || !isChainKind(g.Input) || !isChainKind(g.Output) ||
		len(g.Allow) == 0 || len(g.Literals) == 0 || g.MaxDepth < 1 || g.MaxStates < 1 || g.MaxCandidates < 1 {
		return al.Reject(al.Invalid)
	}
	return nil
}

func literalChainChoices(g LiteralChainGoal) ([]literalChainChoice, error) {
	choices := make([]literalChainChoice, 0, len(g.Literals))
	size := 0
	for _, l := range g.Literals {
		switch l.Kind {
		case al.String:
			x, ok := l.Value.(string)
			if !ok || !utf8.ValidString(x) {
				return nil, al.Reject(al.Invalid)
			}
			if len(x) > maxLiteralChainLiteralString {
				return nil, al.Reject(al.Limit)
			}
		case al.Int:
			if _, ok := l.Value.(int64); !ok {
				return nil, al.Reject(al.Invalid)
			}
		case al.Bool:
			if _, ok := l.Value.(bool); !ok {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		wire, e := json.Marshal(l.Value)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(wire)
		if size > maxLiteralChainLiteralBytes {
			return nil, al.Reject(al.Limit)
		}
		choices = append(choices, literalChainChoice{l.Kind, l.Value, string(wire)})
	}
	slices.SortFunc(choices, func(a, b literalChainChoice) int {
		if a.kind < b.kind {
			return -1
		}
		if a.kind > b.kind {
			return 1
		}
		if a.wire < b.wire {
			return -1
		}
		if a.wire > b.wire {
			return 1
		}
		return 0
	})
	for i := 1; i < len(choices); i++ {
		if choices[i].kind == choices[i-1].kind && choices[i].wire == choices[i-1].wire {
			return nil, al.Reject(al.Invalid)
		}
	}
	return choices, nil
}

// Keep the same scalar-escape check as std.profileJSONUnicode, scoped to the
// pinned goal instead of modifying the generic decoder. Syntax remains al.Decode.
func literalChainScalarJSON(text string) error {
	if !utf8.ValidString(text) {
		return al.Reject(al.Invalid)
	}
	inString := false
	for i := 0; i < len(text); i++ {

		if text[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || text[i] != '\\' || i+1 >= len(text) {
			continue
		}
		i++
		if text[i] != 'u' {
			continue
		}
		if i+4 >= len(text) {
			return al.Reject(al.Invalid)
		}
		u, err := strconv.ParseUint(text[i+1:i+5], 16, 16)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		i += 4
		switch {
		case u >= 0xdc00 && u <= 0xdfff:
			return al.Reject(al.Invalid)
		case u >= 0xd800 && u <= 0xdbff:
			if i+6 >= len(text) || text[i+1:i+3] != "\\u" {
				return al.Reject(al.Invalid)
			}
			lo, err := strconv.ParseUint(text[i+3:i+7], 16, 16)
			if err != nil || lo < 0xdc00 || lo > 0xdfff {
				return al.Reject(al.Invalid)
			}
			i += 6
		}
	}
	return nil
}

// ParseLiteralChainGoal uses the engine's exact input decoder (duplicate keys,
// unknown fields, floats and out-of-range integers are not silently accepted).
func ParseLiteralChainGoal(raw []byte) (LiteralChainGoal, error) {
	var g LiteralChainGoal
	if len(raw) > MaxLiteralChainGoalBytes {
		return g, al.Reject(al.Limit)
	}
	if e := literalChainScalarJSON(string(raw)); e != nil {
		return g, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return g, e
	}
	m, ok := v.(al.Inputs)
	if !ok || !experimentKeys(m, "schema", "input", "output", "allow", "literals", "max_depth", "max_states", "max_candidates") {
		return g, al.Reject(al.Invalid)
	}
	schema, sok := m["schema"].(int64)
	input, iok := m["input"].(string)
	output, ook := m["output"].(string)
	depth, dok := m["max_depth"].(int64)
	states, tok := m["max_states"].(int64)
	candidates, cok := m["max_candidates"].(int64)
	allow, aok := m["allow"].([]any)
	literals, lok := m["literals"].([]any)
	if !sok || !iok || !ook || !dok || !tok || !cok || !aok || !lok || schema != 1 || depth < 1 || states < 1 || candidates < 1 {
		return g, al.Reject(al.Invalid)
	}
	if depth > maxLiteralChainDepth || states > maxLiteralChainStates || candidates > MaxExperimentCandidates || len(allow) > maxLiteralChainAtoms || len(literals) > maxLiteralChainLiterals {
		return g, al.Reject(al.Limit)
	}
	g = LiteralChainGoal{Schema: 1, Input: al.Kind(input), Output: al.Kind(output), MaxDepth: int(depth), MaxStates: int(states), MaxCandidates: int(candidates)}
	for _, a := range allow {
		key, ok := a.(string)
		if !ok {
			return LiteralChainGoal{}, al.Reject(al.Invalid)
		}
		g.Allow = append(g.Allow, key)
	}
	for _, raw := range literals {
		l, ok := raw.(al.Inputs)
		if !ok || !experimentKeys(l, "kind", "value") {
			return LiteralChainGoal{}, al.Reject(al.Invalid)
		}
		kind, ok := l["kind"].(string)
		if !ok {
			return LiteralChainGoal{}, al.Reject(al.Invalid)
		}
		g.Literals = append(g.Literals, LiteralChainLiteral{al.Kind(kind), l["value"]})
	}
	if e = literalChainLimits(g); e != nil {
		return LiteralChainGoal{}, e
	}
	if _, e = literalChainChoices(g); e != nil {
		return LiteralChainGoal{}, e
	}
	return g, nil
}

func literalChainCatalog(s al.Snapshot, g LiteralChainGoal) ([]literalChainEdge, string, error) {
	if e := literalChainLimits(g); e != nil {
		return nil, "", e
	}
	literals, e := literalChainChoices(g)
	if e != nil {
		return nil, "", e
	}
	allow := slices.Clone(g.Allow)
	slices.Sort(allow)
	specs := make([]al.Spec, 0, len(allow))
	var edges []literalChainEdge
	for i, key := range allow {
		if !al.ValidOperationKey(key) || i > 0 && key == allow[i-1] {
			return nil, "", al.Reject(al.Invalid)
		}
		spec, ok := s.Lookup(key)
		if !ok {
			return nil, "", al.Reject(al.Version)
		}
		if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return nil, "", al.Reject(al.Denied)
		}
		if len(spec.Inputs) < 1 || len(spec.Inputs) > 2 || !isChainKind(spec.Output) {
			return nil, "", al.Reject(al.Invalid)
		}
		ports := slices.Sorted(maps.Keys(spec.Inputs))
		for i, dynamic := range ports {
			if !isChainKind(spec.Inputs[dynamic]) {
				return nil, "", al.Reject(al.Invalid)
			}
			if len(ports) == 1 {
				edges = append(edges, literalChainEdge{operation: key, dynamicPort: dynamic, from: spec.Inputs[dynamic], to: spec.Output})
				continue
			}
			fixed := ports[1-i]
			for _, l := range literals {
				if spec.Inputs[fixed] == l.kind {
					edges = append(edges, literalChainEdge{operation: key, dynamicPort: dynamic, literalPort: fixed, from: spec.Inputs[dynamic], to: spec.Output, literal: l.value})
				}
			}
		}
		specs = append(specs, spec)
	}
	return edges, Key(al.Inputs{"atoms": specs}), nil
}

// GenerateLiteralChainCandidates exhaustively enumerates the bounded typed
// fragment. It does not execute handlers, inspect data, or return a partial
// candidate set on a resource limit. Validation/holdout remain separate.
func GenerateLiteralChainCandidates(ctx context.Context, s al.Snapshot, g LiteralChainGoal) (LiteralChainReport, error) {
	fail := func(code al.Code) (LiteralChainReport, error) { return LiteralChainReport{}, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	edges, cat, e := literalChainCatalog(s, g)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	reach := make([]map[al.Kind]bool, g.MaxDepth+1)
	reach[0] = map[al.Kind]bool{g.Output: true}
	for n := 1; n <= g.MaxDepth; n++ {
		reach[n] = map[al.Kind]bool{g.Output: true}
		for _, edge := range edges {
			if reach[n-1][edge.to] {
				reach[n][edge.from] = true
			}
		}
	}
	type path struct {
		kind  al.Kind
		edges []literalChainEdge
	}
	queue := []path{{kind: g.Input}}
	report := LiteralChainReport{Schema: 1, CatalogSHA256: cat, SearchStates: 1, Candidates: []LiteralChainCandidate{}}
	seen := map[string]string{}
	for len(queue) > 0 {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		current := queue[0]
		queue = queue[1:]
		if current.kind == g.Output && len(current.edges) > 0 {
			f := al.New("literal_chain", al.Ports{"value": g.Input})
			x := al.Ref("inputs.value")
			ops := make([]string, 0, len(current.edges))
			for i, edge := range current.edges {
				args := al.Args{edge.dynamicPort: x}
				if edge.literalPort != "" {
					args[edge.literalPort] = al.Value(edge.literal)
				}
				x = f.Add(fmt.Sprintf("step%d", i+1), edge.operation, args)
				ops = append(ops, edge.operation)
			}
			f.Outputs["result"] = x
			p, e := al.Compile(s, f)
			if e != nil {
				return fail(al.CodeOf(e))
			}
			if e = p.RequirePure(); e != nil {
				return fail(al.CodeOf(e))
			}
			doc := p.Canonical()
			if len(doc) > MaxDraftBytes {
				return fail(al.Limit)
			}
			digest := chainDigest(doc)
			if prior, ok := seen[p.Hash()]; ok {
				if prior != digest {
					return fail(al.Conflict)
				}
			} else {
				if len(report.Candidates) == g.MaxCandidates {
					return fail(al.Limit)
				}
				seen[p.Hash()] = digest
				report.Candidates = append(report.Candidates, LiteralChainCandidate{
					ID: fmt.Sprintf("candidate%d", len(report.Candidates)+1), FormulaSHA256: digest, PlanSHA256: p.Hash(), FormulaJSON: string(doc), Operations: ops,
				})
			}
		}
		depth := len(current.edges) + 1
		if depth > g.MaxDepth {
			continue
		}
		for _, edge := range edges {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			if edge.from != current.kind || !reach[g.MaxDepth-depth][edge.to] {
				continue
			}
			if report.SearchStates == g.MaxStates {
				return fail(al.Limit)
			}
			report.SearchStates++
			queue = append(queue, path{edge.to, append(slices.Clone(current.edges), edge)})
		}
	}
	wire, e := json.Marshal(report)
	if e != nil {
		return fail(al.Failed)
	}
	// Reserve space for the CLI envelope/goal pin as well.
	if len(wire) > maxLiteralChainReplyBytes-256 {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
