package std

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	tableHeaderColumnLimit = csvSchemaColumns
	tableHeaderNameBytes   = csvSchemaColumnBytes
	tableHeaderAliasLimit  = 16
)

func registerTableHeaderAlignment(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "table.align_headers", Version: "1.0.0",
			Inputs: al.Ports{"headers": al.Array, "columns": al.Records},
			Output: al.Object, Effect: al.Pure},
		Apply: alignTableHeaders,
	})
}

// Names are matched as literal strings. Leading/trailing whitespace is
// significant; empty, whitespace-only, and control-bearing names are invalid.
func tableHeaderName(raw any) (string, error) {
	s, ok := raw.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > tableHeaderNameBytes {
		return "", al.Reject(al.Limit)
	}
	// JSON-style transport may replace malformed bytes with RuneError before
	// dispatch. Refuse that rune instead of treating a potentially lossy
	// spelling as an exact, usable source name.
	if !utf8.ValidString(s) || strings.ContainsRune(s, utf8.RuneError) || strings.TrimSpace(s) == "" || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}

type tableHeaderTarget struct {
	name string
	kind string
	hits []any
}

func alignTableHeaders(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	headers, columns := in["headers"].([]any), in["columns"].([]any)
	if len(headers) == 0 || len(columns) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(headers) > tableHeaderColumnLimit || len(columns) > tableHeaderColumnLimit {
		return nil, al.Reject(al.Limit)
	}
	targets := make([]tableHeaderTarget, 0, len(columns))
	owners := make(map[string]int)
	targetColumns := make([]any, 0, len(columns))
	targetSchema := make(al.Inputs, len(columns))
	for i, raw := range columns {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		col := raw.(al.Inputs)
		if len(col) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, err := tableHeaderName(col["name"])
		if err != nil {
			return nil, err
		}
		kind, kindOK := col["kind"].(string)
		aliases, aliasOK := col["aliases"].([]any)
		if !kindOK || (kind != string(al.String) && kind != string(al.Int) && kind != string(al.Bool)) || !aliasOK {
			return nil, al.Reject(al.Invalid)
		}
		if len(aliases) > tableHeaderAliasLimit {
			return nil, al.Reject(al.Limit)
		}
		// The canonical name is implicitly an accepted name, and every
		// accepted spelling belongs to one target exactly once. Check all
		// rules even when a particular spelling is absent from this header.
		register := func(s string) error {
			if _, exists := owners[s]; exists {
				return al.Reject(al.Invalid)
			}
			owners[s] = i
			return nil
		}
		if err = register(name); err != nil {
			return nil, err
		}
		for _, rawAlias := range aliases {
			alias, err := tableHeaderName(rawAlias)
			if err != nil {
				return nil, err
			}
			if err = register(alias); err != nil {
				return nil, err
			}
		}
		targets = append(targets, tableHeaderTarget{name: name, kind: kind})
		targetColumns = append(targetColumns, name)
		targetSchema[name] = kind
	}
	seen := make(map[string]bool, len(headers))
	unexpected := make([]any, 0)
	for _, raw := range headers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		name, err := tableHeaderName(raw)
		if err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = true
		if i, found := owners[name]; found {
			targets[i].hits = append(targets[i].hits, name)
		} else {
			unexpected = append(unexpected, name)
		}
	}
	missing, ambiguous := make([]any, 0), make([]any, 0)
	mapping, sourceSchema := make(al.Inputs), make(al.Inputs)
	for _, target := range targets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch len(target.hits) {
		case 0:
			missing = append(missing, target.name)
		case 1:
			source := target.hits[0].(string)
			mapping[target.name] = source
			sourceSchema[source] = target.kind
		default:
			ambiguous = append(ambiguous, al.Inputs{"target": target.name, "headers": target.hits})
		}
	}
	ok := len(unexpected) == 0 && len(missing) == 0 && len(ambiguous) == 0
	report := al.Inputs{"ok": ok, "missing": missing, "unexpected": unexpected, "ambiguous": ambiguous,
		"mapping": nil, "source_schema": nil, "target_columns": targetColumns, "target_schema": targetSchema}
	if ok {
		report["mapping"], report["source_schema"] = mapping, sourceSchema
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return report, nil
}
