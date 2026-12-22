package atomloom

// FormulaName is the stable identifier declared by the entry formula.
func (p *Plan) FormulaName() string { return p.doc.Name }

// RequirePure reports whether a compiled plan, including every nested branch,
// can run as pure computation without capabilities. It never invokes handlers.
func (p *Plan) RequirePure() error {
	if p == nil || p.Hash() == "" {
		return Reject(Invalid)
	}
	check := func(spec Spec) bool { return spec.Effect == Pure && len(spec.Capabilities) == 0 }
	visited := map[*Plan]bool{}
	var walk func(*Plan) bool
	walk = func(cur *Plan) bool {
		if visited[cur] {
			return true
		}
		visited[cur] = true
		for _, node := range cur.order {
			if !check(cur.bindings[node.ID].spec) {
				return false
			}
			for _, t := range cur.blocks[node.ID].targets {
				if !check(t.b.spec) || (t.plan != nil && !walk(t.plan)) {
					return false
				}
			}
		}
		return true
	}
	if !walk(p) {
		return Reject(Denied)
	}
	return nil
}
