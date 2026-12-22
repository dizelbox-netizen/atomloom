package std

import (
	"context"
	"encoding/csv"

	al "github.com/dizelbox-netizen/atomloom"
)

const dsvTypedAuditMaxIssues = 128

func registerDSVTypedCellAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "dsv.audit_typed_cells", Version: "1.0.0",
			Inputs: al.Ports{"text": al.String, "delimiter": al.String, "schema": al.Object, "example_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditDSVTypedCells,
	})
}

func auditDSVTypedCells(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	delimiter, err := dsvDelimiter(in["delimiter"].(string))
	if err != nil {
		return nil, err
	}
	limit := in["example_limit"].(int64)
	if limit < 0 || limit > dsvTypedAuditMaxIssues {
		return bad()
	}
	schema := in["schema"].(al.Inputs)
	if len(schema) > csvSchemaColumns {
		return nil, al.Reject(al.Limit)
	}
	var kinds []al.Kind
	issues := make([]any, 0, int(limit))
	var invalidRows, invalidCells int64
	_, rows, e := walkPositionedDSV(ctx, in["text"].(string), delimiter, func(keys []string) error {
		var err error
		kinds, err = csvSchemaKinds(keys, schema)
		return err
	}, func(reader *csv.Reader, ordinal int, values []string) error {
		badRow := false
		for i, value := range values {
			if _, e := csvSchemaCell(value, kinds[i]); e == nil {
				continue
			}
			badRow = true
			invalidCells++
			if len(issues) < int(limit) {
				line, column := reader.FieldPos(i)
				issues = append(issues, al.Inputs{"record": int64(ordinal), "field": int64(i + 1), "line": int64(line),
					"byte_column": int64(column), "expected": string(kinds[i])})
			}
		}
		if badRow {
			invalidRows++
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"row_count": int64(rows), "invalid_rows": invalidRows, "invalid_cells": invalidCells,
		"truncated": invalidCells > int64(len(issues)), "issues": issues}, nil
}
