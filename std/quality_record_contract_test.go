package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordContractAudit(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rule := func(op string, fields ...any) any { return al.Inputs{"op": op, "fields": fields} }
	issue := func(r, i int64, s string) any { return al.Inputs{"row": r, "rule": i, "status": s} }
	run := func(name string, rows, rules []any, lim int64) (any, error) {
		return c.Invoke(t.Context(), "quality."+name+"@1.0.0", al.Inputs{"rows": rows, "rules": rules, "witness_limit": lim}, al.Limits{})
	}
	receipt := func(rows, rules, badRows, badChecks int64, truncated bool, issues []any) any {
		return al.Inputs{"row_count": rows, "rule_count": rules, "checked": rows * rules, "failed_rows": badRows, "failed_checks": badChecks, "truncated": truncated, "issues": issues}
	}
	pRules := []any{rule("requires", "account", "token"), rule("exactly_one", "a", "b"), rule("all_or_none", "from", "to")}
	pRows := []any{al.Inputs{"a": nil, "from": false, "to": nil}, al.Inputs{"account": nil, "a": false, "b": nil, "from": nil}, al.Inputs{"token": nil}}
	if got, err := run("audit_presence_rules", pRows, pRules, 2); err != nil || !reflect.DeepEqual(got, receipt(3, 3, 2, 4, true, []any{issue(2, 1, "required_absent"), issue(2, 2, "choice_count")})) {
		t.Fatalf("bad presence: %v / %v", got, err)
	}
	nRules := []any{rule("le", "min", "max"), rule("sum_equals", "total", "x", "y", "z")}
	nRows := []any{
		al.Inputs{"min": int64(math.MinInt64), "max": int64(math.MaxInt64), "total": int64(math.MaxInt64), "x": int64(math.MaxInt64), "y": int64(math.MaxInt64), "z": -int64(math.MaxInt64)},
		al.Inputs{"min": int64(2), "max": int64(1), "total": int64(-2), "x": int64(math.MaxInt64), "y": int64(math.MaxInt64), "z": int64(0)},
		al.Inputs{"min": true, "total": int64(0), "x": int64(0), "y": nil, "z": int64(0)},
	}
	if got, err := run("audit_int_relations", nRows, nRules, 64); err != nil || !reflect.DeepEqual(got, receipt(3, 2, 2, 4, false, []any{
		issue(2, 1, "false_relation"), issue(2, 2, "false_relation"), issue(3, 1, "missing_operand"), issue(3, 2, "non_integer_operand"),
	})) {
		t.Fatalf("bad integer relation: %v / %v", got, err)
	}
	if got, err := run("audit_int_relations", nRows, nRules, 0); err != nil || !reflect.DeepEqual(got, receipt(3, 2, 2, 4, true, []any{})) {
		t.Fatalf("bad zero cap: %v / %v", got, err)
	}
	if got, err := run("audit_presence_rules", []any{}, pRules, 0); err != nil || !reflect.DeepEqual(got, receipt(0, 3, 0, 0, false, []any{})) {
		t.Fatalf("bad empty: %v / %v", got, err)
	}
	for _, bad := range []any{rule("exactly_one", "dup", "dup"), rule("requires", ""), rule("le", "a", "b"), al.Inputs{"op": "requires", "fields": []any{"a", "b"}, "extra": 0}} {
		if got, err := run("audit_presence_rules", pRows, append(pRules[:len(pRules):len(pRules)], bad), 0); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("bad whole rule validation: %v / %v", got, err)
		}
	}
	if got, err := run("audit_int_relations", nRows, []any{rule("le", strings.Repeat("é", 65), "b")}, 0); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("bad field cap: %v / %v", got, err)
	}
	long := make([]any, recordContractRowCap+1)
	for i := range long {
		long[i] = al.Inputs{}
	}
	if got, err := run("audit_presence_rules", long[:recordContractRowCap], pRules, 64); err != nil || len(got.(al.Inputs)["issues"].([]any)) != 64 {
		t.Fatalf("at cap: %v", err)
	}
	if got, err := run("audit_presence_rules", long, pRules, 64); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("above cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := auditRecordContract(ctx, al.Inputs{}, false); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}
