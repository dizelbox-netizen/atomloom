package std

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	csvSchemaInputBytes  = 512 << 10
	csvSchemaOutputBytes = 1 << 20
	csvSchemaRows        = 16384
	csvSchemaColumns     = 128
	csvSchemaColumnBytes = 128
	csvSchemaCellBytes   = 64 << 10
)

func registerCSVSchema(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"csv.inspect", al.Ports{"text": al.String}, al.Object, csvSchemaInspect},
		{"csv.require_header", al.Ports{"text": al.String, "columns": al.Array}, al.String, csvSchemaRequire},
		{"csv.decode_typed", al.Ports{"text": al.String, "schema": al.Object}, al.Records, csvSchemaDecode},
		{"csv.export_typed", al.Ports{"rows": al.Records, "columns": al.Array, "schema": al.Object}, al.String, csvSchemaExport},
		{"dsv.audit_delimiters", al.Ports{"text": al.String, "columns": al.Array, "schema": al.Object, "candidates": al.Array}, al.Object, auditDSVDelimiters},
		{"dsv.decode_typed", al.Ports{"text": al.String, "schema": al.Object, "delimiter": al.String}, al.Records, dsvSchemaDecode},
		{"dsv.export_typed", al.Ports{"rows": al.Records, "columns": al.Array, "schema": al.Object, "delimiter": al.String}, al.String, dsvSchemaExport},
	} {
		if e := add(r, op.name, op.in, op.out, op.fn); e != nil {
			return e
		}
	}
	return registerDSVTypedCellAudit(r)
}

func csvSchemaWalk(text string, header func([]string) error, row func([]string) error) ([]string, int, error) {
	return delimitedSchemaWalk(text, ',', header, row)
}

func delimitedSchemaWalk(text string, delimiter rune, header func([]string) error, row func([]string) error) ([]string, int, error) {
	return walkPositionedDSV(context.Background(), text, delimiter, header, func(_ *csv.Reader, _ int, values []string) error {
		if row == nil {
			return nil
		}
		return row(values)
	})
}

func walkPositionedDSV(ctx context.Context, text string, delimiter rune, header func([]string) error, row func(*csv.Reader, int, []string) error) ([]string, int, error) {
	if ctx.Err() != nil {
		return nil, 0, al.Reject(al.Canceled)
	}
	if len(text) > csvSchemaInputBytes {
		return nil, 0, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return nil, 0, al.Reject(al.Invalid)
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delimiter
	keys, e := r.Read()
	if ctx.Err() != nil {
		return nil, 0, al.Reject(al.Canceled)
	}
	if e != nil || len(keys) == 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	if len(keys) > csvSchemaColumns {
		return nil, 0, al.Reject(al.Limit)
	}
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		if k == "" || seen[k] {
			return nil, 0, al.Reject(al.Invalid)
		}
		if len(k) > csvSchemaColumnBytes {
			return nil, 0, al.Reject(al.Limit)
		}
		seen[k] = true
	}
	if header != nil {
		if e = header(keys); e != nil {
			return nil, 0, e
		}
	}
	r.ReuseRecord = true
	n := 0
	for {
		if ctx.Err() != nil {
			return nil, 0, al.Reject(al.Canceled)
		}
		record, e := r.Read()
		if ctx.Err() != nil {
			return nil, 0, al.Reject(al.Canceled)
		}
		if e == io.EOF {
			return keys, n, nil
		}
		if e != nil {
			return nil, 0, al.Reject(al.Invalid)
		}
		n++
		if n > csvSchemaRows {
			return nil, 0, al.Reject(al.Limit)
		}
		for _, cell := range record {
			if len(cell) > csvSchemaCellBytes {
				return nil, 0, al.Reject(al.Limit)
			}
		}
		if row != nil {
			if e = row(r, n, record); e != nil {
				return nil, 0, e
			}
		}
	}
}

func csvSchemaInspect(in al.Inputs) (any, error) {
	keys, n, e := csvSchemaWalk(in["text"].(string), nil, nil)
	if e != nil {
		return nil, e
	}
	columns := make([]any, len(keys))
	for i, key := range keys {
		columns[i] = key
	}
	return al.Inputs{"columns": columns, "rows": int64(n)}, nil
}

func csvSchemaRequire(in al.Inputs) (any, error) {
	text := in["text"].(string)
	columns := in["columns"].([]any)
	if len(columns) > csvSchemaColumns {
		return nil, al.Reject(al.Limit)
	}
	_, _, e := csvSchemaWalk(text, func(keys []string) error {
		if len(keys) != len(columns) {
			return al.Reject(al.Invalid)
		}
		for i, v := range columns {
			if k, ok := v.(string); !ok || k != keys[i] {
				return al.Reject(al.Invalid)
			}
		}
		return nil
	}, nil)
	if e != nil {
		return nil, e
	}
	return text, nil
}

func csvSchemaCell(text string, kind al.Kind) (any, error) {
	switch kind {
	case al.String:
		return text, nil
	case al.Bool:
		switch text {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	case al.Int:
		n, e := strconv.ParseInt(text, 10, 64)
		if e == nil && strconv.FormatInt(n, 10) == text {
			return n, nil
		}
	}
	return nil, al.Reject(al.Invalid)
}

func csvSchemaDecode(in al.Inputs) (any, error) {
	return delimitedSchemaDecode(in, ',')
}

func delimitedSchemaDecode(in al.Inputs, delimiter rune) (any, error) {
	text := in["text"].(string)
	schema := in["schema"].(al.Inputs)
	if len(schema) > csvSchemaColumns {
		return nil, al.Reject(al.Limit)
	}
	var columns []string
	var kinds []al.Kind
	out := make([]any, 0)
	size := 2
	_, _, e := delimitedSchemaWalk(text, delimiter, func(keys []string) error {
		columns = keys
		var err error
		kinds, err = csvSchemaKinds(keys, schema)
		return err
	}, func(values []string) error {
		row := make(al.Inputs, len(values))
		for i, val := range values {
			v, e := csvSchemaCell(val, kinds[i])
			if e != nil {
				return e
			}
			row[columns[i]] = v
		}
		data, e := json.Marshal(row)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		size += len(data)
		if len(out) > 0 {
			size++
		}
		if size > csvSchemaOutputBytes {
			return al.Reject(al.Limit)
		}
		out = append(out, row)
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

func csvSchemaKinds(keys []string, schema al.Inputs) ([]al.Kind, error) {
	if len(keys) != len(schema) {
		return nil, al.Reject(al.Invalid)
	}
	kinds := make([]al.Kind, len(keys))
	for i, key := range keys {
		raw, ok := schema[key].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		kind := al.Kind(raw)
		switch kind {
		case al.String, al.Int, al.Bool:
			kinds[i] = kind
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return kinds, nil
}
