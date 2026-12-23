package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"regexp"
	"strconv"
	"strings"
)

const savedArchiveCodecCap = 256 << 10
const savedLZ4EncodedCap = savedArchiveCodecCap + savedArchiveCodecCap/255 + 32

func registerSavedArchiveCodec(r *al.Registry) error {
	for _, x := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"archive.decode_ar_members", al.Ports{"bytes_base64": al.String}, al.Records, savedARDataRead},
		{"archive.encode_ar_members", al.Ports{"records": al.Records}, al.String, savedARDataWrite},
		{"image.decode_psd_raw_samples", al.Ports{"bytes_base64": al.String}, al.Object, savedPSDRawRead},
		{"image.encode_psd_raw_samples", al.Ports{"image": al.Object}, al.String, savedPSDRawWrite},
		{"encoding.lz4_block_decode_bytes", al.Ports{"bytes_base64": al.String, "expected_size": al.Int}, al.String, savedLZ4Read},
		{"encoding.lz4_block_encode_bytes", al.Ports{"bytes_base64": al.String}, al.String, savedLZ4Write},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: x.ports, Output: x.out, Effect: al.Pure}, Apply: x.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedArchiveCodecBytes(v any, cap int) ([]byte, error) {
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
func savedArchiveCodecOut(ctx context.Context, v any) (any, error) {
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

var savedARDataName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

func savedARDataNameOK(s string) bool { return s != "." && s != ".." && savedARDataName.MatchString(s) }
func savedARDataNumber(b []byte, base int) (int64, bool) {
	s := strings.TrimRight(string(b), " ")
	if s == "" {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > rune('0'+base-1) {
			return 0, false
		}
	}
	n, e := strconv.ParseInt(s, base, 64)
	return n, e == nil
}
func savedARDataRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedArchiveCodecBytes(in["bytes_base64"], savedArchiveCodecCap)
	if e != nil {
		return nil, e
	}
	if len(b) < 8 || string(b[:8]) != "!<arch>\n" {
		return nil, bad
	}
	b = b[8:]
	rows := []any{}
	for len(b) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		if len(b) < 60 || string(b[58:60]) != "`\n" {
			return nil, bad
		}
		raw := strings.TrimRight(string(b[:16]), " ")
		if !strings.HasSuffix(raw, "/") {
			return nil, bad
		}
		name := strings.TrimSuffix(raw, "/")
		if !savedARDataNameOK(name) {
			return nil, bad
		}
		mtime, mok := savedARDataNumber(b[16:28], 10)
		uid, uok := savedARDataNumber(b[28:34], 10)
		gid, gok := savedARDataNumber(b[34:40], 10)
		mode, pok := savedARDataNumber(b[40:48], 8)
		size, sok := savedARDataNumber(b[48:58], 10)
		if !mok || !uok || !gok || !pok || !sok || size > int64(len(b)-60) {
			return nil, bad
		}
		end := 60 + int(size)
		rows = append(rows, al.Inputs{"name": name, "mtime": mtime, "uid": uid, "gid": gid, "mode": mode, "data_base64": base64.StdEncoding.EncodeToString(b[60:end])})
		if size%2 != 0 {
			if end >= len(b) || b[end] != '\n' {
				return nil, bad
			}
			end++
		}
		b = b[end:]
	}
	return savedArchiveCodecOut(ctx, rows)
}
func savedARDataWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	rows, ok := in["records"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := []byte("!<arch>\n")
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 6 {
			return nil, bad
		}
		name, nok := r["name"].(string)
		mtime, mok := r["mtime"].(int64)
		uid, uok := r["uid"].(int64)
		gid, gok := r["gid"].(int64)
		mode, pok := r["mode"].(int64)
		if !nok || !mok || !uok || !gok || !pok || !savedARDataNameOK(name) || mtime < 0 || mtime > 999999999999 || uid < 0 || uid > 999999 || gid < 0 || gid > 999999 || mode < 0 || mode > 0o77777777 {
			return nil, bad
		}
		data, e := savedArchiveCodecBytes(r["data_base64"], savedArchiveCodecCap)
		if e != nil {
			return nil, e
		}
		header := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n", name+"/", mtime, uid, gid, mode, len(data))
		out = append(out, header...)
		out = append(out, data...)
		if len(data)%2 != 0 {
			out = append(out, '\n')
		}
		if len(out) > savedArchiveCodecCap {
			return nil, al.Reject(al.Limit)
		}
	}
	return savedArchiveCodecOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedPSDRawRead(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	if len(in) != 1 {
		return nil, bad
	}
	b, e := savedArchiveCodecBytes(in["bytes_base64"], savedArchiveCodecCap)
	if e != nil {
		return nil, e
	}
	if len(b) < 40 || string(b[:4]) != "8BPS" || binary.BigEndian.Uint16(b[4:6]) != 1 {
		return nil, bad
	}
	for _, v := range b[6:12] {
		if v != 0 {
			return nil, bad
		}
	}
	ch := uint64(binary.BigEndian.Uint16(b[12:14]))
	h, w := uint64(binary.BigEndian.Uint32(b[14:18])), uint64(binary.BigEndian.Uint32(b[18:22]))
	depth, mode := binary.BigEndian.Uint16(b[22:24]), binary.BigEndian.Uint16(b[24:26])
	if w == 0 || h == 0 || depth != 8 || !(ch == 1 && mode == 1 || ch == 3 && mode == 3) {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range b[26:40] {
		if v != 0 {
			return nil, bad
		}
	}
	size := w * h * ch
	if uint64(len(b)-40) != size {
		return nil, bad
	}
	out := make([]byte, size)
	plane := w * h
	for c := uint64(0); c < ch; c++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := uint64(0); i < plane; i++ {
			out[i*ch+c] = b[40+c*plane+i]
		}
	}
	return savedArchiveCodecOut(ctx, al.Inputs{"width": int64(w), "height": int64(h), "channels": int64(ch), "samples_base64": base64.StdEncoding.EncodeToString(out)})
}
func savedPSDRawWrite(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	im, ok := in["image"].(al.Inputs)
	if !ok || len(in) != 1 || len(im) != 4 {
		return nil, bad
	}
	w, wok := im["width"].(int64)
	h, hok := im["height"].(int64)
	ch, cok := im["channels"].(int64)
	if !wok || !hok || !cok || w < 1 || h < 1 || (ch != 1 && ch != 3) {
		return nil, bad
	}
	if w > 65536/h || w*h > 65536/ch {
		return nil, al.Reject(al.Limit)
	}
	data, e := savedArchiveCodecBytes(im["samples_base64"], savedArchiveCodecCap)
	if e != nil {
		return nil, e
	}
	if int64(len(data)) != w*h*ch {
		return nil, bad
	}
	out := make([]byte, 40, 40+len(data))
	copy(out, "8BPS")
	u := binary.BigEndian.PutUint16
	U := binary.BigEndian.PutUint32
	u(out[4:6], 1)
	u(out[12:14], uint16(ch))
	U(out[14:18], uint32(h))
	U(out[18:22], uint32(w))
	u(out[22:24], 8)
	u(out[24:26], uint16(ch))
	for c := int64(0); c < ch; c++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := int64(0); i < w*h; i++ {
			out = append(out, data[i*ch+c])
		}
	}
	return savedArchiveCodecOut(ctx, base64.StdEncoding.EncodeToString(out))
}
func savedLZ4Read(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	bad := al.Reject(al.Invalid)
	size, ok := in["expected_size"].(int64)
	if len(in) != 2 || !ok || size < 0 {
		return nil, bad
	}
	if size > savedArchiveCodecCap {
		return nil, al.Reject(al.Limit)
	}
	b, e := savedArchiveCodecBytes(in["bytes_base64"], savedLZ4EncodedCap)
	if e != nil {
		return nil, e
	}
	if len(b) == 0 {
		return nil, bad
	}
	out := make([]byte, 0, size)
	at := 0
	lastMatch := -1
	length := func(n int) (int, bool) {
		if n != 15 {
			return n, true
		}
		for {
			if at >= len(b) {
				return 0, false
			}
			v := int(b[at])
			at++
			n += v
			if n > savedArchiveCodecCap {
				return 0, false
			}
			if v != 255 {
				return n, true
			}
		}
	}
	for at < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		token := b[at]
		at++
		lit, ok := length(int(token >> 4))
		if !ok || lit > len(b)-at || int64(len(out)+lit) > size {
			return nil, bad
		}
		out = append(out, b[at:at+lit]...)
		at += lit
		if at == len(b) {
			if token&15 != 0 || int64(len(out)) != size || lastMatch >= 0 && (lit < 5 || lastMatch > len(out)-12) {
				return nil, bad
			}
			return savedArchiveCodecOut(ctx, base64.StdEncoding.EncodeToString(out))
		}
		if len(b)-at < 2 {
			return nil, bad
		}
		offset := int(binary.LittleEndian.Uint16(b[at : at+2]))
		at += 2
		if offset == 0 || offset > len(out) {
			return nil, bad
		}
		match, ok := length(int(token & 15))
		if !ok {
			return nil, bad
		}
		match += 4
		if int64(len(out)+match) > size {
			return nil, bad
		}
		lastMatch = len(out)
		for i := 0; i < match; i++ {
			if i%1024 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			out = append(out, out[len(out)-offset])
		}
	}
	return nil, bad
}
func savedLZ4Write(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := savedArchiveCodecBytes(in["bytes_base64"], savedArchiveCodecCap)
	if e != nil {
		return nil, e
	}
	out := []byte{}
	anchor := 0
	seen := map[uint32]int{}
	emitLen := func(n int) {
		for n >= 255 {
			out = append(out, 255)
			n -= 255
		}
		out = append(out, byte(n))
	}
	emit := func(literal []byte, offset, match int) {
		l, m := len(literal), 0
		if match > 0 {
			m = match - 4
		}
		ln, mn := l, m
		if ln > 15 {
			ln = 15
		}
		if mn > 15 {
			mn = 15
		}
		out = append(out, byte(ln<<4|mn))
		if l >= 15 {
			emitLen(l - 15)
		}
		out = append(out, literal...)
		if match > 0 {
			out = binary.LittleEndian.AppendUint16(out, uint16(offset))
			if m >= 15 {
				emitLen(m - 15)
			}
		}
	}
	for at := 0; at+12 <= len(b); {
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
		for at+n < len(b)-5 && b[prev+n] == b[at+n] {
			if n%1024 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			n++
		}
		emit(b[anchor:at], at-prev, n)
		at += n
		anchor = at
	}
	emit(b[anchor:], 0, 0)
	if len(out) > savedLZ4EncodedCap {
		return nil, al.Reject(al.Limit)
	}
	return savedArchiveCodecOut(ctx, base64.StdEncoding.EncodeToString(out))
}
