package std

import (
	"context"
	"math/big"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	recordContractRowCap     = 1024
	recordContractRuleCap    = 32
	recordContractFieldCap   = 16
	recordContractFieldBytes = 128
	recordContractWitnessCap = 64
)

type recordContractRule struct {
	op     string
	fields []string
}

func registerRecordContractAudit(r *al.Registry) error {
	for _, entry := range []struct {
		name    string
		numeric bool
	}{
		{"quality.audit_presence_rules", false}, {"quality.audit_int_relations", true},
	} {
		err := r.Register(al.Func{
			Descriptor: al.Spec{Name: entry.name, Version: "1.0.0",
				Inputs: al.Ports{"rows": al.Records, "rules": al.Records, "witness_limit": al.Int}, Output: al.Object, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				return auditRecordContract(ctx, in, entry.numeric)
			},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func compileRecordContract(ctx context.Context, raw []any, numeric bool) ([]recordContractRule, error) {
	out := make([]recordContractRule, 0, len(raw))
	for _, item := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		op, oOK := row["op"].(string)
		fields, fOK := row["fields"].([]any)
		if len(row) != 2 || !oOK || !fOK || len(fields) < 2 {
			return nil, al.Reject(al.Invalid)
		}
		if len(fields) > recordContractFieldCap {
			return nil, al.Reject(al.Limit)
		}
		if numeric {
			if (op != "le" && op != "sum_equals") || (op == "le" && len(fields) != 2) {
				return nil, al.Reject(al.Invalid)
			}
		} else if op != "requires" && op != "exactly_one" && op != "all_or_none" {
			return nil, al.Reject(al.Invalid)
		}
		rule := recordContractRule{op: op, fields: make([]string, 0, len(fields))}
		names := make(map[string]bool, len(fields))
		for _, field := range fields {
			f, ok := field.(string)
			if !ok || f == "" || !utf8.ValidString(f) || names[f] {
				return nil, al.Reject(al.Invalid)
			}
			if len(f) > recordContractFieldBytes {
				return nil, al.Reject(al.Limit)
			}
			names[f] = true
			rule.fields = append(rule.fields, f)
		}
		out = append(out, rule)
	}
	return out, nil
}

func recordContractPresence(row al.Inputs, r recordContractRule) string {
	n := 0
	for _, f := range r.fields {
		if _, ok := row[f]; ok {
			n++
		}
	}
	switch r.op {
	case "requires":
		if _, ok := row[r.fields[0]]; ok && n != len(r.fields) {
			return "required_absent"
		}
	case "exactly_one":
		if n != 1 {
			return "choice_count"
		}
	case "all_or_none":
		if n != 0 && n != len(r.fields) {
			return "partial_group"
		}
	}
	return ""
}

func recordContractInteger(row al.Inputs, r recordContractRule) string {
	values := [recordContractFieldCap]int64{}
	nonInteger := false
	for i, f := range r.fields {
		v, present := row[f]
		if !present {
			return "missing_operand"
		}
		n, valid := v.(int64)
		nonInteger = nonInteger || !valid
		values[i] = n
	}
	if nonInteger {
		return "non_integer_operand"
	}
	if r.op == "le" {
		if values[0] > values[1] {
			return "false_relation"
		}
		return ""
	}
	var sum, operand big.Int
	for _, n := range values[1:len(r.fields)] {
		sum.Add(&sum, operand.SetInt64(n))
	}
	if sum.Cmp(operand.SetInt64(values[0])) != 0 {
		return "false_relation"
	}
	return ""
}

func auditRecordContract(ctx context.Context, in al.Inputs, numeric bool) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, rules, limit := in["rows"].([]any), in["rules"].([]any), in["witness_limit"].(int64)
	if len(rules) == 0 || limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > recordContractRowCap || len(rules) > recordContractRuleCap || limit > recordContractWitnessCap {
		return nil, al.Reject(al.Limit)
	}
	compiled, err := compileRecordContract(ctx, rules, numeric)
	if err != nil {
		return nil, err
	}
	check := recordContractPresence
	if numeric {
		check = recordContractInteger
	}
	var rowFailures, checkFailures int64
	issues := make([]any, 0, int(limit))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		failed := false
		row := raw.(al.Inputs)
		for j, rule := range compiled {
			status := check(row, rule)
			if status == "" {
				continue
			}
			failed = true
			checkFailures++
			if int64(len(issues)) < limit {
				issues = append(issues, al.Inputs{"row": int64(i) + 1, "rule": int64(j) + 1, "status": status})
			}
		}
		if failed {
			rowFailures++
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(rows)), "rule_count": int64(len(rules)), "checked": int64(len(rows) * len(rules)),
		"failed_rows": rowFailures, "failed_checks": checkFailures, "truncated": int64(len(issues)) < checkFailures, "issues": issues}, nil
}
