package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

type DraftContract struct {
	Description string   `json:"description"`
	Inputs      al.Ports `json:"inputs"`
	Outputs     al.Ports `json:"outputs"`
	Allow       []string `json:"allow"`
}

// DraftReport identifies a checked plan; its hash does not identify the oracle.
type DraftReport struct {
	Status   string `json:"status"`
	PlanHash string `json:"plan_hash"`
	Cases    int    `json:"cases"`
}
type draftGate struct {
	in, out al.Ports
	allow   map[string]bool
	specs   []al.Spec
	cases   []Scenario
}

// MaxDraftBytes bounds each proposal or normalized fixture side.
const MaxDraftBytes = 256 << 10

// MaxDraftCases bounds independent examples per draft.
const MaxDraftCases = 64
const draftSteps = 256
const draftTime = 5 * time.Second

func draftPorts(p al.Ports) bool {
	if p == nil || len(p) > 128 {
		return false
	}
	for k, v := range p {
		if !al.ValidOperationKey(k+"@1.0.0") || strings.Contains(k, ".") {
			return false
		}
		switch v {
		case al.Bool, al.String, al.Int, al.Object, al.Array, al.Records, al.Money, al.Null:
		default:
			return false
		}
	}
	return true
}
func draftData(in al.Inputs, ports al.Ports) (al.Inputs, int, error) {
	if in == nil || len(in) != len(ports) {
		return nil, 0, al.Reject(al.Invalid)
	}
	raw, e := json.Marshal(in)
	if e != nil {
		return nil, 0, al.Reject(al.Invalid)
	}
	if len(raw) > MaxDraftBytes {
		return nil, 0, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, 0, al.Reject(al.CodeOf(e))
	}
	d := v.(al.Inputs)
	for k, t := range ports {
		x, exists := d[k]
		if !exists || !al.Matches(t, x) {
			return nil, 0, al.Reject(al.Invalid)
		}
	}
	return d, len(raw), nil
}
func newDraftContractGate(ctx context.Context, s al.Snapshot, c DraftContract) (draftGate, error) {
	g := draftGate{}
	if ctx.Err() != nil {
		return g, al.Reject(al.Canceled)
	}
	if len(c.Description) > 4096 || len(c.Allow) > 128 {
		return g, al.Reject(al.Limit)
	}
	if strings.TrimSpace(c.Description) == "" || !utf8.ValidString(c.Description) || !draftPorts(c.Inputs) || !draftPorts(c.Outputs) || len(c.Outputs) == 0 {
		return g, al.Reject(al.Invalid)
	}
	g.in, g.out = maps.Clone(c.Inputs), maps.Clone(c.Outputs)
	g.allow = map[string]bool{}
	for _, key := range c.Allow {
		if !al.ValidOperationKey(key) || g.allow[key] {
			return draftGate{}, al.Reject(al.Invalid)
		}
		spec, ok := s.Lookup(key)
		if !ok || spec.Effect != al.Pure || len(spec.Capabilities) > 0 {
			return draftGate{}, al.Reject(al.Denied)
		}
		g.allow[key] = true
		g.specs = append(g.specs, spec)
	}
	return g, nil
}

func newDraftGate(ctx context.Context, s al.Snapshot, c DraftContract, examples []Scenario) (draftGate, error) {
	if ctx.Err() != nil {
		return draftGate{}, al.Reject(al.Canceled)
	}
	if len(examples) > MaxDraftCases {
		return draftGate{}, al.Reject(al.Limit)
	}
	g, e := newDraftContractGate(ctx, s, c)
	if e != nil {
		return draftGate{}, e
	}
	if len(examples) == 0 {
		return draftGate{}, al.Reject(al.Invalid)
	}
	seen := map[string]bool{}
	size := 0
	for _, ex := range examples {
		if ctx.Err() != nil {
			return draftGate{}, al.Reject(al.Canceled)
		}
		if len(ex.ID) > 256 || ex.MaxSteps > 10000 {
			return draftGate{}, al.Reject(al.Limit)
		}
		if strings.TrimSpace(ex.ID) == "" || seen[ex.ID] || (ex.Schema != 0 && ex.Schema != 1) || ex.MaxSteps < 0 || len(ex.Observations) > 0 {
			return draftGate{}, al.Reject(al.Invalid)
		}
		seen[ex.ID] = true
		in, n, e := draftData(ex.Input, g.in)
		if e != nil {
			return draftGate{}, e
		}
		out, m, e := draftData(ex.Expected, g.out)
		if e != nil {
			return draftGate{}, e
		}
		size += n + m
		if size > 1<<20 {
			return draftGate{}, al.Reject(al.Limit)
		}
		g.cases = append(g.cases, Scenario{Input: in, Expected: out, MaxSteps: ex.MaxSteps})
	}
	return g, nil
}
func (g draftGate) compile(ctx context.Context, s al.Snapshot, proposal []byte) (*al.Plan, error) {
	fail := func(code al.Code) (*al.Plan, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(proposal) > MaxDraftBytes {
		return fail(al.Limit)
	}
	f, e := al.Parse(proposal)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	return g.compileParsed(s, f)
}

func (g draftGate) compileParsed(s al.Snapshot, f al.Formula) (*al.Plan, error) {
	fail := func(code al.Code) (*al.Plan, error) { return nil, al.Reject(code) }
	if len(f.Steps) > draftSteps {
		return fail(al.Limit)
	}
	for _, step := range f.Steps {
		if !g.allow[step.Use] {
			return fail(al.Denied)
		}
		if step.Control != nil {
			for _, alt := range step.Control.Cases {
				if !g.allow[alt] {
					return fail(al.Denied)
				}
			}
		}
	}
	p, e := al.Compile(s, f)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if !maps.Equal(p.Inputs(), g.in) || !maps.Equal(p.Explain().Outputs, g.out) {
		return fail(al.Invalid)
	}
	return p, nil
}

func (g draftGate) check(ctx context.Context, s al.Snapshot, proposal []byte) (DraftReport, error) {
	fail := func(code al.Code) (DraftReport, error) { return DraftReport{}, al.Reject(code) }
	p, e := g.compile(ctx, s, proposal)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	for _, ex := range g.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		n := ex.MaxSteps
		if n == 0 {
			n = 1024
		}
		out, e := p.Execute(ctx, ex.Input, al.Limits{Steps: n, Bytes: 2 << 20, Timeout: time.Second})
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if actual := Key(out); actual == "" || actual != Key(ex.Expected) {
			return fail(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return DraftReport{Status: "draft", PlanHash: p.Hash(), Cases: len(g.cases)}, nil
}

// CheckDraft checks a strict JSON proposal against an independent pure oracle.
func CheckDraft(ctx context.Context, s al.Snapshot, c DraftContract, proposal []byte, examples []Scenario) (DraftReport, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, e := newDraftGate(ctx, s, c, examples)
	if e != nil {
		return DraftReport{}, e
	}
	return g.check(ctx, s, proposal)
}

type draftPlannerContext struct{ ctx context.Context }

func (c draftPlannerContext) Deadline() (time.Time, bool) { return c.ctx.Deadline() }
func (c draftPlannerContext) Done() <-chan struct{}       { return c.ctx.Done() }
func (c draftPlannerContext) Err() error                  { return c.ctx.Err() }
func (draftPlannerContext) Value(any) any                 { return nil }

// ProposeChecked sends only declared schema and pure descriptors to a cooperative
// planner. Caller context values are hidden but cancellation and deadlines are
// preserved. The unsent examples are copied and validated before invoking the
// host. The planner must not mutate its returned buffer concurrently.
func ProposeChecked(ctx context.Context, model Planner, s al.Snapshot, c DraftContract, examples []Scenario) (DraftReport, error) {
	if model == nil {
		return DraftReport{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, e := newDraftGate(ctx, s, c, examples)
	if e != nil {
		return DraftReport{}, e
	}
	schema, e := json.Marshal(struct {
		Inputs  al.Ports `json:"inputs"`
		Outputs al.Ports `json:"outputs"`
	}{g.in, g.out})
	if e != nil {
		return DraftReport{}, al.Reject(al.Invalid)
	}
	proposal, e := model.Propose(draftPlannerContext{ctx: ctx}, c.Description, g.specs, schema)
	if ctx.Err() != nil {
		return DraftReport{}, al.Reject(al.Canceled)
	}
	if e != nil {
		return DraftReport{}, al.Reject(al.Unavailable)
	}
	if len(proposal) > MaxDraftBytes {
		return DraftReport{}, al.Reject(al.Limit)
	}
	return g.check(ctx, s, bytes.Clone(proposal))
}
