package webdata

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	openAPIDeclaredBytes = 512 << 10
	openAPIDeclaredPaths = 256
	openAPIDeclaredOps   = 1024
	openAPIDeclaredField = 256
)

func registerOpenAPIDeclared(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  func(al.Inputs) (any, error)
	}{
		{"openapi.operations", al.Ports{"text": al.String}, al.Records, openAPIDeclaredOperations},
		{"openapi.select_operation", al.Ports{"text": al.String, "method": al.String, "path": al.String}, al.Object, openAPIDeclaredSelect},
	} {
		if e := r.Register(al.Func{
			Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.in, Output: op.out, Effect: al.Pure},
			Apply:      func(_ context.Context, in al.Inputs) (any, error) { return op.run(in) },
		}); e != nil {
			return e
		}
	}
	return nil
}

func openAPIDeclaredVersion(v string) bool {
	var patch string
	switch {
	case strings.HasPrefix(v, "3.0."), strings.HasPrefix(v, "3.1."):
		patch = v[4:]
	default:
		return false
	}
	if len(patch) == 0 || len(patch) > 3 || len(patch) > 1 && patch[0] == '0' {
		return false
	}
	for _, b := range patch {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

func openAPIDeclaredText(value string) error {
	if len(value) > openAPIDeclaredField {
		return al.Reject(al.Limit)
	}
	if value == "" || strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return al.Reject(al.Invalid)
	}
	return nil
}

func openAPIDeclaredPath(path string) error {
	if e := openAPIDeclaredText(path); e != nil {
		return e
	}
	// Treat the declaration as a literal key, not a URI or a router pattern.
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\\") {
		return al.Reject(al.Invalid)
	}
	return nil
}

func openAPIDeclaredMethod(method string) bool {
	switch method {
	case "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "TRACE":
		return true
	default:
		return false
	}
}

func openAPIDeclaredScan(text string) ([]any, error) {
	if len(text) > openAPIDeclaredBytes {
		return nil, al.Reject(al.Limit)
	}
	raw, e := al.Decode([]byte(text))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	doc, ok := raw.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	version, ok := doc["openapi"].(string)
	if !ok || !openAPIDeclaredVersion(version) {
		return nil, al.Reject(al.Version)
	}
	paths, ok := doc["paths"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(paths) > openAPIDeclaredPaths {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	ids := make(map[string]bool)
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if strings.HasPrefix(path, "x-") {
			continue
		}
		if e := openAPIDeclaredPath(path); e != nil {
			return nil, e
		}
		item, ok := paths[path].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		for _, name := range slices.Sorted(maps.Keys(item)) {
			switch name {
			case "parameters", "servers", "summary", "description":
				continue
			}
			if strings.HasPrefix(name, "x-") {
				continue
			}
			switch name {
			case "delete", "get", "head", "options", "patch", "post", "put", "trace":
			default:
				return nil, al.Reject(al.Invalid)
			}
			method := strings.ToUpper(name)
			op, ok := item[name].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, found := op["$ref"]; found {
				return nil, al.Reject(al.Invalid)
			}
			var id any
			if v, found := op["operationId"]; found {
				key, ok := v.(string)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if e := openAPIDeclaredText(key); e != nil {
					return nil, e
				}
				if ids[key] {
					return nil, al.Reject(al.Conflict)
				}
				ids[key] = true
				id = key
			}
			if len(out) == openAPIDeclaredOps {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"method": method, "path": path, "operation_id": id})
		}
	}
	return out, nil
}

func openAPIDeclaredOperations(in al.Inputs) (any, error) {
	rows, e := openAPIDeclaredScan(in["text"].(string))
	if e != nil {
		return nil, e
	}
	return rows, nil
}

func openAPIDeclaredSelect(in al.Inputs) (any, error) {
	method, path := in["method"].(string), in["path"].(string)
	if !openAPIDeclaredMethod(method) {
		return nil, al.Reject(al.Invalid)
	}
	if e := openAPIDeclaredPath(path); e != nil {
		return nil, e
	}
	rows, e := openAPIDeclaredScan(in["text"].(string))
	if e != nil {
		return nil, e
	}
	for _, raw := range rows {
		row := raw.(al.Inputs)
		if row["method"] == method && row["path"] == path {
			return row, nil
		}
	}
	return nil, al.Reject(al.Unavailable)
}
