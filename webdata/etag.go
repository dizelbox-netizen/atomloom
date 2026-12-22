package webdata

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	savedValidatorFieldBytes = 8 << 10
	savedValidatorOpaqueMax  = 255
	savedValidatorListMax    = 32
)

type savedEntityTag struct {
	weak   bool
	opaque string
}

func registerSavedEntityTags(r *al.Registry) error {
	for _, op := range [...]struct {
		name string
		in   al.Ports
		fn   func(al.Inputs) (any, error)
	}{
		{"http.decode_etag", al.Ports{"values": al.Array}, decodeSavedETag},
		{"http.match_if_none_match", al.Ports{"request_values": al.Array, "current_values": al.Array, "exists": al.Bool}, matchSavedIfNoneMatch},
	} {
		if err := r.Register(al.Func{
			Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: al.Object, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				out, err := op.fn(in)
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				return out, err
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

func savedValidatorField(values []any) (linkHeaderCursor, error) {
	if len(values) != 1 {
		return linkHeaderCursor{}, al.Reject(al.Invalid)
	}
	value, ok := values[0].(string)
	if !ok {
		return linkHeaderCursor{}, al.Reject(al.Invalid)
	}
	if len(value) > savedValidatorFieldBytes {
		return linkHeaderCursor{}, al.Reject(al.Limit)
	}
	p := linkHeaderCursor{text: value}
	p.ows()
	return p, nil
}

func takeSavedEntityTag(p *linkHeaderCursor) (savedEntityTag, error) {
	tag := savedEntityTag{}
	if len(p.text)-p.off >= 2 && p.text[p.off:p.off+2] == "W/" {
		tag.weak = true
		p.off += 2
	}
	if !p.take('"') {
		return savedEntityTag{}, al.Reject(al.Invalid)
	}
	start := p.off
	for p.off < len(p.text) {
		b := p.text[p.off]
		if b == '"' {
			tag.opaque = p.text[start:p.off]
			p.off++
			return tag, nil
		}
		// Narrow printable ASCII etagc subset. Backslash is an opaque byte.
		if b != 0x21 && (b < 0x23 || b > 0x7e) {
			return savedEntityTag{}, al.Reject(al.Invalid)
		}
		if p.off-start == savedValidatorOpaqueMax {
			return savedEntityTag{}, al.Reject(al.Limit)
		}
		p.off++
	}
	return savedEntityTag{}, al.Reject(al.Invalid)
}

func oneSavedEntityTag(values []any) (savedEntityTag, error) {
	p, err := savedValidatorField(values)
	if err != nil {
		return savedEntityTag{}, err
	}
	tag, err := takeSavedEntityTag(&p)
	if err != nil {
		return savedEntityTag{}, err
	}
	p.ows()
	if p.off != len(p.text) {
		return savedEntityTag{}, al.Reject(al.Invalid)
	}
	return tag, nil
}

func decodeSavedETag(in al.Inputs) (any, error) {
	tag, err := oneSavedEntityTag(in["values"].([]any))
	if err != nil {
		return nil, err
	}
	return al.Inputs{"weak": tag.weak, "opaque": tag.opaque}, nil
}

func matchSavedIfNoneMatch(in al.Inputs) (any, error) {
	current := in["current_values"].([]any)
	exists := in["exists"].(bool)
	var target savedEntityTag
	if len(current) != 0 {
		if !exists {
			return nil, al.Reject(al.Invalid)
		}
		var err error
		target, err = oneSavedEntityTag(current)
		if err != nil {
			return nil, err
		}
	}
	p, err := savedValidatorField(in["request_values"].([]any))
	if err != nil {
		return nil, err
	}
	if p.take('*') {
		p.ows()
		if p.off != len(p.text) {
			return nil, al.Reject(al.Invalid)
		}
		if exists {
			return al.Inputs{"matched": true, "basis": "wildcard"}, nil
		}
		return al.Inputs{"matched": false, "basis": "none"}, nil
	}
	matched := false
	for n := 0; ; n++ {
		if n == savedValidatorListMax {
			return nil, al.Reject(al.Limit)
		}
		tag, err := takeSavedEntityTag(&p)
		if err != nil {
			return nil, err
		}
		if len(current) != 0 && tag.opaque == target.opaque {
			matched = true
		}
		p.ows()
		if p.off == len(p.text) {
			break // Only publish after the complete candidate list validates.
		}
		if !p.take(',') {
			return nil, al.Reject(al.Invalid)
		}
		p.ows()
	}
	basis := "none"
	if matched {
		basis = "weak"
	}
	return al.Inputs{"matched": matched, "basis": basis}, nil
}
