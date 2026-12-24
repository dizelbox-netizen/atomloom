package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"sort"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerCodecWave94(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		run   func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.canonical_prefix_codebook_int", al.Ports{"lengths": al.Array}, c94Book},
		{"encoding.canonical_prefix_encode_bytes", al.Ports{"lengths": al.Array, "data_base64": al.String}, c94PrefixEncode},
		{"encoding.canonical_prefix_decode_bytes", al.Ports{"lengths": al.Array, "stream": al.Object}, c94PrefixDecode},
		{"encoding.signed_rice_encode_int", al.Ports{"values": al.Array, "remainder_bits": al.Int}, c94RiceEncode},
		{"encoding.signed_rice_decode_int", al.Ports{"stream": al.Object, "remainder_bits": al.Int}, c94RiceDecode},
		{"encoding.lz77_greedy_tokenize_bytes", al.Ports{"data_base64": al.String, "window": al.Int, "maximum_match": al.Int}, c94LZEncode},
		{"encoding.lz77_reconstruct_tokens_bytes", al.Ports{"tokens": al.Records, "expected_size": al.Int}, c94LZDecode},
		{"encoding.signed_delta2_encode_int", al.Ports{"values": al.Array}, c94DeltaEncode},
		{"encoding.signed_delta2_decode_int", al.Ports{"stream": al.Object}, c94DeltaDecode},
		{"encoding.byte_move_to_front_encode", al.Ports{"data_base64": al.String}, c94MTFEncode},
		{"encoding.byte_move_to_front_decode", al.Ports{"indices_base64": al.String}, c94MTFDecode},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.run(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e != nil {
				return nil, e
			}
			b, e := json.Marshal(v)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(b) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}

const c94MaxBits = 524288
const c94MaxBytes = 8192
const c94MaxValues = 4096

func c94Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func c94Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func c94Base(v any, cap int) ([]byte, error) {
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
func c94B64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

type c94Bits struct {
	b   []byte
	n   int
	pos int
}

func (w *c94Bits) put(v uint64, n int) bool {
	if n < 0 || n > 64 || w.n+n > c94MaxBits {
		return false
	}
	for i := n - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		if v>>uint(i)&1 != 0 {
			w.b[w.n/8] |= 1 << uint(7-w.n%8)
		}
		w.n++
	}
	return true
}
func (w *c94Bits) get(n int) (uint64, bool) {
	if n < 0 || n > 64 || w.pos+n > w.n {
		return 0, false
	}
	var v uint64
	for i := 0; i < n; i++ {
		v = v<<1 | uint64(w.b[w.pos/8]>>uint(7-w.pos%8)&1)
		w.pos++
	}
	return v, true
}
func (w *c94Bits) stream(n int) al.Inputs {
	return al.Inputs{"payload_base64": c94B64(w.b), "bit_count": int64(w.n), "count": int64(n)}
}
func c94Read(v any, max int) (*c94Bits, int, error) {
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 3 {
		return nil, 0, al.Reject(al.Invalid)
	}
	n, N := c94Int(o, "bit_count", 0, c94MaxBits)
	count, C := c94Int(o, "count", 0, int64(max))
	if !N || !C {
		return nil, 0, al.Reject(al.Invalid)
	}
	b, e := c94Base(o["payload_base64"], c94MaxBits/8)
	if e != nil {
		return nil, 0, e
	}
	if int64(len(b)) != (n+7)/8 {
		return nil, 0, al.Reject(al.Invalid)
	}
	if n%8 != 0 && b[len(b)-1]&byte((1<<uint(8-n%8))-1) != 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	return &c94Bits{b: b, n: int(n)}, int(count), nil
}

type c94Code struct {
	symbol, length int
	code           uint64
}

func c94Codes(v any) ([]c94Code, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	c := []c94Code{}
	for i, x := range a {
		n, ok := x.(int64)
		if !ok || n < 0 || n > 24 {
			return nil, al.Reject(al.Invalid)
		}
		if n != 0 {
			c = append(c, c94Code{i, int(n), 0})
		}
	}
	if len(c) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(c, func(i, j int) bool {
		if c[i].length != c[j].length {
			return c[i].length < c[j].length
		}
		return c[i].symbol < c[j].symbol
	})
	var next uint64
	prev := 0
	for i := range c {
		n := c[i].length
		next <<= uint(n - prev)
		if next >= 1<<uint(n) {
			return nil, al.Reject(al.Invalid)
		}
		c[i].code = next
		next++
		prev = n
	}
	return c, nil
}
func c94Book(ctx context.Context, in al.Inputs) (any, error) {
	c, e := c94Codes(in["lengths"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, v := range c {
		s := strconv.FormatUint(v.code, 2)
		for len(s) < v.length {
			s = "0" + s
		}
		out = append(out, al.Inputs{"symbol": int64(v.symbol), "length": int64(v.length), "bits": s})
	}
	return al.Inputs{"codes": out}, nil
}
func c94PrefixEncode(ctx context.Context, in al.Inputs) (any, error) {
	c, e := c94Codes(in["lengths"])
	if e != nil {
		return nil, e
	}
	b, e := c94Base(in["data_base64"], c94MaxBytes)
	if e != nil {
		return nil, e
	}
	m := map[byte]c94Code{}
	for _, v := range c {
		m[byte(v.symbol)] = v
	}
	w := &c94Bits{}
	for i, x := range b {
		if i%64 == 0 && ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		v, ok := m[x]
		if !ok {
			return c94Err(al.Invalid)
		}
		if !w.put(v.code, v.length) {
			return c94Err(al.Limit)
		}
	}
	return w.stream(len(b)), nil
}
func c94PrefixDecode(ctx context.Context, in al.Inputs) (any, error) {
	c, e := c94Codes(in["lengths"])
	if e != nil {
		return nil, e
	}
	w, count, e := c94Read(in["stream"], c94MaxBytes)
	if e != nil {
		return nil, e
	}
	m := map[[2]uint64]byte{}
	for _, v := range c {
		m[[2]uint64{uint64(v.length), v.code}] = byte(v.symbol)
	}
	b := make([]byte, 0, count)
	for i := 0; i < count; i++ {
		if i%64 == 0 && ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		var code uint64
		ok := false
		for n := uint64(1); n <= 24; n++ {
			v, B := w.get(1)
			if !B {
				return c94Err(al.Invalid)
			}
			code = code<<1 | v
			if x, B := m[[2]uint64{n, code}]; B {
				b = append(b, x)
				ok = true
				break
			}
		}
		if !ok {
			return c94Err(al.Invalid)
		}
	}
	if w.pos != w.n {
		return c94Err(al.Invalid)
	}
	return al.Inputs{"data_base64": c94B64(b)}, nil
}
func c94Array(v any) ([]int64, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > c94MaxValues {
		return nil, al.Reject(al.Limit)
	}
	r := make([]int64, len(a))
	for i, x := range a {
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		r[i] = n
	}
	return r, nil
}
func c94ZZ(x int64) uint64   { return uint64(x)<<1 ^ uint64(x>>63) }
func c94UnZZ(x uint64) int64 { return int64(x>>1) ^ -int64(x&1) }
func c94RiceEncode(ctx context.Context, in al.Inputs) (any, error) {
	k, A := c94Int(in, "remainder_bits", 0, 63)
	if !A {
		return c94Err(al.Invalid)
	}
	a, e := c94Array(in["values"])
	if e != nil {
		return nil, e
	}
	w := &c94Bits{}
	for _, x := range a {
		if ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		v := c94ZZ(x)
		q := v >> uint(k)
		if q > uint64(c94MaxBits-w.n) || q+uint64(k)+1 > uint64(c94MaxBits-w.n) {
			return c94Err(al.Limit)
		}
		for j := uint64(0); j < q; j++ {
			if j%1024 == 0 && ctx.Err() != nil {
				return c94Err(al.Canceled)
			}
			w.put(0, 1)
		}
		w.put(1, 1)
		w.put(v&((uint64(1)<<uint(k))-1), int(k))
	}
	return w.stream(len(a)), nil
}
func c94RiceDecode(ctx context.Context, in al.Inputs) (any, error) {
	k, A := c94Int(in, "remainder_bits", 0, 63)
	if !A {
		return c94Err(al.Invalid)
	}
	w, count, e := c94Read(in["stream"], c94MaxValues)
	if e != nil {
		return nil, e
	}
	a := []any{}
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		var q uint64
		for {
			v, ok := w.get(1)
			if !ok {
				return c94Err(al.Invalid)
			}
			if v == 1 {
				break
			}
			q++
			if q > ^uint64(0)>>uint(k) {
				return c94Err(al.Invalid)
			}
			if q%1024 == 0 && ctx.Err() != nil {
				return c94Err(al.Canceled)
			}
		}
		rem, ok := w.get(int(k))
		if !ok {
			return c94Err(al.Invalid)
		}
		a = append(a, c94UnZZ(q<<uint(k)|rem))
	}
	if w.pos != w.n {
		return c94Err(al.Invalid)
	}
	return al.Inputs{"values": a}, nil
}
func c94LZEncode(ctx context.Context, in al.Inputs) (any, error) {
	W, A := c94Int(in, "window", 1, 256)
	M, B := c94Int(in, "maximum_match", 3, 128)
	if !A || !B {
		return c94Err(al.Invalid)
	}
	b, e := c94Base(in["data_base64"], c94MaxBytes)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i := 0; i < len(b); {
		if ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		best, distance := 0, 0
		limit := min(int(M), len(b)-i)
		for d := 1; d <= min(int(W), i); d++ {
			n := 0
			for n < limit && b[i+n] == b[i+n-d] {
				n++
			}
			if n > best {
				best, distance = n, d
			}
			if best == limit {
				break
			}
		}
		if best >= 3 {
			out = append(out, al.Inputs{"distance": int64(distance), "length": int64(best)})
			i += best
		} else {
			out = append(out, al.Inputs{"literal": int64(b[i])})
			i++
		}
	}
	return al.Inputs{"tokens": out, "size": int64(len(b))}, nil
}
func c94LZDecode(ctx context.Context, in al.Inputs) (any, error) {
	n, A := c94Int(in, "expected_size", 0, c94MaxBytes)
	if !A {
		return c94Err(al.Invalid)
	}
	a, ok := in["tokens"].([]any)
	if !ok {
		return c94Err(al.Invalid)
	}
	if len(a) > c94MaxBytes {
		return c94Err(al.Limit)
	}
	b := make([]byte, 0, n)
	for _, v := range a {
		if ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		o, ok := v.(al.Inputs)
		if !ok {
			return c94Err(al.Invalid)
		}
		if len(o) == 1 {
			x, ok := c94Int(o, "literal", 0, 255)
			if !ok || int64(len(b)) >= n {
				return c94Err(al.Invalid)
			}
			b = append(b, byte(x))
		} else if len(o) == 2 {
			d, A := c94Int(o, "distance", 1, 256)
			l, B := c94Int(o, "length", 3, 128)
			if !A || !B || d > int64(len(b)) || l > n-int64(len(b)) {
				return c94Err(al.Invalid)
			}
			for j := int64(0); j < l; j++ {
				b = append(b, b[len(b)-int(d)])
			}
		} else {
			return c94Err(al.Invalid)
		}
	}
	if int64(len(b)) != n {
		return c94Err(al.Invalid)
	}
	return al.Inputs{"data_base64": c94B64(b)}, nil
}

var c94Widths = []int{0, 8, 16, 32, 64, 66}

func c94BigZZ(x *big.Int) *big.Int {
	y := new(big.Int).Lsh(new(big.Int).Abs(x), 1)
	if x.Sign() < 0 {
		y.Sub(y, big.NewInt(1))
	}
	return y
}
func c94BigUnZZ(y *big.Int) *big.Int {
	x := new(big.Int).Rsh(new(big.Int).Set(y), 1)
	if y.Bit(0) != 0 {
		x.Add(x, big.NewInt(1))
		x.Neg(x)
	}
	return x
}
func c94Tag(x *big.Int) int {
	for i, n := range c94Widths {
		if x.BitLen() <= n {
			return i
		}
	}
	return -1
}
func c94DeltaEncode(ctx context.Context, in al.Inputs) (any, error) {
	a, e := c94Array(in["values"])
	if e != nil {
		return nil, e
	}
	w := &c94Bits{}
	prev, delta := new(big.Int), new(big.Int)
	for i, v := range a {
		if ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		x := big.NewInt(v)
		d := new(big.Int).Sub(x, prev)
		z := d
		if i >= 2 {
			z = new(big.Int).Sub(d, delta)
		}
		y := c94BigZZ(z)
		tag := c94Tag(y)
		if tag < 0 {
			return c94Err(al.Invalid)
		}
		n := c94Widths[tag]
		if !w.put(uint64(tag), 3) {
			return c94Err(al.Limit)
		}
		if n > 64 {
			if !w.put(new(big.Int).Rsh(new(big.Int).Set(y), 64).Uint64(), n-64) {
				return c94Err(al.Limit)
			}
			n = 64
		}
		if !w.put(y.Uint64(), n) {
			return c94Err(al.Limit)
		}
		prev = x
		delta = d
	}
	return w.stream(len(a)), nil
}
func c94DeltaDecode(ctx context.Context, in al.Inputs) (any, error) {
	w, count, e := c94Read(in["stream"], c94MaxValues)
	if e != nil {
		return nil, e
	}
	a := []any{}
	prev, delta := new(big.Int), new(big.Int)
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		tag, ok := w.get(3)
		if !ok || tag >= uint64(len(c94Widths)) {
			return c94Err(al.Invalid)
		}
		n := c94Widths[tag]
		y := new(big.Int)
		if n > 64 {
			v, ok := w.get(n - 64)
			if !ok {
				return c94Err(al.Invalid)
			}
			y.SetUint64(v)
			y.Lsh(y, 64)
			n = 64
		}
		v, ok := w.get(n)
		if !ok {
			return c94Err(al.Invalid)
		}
		y.Or(y, new(big.Int).SetUint64(v))
		if c94Tag(y) != int(tag) {
			return c94Err(al.Invalid)
		}
		d := c94BigUnZZ(y)
		if i >= 2 {
			d.Add(d, delta)
		}
		x := new(big.Int).Add(prev, d)
		if !x.IsInt64() {
			return c94Err(al.Invalid)
		}
		a = append(a, x.Int64())
		prev = x
		delta = d
	}
	if w.pos != w.n {
		return c94Err(al.Invalid)
	}
	return al.Inputs{"values": a}, nil
}
func c94MTF(ctx context.Context, v any, decode bool) (any, error) {
	b, e := c94Base(v, c94MaxBytes)
	if e != nil {
		return nil, e
	}
	a := make([]byte, 256)
	for i := range a {
		a[i] = byte(i)
	}
	out := make([]byte, len(b))
	for i, x := range b {
		if i%64 == 0 && ctx.Err() != nil {
			return c94Err(al.Canceled)
		}
		j := int(x)
		if !decode {
			j = 0
			for a[j] != x {
				j++
			}
			out[i] = byte(j)
		} else {
			out[i] = a[j]
		}
		v := a[j]
		copy(a[1:j+1], a[:j])
		a[0] = v
	}
	if decode {
		return al.Inputs{"data_base64": c94B64(out)}, nil
	}
	return al.Inputs{"indices_base64": c94B64(out)}, nil
}
func c94MTFEncode(ctx context.Context, in al.Inputs) (any, error) {
	return c94MTF(ctx, in["data_base64"], false)
}
func c94MTFDecode(ctx context.Context, in al.Inputs) (any, error) {
	return c94MTF(ctx, in["indices_base64"], true)
}
