package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"hash/crc32"
	"math/bits"
	"strings"
	"unicode/utf8"
)

func registerSavedTFRecordGLBAvro(r *al.Registry) error {
	for _, p := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_tfrecord_frames", al.Ports{"data": al.String}, al.Records, savedTFRecordRead},
		{"file.encode_tfrecord_frames", al.Ports{"records": al.Records}, al.String, savedTFRecordWrite},
		{"file.decode_glb_chunks", al.Ports{"data": al.String}, al.Object, savedGLBRead},
		{"file.encode_glb_chunks", al.Ports{"document": al.Object}, al.String, savedGLBWrite},
		{"file.decode_avro_object_container_blocks", al.Ports{"data": al.String}, al.Object, savedAvroOCFRead},
		{"file.encode_avro_object_container_blocks", al.Ports{"document": al.Object}, al.String, savedAvroOCFWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: p.name, Version: "1.0.0", Inputs: p.ports, Output: p.out, Effect: al.Pure}, Apply: p.fn}); e != nil {
			return e
		}
	}
	return nil
}

var savedTFRecordCRC = crc32.MakeTable(crc32.Castagnoli)

func savedTFRecordMasked(data []byte) uint32 {
	return bits.RotateLeft32(crc32.Checksum(data, savedTFRecordCRC), -15) + 0xa282ead8
}
func savedTFRecordRead(ctx context.Context, in al.Inputs) (any, error) {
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
	le := binary.LittleEndian
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 16 {
			return nil, bad
		}
		n := le.Uint64(b)
		if n > uint64(len(b)-16) || le.Uint32(b[8:]) != savedTFRecordMasked(b[:8]) {
			return nil, bad
		}
		payload := b[12 : 12+int(n)]
		if le.Uint32(b[12+int(n):]) != savedTFRecordMasked(payload) {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"data_base64": base64.StdEncoding.EncodeToString(payload)})
		b = b[16+int(n):]
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedTFRecordWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["records"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	b := []byte{}
	le := binary.LittleEndian
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != 1 {
			return nil, bad
		}
		payload, e := savedLegacyWriterBytes(m["data_base64"])
		if e != nil {
			return nil, e
		}
		if len(b)+16+len(payload) > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
		var head [8]byte
		le.PutUint64(head[:], uint64(len(payload)))
		b = append(b, head[:]...)
		b = le.AppendUint32(b, savedTFRecordMasked(head[:]))
		b = append(b, payload...)
		b = le.AppendUint32(b, savedTFRecordMasked(payload))
	}
	return savedLegacyWriterEncoded(ctx, b)
}
func savedGLBJSON(s string) bool {
	if len(s) == 0 || len(s)%4 != 0 || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') || s[0] != '{' || !strings.HasSuffix(strings.TrimRight(s, " "), "}") {
		return false
	}
	return json.Valid([]byte(s))
}
func savedGLBRead(ctx context.Context, in al.Inputs) (any, error) {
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
	le := binary.LittleEndian
	if len(b) < 20 || string(b[:4]) != "glTF" || le.Uint32(b[4:]) != 2 || le.Uint32(b[8:]) != uint32(len(b)) {
		return nil, bad
	}
	n := uint64(le.Uint32(b[12:]))
	if n > uint64(len(b)-20) || string(b[16:20]) != "JSON" {
		return nil, bad
	}
	text := string(b[20 : 20+int(n)])
	if !savedGLBJSON(text) {
		return nil, bad
	}
	b = b[20+int(n):]
	var bin any
	if len(b) > 0 {
		if len(b) < 8 || string(b[4:8]) != "BIN\x00" || le.Uint32(b) != uint32(len(b)-8) || (len(b)-8)%4 != 0 || len(b) == 8 {
			return nil, bad
		}
		bin = base64.StdEncoding.EncodeToString(b[8:])
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"json_chunk": text, "bin_base64": bin})
}
func savedGLBWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 2 {
		return nil, bad
	}
	text, tok := m["json_chunk"].(string)
	raw, rok := m["bin_base64"]
	if !tok || !rok || len(text) > savedLegacyWriterCap || !savedGLBJSON(text) {
		return nil, bad
	}
	var bin []byte
	if raw != nil {
		var e error
		bin, e = savedLegacyWriterBytes(raw)
		if e != nil {
			return nil, e
		}
		if len(bin) == 0 || len(bin)%4 != 0 {
			return nil, bad
		}
	}
	size := 20 + len(text)
	if bin != nil {
		size += 8 + len(bin)
	}
	if size > savedLegacyWriterCap {
		return nil, al.Reject(al.Limit)
	}
	le := binary.LittleEndian
	b := []byte("glTF")
	b = le.AppendUint32(b, 2)
	b = le.AppendUint32(b, uint32(size))
	b = le.AppendUint32(b, uint32(len(text)))
	b = append(b, "JSON"...)
	b = append(b, text...)
	if bin != nil {
		b = le.AppendUint32(b, uint32(len(bin)))
		b = append(b, "BIN\x00"...)
		b = append(b, bin...)
	}
	return savedLegacyWriterEncoded(ctx, b)
}

// Canonical Avro long is unsigned LEB128 over signed ZigZag.
func savedOCFLong(b *[]byte) (int64, bool) {
	raw := *b
	var u uint64
	for i := 0; i < 10 && i < len(raw); i++ {
		v := raw[i]
		if i == 9 && v > 1 {
			return 0, false
		}
		u |= uint64(v&127) << uint(7*i)
		if v < 128 {
			if i > 0 && v == 0 {
				return 0, false
			}
			*b = raw[i+1:]
			return int64(u>>1) ^ -int64(u&1), true
		}
	}
	return 0, false
}
func savedOCFBytes(b *[]byte) ([]byte, bool) {
	n, ok := savedOCFLong(b)
	if !ok || n < 0 || n > int64(len(*b)) {
		return nil, false
	}
	v := (*b)[:n]
	*b = (*b)[n:]
	return v, true
}
func savedOCFPutLong(b []byte, n int64) []byte {
	return binary.AppendUvarint(b, uint64(n<<1)^uint64(n>>63))
}
func savedOCFPutBytes(b, p []byte) []byte {
	b = savedOCFPutLong(b, int64(len(p)))
	return append(b, p...)
}
func savedOCFSchema(s string) bool {
	return len(s) > 0 && len(s) <= 65536 && utf8.ValidString(s) && !strings.ContainsRune(s, '\uFFFD') && json.Valid([]byte(s))
}
func savedAvroOCFRead(ctx context.Context, in al.Inputs) (any, error) {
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
	if len(b) < 4 || string(b[:4]) != "Obj\x01" {
		return nil, bad
	}
	b = b[4:]
	n, ok := savedOCFLong(&b)
	if !ok || n < 1 || n > 2 {
		return nil, bad
	}
	var schema string
	codec := false
	for i := int64(0); i < n; i++ {
		k, kok := savedOCFBytes(&b)
		v, vok := savedOCFBytes(&b)
		if !kok || !vok {
			return nil, bad
		}
		switch string(k) {
		case "avro.schema":
			if schema != "" || !savedOCFSchema(string(v)) {
				return nil, bad
			}
			schema = string(v)
		case "avro.codec":
			if codec || string(v) != "null" {
				return nil, bad
			}
			codec = true
		default:
			return nil, bad
		}
	}
	term, ok := savedOCFLong(&b)
	if !ok || term != 0 || schema == "" || len(b) < 16 {
		return nil, bad
	}
	sync := b[:16]
	b = b[16:]
	blocks := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(blocks) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		count, ok := savedOCFLong(&b)
		payload, pok := savedOCFBytes(&b)
		if !ok || !pok || count < 1 || count > 1000000 || len(b) < 16 || !bytes.Equal(b[:16], sync) {
			return nil, bad
		}
		b = b[16:]
		blocks = append(blocks, al.Inputs{"count": count, "data_base64": base64.StdEncoding.EncodeToString(payload)})
	}
	return savedLegacyWriterOut(ctx, al.Inputs{"schema_json": schema, "codec_declared": codec, "sync_base64": base64.StdEncoding.EncodeToString(sync), "blocks": blocks})
}
func savedAvroOCFWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	m, ok := in["document"].(al.Inputs)
	if !ok || len(in) != 1 || len(m) != 4 {
		return nil, bad
	}
	schema, sok := m["schema_json"].(string)
	codec, cok := m["codec_declared"].(bool)
	blocks, bok := m["blocks"].([]any)
	if !sok || !cok || !bok || !savedOCFSchema(schema) {
		return nil, bad
	}
	if len(blocks) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	sync, e := savedLegacyWriterBytes(m["sync_base64"])
	if e != nil {
		return nil, e
	}
	if len(sync) != 16 {
		return nil, bad
	}
	b := []byte("Obj\x01")
	n := int64(1)
	if codec {
		n++
	}
	b = savedOCFPutLong(b, n)
	b = savedOCFPutBytes(b, []byte("avro.schema"))
	b = savedOCFPutBytes(b, []byte(schema))
	if codec {
		b = savedOCFPutBytes(b, []byte("avro.codec"))
		b = savedOCFPutBytes(b, []byte("null"))
	}
	b = append(b, 0)
	b = append(b, sync...)
	for _, raw := range blocks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, bad
		}
		count, cok := row["count"].(int64)
		if !cok || count < 1 || count > 1000000 {
			return nil, bad
		}
		payload, e := savedLegacyWriterBytes(row["data_base64"])
		if e != nil {
			return nil, e
		}
		if len(b)+len(payload)+16 > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
		b = savedOCFPutLong(b, count)
		b = savedOCFPutBytes(b, payload)
		b = append(b, sync...)
		if len(b) > savedLegacyWriterCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedLegacyWriterEncoded(ctx, b)
}
