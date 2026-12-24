package std

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerTransferIntegrityWave59(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"encoding.build_systematic_erasure_shards", al.Ports{"data": al.Array, "parity_count": al.Int}, al.Object, w59ErasureBuild},
		{"encoding.recover_systematic_erasure_shards", al.Ports{"shards": al.Array, "data_count": al.Int, "parity_count": al.Int}, al.Object, w59ErasureRecover},
		{"encoding.encode_hamming_secded_words", al.Ports{"data_base64": al.String}, al.Object, w59HammingEncode},
		{"encoding.decode_hamming_secded_words", al.Ports{"code_base64": al.String}, al.Object, w59HammingDecode},
		{"digest.build_saved_merkle_leaf_proof", al.Ports{"leaves": al.Array, "index": al.Int}, al.Object, w59MerkleBuild},
		{"digest.verify_saved_merkle_leaf_proof", al.Ports{"leaf_base64": al.String, "index": al.Int, "count": al.Int, "siblings": al.Array, "expected_root": al.String}, al.Bool, w59MerkleVerify},
		{"binary.locate_rolling_block_matches", al.Ports{"reference_base64": al.String, "target_base64": al.String, "block_size": al.Int}, al.Object, w59Rolling},
		{"binary.plan_content_defined_chunks", al.Ports{"data_base64": al.String, "min_size": al.Int, "max_size": al.Int, "mask_bits": al.Int}, al.Records, w59Chunks},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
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
func w59Bytes(v any, max int) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(max) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > max {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func w59B64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
func w59Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w59Hash(b []byte) string { d := sha256.Sum256(b); return hex.EncodeToString(d[:]) }
func w59Digest(v any) ([32]byte, error) {
	var x [32]byte
	s, ok := v.(string)
	if !ok || len(s) != 64 {
		return x, al.Reject(al.Invalid)
	}
	b, e := hex.DecodeString(s)
	if e != nil || hex.EncodeToString(b) != s {
		return x, al.Reject(al.Invalid)
	}
	copy(x[:], b)
	return x, nil
}

// GF(256) polynomial x^8+x^4+x^3+x^2+1 (0x11d).
func w59Mul(a, b byte) byte {
	var v byte
	for b != 0 {
		if b&1 != 0 {
			v ^= a
		}
		hi := a&128 != 0
		a <<= 1
		if hi {
			a ^= 0x1d
		}
		b >>= 1
	}
	return v
}
func w59Inv(a byte) byte {
	// Only nonzero field elements are inverted by callers.
	v := byte(1)
	for n := 254; n > 0; n >>= 1 {
		if n&1 != 0 {
			v = w59Mul(v, a)
		}
		a = w59Mul(a, a)
	}
	return v
}
func w59MatrixRow(i, k int) []byte {
	r := make([]byte, k)
	if i < k {
		r[i] = 1
		return r
	}
	for j := range r {
		r[j] = w59Inv(byte(j) ^ byte(16+i-k))
	}
	return r
}
func w59ErasureDims(k, p int64) error {
	if k < 2 || p < 1 {
		return al.Reject(al.Invalid)
	}
	if k > 12 || p > 4 {
		return al.Reject(al.Limit)
	}
	return nil
}
func w59Combine(ctx context.Context, coeff []byte, data [][]byte, n int) ([]byte, error) {
	b := make([]byte, n)
	for j, c := range coeff {
		if c == 0 {
			continue
		}
		for i, v := range data[j] {
			if i%1024 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b[i] ^= w59Mul(c, v)
		}
	}
	return b, nil
}
func w59ShardOutput(data [][]byte, k, p, n int) al.Inputs {
	shards := make([]any, len(data))
	for i, b := range data {
		shards[i] = w59B64(b)
	}
	return al.Inputs{"recoverable": true, "data_count": int64(k), "parity_count": int64(p), "shard_bytes": int64(n), "shards": shards}
}
func w59ErasureBuild(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w59Array(in["data"], 12)
	if e != nil {
		return nil, e
	}
	p, ok := in["parity_count"].(int64)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	k := len(raw)
	if e = w59ErasureDims(int64(k), p); e != nil {
		return nil, e
	}
	data := [][]byte{}
	n := 0
	for i, v := range raw {
		b, e := w59Bytes(v, 8192)
		if e != nil {
			return nil, e
		}
		if len(b) == 0 || i > 0 && len(b) != n {
			return nil, al.Reject(al.Invalid)
		}
		n = len(b)
		data = append(data, b)
	}
	all := slices.Clone(data)
	for i := k; i < k+int(p); i++ {
		b, e := w59Combine(ctx, w59MatrixRow(i, k), data, n)
		if e != nil {
			return nil, e
		}
		all = append(all, b)
	}
	return w59ShardOutput(all, k, int(p), n), nil
}
func w59InvertMatrix(ctx context.Context, rows [][]byte) ([][]byte, error) {
	k := len(rows)
	a := make([][]byte, k)
	for i, r := range rows {
		a[i] = make([]byte, 2*k)
		copy(a[i], r)
		a[i][k+i] = 1
	}
	for i := 0; i < k; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		pivot := i
		for pivot < k && a[pivot][i] == 0 {
			pivot++
		}
		if pivot == k {
			return nil, al.Reject(al.Invalid)
		}
		a[i], a[pivot] = a[pivot], a[i]
		inv := w59Inv(a[i][i])
		for j := 0; j < 2*k; j++ {
			a[i][j] = w59Mul(a[i][j], inv)
		}
		for l := 0; l < k; l++ {
			if l == i || a[l][i] == 0 {
				continue
			}
			f := a[l][i]
			for j := 0; j < 2*k; j++ {
				a[l][j] ^= w59Mul(f, a[i][j])
			}
		}
	}
	out := make([][]byte, k)
	for i := range a {
		out[i] = a[i][k:]
	}
	return out, nil
}
func w59ErasureRecover(ctx context.Context, in al.Inputs) (any, error) {
	k, a := in["data_count"].(int64)
	p, b := in["parity_count"].(int64)
	if !a || !b {
		return nil, al.Reject(al.Invalid)
	}
	if e := w59ErasureDims(k, p); e != nil {
		return nil, e
	}
	raw, e := w59Array(in["shards"], 16)
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) != k+p {
		return nil, al.Reject(al.Invalid)
	}
	known := make([][]byte, len(raw))
	chosen := [][]byte{}
	matrix := [][]byte{}
	n := 0
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v == nil {
			continue
		}
		s, e := w59Bytes(v, 8192)
		if e != nil {
			return nil, e
		}
		if len(s) == 0 || n != 0 && len(s) != n {
			return nil, al.Reject(al.Invalid)
		}
		n = len(s)
		known[i] = s
		if int64(len(chosen)) < k {
			chosen = append(chosen, s)
			matrix = append(matrix, w59MatrixRow(i, int(k)))
		}
	}
	if int64(len(chosen)) < k {
		return al.Inputs{"recoverable": false, "data_count": k, "parity_count": p, "shard_bytes": int64(n), "shards": nil}, nil
	}
	inv, e := w59InvertMatrix(ctx, matrix)
	if e != nil {
		return nil, e
	}
	data := [][]byte{}
	for _, row := range inv {
		s, e := w59Combine(ctx, row, chosen, n)
		if e != nil {
			return nil, e
		}
		data = append(data, s)
	}
	all := slices.Clone(data)
	for i := int(k); i < len(raw); i++ {
		s, e := w59Combine(ctx, w59MatrixRow(i, int(k)), data, n)
		if e != nil {
			return nil, e
		}
		all = append(all, s)
	}
	for i, s := range known {
		if s != nil && !bytes.Equal(s, all[i]) {
			return nil, al.Reject(al.Conflict)
		}
	}
	return w59ShardOutput(all, int(k), int(p), n), nil
}
func w59GetBit(b []byte, i int) byte { return (b[i/8] >> uint(7-i%8)) & 1 }
func w59SetBit(b []byte, i int, v byte) {
	if v != 0 {
		b[i/8] |= 1 << uint(7-i%8)
	}
}
func w59IsParity(pos int) bool { return pos&(pos-1) == 0 }
func w59HammingEncode(ctx context.Context, in al.Inputs) (any, error) {
	data, e := w59Bytes(in["data_base64"], 8192)
	if e != nil {
		return nil, e
	}
	if len(data)%8 != 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]byte, len(data)/8*9)
	for w := 0; w < len(data)/8; w++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		src := data[w*8 : w*8+8]
		dst := out[w*9 : w*9+9]
		j := 0
		syndrome := 0
		var odd byte
		for pos := 1; pos <= 71; pos++ {
			if w59IsParity(pos) {
				continue
			}
			v := w59GetBit(src, j)
			j++
			w59SetBit(dst, pos-1, v)
			if v != 0 {
				syndrome ^= pos
				odd ^= 1
			}
		}
		for p := 1; p <= 64; p *= 2 {
			if syndrome&p != 0 {
				w59SetBit(dst, p-1, 1)
				odd ^= 1
			}
		}
		w59SetBit(dst, 71, odd)
	}
	return al.Inputs{"word_count": int64(len(data) / 8), "code_base64": w59B64(out)}, nil
}
func w59HammingDecode(ctx context.Context, in al.Inputs) (any, error) {
	code, e := w59Bytes(in["code_base64"], 9216)
	if e != nil {
		return nil, e
	}
	if len(code)%9 != 0 {
		return nil, al.Reject(al.Invalid)
	}
	data := make([]byte, len(code)/9*8)
	reports := []any{}
	all := true
	for w := 0; w < len(code)/9; w++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		src := slices.Clone(code[w*9 : w*9+9])
		dst := data[w*8 : w*8+8]
		syn := 0
		var odd byte
		for pos := 1; pos <= 72; pos++ {
			v := w59GetBit(src, pos-1)
			odd ^= v
			if pos <= 71 && v != 0 {
				syn ^= pos
			}
		}
		state := "clean"
		var corrected any
		if syn != 0 || odd != 0 {
			if odd == 0 || syn > 71 {
				state = "uncorrectable"
				all = false
			} else {
				pos := syn
				if pos == 0 {
					pos = 72
				}
				src[(pos-1)/8] ^= 1 << uint(7-(pos-1)%8)
				state = "corrected"
				corrected = int64(pos)
			}
		}
		if state != "uncorrectable" {
			j := 0
			for pos := 1; pos <= 71; pos++ {
				if !w59IsParity(pos) {
					w59SetBit(dst, j, w59GetBit(src, pos-1))
					j++
				}
			}
		}
		reports = append(reports, al.Inputs{"word": int64(w), "state": state, "corrected_bit": corrected})
	}
	var result any
	if all {
		result = w59B64(data)
	}
	return al.Inputs{"decodable": all, "data_base64": result, "words": reports}, nil
}
func w59WriteU64(b []byte, v uint64) []byte {
	var a [8]byte
	binary.BigEndian.PutUint64(a[:], v)
	return append(b, a[:]...)
}
func w59Leaf(index int, b []byte) [32]byte {
	frame := w59WriteU64([]byte{0}, uint64(index))
	frame = w59WriteU64(frame, uint64(len(b)))
	frame = append(frame, b...)
	return sha256.Sum256(frame)
}
func w59Node(a, b [32]byte) [32]byte {
	var frame [65]byte
	frame[0] = 1
	copy(frame[1:33], a[:])
	copy(frame[33:], b[:])
	return sha256.Sum256(frame[:])
}
func w59Root(count int, node [32]byte) [32]byte {
	frame := w59WriteU64([]byte{2}, uint64(count))
	return sha256.Sum256(append(frame, node[:]...))
}
func w59Tree(ctx context.Context, leaves [][32]byte, offset, index int, proof *[][32]byte) ([32]byte, error) {
	var zero [32]byte
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if len(leaves) == 1 {
		return leaves[0], nil
	}
	mid := len(leaves) / 2
	a, e := w59Tree(ctx, leaves[:mid], offset, index, proof)
	if e != nil {
		return zero, e
	}
	b, e := w59Tree(ctx, leaves[mid:], offset+mid, index, proof)
	if e != nil {
		return zero, e
	}
	if index >= offset && index < offset+len(leaves) {
		if index < offset+mid {
			*proof = append(*proof, b)
		} else {
			*proof = append(*proof, a)
		}
	}
	return w59Node(a, b), nil
}
func w59MerkleBuild(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := w59Array(in["leaves"], 128)
	if e != nil {
		return nil, e
	}
	index, ok := in["index"].(int64)
	if !ok || index < 0 || index >= int64(len(raw)) {
		return nil, al.Reject(al.Invalid)
	}
	leaves := [][32]byte{}
	total := 0
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, e := w59Bytes(v, 4096)
		if e != nil {
			return nil, e
		}
		total += len(b)
		if total > 256<<10 {
			return nil, al.Reject(al.Limit)
		}
		leaves = append(leaves, w59Leaf(i, b))
	}
	proof := [][32]byte{}
	node, e := w59Tree(ctx, leaves, 0, int(index), &proof)
	if e != nil {
		return nil, e
	}
	root := w59Root(len(leaves), node)
	siblings := []any{}
	for _, v := range proof {
		siblings = append(siblings, hex.EncodeToString(v[:]))
	}
	return al.Inputs{"root": hex.EncodeToString(root[:]), "count": int64(len(leaves)), "index": index, "siblings": siblings}, nil
}
func w59MerkleVerify(ctx context.Context, in al.Inputs) (any, error) {
	count, a := in["count"].(int64)
	index, b := in["index"].(int64)
	if !a || !b || count < 1 || index < 0 || index >= count {
		return nil, al.Reject(al.Invalid)
	}
	if count > 128 {
		return nil, al.Reject(al.Limit)
	}
	expected, e := w59Digest(in["expected_root"])
	if e != nil {
		return nil, e
	}
	leaf, e := w59Bytes(in["leaf_base64"], 4096)
	if e != nil {
		return nil, e
	}
	raw, e := w59Array(in["siblings"], 7)
	if e != nil {
		return nil, e
	}
	// Descend shape using externally supplied exact index/count, then reverse
	// directions to reconstruct from the leaf-up proof. No user direction bits.
	dirs := []bool{}
	n, i := int(count), int(index)
	for n > 1 {
		mid := n / 2
		if i < mid {
			dirs = append(dirs, true)
			n = mid
		} else {
			dirs = append(dirs, false)
			i -= mid
			n -= mid
		}
	}
	if len(raw) != len(dirs) {
		return nil, al.Reject(al.Invalid)
	}
	node := w59Leaf(int(index), leaf)
	for j, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sib, e := w59Digest(v)
		if e != nil {
			return nil, e
		}
		if dirs[len(dirs)-1-j] {
			node = w59Node(node, sib)
		} else {
			node = w59Node(sib, node)
		}
	}
	return w59Root(int(count), node) == expected, nil
}

// Rolling checksum: A=sum(bytes), B=sum((n-i)*bytes[i]), modulo 65521.
const w59Mod = int64(65521)

func w59Weak(b []byte) (int64, int64) {
	var a, c int64
	for i, x := range b {
		a = (a + int64(x)) % w59Mod
		c = (c + int64(len(b)-i)*int64(x)) % w59Mod
	}
	return a, c
}
func w59Normal(v int64) int64 {
	v %= w59Mod
	if v < 0 {
		v += w59Mod
	}
	return v
}
func w59Rolling(ctx context.Context, in al.Inputs) (any, error) {
	ref, e := w59Bytes(in["reference_base64"], 128<<10)
	if e != nil {
		return nil, e
	}
	target, e := w59Bytes(in["target_base64"], 128<<10)
	if e != nil {
		return nil, e
	}
	size, ok := in["block_size"].(int64)
	if !ok || size < 8 {
		return nil, al.Reject(al.Invalid)
	}
	if size > 4096 {
		return nil, al.Reject(al.Limit)
	}
	n := int(size)
	count := len(ref) / n
	if count > 1024 {
		return nil, al.Reject(al.Limit)
	}
	type weak struct{ a, b int64 }
	type entry struct {
		hash  [32]byte
		index int
	}
	index := map[weak][]entry{}
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		block := ref[i*n : (i+1)*n]
		a, b := w59Weak(block)
		k := weak{a, b}
		index[k] = append(index[k], entry{sha256.Sum256(block), i})
	}
	matches := []any{}
	work := 0
	if len(target) >= n {
		a, b := w59Weak(target[:n])
		for i := 0; i <= len(target)-n; i++ {
			if i%256 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			candidates := index[weak{a, b}]
			if len(candidates) > 0 {
				window := target[i : i+n]
				digest := sha256.Sum256(window)
				for _, c := range candidates {
					work++
					if work > 1000000 {
						return nil, al.Reject(al.Limit)
					}
					if c.hash == digest && bytes.Equal(window, ref[c.index*n:(c.index+1)*n]) {
						if len(matches) >= 4096 {
							return nil, al.Reject(al.Limit)
						}
						matches = append(matches, al.Inputs{"reference_block": int64(c.index), "reference_start": int64(c.index * n), "target_start": int64(i), "sha256": hex.EncodeToString(digest[:])})
					}
				}
			}
			if i < len(target)-n {
				old, newByte := int64(target[i]), int64(target[i+n])
				a = w59Normal(a - old + newByte)
				b = w59Normal(b - size*old + a)
			}
		}
	}
	return al.Inputs{"block_size": size, "reference_blocks": int64(count), "ignored_reference_tail_bytes": int64(len(ref) % n), "matches": matches}, nil
}
func w59Chunks(ctx context.Context, in al.Inputs) (any, error) {
	data, e := w59Bytes(in["data_base64"], 256<<10)
	if e != nil {
		return nil, e
	}
	mi, a := in["min_size"].(int64)
	ma, b := in["max_size"].(int64)
	mb, c := in["mask_bits"].(int64)
	if !a || !b || !c || mi < 32 || ma < mi || mb < 4 {
		return nil, al.Reject(al.Invalid)
	}
	if mi > 4096 || ma > 16384 || mb > 16 {
		return nil, al.Reject(al.Limit)
	}
	const window = 32
	const base = uint64(257)
	power := uint64(1)
	for j := 0; j < window; j++ {
		power *= base
	}
	mask := uint64(1<<mb) - 1
	start := 0
	var state uint64
	out := []any{}
	for i, v := range data {
		if i%1024 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		state = state*base + uint64(v) + 1
		if i-start >= window {
			state -= (uint64(data[i-window]) + 1) * power
		}
		length := i + 1 - start
		reason := ""
		if int64(length) >= ma {
			reason = "max"
		} else if int64(length) >= mi && state&mask == 0 {
			reason = "hash"
		} else if i+1 == len(data) {
			reason = "end"
		}
		if reason != "" {
			out = append(out, al.Inputs{"start": int64(start), "end": int64(i + 1), "sha256": w59Hash(data[start : i+1]), "reason": reason})
			start = i + 1
			state = 0
		}
	}
	return out, nil
}
