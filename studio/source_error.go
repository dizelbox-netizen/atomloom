package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

type sourceJSONField struct {
	keyStart, keyEnd int
	valueStart       int
	value            json.RawMessage
}

// sourceField locates a JSON object's direct member, never a textual lookalike
// in a string or nested object. Duplicate keys are not a unique target.
func sourceField(document []byte, name string) (sourceJSONField, bool) {
	d := json.NewDecoder(bytes.NewReader(document))
	token, e := d.Token()
	if e != nil || token != json.Delim('{') {
		return sourceJSONField{}, false
	}
	var result sourceJSONField
	found := false
	for d.More() {
		start := int(d.InputOffset())
		token, e = d.Token()
		if e != nil {
			return sourceJSONField{}, false
		}
		end := int(d.InputOffset())
		quote := bytes.IndexByte(document[start:end], '"')
		if quote < 0 {
			return sourceJSONField{}, false
		}
		start += quote
		var raw json.RawMessage
		if e = d.Decode(&raw); e != nil {
			return sourceJSONField{}, false
		}
		if token != name {
			continue
		}
		if found {
			return sourceJSONField{}, false
		}
		found = true
		result = sourceJSONField{start, end, int(d.InputOffset()) - len(raw), raw}
	}
	if t, e := d.Token(); e != nil || t != json.Delim('}') || len(bytes.TrimSpace(document[d.InputOffset():])) != 0 {
		return sourceJSONField{}, false
	}
	return result, found
}

func stepDocument(document []byte, id string) ([]byte, int, bool) {
	steps, ok := sourceField(document, "steps")
	if !ok {
		return nil, 0, false
	}
	d := json.NewDecoder(bytes.NewReader(steps.value))
	if t, e := d.Token(); e != nil || t != json.Delim('[') {
		return nil, 0, false
	}
	var selected json.RawMessage
	offset := 0
	for d.More() {
		var raw json.RawMessage
		if e := d.Decode(&raw); e != nil {
			return nil, 0, false
		}
		field, ok := sourceField(raw, "id")
		if !ok {
			continue
		}
		var value string
		if json.Unmarshal(field.value, &value) != nil || value != id {
			continue
		}
		if selected != nil {
			return nil, 0, false
		}
		selected = raw
		offset = steps.valueStart + int(d.InputOffset()) - len(raw)
	}
	return selected, offset, selected != nil
}

func editorUTF16Offset(text string, offset int) int {
	count := 0
	for _, r := range text[:offset] {
		count++
		if r > 0xffff {
			count++
		}
	}
	return count
}

func sourceLocation(document, sample string, err error, defaultEditor string) al.Inputs {
	var detail *al.Error
	if !errors.As(err, &detail) {
		detail = &al.Error{}
	}
	editor := defaultEditor
	if detail.Stage == "inputs" {
		editor = "inputs"
	}
	if editor == "" {
		return nil
	}
	location := al.Inputs{"editor": editor}
	var start, end int
	switch {
	case editor == "inputs" && detail.Stage == "inputs":
		name, ok := strings.CutPrefix(detail.Node, "inputs.")
		if !ok || !authorID.MatchString(name) {
			return location
		}
		field, ok := sourceField([]byte(sample), name)
		if !ok {
			return location
		}
		document, start, end = sample, field.keyStart, field.keyEnd
	case editor == "formula" && detail.Stage == "parse" && isTextFormula(document):
		// Text parser coordinates are 1-based UTF-8 byte positions. Convert to the
		// browser's UTF-16 selection only when they identify a real source rune.
		var line, col int
		if n, _ := fmt.Sscanf(detail.Node, "line %d, column %d", &line, &col); n != 2 || line < 1 || col < 1 {
			return location
		}
		for n := 1; n < line; n++ {
			i := strings.IndexByte(document[start:], '\n')
			if i < 0 {
				return location
			}
			start += i + 1
		}
		if col > len(document)-start {
			return location
		}
		start += col - 1
		if !utf8.RuneStart(document[start]) {
			return location
		}
		_, width := utf8.DecodeRuneInString(document[start:])
		end = start + width
	case editor == "formula" && detail.Stage == "compile":
		node, fieldPath, _ := strings.Cut(detail.Node, ".")
		if !authorID.MatchString(node) {
			return location
		}
		if node == "outputs" && detail.Message == "unknown output" && authorID.MatchString(fieldPath) {
			outputs, ok := sourceField([]byte(document), "outputs")
			if !ok {
				return location
			}
			field, ok := sourceField(outputs.value, fieldPath)
			if !ok {
				return location
			}
			start, end = outputs.valueStart+field.keyStart, outputs.valueStart+field.keyEnd
		} else {
			step, base, ok := stepDocument([]byte(document), node)
			if !ok {
				return location
			}
			stepField, port, _ := strings.Cut(fieldPath, ".")
			if stepField == "with" && authorID.MatchString(port) {
				if with, ok := sourceField(step, "with"); ok {
					if arg, ok := sourceField(with.value, port); ok {
						start, end = base+with.valueStart+arg.keyStart, base+with.valueStart+arg.keyEnd
					}
				}
			}
			if end == 0 && (stepField == "use" || stepField == "control" || stepField == "depends_on") {
				if field, ok := sourceField(step, stepField); ok {
					start, end = base+field.keyStart, base+field.keyEnd
				}
			}
			if end == 0 {
				if field, ok := sourceField(step, "id"); ok {
					start, end = base+field.valueStart, base+field.valueStart+len(field.value)
				}
			}
		}
	}
	if start >= 0 && end > start && end <= len(document) && utf8.ValidString(document) {
		location["start"] = editorUTF16Offset(document, start)
		location["end"] = editorUTF16Offset(document, end)
	}
	return location
}

// Only declared port identities and kinds may reach the editor. Never attach
// input values, unknown input keys, or arbitrary engine error messages.
func sampleInputIssue(err error, ports al.Ports, values al.Inputs) al.Inputs {
	var detail *al.Error
	if !errors.As(err, &detail) || detail.Stage != "inputs" || detail.Code != al.Invalid {
		return nil
	}
	name, prefix := strings.CutPrefix(detail.Node, "inputs.")
	kind, declared := ports[name]
	if !prefix || !declared || !authorID.MatchString(name) {
		return nil
	}
	value, present := values[name]
	if present && al.Matches(kind, value) {
		return nil
	}
	issue := "wrong_type"
	if !present {
		issue = "missing"
	}
	return al.Inputs{"field": name, "expected_kind": kind, "issue": issue}
}
