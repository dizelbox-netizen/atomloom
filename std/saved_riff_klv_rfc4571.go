package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedFormatsWave45(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_riff_form_chunks", al.Ports{"data": al.String}, al.Object, savedWave45RIFFRead},
		{"file.encode_riff_form_chunks", al.Ports{"document": al.Object}, al.String, savedWave45RIFFWrite},
		{"file.decode_smpte_klv_triplets", al.Ports{"data": al.String}, al.Records, savedWave45KLVRead},
		{"file.encode_smpte_klv_triplets", al.Ports{"triplets": al.Records}, al.String, savedWave45KLVWrite},
		{"file.decode_rfc4571_frames", al.Ports{"data": al.String}, al.Records, savedWave45FramedRead},
		{"file.encode_rfc4571_frames", al.Ports{"frames": al.Records}, al.String, savedWave45FramedWrite},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: a.fn}); err != nil {
			return err
		}
	}
	return nil
}
func savedWave45RIFFCode(s string) bool {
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
func savedWave45RIFFRead(ctx context.Context, in al.Inputs) (any, error) {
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
	be := binary.LittleEndian
	if len(b) < 12 || string(b[:4]) != "RIFF" || uint64(be.Uint32(b[4:])) != uint64(len(b)-8) || !savedWave45RIFFCode(string(b[8:12])) {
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
		if len(b) < 8 || !savedWave45RIFFCode(string(b[:4])) {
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
func savedWave45RIFFWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	kind, ok := m["form_type"].(string)
	if !ok || !savedWave45RIFFCode(kind) {
		return nil, bad
	}
	rows, ok := m["chunks"].([]any)
	if !ok {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	be := binary.LittleEndian
	b := []byte("RIFF\x00\x00\x00\x00" + kind)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		id, ok := row["id"].(string)
		if !ok || !savedWave45RIFFCode(id) {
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

func savedWave45Key(b []byte) bool {
	return len(b) == 16 && b[0] == 6 && b[1] == 14 && b[2] == 43 && b[3] == 52
}

// Minimal definite BER lengths; four length octets are sufficient to represent
// all possible bounded saved payloads. Noncanonical long forms are refused.
func savedWave45BER(b []byte) (int, int, bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	if b[0] < 128 {
		return int(b[0]), 1, true
	}
	n := int(b[0] & 127)
	if n == 0 || n > 4 || n >= len(b) || b[1] == 0 {
		return 0, 0, false
	}
	var v uint64
	for _, x := range b[1 : 1+n] {
		v = v*256 + uint64(x)
	}
	if v < 128 || v > uint64(savedLegacyWriterCap) {
		return 0, 0, false
	}
	return int(v), 1 + n, true
}
func savedWave45AppendBER(b []byte, n int) []byte {
	if n < 128 {
		return append(b, byte(n))
	}
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(n))
	i := 0
	for buf[i] == 0 {
		i++
	}
	b = append(b, byte(128+4-i))
	return append(b, buf[i:]...)
}
func savedWave45KLVRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 17 || !savedWave45Key(b[:16]) {
			return nil, bad
		}
		n, h, ok := savedWave45BER(b[16:])
		if !ok || n > len(b)-16-h {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"key_hex": hex.EncodeToString(b[:16]), "data_base64": base64.StdEncoding.EncodeToString(b[16+h : 16+h+n])})
		b = b[16+h+n:]
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave45KLVWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["triplets"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	b := []byte{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		key, ok := row["key_hex"].(string)
		if !ok || len(key) != 32 {
			return nil, bad
		}
		k, e := hex.DecodeString(key)
		if e != nil || !savedWave45Key(k) || hex.EncodeToString(k) != key {
			return nil, bad
		}
		payload, e := savedLegacyWriterBytes(row["data_base64"])
		if e != nil {
			return nil, e
		}
		head := savedWave45AppendBER(k, len(payload))
		if len(head)+len(payload) > savedLegacyWriterCap-len(b) {
			return nil, al.Reject(al.Limit)
		}
		b = append(b, head...)
		b = append(b, payload...)
	}
	return savedLegacyWriterEncoded(ctx, b)
}
func savedWave45FramedRead(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedLegacyWriterBytes(in["data"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 2 {
			return nil, bad
		}
		n := int(binary.BigEndian.Uint16(b))
		if n > len(b)-2 {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"data_base64": base64.StdEncoding.EncodeToString(b[2 : 2+n])})
		b = b[2+n:]
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave45FramedWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["frames"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	b := []byte{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 1 {
			return nil, bad
		}
		payload, e := savedLegacyWriterBytes(row["data_base64"])
		if e != nil {
			return nil, e
		}
		if len(payload) > 65535 || 2+len(payload) > savedLegacyWriterCap-len(b) {
			return nil, al.Reject(al.Limit)
		}
		b = binary.BigEndian.AppendUint16(b, uint16(len(payload)))
		b = append(b, payload...)
	}
	return savedLegacyWriterEncoded(ctx, b)
}
