package std

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sequenceMaxItems = 4096
	sequenceMaxBytes = 1 << 20
)

type arraySequencePatch struct {
	index          int
	remove, insert []any
	before, after  string
}

func registerArraySequence(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  handler
	}{
		{"array.splice_diff", al.Ports{"before": al.Array, "after": al.Array}, al.Object, arraySequenceDiff},
		{"array.splice_apply", al.Ports{"base": al.Array, "patch": al.Object}, al.Array, arraySequenceApply},
		{"array.splice_invert", al.Ports{"patch": al.Object}, al.Object, arraySequenceInvert},
	} {
		if e := add(r, op.name, op.in, op.out, op.run); e != nil {
			return e
		}
	}
	return nil
}

func arraySequenceBytes(value any) ([]byte, error) {
	raw, e := json.Marshal(value)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > sequenceMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	return raw, nil
}

func arraySequenceFingerprint(v []any) (string, error) {
	if len(v) > sequenceMaxItems {
		return "", al.Reject(al.Limit)
	}
	raw, e := arraySequenceBytes(v)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func arraySequenceDigest(s string) bool {
	raw, e := hex.DecodeString(s)
	return e == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == s
}

func arraySequenceDecode(raw al.Inputs) (arraySequencePatch, error) {
	var p arraySequencePatch
	i, iOK := raw["index"].(int64)
	remove, removeOK := raw["remove"].([]any)
	insert, insertOK := raw["insert"].([]any)
	before, beforeOK := raw["before_sha256"].(string)
	after, afterOK := raw["after_sha256"].(string)
	if len(raw) != 5 || !iOK || i < 0 || !removeOK || !insertOK || !beforeOK || !afterOK {
		return p, al.Reject(al.Invalid)
	}
	if i > sequenceMaxItems || len(remove) > sequenceMaxItems-int(i) || len(insert) > sequenceMaxItems-int(i) {
		return p, al.Reject(al.Limit)
	}
	if len(before) != 64 || len(after) != 64 || !arraySequenceDigest(before) || !arraySequenceDigest(after) {
		return p, al.Reject(al.Invalid)
	}
	if _, e := arraySequenceBytes(raw); e != nil {
		return p, e
	}
	return arraySequencePatch{index: int(i), remove: remove, insert: insert, before: before, after: after}, nil
}

func (p arraySequencePatch) object() (any, error) {
	obj := al.Inputs{"index": int64(p.index), "remove": p.remove, "insert": p.insert, "before_sha256": p.before, "after_sha256": p.after}
	if _, e := arraySequenceBytes(obj); e != nil {
		return nil, e
	}
	return obj, nil
}

func arraySequenceDiff(in al.Inputs) (any, error) {
	before, after := in["before"].([]any), in["after"].([]any)
	b, e := arraySequenceFingerprint(before)
	if e != nil {
		return nil, e
	}
	a, e := arraySequenceFingerprint(after)
	if e != nil {
		return nil, e
	}
	prefix := 0
	for prefix < min(len(before), len(after)) && reflect.DeepEqual(before[prefix], after[prefix]) {
		prefix++
	}
	suffix := 0
	for suffix < min(len(before), len(after))-prefix && reflect.DeepEqual(before[len(before)-1-suffix], after[len(after)-1-suffix]) {
		suffix++
	}
	return (arraySequencePatch{index: prefix, remove: append([]any{}, before[prefix:len(before)-suffix]...), insert: append([]any{}, after[prefix:len(after)-suffix]...), before: b, after: a}).object()
}

func arraySequenceApply(in al.Inputs) (any, error) {
	b := in["base"].([]any)
	p, e := arraySequenceDecode(in["patch"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	bHash, e := arraySequenceFingerprint(b)
	if e != nil {
		return nil, e
	}
	if bHash != p.before || p.index > len(b) || p.index+len(p.remove) > len(b) || !slices.EqualFunc(b[p.index:p.index+len(p.remove)], p.remove, reflect.DeepEqual) {
		return nil, al.Reject(al.Conflict)
	}
	n := len(b) - len(p.remove) + len(p.insert)
	if n > sequenceMaxItems {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, n)
	out = append(out, b[:p.index]...)
	out = append(out, p.insert...)
	out = append(out, b[p.index+len(p.remove):]...)
	aHash, e := arraySequenceFingerprint(out)
	if e != nil {
		return nil, e
	}
	if aHash != p.after {
		return nil, al.Reject(al.Conflict)
	}
	return out, nil
}

func arraySequenceInvert(in al.Inputs) (any, error) {
	p, e := arraySequenceDecode(in["patch"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	p.before, p.after = p.after, p.before
	p.remove, p.insert = p.insert, p.remove
	return p.object()
}
