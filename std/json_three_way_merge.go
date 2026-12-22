package std

import (
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerJSONThreeWayMerge(r *al.Registry) error {
	return add(r, "json.merge_three_way", al.Ports{"base": al.Object, "left": al.Object, "right": al.Object}, al.Object, jsonThreeWayMerge)
}

func jsonMergeBranch(base, branch al.Inputs) (jsonLeafChanges, error) {
	delta := jsonLeafChanges{rows: []any{}, bytes: 2}
	err := delta.diff(base, branch, nil)
	return delta, err
}

func jsonMergePrefix(prefix, path []string) bool {
	return len(prefix) <= len(path) && slices.Equal(prefix, path[:len(prefix)])
}

func jsonThreeWayMerge(in al.Inputs) (any, error) {
	base, left, right := in["base"].(al.Inputs), in["left"].(al.Inputs), in["right"].(al.Inputs)
	for _, doc := range []al.Inputs{base, left, right} {
		if err := jsonLeafCheckDocument(doc); err != nil {
			return nil, err
		}
	}
	l, err := jsonMergeBranch(base, left)
	if err != nil {
		return nil, err
	}
	r, err := jsonMergeBranch(base, right)
	if err != nil {
		return nil, err
	}
	// Each side's generated edits are internally disjoint and bounded to 512.
	// Path slices borrow immutable edit storage. Equal destinations deduplicate.
	duplicate := make([]bool, len(r.rows))
	conflicts := make(map[string][]any)
	rightPaths := make([][]string, len(r.rows))
	for i, row := range r.rows {
		rightPaths[i] = jsonMergePath(row.(al.Inputs)["path"].([]any))
	}
	for _, lraw := range l.rows {
		lrow := lraw.(al.Inputs)
		lp := lrow["path"].([]any)
		lpath := jsonMergePath(lp)
		for i, rraw := range r.rows {
			rrow := rraw.(al.Inputs)
			rp := rrow["path"].([]any)
			rpath := rightPaths[i]
			var path []any
			switch {
			case slices.Equal(lpath, rpath):
				if jsonLeafValueEqual(lrow["after"], rrow["after"]) {
					duplicate[i] = true
					continue
				}
				path = lp
			case jsonMergePrefix(lpath, rpath):
				path = lp
			case jsonMergePrefix(rpath, lpath):
				path = rp
			default:
				continue
			}
			key, err := jsonLeafEncoded(path, 256<<10)
			if err != nil {
				return nil, err
			}
			conflicts[string(key)] = path
			if len(conflicts) > jsonLeafMaxEdits {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	if len(conflicts) != 0 {
		paths := make([][]any, 0, len(conflicts))
		for _, path := range conflicts {
			paths = append(paths, path)
		}
		slices.SortFunc(paths, func(a, b []any) int { return slices.Compare(jsonMergePath(a), jsonMergePath(b)) })
		out := make([]any, len(paths))
		for i, path := range paths {
			out[i] = path
		}
		report := al.Inputs{"status": "conflict", "paths": out}
		if _, err := jsonLeafEncoded(report, 256<<10); err != nil {
			return nil, err
		}
		return report, nil
	}
	edits := l.rows
	for i, edit := range r.rows {
		if !duplicate[i] {
			if len(edits) == jsonLeafMaxEdits {
				return nil, al.Reject(al.Limit)
			}
			edits = append(edits, edit)
		}
	}
	doc, err := jsonLeafApply(al.Inputs{"document": base, "changes": edits})
	if err != nil {
		return nil, err
	}
	return al.Inputs{"status": "merged", "document": doc}, nil
}

func jsonMergePath(parts []any) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.(string)
	}
	return out
}
