package atomloom

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"unicode/utf8"
)

const MaxBytes = 4 << 20

// Decode accepts JSON integers exactly. It rejects duplicate names at any depth.
func Decode(b []byte) (any, error) {
	if len(b) > MaxBytes {
		return nil, Reject(Limit)
	}
	if !utf8.Valid(b) {
		return nil, Reject(Invalid)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var read func(int) (any, error)
	read = func(depth int) (any, error) {
		if depth > 48 {
			return nil, Reject(Limit)
		}
		t, e := d.Token()
		if e != nil {
			return nil, Reject(Invalid)
		}
		switch x := t.(type) {
		case json.Delim:
			if x == '{' {
				m := Inputs{}
				for d.More() {
					key, e := d.Token()
					k, ok := key.(string)
					if e != nil || !ok {
						return nil, Reject(Invalid)
					}
					if _, ok = m[k]; ok {
						return nil, Reject(Invalid)
					}
					m[k], e = read(depth + 1)
					if e != nil {
						return nil, e
					}
				}
				if t, e = d.Token(); e != nil || t != json.Delim('}') {
					return nil, Reject(Invalid)
				}
				return m, nil
			}
			if x == '[' {
				xs := []any{}
				for d.More() {
					v, e := read(depth + 1)
					if e != nil {
						return nil, e
					}
					xs = append(xs, v)
				}
				if t, e = d.Token(); e != nil || t != json.Delim(']') {
					return nil, Reject(Invalid)
				}
				return xs, nil
			}
			return nil, Reject(Invalid)
		case json.Number:
			n, e := strconv.ParseInt(string(x), 10, 64)
			if e != nil {
				return nil, Reject(Invalid)
			}
			return n, nil
		default:
			return x, nil
		}
	}
	v, e := read(0)
	if e != nil {
		return nil, e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, Reject(Invalid)
	}
	return v, nil
}

func KindOf(v any) Kind {
	switch v.(type) {
	case bool:
		return Bool
	case string:
		return String
	case int64:
		return Int
	case Inputs:
		return Object
	case []any:
		return Array
	case nil:
		return Null
	}
	return ""
}

func Matches(k Kind, v any) bool {
	if k == Records {
		a, ok := v.([]any)
		if !ok {
			return false
		}
		for _, r := range a {
			if _, ok := r.(Inputs); !ok {
				return false
			}
		}
		return true
	}
	if k == Money {
		m, ok := v.(Inputs)
		if !ok || len(m) != 2 {
			return false
		}
		_, a := m["minor"].(int64)
		s, b := m["currency"].(string)
		if !a || !b || len(s) != 3 {
			return false
		}
		for _, c := range s {
			if c < 'A' || c > 'Z' {
				return false
			}
		}
		return true
	}
	return validKind(k) && KindOf(v) == k
}
