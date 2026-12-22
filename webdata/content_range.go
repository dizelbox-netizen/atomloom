package webdata

import (
	"context"
	"math"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedContentRangeMaxBytes = 128

func registerSavedContentRange(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.decode_content_range", Version: "1.0.0",
			Inputs: al.Ports{"values": al.Array}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			return decodeSavedContentRange(in["values"].([]any))
		},
	})
}

func contentRangeDecimal(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func decodeSavedContentRange(values []any) (any, error) {
	if len(values) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := values[0].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > savedContentRangeMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	unit, field, hasSP := strings.Cut(strings.Trim(raw, " \t"), " ")
	if !hasSP || len(unit) != len("bytes") {
		return nil, al.Reject(al.Invalid)
	}
	for i := 0; i < len(unit); i++ {
		if unit[i]|0x20 != "bytes"[i] {
			return nil, al.Reject(al.Invalid)
		}
	}
	part, size, hasSlash := strings.Cut(field, "/")
	if !hasSlash || (size != "*" && !contentRangeDecimal(size)) || (part == "*" && size == "*") {
		return nil, al.Reject(al.Invalid)
	}
	first, last, hasDash := strings.Cut(part, "-")
	if part != "*" && (!hasDash || !contentRangeDecimal(first) || !contentRangeDecimal(last)) {
		return nil, al.Reject(al.Invalid)
	}
	var knownLength any
	if size != "*" {
		length, err := strconv.ParseInt(size, 10, 64)
		if err != nil {
			return nil, al.Reject(al.Limit)
		}
		knownLength = length
	}
	if part == "*" {
		return al.Inputs{"kind": "unsatisfied", "start": nil, "end_inclusive": nil,
			"complete_length": knownLength, "declared_span_length": nil}, nil
	}
	start, startErr := strconv.ParseInt(first, 10, 64)
	end, endErr := strconv.ParseInt(last, 10, 64)
	if startErr != nil || endErr != nil {
		return nil, al.Reject(al.Limit)
	}
	if length, known := knownLength.(int64); end < start || (known && length <= end) {
		return nil, al.Reject(al.Invalid)
	}
	n := end - start
	if n == math.MaxInt64 {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"kind": "partial", "start": start, "end_inclusive": end,
		"complete_length": knownLength, "declared_span_length": n + 1}, nil
}
