package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"unicode/utf8"
)

const wave8Limit = 4096
const wave8Wire = 1 << 20

func registerDataTransformWave8(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.rename_fields_simultaneous", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "mappings": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: renameFieldsSimultaneous},
		{Descriptor: al.Spec{Name: "records.pack_extra_fields", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array, "extras_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: packExtraFields},
		{Descriptor: al.Spec{Name: "records.unpack_extra_fields", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "extras_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: unpackExtraFields},
		{Descriptor: al.Spec{Name: "records.enumerate_row_windows", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "width": al.Int, "stride": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: enumerateRowWindows},
		{Descriptor: al.Spec{Name: "records.encode_compound_keys", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array, "kinds": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: encodeCompoundKeys},
		{Descriptor: al.Spec{Name: "records.decode_compound_keys", Version: "1.0.0", Inputs: al.Ports{"keys": al.Array, "fields": al.Array, "kinds": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: decodeCompoundKeys},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave8Text(v any, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave8Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave8Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave8Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave8Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave8Rows(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave8Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	if e := wave8Cap(rows); e != nil {
		return nil, e
	}
	return rows, nil
}

type wave8Out struct {
	rows  []any
	bytes int
}

func wave8New() *wave8Out { return &wave8Out{rows: make([]any, 0), bytes: 2} }
func (o *wave8Out) add(v any) error {
	if len(o.rows) >= wave8Limit {
		return al.Reject(al.Limit)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	o.bytes += len(b)
	if len(o.rows) > 0 {
		o.bytes++
	}
	if o.bytes > wave8Wire {
		return al.Reject(al.Limit)
	}
	o.rows = append(o.rows, v)
	return nil
}
func renameFieldsSimultaneous(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave8Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	m, e := wave8Rows(in["mappings"])
	if e != nil {
		return nil, e
	}
	if len(m) > 128 {
		return nil, al.Reject(al.Limit)
	}
	renames := map[string]string{}
	targets := map[string]bool{}
	for _, raw := range m {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		from, e := wave8Text(r["from"], false)
		if e != nil {
			return nil, e
		}
		to, e := wave8Text(r["to"], false)
		if e != nil {
			return nil, e
		}
		if _, dup := renames[from]; dup || targets[to] {
			return nil, al.Reject(al.Conflict)
		}
		renames[from] = to
		targets[to] = true
	}
	out := wave8New()
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := al.Inputs{}
		for k, v := range raw.(al.Inputs) {
			target := k
			if t, ok := renames[k]; ok {
				target = t
			}
			if _, dup := row[target]; dup {
				return nil, al.Reject(al.Conflict)
			}
			row[target] = v
		}
		if e := out.add(row); e != nil {
			return nil, e
		}
	}
	return wave8Finish(ctx, out.rows)
}
func packExtraFields(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave8Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	extra, e := wave8Text(in["extras_field"], false)
	if e != nil {
		return nil, e
	}
	raw, ok := in["fields"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	keep := map[string]bool{}
	for _, v := range raw {
		s, e := wave8Text(v, false)
		if e != nil {
			return nil, e
		}
		if s == extra || keep[s] {
			return nil, al.Reject(al.Conflict)
		}
		keep[s] = true
	}
	out := wave8New()
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		src := raw.(al.Inputs)
		if _, exists := src[extra]; exists {
			return nil, al.Reject(al.Conflict)
		}
		row, extras := al.Inputs{}, al.Inputs{}
		for k, v := range src {
			if keep[k] {
				row[k] = v
			} else {
				extras[k] = v
			}
		}
		row[extra] = extras
		if e := out.add(row); e != nil {
			return nil, e
		}
	}
	return wave8Finish(ctx, out.rows)
}
func unpackExtraFields(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave8Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	extra, e := wave8Text(in["extras_field"], false)
	if e != nil {
		return nil, e
	}
	out := wave8New()
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		src := raw.(al.Inputs)
		extras, ok := src[extra].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		row := al.Inputs{}
		for k, v := range src {
			if k != extra {
				row[k] = v
			}
		}
		for k, v := range extras {
			if _, dup := row[k]; dup || k == extra {
				return nil, al.Reject(al.Conflict)
			}
			row[k] = v
		}
		if e := out.add(row); e != nil {
			return nil, e
		}
	}
	return wave8Finish(ctx, out.rows)
}
func enumerateRowWindows(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave8Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	w, wok := in["width"].(int64)
	s, sok := in["stride"].(int64)
	if !wok || !sok || w < 1 || s < 1 || w > wave8Limit || s > wave8Limit {
		return nil, al.Reject(al.Invalid)
	}
	out := wave8New()
	for i := 0; i+int(w) <= len(rows); i += int(s) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if e := out.add(al.Inputs{"first": int64(i), "end": int64(i) + w, "rows": rows[i : i+int(w)]}); e != nil {
			return nil, e
		}
	}
	return wave8Finish(ctx, out.rows)
}
func wave8Schema(fields, kinds any) ([]string, []al.Kind, error) {
	f, fok := fields.([]any)
	k, kok := kinds.([]any)
	if !fok || !kok || len(f) == 0 || len(f) != len(k) {
		return nil, nil, al.Reject(al.Invalid)
	}
	if len(f) > 8 {
		return nil, nil, al.Reject(al.Limit)
	}
	names := make([]string, len(f))
	types := make([]al.Kind, len(f))
	seen := map[string]bool{}
	for i, v := range f {
		s, e := wave8Text(v, false)
		if e != nil {
			return nil, nil, e
		}
		if seen[s] {
			return nil, nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		t, ok := k[i].(string)
		kind := al.Kind(t)
		if !ok || (kind != al.String && kind != al.Int && kind != al.Bool && kind != al.Null) {
			return nil, nil, al.Reject(al.Invalid)
		}
		names[i] = s
		types[i] = kind
	}
	return names, types, nil
}
func encodeCompoundKeys(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	fields, kinds, e := wave8Schema(in["fields"], in["kinds"])
	if e != nil {
		return nil, e
	}
	rows, e := wave8Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	out := wave8New()
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		parts := make([]any, len(fields))
		for i, f := range fields {
			v, ok := row[f]
			if !ok || !al.Matches(kinds[i], v) {
				return nil, al.Reject(al.Invalid)
			}
			if kinds[i] == al.String {
				if _, e := wave8Text(v, true); e != nil {
					return nil, e
				}
			}
			parts[i] = v
		}
		b, e := json.Marshal(parts)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(b) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		if e := out.add(string(b)); e != nil {
			return nil, e
		}
	}
	return wave8Finish(ctx, out.rows)
}
func decodeCompoundKeys(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	fields, kinds, e := wave8Schema(in["fields"], in["kinds"])
	if e != nil {
		return nil, e
	}
	keys, ok := in["keys"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(keys) > wave8Limit {
		return nil, al.Reject(al.Limit)
	}
	if e := wave8Cap(keys); e != nil {
		return nil, e
	}
	out := wave8New()
	for _, raw := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, ok := raw.(string)
		if !ok || !utf8.ValidString(key) {
			return nil, al.Reject(al.Invalid)
		}
		if len(key) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		var parts []json.RawMessage
		if e := json.Unmarshal([]byte(key), &parts); e != nil || len(parts) != len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		values := make([]any, len(parts))
		row := al.Inputs{}
		for i, p := range parts {
			switch kinds[i] {
			case al.String:
				var s string
				if e := json.Unmarshal(p, &s); e != nil {
					return nil, al.Reject(al.Invalid)
				}
				if _, e := wave8Text(s, true); e != nil {
					return nil, e
				}
				values[i] = s
			case al.Int:
				var n int64
				if e := json.Unmarshal(p, &n); e != nil {
					return nil, al.Reject(al.Invalid)
				}
				values[i] = n
			case al.Bool:
				var b bool
				if e := json.Unmarshal(p, &b); e != nil {
					return nil, al.Reject(al.Invalid)
				}
				values[i] = b
			case al.Null:
				if string(p) != "null" {
					return nil, al.Reject(al.Invalid)
				}
				values[i] = nil
			}
			row[fields[i]] = values[i]
		}
		canonical, e := json.Marshal(values)
		if e != nil || string(canonical) != key {
			return nil, al.Reject(al.Invalid)
		}
		if e := out.add(row); e != nil {
			return nil, e
		}
	}
	return wave8Finish(ctx, out.rows)
}
