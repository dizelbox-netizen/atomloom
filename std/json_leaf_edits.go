package std

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonLeafDocumentBytes = 512 << 10
	jsonLeafPatchBytes    = 1 << 20
	jsonLeafMaxEdits      = 512
	jsonLeafMaxDepth      = 40
	jsonLeafPathBytes     = 4096
)

type jsonLeafState struct {
	present bool
	value   any
}

type jsonLeafEdit struct {
	path          []string
	before, after jsonLeafState
}

func registerJSONLeafEdits(r *al.Registry) error {
	if e := add(r, "json.diff_leaf_changes", al.Ports{"before": al.Object, "after": al.Object}, al.Records, jsonLeafDiff); e != nil {
		return e
	}
	return add(r, "json.apply_checked_changes", al.Ports{"document": al.Object, "changes": al.Records}, al.Object, jsonLeafApply)
}

func jsonLeafEncoded(v any, max int) ([]byte, error) {
	raw, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > max {
		return nil, al.Reject(al.Limit)
	}
	return raw, nil
}

func jsonLeafCheckDepth(v any, depth int) error {
	if depth > jsonLeafMaxDepth {
		return al.Reject(al.Limit)
	}
	switch value := v.(type) {
	case al.Inputs:
		for _, x := range value {
			if e := jsonLeafCheckDepth(x, depth+1); e != nil {
				return e
			}
		}
	case []any:
		for _, x := range value {
			if e := jsonLeafCheckDepth(x, depth+1); e != nil {
				return e
			}
		}
	}
	return nil
}

func jsonLeafCheckDocument(v al.Inputs) error {
	if _, e := jsonLeafEncoded(v, jsonLeafDocumentBytes); e != nil {
		return e
	}
	return jsonLeafCheckDepth(v, 1)
}

func jsonLeafCheckPath(path []string) error {
	if len(path) == 0 {
		return al.Reject(al.Invalid)
	}
	if len(path) > jsonLeafMaxDepth {
		return al.Reject(al.Limit)
	}
	var total int
	for _, key := range path {
		if len(key) > jsonLeafPathBytes-total {
			return al.Reject(al.Limit)
		}
		total += len(key)
	}
	return nil
}

func jsonLeafEqual(a, b jsonLeafState) bool {
	if a.present != b.present {
		return false
	}
	if !a.present {
		return true
	}
	// These are already normalized engine values. Preserve exact integers
	// and compare object key sets independent of map traversal order.
	return jsonLeafValueEqual(a.value, b.value)
}

func jsonLeafValueEqual(a, b any) bool {
	switch x := a.(type) {
	case al.Inputs:
		y, ok := b.(al.Inputs)
		return ok && maps.EqualFunc(x, y, jsonLeafValueEqual)
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, jsonLeafValueEqual)
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	default:
		return false
	}
}

func (s jsonLeafState) object() al.Inputs {
	out := al.Inputs{"present": s.present}
	if s.present {
		out["value"] = s.value
	}
	return out
}

type jsonLeafChanges struct {
	rows  []any
	bytes int
}

func (out *jsonLeafChanges) diff(before, after al.Inputs, path []string) error {
	keys := make(map[string]bool, len(before)+len(after))
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		a, aOK := before[k]
		b, bOK := after[k]
		next := append(path, k)
		aObj, aMap := a.(al.Inputs)
		bObj, bMap := b.(al.Inputs)
		if aMap && bMap {
			if e := out.diff(aObj, bObj, next); e != nil {
				return e
			}
			continue
		}
		from, to := jsonLeafState{aOK, a}, jsonLeafState{bOK, b}
		if jsonLeafEqual(from, to) {
			continue
		}
		if len(out.rows) == jsonLeafMaxEdits {
			return al.Reject(al.Limit)
		}
		if e := jsonLeafCheckPath(next); e != nil {
			return e
		}
		parts := make([]any, len(next))
		for i, key := range next {
			parts[i] = key
		}
		edit := al.Inputs{"path": parts, "before": from.object(), "after": to.object()}
		raw, e := jsonLeafEncoded(edit, jsonLeafPatchBytes)
		if e != nil {
			return e
		}
		out.bytes += len(raw)
		if len(out.rows) > 0 {
			out.bytes++
		}
		if out.bytes > jsonLeafPatchBytes {
			return al.Reject(al.Limit)
		}
		out.rows = append(out.rows, edit)
	}
	return nil
}

func jsonLeafDiff(in al.Inputs) (any, error) {
	a, b := in["before"].(al.Inputs), in["after"].(al.Inputs)
	for _, doc := range []al.Inputs{a, b} {
		if e := jsonLeafCheckDocument(doc); e != nil {
			return nil, e
		}
	}
	out := jsonLeafChanges{rows: make([]any, 0), bytes: 2}
	if e := out.diff(a, b, nil); e != nil {
		return nil, e
	}
	return out.rows, nil
}

func jsonLeafDecodeState(v any) (jsonLeafState, error) {
	m, ok := v.(al.Inputs)
	present, pOK := m["present"].(bool)
	value, vOK := m["value"]
	if !ok || !pOK || vOK != present || len(m) != 1 && !present || len(m) != 2 && present {
		return jsonLeafState{}, al.Reject(al.Invalid)
	}
	return jsonLeafState{present: present, value: value}, nil
}

func jsonLeafDecodeEdits(raw []any) ([]jsonLeafEdit, error) {
	if len(raw) > jsonLeafMaxEdits {
		return nil, al.Reject(al.Limit)
	}
	if _, e := jsonLeafEncoded(raw, jsonLeafPatchBytes); e != nil {
		return nil, e
	}
	edits := make([]jsonLeafEdit, 0, len(raw))
	for _, entry := range raw {
		row := entry.(al.Inputs)
		values, ok := row["path"].([]any)
		if len(row) != 3 || !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(values) > jsonLeafMaxDepth {
			return nil, al.Reject(al.Limit)
		}
		path := make([]string, 0, len(values))
		for _, part := range values {
			k, ok := part.(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			path = append(path, k)
		}
		if e := jsonLeafCheckPath(path); e != nil {
			return nil, e
		}
		from, e := jsonLeafDecodeState(row["before"])
		if e != nil {
			return nil, e
		}
		to, e := jsonLeafDecodeState(row["after"])
		if e != nil {
			return nil, e
		}
		if jsonLeafEqual(from, to) {
			return nil, al.Reject(al.Invalid)
		}
		edits = append(edits, jsonLeafEdit{path: path, before: from, after: to})
	}
	slices.SortFunc(edits, func(a, b jsonLeafEdit) int { return slices.Compare(a.path, b.path) })
	for i := 1; i < len(edits); i++ {
		a, b := edits[i-1].path, edits[i].path
		if len(a) <= len(b) && slices.Equal(a, b[:len(a)]) {
			return nil, al.Reject(al.Conflict)
		}
	}
	return edits, nil
}

func jsonLeafParent(node al.Inputs, path []string) (al.Inputs, string, error) {
	for _, key := range path[:len(path)-1] {
		child, ok := node[key].(al.Inputs)
		if !ok {
			return nil, "", al.Reject(al.Conflict)
		}
		node = child
	}
	return node, path[len(path)-1], nil
}

func jsonLeafCloneObjects(doc al.Inputs) al.Inputs {
	out := maps.Clone(doc)
	for k, v := range doc {
		if m, ok := v.(al.Inputs); ok {
			out[k] = jsonLeafCloneObjects(m)
		}
	}
	return out
}

func jsonLeafApply(in al.Inputs) (any, error) {
	doc := in["document"].(al.Inputs)
	if e := jsonLeafCheckDocument(doc); e != nil {
		return nil, e
	}
	edits, e := jsonLeafDecodeEdits(in["changes"].([]any))
	if e != nil {
		return nil, e
	}
	for _, edit := range edits {
		parent, last, e := jsonLeafParent(doc, edit.path)
		if e != nil {
			return nil, e
		}
		actual, present := parent[last]
		if !jsonLeafEqual(jsonLeafState{present, actual}, edit.before) {
			return nil, al.Reject(al.Conflict)
		}
	}
	// No original container can be changed. Arrays are opaque edit values,
	// never traversal targets. Ancestor overlap was rejected during decoding.
	out := jsonLeafCloneObjects(doc)
	for _, edit := range edits {
		parent, last, e := jsonLeafParent(out, edit.path)
		if e != nil {
			return nil, e
		}
		if edit.after.present {
			parent[last] = edit.after.value
		} else {
			delete(parent, last)
		}
	}
	if e = jsonLeafCheckDocument(out); e != nil {
		return nil, e
	}
	return out, nil
}
