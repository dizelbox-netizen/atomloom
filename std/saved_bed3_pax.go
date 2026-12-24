package std

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedFormatsWave48(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"file.decode_bed3_intervals_int", al.Ports{"text": al.String}, al.Records, savedWave48BEDRead},
		{"file.encode_bed3_intervals_int", al.Ports{"rows": al.Records}, al.String, savedWave48BEDWrite},
		{"file.decode_posix_pax_extended_records", al.Ports{"text": al.String}, al.Records, savedWave48PAXRead},
		{"file.encode_posix_pax_extended_records", al.Ports{"records": al.Records}, al.String, savedWave48PAXWrite},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func savedWave48Label(s string, allowColon bool) bool {
	if len(s) == 0 || len(s) > 256 {
		return false
	}
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-' || allowColon && c == ':' {
			continue
		}
		return false
	}
	return true
}
func savedWave48Nonnegative(s string) (int64, bool) {
	if len(s) == 0 || len(s) > 19 {
		return 0, false
	}
	v, e := strconv.ParseInt(s, 10, 64)
	return v, e == nil && v >= 0 && strconv.FormatInt(v, 10) == s
}
func savedWave48BEDRead(ctx context.Context, in al.Inputs) (any, error) {
	text, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	rows := []any{}
	for len(text) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		line, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return nil, bad
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 || !savedWave48Label(f[0], true) {
			return nil, bad
		}
		start, ok := savedWave48Nonnegative(f[1])
		if !ok {
			return nil, bad
		}
		end, ok := savedWave48Nonnegative(f[2])
		if !ok || end <= start {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"chrom": f[0], "start": start, "end": end})
		text = rest
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave48BEDWrite(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if !ok || len(in) != 1 {
		return nil, bad
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	var out strings.Builder
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, bad
		}
		chrom, cok := r["chrom"].(string)
		start, sok := r["start"].(int64)
		end, eok := r["end"].(int64)
		if !cok || !sok || !eok || !savedWave48Label(chrom, true) || start < 0 || end <= start {
			return nil, bad
		}
		line := chrom + "\t" + strconv.FormatInt(start, 10) + "\t" + strconv.FormatInt(end, 10) + "\n"
		if len(line) > savedLegacyWriterCap-out.Len() {
			return nil, al.Reject(al.Limit)
		}
		out.WriteString(line)
	}
	return savedLegacyWriterText(ctx, out.String())
}
func savedWave48PAXValue(ctx context.Context, v string) error {
	if len(v) > savedLegacyWriterCap {
		return al.Reject(al.Limit)
	}
	if !utf8.ValidString(v) {
		return al.Reject(al.Invalid)
	}
	for _, c := range v {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if c < 32 || c == 127 || c == utf8.RuneError {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

// Select the least fixed point at decimal digit boundaries, where two
// mathematically self-consistent lengths are possible.
func savedWave48PAXLength(key, value string) int {
	tail := 1 + len(key) + 1 + len(value) + 1
	n := tail + 1
	for {
		next := tail + len(strconv.Itoa(n))
		if next == n {
			return n
		}
		n = next
	}
}
func savedWave48PAXRead(ctx context.Context, in al.Inputs) (any, error) {
	text, e := savedWave46Text(ctx, in)
	if e != nil {
		return nil, e
	}
	bad := al.Reject(al.Invalid)
	rows := []any{}
	for len(text) > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		i := strings.IndexByte(text, ' ')
		// Cap guarantees at most six digits; the length counts its own digits.
		if i <= 0 || i > 6 {
			return nil, bad
		}
		n, ok := savedWave48Nonnegative(text[:i])
		if !ok || n > int64(len(text)) || n < int64(i+4) {
			return nil, bad
		}
		end := int(n)
		if text[end-1] != '\n' {
			return nil, bad
		}
		key, value, ok := strings.Cut(text[i+1:end-1], "=")
		if !ok || !savedWave48Label(key, false) {
			return nil, bad
		}
		if e := savedWave48PAXValue(ctx, value); e != nil {
			return nil, e
		}
		if savedWave48PAXLength(key, value) != end {
			return nil, bad
		}
		rows = append(rows, al.Inputs{"key": key, "value": value})
		text = text[end:]
	}
	return savedLegacyWriterOut(ctx, rows)
}
func savedWave48PAXWrite(ctx context.Context, in al.Inputs) (any, error) {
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
	var out strings.Builder
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, bad
		}
		key, kok := r["key"].(string)
		value, vok := r["value"].(string)
		if !kok || !vok || !savedWave48Label(key, false) {
			return nil, bad
		}
		if e := savedWave48PAXValue(ctx, value); e != nil {
			return nil, e
		}
		n := savedWave48PAXLength(key, value)
		if n > savedLegacyWriterCap-out.Len() {
			return nil, al.Reject(al.Limit)
		}
		out.WriteString(strconv.Itoa(n))
		out.WriteByte(' ')
		out.WriteString(key)
		out.WriteByte('=')
		out.WriteString(value)
		out.WriteByte('\n')
	}
	return savedLegacyWriterText(ctx, out.String())
}
