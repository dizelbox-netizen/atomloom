package std

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// Audit a caller-defined regular observation grid against one known session.
// Never infer calendar eligibility or produce observations from missing slots.
func registerSessionBucketAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "quality.audit_session_buckets_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "origin": al.Int, "start": al.Int, "end": al.Int, "step": al.Int, "width": al.Int,
				"session_start": al.Int, "session_end": al.Int, "session": al.String, "calendar_date": al.String, "trade_date": al.String},
			Output: al.Records, Effect: al.Pure},
		Apply: auditSessionBucketsInt,
	})
}

type sessionBucketLabel struct {
	session, calendarDate, tradeDate string
}

func checkSessionBucketLabel(session, calendarDate, tradeDate string) error {
	if len(session) > 128 {
		return al.Reject(al.Limit)
	}
	if session == "" || strings.TrimSpace(session) != session || !utf8.ValidString(session) || strings.IndexFunc(session, unicode.IsControl) >= 0 {
		return al.Reject(al.Invalid)
	}
	for _, d := range []string{calendarDate, tradeDate} {
		if len(d) != 10 {
			return al.Reject(al.Invalid)
		}
		parsed, err := time.Parse("2006-01-02", d)
		if err != nil || parsed.Year() == 0 || parsed.Format("2006-01-02") != d {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func auditSessionBucketsInt(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	start, end := in["start"].(int64), in["end"].(int64)
	step, width := in["step"].(int64), in["width"].(int64)
	sessionStart, sessionEnd := in["session_start"].(int64), in["session_end"].(int64)
	expected := sessionBucketLabel{in["session"].(string), in["calendar_date"].(string), in["trade_date"].(string)}
	if err := checkSessionBucketLabel(expected.session, expected.calendarDate, expected.tradeDate); err != nil {
		return nil, err
	}
	if start >= end || sessionStart >= sessionEnd || step <= 0 || width <= 0 || width%step != 0 {
		return bad()
	}
	g, err := timeBucketGridFor(in)
	if err != nil {
		return nil, err
	}
	g.bounds(start)
	if !g.start.IsInt64() || g.start.Int64() != start {
		return bad()
	}
	span, s, w := uint64(end)-uint64(start), uint64(step), uint64(width)
	if span%w != 0 {
		return bad()
	}
	slots, bins := span/s, span/w
	rows := in["rows"].([]any)
	if slots > timeBucketSampleLimit || bins > timeBucketCountLimit || len(rows) > timeBucketSampleLimit {
		return nil, al.Reject(al.Limit)
	}
	type tally struct{ observed, matched int64 }
	counts := make([]tally, int(bins))
	used := make([]bool, int(slots))
	for _, item := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		t, timeOK := row["time"].(int64)
		session, sessionOK := row["session"].(string)
		date, dateOK := row["calendar_date"].(string)
		tradeDate, tradeOK := row["trade_date"].(string)
		if len(row) != 4 || !timeOK || !sessionOK || !dateOK || !tradeOK || t < start || t >= end {
			return bad()
		}
		if err := checkSessionBucketLabel(session, date, tradeDate); err != nil {
			return nil, err
		}
		offset := uint64(t) - uint64(start)
		if offset%s != 0 {
			return bad()
		}
		slot := offset / s
		if used[slot] {
			return nil, al.Reject(al.Conflict)
		}
		used[slot] = true
		acc := &counts[offset/w]
		acc.observed++
		if (sessionBucketLabel{session, date, tradeDate}) == expected {
			acc.matched++
		}
	}
	out := make([]any, 0, int(bins))
	var offset uint64
	for _, acc := range counts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// Both endpoints are in the supplied signed range; unsigned addition is exact modulo 2^64.
		a, b := int64(uint64(start)+offset), int64(uint64(start)+offset+w)
		inside := a >= sessionStart && b <= sessionEnd
		n := int64(w / s)
		out = append(out, al.Inputs{"start": a, "end": b, "expected": n, "observed": acc.observed, "matched": acc.matched,
			"missing": n - acc.observed, "mismatched": acc.observed - acc.matched, "inside_session": inside,
			"complete": inside && acc.matched == n})
		offset += w
	}
	return out, nil
}
