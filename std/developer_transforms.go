package std

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerDeveloperTransforms(r *al.Registry) error {
	text := al.Ports{"text": al.String}
	for _, item := range []struct {
		name  string
		in    al.Ports
		out   al.Kind
		apply func(context.Context, al.Inputs) (any, error)
	}{
		{"version.order_saved_semver", al.Ports{"versions": al.Array}, al.Records, orderSavedSemver},
		{"units.parse_byte_quantity", text, al.Int, parseByteQuantity},
		{"text.utf16_offsets_to_utf8", al.Ports{"text": al.String, "offsets": al.Array}, al.Records, utf16OffsetsToUTF8},
		{"text.line_byte_spans", text, al.Records, lineByteSpans},
		{"binary.decode_uvarint_stream", al.Ports{"data": al.String}, al.Records, decodeUvarintStream},
		{"binary.extract_bit_fields_u64", al.Ports{"value": al.String, "fields": al.Records}, al.Records, extractBitFields},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: item.name, Version: "1.0.0", Inputs: item.in, Output: item.out, Effect: al.Pure},
			Apply: func(ctx context.Context, in al.Inputs) (any, error) {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				v, e := item.apply(ctx, in)
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				return v, e
			}}); e != nil {
			return e
		}
	}
	return nil
}

const devTransformText = 128 << 10
const devTransformRows = 512

var dtSemver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
var dtDigits = regexp.MustCompile(`^[0-9]+$`)

func dtNumCmp(a, b string) int {
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return strings.Compare(a, b)
}

type dtVersion struct {
	core    [3]string
	pre     []string
	ordinal int
}

func dtSemverCmp(a, b dtVersion) int {
	for i := range a.core {
		if c := dtNumCmp(a.core[i], b.core[i]); c != 0 {
			return c
		}
	}
	if len(a.pre) == 0 && len(b.pre) > 0 {
		return 1
	}
	if len(b.pre) == 0 && len(a.pre) > 0 {
		return -1
	}
	for i := 0; i < min(len(a.pre), len(b.pre)); i++ {
		x, y := a.pre[i], b.pre[i]
		n, m := dtDigits.MatchString(x), dtDigits.MatchString(y)
		if n && m {
			if c := dtNumCmp(x, y); c != 0 {
				return c
			}
			continue
		}
		if n {
			return -1
		}
		if m {
			return 1
		}
		if c := strings.Compare(x, y); c != 0 {
			return c
		}
	}
	if len(a.pre) < len(b.pre) {
		return -1
	}
	if len(a.pre) > len(b.pre) {
		return 1
	}
	return 0
}
func orderSavedSemver(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["versions"].([]any)
	if len(raw) > devTransformRows {
		return nil, al.Reject(al.Limit)
	}
	order := make([]dtVersion, 0, len(raw))
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, ok := v.(string)
		if !ok || len(s) > 256 {
			return bad()
		}
		m := dtSemver.FindStringSubmatch(s)
		if m == nil {
			return bad()
		}
		x := dtVersion{core: [3]string{m[1], m[2], m[3]}, ordinal: i}
		if m[4] != "" {
			x.pre = strings.Split(m[4], ".")
			for _, p := range x.pre {
				if len(p) > 1 && p[0] == '0' && dtDigits.MatchString(p) {
					return bad()
				}
			}
		}
		order = append(order, x)
	}
	sort.SliceStable(order, func(i, j int) bool { return dtSemverCmp(order[i], order[j]) < 0 })
	out := make([]any, 0, len(order))
	var group int64
	for i, x := range order {
		if i == 0 || dtSemverCmp(order[i-1], x) != 0 {
			group++
		}
		out = append(out, al.Inputs{"ordinal": int64(x.ordinal), "precedence_group": group - 1})
	}
	return out, nil
}

var dtByte = regexp.MustCompile(`^(0|[1-9][0-9]{0,18})(?:\.([0-9]{1,9}))? (B|kB|MB|GB|TB|PB|EB|KiB|MiB|GiB|TiB|PiB|EiB)$`)

func parseByteQuantity(_ context.Context, in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) > 64 {
		return nil, al.Reject(al.Limit)
	}
	m := dtByte.FindStringSubmatch(s)
	if m == nil {
		return bad()
	}
	multiplier := int64(1)
	switch m[3] {
	case "kB", "MB", "GB", "TB", "PB", "EB":
		for i := 0; i <= strings.Index("kMGTPE", m[3][:1]); i++ {
			multiplier *= 1000
		}
	case "KiB", "MiB", "GiB", "TiB", "PiB", "EiB":
		multiplier <<= 10 * (strings.Index("KMGTPE", m[3][:1]) + 1)
	}
	n, ok := new(big.Int).SetString(strings.TrimLeft(m[1]+m[2], "0"), 10)
	if !ok {
		n = new(big.Int)
	}
	n.Mul(n, big.NewInt(multiplier))
	denom := int64(1)
	for range m[2] {
		denom *= 10
	}
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(n, big.NewInt(denom), r)
	if r.Sign() != 0 {
		return bad()
	}
	if !q.IsInt64() {
		return nil, al.Reject(al.Limit)
	}
	return q.Int64(), nil
}

func utf16OffsetsToUTF8(ctx context.Context, in al.Inputs) (any, error) {
	s := in["text"].(string)
	raw := in["offsets"].([]any)
	if len(s) > devTransformText || len(raw) > devTransformRows {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return bad()
	}
	mapped := make([]int64, 0, len(s)+1)
	for i, r := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mapped = append(mapped, int64(i))
		if r > 0xffff {
			mapped = append(mapped, -1)
		}
	}
	mapped = append(mapped, int64(len(s)))
	out := make([]any, 0, len(raw))
	for _, v := range raw {
		pos, ok := v.(int64)
		if !ok || pos < 0 || pos >= int64(len(mapped)) || mapped[pos] < 0 {
			return bad()
		}
		out = append(out, al.Inputs{"utf16": pos, "utf8": mapped[pos]})
	}
	return out, nil
}

func lineByteSpans(ctx context.Context, in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) > devTransformText {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return bad()
	}
	out := []any{}
	start := 0
	for i := 0; i < len(s); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if s[i] != '\r' && s[i] != '\n' {
			continue
		}
		size := 1
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			size = 2
		}
		if len(out) >= devTransformRows-1 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"start": int64(start), "end": int64(i), "terminator_bytes": int64(size)})
		i += size - 1
		start = i + 1
	}
	return append(out, al.Inputs{"start": int64(start), "end": int64(len(s)), "terminator_bytes": int64(0)}), nil
}

func decodeUvarintStream(ctx context.Context, in al.Inputs) (any, error) {
	data := in["data"].(string)
	if len(data) > base64.StdEncoding.EncodedLen(devTransformRows*10) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(data)
	if e != nil || base64.StdEncoding.EncodeToString(b) != data {
		return bad()
	}
	out := []any{}
	for at := 0; at < len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) == devTransformRows {
			return nil, al.Reject(al.Limit)
		}
		n, w := binary.Uvarint(b[at:])
		if w <= 0 || w > 10 || w > 1 && b[at+w-1] == 0 {
			return bad()
		}
		out = append(out, al.Inputs{"start": int64(at), "bytes": int64(w), "value_decimal": strconv.FormatUint(n, 10)})
		at += w
	}
	return out, nil
}

func extractBitFields(ctx context.Context, in al.Inputs) (any, error) {
	s := in["value"].(string)
	fields := in["fields"].([]any)
	if len(fields) > 64 || len(s) > 20 {
		return nil, al.Reject(al.Limit)
	}
	n, e := strconv.ParseUint(s, 10, 64)
	if e != nil || strconv.FormatUint(n, 10) != s {
		return bad()
	}
	out := make([]any, 0, len(fields))
	for i, raw := range fields {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := raw.(al.Inputs)
		off, a := f["offset"].(int64)
		width, b := f["width"].(int64)
		signed, c := f["signed"].(bool)
		if len(f) != 3 || !a || !b || !c || off < 0 || off > 63 || width < 1 || width > 64-off {
			return bad()
		}
		v := n >> off
		if width < 64 {
			v &= (uint64(1) << width) - 1
		}
		text := strconv.FormatUint(v, 10)
		if signed && v&(uint64(1)<<(width-1)) != 0 {
			if width < 64 {
				v |= ^uint64(0) << width
			}
			text = strconv.FormatInt(int64(v), 10)
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "value_decimal": text})
	}
	return out, nil
}
