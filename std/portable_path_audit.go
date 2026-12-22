package std

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	portablePathRowCap     = 256
	portablePathByteCap    = 240
	portablePathPartCap    = 64
	portablePathDepthCap   = 16
	portablePathWitnessCap = 64
)

func registerPortablePathAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "quality.audit_portable_paths", Version: "1.0.0",
			Inputs: al.Ports{"entries": al.Records, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditPortablePaths,
	})
}

type portablePathEntry struct {
	parts, folded []string
	file          bool
}

// The profile deliberately accepts a conservative ASCII subset, not all legal
// filesystem paths. Nothing is canonicalized for use or looked up on disk.
func parsePortablePathEntry(row al.Inputs) (portablePathEntry, error) {
	path, p := row["path"].(string)
	kind, k := row["kind"].(string)
	if len(row) != 2 || !p || !k || path == "" || (kind != "file" && kind != "directory") {
		return portablePathEntry{}, al.Reject(al.Invalid)
	}
	if len(path) > portablePathByteCap {
		return portablePathEntry{}, al.Reject(al.Limit)
	}
	parts := strings.Split(path, "/")
	if len(parts) > portablePathDepthCap {
		return portablePathEntry{}, al.Reject(al.Limit)
	}
	folded := make([]string, len(parts))
	for n, part := range parts {
		if len(part) > portablePathPartCap {
			return portablePathEntry{}, al.Reject(al.Limit)
		}
		if part == "" || part[0] == '.' || strings.HasSuffix(part, ".") {
			return portablePathEntry{}, al.Reject(al.Invalid)
		}
		for i := range len(part) {
			c := part[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
				return portablePathEntry{}, al.Reject(al.Invalid)
			}
		}
		folded[n] = strings.ToLower(part)
		stem, _, _ := strings.Cut(folded[n], ".")
		switch stem {
		case "con", "prn", "aux", "nul":
			return portablePathEntry{}, al.Reject(al.Invalid)
		}
		if len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '0' && stem[3] <= '9' {
			return portablePathEntry{}, al.Reject(al.Invalid)
		}
	}
	return portablePathEntry{parts: parts, folded: folded, file: kind == "file"}, nil
}

func auditPortablePaths(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["entries"].([]any)
	limit := in["witness_limit"].(int64)
	if len(raw) > portablePathRowCap || limit > portablePathWitnessCap {
		return nil, al.Reject(al.Limit)
	}
	if limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	entries := make([]portablePathEntry, 0, len(raw))
	for _, value := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, err := parsePortablePathEntry(value.(al.Inputs))
		if err != nil {
			return nil, err
		}
		entries = append(entries, row)
	}

	var duplicates, aliases, ancestors int64
	witnesses := make([]any, 0, int(limit))
	addWitness := func(first, second int, status string) {
		if int64(len(witnesses)) < limit {
			witnesses = append(witnesses, al.Inputs{"first": int64(first + 1), "second": int64(second + 1), "status": status})
		}
	}
	// Second ordinal, first ordinal, then duplicate/case/ancestor. Case aliases
	// apply only to common prefixes, never like-named directories under different parents.
	for j, b := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i < j; i++ {
			a := entries[i]
			common := min(len(a.parts), len(b.parts))
			samePrefix, alias := true, false
			for n := range common {
				if a.folded[n] != b.folded[n] {
					samePrefix = false
					break
				}
				alias = alias || a.parts[n] != b.parts[n]
			}
			if samePrefix && !alias && len(a.parts) == len(b.parts) {
				duplicates++
				addWitness(i, j, "duplicate_path")
			}
			if alias {
				aliases++
				addWitness(i, j, "case_alias")
			}
			if samePrefix && (len(a.parts) < len(b.parts) && a.file || len(b.parts) < len(a.parts) && b.file) {
				ancestors++
				addWitness(i, j, "file_ancestor")
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"entries": int64(len(entries)), "duplicate_pairs": duplicates, "case_alias_pairs": aliases,
		"file_ancestor_pairs": ancestors, "truncated": duplicates+aliases+ancestors > limit, "witnesses": witnesses}, nil
}
