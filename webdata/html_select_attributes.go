package webdata

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	htmlAttributeProjectionCount      = 16
	htmlAttributeProjectionNameBytes  = 64
	htmlAttributeProjectionValueBytes = 4096
)

func registerHTMLAttributeProjection(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "html.select_attributes", Version: "1.0.0",
			Inputs: al.Ports{"html": al.String, "selector": al.String, "attributes": al.Array},
			Output: al.Records, Effect: al.Pure},
		Apply: selectHTMLAttributeProjection,
	})
}

func selectHTMLAttributeProjection(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	request := in["attributes"].([]any)
	if len(request) < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(request) > htmlAttributeProjectionCount {
		return nil, al.Reject(al.Limit)
	}
	seen := make(map[string]bool, len(request))
	names := make([]string, 0, len(request))
	for _, v := range request {
		name, ok := v.(string)
		if !ok || name == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(name) > htmlAttributeProjectionNameBytes {
			return nil, al.Reject(al.Limit)
		}
		parser := selectorParser{s: name}
		if parser.ident() != name || name != strings.ToLower(name) || seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = true
		names = append(names, name)
	}
	return htmlSelectRecords(ctx, in["html"].(string), in["selector"].(string), names)
}
