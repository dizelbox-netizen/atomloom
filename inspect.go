package atomloom

import (
	"context"
	"maps"
	"slices"
)

// Invoke executes one registered operation with the same checks as a plan.
func (c Compiler) Invoke(ctx context.Context, key string, input Inputs, l Limits) (any, error) {
	c.total = new(int)
	t, e := c.resolve(key)
	if e != nil {
		return nil, e
	}
	f := New("invocation", t.b.spec.Inputs)
	a := Args{}
	for n := range f.Inputs {
		a[n] = Ref("inputs." + n)
	}
	f.Outputs["value"] = f.Add("invoke", key, a)
	p, e := c.Compile(f)
	if e != nil {
		return nil, e
	}
	out, e := p.Execute(ctx, input, l)
	return out["value"], e
}

type Gap struct {
	Operation    string   `json:"operation"`
	Reason       Code     `json:"reason"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// Gaps inspects dependencies and host capability ceilings without executing a handler.
// Dynamic authorization still occurs with the actual inputs immediately before dispatch.
func (c Compiler) Gaps(f Formula, permissions map[string]bool) []Gap {
	seen := map[string]bool{}
	out := []Gap{}
	var visit func(Formula)
	visit = func(doc Formula) {
		for _, s := range doc.Steps {
			keys := []string{s.Use}
			if s.Control != nil {
				keys = append(keys, slices.Sorted(maps.Values(s.Control.Cases))...)
			}
			for _, k := range keys {
				if seen[k] {
					continue
				}
				seen[k] = true
				if nested, ok := c.Formulas[k]; ok {
					visit(nested)
					continue
				}
				a, ok := c.Atoms.Lookup(k)
				if !ok {
					out = append(out, Gap{k, Version, nil})
					continue
				}
				var missing []string
				for _, cap := range a.Capabilities {
					if !permissions[cap] {
						missing = append(missing, cap)
					}
				}
				if len(missing) > 0 || a.Effect != Pure && !c.Allow[a.Effect] {
					out = append(out, Gap{k, Denied, missing})
				}
			}
		}
	}
	visit(f)
	return out
}
