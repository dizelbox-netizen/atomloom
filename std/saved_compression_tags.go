package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"unicode/utf8"
)

const savedCompressionTagCap = 256 << 10
const savedSnappyEncodedCap = savedCompressionTagCap + savedCompressionTagCap/4 + 32
const savedPackBitsEncodedCap = savedCompressionTagCap + savedCompressionTagCap/128 + 32

func registerSavedCompressionTags(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.snappy_block_decode_bytes", al.Ports{"bytes_base64": al.String}, al.String, savedSnappyRead},
		{"encoding.snappy_block_encode_bytes", al.Ports{"bytes_base64": al.String}, al.String, savedSnappyWrite},
		{"encoding.packbits_decode_bytes", al.Ports{"bytes_base64": al.String, "expected_size": al.Int}, al.String, savedPackBitsRead},
		{"encoding.packbits_encode_bytes", al.Ports{"bytes_base64": al.String}, al.String, savedPackBitsWrite},
		{"file.decode_id3v1_tag", al.Ports{"bytes_base64": al.String}, al.Object, savedID3v1Read},
		{"file.encode_id3v1_tag", al.Ports{"tag": al.Object}, al.String, savedID3v1Write},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedCompressionTagBytes(v any, cap int) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(cap) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > cap {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedCompressionTagOut(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func savedSnappyRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedCompressionTagBytes(in["bytes_base64"], savedSnappyEncodedCap)
	if e != nil {
		return nil, e
	}
	n, k := binary.Uvarint(b)
	if k <= 0 || k > 5 || k != len(binary.AppendUvarint(nil, n)) {
		return nil, bad
	}
	if n > savedCompressionTagCap {
		return nil, al.Reject(al.Limit)
	}
	b = b[k:]
	out := make([]byte, 0, n)
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tag := b[0]
		b = b[1:]
		if uint64(len(out)) == n {
			return nil, bad
		}
		kind := tag & 3
		if kind == 0 {
			length := uint64(tag >> 2)
			if length >= 60 {
				w := int(length) - 59
				if len(b) < w {
					return nil, bad
				}
				length = 0
				for i := 0; i < w; i++ {
					length |= uint64(b[i]) << uint(8*i)
				}
				if length < 60 || w > 1 && b[w-1] == 0 {
					return nil, bad
				}
				b = b[w:]
			}
			length++
			if length > uint64(len(b)) || length > n-uint64(len(out)) {
				return nil, bad
			}
			out = append(out, b[:length]...)
			b = b[length:]
			continue
		}
		var length, offset uint64
		switch kind {
		case 1:
			if len(b) < 1 {
				return nil, bad
			}
			length = 4 + uint64((tag>>2)&7)
			offset = uint64(tag&0xe0)<<3 | uint64(b[0])
			b = b[1:]
		case 2:
			if len(b) < 2 {
				return nil, bad
			}
			length = 1 + uint64(tag>>2)
			offset = uint64(binary.LittleEndian.Uint16(b[:2]))
			b = b[2:]
		case 3:
			if len(b) < 4 {
				return nil, bad
			}
			length = 1 + uint64(tag>>2)
			offset = uint64(binary.LittleEndian.Uint32(b[:4]))
			b = b[4:]
		}
		if offset == 0 || offset > uint64(len(out)) || length > n-uint64(len(out)) {
			return nil, bad
		}
		for i := uint64(0); i < length; i++ {
			out = append(out, out[uint64(len(out))-offset])
		}
	}
	if uint64(len(out)) != n {
		return nil, bad
	}
	return savedCompressionTagOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedSnappyWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedCompressionTagBytes(in["bytes_base64"], savedCompressionTagCap)
	if e != nil {
		return nil, e
	}
	out := binary.AppendUvarint(nil, uint64(len(b)))
	anchor := 0
	seen := map[uint32]int{}
	literal := func(data []byte) {
		if len(data) == 0 {
			return
		}
		n := len(data) - 1
		if n < 60 {
			out = append(out, byte(n<<2))
		} else {
			var a [4]byte
			binary.LittleEndian.PutUint32(a[:], uint32(n))
			w := 4
			for w > 1 && a[w-1] == 0 {
				w--
			}
			out = append(out, byte((59+w)<<2))
			out = append(out, a[:w]...)
		}
		out = append(out, data...)
	}
	copyRun := func(offset, length int) {
		for length > 0 {
			n := length
			if n > 64 {
				n = 64
			}
			out = append(out, byte((n-1)<<2|2))
			out = binary.LittleEndian.AppendUint16(out, uint16(offset))
			length -= n
		}
	}
	for at := 0; at+4 <= len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key := binary.LittleEndian.Uint32(b[at : at+4])
		prev, ok := seen[key]
		seen[key] = at
		if !ok || at-prev > 65535 {
			at++
			continue
		}
		n := 4
		for at+n < len(b) && b[prev+n] == b[at+n] {
			if n%1024 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			n++
		}
		literal(b[anchor:at])
		copyRun(at-prev, n)
		at += n
		anchor = at
	}
	literal(b[anchor:])
	if len(out) > savedSnappyEncodedCap {
		return nil, al.Reject(al.Limit)
	}
	return savedCompressionTagOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedPackBitsRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	size, ok := in["expected_size"].(int64)
	if !ok || len(in) != 2 || size < 0 {
		return nil, bad
	}
	if size > savedCompressionTagCap {
		return nil, al.Reject(al.Limit)
	}
	b, e := savedCompressionTagBytes(in["bytes_base64"], savedPackBitsEncodedCap)
	if e != nil {
		return nil, e
	}
	out := make([]byte, 0, size)
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tag := int(int8(b[0]))
		b = b[1:]
		if tag == -128 {
			continue
		}
		if tag >= 0 {
			n := tag + 1
			if n > len(b) || int64(len(out)+n) > size {
				return nil, bad
			}
			out = append(out, b[:n]...)
			b = b[n:]
		} else {
			n := 1 - tag
			if len(b) == 0 || int64(len(out)+n) > size {
				return nil, bad
			}
			for i := 0; i < n; i++ {
				out = append(out, b[0])
			}
			b = b[1:]
		}
	}
	if int64(len(out)) != size {
		return nil, bad
	}
	return savedCompressionTagOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedPackBitsWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedCompressionTagBytes(in["bytes_base64"], savedCompressionTagCap)
	if e != nil {
		return nil, e
	}
	out := []byte{}
	run := func(at int) int {
		n := 1
		for n < 128 && at+n < len(b) && b[at+n] == b[at] {
			n++
		}
		return n
	}
	for at := 0; at < len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := run(at)
		if n >= 3 {
			out = append(out, byte(int8(1-n)), b[at])
			at += n
			continue
		}
		start := at
		at += n
		for at < len(b) && at-start < 128 {
			n = run(at)
			if n >= 3 || at-start+n > 128 {
				break
			}
			at += n
		}
		out = append(out, byte(at-start-1))
		out = append(out, b[start:at]...)
	}
	if len(out) > savedPackBitsEncodedCap {
		return nil, al.Reject(al.Limit)
	}
	return savedCompressionTagOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedID3v1Text(b []byte) (string, bool) {
	end := len(b)
	for end > 0 && (b[end-1] == 0 || b[end-1] == ' ') {
		end--
	}
	var out strings.Builder
	for _, c := range b[:end] {
		if c < 32 || c >= 127 && c < 160 {
			return "", false
		}
		out.WriteRune(rune(c))
	}
	return out.String(), true
}
func savedID3v1TextWrite(v any, n int) ([]byte, bool) {
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) || strings.HasSuffix(s, " ") {
		return nil, false
	}
	out := []byte{}
	for _, c := range s {
		if c < 32 || c >= 127 && c < 160 || c > 255 {
			return nil, false
		}
		out = append(out, byte(c))
	}
	if len(out) > n {
		return nil, false
	}
	return append(out, make([]byte, n-len(out))...), true
}
func savedID3v1Year(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != 4 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func savedID3v1Read(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedCompressionTagBytes(in["bytes_base64"], 128)
	if e != nil {
		return nil, e
	}
	if len(b) != 128 || string(b[:3]) != "TAG" {
		return nil, bad
	}
	title, tok := savedID3v1Text(b[3:33])
	artist, aok := savedID3v1Text(b[33:63])
	album, lok := savedID3v1Text(b[63:93])
	year, yok := savedID3v1Text(b[93:97])
	if !tok || !aok || !lok || !yok || !savedID3v1Year(year) {
		return nil, bad
	}
	var track any
	end := 127
	if b[125] == 0 && b[126] != 0 {
		track = int64(b[126])
		end = 125
	}
	comment, cok := savedID3v1Text(b[97:end])
	if !cok {
		return nil, bad
	}
	return savedCompressionTagOut(ctx, al.Inputs{"title": title, "artist": artist, "album": album, "year": year, "comment": comment, "track": track, "genre": int64(b[127])})
}
func savedID3v1Write(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	tag, ok := in["tag"].(al.Inputs)
	if len(in) != 1 || !ok || len(tag) != 7 {
		return nil, bad
	}
	year, yok := tag["year"].(string)
	track, p := tag["track"]
	genre, gok := tag["genre"].(int64)
	if !yok || !savedID3v1Year(year) || !p || !gok || genre < 0 || genre > 255 {
		return nil, bad
	}
	out := []byte("TAG")
	for _, key := range []string{"title", "artist", "album"} {
		v, ok := savedID3v1TextWrite(tag[key], 30)
		if !ok {
			return nil, bad
		}
		out = append(out, v...)
	}
	y, ok := savedID3v1TextWrite(year, 4)
	if !ok {
		return nil, bad
	}
	out = append(out, y...)
	n := 30
	var trackByte byte
	if track != nil {
		v, ok := track.(int64)
		if !ok || v < 1 || v > 255 {
			return nil, bad
		}
		n = 28
		trackByte = byte(v)
	}
	comment, ok := savedID3v1TextWrite(tag["comment"], n)
	if !ok {
		return nil, bad
	}
	out = append(out, comment...)
	if n == 28 {
		out = append(out, 0, trackByte)
	}
	out = append(out, byte(genre))
	return savedCompressionTagOut(ctx, base64.StdEncoding.EncodeToString(out))
}
