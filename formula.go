package atomloom

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type Expr struct {
	ref   string
	value any
	set   bool
}

func Ref(path string) Expr { return Expr{ref: path} }
func Value(v any) Expr     { return Expr{value: v, set: true} }
func (x Expr) MarshalJSON() ([]byte, error) {
	if x.set {
		return json.Marshal(Inputs{"value": x.value})
	}
	return json.Marshal(Inputs{"ref": x.ref})
}

type Args = map[string]Expr
type Step struct {
	Control *Control `json:"control,omitempty"`
	ID      string   `json:"id"`
	Use     string   `json:"use"`
	With    Args     `json:"with"`
	Depends []string `json:"depends_on,omitempty"`
}

type Formula struct {
	Schema  int    `json:"schema"`
	Name    string `json:"name"`
	Inputs  Ports  `json:"inputs"`
	Steps   []Step `json:"steps"`
	Outputs Args   `json:"outputs"`
}

func New(name string, in Ports) Formula { return Formula{1, name, in, []Step{}, Args{}} }
func (f *Formula) Add(id, key string, args Args, deps ...string) Expr {
	f.Steps = append(f.Steps, Step{nil, id, key, args, deps})
	return Ref("steps." + id)
}

func fields(m Inputs, allowed ...string) bool {
	for k := range m {
		if !slices.Contains(allowed, k) {
			return false
		}
	}
	return true
}

func parseArgs(v any, path string) (Args, error) {
	m, ok := v.(Inputs)
	if !ok || len(m) > 128 {
		return nil, fault(Invalid, "parse", path, "expected port map")
	}
	a := Args{}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		z := m[k]
		if !idRE.MatchString(k) {
			return nil, fault(Invalid, "parse", path, "invalid port name")
		}
		e, ok := z.(Inputs)
		if !ok || len(e) != 1 {
			return nil, fault(Invalid, "parse", path+"."+k, "expected ref or value")
		}
		if val, ok := e["value"]; ok {
			a[k] = Value(val)
			continue
		}
		ref, _ := e["ref"].(string)
		scope, n, ok := strings.Cut(ref, ".")
		if !ok || !idRE.MatchString(n) || (scope != "steps" && scope != "inputs") {
			return nil, fault(Invalid, "parse", path+"."+k, "invalid reference")
		}
		a[k] = Ref(ref)
	}
	return a, nil
}

func Parse(b []byte) (Formula, error) {
	var f Formula
	if len(b) > 1<<20 {
		return f, fault(Limit, "parse", "$", "document exceeds size limit")
	}
	v, err := Decode(b)
	if err != nil {
		return f, fault(CodeOf(err), "parse", "$", "invalid JSON")
	}
	m, _ := v.(Inputs)
	if m["schema"] != int64(1) {
		return f, fault(Version, "parse", "schema", "expected version 1")
	}
	if !fields(m, "schema", "name", "inputs", "steps", "outputs") {
		return f, fault(Invalid, "parse", "$", "unknown field")
	}
	name, _ := m["name"].(string)
	ins, ok := m["inputs"].(Inputs)
	if !idRE.MatchString(name) {
		return f, fault(Invalid, "parse", "name", "invalid name")
	}
	if !ok {
		return f, fault(Invalid, "parse", "inputs", "expected input schema")
	}
	p := Ports{}
	for k, v := range ins {
		s, _ := v.(string)
		p[k] = Kind(s)
	}
	if !validPorts(p) {
		return f, fault(Invalid, "parse", "inputs", "invalid input schema")
	}
	f = New(name, p)
	xs, ok := m["steps"].([]any)
	if !ok || len(xs) > 1024 {
		return f, fault(Invalid, "parse", "steps", "expected up to 1024 steps")
	}
	for i, x := range xs {
		path := fmt.Sprintf("steps[%d]", i)
		s, _ := x.(Inputs)
		id, _ := s["id"].(string)
		key, _ := s["use"].(string)
		n, ver, _ := strings.Cut(key, "@")
		if !fields(s, "id", "use", "with", "depends_on", "control") || !idRE.MatchString(id) {
			return f, fault(Invalid, "parse", path, "invalid step or unknown field")
		}
		if !validName(n) || !verRE.MatchString(ver) {
			return f, fault(Version, "parse", path+".use", "invalid operation version")
		}
		args, err := parseArgs(s["with"], path+".with")
		if err != nil {
			return f, err
		}
		var deps []string
		if d, exists := s["depends_on"]; exists {
			ds, ok := d.([]any)
			if !ok || len(ds) > 1024 {
				return f, fault(Invalid, "parse", path+".depends_on", "invalid dependencies")
			}
			for _, x := range ds {
				t, _ := x.(string)
				if !idRE.MatchString(t) {
					return f, fault(Invalid, "parse", path+".depends_on", "invalid dependency")
				}
				deps = append(deps, t)
			}
		}
		f.Add(id, key, args, deps...)
		if x, ok := s["control"]; ok {
			ctrl, e := parseControl(x)
			if e != nil {
				return f, fault(CodeOf(e), "parse", path+".control", "invalid control")
			}
			f.Steps[len(f.Steps)-1].Control = ctrl
		}
	}
	f.Outputs, err = parseArgs(m["outputs"], "outputs")
	if err == nil && len(f.Outputs) == 0 {
		err = fault(Invalid, "parse", "outputs", "at least one output required")
	}
	return f, err
}

type Node struct {
	Control      *Control          `json:"control,omitempty"`
	Targets      map[string]Spec   `json:"targets"`
	Plans        map[string]string `json:"plans,omitempty"`
	ID           string            `json:"id"`
	Atom         Spec              `json:"atom"`
	Dependencies []string          `json:"dependencies"`
}

type Preview struct {
	Cost    string `json:"cost"`
	Hash    string `json:"hash"`
	Nodes   []Node `json:"nodes"`
	Outputs Ports  `json:"outputs"`
}

type Plan struct {
	doc      Formula
	order    []Step
	bindings map[string]binding
	blocks   map[string]block
	view     Preview
}

func (p *Plan) Hash() string { return p.view.Hash }
func (p *Plan) Explain() Preview {
	var v Preview
	data, _ := json.Marshal(p.view)
	_ = json.Unmarshal(data, &v)
	return v
}

func (p *Plan) Canonical() []byte { b, _ := json.Marshal(p.doc); return b }

type Compiler struct {
	Atoms    Snapshot
	Formulas map[string]Formula
	stack    []string
	total    *int
	Allow    map[Effect]bool
}

func Compile(s Snapshot, f Formula) (*Plan, error) { return (Compiler{Atoms: s}).Compile(f) }
func Validate(s Snapshot, f Formula) error         { return (Compiler{Atoms: s}).Validate(f) }
func (c Compiler) Compile(f Formula) (*Plan, error) {
	data, err := json.Marshal(f)
	if err != nil {
		return nil, Reject(Invalid)
	}
	return c.CompileJSON(data)
}

func (c Compiler) compileParsed(f Formula) (*Plan, error) {
	if c.total == nil {
		c.total = new(int)
	}
	*c.total += len(f.Steps) + 1
	if *c.total > 8192 {
		return nil, fault(Limit, "compile", "steps", "expanded formula exceeds step limit")
	}
	p := &Plan{doc: f, blocks: map[string]block{}, bindings: map[string]binding{}, view: Preview{Cost: "unknown; bounded by execution limits", Outputs: Ports{}, Nodes: []Node{}}}
	kinds := Ports{}
	for n, k := range f.Inputs {
		kinds["inputs."+n] = k
	}
	pending := map[string]Step{}
	for _, s := range f.Steps {
		if _, ok := pending[s.ID]; ok {
			return nil, fault(Invalid, "compile", s.ID, "duplicate step")
		}
		b, x, err := c.build(s)
		if err != nil {
			return nil, err
		}
		p.blocks[s.ID] = x
		p.bindings[s.ID] = b
		pending[s.ID] = s
		kinds["steps."+s.ID] = b.spec.Output
	}
	deps := map[string][]string{}
	for _, s := range f.Steps {
		b := p.bindings[s.ID]
		d := slices.Clone(s.Depends)
		for _, k := range slices.Sorted(maps.Keys(b.spec.Inputs)) {
			e, ok := s.With[k]
			kind := b.spec.Inputs[k]
			if !ok || e.set && !Matches(kind, e.value) || !e.set && kinds[e.ref] != kind {
				return nil, fault(Invalid, "compile", s.ID+".with."+k, "expected "+string(kind)+" input")
			}
			if strings.HasPrefix(e.ref, "steps.") {
				d = append(d, e.ref[6:])
			}
		}
		if len(s.With) != len(b.spec.Inputs) {
			return nil, fault(Invalid, "compile", s.ID+".with", "unexpected port")
		}
		for _, id := range d {
			if _, ok := pending[id]; !ok {
				return nil, fault(Invalid, "compile", s.ID+".depends_on", "unknown dependency")
			}
		}
		slices.Sort(d)
		deps[s.ID] = slices.Compact(d)
	}
	for len(pending) > 0 {
		progress := false
		for _, id := range slices.Sorted(maps.Keys(pending)) {
			ready := true
			for _, d := range deps[id] {
				if _, ok := pending[d]; ok {
					ready = false
					break
				}
			}
			if ready {
				p.order = append(p.order, pending[id])
				delete(pending, id)
				p.view.Nodes = append(p.view.Nodes, Node{p.order[len(p.order)-1].Control, p.blocks[id].info, p.blocks[id].hashes, id, p.bindings[id].spec, deps[id]})
				progress = true
			}
		}
		if !progress {
			return nil, fault(Invalid, "compile", "steps", "dependency cycle involving "+strings.Join(slices.Sorted(maps.Keys(pending)), ", "))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(f.Outputs)) {
		e := f.Outputs[k]
		kind := kinds[e.ref]
		if e.set {
			kind = KindOf(e.value)
		}
		if !validKind(kind) {
			return nil, fault(Invalid, "compile", "outputs."+k, "unknown output")
		}
		p.view.Outputs[k] = kind
	}
	raw, _ := json.Marshal([]any{"loom/v1", f, p.view})
	p.view.Hash = fmt.Sprintf("%x", sha256.Sum256(raw))
	return p, nil
}
