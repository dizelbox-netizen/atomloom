package webdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	xmlProfilePaths       = 512
	xmlProfileResultBytes = 256 << 10
)

func registerXMLPathProfile(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "xml.profile_element_paths", Version: "1.0.0",
			Inputs: al.Ports{"text": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: profileXMLElementPaths,
	})
}

func profileXMLElementPaths(ctx context.Context, in al.Inputs) (any, error) {
	root, err := parseBoundedXMLProfileContext(ctx, in["text"].(string), false, false)
	if err != nil {
		return nil, err
	}
	type pathKey struct {
		parent int64
		name   xml.Name
	}
	type pathCount struct {
		key                                                       pathKey
		occurrences, withChildren, withAttributes, withDirectText int64
	}
	seen := make(map[pathKey]int64)
	rows := make([]pathCount, 0)
	var walk func(*xn, int64) error
	walk = func(n *xn, parent int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		key := pathKey{parent: parent, name: n.name}
		index, ok := seen[key]
		if !ok {
			if len(rows) == xmlProfilePaths {
				return xmlLimit()
			}
			index = int64(len(rows)) + 1
			seen[key] = index
			rows = append(rows, pathCount{key: key})
		}
		row := &rows[index-1]
		row.occurrences++
		if len(n.kids) > 0 {
			row.withChildren++
		}
		if len(n.a) > 0 {
			row.withAttributes++
		}
		if strings.Trim(n.text.String(), " \t\r\n") != "" {
			row.withDirectText++
		}
		for _, child := range n.kids {
			if err := walk(child, index); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, 0); err != nil {
		return nil, err
	}
	out := make([]any, 0, len(rows))
	size := 2
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rec := al.Inputs{"index": int64(i) + 1, "parent": row.key.parent,
			"namespace": row.key.name.Space, "local": row.key.name.Local,
			"occurrences": row.occurrences, "with_children": row.withChildren,
			"with_attributes": row.withAttributes, "with_direct_text": row.withDirectText}
		b, err := json.Marshal(rec)
		if err != nil {
			return nil, xmlBad()
		}
		if i != 0 {
			size++
		}
		size += len(b)
		if size > xmlProfileResultBytes {
			return nil, xmlLimit()
		}
		out = append(out, rec)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
