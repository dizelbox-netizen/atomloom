package std

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonPointerBytes     = 4096
	jsonPointerSegments  = 64
	jsonPointerDataBytes = 512 << 10
)

func registerJSONPaths(r *al.Registry) error {
	if e := add(r, "json.pointer_get", al.Ports{"document": al.Object, "pointer": al.String}, al.Object, jsonPointerGet); e != nil {
		return e
	}
	if e := add(r, "json.pointer_replace", al.Ports{"document": al.Object, "pointer": al.String, "replacement": al.Object}, al.Object, jsonPointerReplace); e != nil {
		return e
	}
	return add(r, "json.pointer_remove", al.Ports{"document": al.Object, "pointer": al.String}, al.Object, jsonPointerRemove)
}

func jsonPointerParts(pointer string) ([]string, error) {
	if len(pointer) > jsonPointerBytes {
		return nil, al.Reject(al.Limit)
	}
	if pointer == "" {
		return nil, nil
	}
	if pointer[0] != '/' || !utf8.ValidString(pointer) {
		return nil, al.Reject(al.Invalid)
	}
	if strings.Count(pointer, "/") > jsonPointerSegments {
		return nil, al.Reject(al.Limit)
	}
	parts := strings.Split(pointer[1:], "/")
	for i, part := range parts {
		if !strings.Contains(part, "~") {
			continue
		}
		var b strings.Builder
		b.Grow(len(part))
		for j := 0; j < len(part); j++ {
			if part[j] != '~' {
				b.WriteByte(part[j])
				continue
			}
			j++
			if j == len(part) {
				return nil, al.Reject(al.Invalid)
			}
			switch part[j] {
			case '0':
				b.WriteByte('~')
			case '1':
				b.WriteByte('/')
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
		parts[i] = b.String()
	}
	return parts, nil
}

// Verify decimal spelling even after exceeding the array length. Saturating
// at the array length avoids machine-int overflow on all architectures.
func jsonPointerIndex(part string, length int) (int, error) {
	if part == "" || (len(part) > 1 && part[0] == '0') {
		return 0, al.Reject(al.Invalid)
	}
	index := 0
	for i := 0; i < len(part); i++ {
		c := part[i]
		if c < '0' || c > '9' {
			return 0, al.Reject(al.Invalid)
		}
		if index < length {
			digit := int(c - '0')
			if digit >= length || index > (length-1-digit)/10 {
				index = length
			} else {
				index = index*10 + digit
			}
		}
	}
	return index, nil
}

func jsonPointerCanonical(value any, remaining int) (any, int, error) {
	raw, e := json.Marshal(value)
	if e != nil {
		return nil, 0, al.Reject(al.Invalid)
	}
	if len(raw) > remaining {
		return nil, 0, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, 0, al.Reject(al.CodeOf(e))
	}
	return v, len(raw), nil
}

func jsonPointerReply(value al.Inputs) (any, error) {
	// Apply the same byte/type requirements to the exact encoded result.
	v, _, e := jsonPointerCanonical(value, jsonPointerDataBytes)
	return v, e
}

func jsonPointerGet(in al.Inputs) (any, error) {
	parts, e := jsonPointerParts(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	node, _, e := jsonPointerCanonical(in["document"], jsonPointerDataBytes)
	if e != nil {
		return nil, e
	}
	missing := al.Inputs{"found": false, "kind": "missing", "value": nil}
	for _, part := range parts {
		switch current := node.(type) {
		case al.Inputs:
			next, ok := current[part]
			if !ok {
				return missing, nil
			}
			node = next
		case []any:
			index, e := jsonPointerIndex(part, len(current))
			if e != nil {
				return nil, e
			}
			if index == len(current) {
				return missing, nil
			}
			node = current[index]
		default:
			return missing, nil
		}
	}
	return jsonPointerReply(al.Inputs{"found": true, "kind": string(al.KindOf(node)), "value": node})
}

// jsonPointerEdit is recursive only after pointer-segment and JSON-depth
// bounds have been checked. It mutates only the private normalized copy.
func jsonPointerEdit(node any, parts []string, replacement any, remove bool) (any, error) {
	if len(parts) == 0 {
		return replacement, nil
	}
	part := parts[0]
	switch current := node.(type) {
	case al.Inputs:
		child, ok := current[part]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(parts) == 1 && remove {
			delete(current, part)
		} else {
			edited, e := jsonPointerEdit(child, parts[1:], replacement, remove)
			if e != nil {
				return nil, e
			}
			current[part] = edited
		}
		return current, nil
	case []any:
		index, e := jsonPointerIndex(part, len(current))
		if e != nil || index == len(current) {
			return nil, al.Reject(al.Invalid)
		}
		if len(parts) == 1 && remove {
			copy(current[index:], current[index+1:])
			current[len(current)-1] = nil
			current = current[:len(current)-1]
		} else {
			edited, e := jsonPointerEdit(current[index], parts[1:], replacement, remove)
			if e != nil {
				return nil, e
			}
			current[index] = edited
		}
		return current, nil
	default:
		return nil, al.Reject(al.Invalid)
	}
}

func jsonPointerMutation(in al.Inputs, remove bool) (any, error) {
	parts, e := jsonPointerParts(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	if remove && len(parts) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	document, n, e := jsonPointerCanonical(in["document"], jsonPointerDataBytes)
	if e != nil {
		return nil, e
	}
	var value any
	if !remove {
		raw := in["replacement"].(al.Inputs)
		if _, ok := raw["value"]; !ok || len(raw) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		wrapper, _, e := jsonPointerCanonical(raw, jsonPointerDataBytes-n)
		if e != nil {
			return nil, e
		}
		value = wrapper.(al.Inputs)["value"]
		if len(parts) == 0 {
			if _, ok := value.(al.Inputs); !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	edited, e := jsonPointerEdit(document, parts, value, remove)
	if e != nil {
		return nil, e
	}
	return jsonPointerReply(edited.(al.Inputs))
}

func jsonPointerReplace(in al.Inputs) (any, error) { return jsonPointerMutation(in, false) }
func jsonPointerRemove(in al.Inputs) (any, error)  { return jsonPointerMutation(in, true) }
