package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerSpectralWave84(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "math.matrix_pivoted_plu_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84PLU},
		{Descriptor: al.Spec{Name: "math.matrix_minimal_polynomial_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84Minimal},
		{Descriptor: al.Spec{Name: "math.matrix_integer_spectrum_jordan_blocks_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "eigenvalues": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84Jordan},
		{Descriptor: al.Spec{Name: "math.matrix_drazin_inverse_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84Drazin},
		{Descriptor: al.Spec{Name: "math.matrix_distinct_spectrum_projectors_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "eigenvalues": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84Projectors},
		{Descriptor: al.Spec{Name: "math.conjugate_gradient_exact_trace_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array, "initial": al.Array, "iterations": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m84CG},
		{Descriptor: al.Spec{Name: "math.sequential_sor_exact_trace_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array, "initial": al.Array, "iterations": al.Int, "omega_numerator": al.Int, "omega_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m84SOR},
		{Descriptor: al.Spec{Name: "math.symmetric_lanczos_rational_basis_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "seed": al.Array, "iterations": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m84Lanczos},
		{Descriptor: al.Spec{Name: "math.symmetric_gershgorin_interval_components_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84Gersh},
		{Descriptor: al.Spec{Name: "math.nilpotent_matrix_exponential_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: m84Exp},
		{Descriptor: al.Spec{Name: "math.matrix_leading_block_schur_complement_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "split": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m84Schur},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type m84Mat [][]*big.Rat

func m84New(n, p int) m84Mat {
	a := make(m84Mat, n)
	for i := range a {
		a[i] = make([]*big.Rat, p)
		for j := range a[i] {
			a[i][j] = r80R(0)
		}
	}
	return a
}
func m84Eye(n int) m84Mat {
	a := m84New(n, n)
	for i := range a {
		a[i][i].SetInt64(1)
	}
	return a
}
func m84Copy(a m84Mat) m84Mat {
	b := m84New(len(a), len(a[0]))
	for i := range a {
		for j := range a[i] {
			b[i][j].Set(a[i][j])
		}
	}
	return b
}
func m84Read(ctx context.Context, in al.Inputs) (m84Mat, error) {
	x, e := s82Rows(ctx, in["matrix"], 1, 6, 1, 6, true)
	if e != nil {
		return nil, e
	}
	if len(x) != len(x[0]) {
		return nil, al.Reject(al.Invalid)
	}
	a := m84New(len(x), len(x))
	for i := range x {
		for j := range x[i] {
			a[i][j].SetInt64(x[i][j])
		}
	}
	return a, nil
}
func m84Safe(ctx context.Context, a m84Mat) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	for _, r := range a {
		for _, v := range r {
			if v.Num().BitLen() > 8192 || v.Denom().BitLen() > 8192 {
				return al.Reject(al.Limit)
			}
		}
	}
	return nil
}
func m84Wire(a m84Mat) []any {
	z := []any{}
	for _, r := range a {
		z = append(z, r80Wire(r))
	}
	return z
}
func m84Zero(a m84Mat) bool {
	for _, r := range a {
		for _, v := range r {
			if v.Sign() != 0 {
				return false
			}
		}
	}
	return true
}
func m84Sym(a m84Mat) bool {
	for i := range a {
		for j := 0; j < i; j++ {
			if a[i][j].Cmp(a[j][i]) != 0 {
				return false
			}
		}
	}
	return true
}
func m84Mul(ctx context.Context, a, b m84Mat) (m84Mat, error) {
	z := m84New(len(a), len(b[0]))
	for i := range z {
		for j := range z[i] {
			for k := range b {
				z[i][j].Add(z[i][j], r80Mul(a[i][k], b[k][j]))
			}
		}
		if e := m84Safe(ctx, z[i:i+1]); e != nil {
			return nil, e
		}
	}
	return z, nil
}
func m84Scale(a m84Mat, k *big.Rat) m84Mat {
	z := m84Copy(a)
	for i := range z {
		for j := range z[i] {
			z[i][j].Mul(z[i][j], k)
		}
	}
	return z
}
func m84Add(a, b m84Mat) m84Mat {
	z := m84Copy(a)
	for i := range z {
		for j := range z[i] {
			z[i][j].Add(z[i][j], b[i][j])
		}
	}
	return z
}
func m84Shift(a m84Mat, v int64) m84Mat {
	z := m84Copy(a)
	for i := range z {
		z[i][i].Sub(z[i][i], r80R(v))
	}
	return z
}
func m84Submatrix(a m84Mat, r0, r1, c0, c1 int) m84Mat {
	z := m84New(r1-r0, c1-c0)
	for i := range z {
		for j := range z[i] {
			z[i][j].Set(a[i+r0][j+c0])
		}
	}
	return z
}
func m84Rref(ctx context.Context, a m84Mat, cols int) (m84Mat, []int, error) {
	z := m84Copy(a)
	piv := []int{}
	row := 0
	for j := 0; j < cols && row < len(z); j++ {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		k := row
		for k < len(z) && z[k][j].Sign() == 0 {
			k++
		}
		if k == len(z) {
			continue
		}
		z[k], z[row] = z[row], z[k]
		v := new(big.Rat).Set(z[row][j])
		for l := j; l < len(z[row]); l++ {
			z[row][l].Quo(z[row][l], v)
		}
		for i := range z {
			if i == row {
				continue
			}
			f := new(big.Rat).Set(z[i][j])
			for l := j; l < len(z[i]); l++ {
				z[i][l].Sub(z[i][l], r80Mul(f, z[row][l]))
			}
		}
		if e := m84Safe(ctx, z); e != nil {
			return nil, nil, e
		}
		piv = append(piv, j)
		row++
	}
	return z, piv, nil
}
func m84Rank(ctx context.Context, a m84Mat) (int, error) {
	_, p, e := m84Rref(ctx, a, len(a[0]))
	return len(p), e
}
func m84Inverse(ctx context.Context, a m84Mat) (m84Mat, error) {
	n := len(a)
	z := m84New(n, 2*n)
	for i := range a {
		for j := range a[i] {
			z[i][j].Set(a[i][j])
		}
		z[i][i+n].SetInt64(1)
	}
	rr, p, e := m84Rref(ctx, z, n)
	if e != nil {
		return nil, e
	}
	if len(p) != n {
		return nil, al.Reject(al.Invalid)
	}
	return m84Submatrix(rr, 0, n, n, 2*n), nil
}
func m84PLU(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	l, u := m84Eye(n), m84Copy(a)
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		i := k
		for i < n && u[i][k].Sign() == 0 {
			i++
		}
		if i == n {
			return r80Err(al.Invalid)
		}
		if i != k {
			u[i], u[k] = u[k], u[i]
			p[i], p[k] = p[k], p[i]
			for j := 0; j < k; j++ {
				l[i][j], l[k][j] = l[k][j], l[i][j]
			}
		}
		for i := k + 1; i < n; i++ {
			f := r80Div(u[i][k], u[k][k])
			l[i][k].Set(f)
			for j := k; j < n; j++ {
				u[i][j].Sub(u[i][j], r80Mul(f, u[k][j]))
			}
		}
		if e := m84Safe(ctx, u); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, map[string]any{"permutation": r80Ord(p), "lower": m84Wire(l), "upper": m84Wire(u)})
}
func m84Minimal(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	powers := []m84Mat{m84Eye(n)}
	for d := 1; d <= n; d++ {
		next, e := m84Mul(ctx, powers[d-1], a)
		if e != nil {
			return nil, e
		}
		z := m84New(n*n, d+1)
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				r := i*n + j
				for k := 0; k < d; k++ {
					z[r][k].Set(powers[k][i][j])
				}
				z[r][d].Neg(next[i][j])
			}
		}
		rr, p, e := m84Rref(ctx, z, d)
		if e != nil {
			return nil, e
		}
		consistent := true
		for i := len(p); i < len(rr); i++ {
			if rr[i][d].Sign() != 0 {
				consistent = false
				break
			}
		}
		if consistent {
			if len(p) != d {
				return r80Err(al.Invalid)
			}
			c := []*big.Rat{}
			for i := 0; i < d; i++ {
				c = append(c, rr[i][d])
			}
			c = append(c, r80R(1))
			return wave12Finish(ctx, map[string]any{"degree": int64(d), "coefficients_ascending": r80Wire(c)})
		}
		powers = append(powers, next)
	}
	return r80Err(al.Invalid)
}
func m84Spectrum(ctx context.Context, in al.Inputs, n int) ([]int64, error) {
	v, e := r80Ints(ctx, in["eigenvalues"], 1, n)
	if e != nil {
		return nil, e
	}
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	for i := 1; i < len(v); i++ {
		if v[i] == v[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	return v, nil
}
func m84Jordan(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	values, e := m84Spectrum(ctx, in, n)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	sum := 0
	for _, v := range values {
		b := m84Shift(a, v)
		p := m84Eye(n)
		nulls := []int{0}
		for k := 1; k <= n; k++ {
			p, e = m84Mul(ctx, p, b)
			if e != nil {
				return nil, e
			}
			rank, e := m84Rank(ctx, p)
			if e != nil {
				return nil, e
			}
			nulls = append(nulls, n-rank)
		}
		if nulls[1] == 0 {
			return r80Err(al.Invalid)
		}
		sum += nulls[n]
		nulls = append(nulls, nulls[n])
		blocks := []any{}
		for k := 1; k <= n; k++ {
			count := 2*nulls[k] - nulls[k-1] - nulls[k+1]
			if count < 0 {
				return r80Err(al.Invalid)
			}
			if count > 0 {
				blocks = append(blocks, map[string]any{"size": int64(k), "count": int64(count)})
			}
		}
		rows = append(rows, map[string]any{"eigenvalue": v, "algebraic_multiplicity": int64(nulls[n]), "blocks": blocks})
	}
	if sum != n {
		return r80Err(al.Invalid)
	}
	return wave12Finish(ctx, map[string]any{"eigenvalues": rows})
}
func m84Drazin(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	ak := m84Eye(n)
	index := 0
	var piv []int
	var rr m84Mat
	for {
		rr, piv, e = m84Rref(ctx, ak, n)
		if e != nil {
			return nil, e
		}
		next, e := m84Mul(ctx, ak, a)
		if e != nil {
			return nil, e
		}
		rank, e := m84Rank(ctx, next)
		if e != nil {
			return nil, e
		}
		if rank == len(piv) {
			break
		}
		ak = next
		index++
		if index > n {
			return r80Err(al.Invalid)
		}
	}
	rank := len(piv)
	z := m84New(n, n)
	isPivot := map[int]bool{}
	for j, col := range piv {
		isPivot[col] = true
		for i := 0; i < n; i++ {
			z[i][j].Set(ak[i][col])
		}
	}
	col := rank
	for free := 0; free < n; free++ {
		if isPivot[free] {
			continue
		}
		z[free][col].SetInt64(1)
		for row, p := range piv {
			z[p][col].Neg(rr[row][free])
		}
		col++
	}
	zi, e := m84Inverse(ctx, z)
	if e != nil {
		return nil, e
	}
	az, e := m84Mul(ctx, a, z)
	if e != nil {
		return nil, e
	}
	b, e := m84Mul(ctx, zi, az)
	if e != nil {
		return nil, e
	}
	di := m84New(n, n)
	if rank > 0 {
		inv, e := m84Inverse(ctx, m84Submatrix(b, 0, rank, 0, rank))
		if e != nil {
			return nil, e
		}
		for i := 0; i < rank; i++ {
			for j := 0; j < rank; j++ {
				di[i][j].Set(inv[i][j])
			}
		}
	}
	p, e := m84Mul(ctx, z, di)
	if e != nil {
		return nil, e
	}
	d, e := m84Mul(ctx, p, zi)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"index": int64(index), "stable_rank": int64(rank), "inverse": m84Wire(d)})
}
func m84Projectors(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	vals, e := m84Spectrum(ctx, in, n)
	if e != nil {
		return nil, e
	}
	ann := m84Eye(n)
	for _, v := range vals {
		ann, e = m84Mul(ctx, ann, m84Shift(a, v))
		if e != nil {
			return nil, e
		}
	}
	if !m84Zero(ann) {
		return r80Err(al.Invalid)
	}
	out := []any{}
	for _, v := range vals {
		p := m84Eye(n)
		for _, w := range vals {
			if w == v {
				continue
			}
			p, e = m84Mul(ctx, p, m84Shift(a, w))
			if e != nil {
				return nil, e
			}
			p = m84Scale(p, r80Div(r80R(1), r80Sub(r80R(v), r80R(w))))
		}
		if m84Zero(p) {
			return r80Err(al.Invalid)
		}
		if e := m84Safe(ctx, p); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"eigenvalue": v, "projector": m84Wire(p)})
	}
	return wave12Finish(ctx, map[string]any{"projectors": out})
}
func m84Vec(ctx context.Context, in al.Inputs, k string, n int) ([]*big.Rat, error) {
	v, e := r80Ints(ctx, in[k], n, n)
	if e != nil {
		return nil, e
	}
	return s82Rats(v), nil
}
func m84MatVec(a m84Mat, x []*big.Rat) []*big.Rat {
	z := []*big.Rat{}
	for _, r := range a {
		z = append(z, s82Dot(r, x))
	}
	return z
}
func m84VAdd(a, b []*big.Rat, k *big.Rat) []*big.Rat {
	z := []*big.Rat{}
	for i := range a {
		z = append(z, r80Add(a[i], r80Mul(k, b[i])))
	}
	return z
}
func m84Resid(a m84Mat, x, b []*big.Rat) []*big.Rat { return m84VAdd(b, m84MatVec(a, x), r80R(-1)) }
func m84Step(x, r []*big.Rat) map[string]any {
	return map[string]any{"solution": r80Wire(x), "residual_squared_norm": s82Dot(r, r).RatString()}
}
func m84Iter(in al.Inputs, max int64) (int64, error) {
	k, ok := s82Int(in, "iterations")
	if !ok || k < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if k > max {
		return 0, al.Reject(al.Limit)
	}
	return k, nil
}
func m84CG(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if !m84Sym(a) {
		return r80Err(al.Invalid)
	}
	for k := 1; k <= n; k++ {
		d, e := r80Det(ctx, m84Submatrix(a, 0, k, 0, k))
		if e != nil {
			return nil, e
		}
		if d.Sign() <= 0 {
			return r80Err(al.Invalid)
		}
	}
	x, e := m84Vec(ctx, in, "initial", n)
	if e != nil {
		return nil, e
	}
	b, e := m84Vec(ctx, in, "rhs", n)
	if e != nil {
		return nil, e
	}
	k, e := m84Iter(in, int64(n))
	if e != nil {
		return nil, e
	}
	r := m84Resid(a, x, b)
	p := r
	rr := s82Dot(r, r)
	out := []any{m84Step(x, r)}
	for t := int64(0); t < k && rr.Sign() != 0; t++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		ap := m84MatVec(a, p)
		den := s82Dot(p, ap)
		if den.Sign() <= 0 {
			return r80Err(al.Invalid)
		}
		alpha := r80Div(rr, den)
		x = m84VAdd(x, p, alpha)
		r = m84VAdd(r, ap, new(big.Rat).Neg(alpha))
		next := s82Dot(r, r)
		p = m84VAdd(r, p, r80Div(next, rr))
		rr = next
		if e := m84Safe(ctx, m84Mat{x, r, p, {rr}}); e != nil {
			return nil, e
		}
		out = append(out, m84Step(x, r))
	}
	return wave12Finish(ctx, map[string]any{"trace": out, "solved": rr.Sign() == 0})
}
func m84SOR(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	x, e := m84Vec(ctx, in, "initial", n)
	if e != nil {
		return nil, e
	}
	b, e := m84Vec(ctx, in, "rhs", n)
	if e != nil {
		return nil, e
	}
	k, e := m84Iter(in, 16)
	if e != nil {
		return nil, e
	}
	num, nok := s82Int(in, "omega_numerator")
	den, dok := s82Int(in, "omega_denominator")
	if !nok || !dok || num <= 0 || den <= 0 {
		return r80Err(al.Invalid)
	}
	omega := new(big.Rat).SetFrac64(num, den)
	if omega.Cmp(r80R(2)) >= 0 {
		return r80Err(al.Invalid)
	}
	for i := range a {
		if a[i][i].Sign() == 0 {
			return r80Err(al.Invalid)
		}
	}
	out := []any{m84Step(x, m84Resid(a, x, b))}
	for t := int64(0); t < k; t++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		for i := 0; i < n; i++ {
			s := new(big.Rat).Set(b[i])
			for j := 0; j < n; j++ {
				if i != j {
					s.Sub(s, r80Mul(a[i][j], x[j]))
				}
			}
			x[i] = r80Add(x[i], r80Mul(omega, r80Sub(r80Div(s, a[i][i]), x[i])))
			if e := m84Safe(ctx, m84Mat{x}); e != nil {
				return nil, e
			}
		}
		r := m84Resid(a, x, b)
		if e := m84Safe(ctx, m84Mat{r, {s82Dot(r, r)}}); e != nil {
			return nil, e
		}
		out = append(out, m84Step(x, r))
	}
	return wave12Finish(ctx, map[string]any{"trace": out, "solved": s82Dot(m84Resid(a, x, b), m84Resid(a, x, b)).Sign() == 0})
}
func m84Lanczos(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	if !m84Sym(a) {
		return r80Err(al.Invalid)
	}
	n := len(a)
	q, e := m84Vec(ctx, in, "seed", n)
	if e != nil {
		return nil, e
	}
	k, e := m84Iter(in, int64(n))
	if e != nil {
		return nil, e
	}
	norm := s82Dot(q, q)
	if norm.Sign() == 0 {
		return r80Err(al.Invalid)
	}
	prev := make([]*big.Rat, n)
	for i := range prev {
		prev[i] = r80R(0)
	}
	beta := r80R(0)
	out := []any{}
	breakdown := false
	for t := int64(0); t < k; t++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		aq := m84MatVec(a, q)
		alpha := r80Div(s82Dot(q, aq), norm)
		next := m84VAdd(m84VAdd(aq, q, new(big.Rat).Neg(alpha)), prev, new(big.Rat).Neg(beta))
		nextnorm := s82Dot(next, next)
		if e := m84Safe(ctx, m84Mat{q, next, {alpha, beta, norm, nextnorm}}); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"vector": r80Wire(q), "squared_norm": norm.RatString(), "alpha": alpha.RatString(), "beta": beta.RatString()})
		if nextnorm.Sign() == 0 {
			breakdown = true
			break
		}
		prev, q = q, next
		beta = r80Div(nextnorm, norm)
		norm = nextnorm
	}
	return wave12Finish(ctx, map[string]any{"basis": out, "exact_breakdown": breakdown})
}
func m84Gersh(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	if !m84Sym(a) {
		return r80Err(al.Invalid)
	}
	type interval struct {
		lo, hi *big.Rat
		i      int
	}
	iv := []interval{}
	for i, r := range a {
		rad := r80R(0)
		for j, v := range r {
			if i != j {
				rad.Add(rad, new(big.Rat).Abs(v))
			}
		}
		iv = append(iv, interval{r80Sub(r[i], rad), r80Add(r[i], rad), i})
	}
	sort.Slice(iv, func(i, j int) bool {
		c := iv[i].lo.Cmp(iv[j].lo)
		if c != 0 {
			return c < 0
		}
		return iv[i].i < iv[j].i
	})
	out := []any{}
	lo, hi := iv[0].lo, iv[0].hi
	ids := []int{iv[0].i}
	emit := func() {
		sort.Ints(ids)
		out = append(out, map[string]any{"lower": lo.RatString(), "upper": hi.RatString(), "row_ordinals": r80Ord(ids), "eigenvalue_count": int64(len(ids))})
	}
	for _, r := range iv[1:] {
		if r.lo.Cmp(hi) > 0 {
			emit()
			lo, hi, ids = r.lo, r.hi, []int{r.i}
		} else {
			ids = append(ids, r.i)
			if r.hi.Cmp(hi) > 0 {
				hi = r.hi
			}
		}
	}
	emit()
	return wave12Finish(ctx, map[string]any{"components": out})
}
func m84Exp(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	p, z := m84Eye(n), m84Eye(n)
	factor := r80R(1)
	for k := 1; k <= n; k++ {
		p, e = m84Mul(ctx, p, a)
		if e != nil {
			return nil, e
		}
		if m84Zero(p) {
			return wave12Finish(ctx, map[string]any{"nilpotency_index": int64(k), "exponential": m84Wire(z)})
		}
		factor.Mul(factor, r80R(int64(k)))
		z = m84Add(z, m84Scale(p, r80Div(r80R(1), factor)))
		if e := m84Safe(ctx, z); e != nil {
			return nil, e
		}
	}
	return r80Err(al.Invalid)
}
func m84Schur(ctx context.Context, in al.Inputs) (any, error) {
	a, e := m84Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(a)
	k, ok := s82Int(in, "split")
	if !ok || k < 1 || k >= int64(n) {
		return r80Err(al.Invalid)
	}
	s := int(k)
	lead := m84Submatrix(a, 0, s, 0, s)
	inv, e := m84Inverse(ctx, lead)
	if e != nil {
		return nil, e
	}
	right := m84Submatrix(a, 0, s, s, n)
	left := m84Submatrix(a, s, n, 0, s)
	bottom := m84Submatrix(a, s, n, s, n)
	p, e := m84Mul(ctx, left, inv)
	if e != nil {
		return nil, e
	}
	q, e := m84Mul(ctx, p, right)
	if e != nil {
		return nil, e
	}
	sc := m84Add(bottom, m84Scale(q, r80R(-1)))
	dl, e := r80Det(ctx, lead)
	if e != nil {
		return nil, e
	}
	ds, e := r80Det(ctx, sc)
	if e != nil {
		return nil, e
	}
	if e := m84Safe(ctx, sc); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"complement": m84Wire(sc), "leading_determinant": dl.RatString(), "complement_determinant": ds.RatString(), "matrix_determinant": r80Mul(dl, ds).RatString()})
}
