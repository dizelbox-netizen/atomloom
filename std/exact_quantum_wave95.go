package std

import (
	"context"
	"encoding/json"
	"math/big"
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerQuantumWave95(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		run   func(context.Context, al.Inputs) (any, error)
	}{
		{"quantum.clifford_basis_statevector_int", al.Ports{"qubits": al.Int, "basis": al.Int, "gates": al.Records}, q95Circuit},
		{"quantum.basis_subset_marginals_int", al.Ports{"state": al.Object, "subset": al.Array}, q95Marginal},
		{"quantum.pauli_expectation_int", al.Ports{"state": al.Object, "pauli": al.String}, q95Expectation},
		{"quantum.reduced_density_matrix_int", al.Ports{"state": al.Object, "subset": al.Array}, q95Density},
		{"quantum.pure_bipartition_schmidt_rank_int", al.Ports{"state": al.Object, "subset": al.Array}, q95Schmidt},
		{"quantum.stabilizer_commutation_rank_int", al.Ports{"qubits": al.Int, "generators": al.Records}, q95Stabilizer},
		{"quantum.pauli_error_syndrome_int", al.Ports{"qubits": al.Int, "generators": al.Records, "error": al.String}, q95Syndrome},
		{"quantum.minimum_weight_pauli_syndrome_int", al.Ports{"qubits": al.Int, "generators": al.Records, "syndrome": al.Array}, q95Decode},
		{"quantum.css_logical_distances_int", al.Ports{"qubits": al.Int, "x_checks": al.Array, "z_checks": al.Array}, q95CSS},
		{"quantum.clifford_conjugate_pauli_int", al.Ports{"pauli": al.String, "sign": al.Int, "gates": al.Records}, q95Conjugate},
		{"quantum.pure_state_fidelity_int", al.Ports{"left": al.Object, "right": al.Object}, q95Fidelity},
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
func q95Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func q95Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func q95Rows(v any, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}

type q95Amp struct{ r, i int64 }

func q95Add(a, b q95Amp) q95Amp { return q95Amp{a.r + b.r, a.i + b.i} }
func q95Neg(a q95Amp) q95Amp    { return q95Amp{-a.r, -a.i} }
func q95Phase(a q95Amp, p uint) q95Amp {
	switch p % 4 {
	case 0:
		return a
	case 1:
		return q95Amp{-a.i, a.r}
	case 2:
		return q95Neg(a)
	default:
		return q95Amp{a.i, -a.r}
	}
}
func q95Norm(a q95Amp) *big.Int {
	x, y := big.NewInt(a.r), big.NewInt(a.i)
	return new(big.Int).Add(x.Mul(x, x), y.Mul(y, y))
}
func q95NormAll(a []q95Amp) *big.Int {
	n := new(big.Int)
	for _, v := range a {
		n.Add(n, q95Norm(v))
	}
	return n
}

type q95Gate struct {
	op   string
	a, b int
}

func q95Gates(v any, n int) ([]q95Gate, error) {
	a, e := q95Rows(v, 32)
	if e != nil {
		return nil, e
	}
	out := []q95Gate{}
	for _, v := range a {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		op, O := o["op"].(string)
		ts, T := o["targets"].([]any)
		if !O || !T {
			return nil, al.Reject(al.Invalid)
		}
		count := 1
		switch op {
		case "H", "X", "Y", "Z", "S":
		case "CNOT", "CZ", "SWAP":
			count = 2
		default:
			return nil, al.Reject(al.Invalid)
		}
		if len(ts) != count {
			return nil, al.Reject(al.Invalid)
		}
		x, ok := ts[0].(int64)
		if !ok || x < 0 || x >= int64(n) {
			return nil, al.Reject(al.Invalid)
		}
		g := q95Gate{op, int(x), 0}
		if count == 2 {
			y, ok := ts[1].(int64)
			if !ok || y < 0 || y >= int64(n) || y == x {
				return nil, al.Reject(al.Invalid)
			}
			g.b = int(y)
		}
		out = append(out, g)
	}
	return out, nil
}
func q95Circuit(ctx context.Context, in al.Inputs) (any, error) {
	n, A := q95Int(in, "qubits", 1, 8)
	if !A {
		return q95Err(al.Invalid)
	}
	basis, B := q95Int(in, "basis", 0, (1<<uint(n))-1)
	if !B {
		return q95Err(al.Invalid)
	}
	gates, e := q95Gates(in["gates"], int(n))
	if e != nil {
		return nil, e
	}
	a := make([]q95Amp, 1<<uint(n))
	a[basis].r = 1
	h := uint(0)
	for _, g := range gates {
		if ctx.Err() != nil {
			return q95Err(al.Canceled)
		}
		x, y := 1<<uint(g.a), 1<<uint(g.b)
		b := make([]q95Amp, len(a))
		if g.op == "H" {
			h++
			for j := range a {
				if j&x == 0 {
					b[j] = q95Add(a[j], a[j|x])
					b[j|x] = q95Add(a[j], q95Neg(a[j|x]))
				}
			}
		} else {
			for j, v := range a {
				k := j
				p := uint(0)
				switch g.op {
				case "X":
					k ^= x
				case "Y":
					k ^= x
					p = 1
					if j&x != 0 {
						p = 3
					}
				case "Z":
					if j&x != 0 {
						p = 2
					}
				case "S":
					if j&x != 0 {
						p = 1
					}
				case "CNOT":
					if j&x != 0 {
						k ^= y
					}
				case "CZ":
					if j&x != 0 && j&y != 0 {
						p = 2
					}
				case "SWAP":
					if (j&x == 0) != (j&y == 0) {
						k ^= x | y
					}
				}
				b[k] = q95Phase(v, p)
			}
		}
		a = b
	}
	out := []any{}
	for _, v := range a {
		out = append(out, al.Inputs{"real": v.r, "imag": v.i})
	}
	norm := new(big.Int).Lsh(big.NewInt(1), h)
	if q95NormAll(a).Cmp(norm) != 0 {
		return q95Err(al.Invalid)
	}
	return al.Inputs{"qubits": n, "amplitudes": out, "norm_squared": norm.String()}, nil
}

type q95State struct {
	n    int
	a    []q95Amp
	norm *big.Int
}

func q95Read(v any) (q95State, error) {
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 3 {
		return q95State{}, al.Reject(al.Invalid)
	}
	n, N := q95Int(o, "qubits", 1, 8)
	a, A := o["amplitudes"].([]any)
	s, S := o["norm_squared"].(string)
	if !N || !A || !S || len(a) != 1<<uint(n) || len(s) < 1 || len(s) > 42 {
		return q95State{}, al.Reject(al.Invalid)
	}
	norm, ok := new(big.Int).SetString(s, 10)
	if !ok || norm.Sign() <= 0 || norm.String() != s {
		return q95State{}, al.Reject(al.Invalid)
	}
	z := q95State{int(n), make([]q95Amp, len(a)), norm}
	for i, v := range a {
		x, ok := v.(al.Inputs)
		if !ok || len(x) != 2 {
			return q95State{}, al.Reject(al.Invalid)
		}
		r, R := x["real"].(int64)
		j, J := x["imag"].(int64)
		if !R || !J {
			return q95State{}, al.Reject(al.Invalid)
		}
		z.a[i] = q95Amp{r, j}
	}
	if q95NormAll(z.a).Cmp(norm) != 0 {
		return q95State{}, al.Reject(al.Invalid)
	}
	return z, nil
}
func q95Subset(v any, n int) ([]int, error) {
	a, e := q95Rows(v, n)
	if e != nil {
		return nil, e
	}
	out := []int{}
	used := 0
	for _, v := range a {
		x, ok := v.(int64)
		if !ok || x < 0 || x >= int64(n) || used&(1<<uint(x)) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		used |= 1 << uint(x)
		out = append(out, int(x))
	}
	return out, nil
}
func q95Project(i int, sub []int) int {
	r := 0
	for j, q := range sub {
		r |= (i >> uint(q) & 1) << uint(j)
	}
	return r
}
func q95Rest(n int, sub []int) []int {
	used := 0
	for _, v := range sub {
		used |= 1 << uint(v)
	}
	out := []int{}
	for i := 0; i < n; i++ {
		if used&(1<<uint(i)) == 0 {
			out = append(out, i)
		}
	}
	return out
}
func q95RS(n, d *big.Int) string { return new(big.Rat).SetFrac(n, d).RatString() }
func q95Marginal(ctx context.Context, in al.Inputs) (any, error) {
	s, e := q95Read(in["state"])
	if e != nil {
		return nil, e
	}
	sub, e := q95Subset(in["subset"], s.n)
	if e != nil {
		return nil, e
	}
	m := make([]*big.Int, 1<<uint(len(sub)))
	for i := range m {
		m[i] = new(big.Int)
	}
	for i, v := range s.a {
		m[q95Project(i, sub)].Add(m[q95Project(i, sub)], q95Norm(v))
	}
	out := []any{}
	for i, v := range m {
		out = append(out, al.Inputs{"basis": int64(i), "probability": q95RS(v, s.norm)})
	}
	return al.Inputs{"distribution": out}, nil
}

type q95Pauli struct {
	x, z uint
	p    uint
}

func q95P(v any, n int) (q95Pauli, bool) {
	s, ok := v.(string)
	if !ok || len(s) != n {
		return q95Pauli{}, false
	}
	p := q95Pauli{}
	for i, v := range []byte(s) {
		b := uint(1) << uint(i)
		switch v {
		case 'I':
		case 'X':
			p.x |= b
		case 'Z':
			p.z |= b
		case 'Y':
			p.x |= b
			p.z |= b
			p.p++
		default:
			return q95Pauli{}, false
		}
	}
	p.p %= 4
	return p, true
}
func q95Multiply(a, b q95Pauli) q95Pauli {
	return q95Pauli{a.x ^ b.x, a.z ^ b.z, (a.p + b.p + 2*uint(bits.OnesCount(a.z&b.x))) % 4}
}
func q95Anti(a, b q95Pauli) bool { return (bits.OnesCount(a.z&b.x)+bits.OnesCount(a.x&b.z))%2 != 0 }
func q95Text(p q95Pauli, n int) (string, int64, bool) {
	s := make([]byte, n)
	y := uint(0)
	for i := range s {
		b := uint(1) << uint(i)
		switch {
		case p.x&b != 0 && p.z&b != 0:
			s[i] = 'Y'
			y++
		case p.x&b != 0:
			s[i] = 'X'
		case p.z&b != 0:
			s[i] = 'Z'
		default:
			s[i] = 'I'
		}
	}
	phase := (p.p + 4 - y%4) % 4
	if phase%2 != 0 {
		return "", 0, false
	}
	sign := int64(1)
	if phase == 2 {
		sign = -1
	}
	return string(s), sign, true
}

// conj(a)*b, widened before multiplication; phase applied after widening.
func q95DotTerm(a, b q95Amp) (*big.Int, *big.Int) {
	ar, ai, br, bi := big.NewInt(a.r), big.NewInt(a.i), big.NewInt(b.r), big.NewInt(b.i)
	re := new(big.Int).Add(new(big.Int).Mul(ar, br), new(big.Int).Mul(ai, bi))
	im := new(big.Int).Sub(new(big.Int).Mul(ar, bi), new(big.Int).Mul(ai, br))
	return re, im
}
func q95WidePhase(r, i *big.Int, p uint) (*big.Int, *big.Int) {
	switch p % 4 {
	case 0:
		return r, i
	case 1:
		return new(big.Int).Neg(i), r
	case 2:
		return new(big.Int).Neg(r), new(big.Int).Neg(i)
	default:
		return i, new(big.Int).Neg(r)
	}
}
func q95Expectation(ctx context.Context, in al.Inputs) (any, error) {
	s, e := q95Read(in["state"])
	if e != nil {
		return nil, e
	}
	p, ok := q95P(in["pauli"], s.n)
	if !ok {
		return q95Err(al.Invalid)
	}
	r, i := new(big.Int), new(big.Int)
	for j, v := range s.a {
		x, y := q95DotTerm(s.a[j^int(p.x)], v)
		x, y = q95WidePhase(x, y, p.p+2*uint(bits.OnesCount(p.z&uint(j))))
		r.Add(r, x)
		i.Add(i, y)
	}
	if i.Sign() != 0 {
		return q95Err(al.Invalid)
	}
	return al.Inputs{"expectation": q95RS(r, s.norm)}, nil
}
func q95Matrix(s q95State, sub []int) [][]q95Amp {
	rest := q95Rest(s.n, sub)
	m := make([][]q95Amp, 1<<uint(len(sub)))
	for i := range m {
		m[i] = make([]q95Amp, 1<<uint(len(rest)))
	}
	for i, v := range s.a {
		m[q95Project(i, sub)][q95Project(i, rest)] = v
	}
	return m
}
func q95Density(ctx context.Context, in al.Inputs) (any, error) {
	s, e := q95Read(in["state"])
	if e != nil {
		return nil, e
	}
	sub, e := q95Subset(in["subset"], s.n)
	if e != nil {
		return nil, e
	}
	if len(sub) > 4 {
		return q95Err(al.Limit)
	}
	m := q95Matrix(s, sub)
	out := []any{}
	for _, a := range m {
		if ctx.Err() != nil {
			return q95Err(al.Canceled)
		}
		row := []any{}
		for j := range m {
			r, im := new(big.Int), new(big.Int)
			for k, v := range a {
				x, y := q95DotTerm(m[j][k], v)
				r.Add(r, x)
				im.Add(im, y)
			}
			row = append(row, al.Inputs{"real": q95RS(r, s.norm), "imag": q95RS(im, s.norm)})
		}
		out = append(out, row)
	}
	return al.Inputs{"matrix": out, "dimension": int64(len(m))}, nil
}

type q95Complex struct{ r, i *big.Rat }

func q95C(a q95Amp) q95Complex {
	return q95Complex{new(big.Rat).SetInt64(a.r), new(big.Rat).SetInt64(a.i)}
}
func q95Zero(a q95Complex) bool { return a.r.Sign() == 0 && a.i.Sign() == 0 }
func q95CMul(a, b q95Complex) q95Complex {
	return q95Complex{new(big.Rat).Sub(new(big.Rat).Mul(a.r, b.r), new(big.Rat).Mul(a.i, b.i)), new(big.Rat).Add(new(big.Rat).Mul(a.r, b.i), new(big.Rat).Mul(a.i, b.r))}
}
func q95CDiv(a, b q95Complex) q95Complex {
	n := new(big.Rat).Add(new(big.Rat).Mul(b.r, b.r), new(big.Rat).Mul(b.i, b.i))
	p := q95CMul(a, q95Complex{b.r, new(big.Rat).Neg(b.i)})
	return q95Complex{p.r.Quo(p.r, n), p.i.Quo(p.i, n)}
}
func q95CSub(a, b q95Complex) q95Complex {
	return q95Complex{new(big.Rat).Sub(a.r, b.r), new(big.Rat).Sub(a.i, b.i)}
}
func q95Schmidt(ctx context.Context, in al.Inputs) (any, error) {
	s, e := q95Read(in["state"])
	if e != nil {
		return nil, e
	}
	sub, e := q95Subset(in["subset"], s.n)
	if e != nil {
		return nil, e
	}
	if len(sub) > s.n-len(sub) {
		sub = q95Rest(s.n, sub)
	}
	m := q95Matrix(s, sub)
	a := make([][]q95Complex, len(m))
	for i, r := range m {
		a[i] = make([]q95Complex, len(r))
		for j, v := range r {
			a[i][j] = q95C(v)
		}
	}
	rank := 0
	for j := 0; j < len(a[0]) && rank < len(a); j++ {
		if ctx.Err() != nil {
			return q95Err(al.Canceled)
		}
		p := rank
		for p < len(a) && q95Zero(a[p][j]) {
			p++
		}
		if p == len(a) {
			continue
		}
		a[rank], a[p] = a[p], a[rank]
		for i := rank + 1; i < len(a); i++ {
			if q95Zero(a[i][j]) {
				continue
			}
			f := q95CDiv(a[i][j], a[rank][j])
			for k := j; k < len(a[i]); k++ {
				a[i][k] = q95CSub(a[i][k], q95CMul(f, a[rank][k]))
			}
		}
		rank++
	}
	return al.Inputs{"rank": int64(rank), "product_state": rank == 1}, nil
}
func q95Stabs(v any, n int) ([]q95Pauli, error) {
	a, e := q95Rows(v, 16)
	if e != nil {
		return nil, e
	}
	out := []q95Pauli{}
	for _, v := range a {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		p, P := q95P(o["pauli"], n)
		sign, S := o["sign"].(int64)
		if !P || !S || (sign != 1 && sign != -1) {
			return nil, al.Reject(al.Invalid)
		}
		if sign < 0 {
			p.p = (p.p + 2) % 4
		}
		out = append(out, p)
	}
	return out, nil
}
func q95StabRank(a []q95Pauli, n int) (rank int, consistent bool, conflicts []any) {
	conflicts = []any{}
	for i, x := range a {
		for j := i + 1; j < len(a); j++ {
			if q95Anti(x, a[j]) {
				conflicts = append(conflicts, al.Inputs{"left": int64(i), "right": int64(j)})
			}
		}
	}
	if len(conflicts) > 0 {
		return 0, false, conflicts
	}
	pivot := map[int]q95Pauli{}
	consistent = true
	for _, p := range a {
		for {
			v := p.x | p.z<<uint(n)
			if v == 0 {
				if p.p == 2 {
					consistent = false
				}
				break
			}
			i := bits.Len(v) - 1
			if q, ok := pivot[i]; ok {
				p = q95Multiply(p, q)
			} else {
				pivot[i] = p
				rank++
				break
			}
		}
	}
	return rank, consistent, conflicts
}
func q95Stabilizer(ctx context.Context, in al.Inputs) (any, error) {
	n, A := q95Int(in, "qubits", 1, 8)
	if !A {
		return q95Err(al.Invalid)
	}
	a, e := q95Stabs(in["generators"], int(n))
	if e != nil {
		return nil, e
	}
	rank, ok, conflicts := q95StabRank(a, int(n))
	var r, k any
	if len(conflicts) == 0 {
		r = int64(rank)
		if ok {
			k = n - int64(rank)
		}
	}
	return al.Inputs{"commutation_conflicts": conflicts, "consistent": ok, "rank": r, "logical_qubits": k}, nil
}
func q95Syn(a []q95Pauli, p q95Pauli) []any {
	out := []any{}
	for _, q := range a {
		b := int64(0)
		if q95Anti(p, q) {
			b = 1
		}
		out = append(out, b)
	}
	return out
}
func q95ValidStab(in al.Inputs, max int64) (int, []q95Pauli, error) {
	n, A := q95Int(in, "qubits", 1, max)
	if !A {
		return 0, nil, al.Reject(al.Invalid)
	}
	a, e := q95Stabs(in["generators"], int(n))
	if e != nil {
		return 0, nil, e
	}
	_, ok, _ := q95StabRank(a, int(n))
	if !ok {
		return 0, nil, al.Reject(al.Invalid)
	}
	return int(n), a, nil
}
func q95Syndrome(ctx context.Context, in al.Inputs) (any, error) {
	n, a, e := q95ValidStab(in, 8)
	if e != nil {
		return nil, e
	}
	p, ok := q95P(in["error"], n)
	if !ok {
		return q95Err(al.Invalid)
	}
	return al.Inputs{"syndrome": q95Syn(a, p)}, nil
}
func q95Decode(ctx context.Context, in al.Inputs) (any, error) {
	n, a, e := q95ValidStab(in, 7)
	if e != nil {
		return nil, e
	}
	raw, ok := in["syndrome"].([]any)
	if !ok || len(raw) != len(a) {
		return q95Err(al.Invalid)
	}
	target := uint(0)
	for i, v := range raw {
		x, ok := v.(int64)
		if !ok || (x != 0 && x != 1) {
			return q95Err(al.Invalid)
		}
		target |= uint(x) << uint(i)
	}
	alphabet := "IXYZ"
	best := n + 1
	witness := ""
	count := int64(0)
	for mask := 0; mask < 1<<uint(2*n); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return q95Err(al.Canceled)
		}
		s := make([]byte, n)
		weight := 0
		for j := range s {
			v := mask >> uint(2*(n-1-j)) & 3
			s[j] = alphabet[v]
			if v != 0 {
				weight++
			}
		}
		if weight > best {
			continue
		}
		p, _ := q95P(string(s), n)
		syn := uint(0)
		for i, q := range a {
			if q95Anti(p, q) {
				syn |= 1 << uint(i)
			}
		}
		if syn == target {
			if weight < best {
				best = weight
				witness = string(s)
				count = 0
			}
			count++
		}
	}
	if count == 0 {
		return al.Inputs{"feasible": false, "weight": nil, "pauli": nil, "minimum_weight_count": int64(0)}, nil
	}
	return al.Inputs{"feasible": true, "weight": int64(best), "pauli": witness, "minimum_weight_count": count}, nil
}
func q95Masks(v any, n int) ([]uint, error) {
	a, e := q95Rows(v, 16)
	if e != nil {
		return nil, e
	}
	out := []uint{}
	for _, v := range a {
		x, ok := v.(int64)
		if !ok || x < 0 || x >= 1<<uint(n) {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, uint(x))
	}
	return out, nil
}
func q95Span(a []uint, n int) (map[uint]bool, int) {
	m := map[uint]bool{0: true}
	rank := 0
	for _, x := range a {
		if m[x] {
			continue
		}
		next := make([]uint, 0, len(m))
		for y := range m {
			next = append(next, y^x)
		}
		for _, y := range next {
			m[y] = true
		}
		rank++
	}
	return m, rank
}
func q95CSS(ctx context.Context, in al.Inputs) (any, error) {
	n, A := q95Int(in, "qubits", 1, 12)
	if !A {
		return q95Err(al.Invalid)
	}
	x, e := q95Masks(in["x_checks"], int(n))
	if e != nil {
		return nil, e
	}
	z, e := q95Masks(in["z_checks"], int(n))
	if e != nil {
		return nil, e
	}
	for _, a := range x {
		for _, b := range z {
			if bits.OnesCount(a&b)%2 != 0 {
				return q95Err(al.Invalid)
			}
		}
	}
	sx, rx := q95Span(x, int(n))
	sz, rz := q95Span(z, int(n))
	search := func(span map[uint]bool, other []uint) (any, error) {
		best := int(n) + 1
		var witness uint
		for i := uint(1); i < 1<<uint(n); i++ {
			if i%128 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if span[i] || bits.OnesCount(i) >= best {
				continue
			}
			ok := true
			for _, v := range other {
				if bits.OnesCount(i&v)%2 != 0 {
					ok = false
					break
				}
			}
			if ok {
				best = bits.OnesCount(i)
				witness = i
			}
		}
		if best > int(n) {
			return nil, nil
		}
		return al.Inputs{"weight": int64(best), "mask": int64(witness)}, nil
	}
	dx, e := search(sx, z)
	if e != nil {
		return nil, e
	}
	dz, e := search(sz, x)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"x_rank": int64(rx), "z_rank": int64(rz), "logical_qubits": n - int64(rx+rz), "x_distance": dx, "z_distance": dz}, nil
}
func q95Image(g q95Gate, q int, isX bool) q95Pauli {
	b := uint(1) << uint(q)
	x, y := uint(1)<<uint(g.a), uint(1)<<uint(g.b)
	p := q95Pauli{}
	if isX {
		p.x = b
	} else {
		p.z = b
	}
	switch g.op {
	case "H":
		if q == g.a {
			p.x, p.z = p.z, p.x
		}
	case "X":
		if q == g.a && !isX {
			p.p = 2
		}
	case "Y":
		if q == g.a {
			p.p = 2
		}
	case "Z":
		if q == g.a && isX {
			p.p = 2
		}
	case "S":
		if q == g.a && isX {
			p.z = b
			p.p = 1
		}
	case "CNOT":
		if q == g.a && isX {
			p.x = x | y
		}
		if q == g.b && !isX {
			p.z = x | y
		}
	case "CZ":
		if isX && q == g.a {
			p.z = y
		}
		if isX && q == g.b {
			p.z = x
		}
	case "SWAP":
		if q == g.a {
			b = y
		} else if q == g.b {
			b = x
		}
		if isX {
			p.x = b
		} else {
			p.z = b
		}
	}
	return p
}
func q95Conjugate(ctx context.Context, in al.Inputs) (any, error) {
	s, ok := in["pauli"].(string)
	if !ok || len(s) < 1 || len(s) > 8 {
		return q95Err(al.Invalid)
	}
	n := len(s)
	p, ok := q95P(s, n)
	sign, S := in["sign"].(int64)
	if !ok || !S || (sign != 1 && sign != -1) {
		return q95Err(al.Invalid)
	}
	if sign < 0 {
		p.p = (p.p + 2) % 4
	}
	gates, e := q95Gates(in["gates"], n)
	if e != nil {
		return nil, e
	}
	for _, g := range gates {
		if ctx.Err() != nil {
			return q95Err(al.Canceled)
		}
		v := q95Pauli{p: p.p}
		for q := 0; q < n; q++ {
			if p.x&(1<<uint(q)) != 0 {
				v = q95Multiply(v, q95Image(g, q, true))
			}
		}
		for q := 0; q < n; q++ {
			if p.z&(1<<uint(q)) != 0 {
				v = q95Multiply(v, q95Image(g, q, false))
			}
		}
		p = v
	}
	text, sign, ok := q95Text(p, n)
	if !ok {
		return q95Err(al.Invalid)
	}
	return al.Inputs{"pauli": text, "sign": sign}, nil
}
func q95Fidelity(ctx context.Context, in al.Inputs) (any, error) {
	a, e := q95Read(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := q95Read(in["right"])
	if e != nil {
		return nil, e
	}
	if a.n != b.n {
		return q95Err(al.Invalid)
	}
	r, i := new(big.Int), new(big.Int)
	for j, v := range a.a {
		x, y := q95DotTerm(v, b.a[j])
		r.Add(r, x)
		i.Add(i, y)
	}
	num := new(big.Int).Add(r.Mul(r, r), i.Mul(i, i))
	den := new(big.Int).Mul(a.norm, b.norm)
	return al.Inputs{"fidelity": q95RS(num, den)}, nil
}
