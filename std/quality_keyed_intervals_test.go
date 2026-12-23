package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const keyedIntervalAuditOp = "quality.audit_keyed_intervals_int@1.0.0"

func keyedIntervalInputs(rows []any, limit int64) al.Inputs {
	return al.Inputs{"rows": rows, "key_field": "asset", "key_kind": "string", "witness_limit": limit}
}

func keyedSample(start, end int64, key any) al.Inputs {
	return al.Inputs{"asset": key, "start": start, "end": end}
}

func TestKeyedIntervalAuditExhaustiveTiny(t *testing.T) {
	type edge struct{ l, r int64 }
	choices := []edge{{0, 1}, {0, 2}, {0, 3}, {1, 2}, {1, 3}, {2, 3}}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for length := 0; length <= 4; length++ {
		ids := make([]int, length)
		for {
			rows := make([]any, length)
			var cells [3]bool
			var hits int64
			for i, choice := range ids {
				x := choices[choice]
				rows[i] = keyedSample(x.l, x.r, "private")
				for j := x.l; j < x.r; j++ {
					cells[j] = true
				}
				// Compare with every interval that precedes x under the specified
				// sort, without constructing either a sorted slice or a frontier.
				for j, other := range ids {
					y := choices[other]
					earlier := y.l < x.l || y.l == x.l && (y.r < x.r || y.r == x.r && j < i)
					if earlier && x.l < y.r && y.l < x.r {
						hits++
						break
					}
				}
			}
			var components int64
			for i, filled := range cells {
				if filled && (i == 0 || !cells[i-1]) {
					components++
				}
			}
			gaps := components
			if gaps > 0 {
				gaps--
			}
			out, err := c.Invoke(context.Background(), keyedIntervalAuditOp, keyedIntervalInputs(rows, 0), al.Limits{})
			if err != nil {
				t.Fatal(ids, err)
			}
			got := out.(al.Inputs)
			n := got["counts"].(al.Inputs)
			if n["valid"] != int64(length) || n["overlap_hit"] != hits || n["internal_gap"] != gaps ||
				n["components"] != components || got["witness_total"] != hits+gaps ||
				got["truncated"] != (hits+gaps > 0) || len(got["witnesses"].([]any)) != 0 {
				t.Fatalf("ids %v counts %v", ids, n)
			}
			i := len(ids) - 1
			for ; i >= 0; i-- {
				ids[i]++
				if ids[i] < len(choices) {
					break
				}
				ids[i] = 0
			}
			if i < 0 {
				break
			}
		}
	}
}

func TestKeyedIntervalAuditExtremaWitnessAndPrivacy(t *testing.T) {
	rows := []any{
		keyedSample(3, 7, "never-echo"), keyedSample(-2, 0, "second"),
		keyedSample(math.MinInt64, math.MinInt64+1, "never-echo"),
		keyedSample(1, 7, "never-echo"), keyedSample(7, math.MaxInt64, "never-echo"),
		keyedSample(3, 7, "never-echo"), keyedSample(0, 1, nil),
		keyedSample(0, 0, "never-echo"), keyedSample(1, 0, "never-echo"),
		keyedSample(0, 1, int64(1)), al.Inputs{"start": int64(0)},
	}
	out, err := auditKeyedIntervalsInt(context.Background(), keyedIntervalInputs(rows, 7))
	if err != nil {
		t.Fatal(err)
	}
	w := func(status string, row int64, prior, group any) al.Inputs {
		return al.Inputs{"status": status, "row": row, "prior_row": prior, "group": group}
	}
	want := []any{
		w("null_key", 7, nil, nil), w("empty", 8, nil, nil), w("reversed", 9, nil, nil),
		w("key_type", 10, nil, nil), w("missing_key", 11, nil, nil),
		w("internal_gap", 4, int64(3), int64(1)), w("overlap_hit", 1, int64(4), int64(1)),
	}
	m := out.(al.Inputs)
	counts := m["counts"].(al.Inputs)
	if !reflect.DeepEqual(m["witnesses"], want) || m["truncated"] != true || m["witness_total"] != int64(8) ||
		m["groups"] != int64(2) || counts["valid"] != int64(6) || counts["components"] != int64(3) ||
		counts["internal_gap"] != int64(1) || counts["overlap_hit"] != int64(2) {
		t.Fatalf("%#v", out)
	}
}

func TestKeyedIntervalAuditLimitsAndCancellation(t *testing.T) {
	in := keyedIntervalInputs(nil, 0)
	check := func(ctx context.Context, code al.Code) {
		t.Helper()
		if out, e := auditKeyedIntervalsInt(ctx, in); out != nil || !al.Is(e, code) {
			t.Fatalf("%v %v", out, e)
		}
	}
	in["witness_limit"] = int64(65)
	check(context.Background(), al.Limit)
	in["witness_limit"] = int64(0)
	in["key_field"] = "end"
	check(context.Background(), al.Invalid)
	in["key_field"], in["key_kind"] = "asset", "int64"
	rows := make([]any, 129)
	for i := range rows {
		rows[i] = keyedSample(0, 1, int64(i))
	}
	in["rows"] = rows
	check(context.Background(), al.Limit)
	in["rows"] = make([]any, 2049)
	check(context.Background(), al.Limit)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	check(ctx, al.Canceled)
}

func TestKeyedIntervalAuditEndpointPrecedenceAndExactBool(t *testing.T) {
	rows := []any{
		al.Inputs{"asset": true, "start": "untrusted endpoint"},
		al.Inputs{"asset": true, "start": nil, "end": "untrusted endpoint"},
		al.Inputs{"asset": false, "start": int64(0), "end": "untrusted endpoint"},
		keyedSample(0, 3, true), keyedSample(0, 3, false),
		keyedSample(1, 2, true), keyedSample(1, 2, "TRUE"),
		al.Inputs{"asset": "secret-key", "end": nil},
	}
	in := keyedIntervalInputs(rows, 8)
	in["key_kind"] = "bool"
	out, err := auditKeyedIntervalsInt(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	m := out.(al.Inputs)
	c := m["counts"].(al.Inputs)
	if m["groups"] != int64(2) || c["valid"] != int64(3) || c["missing_endpoint"] != int64(1) ||
		c["null_endpoint"] != int64(1) || c["endpoint_type"] != int64(1) || c["key_type"] != int64(2) ||
		c["overlap_hit"] != int64(1) || c["internal_gap"] != int64(0) {
		t.Fatalf("unexpected audit: %#v", out)
	}
	want := []any{
		al.Inputs{"status": "missing_endpoint", "row": int64(1), "prior_row": nil, "group": nil},
		al.Inputs{"status": "null_endpoint", "row": int64(2), "prior_row": nil, "group": nil},
		al.Inputs{"status": "endpoint_type", "row": int64(3), "prior_row": nil, "group": nil},
		al.Inputs{"status": "key_type", "row": int64(7), "prior_row": nil, "group": nil},
		al.Inputs{"status": "key_type", "row": int64(8), "prior_row": nil, "group": nil},
		al.Inputs{"status": "overlap_hit", "row": int64(6), "prior_row": int64(4), "group": int64(1)},
	}
	if !reflect.DeepEqual(m["witnesses"], want) {
		t.Fatalf("unexpected witnesses: %#v", m["witnesses"])
	}
}
