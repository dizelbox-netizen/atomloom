package std

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerZIPChanges(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "archive.zip_metadata_changes", Version: "1.0.0", Inputs: al.Ports{"before": al.String, "after": al.String}, Output: al.Records, Effect: al.Pure},
		Apply:      zipMetadataChanges,
	})
}

type zipDeclaredMember struct {
	path, kind string
	size       uint64
	crc        uint32
}

func zipMetadataChanges(ctx context.Context, in al.Inputs) (any, error) {
	index := func(data string) (map[string]zipDeclaredMember, error) {
		z, e := zipOpen(ctx, data)
		if e != nil {
			return nil, e
		}
		result := make(map[string]zipDeclaredMember, len(z.File))
		for _, f := range z.File {
			kind := zipKind(f)
			if kind == "unsupported" {
				return nil, al.Reject(al.Invalid)
			}
			key, e := zipPath(f.Name)
			if e != nil {
				return nil, e
			}
			result[key] = zipDeclaredMember{f.Name, kind, f.UncompressedSize64, f.CRC32}
		}
		return result, nil
	}
	before, e := index(in["before"].(string))
	if e != nil {
		return nil, e
	}
	after, e := index(in["after"].(string))
	if e != nil {
		return nil, e
	}
	keys := make(map[string]bool, len(before)+len(after))
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	out := []any{}
	total := 2
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, aOK := before[key]
		b, bOK := after[key]
		var change string
		switch {
		case !aOK:
			change = "added"
		case !bOK:
			change = "removed"
		case a != b:
			change = "changed"
		default:
			continue
		}
		row := al.Inputs{"key": key, "change": change}
		data, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		total += len(data)
		if len(out) > 0 {
			total++
		}
		if total > zipMaxListing {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
