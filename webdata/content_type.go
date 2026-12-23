package webdata

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	savedContentTypeMaxBytes  = 2048
	savedContentTypeMaxParams = 32
)

func registerSavedContentType(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.decode_content_type", Version: "1.0.0",
			Inputs: al.Ports{"values": al.Array}, Output: al.Object, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return decodeSavedContentType(ctx, in["values"].([]any))
		},
	})
}

// Decode one captured ASCII Content-Type field value. Treat parameter names
// literally, without guessing media support, charset, or MIME extensions.
func decodeSavedContentType(ctx context.Context, values []any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(values) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	text, ok := values[0].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(text) > savedContentTypeMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	// Reject line breaks, controls, DEL and non-ASCII throughout before
	// scanning tokens or quotes. HTAB is allowed only by the outer OWS scanner.
	for i := 0; i < len(text); i++ {
		if b := text[i]; b != '\t' && (b < ' ' || b > '~') {
			return nil, al.Reject(al.Invalid)
		}
	}
	i := skipCacheOWS(text, 0)
	start := i
	i = scanCacheToken(text, i)
	if start == i || i == len(text) || text[i] != '/' {
		return nil, al.Reject(al.Invalid)
	}
	major := strings.ToLower(text[start:i])
	i++
	start = i
	i = scanCacheToken(text, i)
	if start == i {
		return nil, al.Reject(al.Invalid)
	}
	minor := strings.ToLower(text[start:i])
	// This is a concrete media declaration, not a media-range matcher.
	if strings.ContainsRune(major, '*') || strings.ContainsRune(minor, '*') {
		return nil, al.Reject(al.Invalid)
	}
	parameters := al.Inputs{}
	for i = skipCacheOWS(text, i); i < len(text); i = skipCacheOWS(text, i) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if text[i] != ';' {
			return nil, al.Reject(al.Invalid)
		}
		i = skipCacheOWS(text, i+1)
		start = i
		i = scanCacheToken(text, i)
		if start == i || i == len(text) || text[i] != '=' {
			return nil, al.Reject(al.Invalid)
		}
		key := strings.ToLower(text[start:i])
		if _, exists := parameters[key]; exists {
			return nil, al.Reject(al.Invalid)
		}
		if len(parameters) == savedContentTypeMaxParams {
			return nil, al.Reject(al.Limit)
		}
		i++
		var value string
		if i < len(text) && text[i] == '"' {
			var ok bool
			value, i, ok = scanCacheQuoted(text, i)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
		} else {
			start = i
			i = scanCacheToken(text, i)
			if start == i {
				return nil, al.Reject(al.Invalid)
			}
			value = text[start:i]
		}
		parameters[key] = value
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"media_type": major + "/" + minor, "parameters": parameters}, nil
}
