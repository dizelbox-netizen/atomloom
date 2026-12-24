package std

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func w59TestB(b ...byte) string { return base64.StdEncoding.EncodeToString(b) }
func TestTransferWave59Erasure(t *testing.T) {
	in := al.Inputs{"data": []any{w59TestB(1, 2, 3), w59TestB(4, 5, 6), w59TestB(7, 8, 9)}, "parity_count": int64(2)}
	got, e := w59ErasureBuild(t.Context(), in)
	if e != nil {
		t.Fatal(e)
	}
	want := got.(al.Inputs)
	all := want["shards"].([]any)
	if !reflect.DeepEqual(all, []any{"AQID", "BAUG", "BwgJ", "d0TK", "oIHe"}) {
		t.Fatal("independent field golden", all)
	}
	// Cauchy coefficients are independently checked by field equation.
	for i := 0; i < 5; i++ {
		for j, c := range w59MatrixRow(i, 3) {
			if i < 3 {
				if (i == j) != (c == 1) {
					t.Fatal(i, j, c)
				}
			} else if w59Mul(c, byte(j)^byte(16+i-3)) != 1 {
				t.Fatal(i, j, c)
			}
		}
	}
	for i := 0; i < len(all); i++ {
		for j := i; j < len(all); j++ {
			damaged := append([]any{}, all...)
			damaged[i] = nil
			damaged[j] = nil
			result, e := w59ErasureRecover(t.Context(), al.Inputs{"shards": damaged, "data_count": int64(3), "parity_count": int64(2)})
			if e != nil || !reflect.DeepEqual(result, want) {
				t.Fatal(i, j, result, e)
			}
		}
	}
	bad := append([]any{}, all...)
	bad[4] = w59TestB(9, 9, 9)
	if result, e := w59ErasureRecover(t.Context(), al.Inputs{"shards": bad, "data_count": int64(3), "parity_count": int64(2)}); result != nil || !al.Is(e, al.Conflict) {
		t.Fatal(result, e)
	}
}
func TestTransferWave59HammingExhaustive(t *testing.T) {
	for _, data := range []string{w59TestB(0, 0, 0, 0, 0, 0, 0, 0), w59TestB(0, 1, 2, 3, 4, 5, 6, 255)} {
		result, e := w59HammingEncode(t.Context(), al.Inputs{"data_base64": data})
		if e != nil {
			t.Fatal(e)
		}
		if data == w59TestB(0, 1, 2, 3, 4, 5, 6, 255) && result.(al.Inputs)["code_base64"] != "QQEIEAwQFBv/" {
			t.Fatal("independent Hamming golden", result)
		}
		raw, e := base64.StdEncoding.DecodeString(result.(al.Inputs)["code_base64"].(string))
		if e != nil || len(raw) != 9 {
			t.Fatal(raw, e)
		}
		for i := -1; i < 72; i++ {
			for j := i; j < 72; j++ {
				if i == -1 && j != -1 {
					continue
				}
				code := append([]byte{}, raw...)
				if i >= 0 {
					code[i/8] ^= 1 << uint(7-i%8)
				}
				if j != i {
					code[j/8] ^= 1 << uint(7-j%8)
				}
				got, e := w59HammingDecode(t.Context(), al.Inputs{"code_base64": w59B64(code)})
				if e != nil {
					t.Fatal(e)
				}
				m := got.(al.Inputs)
				rows := m["words"].([]any)
				if len(rows) != 1 {
					t.Fatal(got)
				}
				r := rows[0].(al.Inputs)
				var state string
				var bit any
				if i < 0 {
					state = "clean"
				} else if i == j {
					state = "corrected"
					bit = int64(i + 1)
				} else {
					state = "uncorrectable"
				}
				if r["state"] != state || r["corrected_bit"] != bit {
					t.Fatal(i, j, got)
				}
				if state == "uncorrectable" {
					if m["decodable"] != false || m["data_base64"] != nil {
						t.Fatal(got)
					}
				} else if m["decodable"] != true || m["data_base64"] != data {
					t.Fatal(got)
				}
			}
		}
	}
}
func TestTransferWave59Merkle(t *testing.T) {
	gold, e := w59MerkleBuild(t.Context(), al.Inputs{"leaves": []any{"", "YQ==", "Yg=="}, "index": int64(1)})
	if e != nil || gold.(al.Inputs)["root"] != "528ad604b39aad881571ae877550fd886e273b0f2815fabffe45decd6c62f53d" {
		t.Fatal(gold, e)
	}
	for count := 1; count <= 17; count++ {
		leaves := []any{}
		for i := 0; i < count; i++ {
			if i%3 == 0 {
				leaves = append(leaves, "")
			} else {
				leaves = append(leaves, w59TestB(byte(i)))
			}
		}
		for i := range leaves {
			result, e := w59MerkleBuild(t.Context(), al.Inputs{"leaves": leaves, "index": int64(i)})
			if e != nil {
				t.Fatal(e)
			}
			m := result.(al.Inputs)
			in := al.Inputs{"leaf_base64": leaves[i], "index": int64(i), "count": int64(count), "siblings": m["siblings"], "expected_root": m["root"]}
			got, e := w59MerkleVerify(t.Context(), in)
			if e != nil || got != true {
				t.Fatal(count, i, got, e)
			}
			in["leaf_base64"] = w59TestB(255)
			got, e = w59MerkleVerify(t.Context(), in)
			if e != nil || got != false {
				t.Fatal(count, i, got, e)
			}
		}
	}
}
func TestTransferWave59RollingChunks(t *testing.T) {
	ref := []byte("abcdefghABCDEFGHabcdefgh!")
	target := []byte("xabcdefghABCDEFGHabcdefgh")
	got, e := w59Rolling(t.Context(), al.Inputs{"reference_base64": w59B64(ref), "target_base64": w59B64(target), "block_size": int64(8)})
	if e != nil {
		t.Fatal(e)
	}
	matches := []any{}
	for off := 0; off+8 <= len(target); off++ {
		for j := 0; j < len(ref)/8; j++ {
			if string(target[off:off+8]) == string(ref[j*8:j*8+8]) {
				matches = append(matches, al.Inputs{"reference_block": int64(j), "reference_start": int64(j * 8), "target_start": int64(off), "sha256": w59Hash(target[off : off+8])})
			}
		}
	}
	if !reflect.DeepEqual(got, al.Inputs{"block_size": int64(8), "reference_blocks": int64(3), "ignored_reference_tail_bytes": int64(1), "matches": matches}) {
		t.Fatal(got, matches)
	}
	data := make([]byte, 401)
	for i := range data {
		data[i] = byte(i*31 + 7)
	}
	report, e := w59Chunks(t.Context(), al.Inputs{"data_base64": w59B64(data), "min_size": int64(32), "max_size": int64(64), "mask_bits": int64(4)})
	if e != nil {
		t.Fatal(e)
	}
	// Independent direct hash recomputation from the last 32 bytes; no rolling subtraction.
	want := []any{}
	start := 0
	for i := range data {
		var hash uint64
		for j := max(start, i-31); j <= i; j++ {
			hash = hash*257 + uint64(data[j]) + 1
		}
		n := i + 1 - start
		reason := ""
		if n >= 64 {
			reason = "max"
		} else if n >= 32 && hash&15 == 0 {
			reason = "hash"
		} else if i+1 == len(data) {
			reason = "end"
		}
		if reason != "" {
			want = append(want, al.Inputs{"start": int64(start), "end": int64(i + 1), "sha256": w59Hash(data[start : i+1]), "reason": reason})
			start = i + 1
		}
	}
	if !reflect.DeepEqual(report, want) {
		t.Fatal(report, want)
	}
}
func TestTransferWave59Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w59ErasureBuild, al.Inputs{"data": []any{"YQ==", ""}, "parity_count": int64(1)}, al.Invalid},
		{w59ErasureBuild, al.Inputs{"data": []any{"YR==", "YQ=="}, "parity_count": int64(1)}, al.Invalid},
		{w59ErasureRecover, al.Inputs{"shards": []any{nil, nil}, "data_count": int64(2), "parity_count": int64(1)}, al.Invalid},
		{w59HammingEncode, al.Inputs{"data_base64": "YQ=="}, al.Invalid},
		{w59HammingDecode, al.Inputs{"code_base64": "YQ=="}, al.Invalid},
		{w59MerkleBuild, al.Inputs{"leaves": []any{}, "index": int64(0)}, al.Invalid},
		{w59MerkleVerify, al.Inputs{"leaf_base64": "", "index": int64(0), "count": int64(1), "siblings": []any{}, "expected_root": "ABC"}, al.Invalid},
		{w59Rolling, al.Inputs{"reference_base64": "", "target_base64": "", "block_size": int64(7)}, al.Invalid},
		{w59Chunks, al.Inputs{"data_base64": "", "min_size": int64(31), "max_size": int64(64), "mask_bits": int64(4)}, al.Invalid},
	} {
		got, e := c.fn(t.Context(), c.in)
		if got != nil || !al.Is(e, c.code) {
			t.Fatal(c.in, got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := w59MerkleBuild(ctx, al.Inputs{"leaves": []any{""}, "index": int64(0)}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
