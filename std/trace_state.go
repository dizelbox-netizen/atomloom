package std

import (
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	traceStateMaxBytes   = 32 << 10 // local diagnostic bound, not a forwarding limit
	traceStateMaxMembers = 32
	traceStateMaxKey     = 256
	traceStateMaxTenant  = 241
	traceStateMaxSystem  = 14
	traceStateMaxValue   = 256
)

// decodeTracestate parses one supplied field value using the Level 1 grammar.
// Empty members count on the wire but do not create ordered output records.
func decodeTracestate(in al.Inputs) (any, error) {
	raw := in["value"].(string)
	if len(raw) > traceStateMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	rows := []any{}
	seen := make(map[string]bool)
	for member := 1; ; member++ {
		if member > traceStateMaxMembers {
			return nil, al.Reject(al.Limit)
		}
		segment, rest, hasComma := strings.Cut(raw, ",")
		segment = strings.Trim(segment, " \t")
		if segment != "" {
			key, value, ok := strings.Cut(segment, "=")
			if !ok || value == "" {
				return bad()
			}
			if err := traceStateKey(key); err != nil {
				return nil, err
			}
			if len(value) > traceStateMaxValue {
				return nil, al.Reject(al.Limit)
			}
			for i := 0; i < len(value); i++ {
				c := value[i]
				if c < 0x20 || c > 0x7e || c == '=' || c == ',' {
					return bad()
				}
			}
			if seen[key] {
				return nil, al.Reject(al.Conflict)
			}
			seen[key] = true
			rows = append(rows, al.Inputs{"key": key, "value": value})
		}
		if !hasComma {
			return rows, nil
		}
		raw = rest
	}
}

func traceStateKey(key string) error {
	if len(key) > traceStateMaxKey {
		return al.Reject(al.Limit)
	}
	tenant, system, multi := strings.Cut(key, "@")
	if !multi {
		if !traceStateKeyPart(key, false) {
			return al.Reject(al.Invalid)
		}
		return nil
	}
	if len(tenant) > traceStateMaxTenant || len(system) > traceStateMaxSystem {
		return al.Reject(al.Limit)
	}
	if !traceStateKeyPart(tenant, true) || !traceStateKeyPart(system, false) {
		return al.Reject(al.Invalid)
	}
	return nil
}

func traceStateKeyPart(value string, digitStart bool) bool {
	if value == "" || !(traceStateLower(value[0]) || digitStart && traceStateDigit(value[0])) {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if !(traceStateLower(c) || traceStateDigit(c) || c == '_' || c == '-' || c == '*' || c == '/') {
			return false
		}
	}
	return true
}

func traceStateLower(c byte) bool { return c >= 'a' && c <= 'z' }
func traceStateDigit(c byte) bool { return c >= '0' && c <= '9' }
