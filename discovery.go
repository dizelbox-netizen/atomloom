package atomloom

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
)

//go:embed loom.schema.json
var schemaJSON string

// Schema returns an independent copy of the JSON Schema for editor tooling.
// Resolve operations, types and dependencies with Compiler.ValidateJSON.
func Schema() json.RawMessage { return json.RawMessage(schemaJSON) }

// OperatorSpec describes a step's control object. Required and Optional list
// fields besides op. With describes ports added to the target's signature.
type OperatorSpec struct {
	Name     string   `json:"name"`
	Summary  string   `json:"summary"`
	Required []string `json:"required"`
	Optional []string `json:"optional"`
	With     Ports    `json:"with,omitempty"`
}

var operatorSpecs = map[string]OperatorSpec{
	"transform": {Summary: "Transform ordered records through a bounded pure object-to-object call without identifiers.", With: Ports{"items": Records}},
	"scan":      {Summary: "Return ordered post-item accumulator snapshots from a bounded pure reducer.", With: Ports{"items": Records}},
	"fold":      {Summary: "Combine ordered records through a bounded pure reducer whose result matches its state kind.", With: Ports{"items": Records}},
	"find":      {Summary: "Return the first original matching record and index using a bounded pure predicate.", With: Ports{"items": Records}},
	"filter":    {Summary: "Keep original records in order using a bounded pure predicate with item: object and one boolean result."},
	"attempt":   {Summary: "Return a typed success or recoverable failure for one pure or read call. Denials and cancellations still stop execution."},
	"iterate":   {Summary: "Repeat a pure or read target with explicit object state until it returns done or the iteration limit is reached.", Required: []string{"iterations"}, With: Ports{"state": Object}},
	"cache":     {Summary: "Memoize successful calls to an exact pure atom within one execution."},
	"call":      {Summary: "Invoke the target once."},
	"assert":    {Summary: "Require a true condition before invoking the target.", With: Ports{"when": Bool}},
	"if":        {Summary: "Use the main target if true, otherwise cases.else.", Required: []string{"cases"}, With: Ports{"when": Bool}},
	"switch":    {Summary: "Select a named case or use the main target by default.", Required: []string{"cases"}, With: Ports{"when": String}},
	"fallback":  {Summary: "On temporary failure use cases.else once. Only pure and read targets are allowed.", Required: []string{"cases"}},
	"parallel":  {Summary: "Run the main target and named cases, returning an object keyed by branch.", Required: []string{"cases", "workers"}},
	"retry":     {Summary: "Retry temporary failures with backoff. Only pure and read targets are allowed.", Required: []string{"attempts"}, Optional: []string{"delay_ms"}},
	"timeout":   {Summary: "Invoke a pure target once under a bounded cooperative deadline.", Required: []string{"timeout_ms"}},
	"map":       {Summary: "Replace the target's item object with items. Return ordered records.", Required: []string{"workers", "batch"}, Optional: []string{"collect", "rate"}, With: Ports{"items": Records}},
	"foreach":   {Summary: "Process items in batches using the target's item object. Return ordered records.", Required: []string{"workers", "batch"}, Optional: []string{"collect", "rate"}, With: Ports{"items": Records}},
}

// Operators lists the control operators accepted by the parser, sorted by name.
func Operators() []OperatorSpec {
	out := make([]OperatorSpec, 0, len(operatorSpecs))
	for _, name := range slices.Sorted(maps.Keys(operatorSpecs)) {
		op := operatorSpecs[name]
		op.Name = name
		op.Required = append([]string{}, op.Required...)
		op.Optional = append([]string{}, op.Optional...)
		op.With = maps.Clone(op.With)
		out = append(out, op)
	}
	return out
}

// Catalog describes a compiler configuration. Listing a capability does not
// authorize its use. The host still controls access at execution time.
type Catalog struct {
	SchemaVersion int            `json:"schema_version"`
	Kinds         []Kind         `json:"kinds"`
	Effects       []Effect       `json:"allowed_effects"`
	Atoms         []Spec         `json:"atoms"`
	Operators     []OperatorSpec `json:"operators"`
	Formulas      []string       `json:"formulas"`
}

// Catalog returns metadata only. It never calls an atom or returns formula bodies.
func (c Compiler) Catalog() Catalog {
	v := Catalog{
		SchemaVersion: 1,
		Kinds:         []Kind{Array, Bool, Int, Money, Null, Object, Records, String},
		Effects:       []Effect{Pure},
		Atoms:         c.Atoms.Catalog(),
		Operators:     Operators(),
		Formulas:      append([]string{}, slices.Sorted(maps.Keys(c.Formulas))...),
	}
	for _, effect := range []Effect{Read, Write, External} {
		if c.Allow[effect] {
			v.Effects = append(v.Effects, effect)
		}
	}
	return v
}

// Validate checks a Go formula against this compiler, including nested plans
// and the host's effect ceiling. No handler is invoked.
func (c Compiler) Validate(f Formula) error {
	_, err := c.Compile(f)
	return err
}

// ValidateJSON checks a strict JSON document without running its operations.
func (c Compiler) ValidateJSON(raw []byte) error {
	_, err := c.CompileJSON(raw)
	return err
}

// CompileJSON parses and checks raw bytes once. The returned plan owns its data.
func (c Compiler) CompileJSON(raw []byte) (*Plan, error) {
	f, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return c.compileParsed(f)
}

// Capabilities returns the static union for every branch, including nested calls.
func (p *Plan) Capabilities() []string {
	seen := map[string]bool{}
	for _, node := range p.view.Nodes {
		for _, capability := range node.Atom.Capabilities {
			seen[capability] = true
		}
	}
	return append([]string{}, slices.Sorted(maps.Keys(seen))...)
}

// ValidateInputs checks the same JSON boundary and port types as Execute.
// It does not evaluate conditions, access data sources or authorize effects.
func (p *Plan) ValidateInputs(in Inputs) error {
	_, err := p.prepareInputs(in)
	return err
}

// Name is the document's declared name, not a version or an authorization key.
func (p *Plan) Name() string { return p.doc.Name }

// Inputs returns an independent copy of the declared input ports.
func (p *Plan) Inputs() Ports { return maps.Clone(p.doc.Inputs) }

// Outputs returns an independent copy of the inferred output ports.
func (p *Plan) Outputs() Ports { return maps.Clone(p.view.Outputs) }

// MatchesInterface checks named subsets of the plan's typed boundary without
// copying descriptors or invoking the plan.
func (p *Plan) MatchesInterface(inputs, outputs Ports) bool {
	for name, kind := range inputs {
		if actual, ok := p.doc.Inputs[name]; !ok || actual != kind {
			return false
		}
	}
	for name, kind := range outputs {
		if actual, ok := p.view.Outputs[name]; !ok || actual != kind {
			return false
		}
	}
	return true
}
