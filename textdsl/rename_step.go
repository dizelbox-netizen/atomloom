package textdsl

import al "github.com/dizelbox-netizen/atomloom"

// RenameStep edits a top-level step declaration, parser-recognized $steps
// references, and explicit after dependencies in a flat .loom document. All
// other source bytes are preserved. RenameStep checks syntax and size, but does
// not compile, execute or establish policy compatibility. Compile both documents
// with the same policy before using the edited formula.
func RenameStep(raw []byte, old, new string) ([]byte, error) {
	if !validRenameName(old) || !validRenameName(new) || old == new {
		return nil, al.Reject(al.Invalid)
	}
	spans := &renameSpans{scope: "steps", old: old}
	f, e := parse(raw, nil, spans)
	if e != nil {
		return nil, e
	}
	found, collision := false, false
	for _, s := range f.Steps {
		found = found || s.ID == old
		collision = collision || s.ID == new
	}
	if !found {
		return nil, al.Reject(al.Invalid)
	}
	if collision {
		return nil, al.Reject(al.Conflict)
	}
	out, e := spans.rewrite(raw, new)
	if e != nil {
		return nil, e
	}
	// A longer name can expand the translated JSON beyond its limit even
	// when the edited textual document remains inside the source limit.
	if _, e = Parse(out); e != nil {
		return nil, e
	}
	return out, nil
}

// StepRenameInventory reports exact source tokens for each declared step with
// at most 256 occurrences. It counts declarations, references and AFTER
// dependencies, not equal identifiers in comments or JSON literals.
func StepRenameInventory(raw []byte) (map[string][][2]int, error) {
	collector := &renameSpans{stepSites: map[string][][2]int{}}
	f, err := parse(raw, nil, collector)
	if err != nil {
		return nil, err
	}
	out := map[string][][2]int{}
	for _, step := range f.Steps {
		if spans := collector.stepSites[step.ID]; len(spans) > 0 && len(spans) <= 256 {
			out[step.ID] = spans
		}
	}
	return out, nil
}
