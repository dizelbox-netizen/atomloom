package atomloom

import (
	"bytes"
	"encoding/json"
)

// PortableJSON returns a self-contained transport document. Canonical still
// describes just the entry; this variant includes each resolved definition
// used by any branch, without installed-library or host permission state.
func (p *Plan) PortableJSON() ([]byte, error) {
	if p == nil {
		return nil, Reject(Invalid)
	}
	defs := map[string]json.RawMessage{}
	count := len(p.doc.Steps) + 1
	var visit func(*Plan) error
	visit = func(plan *Plan) error {
		for _, step := range plan.order {
			for _, t := range plan.blocks[step.ID].targets {
				if t.plan == nil {
					continue
				}
				key := t.b.spec.Key()
				raw := t.plan.Canonical()
				if old, ok := defs[key]; ok {
					if !bytes.Equal(old, raw) {
						return Reject(Conflict)
					}
					continue
				}
				defs[key] = raw
				count += len(t.plan.doc.Steps) + 1
				if len(defs) > 24 || count > 1024 {
					return Reject(Limit)
				}
				if e := visit(t.plan); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e := visit(p); e != nil {
		return nil, e
	}
	entry := p.Canonical()
	if len(defs) == 0 {
		return entry, nil
	}
	body, e := json.Marshal(Inputs{"schema": 1, "entry": json.RawMessage(entry), "definitions": defs})
	if e != nil {
		return nil, Reject(Invalid)
	}
	if len(body) > 1<<20 {
		return nil, Reject(Limit)
	}
	return body, nil
}
