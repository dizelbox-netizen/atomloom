package std

import (
	"context"
	"encoding/base64"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

type newcCreateEntry struct {
	path string
	mode uint32
	data []byte
}

func newcAlign(n int) int { return (n + 3) &^ 3 }

func newcRecordSize(name string, bytes int) int {
	return newcAlign(cpioHeaderSize+len(name)+1) + newcAlign(bytes)
}

func appendNewcRecord(dst []byte, inode uint32, entry newcCreateEntry) []byte {
	links := uint32(1)
	if entry.mode&cpioModeType == cpioModeDir {
		links = 2
	}
	fields := [13]uint32{inode, entry.mode, 0, 0, links, 0, uint32(len(entry.data)), 0, 0, 0, 0, uint32(len(entry.path) + 1), 0}
	header := [cpioHeaderSize]byte{}
	copy(header[:6], "070701")
	const hex = "0123456789abcdef"
	for i, v := range fields {
		for nibble := 7; nibble >= 0; nibble-- {
			header[6+i*8+nibble] = hex[v&15]
			v >>= 4
		}
	}
	var padding [3]byte
	dst = append(dst, header[:]...)
	dst = append(dst, entry.path...)
	dst = append(dst, 0)
	dst = append(dst, padding[:newcAlign(len(dst))-len(dst)]...)
	dst = append(dst, entry.data...)
	return append(dst, padding[:newcAlign(len(dst))-len(dst)]...)
}

func cpioNewcCreateBytes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["entries"].([]any)
	if len(raw) > cpioMaxEntries {
		return nil, al.Reject(al.Limit)
	}
	seen := make(map[string]bool, len(raw))
	entries := make([]newcCreateEntry, 0, len(raw))
	total := newcRecordSize(cpioTrailer, 0)
	enc := base64.StdEncoding.Strict()
	for _, item := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		name, nOK := row["path"].(string)
		kind, kOK := row["kind"].(string)
		wire, wOK := row["data"].(string)
		if len(row) != 3 || !nOK || !kOK || !wOK || name == cpioTrailer || strings.HasSuffix(name, "/") {
			return nil, al.Reject(al.Invalid)
		}
		if _, err := zipPath(name); err != nil {
			return nil, err
		}
		if _, ok := seen[name]; ok {
			return nil, al.Reject(al.Conflict)
		}
		var mode uint32
		switch kind {
		case "file":
			mode = cpioModeRegular | 0600
		case "directory":
			if wire != "" {
				return nil, al.Reject(al.Invalid)
			}
			mode = cpioModeDir | 0700
		default:
			return nil, al.Reject(al.Invalid)
		}
		seen[name] = kind == "file"
		if len(wire) > enc.EncodedLen(cpioMaxText) {
			return nil, al.Reject(al.Limit)
		}
		data, err := enc.DecodeString(wire)
		if err != nil || enc.EncodeToString(data) != wire {
			return nil, al.Reject(al.Invalid)
		}
		if len(data) > cpioMaxText {
			return nil, al.Reject(al.Limit)
		}
		total += newcRecordSize(name, len(data))
		if total > cpioMaxArchive {
			return nil, al.Reject(al.Limit)
		}
		entries = append(entries, newcCreateEntry{name, mode, data})
	}
	// The complete roster is now available; no implicit directory entries
	// are materialized. A regular-file ancestor is ambiguous in either order.
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i < len(entry.path); i++ {
			if entry.path[i] == '/' && seen[entry.path[:i]] {
				return nil, al.Reject(al.Conflict)
			}
		}
	}
	archive := make([]byte, 0, total)
	for i, entry := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		archive = appendNewcRecord(archive, uint32(i)+1, entry)
	}
	archive = appendNewcRecord(archive, 0, newcCreateEntry{path: cpioTrailer})
	wire := enc.EncodeToString(archive)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}
