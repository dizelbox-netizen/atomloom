package webdata

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func rangeAuditPart(rangeHeader, tag string, body int64) al.Inputs {
	return al.Inputs{"content_range": rangeHeader, "etag": tag, "body_bytes": body}
}

func TestSavedRangeSetFiniteOracle(t *testing.T) {
	const tag = `"same"`
	choices := [][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 1}, {1, 2}, {2, 2}}
	for mask := 0; mask < 1<<len(choices); mask++ {
		parts := []any{}
		var present [3]bool
		var overlaps int64
		for j, s := range choices {
			if mask&(1<<j) == 0 {
				continue
			}
			// Independent byte occupancy oracle in specified sort order.
			seen := false
			for k := s[0]; k <= s[1]; k++ {
				seen = seen || present[k]
				present[k] = true
			}
			if seen {
				overlaps++
			}
			parts = append(parts, rangeAuditPart(fmt.Sprintf("bytes %d-%d/3", s[0], s[1]), tag, int64(s[1]-s[0]+1)))
		}
		slices.Reverse(parts)
		gaps := []any{}
		var missing int64
		for i := 0; i < len(present); {
			if present[i] {
				i++
				continue
			}
			start := i
			for i < len(present) && !present[i] {
				i++
				missing++
			}
			gaps = append(gaps, al.Inputs{"start": int64(start), "end_exclusive": int64(i)})
		}
		want := al.Inputs{"complete_length": int64(3), "part_count": int64(len(parts)),
			"covered_bytes": 3 - missing, "missing_bytes": missing, "missing_ranges": gaps,
			"overlap_hits": overlaps, "complete": missing == 0, "nonoverlapping_complete": missing == 0 && overlaps == 0}
		got, err := auditSavedRangeSet(t.Context(), al.Inputs{"complete_length": int64(3), "parts": parts, "strong_etag": tag})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("mask %06b: %#v %v", mask, got, err)
		}
	}
}

func TestSavedRangeSetBoundsAndReject(t *testing.T) {
	const tag = `"same"`
	in := func(n int64, rows ...any) al.Inputs {
		return al.Inputs{"complete_length": n, "strong_etag": tag, "parts": rows}
	}
	ctx := t.Context()
	check := func(ctx context.Context, v al.Inputs, code al.Code) {
		t.Helper()
		out, err := auditSavedRangeSet(ctx, v)
		if out != nil || !al.Is(err, code) || strings.Contains(err.Error(), "not-the-same") {
			t.Fatal("expected opaque refusal", code)
		}
	}
	for _, caseData := range []struct {
		p    al.Inputs
		code al.Code
	}{
		{rangeAuditPart("bytes 0-0/1", `W/"same"`, 1), al.Invalid},
		{rangeAuditPart("bytes 0-0/1", "garbage", 1), al.Invalid},
		{rangeAuditPart("bytes 0-0/1", `"not-the-same"`, 1), al.Conflict},
		{rangeAuditPart("bytes 0-0/*", tag, 1), al.Invalid},
		{rangeAuditPart("bytes */1", tag, 1), al.Invalid},
		{rangeAuditPart("bytes 0-1/1", tag, 2), al.Invalid},
		{rangeAuditPart("bytes 0-0/2", tag, 1), al.Conflict},
		{rangeAuditPart("bytes 0-0/1", tag, 0), al.Conflict},
		{al.Inputs{"content_range": "bytes 0-0/1", "etag": tag, "body_bytes": "1"}, al.Invalid},
	} {
		check(ctx, in(1, caseData.p), caseData.code)
	}
	check(ctx, in(-1), al.Invalid)
	check(ctx, in(1, make([]any, 513)...), al.Limit)
	cancelled, stop := context.WithCancel(ctx)
	stop()
	check(cancelled, in(1), al.Canceled)
	empty, err := auditSavedRangeSet(ctx, in(0))
	if err != nil || empty.(al.Inputs)["nonoverlapping_complete"] != true {
		t.Fatal("empty representation should be complete", err)
	}
	big, err := auditSavedRangeSet(ctx, in(math.MaxInt64, rangeAuditPart("bytes 1-9223372036854775806/9223372036854775807", tag, math.MaxInt64-1)))
	if err != nil {
		t.Fatal(err)
	}
	m := big.(al.Inputs)
	if m["covered_bytes"] != int64(math.MaxInt64-1) || m["missing_bytes"] != int64(1) ||
		!reflect.DeepEqual(m["missing_ranges"], []any{al.Inputs{"start": int64(0), "end_exclusive": int64(1)}}) {
		t.Fatal("lost signed extreme")
	}
	full, err := auditSavedRangeSet(ctx, in(math.MaxInt64, rangeAuditPart(
		"bytes 0-9223372036854775806/9223372036854775807", tag, math.MaxInt64)))
	wantFull := al.Inputs{"complete_length": int64(math.MaxInt64), "part_count": int64(1),
		"covered_bytes": int64(math.MaxInt64), "missing_bytes": int64(0), "missing_ranges": []any{},
		"overlap_hits": int64(0), "complete": true, "nonoverlapping_complete": true}
	if err != nil || !reflect.DeepEqual(full, wantFull) {
		t.Fatal("full signed extreme mismatch", err)
	}
	noParts, err := auditSavedRangeSet(ctx, in(7))
	wantNoParts := al.Inputs{"complete_length": int64(7), "part_count": int64(0),
		"covered_bytes": int64(0), "missing_bytes": int64(7),
		"missing_ranges": []any{al.Inputs{"start": int64(0), "end_exclusive": int64(7)}},
		"overlap_hits":   int64(0), "complete": false, "nonoverlapping_complete": false}
	if err != nil || !reflect.DeepEqual(noParts, wantNoParts) {
		t.Fatal("empty observation set must report the entire positive-length gap", err)
	}
	weakExpected := in(0)
	weakExpected["strong_etag"] = `W/"same"`
	check(ctx, weakExpected, al.Invalid)

	limitParts := make([]any, 512)
	for i := range limitParts {
		limitParts[i] = rangeAuditPart(fmt.Sprintf("bytes %d-%d/512", i, i), tag, 1)
	}
	atCap, err := auditSavedRangeSet(ctx, in(512, limitParts...))
	wantAtCap := al.Inputs{"complete_length": int64(512), "part_count": int64(512),
		"covered_bytes": int64(512), "missing_bytes": int64(0), "missing_ranges": []any{},
		"overlap_hits": int64(0), "complete": true, "nonoverlapping_complete": true}
	if err != nil || !reflect.DeepEqual(atCap, wantAtCap) {
		t.Fatal("valid 512-part set should be accepted without overlap", err)
	}
	check(ctx, in(512, append(limitParts, limitParts[0])...), al.Limit)
	part := rangeAuditPart("bytes 0-0/1", tag, 1)
	repeat, err := auditSavedRangeSet(ctx, in(1, part, part))
	if err != nil || repeat.(al.Inputs)["overlap_hits"] != int64(1) ||
		repeat.(al.Inputs)["nonoverlapping_complete"] != false {
		t.Fatal("duplicate observation not reported", err)
	}
}
