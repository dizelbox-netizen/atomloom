package atomloom

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// MaxStepTimeoutMS is the maximum author-supplied cooperative step timeout.
const MaxStepTimeoutMS = 30_000

// MaxIterations bounds a single explicit iterate block.
const MaxIterations = 64

// MaxFilterItems bounds one pure FILTER collection before predicate dispatch.
const MaxFilterItems = 4096

// MaxFoldItems bounds one pure FOLD collection before reducer dispatch.
const MaxFoldItems = 4096

// MaxScanOutputBytes bounds the cumulative JSON snapshot array retained by SCAN.
const MaxScanOutputBytes = 512 << 10

type Control struct {
	Op         string            `json:"op"`
	Cases      map[string]string `json:"cases,omitempty"`
	Workers    int               `json:"workers,omitempty"`
	Batch      int               `json:"batch,omitempty"`
	Rate       int               `json:"rate,omitempty"`
	Collect    bool              `json:"collect,omitempty"`
	Attempts   int               `json:"attempts,omitempty"`
	DelayMS    int               `json:"delay_ms,omitempty"`
	TimeoutMS  int               `json:"timeout_ms,omitempty"`
	Iterations int               `json:"iterations,omitempty"`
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
	if c.Op == "iterate" && (c.Iterations < 1 || c.Iterations > MaxIterations) {
		return nil, Reject(Limit)
	}
	if c.Op == "timeout" && (c.TimeoutMS < 1 || c.TimeoutMS > MaxStepTimeoutMS) {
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
	if !ValidOperationKey(key) {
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
	if x.ctrl.Op == "cache" && !cacheTarget(t) {
		return b, x, fault(Denied, "compile", s.ID+".control", "cache requires an exact registered pure atom")
	}
	if x.ctrl.Op == "timeout" && (b.spec.Effect != Pure || len(b.spec.Capabilities) != 0) {
		return b, x, fault(Denied, "compile", s.ID+".control", "timeout requires a pure target")
	}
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
	case "fold", "scan":
		if b.spec.Effect != Pure || len(b.spec.Capabilities) != 0 {
			return b, x, fault(Denied, "compile", s.ID+".control", x.ctrl.Op+" requires a pure reducer")
		}
		state := ins["state"]
		validResult := b.spec.Output == state
		if t.plan != nil {
			outputs := t.plan.view.Outputs
			validResult = len(outputs) == 1
			for _, kind := range outputs {
				validResult = validResult && kind == state
			}
		}
		if ins["item"] != Object || ins["items"] != "" || state == "" || !validResult {
			return b, x, fault(Invalid, "compile", s.ID+".control", x.ctrl.Op+" requires item: object and one result of the state kind")
		}
		delete(ins, "item")
		ins["items"], b.spec.Output = Records, state
		if x.ctrl.Op == "scan" {
			b.spec.Output = Array
		}
	case "transform":
		if b.spec.Effect != Pure || len(b.spec.Capabilities) != 0 {
			return b, x, fault(Denied, "compile", s.ID+".control", "transform requires a pure target")
		}
		validResult := b.spec.Output == Object
		if t.plan != nil {
			validResult = len(t.plan.view.Outputs) == 1
			for _, kind := range t.plan.view.Outputs {
				validResult = validResult && kind == Object
			}
		}
		if ins["item"] != Object || ins["items"] != "" || !validResult {
			return b, x, fault(Invalid, "compile", s.ID+".control", "transform requires item: object and one object result")
		}
		delete(ins, "item")
		ins["items"], b.spec.Output = Records, Records
	case "filter", "find":
		if b.spec.Effect != Pure || len(b.spec.Capabilities) != 0 {
			return b, x, fault(Denied, "compile", s.ID+".control", x.ctrl.Op+" requires a pure predicate")
		}
		validResult := b.spec.Output == Bool
		if t.plan != nil {
			outputs := t.plan.view.Outputs
			validResult = len(outputs) == 1
			for _, kind := range outputs {
				validResult = validResult && kind == Bool
			}
		}
		if ins["item"] != Object || ins["items"] != "" || !validResult {
			return b, x, fault(Invalid, "compile", s.ID+".control", x.ctrl.Op+" requires item: object and one bool result")
		}
		delete(ins, "item")
		ins["items"], b.spec.Output = Records, Records
		if x.ctrl.Op == "find" {
			b.spec.Output = Object
		}
	case "map", "foreach":
		if ins["item"] != Object || ins["items"] != "" {
			return b, x, fault(Invalid, "compile", s.ID+".control", "target must accept item as an object and must not declare items")
		}
		delete(ins, "item")
		ins["items"] = Records
		b.spec.Output = Records
	case "attempt":
		if b.spec.Effect != Pure && b.spec.Effect != Read {
			return b, x, fault(Denied, "compile", s.ID+".control", "attempt requires a pure or read target")
		}
		b.spec.Output = Object
	case "iterate":
		if b.spec.Effect != Pure && b.spec.Effect != Read {
			return b, x, fault(Denied, "compile", s.ID+".control", "iterate requires a pure or read target")
		}
		if ins["state"] != Object || b.spec.Output != Object {
			return b, x, fault(Invalid, "compile", s.ID+".control", "iterate requires state: object and an object result")
		}
		if t.plan != nil {
			out := t.plan.view.Outputs
			if len(out) != 2 || out["state"] != Object || out["done"] != Bool {
				return b, x, fault(Invalid, "compile", s.ID+".control", "iteration must output only state: object and done: bool")
			}
		}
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
	effects               sync.RWMutex
	cache                 executionCache
	executionOptions
}

type executionOptions struct {
	measured          *executionMeasurement
	previewValues     *stepValuePreview
	previewDetail     *PreviewStepDetail
	previewDetailPath string
	previewIF         *[]PreviewIFBranch
	parallelTrace     *previewParallelTrace
	journal           *BranchJournal
}

func (r *execution) spend(ctx context.Context, n int) error {
	if r.bytes.Add(int64(n)) > int64(r.limits.Bytes) {
		return Reject(Limit)
	}
	if u := r.branchUsage(ctx); u != nil {
		u.bytes.Add(int64(n))
	}
	return nil
}

func (r *execution) beginCall(ctx context.Context) error {
	if ctx.Err() != nil {
		return Reject(Canceled)
	}
	if r.steps.Add(1) > int64(r.limits.Steps) {
		return Reject(Limit)
	}
	if u := r.branchUsage(ctx); u != nil {
		u.steps.Add(1)
	}
	return nil
}

func (r *execution) invokePure(ctx context.Context, atom Atom, in Inputs) (any, error) {
	if r.measured != nil {
		r.measured.nativeCalls.Add(1)
	}
	return invoke(ctx, atom, in)
}

func (r *execution) call(ctx context.Context, t target, path string, in Inputs) (any, error) {
	return r.callObserved(ctx, t, path, in, nil)
}

// observation is passed only for the compiler-validated root native let.
// It is never inherited by nested calls, regardless of their IDs or paths.
func (r *execution) callObserved(ctx context.Context, t target, path string, in Inputs, observation *PreviewStepDetail) (any, error) {
	if err := r.beginCall(ctx); err != nil {
		return nil, err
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
		if observation != nil {
			observation.Args = boundedStepDetailValue(arg)
		}
		v, e = r.invokePure(ctx, t.b.atom, arg.(Inputs))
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
	if e := r.spend(ctx, n); e != nil {
		return v, e
	}
	if observation != nil {
		observation.Result = boundedStepDetailValue(v)
	}
	return v, nil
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

func (r *execution) execute(ctx context.Context, x block, path, topID string, in Inputs) (any, error) {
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
	case "attempt":
		value, e := r.call(ctx, x.targets[key], path, in)
		if e == nil {
			return Inputs{"ok": true, "value": value, "code": ""}, nil
		}
		code := CodeOf(e)
		if slices.Contains([]Code{Invalid, Temporary, Unavailable, Failed}, code) {
			return Inputs{"ok": false, "value": nil, "code": string(code)}, nil
		}
		return nil, e
	case "iterate":
		for i := 1; i <= c.Iterations; i++ {
			value, e := r.call(ctx, x.targets[key], path+"["+strconv.Itoa(i)+"]", in)
			if e != nil {
				return nil, e
			}
			result, ok := value.(Inputs)
			state, hasState := result["state"].(Inputs)
			done, hasDone := result["done"].(bool)
			if !ok || !hasState || !hasDone || len(result) != 2 {
				return nil, Reject(Invalid)
			}
			if done || i == c.Iterations {
				return Inputs{"state": state, "done": done, "iterations": int64(i)}, nil
			}
			in["state"] = state
		}
		return nil, Reject(Limit)
	case "fold", "scan":
		items := in["items"].([]any)
		if len(items) > MaxFoldItems {
			return nil, Reject(Limit)
		}
		delete(in, "items")
		t := x.targets[key]
		state := in["state"]
		var states []any
		stateBytes := 2 // JSON array brackets
		if c.Op == "scan" {
			states = make([]any, 0, len(items))
		}
		for i, item := range items {
			in["item"], in["state"] = item, state
			v, err := r.call(ctx, t, path+"["+strconv.Itoa(i)+"]", in)
			if err != nil {
				return nil, err
			}
			if t.plan != nil {
				for _, output := range v.(Inputs) {
					v = output
				}
			}
			state = v
			if c.Op == "scan" {
				snapshot, n, err := copyValue(state)
				if err != nil {
					return nil, err
				}
				if i != 0 {
					n++
				}
				if n > MaxScanOutputBytes-stateBytes {
					return nil, Reject(Limit)
				}
				stateBytes += n
				states = append(states, snapshot)
			}
		}
		if ctx.Err() != nil {
			return nil, Reject(Canceled)
		}
		if c.Op == "scan" {
			return states, nil
		}
		result, _, err := copyValue(state)
		return result, err
	case "transform":
		return r.runTransform(ctx, x.targets[key], path, in)
	case "filter", "find":
		items := in["items"].([]any)
		if len(items) > MaxFilterItems {
			return nil, Reject(Limit)
		}
		delete(in, "items")
		out := make([]any, 0)
		t := x.targets[key]
		for i, item := range items {
			in["item"] = item
			v, err := r.call(ctx, t, path+"["+strconv.Itoa(i)+"]", in)
			if err != nil {
				return nil, err
			}
			if t.plan != nil {
				for _, result := range v.(Inputs) {
					v = result
				}
			}
			keep, ok := v.(bool)
			if !ok {
				return nil, Reject(Invalid)
			}
			if keep {
				if c.Op == "find" {
					original, _, err := copyValue(item)
					if err != nil {
						return nil, err
					}
					if ctx.Err() != nil {
						return nil, Reject(Canceled)
					}
					return Inputs{"found": true, "index": int64(i), "item": original}, nil
				}
				out = append(out, item)
			}
		}
		if ctx.Err() != nil {
			return nil, Reject(Canceled)
		}
		if c.Op == "find" {
			return Inputs{"found": false, "index": nil, "item": nil}, nil
		}
		return out, nil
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
		if topID != "" && r.journal != nil {
			return r.resumeParallel(ctx, x, path, in)
		}
		names := slices.Sorted(maps.Keys(x.targets))
		out := Inputs{}
		var mu sync.Mutex
		group := 0
		if trace := r.parallelTrace; trace != nil {
			group = trace.groupEvent(ctx, names)
		}
		e := r.pool(ctx, len(names), c.Workers, 0, func(ctx context.Context, j int) error {
			k := names[j]
			if trace := r.parallelTrace; trace != nil {
				ctx = trace.branchStart(ctx, group, k)
			}
			v, e := r.call(ctx, x.targets[k], path+"."+k, in)
			if trace := r.parallelTrace; trace != nil {
				trace.branchEnd(group, k, e)
			}
			mu.Lock()
			out[k] = v
			mu.Unlock()
			return e
		})
		return out, e
	case "cache":
		return r.callCached(ctx, x.targets[key], in)
	case "timeout":
		// The host must review and trust this pure handler; a context cannot
		// forcibly interrupt native Go code or provide process isolation.
		child, cancel := context.WithTimeout(ctx, time.Duration(c.TimeoutMS)*time.Millisecond)
		defer cancel()
		value, err := r.call(child, x.targets[key], path+"."+key, in)
		if child.Err() != nil {
			return nil, Reject(Canceled)
		}
		return value, err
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
			if u := r.branchUsage(ctx); u != nil {
				u.retries.Add(1)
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
	var observation *PreviewStepDetail
	if detail := r.previewDetail; detail != nil && ((r.previewDetailPath == "" && topID != "" && topID == detail.ID) || r.previewDetailPath == path+"."+key) {
		observation = detail
	}
	result, err := r.callObserved(ctx, x.targets[key], path+"."+key, in, observation)
	if err == nil && c.Op == "if" && topID != "" && r.previewIF != nil {
		arm := "then"
		if key == "else" {
			arm = "else"
		}
		*r.previewIF = append(*r.previewIF, PreviewIFBranch{ID: topID, Arm: arm, Operation: x.targets[key].b.spec.Key()})
	}
	return result, err
}
