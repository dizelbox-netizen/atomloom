package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	gitStatusBytes     = 256 << 10
	gitStatusOutput    = 512 << 10
	gitStatusRows      = 2048
	gitStatusPathBytes = 4096
)

func registerGitStatus(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "git.decode_status_v1_z", Version: "1.0.0",
		Inputs: al.Ports{"data": al.String}, Output: al.Records, Effect: al.Pure}, Apply: decodeGitStatusV1Z})
}

// This closed matrix follows the documented v1 short-status table, excluding
// unsupported field combinations rather than inferring their meaning.
func gitV1Kind(x, y byte) string {
	switch string([]byte{x, y}) {
	case "??":
		return "untracked"
	case "!!":
		return "ignored"
	case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
		return "unmerged"
	}
	switch {
	case (x == 'R' || x == 'C') && strings.ContainsRune(" MTD", rune(y)):
		if x == 'R' {
			return "rename"
		}
		return "copy"
	case x == ' ' && (y == 'R' || y == 'C'):
		if y == 'R' {
			return "rename"
		}
		return "copy"
	case x == 'D' && y == ' ':
		return "tracked"
	case strings.ContainsRune("MTA", rune(x)) && strings.ContainsRune(" MTD", rune(y)):
		return "tracked"
	case x == ' ' && strings.ContainsRune("AMTD", rune(y)):
		return "tracked"
	}
	return ""
}

func gitV1Path(raw []byte) (string, error) {
	if len(raw) > gitStatusPathBytes {
		return "", al.Reject(al.Limit)
	}
	if len(raw) == 0 || !utf8.Valid(raw) {
		return "", al.Reject(al.Invalid)
	}
	path := string(raw)
	for _, c := range path {
		if unicode.IsControl(c) && c != '\t' && c != '\r' && c != '\n' {
			return "", al.Reject(al.Invalid)
		}
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == "" || part == "." || part == ".." {
			return "", al.Reject(al.Invalid)
		}
	}
	return path, nil
}

func decodeGitStatusV1Z(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b64 := in["data"].(string)
	if len(b64) > base64.StdEncoding.EncodedLen(gitStatusBytes) {
		return nil, al.Reject(al.Limit)
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(b64)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != b64 {
		return nil, al.Reject(al.Invalid)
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
		if len(raw) < 4 || raw[2] != ' ' {
			return nil, al.Reject(al.Invalid)
		}
		x, y := raw[0], raw[1]
		kind := gitV1Kind(x, y)
		if kind == "" {
			return nil, al.Reject(al.Invalid)
		}
		field, rest, ok := bytes.Cut(raw[3:], []byte{0})
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		path, e := gitV1Path(field)
		if e != nil {
			return nil, e
		}
		raw = rest
		var original any
		if kind == "rename" || kind == "copy" {
			field, rest, ok = bytes.Cut(raw, []byte{0})
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			source, e := gitV1Path(field)
			if e != nil {
				return nil, e
			}
			if source == path {
				return nil, al.Reject(al.Invalid)
			}
			original = source
			raw = rest
		}
		tracked := kind == "tracked" || kind == "rename" || kind == "copy"
		row := al.Inputs{"path": path, "original_path": original, "kind": kind, "index": string(x), "worktree": string(y),
			"staged": tracked && x != ' ', "unstaged": tracked && y != ' '}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(wire)
		if len(out) > 0 {
			size++
		}
		if size > gitStatusOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
