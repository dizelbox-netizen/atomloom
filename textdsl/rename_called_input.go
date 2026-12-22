package textdsl

import (
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// CalledInputRenameSites finds the declaration, references and explicit caller
// keys of one named input. Source is parsed in every declaration, including
// dormant ones. A control shares one argument list; if only some targets
// match, or the grammar has special injected bindings, it is not editable.
// Compile both documents (including all definitions) under the same policy.
func CalledInputRenameSites(raw []byte, operation, port string) ([][2]int, int, error) {
	if !al.ValidOperationKey(operation) || !validRenameName(port) {
		return nil, 0, al.Reject(al.Invalid)
	}
	b, err := ParseBundle(raw)
	if err != nil {
		return nil, 0, err
	}
	if _, ok := b.Definitions[operation].Inputs[port]; !ok {
		return nil, 0, al.Reject(al.Invalid)
	}
	var sites [][2]int
	callers := 0
	for _, declaration := range b.Declarations {
		collector := &renameSpans{old: port, bindings: map[string]nameSpan{}}
		if declaration.Key == operation {
			collector.scope = "inputs"
		}
		f, err := parse(raw[declaration.Start:declaration.End], nil, collector)
		if err != nil {
			return nil, 0, err
		}
		add := func(span nameSpan) {
			sites = append(sites, [2]int{declaration.Start + span.start, declaration.Start + span.end})
		}
		for _, span := range collector.spans {
			add(span)
		}
		for _, step := range f.Steps {
			matches, allMatch := step.Use == operation, step.Use == operation
			if step.Control != nil {
				for _, target := range step.Control.Cases {
					matches = matches || target == operation
					allMatch = allMatch && target == operation
				}
			}
			if !matches {
				continue
			}
			if !allMatch {
				return nil, 0, al.Reject(al.Denied)
			}
			if step.Control != nil {
				switch step.Control.Op {
				case "if", "switch", "parallel", "fallback":
				default:
					return nil, 0, al.Reject(al.Denied)
				}
			}
			span, ok := collector.bindings[step.ID]
			if !ok {
				return nil, 0, al.Reject(al.Denied)
			}
			add(span)
			callers++
		}
	}
	if callers == 0 {
		return nil, 0, al.Reject(al.Denied)
	}
	if len(sites) > 256 {
		return nil, 0, al.Reject(al.Limit)
	}
	slices.SortFunc(sites, func(a, b [2]int) int { return a[0] - b[0] })
	return sites, callers, nil
}
