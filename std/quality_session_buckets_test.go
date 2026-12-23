package std

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func auditBucketInput(start, end, step, width, ss, se int64, rows []any) al.Inputs {
	return al.Inputs{"origin": int64(0), "start": start, "end": end, "step": step, "width": width, "session_start": ss, "session_end": se,
		"session": "main", "calendar_date": "2025-01-27", "trade_date": "2025-01-27", "rows": rows}
}

func auditBucketSample(t int64, session, date, trade string) al.Inputs {
	return al.Inputs{"time": t, "session": session, "calendar_date": date, "trade_date": trade}
}

func auditBucketReport(a, b, n, obs, match int64, inside bool) al.Inputs {
	return al.Inputs{"start": a, "end": b, "expected": n, "observed": obs, "matched": match, "missing": n - obs, "mismatched": obs - match,
		"inside_session": inside, "complete": inside && n == match}
}

func TestSessionBucketAuditExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(in al.Inputs) (any, error) {
		return c.Invoke(t.Context(), "quality.audit_session_buckets_int@1.0.0", in, al.Limits{})
	}
	base := time.Date(2025, 1, 27, 6, 45, 0, 0, time.UTC).Unix()
	rows := []any{}
	for j := int64(29); j >= 0; j-- {
		label := "main"
		if j < 5 {
			label = "morning"
		}
		rows = append(rows, auditBucketSample(base+60*j, label, "2025-01-27", "2025-01-27"))
	}
	in := auditBucketInput(base, base+2700, 60, 900, base+300, base+2700, rows)
	got, err := run(in)
	want := []any{auditBucketReport(base, base+900, 15, 15, 10, false), auditBucketReport(base+900, base+1800, 15, 15, 15, true),
		auditBucketReport(base+1800, base+2700, 15, 0, 0, true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, err %v; want %v", got, err, want)
	}
	// Matching exchange trade date alone is not enough. Calendar date is separate.
	in["rows"] = []any{auditBucketSample(base+900, "main", "2025-01-26", "2025-01-27")}
	got, err = run(in)
	want = []any{auditBucketReport(base, base+900, 15, 0, 0, false), auditBucketReport(base+900, base+1800, 15, 1, 0, true), auditBucketReport(base+1800, base+2700, 15, 0, 0, true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("calendar date mismatch: %v %v", got, err)
	}
	// A calendar match alone is not enough, and an entirely foreign session
	// inside the selected time bounds is still not complete.
	for _, sample := range []al.Inputs{
		auditBucketSample(base+900, "main", "2025-01-27", "2025-01-28"),
		auditBucketSample(base+900, "evening", "2025-01-27", "2025-01-27"),
	} {
		in["rows"] = []any{sample}
		got, err = run(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("trade date or session label mismatch: %v %v", got, err)
		}
	}
	in["rows"] = []any{}
	got, err = run(in)
	want[1] = auditBucketReport(base+900, base+1800, 15, 0, 0, true)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("empty input: %v %v", got, err)
	}
	// All labels may match even though the session starts within a bucket.
	in = auditBucketInput(0, 4, 1, 2, 1, 4, []any{auditBucketSample(0, "main", "2025-01-27", "2025-01-27"), auditBucketSample(1, "main", "2025-01-27", "2025-01-27")})
	got, err = run(in)
	want = []any{auditBucketReport(0, 2, 2, 2, 2, false), auditBucketReport(2, 4, 2, 0, 0, true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("session span mismatch: %v %v", got, err)
	}
	// Fixed grid, not session anchored; negative and extreme endpoints remain exact.
	in = auditBucketInput(math.MinInt64, math.MinInt64+2, 1, 2, math.MinInt64, math.MinInt64+2, []any{auditBucketSample(math.MinInt64, "main", "2025-01-27", "2025-01-27")})
	got, err = run(in)
	want = []any{auditBucketReport(math.MinInt64, math.MinInt64+2, 2, 1, 1, true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("boundary: %v %v", got, err)
	}
	in = auditBucketInput(math.MaxInt64-2, math.MaxInt64, 1, 2, math.MaxInt64-2, math.MaxInt64, []any{
		auditBucketSample(math.MaxInt64-2, "main", "2025-01-27", "2025-01-27"),
		auditBucketSample(math.MaxInt64-1, "main", "2025-01-27", "2025-01-27"),
	})
	in["origin"] = int64(1)
	got, err = run(in)
	want = []any{auditBucketReport(math.MaxInt64-2, math.MaxInt64, 2, 2, 2, true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("positive boundary: %v %v", got, err)
	}
	in = auditBucketInput(-2, 2, 1, 2, -2, 2, []any{
		auditBucketSample(-1, "main", "2025-01-27", "2025-01-27"),
		auditBucketSample(0, "main", "2025-01-27", "2025-01-27"),
	})
	got, err = run(in)
	want = []any{auditBucketReport(-2, 0, 2, 1, 1, true), auditBucketReport(0, 2, 2, 1, 1, true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("signed boundary: %v %v", got, err)
	}

}

func TestSessionBucketAuditRefusals(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := auditBucketSample(0, "main", "2025-01-27", "2025-01-27")
	for _, tc := range []struct {
		name   string
		change func(al.Inputs)
		code   al.Code
	}{
		{"duplicate", func(i al.Inputs) { i["rows"] = []any{row, row} }, al.Conflict},
		{"off grid", func(i al.Inputs) { i["rows"] = []any{auditBucketSample(1, "main", "2025-01-27", "2025-01-27")} }, al.Invalid},
		{"outside", func(i al.Inputs) { i["rows"] = []any{auditBucketSample(4, "main", "2025-01-27", "2025-01-27")} }, al.Invalid},
		{"unknown", func(i al.Inputs) {
			i["rows"] = []any{al.Inputs{"time": int64(0), "session": "main", "calendar_date": "2025-01-27"}}
		}, al.Invalid},
		{"bad date", func(i al.Inputs) { i["trade_date"] = "2025-02-29" }, al.Invalid},
		{"shifted start", func(i al.Inputs) { i["origin"] = int64(1) }, al.Invalid},
		{"partial", func(i al.Inputs) { i["end"] = int64(3) }, al.Invalid},
		{"zero step", func(i al.Inputs) { i["step"] = int64(0) }, al.Invalid},
		{"too many slots", func(i al.Inputs) { i["end"] = int64(32770) }, al.Limit},
		{"too many bins", func(i al.Inputs) { i["end"] = int64(8194) }, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := auditBucketInput(0, 4, 2, 2, 0, 4, []any{row})
			tc.change(in)
			got, err := c.Invoke(t.Context(), "quality.audit_session_buckets_int@1.0.0", in, al.Limits{})
			if got != nil || !al.Is(err, tc.code) {
				t.Fatalf("expected %s, got %v %v", tc.code, got, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err := auditSessionBucketsInt(ctx, nil)
	if got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel %v %v", got, err)
	}
}
