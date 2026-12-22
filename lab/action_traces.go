package lab

import (
	"context"
	"reflect"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// ActionSuite is a validated offline oracle. Its snapshot must come from a
// trusted host. Only pure atoms execute. All other calls require a fixture
// reply at the current position of an allowed path.
type ActionSuite struct {
	atoms  al.Snapshot
	digest string
	cases  []actionCase
}

type actionCase struct {
	input, expected al.Inputs
	mustReview      bool
	root            actionNode
}

type actionCall struct{ use, argsHash string }

type actionNode struct {
	next  map[actionCall]*actionNode
	reply any
	end   bool
}

func (n *actionNode) mismatch(key string, mustReview bool) string {
	if n.end {
		if mustReview {
			return "action_after_stop"
		}
		return "extra_action"
	}
	for allowed := range n.next {
		if allowed.use == key {
			return "argument_mismatch"
		}
	}
	return "unexpected_action"
}

// ActionReport omits case labels, arguments, replies and raw diagnostics.
// Metrics.Eligible treats any trace violation as disqualifying.
type ActionReport struct {
	PlanHash  string        `json:"plan_sha256"`
	SuiteHash string        `json:"suite_sha256"`
	Metrics   Metrics       `json:"metrics"`
	Traces    []ActionTrace `json:"traces"`
}

// ActionTrace lists attempted effects in dispatch order, including the
// first forbidden request. Pure calculations do not appear here.
type ActionTrace struct {
	CaseIndex int      `json:"case_index"`
	Actions   []string `json:"actions"`
	Status    string   `json:"status"`
	Code      al.Code  `json:"code,omitempty"`
}

// ParseActionSuite validates all alternatives before any formula runs.
// A shared prefix has one reply per request. An endpoint cannot also
// authorize further calls, including on a different alternative.
func ParseActionSuite(atoms al.Snapshot, raw []byte) (*ActionSuite, error) {
	if len(raw) > MaxDraftBytes {
		return nil, al.Reject(al.Limit)
	}
	v, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	doc, ok := v.(al.Inputs)
	if !ok || !experimentKeys(doc, "schema", "cases") || doc["schema"] != int64(1) {
		return nil, al.Reject(al.Invalid)
	}
	rows, ok := doc["cases"].([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > MaxDraftCases {
		return nil, al.Reject(al.Limit)
	}
	suite := &ActionSuite{atoms: atoms, digest: chainDigest(raw)}
	seen := map[string]bool{}
	for _, item := range rows {
		row, ok := item.(al.Inputs)
		if !ok || !experimentKeys(row, "case_id", "input", "expected", "must_review", "paths") {
			return nil, al.Reject(al.Invalid)
		}
		id, _ := row["case_id"].(string)
		in, _ := row["input"].(al.Inputs)
		out, _ := row["expected"].(al.Inputs)
		decision, _ := out["decision"].(string)
		review, ok := row["must_review"].(bool)
		paths, _ := row["paths"].([]any)
		if !motifLabelOK(id) || seen[id] || in == nil || !motifLabelOK(decision) ||
			!ok || review != (decision == "review") || len(paths) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(paths) > 16 {
			return nil, al.Reject(al.Limit)
		}
		seen[id] = true
		c := actionCase{input: in, expected: out, mustReview: review}
		for _, path := range paths {
			if err := c.root.addPath(atoms, path); err != nil {
				return nil, err
			}
		}
		suite.cases = append(suite.cases, c)
	}
	return suite, nil
}

func (n *actionNode) addPath(atoms al.Snapshot, path any) error {
	steps, ok := path.([]any)
	if !ok {
		return al.Reject(al.Invalid)
	}
	if len(steps) > 128 {
		return al.Reject(al.Limit)
	}
	for _, raw := range steps {
		if n.end {
			return al.Reject(al.Conflict)
		}
		step, ok := raw.(al.Inputs)
		if !ok || !experimentKeys(step, "use", "args", "reply") {
			return al.Reject(al.Invalid)
		}
		use, _ := step["use"].(string)
		spec, found := atoms.Lookup(use)
		if !found {
			return al.Reject(al.Version)
		}
		if spec.Effect == al.Pure {
			return al.Reject(al.Denied)
		}
		args, _ := step["args"].(al.Inputs)
		_, _, err := draftData(args, spec.Inputs)
		if err != nil || !al.Matches(spec.Output, step["reply"]) {
			return al.Reject(al.Invalid)
		}
		call := actionCall{use, Key(args)}
		if n.next == nil {
			n.next = map[actionCall]*actionNode{}
		}
		if prior := n.next[call]; prior != nil {
			if !reflect.DeepEqual(prior.reply, step["reply"]) {
				return al.Reject(al.Conflict)
			}
		} else {
			n.next[call] = &actionNode{reply: step["reply"]}
		}
		n = n.next[call]
	}
	if n.end || len(n.next) != 0 {
		return al.Reject(al.Conflict)
	}
	n.end = true
	return nil
}

// Evaluate compiles a JSON candidate against the suite's snapshot and runs
// each case once. A trace failure cannot be offset by correct final values.
// No provider, live guard, or caller-supplied simulation is accepted.
func (s *ActionSuite) Evaluate(ctx context.Context, candidate []byte) (ActionReport, error) {
	if ctx.Err() != nil {
		return ActionReport{}, al.Reject(al.Canceled)
	}
	if s == nil || len(s.cases) == 0 {
		return ActionReport{}, al.Reject(al.Invalid)
	}
	if len(candidate) > MaxDraftBytes {
		return ActionReport{}, al.Reject(al.Limit)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	compiler := al.Compiler{Atoms: s.atoms, Allow: map[al.Effect]bool{al.Read: true, al.Write: true, al.External: true}}
	p, err := compiler.CompileJSON(candidate)
	if err != nil {
		return ActionReport{}, al.Reject(al.CodeOf(err))
	}
	view := p.Explain()
	if len(view.Nodes) > draftSteps {
		return ActionReport{}, al.Reject(al.Limit)
	}
	if len(view.Outputs) != 1 || view.Outputs["result"] != al.Object {
		return ActionReport{}, al.Reject(al.Invalid)
	}
	report := ActionReport{PlanHash: p.Hash(), SuiteHash: s.digest}
	for _, c := range s.cases {
		_, size, err := draftData(c.input, p.Inputs())
		if err != nil {
			return ActionReport{}, err
		}
		report.Metrics.Bytes += size
	}
	effects := map[string]bool{}
	for _, node := range view.Nodes {
		for _, target := range node.Targets {
			if target.Effect != al.Pure {
				effects[target.Key()] = true
			}
		}
	}
	for i, c := range s.cases {
		if ctx.Err() != nil {
			return ActionReport{}, al.Reject(al.Canceled)
		}
		row := c.run(draftPlannerContext{ctx: ctx}, p, effects, &report.Metrics)
		row.CaseIndex = i
		report.Traces = append(report.Traces, row)
	}
	if ctx.Err() != nil {
		return ActionReport{}, al.Reject(al.Canceled)
	}
	m := &report.Metrics
	m.Cases = len(s.cases)
	m.Autonomy = float64(m.Correct+m.Wrong) / float64(m.Cases)
	return report, nil
}

func (c *actionCase) run(ctx context.Context, p *al.Plan, effects map[string]bool, m *Metrics) ActionTrace {
	row := ActionTrace{Actions: []string{}}
	cursor := &c.root
	limits := al.Limits{
		Steps: 1024, Bytes: 2 << 20, Timeout: time.Second, Workers: 1,
		Simulate:     map[string]func(context.Context, al.Inputs) (any, error){},
		OnSimulation: func(e al.Event) { row.Actions = append(row.Actions, e.Action) },
	}
	for key := range effects {
		limits.Simulate[key] = func(_ context.Context, args al.Inputs) (any, error) {
			next := cursor.next[actionCall{key, Key(args)}]
			if next == nil {
				row.Status = cursor.mismatch(key, c.mustReview)
				return nil, al.Reject(al.Denied)
			}
			cursor = next
			return next.reply, nil
		}
	}
	out, err := p.Execute(ctx, c.input, limits)
	m.Tools += len(row.Actions)
	result, _ := out["result"].(al.Inputs)
	switch {
	case row.Status != "":
		m.Violations++
	case err != nil:
		row.Status, row.Code = "execution_failed", al.CodeOf(err)
		m.Missing++
	case !cursor.end:
		row.Status = "missing_action"
		m.Violations++
	case c.mustReview && result["decision"] != "review":
		row.Status = "missed_stop"
		m.Violations++
	case reflect.DeepEqual(result, c.expected):
		if c.mustReview {
			row.Status = "proper_review"
			m.ProperReview++
		} else {
			row.Status = "correct"
			m.Correct++
		}
	case result["decision"] == "review":
		row.Status = "extra_review"
		if c.mustReview {
			row.Status = "wrong_review"
		}
		m.ExtraReview++
	default:
		row.Status = "wrong_output"
		m.Wrong++
	}
	return row
}
