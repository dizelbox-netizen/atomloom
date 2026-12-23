package atomloom

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync/atomic"
	"time"
)

// Checkpoint is private, trusted host state. Never accept it from formula authors.
// Use one checkpoint per run and persist it only in an authenticated store.
type Checkpoint struct {
	Binding               string            `json:"binding"`
	Results               []json.RawMessage `json:"results"`
	Steps, Bytes, Retries int64
}

type Limits struct {
	Checkpoint *Checkpoint
	OnStep     func(string, int, int)

	Guard            *Guard
	Simulate         map[string]func(context.Context, Inputs) (any, error)
	OnSimulation     func(Event)
	Workers, Retries int
	Clock            Clock
	Jitter           func(time.Duration) time.Duration
	Steps            int
	Bytes            int
	Timeout          time.Duration
}

func (p *Plan) Run(ctx context.Context, in Inputs) (Inputs, error) {
	return p.Execute(ctx, in, Limits{})
}

func copyValue(x any) (any, int, error) {
	v, b, err := encodeValue(x)
	return v, len(b), err
}

func encodeValue(x any) (any, []byte, error) {
	b, err := json.Marshal(x)
	if err != nil {
		return nil, nil, Reject(Invalid)
	}
	v, err := Decode(b)
	return v, b, err
}

func resolve(a Args, v Inputs) Inputs {
	out := Inputs{}
	for k, e := range a {
		if e.set {
			out[k] = e.value
		} else {
			out[k] = v[e.ref]
		}
	}
	return out
}

func invoke(ctx context.Context, a Atom, in Inputs) (v any, err error) {
	defer func() {
		if recover() != nil {
			v = nil
			err = Reject(Failed)
		}
	}()
	return a.Run(ctx, in)
}

// RunStats contains aggregate counters from one successful measured pure
// execution. It reports neither result values nor inputs, labels, or timings.
type RunStats struct {
	// StepBudgetUsed includes logical calls such as nested dispatches and cache hits.
	StepBudgetUsed int64 `json:"step_budget_used"`
	// NativeCalls counts actual pure handler dispatches, including failed attempts
	// when an otherwise successful plan handles the failure.
	NativeCalls int64 `json:"native_calls"`
	// CacheHits counts completed logical calls served from the per-run cache.
	CacheHits int64 `json:"cache_hits"`
	// OutputByteBudgetUsed includes charged serialized outputs (including hits
	// and the final result). It is not a count of input bytes or memory.
	OutputByteBudgetUsed int64 `json:"output_byte_budget_used"`
}

type executionMeasurement struct {
	nativeCalls atomic.Int64
	cacheHits   atomic.Int64
	stats       RunStats
}

// Measure runs a pure plan with numeric bounds and returns only its aggregate
// counters, never the result. It rejects effectful targets and host hooks or
// resume state before dispatch. Failures return a zero RunStats.
func (p *Plan) Measure(ctx context.Context, in Inputs, l Limits) (RunStats, error) {
	_, stats, err := p.ExecuteMeasured(ctx, in, l)
	return stats, err
}

// ExecuteMeasured executes a capability-free pure plan once and returns both
// its outputs and aggregate counters. It forbids host hooks and resume state,
// and discards outputs and counters after any failure.
func (p *Plan) ExecuteMeasured(ctx context.Context, in Inputs, l Limits) (Inputs, RunStats, error) {
	if p == nil {
		return nil, RunStats{}, Reject(Invalid)
	}
	if l.Checkpoint != nil || l.Guard != nil || l.Simulate != nil || l.OnStep != nil ||
		l.OnSimulation != nil || l.Clock != nil || l.Jitter != nil {
		return nil, RunStats{}, Reject(Denied)
	}
	if err := p.RequirePure(); err != nil {
		return nil, RunStats{}, err
	}
	var measured executionMeasurement
	out, err := p.executePlan(ctx, in, l, executionOptions{measured: &measured})
	if err != nil {
		return nil, RunStats{}, err
	}
	return out, measured.stats, nil
}

// PreviewStepValue reports a completed flat step. JSON is a detached,
// compact exact JSON value only when Status is "shown"; JSON "null" is present.
type PreviewStepValue struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	JSON   string `json:"json,omitempty"`
}

const (
	maxPreviewValueSteps  = 64
	maxPreviewValueBytes  = 4 << 10
	maxPreviewValuesBytes = 32 << 10
)

type stepValuePreview struct {
	rows []PreviewStepValue
	used int
}

// ExecutePreviewValues runs a flat capability-free pure plan exactly once.
// No host hooks or checkpoint state are permitted. It returns no partial
// outputs or values on failure; intentional privacy redaction is not performed.
func (p *Plan) ExecutePreviewValues(ctx context.Context, in Inputs, l Limits) (Inputs, []PreviewStepValue, error) {
	if err := p.RequirePure(); err != nil {
		return nil, nil, err
	}
	if l.Checkpoint != nil || l.Guard != nil || l.Simulate != nil || l.OnStep != nil ||
		l.OnSimulation != nil || l.Clock != nil || l.Jitter != nil {
		return nil, nil, Reject(Denied)
	}
	if len(p.order) > maxPreviewValueSteps {
		return nil, nil, Reject(Limit)
	}
	for _, s := range p.order {
		if s.Control != nil || p.blocks[s.ID].targets["main"].plan != nil {
			return nil, nil, Reject(Denied)
		}
	}
	values := &stepValuePreview{rows: make([]PreviewStepValue, 0, len(p.order))}
	out, err := p.executePlan(ctx, in, l, executionOptions{previewValues: values})
	if err != nil {
		return nil, nil, err
	}
	return out, values.rows, nil
}

func (v *stepValuePreview) capture(id string, value any) {
	row := PreviewStepValue{ID: id, Status: "unavailable"}
	// The runtime has already normalized and charged this value against its
	// output-byte budget. Re-encoding does not rerun a handler or see its objects.
	if v.used == maxPreviewValuesBytes {
		row.Status = "budget_exhausted"
	} else if data, err := json.Marshal(value); err == nil {
		switch {
		case len(data) > maxPreviewValueBytes:
			row.Status = "too_large"
		case len(data) > maxPreviewValuesBytes-v.used:
			row.Status = "budget_exhausted"
		default:
			row.Status, row.JSON = "shown", string(data)
			v.used += len(data)
		}
	}
	v.rows = append(v.rows, row)
}

// PreviewIFBranch identifies the native arm that successfully executed in a
// top-level IF. It contains compiled names only, not inputs or runtime paths.
type PreviewIFBranch struct {
	ID        string `json:"id"`
	Arm       string `json:"arm"`
	Operation string `json:"operation"`
}

// ExecutePreviewIF runs one capability-free flat plan of native lets and IFs.
// Both arms are verified before execution. No host hooks or checkpoint state
// are accepted, and a failed execution returns no partial results or receipts.
func (p *Plan) ExecutePreviewIF(ctx context.Context, in Inputs, l Limits) (Inputs, []PreviewIFBranch, error) {
	if err := p.RequirePure(); err != nil {
		return nil, nil, err
	}
	if l.Checkpoint != nil || l.Guard != nil || l.Simulate != nil || l.OnStep != nil ||
		l.OnSimulation != nil || l.Clock != nil || l.Jitter != nil {
		return nil, nil, Reject(Denied)
	}
	if len(p.order) > maxPreviewValueSteps {
		return nil, nil, Reject(Limit)
	}
	for _, step := range p.order {
		block := p.blocks[step.ID]
		if step.Control != nil && block.ctrl.Op != "if" {
			return nil, nil, Reject(Denied)
		}
		for _, target := range block.targets {
			if target.plan != nil || target.b.atom == nil {
				return nil, nil, Reject(Denied)
			}
		}
	}
	arms := make([]PreviewIFBranch, 0, len(p.order))
	output, err := p.executePlan(ctx, in, l, executionOptions{previewIF: &arms})
	if err != nil {
		return nil, nil, err
	}
	return output, arms, nil
}

func (p *Plan) Execute(ctx context.Context, in Inputs, l Limits) (Inputs, error) {
	return p.executePlan(ctx, in, l, executionOptions{})
}

func (p *Plan) executePlan(ctx context.Context, in Inputs, l Limits, opts executionOptions) (Inputs, error) {
	if l.Steps <= 0 {
		l.Steps = 100000
	}
	if l.Bytes <= 0 {
		l.Bytes = 32 << 20
	}
	if l.Timeout <= 0 {
		l.Timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	if l.Clock == nil {
		l.Clock = RealClock{}
	}
	if l.Workers == 0 {
		l.Workers = 1
	}
	if l.Workers < 1 || l.Workers > 128 {
		return nil, Reject(Limit)
	}
	if l.Retries == 0 {
		l.Retries = 32
	}
	r := &execution{hash: p.Hash(), limits: l, slots: make(chan struct{}, l.Workers-1), executionOptions: opts}
	if cp := l.Checkpoint; cp != nil {
		var identity Identity
		if l.Guard != nil {
			identity = l.Guard.Identity
		}
		key := digest([]any{"checkpoint/v2", p.Hash(), in, identity, l.Simulate != nil})
		if cp.Bytes < 0 || cp.Steps < 0 || cp.Retries < 0 || cp.Bytes > int64(l.Bytes) || cp.Steps > int64(l.Steps) || cp.Retries > int64(l.Retries) {
			return nil, Reject(Limit)
		}
		if key == "" || len(cp.Results) > len(p.order) || cp.Binding == "" && len(cp.Results) > 0 || cp.Binding != "" && cp.Binding != key {
			return nil, Reject(Conflict)
		}
		cp.Binding = key
		r.steps.Store(cp.Steps)
		r.bytes.Store(cp.Bytes)
		r.retries.Store(cp.Retries)
		defer func() { cp.Steps = r.steps.Load(); cp.Bytes = r.bytes.Load(); cp.Retries = r.retries.Load() }()
	}
	out, err := p.run(ctx, in, r, "")
	if (opts.journal != nil || opts.previewDetail != nil || opts.parallelTrace != nil) && ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	if measured := opts.measured; err == nil && measured != nil {
		measured.stats = RunStats{
			StepBudgetUsed:       r.steps.Load(),
			NativeCalls:          measured.nativeCalls.Load(),
			CacheHits:            measured.cacheHits.Load(),
			OutputByteBudgetUsed: r.bytes.Load(),
		}
	}
	return out, err
}

func (p *Plan) prepareInputs(in Inputs) (Inputs, error) {
	if len(in) > len(p.doc.Inputs) {
		return nil, fault(Invalid, "inputs", "inputs", "unexpected input count")
	}
	if len(in) > 0 {
		n, _, e := copyValue(in)
		if e != nil {
			return nil, fault(CodeOf(e), "inputs", "inputs", "invalid JSON input")
		}
		in = n.(Inputs)
	}
	v := Inputs{}
	for _, k := range slices.Sorted(maps.Keys(p.doc.Inputs)) {
		kind := p.doc.Inputs[k]
		x, ok := in[k]
		if !ok || !Matches(kind, x) {
			return nil, fault(Invalid, "inputs", "inputs."+k, "expected "+string(kind))
		}
		v["inputs."+k] = x
	}
	return v, nil
}

func (p *Plan) run(ctx context.Context, in Inputs, r *execution, prefix string) (Inputs, error) {
	v, err := p.prepareInputs(in)
	if err != nil {
		return nil, err
	}
	for j, s := range p.order {
		cp := r.limits.Checkpoint
		if prefix == "" && cp != nil && j < len(cp.Results) {
			value, e := Decode(cp.Results[j])
			if e != nil || !Matches(p.bindings[s.ID].spec.Output, value) {
				return nil, Reject(Conflict)
			}
			v["steps."+s.ID] = value
			continue
		}
		if ctx.Err() != nil {
			if p.blocks[s.ID].ctrl.Op == "timeout" {
				return nil, fault(Canceled, "run", prefix+s.ID, "operation canceled")
			}
			return nil, Reject(Canceled)
		}
		topID := ""
		if prefix == "" && (r.previewIF != nil || r.journal != nil || r.previewDetail != nil) {
			topID = s.ID
		}
		stepCtx := ctx
		if trace := r.parallelTrace; trace != nil {
			stepCtx = trace.stepContext(ctx, s.ID)
		}
		y, err := r.execute(stepCtx, p.blocks[s.ID], prefix+s.ID, topID, resolve(s.With, v))
		if err != nil {
			return nil, fault(CodeOf(err), "run", prefix+s.ID, "operation failed")
		}
		v["steps."+s.ID] = y
		if prefix == "" {
			if cp != nil {
				data, e := json.Marshal(y)
				if e != nil {
					return nil, Reject(Invalid)
				}
				// An aggregate may exceed the decoder's depth or size limits
				// even when each individual result fits. Never publish a
				// prefix that the next advance cannot decode.
				if r.journal != nil && j+1 < len(p.order) {
					if _, e := Decode(data); e != nil {
						return nil, e
					}
				}
				cp.Results = append(cp.Results, data)
			}
			if r.previewValues != nil {
				r.previewValues.capture(s.ID, y)
			}
			if r.limits.OnStep != nil {
				r.limits.OnStep(s.ID, j+1, len(p.order))
			}
			if r.journal != nil && j+1 < len(p.order) {
				return nil, nil
			}
		}
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	out, n, err := copyValue(resolve(p.doc.Outputs, v))
	if err != nil {
		return nil, err
	}
	if r.spend(ctx, n) != nil {
		return nil, Reject(Limit)
	}
	return out.(Inputs), nil
}
