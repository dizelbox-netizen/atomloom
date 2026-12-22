package textdsl

import al "github.com/dizelbox-netizen/atomloom"

type nameSpan struct{ start, end int }

type renameSpans struct {
	scope     string
	old       string
	spans     []nameSpan
	inputUses map[string]int
	stepSites map[string][][2]int
	bindingID string
	bindings map[string]nameSpan
}

func (r *renameSpans) collect(scope, name string, start, end int) {
	if r != nil && r.inputUses != nil && scope == "inputs" {
		r.inputUses[name]++
	}
	if r != nil && scope == "steps" && r.stepSites != nil && len(r.stepSites[name]) <= 256 {
		r.stepSites[name] = append(r.stepSites[name], [2]int{start, end})
	}
	if r != nil && r.scope == scope && r.old == name {
		r.spans = append(r.spans, nameSpan{start, end})
	}
}

func validRenameName(s string) bool {
	if len(s) == 0 || len(s) > 64 || !letter(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !identByte(s[i]) {
			return false
		}
	}
	return true
}

// RenameInput edits the declaration and parser-recognized input references in one
// flat .loom document. The shared parser identifies identifier byte spans;
// comments, literals, and other names are not touched. Compile both documents
// with the same policy when using this to edit an executable formula.
func RenameInput(raw []byte, old, new string) ([]byte, error) {
	if !validRenameName(old) || !validRenameName(new) || old == new {
		return nil, al.Reject(al.Invalid)
	}
	spans := &renameSpans{scope: "inputs", old: old}
	f, e := parse(raw, nil, spans)
	if e != nil {
		return nil, e
	}
	if _, ok := f.Inputs[old]; !ok {
		return nil, al.Reject(al.Invalid)
	}
	if _, ok := f.Inputs[new]; ok {
		return nil, al.Reject(al.Conflict)
	}
	return spans.rewrite(raw, new)
}

func (spans *renameSpans) rewrite(raw []byte, new string) ([]byte, error) {
	old := spans.old
	size := len(raw) + len(spans.spans)*(len(new)-len(old))
	if size > MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	out := make([]byte, 0, size)
	pos := 0
	for _, s := range spans.spans {
		if s.start < pos || s.end != s.start+len(old) || s.end > len(raw) || string(raw[s.start:s.end]) != old {
			return nil, al.Reject(al.Failed)
		}
		out = append(out, raw[pos:s.start]...)
		out = append(out, new...)
		pos = s.end
	}
	return append(out, raw[pos:]...), nil
}

// UnusedInputDeclarations returns parser-proven input declarations with no
// actual references in the flat source. A declaration itself counts once;
// the existing parser collector counts every real input expression separately.
func UnusedInputDeclarations(raw []byte) ([]Declaration, error) {
	var declarations []Declaration
	uses := &renameSpans{inputUses: map[string]int{}}
	if _, err := parse(raw, &declarations, uses); err != nil {
		return nil, err
	}
	var unused []Declaration
	for _, declaration := range declarations {
		if declaration.Keyword == "input" && uses.inputUses[declaration.Name] == 1 {
			unused = append(unused, declaration)
		}
	}
	return unused, nil
}


// InputRenameSites returns exact identifier spans from the parser used by
// RenameInput. The declaration appears once; references may also appear in
// ordinary/control arguments and outputs, never in comments or JSON values.
func InputRenameSites(raw []byte, name string) ([][2]int, error) {
	if !validRenameName(name) {
		return nil, al.Reject(al.Invalid)
	}
	spans := &renameSpans{scope: "inputs", old: name}
	doc, err := parse(raw, nil, spans)
	if err != nil {
		return nil, err
	}
	if _, ok := doc.Inputs[name]; !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([][2]int, 0, len(spans.spans))
	for _, span := range spans.spans {
		out = append(out, [2]int{span.start, span.end})
	}
	return out, nil
}

func (r *renameSpans) bindingStep(id string) {
	if r != nil && r.bindings != nil {
		r.bindingID = id
	}
}

func (r *renameSpans) collectBinding(name string, start, end int) {
	if r != nil && r.bindings != nil && name == r.old {
		r.bindings[r.bindingID] = nameSpan{start, end}
	}
}
