package textdsl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// RenderDocumentJSON translates a formula or bundle into deterministic editable
// DSL. It fails rather than dropping an unsupported field or rewriting identity.
func RenderDocumentJSON(raw []byte) ([]byte, error) {
	bundle, recognized, e := ParseBundleDocumentJSON(raw)
	if e != nil {
		return nil, e
	}
	if !recognized {
		f, e := al.Parse(raw)
		if e != nil {
			return nil, e
		}
		return renderFormula(f)
	}
	var out strings.Builder
	out.WriteString("loom bundle 1;\n")
	write := func(label string, f al.Formula) error {
		raw, e := renderFormula(f)
		if e != nil {
			return e
		}
		if out.Len()+len(raw)+len(label)+6 > MaxBytes {
			return al.Reject(al.Limit)
		}
		fmt.Fprintf(&out, "%s {\n%s}\n", label, raw)
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(bundle.Definitions)) {
		if e := write("def "+key, bundle.Definitions[key]); e != nil {
			return nil, fmt.Errorf("definition %s: %w", key, e)
		}
	}
	if e := write("entry", bundle.Entry); e != nil {
		return nil, e
	}
	text := []byte(out.String())
	if _, e := ParseBundle(text); e != nil {
		return nil, e
	}
	return text, nil
}

func renderFormula(f al.Formula) ([]byte, error) {
	var out strings.Builder
	fmt.Fprintf(&out, "loom 1;\nformula %s;\n", f.Name)
	for _, key := range slices.Sorted(maps.Keys(f.Inputs)) {
		fmt.Fprintf(&out, "input %s: %s;\n", key, f.Inputs[key])
	}
	for _, s := range f.Steps {
		prefix, exclude, e := renderCall(s)
		if e != nil {
			return nil, e
		}
		out.WriteString(prefix)
		out.WriteByte('(')
		first := true
		for _, port := range slices.Sorted(maps.Keys(s.With)) {
			if port == exclude {
				continue
			}
			value, e := renderExpression(s.With[port])
			if e != nil {
				return nil, e
			}
			if !first {
				out.WriteString(", ")
			}
			first = false
			fmt.Fprintf(&out, "%s = %s", port, value)
		}
		out.WriteByte(')')
		if len(s.Depends) != 0 {
			fmt.Fprintf(&out, " after %s", strings.Join(s.Depends, ", "))
		}
		out.WriteString(";\n")
	}
	for _, key := range slices.Sorted(maps.Keys(f.Outputs)) {
		value, e := renderExpression(f.Outputs[key])
		if e != nil {
			return nil, e
		}
		fmt.Fprintf(&out, "output %s = %s;\n", key, value)
	}
	text := []byte(out.String())
	roundtrip, e := Parse(text)
	if e != nil {
		return nil, e
	}
	a, e := json.Marshal(f)
	b, other := json.Marshal(roundtrip)
	if e != nil || other != nil || !bytes.Equal(a, b) {
		return nil, al.Reject(al.Conflict)
	}
	return text, nil
}

func renderExpression(expr al.Expr) (string, error) {
	raw, e := json.Marshal(expr)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	var form struct {
		Ref   string
		Value json.RawMessage
	}
	if json.Unmarshal(raw, &form) != nil {
		return "", al.Reject(al.Invalid)
	}
	if form.Ref != "" {
		return "$" + form.Ref, nil
	}
	if len(form.Value) == 0 {
		return "", al.Reject(al.Invalid)
	}
	return string(form.Value), nil
}

func renderCall(s al.Step) (prefix, exclude string, err error) {
	if s.Control == nil {
		return fmt.Sprintf("let %s = %s", s.ID, s.Use), "", nil
	}
	c := s.Control
	start := c.Op + " " + s.ID
	cases := func() string {
		var b strings.Builder
		for _, key := range slices.Sorted(maps.Keys(c.Cases)) {
			fmt.Fprintf(&b, " case %s = %s", key, c.Cases[key])
		}
		return b.String()
	}
	switch c.Op {
	case "if", "assert", "switch":
		when, e := renderExpression(s.With["when"])
		if e != nil {
			return "", "", e
		}
		start += " when " + when
		if c.Op == "switch" {
			return start + " default " + s.Use + cases(), "when", nil
		}
		start += " then " + s.Use
		if c.Op == "if" {
			start += " else " + c.Cases["else"]
		}
		return start, "when", nil
	case "map":
		start += fmt.Sprintf(" workers %d batch %d", c.Workers, c.Batch)
		if c.Rate != 0 {
			start += fmt.Sprintf(" rate %d", c.Rate)
		}
		if c.Collect {
			start += " collect"
		}
	case "parallel":
		return start + fmt.Sprintf(" workers %d first %s", c.Workers, s.Use) + cases(), "", nil
	case "timeout":
		start += fmt.Sprintf(" within_ms %d", c.TimeoutMS)
	case "retry":
		start += fmt.Sprintf(" attempts %d", c.Attempts)
		if c.DelayMS != 0 {
			start += fmt.Sprintf(" delay_ms %d", c.DelayMS)
		}
	case "fallback":
		return start + " first " + s.Use + " else " + c.Cases["else"], "", nil
	case "iterate":
		start += fmt.Sprintf(" limit %d", c.Iterations)
	case "cache", "attempt", "filter", "fold", "scan", "find", "transform":
	default:
		return "", "", al.Reject(al.Invalid)
	}
	return start + " then " + s.Use, "", nil
}
