package std

import (
	al "github.com/dizelbox-netizen/atomloom"
)

func registerTraceContext(r *al.Registry) error {
	if err := add(r, "trace.decode_traceparent", al.Ports{"value": al.String}, al.Object, decodeTraceparent); err != nil {
		return err
	}
	if err := add(r, "trace.decode_tracestate", al.Ports{"value": al.String}, al.Records, decodeTracestate); err != nil {
		return err
	}
	return registerTraceSpanWallTime(r)
}

// decodeTraceparent projects one already-captured W3C v00 header value.
// It deliberately does not accept, repair, or propagate future versions.
func decodeTraceparent(in al.Inputs) (any, error) {
	value := in["value"].(string)
	const (
		traceStart  = 3
		traceEnd    = 35
		parentStart = 36
		parentEnd   = 52
		flagsStart  = 53
	)
	if len(value) != 55 || value[2] != '-' || value[traceEnd] != '-' || value[parentEnd] != '-' {
		return bad()
	}
	version, traceID, parentID := value[:2], value[traceStart:traceEnd], value[parentStart:parentEnd]
	_, versionOK := traceHexByte(version)
	flags, flagsOK := traceHexByte(value[flagsStart:])
	if !versionOK || version == "ff" || !flagsOK || !traceNonzeroID(traceID) || !traceNonzeroID(parentID) {
		return bad()
	}
	if version != "00" {
		return nil, al.Reject(al.Version)
	}
	return al.Inputs{
		"version": version, "trace_id": traceID, "parent_id": parentID,
		"trace_flags": int64(flags), "sampled": flags&1 != 0,
	}, nil
}

func traceHexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	}
	return 0, false
}

// traceHexByte is only called on statically two-byte slices above.
func traceHexByte(raw string) (byte, bool) {
	hi, ok1 := traceHexDigit(raw[0])
	lo, ok2 := traceHexDigit(raw[1])
	return hi<<4 | lo, ok1 && ok2
}

func traceNonzeroID(raw string) bool {
	nonzero := false
	for i := 0; i < len(raw); i++ {
		v, ok := traceHexDigit(raw[i])
		if !ok {
			return false
		}
		nonzero = nonzero || v != 0
	}
	return nonzero
}
