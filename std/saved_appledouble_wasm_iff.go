package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedFormatsWave44(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_appledouble_entries", al.Ports{"data": al.String}, al.Records, savedWave44AppleRead},
		{"file.encode_appledouble_entries", al.Ports{"entries": al.Records}, al.String, savedWave44AppleWrite},
		{"file.decode_wasm_core_sections", al.Ports{"data": al.String}, al.Records, savedWave44WasmRead},
		{"file.encode_wasm_core_sections", al.Ports{"sections": al.Records}, al.String, savedWave44WasmWrite},
		{"file.decode_iff_form_chunks", al.Ports{"data": al.String}, al.Object, savedWave44IFFRead},
		{"file.encode_iff_form_chunks", al.Ports{"document": al.Object}, al.String, savedWave44IFFWrite},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: a.fn}); err != nil {
			return err
		}
	}
	return nil
}

func savedWave44AppleRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, err := savedLegacyWriterBytes(in["data"])
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	if len(b) < 26 || be.Uint32(b) != 0x00051607 || be.Uint32(b[4:]) != 0x00020000 || !bytes.Equal(b[8:24], make([]byte, 16)) {
		return nil, bad
	}
	n := int(be.Uint16(b[24:]))
	if n > 4096 {
		return nil, al.Reject(al.Limit)
	}
	if 26+12*n > len(b) {
		return nil, bad
	}
	cursor := 26 + 12*n
	seen := map[uint32]bool{}
	rows := []any{}
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := 26 + 12*i
		id, offset, size := be.Uint32(b[j:]), be.Uint32(b[j+4:]), be.Uint32(b[j+8:])
		// AppleDouble omits the data fork (ID 1), and 0 is reserved.
		if id < 2 || seen[id] || uint64(offset) != uint64(cursor) || uint64(size) > uint64(len(b)-cursor) {
			return nil, bad
		}
		seen[id] = true
		rows = append(rows, al.Inputs{"id": int64(id), "data_base64": base64.StdEncoding.EncodeToString(b[cursor : cursor+int(size)])})
		cursor += int(size)
	}
	if cursor != len(b) {
		return nil, bad
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave44AppleWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["entries"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	be := binary.BigEndian
	b := make([]byte, 26+12*len(rows))
	be.PutUint32(b, 0x00051607)
	be.PutUint32(b[4:], 0x00020000)
	be.PutUint16(b[24:], uint16(len(rows)))
	seen := map[int64]bool{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, bad
		}
		id, ok := m["id"].(int64)
		if !ok || id < 2 || id > 0xffffffff || seen[id] {
			return nil, bad
		}
		payload, err := savedLegacyWriterBytes(m["data_base64"])
		if err != nil {
			return nil, err
		}
		if len(payload) > savedLegacyWriterCap-len(b) {
			return nil, al.Reject(al.Limit)
		}
		seen[id] = true
		j := 26 + 12*i
		be.PutUint32(b[j:], uint32(id))
		be.PutUint32(b[j+4:], uint32(len(b)))
		be.PutUint32(b[j+8:], uint32(len(payload)))
		b = append(b, payload...)
	}
	return savedLegacyWriterEncoded(ctx, b)
}

var savedWave44WasmMagic = []byte{0, 'a', 's', 'm', 1, 0, 0, 0}

func savedWave44WasmRank(id byte) int {
	switch id {
	case 0:
		return 0
	case 12:
		return 10 // data count precedes code, and data follows code
	case 10:
		return 11
	case 11:
		return 12
	default:
		if id < 10 {
			return int(id)
		}
	}
	return -1
}
func savedWave44WasmULEB(b []byte) (uint32, int, bool) {
	var v uint32
	for i := 0; i < 5 && i < len(b); i++ {
		x := b[i]
		if i == 4 && x > 15 {
			return 0, 0, false
		}
		v |= uint32(x&127) << uint(7*i)
		if x&128 == 0 {
			if i > 0 && x == 0 {
				return 0, 0, false
			}
			return v, i + 1, true
		}
	}
	return 0, 0, false
}
func savedWave44WasmAppendULEB(b []byte, v uint32) []byte {
	for v >= 128 {
		b = append(b, byte(v&127)|128)
		v >>= 7
	}
	return append(b, byte(v))
}
func savedWave44WasmRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, err := savedLegacyWriterBytes(in["data"])
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(b, savedWave44WasmMagic) {
		return nil, bad
	}
	b = b[8:]
	last := 0
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		id := b[0]
		rank := savedWave44WasmRank(id)
		if rank < 0 || rank > 0 && rank <= last {
			return nil, bad
		}
		if rank > 0 {
			last = rank
		}
		size, n, ok := savedWave44WasmULEB(b[1:])
		if !ok || uint64(size) > uint64(len(b)-1-n) {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"id": int64(id), "data_base64": base64.StdEncoding.EncodeToString(b[1+n : 1+n+int(size)])})
		b = b[1+n+int(size):]
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave44WasmWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["sections"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	b := append([]byte{}, savedWave44WasmMagic...)
	last := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, bad
		}
		id, ok := m["id"].(int64)
		if !ok || id < 0 || id > 12 {
			return nil, bad
		}
		rank := savedWave44WasmRank(byte(id))
		if rank < 0 || rank > 0 && rank <= last {
			return nil, bad
		}
		if rank > 0 {
			last = rank
		}
		data, err := savedLegacyWriterBytes(m["data_base64"])
		if err != nil {
			return nil, err
		}
		head := savedWave44WasmAppendULEB([]byte{byte(id)}, uint32(len(data)))
		if len(head)+len(data) > savedLegacyWriterCap-len(b) {
			return nil, al.Reject(al.Limit)
		}
		b = append(b, head...)
		b = append(b, data...)
	}
	return savedLegacyWriterEncoded(ctx, b)
}

func savedWave44IFFCode(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if s[i] < 32 || s[i] > 126 {
			return false
		}
	}
	return true
}
func savedWave44IFFRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, err := savedLegacyWriterBytes(in["data"])
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	if len(b) < 12 || string(b[:4]) != "FORM" || uint64(be.Uint32(b[4:])) != uint64(len(b)-8) || !savedWave44IFFCode(string(b[8:12])) {
		return nil, bad
	}
	kind := string(b[8:12])
	b = b[12:]
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 8 || !savedWave44IFFCode(string(b[:4])) {
			return nil, bad
		}
		n := uint64(be.Uint32(b[4:]))
		padded := n + n%2
		if padded > uint64(len(b)-8) || n%2 != 0 && b[8+int(n)] != 0 {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"id": string(b[:4]), "data_base64": base64.StdEncoding.EncodeToString(b[8 : 8+int(n)])})
		b = b[8+int(padded):]
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"form_type": kind, "chunks": rows})
}
func savedWave44IFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	kind, ok := m["form_type"].(string)
	if !ok || !savedWave44IFFCode(kind) {
		return nil, bad
	}
	rows, ok := m["chunks"].([]any)
	if !ok {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	be := binary.BigEndian
	b := []byte("FORM\x00\x00\x00\x00" + kind)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		id, ok := row["id"].(string)
		if !ok || !savedWave44IFFCode(id) {
			return nil, bad
		}
		data, err := savedLegacyWriterBytes(row["data_base64"])
		if err != nil {
			return nil, err
		}
		if 8+len(data)+len(data)%2 > savedLegacyWriterCap-len(b) {
			return nil, al.Reject(al.Limit)
		}
		b = append(b, id...)
		b = be.AppendUint32(b, uint32(len(data)))
		b = append(b, data...)
		if len(data)%2 != 0 {
			b = append(b, 0)
		}
	}
	be.PutUint32(b[4:], uint32(len(b)-8))
	return savedLegacyWriterEncoded(ctx, b)
}
