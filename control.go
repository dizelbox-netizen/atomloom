package atomloom

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Control struct {
	Op       string            `json:"op"`
	Cases    map[string]string `json:"cases,omitempty"`
	Workers  int               `json:"workers,omitempty"`
	Batch    int               `json:"batch,omitempty"`
	Rate     int               `json:"rate,omitempty"`
	Collect  bool              `json:"collect,omitempty"`
	Attempts int               `json:"attempts,omitempty"`
	DelayMS  int               `json:"delay_ms,omitempty"`
}

func (f *Formula) Block(id, key string, args Args, ctrl Control, deps ...string) Expr {
	v := f.Add(id, key, args, deps...)
	f.Steps[len(f.Steps)-1].Control = &ctrl
	return v
}

func parseControl(x any) (*Control, error) {
	m, ok := x.(Inputs)
	if !ok {
		return nil, Reject(Invalid)
	}
	var c Control
	data, _ := json.Marshal(m)
	if json.Unmarshal(data, &c) != nil {
		return nil, Reject(Invalid)
	}
	spec, ok := operatorSpecs[c.Op]
	if !ok {
		return nil, Reject(Invalid)
	}
	for _, k := range spec.Required {
		if _, present := m[k]; !present {
			return nil, Reject(Invalid)
		}
	}
	for k, v := range m {
		if v == nil || k != "op" && !slices.Contains(spec.Required, k) && !slices.Contains(spec.Optional, k) {
			return nil, Reject(Invalid)
		}
	}
	if c.Op == "map" || c.Op == "foreach" || c.Op == "parallel" {
		if c.Workers < 1 || c.Workers > 128 {
			return nil, Reject(Limit)
		}
	}
	if (c.Op == "foreach" || c.Op == "map") && (c.Batch < 1 || c.Batch > 10000 || c.Rate < 0 || c.Rate > 100000) {
		return nil, Reject(Limit)
	}
	if c.Op == "retry" && (c.Attempts < 1 || c.Attempts > 10 || c.DelayMS < 0 || c.DelayMS > 60000) {
		return nil, Reject(Limit)
	}
	if c.Op == "if" || c.Op == "fallback" {
		if len(c.Cases) != 1 || c.Cases["else"] == "" {
			return nil, Reject(Invalid)
		}
	}
	if c.Op == "parallel" || c.Op == "switch" {
		if len(c.Cases) == 0 || len(c.Cases) > 128 {
			return nil, Reject(Invalid)
		}
	}
	for k, v := range c.Cases {
		if !idRE.MatchString(k) || k == "main" {
			return nil, Reject(Invalid)
		}
		name, version, _ := strings.Cut(v, "@")
		if !validName(name) || !verRE.MatchString(version) {
			return nil, Reject(Version)
		}
	}
	return &c, nil
}

type target struct {
	b    binding
	plan *Plan
}

type block struct {
	ctrl    Control
	targets map[string]target
	info    map[string]Spec
	hashes  map[string]string
}

// Merge effects conservatively across all branches and nested formulas.
// A later read must never hide an earlier write from the retry validator.
func mergeEffect(a, b Effect) Effect {
	switch {
	case a == External || b == External:
		return External
	case a == Write || b == Write:
		return Write
	case a == Read || b == Read:
		return Read
	default:
		return Pure
	}
}

func (c Compiler) resolve(key string) (target, error) {
	n, v, _ := strings.Cut(key, "@")
	if !validName(n) || !verRE.MatchString(v) {
		return target{}, Reject(Version)
	}
	b, found := c.Atoms.items[key]
	f, sub := c.Formulas[key]
	if found && sub {
		return target{}, Reject(Conflict)
	}
	if found {
		if b.spec.Effect != Pure && !c.Allow[b.spec.Effect] {
			return target{}, Reject(Denied)
		}
		return target{b, nil}, nil
	}
	if !sub {
		return target{}, Reject(Version)
	}
	if slices.Contains(c.stack, key) || len(c.stack) >= 12 {
		return target{}, Reject(Limit)
	}
	c.stack = append(slices.Clone(c.stack), key)
	p, e := c.Compile(f)
	if e != nil {
		return target{}, e
	}
	s := Spec{Name: n, Version: v, Inputs: p.doc.Inputs, Output: Object, Effect: Pure}
	for _, node := range p.view.Nodes {
		if node.Atom.Effect != Pure {
			s.Effect = mergeEffect(s.Effect, node.Atom.Effect)
			s.Capabilities = append(s.Capabilities, node.Atom.Capabilities...)
		}
	}
	return target{binding{s, nil}, p}, nil
}

func (c Compiler) build(s Step) (binding, block, error) {
	var x block
	if s.Control != nil {
		x.ctrl = *s.Control
	}
	t, e := c.resolve(s.Use)
	if e != nil {
		return binding{}, x, fault(CodeOf(e), "compile", s.ID+".use", "cannot resolve "+s.Use)
	}
	b := t.b
	b.spec = b.spec.clone()
	x.targets = map[string]target{"main": t}
	x.hashes = map[string]string{}
	x.info = map[string]Spec{}
	for _, k := range slices.Sorted(maps.Keys(x.ctrl.Cases)) {
		path := s.ID + ".control.cases." + k
		alt, e := c.resolve(x.ctrl.Cases[k])
		if e != nil {
			return b, x, fault(CodeOf(e), "compile", path, "cannot resolve branch target")
		}
		if !maps.Equal(alt.b.spec.Inputs, t.b.spec.Inputs) || alt.b.spec.Output != t.b.spec.Output {
			return b, x, fault(Invalid, "compile", path, "branch signature differs from main target")
		}
		x.targets[k] = alt
	}
	for _, k := range slices.Sorted(maps.Keys(x.targets)) {
		a := x.targets[k]
		x.info[k] = a.b.spec
		if a.plan != nil {
			x.hashes[k] = a.plan.Hash()
		}
		if a.b.spec.Effect != Pure {
			if (x.ctrl.Op == "retry" || x.ctrl.Op == "fallback") && a.b.spec.Effect != Read {
				return b, x, fault(Denied, "compile", s.ID+".control", "retry and fallback require pure or read targets")
			}
			if k != "main" {
				b.spec.Effect = mergeEffect(b.spec.Effect, a.b.spec.Effect)
				b.spec.Capabilities = append(b.spec.Capabilities, a.b.spec.Capabilities...)
			}
		}
	}
	ins := b.spec.Inputs
	switch x.ctrl.Op {
	case "if", "assert", "switch":
		if _, ok := ins["when"]; ok {
			return b, x, fault(Invalid, "compile", s.ID+".control", "target already declares when")
		}
		ins["when"] = Bool
		if x.ctrl.Op == "switch" {
			ins["when"] = String
		}
	case "map", "foreach":
		if ins["item"] != Object || ins["items"] != "" {
			return b, x, fault(Invalid, "compile", s.ID+".control", "target must accept item as an object and must not declare items")
		}
		delete(ins, "item")
		ins["items"] = Records
		b.spec.Output = Records
	case "parallel":
		b.spec.Output = Object
	}
	return b, x, nil
}

type Clock interface {
	Now() time.Time
	Sleep(context.Context, time.Duration) error
}

type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }
func (RealClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return Reject(Canceled)
	case <-t.C:
		return nil
	}
}

type execution struct {
	hash                  string
	limits                Limits
	slots                 chan struct{}
	steps, bytes, retries atomic.Int64
	effects               sync.Mutex
}

func (r *execution) spend(n int) error {
	if r.bytes.Add(int64(n)) > int64(r.limits.Bytes) {
		return Reject(Limit)
	}
	return nil
}

func (r *execution) call(ctx context.Context, t target, path string, in Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	if r.steps.Add(1) > int64(r.limits.Steps) {
		return nil, Reject(Limit)
	}
	if t.plan != nil {
		return t.plan.run(ctx, in, r, path+".")
	}
	arg, _, e := copyValue(in)
	if e != nil {
		return nil, e
	}
	var v any
	if t.b.spec.Effect == Pure {
		v, e = invoke(ctx, t.b.atom, arg.(Inputs))
	} else {
		v, e = r.effect(ctx, t.b, path, arg.(Inputs))
	}
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	v, n, e := copyValue(v)
	if e != nil {
		return nil, e
	}
	if !Matches(t.b.spec.Output, v) {
		return nil, Reject(Invalid)
	}
	return v, r.spend(n)
}

// The caller always processes work. Extra workers borrow shared slots without waiting.
func (r *execution) pool(ctx context.Context, n, workers, rate int, fn func(context.Context, int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var next atomic.Int64
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	var mu sync.Mutex
	var last time.Time
	work := func() {
		for ctx.Err() == nil {
			j := int(next.Add(1) - 1)
			if j >= n {
				return
			}
			if rate > 0 {
				mu.Lock()
				clock := r.limits.Clock
				if !last.IsZero() {
					if d := last.Add(time.Second / time.Duration(rate)).Sub(clock.Now()); d > 0 {
						if e := clock.Sleep(ctx, d); e != nil {
							mu.Unlock()
							once.Do(func() { first = e; cancel() })
							return
						}
					}
				}
				last = clock.Now()
				mu.Unlock()
			}
			if err := fn(ctx, j); err != nil {
				once.Do(func() { first = err; cancel() })
				return
			}
		}
	}
	for j := 1; j < min(n, workers); j++ {
		select {
		case r.slots <- struct{}{}:
			wg.Add(1)
			go func() { defer wg.Done(); defer func() { <-r.slots }(); work() }()
		default:
		}
	}
	work()
	wg.Wait()
	if first != nil {
		return first
	}
	if ctx.Err() != nil {
		return Reject(Canceled)
	}
	return nil
}

func (r *execution) execute(ctx context.Context, x block, path string, in Inputs) (any, error) {
	c := x.ctrl
	key := "main"
	switch c.Op {
	case "if", "assert", "switch":
		cond := in["when"]
		delete(in, "when")
		if c.Op == "switch" {
			if _, ok := x.targets[cond.(string)]; ok {
				key = cond.(string)
			}
		} else if !cond.(bool) {
			if c.Op == "assert" {
				return nil, Reject(Invalid)
			}
			key = "else"
		}
	case "map", "foreach":
		items := in["items"].([]any)
		delete(in, "items")
		ids := map[string]bool{}
		for _, item := range items {
			id, ok := item.(Inputs)["id"].(string)
			if !ok || id == "" || len(id) > 256 || ids[id] {
				return nil, Reject(Invalid)
			}
			ids[id] = true
		}
		out := make([]any, len(items))
		for offset := 0; offset < len(items); offset += c.Batch {
			if offset > 0 && c.Rate > 0 {
				if e := r.limits.Clock.Sleep(ctx, time.Second/time.Duration(c.Rate)); e != nil {
					return nil, e
				}
			}
			e := r.pool(ctx, min(len(items)-offset, c.Batch), c.Workers, c.Rate, func(ctx context.Context, j int) error {
				j += offset
				arg := maps.Clone(in)
				arg["item"] = items[j]
				id := items[j].(Inputs)["id"]
				val, e := r.call(ctx, x.targets[key], path+"["+digest(id)+"]", arg)
				row := Inputs{"id": id}
				if e != nil {
					if !c.Collect || !slices.Contains([]Code{Invalid, Temporary, Unavailable, Failed}, CodeOf(e)) {
						return e
					}
					row["error"] = string(CodeOf(e))
				} else {
					row["value"] = val
				}
				out[j] = row
				return nil
			})
			if e != nil {
				return nil, e
			}
		}
		return out, nil
	case "parallel":
		names := slices.Sorted(maps.Keys(x.targets))
		out := Inputs{}
		var mu sync.Mutex
		e := r.pool(ctx, len(names), c.Workers, 0, func(ctx context.Context, j int) error {
			k := names[j]
			v, e := r.call(ctx, x.targets[k], path+"."+k, in)
			mu.Lock()
			out[k] = v
			mu.Unlock()
			return e
		})
		return out, e
	case "retry", "fallback":
		for j := 1; ; j++ {
			v, e := r.call(ctx, x.targets[key], path, in)
			if !Is(e, Temporary) {
				return v, e
			}
			if c.Op == "fallback" {
				return r.call(ctx, x.targets["else"], path+".else", in)
			}
			if j >= c.Attempts {
				return nil, e
			}
			if r.retries.Add(1) > int64(r.limits.Retries) {
				return nil, Reject(Limit)
			}
			d := time.Duration(c.DelayMS) * time.Millisecond << (j - 1)
			if r.limits.Jitter != nil {
				d = r.limits.Jitter(d)
			} else {
				d += time.Duration((r.limits.Clock.Now().UnixNano() & 255)) * d / 1024
			}
			if e = r.limits.Clock.Sleep(ctx, d); e != nil {
				return nil, e
			}
		}
	}
	return r.call(ctx, x.targets[key], path+"."+key, in)
}
