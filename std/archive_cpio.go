package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	cpioMaxArchive  = 1 << 20
	cpioMaxText     = 256 << 10
	cpioMaxEntries  = 1024
	cpioHeaderSize  = 110
	cpioTrailer     = "TRAILER!!!"
	cpioModeType    = 0170000
	cpioModeRegular = 0100000
	cpioModeDir     = 0040000
)

func registerCPIONewc(r *al.Registry) error {
	paths := al.Ports{"data": al.String, "path": al.String}
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		run   func(context.Context, al.Inputs) (any, error)
	}{
		{"archive.cpio_newc_read_text", paths, al.String, func(ctx context.Context, in al.Inputs) (any, error) {
			return cpioNewcReadText(ctx, in["data"].(string), in["path"].(string))
		}},
		{"archive.cpio_newc_read_bytes", paths, al.String, cpioNewcReadBytes},
		{"archive.cpio_newc_create_bytes", al.Ports{"entries": al.Records}, al.String, cpioNewcCreateBytes},
		{"archive.cpio_newc_list", al.Ports{"data": al.String}, al.Records, cpioNewcList},
	} {
		if err := r.Register(al.Func{
			Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.kind, Effect: al.Pure},
			Apply:      op.run,
		}); err != nil {
			return err
		}
	}
	return nil
}

func cpioNewcList(ctx context.Context, in al.Inputs) (any, error) {
	rows := []any{}
	size := 2
	err := cpioNewcScan(ctx, in["data"].(string), func(name, kind string, payload []byte) error {
		row := al.Inputs{"path": name, "kind": kind, "bytes": int64(len(payload))}
		b, err := json.Marshal(row)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		if len(rows) != 0 {
			size++
		}
		size += len(b)
		if size > 512<<10 {
			return al.Reject(al.Limit)
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func cpioNewcReadBytes(ctx context.Context, in al.Inputs) (any, error) {
	member, err := cpioNewcReadMember(ctx, in["data"].(string), in["path"].(string))
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.EncodeToString(member), nil
}

func cpioNewcReadText(ctx context.Context, data, path string) (any, error) {
	member, err := cpioNewcReadMember(ctx, data, path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(member) {
		return nil, al.Reject(al.Invalid)
	}
	return string(member), nil
}

func cpioNewcReadMember(ctx context.Context, data, path string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, err := zipPath(path); err != nil {
		return nil, err
	}
	if path == cpioTrailer || strings.HasSuffix(path, "/") {
		return nil, al.Reject(al.Invalid)
	}
	var selected []byte
	found := false
	err := cpioNewcScan(ctx, data, func(name, kind string, payload []byte) error {
		if path != name {
			return nil
		}
		if kind != "file" {
			return al.Reject(al.Invalid)
		}
		selected, found = payload, true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, al.Reject(al.Unavailable)
	}
	if len(selected) > cpioMaxText {
		return nil, al.Reject(al.Limit)
	}
	return selected, nil
}

func cpioNewcScan(ctx context.Context, data string, visit func(name, kind string, payload []byte) error) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	enc := base64.StdEncoding.Strict()
	if len(data) > enc.EncodedLen(cpioMaxArchive) {
		return al.Reject(al.Limit)
	}
	raw, err := enc.DecodeString(data)
	if err != nil || enc.EncodeToString(raw) != data {
		return al.Reject(al.Invalid)
	}
	if len(raw) > cpioMaxArchive {
		return al.Reject(al.Limit)
	}
	seen := make(map[string]bool)
	for at := 0; ; {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(raw)-at < cpioHeaderSize || string(raw[at:at+6]) != "070701" {
			return al.Reject(al.Invalid)
		}
		var fields [13]uint64
		for i := range fields {
			begin := at + 6 + 8*i
			v, err := strconv.ParseUint(string(raw[begin:begin+8]), 16, 32)
			if err != nil {
				return al.Reject(al.Invalid)
			}
			fields[i] = v
		}
		// Parse every fixed-width field before looking at path or payload.
		mode, nlink, size, namesize := fields[1], fields[4], fields[6], fields[11]
		if namesize < 2 || fields[12] != 0 {
			return al.Reject(al.Invalid)
		}
		if namesize > uint64(zipMaxName+1) {
			return al.Reject(al.Limit)
		}
		start := at + cpioHeaderSize
		if namesize > uint64(len(raw)-start) {
			return al.Reject(al.Invalid)
		}
		endName := start + int(namesize)
		if raw[endName-1] != 0 || bytes.IndexByte(raw[start:endName-1], 0) >= 0 {
			return al.Reject(al.Invalid)
		}
		name := string(raw[start : endName-1])
		at, err = cpioAlignZero(raw, endName)
		if err != nil {
			return err
		}
		if name == cpioTrailer {
			if size != 0 || !cpioZeros(raw[at:]) {
				return al.Reject(al.Invalid)
			}
			return nil
		}
		if len(seen) == cpioMaxEntries {
			return al.Reject(al.Limit)
		}
		key, err := zipPath(name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, "/") || mode > 0177777 || nlink == 0 {
			return al.Reject(al.Invalid)
		}
		if seen[key] {
			return al.Reject(al.Conflict)
		}
		seen[key] = true
		switch mode & cpioModeType {
		case cpioModeRegular:
			if nlink != 1 {
				return al.Reject(al.Invalid)
			}
		case cpioModeDir:
			if size != 0 {
				return al.Reject(al.Invalid)
			}
		default:
			return al.Reject(al.Invalid)
		}
		if size > uint64(len(raw)-at) {
			return al.Reject(al.Invalid)
		}
		endData := at + int(size)
		kind := "file"
		if mode&cpioModeType == cpioModeDir {
			kind = "directory"
		}
		if err := visit(name, kind, raw[at:endData]); err != nil {
			return err
		}

		at, err = cpioAlignZero(raw, endData)
		if err != nil {
			return err
		}
	}
}

func cpioAlignZero(b []byte, at int) (int, error) {
	next := (at + 3) &^ 3
	if next > len(b) || !cpioZeros(b[at:next]) {
		return 0, al.Reject(al.Invalid)
	}
	return next, nil
}

func cpioZeros(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}
