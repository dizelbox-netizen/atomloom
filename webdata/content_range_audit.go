package webdata

import (
	"cmp"
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedRangeSetCap = 512

type savedRangeSetSpan struct {
	start, stop int64
}

func registerSavedRangeSetAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.audit_saved_range_set", Version: "1.0.0",
			Inputs: al.Ports{"parts": al.Records, "complete_length": al.Int, "strong_etag": al.String},
			Output: al.Object, Effect: al.Pure},
		Apply: auditSavedRangeSet,
	})
}

func rangeSetStrongTag(s string) (string, error) {
	value, err := decodeSavedETag(al.Inputs{"values": []any{s}})
	if err != nil {
		return "", err
	}
	tag := value.(al.Inputs)
	if tag["weak"] == true {
		return "", al.Reject(al.Invalid)
	}
	return tag["opaque"].(string), nil
}

func auditSavedRangeSet(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parts, rowsOK := in["parts"].([]any)
	length, lengthOK := in["complete_length"].(int64)
	expected, tagOK := in["strong_etag"].(string)
	if len(in) != 3 || !rowsOK || !lengthOK || !tagOK || length < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(parts) > savedRangeSetCap {
		return nil, al.Reject(al.Limit)
	}
	expectedOpaque, err := rangeSetStrongTag(expected)
	if err != nil {
		return nil, err
	}
	spans := make([]savedRangeSetSpan, 0, len(parts))
	for _, raw := range parts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		header, h := row["content_range"].(string)
		tag, t := row["etag"].(string)
		count, c := row["body_bytes"].(int64)
		if !ok || len(row) != 3 || !h || !t || !c || count < 0 {
			return nil, al.Reject(al.Invalid)
		}
		decoded, err := decodeSavedContentRange([]any{header})
		if err != nil {
			return nil, err
		}
		d := decoded.(al.Inputs)
		if d["kind"] != "partial" || d["complete_length"] == nil {
			return nil, al.Reject(al.Invalid)
		}
		opaque, err := rangeSetStrongTag(tag)
		if err != nil {
			return nil, err
		}
		if opaque != expectedOpaque || d["complete_length"] != length || d["declared_span_length"] != count {
			return nil, al.Reject(al.Conflict)
		}
		// The known length is int64 and strictly greater than the inclusive end.
		spans = append(spans, savedRangeSetSpan{d["start"].(int64), d["end_inclusive"].(int64) + 1})
	}
	slices.SortFunc(spans, func(a, b savedRangeSetSpan) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		return cmp.Compare(a.stop, b.stop)
	})
	gaps := make([]any, 0)
	var frontier, missing, overlaps int64
	addGap := func(start, stop int64) {
		gaps = append(gaps, al.Inputs{"start": start, "end_exclusive": stop})
		missing += stop - start
	}
	for _, span := range spans {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if span.start > frontier {
			addGap(frontier, span.start)
		} else if span.start < frontier {
			overlaps++
		}
		frontier = max(frontier, span.stop)
	}
	if frontier < length {
		addGap(frontier, length)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"complete_length": length, "part_count": int64(len(spans)),
		"covered_bytes": length - missing, "missing_bytes": missing, "missing_ranges": gaps,
		"overlap_hits": overlaps, "complete": missing == 0, "nonoverlapping_complete": missing == 0 && overlaps == 0}, nil
}
