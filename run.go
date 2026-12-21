package atomloom

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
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
	b, e := json.Marshal(x)
	if e != nil {
		return nil, 0, Reject(Invalid)
	}
	v, e := Decode(b)
	return v, len(b), e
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

func (p *Plan) Execute(ctx context.Context, in Inputs, l Limits) (Inputs, error) {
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
	r := &execution{hash: p.Hash(), limits: l, slots: make(chan struct{}, l.Workers-1)}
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
	return p.run(ctx, in, r, "")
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
			return nil, Reject(Canceled)
		}
		y, err := r.execute(ctx, p.blocks[s.ID], prefix+s.ID, resolve(s.With, v))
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
				cp.Results = append(cp.Results, data)
			}
			if r.limits.OnStep != nil {
				r.limits.OnStep(s.ID, j+1, len(p.order))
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
	if r.spend(n) != nil {
		return nil, Reject(Limit)
	}
	return out.(Inputs), nil
}
