package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerGitNumstat(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "git.decode_numstat_z", Version: "1.0.0",
		Inputs: al.Ports{"data": al.String}, Output: al.Records, Effect: al.Pure}, Apply: decodeGitNumstatZ})
}

func gitNumstatCount(raw []byte) (int64, error) {
	if len(raw) == 0 || (len(raw) > 1 && raw[0] == '0') {
		return 0, al.Reject(al.Invalid)
	}
	for _, b := range raw {
		if b < '0' || b > '9' {
			return 0, al.Reject(al.Invalid)
		}
	}
	count, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return 0, al.Reject(al.Limit)
	}
	return count, nil
}

func decodeGitNumstatZ(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text := in["data"].(string)
	if len(text) > base64.StdEncoding.EncodedLen(gitStatusBytes) {
		return nil, al.Reject(al.Limit)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(text)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != text {
		return bad()
	}
	if len(raw) > gitStatusBytes {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	size := 2
	for len(raw) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= gitStatusRows {
			return nil, al.Reject(al.Limit)
		}
		first, rest, ok := bytes.Cut(raw, []byte{'\t'})
		if !ok {
			return bad()
		}
		second, rest, ok := bytes.Cut(rest, []byte{'\t'})
		if !ok {
			return bad()
		}
		bin := len(first) == 1 && first[0] == '-'
		if bin != (len(second) == 1 && second[0] == '-') {
			return bad()
		}
		var added, deleted any
		if !bin {
			a, err := gitNumstatCount(first)
			if err != nil {
				return nil, err
			}
			d, err := gitNumstatCount(second)
			if err != nil {
				return nil, err
			}
			added, deleted = a, d
		}
		target, rest, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			return bad()
		}
		var original any
		if len(target) == 0 {
			// Paired-path numstat is NUL sentinel, old path, then new
			// path. The transcript does not say whether Git copied or moved it.
			old, tail, found := bytes.Cut(rest, []byte{0})
			if !found {
				return bad()
			}
			p, err := gitV1Path(old)
			if err != nil {
				return nil, err
			}
			original = p
			target, rest, ok = bytes.Cut(tail, []byte{0})
			if !ok || bytes.Equal(old, target) {
				return bad()
			}
		}
		path, err := gitV1Path(target)
		if err != nil {
			return nil, err
		}
		row := al.Inputs{"path": path, "original_path": original, "binary": bin, "added_lines": added, "deleted_lines": deleted}
		wire, err := json.Marshal(row)
		if err != nil {
			return bad()
		}
		size += len(wire)
		if len(out) > 0 {
			size++
		}
		if size > gitStatusOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
		raw = rest
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
