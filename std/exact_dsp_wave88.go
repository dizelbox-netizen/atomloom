package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"strings"
)

func registerDSPWave88(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "signal.fir_stream_chunk_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "coefficients": al.Array, "scale": al.Int, "input_history": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: d88FIR},
		{Descriptor: al.Spec{Name: "signal.iir_stream_chunk_exact_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "numerator": al.Array, "denominator": al.Array, "input_history": al.Array, "output_history": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: d88IIR},
		{Descriptor: al.Spec{Name: "signal.polyphase_rational_resample_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "coefficients": al.Array, "scale": al.Int, "up": al.Int, "down": al.Int, "phase": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88Resample},
		{Descriptor: al.Spec{Name: "signal.reversible_multilevel_cdf53_lifting_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "inverse": al.Bool, "levels": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88CDF},
		{Descriptor: al.Spec{Name: "signal.lagged_overlap_correlation_squared_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array, "max_lag": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88Correlation},
		{Descriptor: al.Spec{Name: "signal.fir_magnitude_squared_cosine_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "scale": al.Int, "cosine_numerator": al.Int, "cosine_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88Magnitude},
		{Descriptor: al.Spec{Name: "signal.fir_group_delay_cosine_int", Version: "1.0.0", Inputs: al.Ports{"coefficients": al.Array, "cosine_numerator": al.Int, "cosine_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88Delay},
		{Descriptor: al.Spec{Name: "signal.wiener_hopf_finite_filter_int", Version: "1.0.0", Inputs: al.Ports{"autocorrelation": al.Array, "crosscorrelation": al.Array, "target_variance": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88Wiener},
		{Descriptor: al.Spec{Name: "signal.finite_convolution_deconvolution_int", Version: "1.0.0", Inputs: al.Ports{"observed": al.Array, "kernel": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: d88Deconv},
		{Descriptor: al.Spec{Name: "signal.forward_backward_fir_reflection_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "coefficients": al.Array, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88FB},
		{Descriptor: al.Spec{Name: "signal.error_feedback_scalar_quantization_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "step": al.Int, "minimum": al.Int, "maximum": al.Int, "initial_error": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d88Quant},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func d88Safe(ctx context.Context, z []*big.Rat) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	for _, v := range z {
		if v.Num().BitLen() > 8192 || v.Denom().BitLen() > 8192 {
			return al.Reject(al.Limit)
		}
	}
	return nil
}
func d88Scale(in al.Inputs) (*big.Rat, error) {
	s, ok := s82Int(in, "scale")
	if !ok || s <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return r80R(s), nil
}
func d88RatString(v any) (*big.Rat, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > 5000 {
		return nil, al.Reject(al.Limit)
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c == '-' || c == '/') {
			return nil, al.Reject(al.Invalid)
		}
	}
	if strings.Count(s, "/") > 1 {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.RatString() != s {
		return nil, al.Reject(al.Invalid)
	}
	if r.Num().BitLen() > 8192 || r.Denom().BitLen() > 8192 {
		return nil, al.Reject(al.Limit)
	}
	return r, nil
}
func d88FIR(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 1, 256)
	if e != nil {
		return nil, e
	}
	h, e := r80Ints(ctx, in["coefficients"], 1, 64)
	if e != nil {
		return nil, e
	}
	s, e := d88Scale(in)
	if e != nil {
		return nil, e
	}
	history, e := r80Ints(ctx, in["input_history"], len(h)-1, len(h)-1)
	if e != nil {
		return nil, e
	}
	main := append(append([]int64{}, history...), x...)
	out := []*big.Rat{}
	for i := len(history); i < len(main); i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		sum := r80R(0)
		for j, v := range h {
			sum.Add(sum, r80Mul(r80R(v), r80R(main[i-j])))
		}
		out = append(out, r80Div(sum, s))
	}
	return wave12Finish(ctx, map[string]any{"output": r80Wire(out), "next_input_history": r80IntWire(main[len(main)-len(history):])})
}
func d88IIR(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 1, 128)
	if e != nil {
		return nil, e
	}
	b, e := r80Ints(ctx, in["numerator"], 1, 16)
	if e != nil {
		return nil, e
	}
	a, e := r80Ints(ctx, in["denominator"], 1, 16)
	if e != nil {
		return nil, e
	}
	if a[0] == 0 {
		return r80Err(al.Invalid)
	}
	hist, e := r80Ints(ctx, in["input_history"], len(b)-1, len(b)-1)
	if e != nil {
		return nil, e
	}
	raw, ok := in["output_history"].([]any)
	if !ok || len(raw) != len(a)-1 {
		return r80Err(al.Invalid)
	}
	past := []*big.Rat{}
	for _, v := range raw {
		r, e := d88RatString(v)
		if e != nil {
			return nil, e
		}
		past = append(past, r)
	}
	xx := append(append([]int64{}, hist...), x...)
	for i := 0; i < len(x); i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		sum := r80R(0)
		for j, v := range b {
			sum.Add(sum, r80Mul(r80R(v), r80R(xx[len(hist)+i-j])))
		}
		for j := 1; j < len(a); j++ {
			sum.Sub(sum, r80Mul(r80R(a[j]), past[len(past)-j]))
		}
		z := r80Div(sum, r80R(a[0]))
		if e := d88Safe(ctx, []*big.Rat{z}); e != nil {
			return nil, e
		}
		past = append(past, z)
	}
	return wave12Finish(ctx, map[string]any{"output": r80Wire(past[len(raw):]), "next_input_history": r80IntWire(xx[len(xx)-len(hist):]), "next_output_history": r80Wire(past[len(past)-len(raw):])})
}
func d88Resample(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 1, 256)
	if e != nil {
		return nil, e
	}
	h, e := r80Ints(ctx, in["coefficients"], 1, 64)
	if e != nil {
		return nil, e
	}
	s, e := d88Scale(in)
	if e != nil {
		return nil, e
	}
	u, a := s82Int(in, "up")
	d, b := s82Int(in, "down")
	phase, c := s82Int(in, "phase")
	if !a || !b || !c || u < 1 || u > 16 || d < 1 || d > 16 || phase < 0 || phase >= d {
		return r80Err(al.Invalid)
	}
	end := int64(len(x)-1)*u + int64(len(h)-1)
	out := []any{}
	for t := phase; t <= end; t += d {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if len(out) >= 4096 {
			return r80Err(al.Limit)
		}
		z := r80R(0)
		for j, hj := range h {
			p := t - int64(j)
			if p >= 0 && p%u == 0 && p/u < int64(len(x)) {
				z.Add(z, r80Mul(r80R(x[p/u]), r80R(hj)))
			}
		}
		out = append(out, map[string]any{"upsampled_tick": t, "value": r80Div(z, s).RatString()})
	}
	return wave12Finish(ctx, map[string]any{"samples": out})
}
func d88FloorDiv(a *big.Int, d int64) *big.Int { return new(big.Int).Div(a, r80I(d)) }

// One transform on an owned prefix; multilevel wiring retains each detail tail.
func d88CDFLevel(x []*big.Int, inv bool) []*big.Int {
	n := len(x)
	even, odd := []*big.Int{}, []*big.Int{}
	k := (n + 1) / 2
	if inv {
		for _, v := range x[:k] {
			even = append(even, new(big.Int).Set(v))
		}
		for _, v := range x[k:] {
			odd = append(odd, new(big.Int).Set(v))
		}
	} else {
		for i, v := range x {
			if i%2 == 0 {
				even = append(even, new(big.Int).Set(v))
			} else {
				odd = append(odd, new(big.Int).Set(v))
			}
		}
	}
	predict := func(i int) *big.Int {
		j := i + 1
		if j >= len(even) {
			j = len(even) - 1
		}
		return d88FloorDiv(new(big.Int).Add(even[i], even[j]), 2)
	}
	update := func(i int) *big.Int {
		a, b := i-1, i
		if a < 0 {
			a = 0
		}
		if b >= len(odd) {
			b = len(odd) - 1
		}
		sum := new(big.Int).Add(odd[a], odd[b])
		sum.Add(sum, r80I(2))
		return d88FloorDiv(sum, 4)
	}
	if len(odd) > 0 {
		if inv {
			for i := range even {
				even[i].Sub(even[i], update(i))
			}
			for i := range odd {
				odd[i].Add(odd[i], predict(i))
			}
		} else {
			for i := range odd {
				odd[i].Sub(odd[i], predict(i))
			}
			for i := range even {
				even[i].Add(even[i], update(i))
			}
		}
	}
	z := []*big.Int{}
	if inv {
		for i := range even {
			z = append(z, even[i])
			if i < len(odd) {
				z = append(z, odd[i])
			}
		}
	} else {
		z = append(z, even...)
		z = append(z, odd...)
	}
	return z
}
func d88CDF(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["values"], 3, 256)
	if e != nil {
		return nil, e
	}
	inv, ok := in["inverse"].(bool)
	levels, lk := s82Int(in, "levels")
	if !ok || !lk || levels < 2 {
		return r80Err(al.Invalid)
	}
	if levels > 8 {
		return r80Err(al.Limit)
	}
	sizes := []int{}
	n := len(x)
	for l := int64(0); l < levels; l++ {
		if n < 2 {
			return r80Err(al.Invalid)
		}
		sizes = append(sizes, n)
		n = (n + 1) / 2
	}
	z := []*big.Int{}
	for _, v := range x {
		z = append(z, r80I(v))
	}
	for i := range sizes {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		j := i
		if inv {
			j = len(sizes) - 1 - i
		}
		k := sizes[j]
		prefix := d88CDFLevel(z[:k], inv)
		copy(z[:k], prefix)
	}
	out := []any{}
	for _, v := range z {
		if !v.IsInt64() {
			return r80Err(al.Limit)
		}
		out = append(out, v.Int64())
	}
	return wave12Finish(ctx, map[string]any{"values": out, "prefix_lengths": r80Ord(sizes)})
}
func d88Correlation(ctx context.Context, in al.Inputs) (any, error) {
	a, e := r80Ints(ctx, in["left"], 1, 256)
	if e != nil {
		return nil, e
	}
	b, e := r80Ints(ctx, in["right"], 1, 256)
	if e != nil {
		return nil, e
	}
	m, ok := s82Int(in, "max_lag")
	if !ok || m < 0 || m > 256 {
		return r80Err(al.Invalid)
	}
	out := []any{}
	for lag := -m; lag <= m; lag++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		x, y := []*big.Rat{}, []*big.Rat{}
		for i, v := range a {
			j := int64(i) + lag
			if j >= 0 && j < int64(len(b)) {
				x = append(x, r80R(v))
				y = append(y, r80R(b[j]))
			}
		}
		var sign, score any
		if len(x) >= 2 {
			mx, my := r80Mean(x), r80Mean(y)
			for i := range x {
				x[i].Sub(x[i], mx)
				y[i].Sub(y[i], my)
			}
			xx, yy := s82Dot(x, x), s82Dot(y, y)
			if xx.Sign() > 0 && yy.Sign() > 0 {
				xy := s82Dot(x, y)
				sign = int64(xy.Sign())
				score = r80Div(r80Sq(xy), r80Mul(xx, yy)).RatString()
			}
		}
		out = append(out, map[string]any{"lag": lag, "overlap": int64(len(x)), "sign": sign, "correlation_squared": score})
	}
	return wave12Finish(ctx, map[string]any{"lags": out})
}
func d88Response(ctx context.Context, in al.Inputs) (*big.Rat, *big.Rat, error) {
	h, e := r80Ints(ctx, in["coefficients"], 1, 64)
	if e != nil {
		return nil, nil, e
	}
	n, a := s82Int(in, "cosine_numerator")
	d, b := s82Int(in, "cosine_denominator")
	if !a || !b || d <= 0 || n > d || n < -d {
		return nil, nil, al.Reject(al.Invalid)
	}
	c := new(big.Rat).SetFrac64(n, d)
	T := []*big.Rat{r80R(1)}
	if len(h) > 1 {
		T = append(T, c)
	}
	for i := 2; i < len(h); i++ {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		T = append(T, r80Sub(r80Mul(r80Mul(r80R(2), c), T[i-1]), T[i-2]))
	}
	if e := d88Safe(ctx, T); e != nil {
		return nil, nil, e
	}
	power, moment := r80R(0), r80R(0)
	for i, a := range h {
		for j, b := range h {
			k := i - j
			if k < 0 {
				k = -k
			}
			v := r80Mul(r80Mul(r80R(a), r80R(b)), T[k])
			power.Add(power, v)
			moment.Add(moment, r80Mul(r80R(int64(i)), v))
		}
	}
	if e := d88Safe(ctx, []*big.Rat{power, moment}); e != nil {
		return nil, nil, e
	}
	if power.Sign() < 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	return power, moment, nil
}
func d88Magnitude(ctx context.Context, in al.Inputs) (any, error) {
	p, _, e := d88Response(ctx, in)
	if e != nil {
		return nil, e
	}
	s, e := d88Scale(in)
	if e != nil {
		return nil, e
	}
	v := r80Div(p, r80Sq(s))
	if e := d88Safe(ctx, []*big.Rat{v}); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"magnitude_squared": v.RatString()})
}
func d88Delay(ctx context.Context, in al.Inputs) (any, error) {
	p, m, e := d88Response(ctx, in)
	if e != nil {
		return nil, e
	}
	if p.Sign() == 0 {
		return r80Err(al.Invalid)
	}
	v := r80Div(m, p)
	if e := d88Safe(ctx, []*big.Rat{v}); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"group_delay": v.RatString()})
}
func d88Wiener(ctx context.Context, in al.Inputs) (any, error) {
	r, e := r80Ints(ctx, in["autocorrelation"], 1, 8)
	if e != nil {
		return nil, e
	}
	p, e := r80Ints(ctx, in["crosscorrelation"], len(r), len(r))
	if e != nil {
		return nil, e
	}
	target, ok := s82Int(in, "target_variance")
	if !ok || target < 0 {
		return r80Err(al.Invalid)
	}
	n := len(r)
	a := t68Matrix(n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			k := i - j
			if k < 0 {
				k = -k
			}
			a[i][j].SetInt64(r[k])
		}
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
	cross := s82Rats(p)
	h, e := s82SolveCopy(ctx, a, cross)
	if e != nil {
		return nil, e
	}
	mse := r80Sub(r80R(target), s82Dot(cross, h))
	if mse.Sign() < 0 {
		return r80Err(al.Invalid)
	}
	return wave12Finish(ctx, map[string]any{"coefficients": r80Wire(h), "model_minimum_mse": mse.RatString()})
}
func d88Deconv(ctx context.Context, in al.Inputs) (any, error) {
	y, e := r80Ints(ctx, in["observed"], 1, 256)
	if e != nil {
		return nil, e
	}
	h, e := r80Ints(ctx, in["kernel"], 1, 64)
	if e != nil {
		return nil, e
	}
	if h[0] == 0 || len(y) < len(h) {
		return r80Err(al.Invalid)
	}
	n := len(y) - len(h) + 1
	x := []*big.Rat{}
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		z := r80R(y[i])
		for j := 1; j < len(h) && j <= i; j++ {
			z.Sub(z, r80Mul(r80R(h[j]), x[i-j]))
		}
		v := r80Div(z, r80R(h[0]))
		if e := d88Safe(ctx, []*big.Rat{v}); e != nil {
			return nil, e
		}
		x = append(x, v)
	}
	res := []*big.Rat{}
	exact := true
	for i, v := range y {
		z := r80R(v)
		for j, coef := range h {
			if i-j >= 0 && i-j < n {
				z.Sub(z, r80Mul(r80R(coef), x[i-j]))
			}
		}
		if z.Sign() != 0 {
			exact = false
		}
		res = append(res, z)
	}
	if e := d88Safe(ctx, res); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"reconstructed": r80Wire(x), "residual": r80Wire(res), "exact_convolution": exact})
}
func d88Reflect(i, n int) int {
	if n == 1 {
		return 0
	}
	p := 2 * (n - 1)
	i %= p
	if i < 0 {
		i += p
	}
	if i >= n {
		i = p - i
	}
	return i
}
func d88ReflectedPass(ctx context.Context, x []*big.Rat, h []int64, s *big.Rat) ([]*big.Rat, error) {
	out := []*big.Rat{}
	for i := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		z := r80R(0)
		for j, v := range h {
			z.Add(z, r80Mul(r80R(v), x[d88Reflect(i-j, len(x))]))
		}
		out = append(out, r80Div(z, s))
	}
	return out, d88Safe(ctx, out)
}
func d88Reverse(x []*big.Rat) []*big.Rat {
	z := []*big.Rat{}
	for i := len(x) - 1; i >= 0; i-- {
		z = append(z, x[i])
	}
	return z
}
func d88FB(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 1, 256)
	if e != nil {
		return nil, e
	}
	h, e := r80Ints(ctx, in["coefficients"], 1, 64)
	if e != nil {
		return nil, e
	}
	s, e := d88Scale(in)
	if e != nil {
		return nil, e
	}
	a, e := d88ReflectedPass(ctx, s82Rats(x), h, s)
	if e != nil {
		return nil, e
	}
	b, e := d88ReflectedPass(ctx, d88Reverse(a), h, s)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"forward": r80Wire(a), "output": r80Wire(d88Reverse(b))})
}
func d88Quant(ctx context.Context, in al.Inputs) (any, error) {
	x, e := r80Ints(ctx, in["samples"], 1, 256)
	if e != nil {
		return nil, e
	}
	step, a := s82Int(in, "step")
	min, b := s82Int(in, "minimum")
	max, c := s82Int(in, "maximum")
	initial, d := s82Int(in, "initial_error")
	if !a || !b || !c || !d || step <= 0 || min > max {
		return r80Err(al.Invalid)
	}
	span := r80Diff(max, min)
	if new(big.Int).Mod(span, r80I(step)).Sign() != 0 {
		return r80Err(al.Invalid)
	}
	err := r80I(initial)
	if new(big.Int).Lsh(new(big.Int).Abs(new(big.Int).Set(err)), 1).Cmp(r80I(step)) > 0 {
		return r80Err(al.Invalid)
	}
	out, errors := []any{}, []any{}
	for _, v := range x {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		corrected := new(big.Int).Add(r80I(v), err)
		offset := new(big.Int).Sub(corrected, r80I(min))
		q, rem := new(big.Int), new(big.Int)
		q.DivMod(offset, r80I(step), rem)
		if new(big.Int).Lsh(new(big.Int).Set(rem), 1).Cmp(r80I(step)) > 0 {
			q.Add(q, r80I(1))
		}
		y := new(big.Int).Add(r80I(min), new(big.Int).Mul(q, r80I(step)))
		if y.Cmp(r80I(min)) < 0 || y.Cmp(r80I(max)) > 0 {
			return r80Err(al.Invalid)
		}
		err.Sub(corrected, y)
		out = append(out, y.Int64())
		errors = append(errors, err.Int64())
	}
	return wave12Finish(ctx, map[string]any{"quantized": out, "error_trace": errors, "next_error": err.Int64()})
}
