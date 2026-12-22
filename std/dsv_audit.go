package std

import (
	"encoding/json"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func auditDSVDelimiters(in al.Inputs) (any, error) {
	text, rawColumns := in["text"].(string), in["columns"].([]any)
	schema, rawCandidates := in["schema"].(al.Inputs), in["candidates"].([]any)
	if len(text) > csvSchemaInputBytes || len(rawColumns) > csvSchemaColumns || len(schema) > csvSchemaColumns || len(rawCandidates) > 3 {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) || len(rawColumns) == 0 || len(rawColumns) != len(schema) || len(rawCandidates) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	names, kinds := make([]string, 0, len(rawColumns)), make([]al.Kind, 0, len(rawColumns))
	seen := make(map[string]bool, len(rawColumns))
	for _, raw := range rawColumns {
		name, ok := raw.(string)
		if !ok || name == "" || seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		if len(name) > csvSchemaColumnBytes {
			return nil, al.Reject(al.Limit)
		}
		kind, _ := schema[name].(string)
		switch al.Kind(kind) {
		case al.String, al.Bool, al.Int:
		default:
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = true
		names, kinds = append(names, name), append(kinds, al.Kind(kind))
	}

	type candidate struct {
		name      string
		separator rune
	}
	candidates := make([]candidate, 0, len(rawCandidates))
	tried := make(map[string]bool, len(rawCandidates))
	for _, raw := range rawCandidates {
		name, ok := raw.(string)
		if !ok || tried[name] {
			return nil, al.Reject(al.Invalid)
		}
		separator, err := dsvDelimiter(name)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate{name, separator})
		tried[name] = true
	}

	reports := make([]any, 0, len(candidates))
	valid := 0
	for _, candidate := range candidates {
		count, reason := auditDSVCandidate(text, candidate.separator, names, kinds)
		report := al.Inputs{"delimiter": candidate.name, "rows": nil, "valid": false, "reason": reason}
		if reason == "ok" {
			report["rows"], report["valid"] = int64(count), true
			valid++
		}
		reports = append(reports, report)
	}
	status := "none"
	if valid == 1 {
		status = "unique"
	} else if valid > 1 {
		status = "ambiguous"
	}
	return al.Inputs{"status": status, "candidates": reports}, nil
}

func auditDSVCandidate(text string, delimiter rune, names []string, kinds []al.Kind) (int, string) {
	reason, size, counted := "syntax", 2, 0
	_, count, err := delimitedSchemaWalk(text, delimiter, func(keys []string) error {
		if !slices.Equal(keys, names) {
			reason = "header"
			return al.Reject(al.Invalid)
		}
		return nil
	}, func(values []string) error {
		row := make(al.Inputs, len(names))
		for i, value := range values {
			v, err := csvSchemaCell(value, kinds[i])
			if err != nil {
				reason = "cell_type"
				return err
			}
			row[names[i]] = v
		}
		wire, err := json.Marshal(row)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		size += len(wire)
		if counted > 0 {
			size++
		}
		if size > csvSchemaOutputBytes {
			return al.Reject(al.Limit)
		}
		counted++
		return nil
	})
	if err == nil {
		return count, "ok"
	}
	if al.Is(err, al.Limit) {
		return 0, "limit"
	}
	return 0, reason
}
