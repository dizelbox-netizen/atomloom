package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerAstronomyWave120(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"astro.phase_fold_weighted_bins_int", al.Ports{"observations": al.Records, "epoch": al.Int, "period": al.Int, "bins": al.Int}, s120Fold},
		{"astro.training_box_depth_holdout_int", al.Ports{"training": al.Records, "holdout": al.Records, "candidates": al.Records, "minimum_count": al.Int}, s120Box},
		{"astro.periodic_window_exposure_coverage_int", al.Ports{"exposures": al.Records, "epoch": al.Int, "period": al.Int, "duration": al.Int, "start": al.Int, "end": al.Int}, s120Coverage},
		{"astro.aperture_mean_background_photometry_int", al.Ports{"pixels": al.Array, "variances": al.Array, "source_mask": al.Array, "background_mask": al.Array}, s120Aperture},
		{"astro.annular_median_mad_background_int", al.Ports{"pixels": al.Array, "eligible": al.Array, "center_x": al.Int, "center_y": al.Int, "inner_squared": al.Int, "outer_squared": al.Int, "clip_mad": al.Int}, s120Annulus},
		{"astro.bias_dark_flat_correct_saved_frames_int", al.Ports{"science": al.Array, "bias": al.Array, "dark": al.Array, "flat": al.Array, "exposure_numerator": al.Int, "exposure_denominator": al.Int, "flat_reference": al.Int}, s120Calibration},
		{"astro.difference_saved_frames_known_offset_int", al.Ports{"reference": al.Array, "moving": al.Array, "offset_x": al.Int, "offset_y": al.Int, "scale_numerator": al.Int, "scale_denominator": al.Int}, s120Difference},
		{"astro.catalogue_signed_angular_similarity_int", al.Ports{"query": al.Array, "catalogue": al.Records}, s120Angular},
		{"astro.spectral_equivalent_width_trapezoids_int", al.Ports{"samples": al.Records}, s120Width},
		{"astro.spectral_excess_centroid_shift_int", al.Ports{"samples": al.Records, "lower": al.Int, "upper": al.Int, "rest": al.Int, "kind": al.String}, s120Centroid},
		{"astro.coadd_saved_aligned_inverse_variance_int", al.Ports{"frames": al.Records}, s120Coadd},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func s120Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func s120Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func s120N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func s120Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func s120Label(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func s120Rat(n, d int64) *big.Rat    { return new(big.Rat).SetFrac64(n, d) }
func s120Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func s120Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func s120Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func s120Square(a *big.Rat) *big.Rat { return s120Mul(a, a) }
func s120Phase(t, epoch, period int64) int64 {
	x := (t - epoch) % period
	if x < 0 {
		x += period
	}
	return x
}

type s120Obs struct {
	tick, weight int64
	flux         *int64
}

func s120Observations(v any, lo int) ([]s120Obs, error) {
	a, e := s120Arr(v, lo, 256)
	if e != nil {
		return nil, e
	}
	o := []s120Obs{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		t, e := s120N(m["tick"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		w, e := s120N(m["weight"], 1, 1000)
		if e != nil {
			return nil, e
		}
		var f *int64
		if z, ok := m["flux"]; !ok || z != nil {
			n, e := s120N(z, -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			f = &n
		}
		o = append(o, s120Obs{t, w, f})
	}
	return o, nil
}

type s120Stats struct {
	count, missing int
	w, wx          int64
	wx2            *big.Int
}

func (s *s120Stats) add(x s120Obs) {
	if x.flux == nil {
		s.missing++
		return
	}
	s.count++
	s.w += x.weight
	s.wx += x.weight * *x.flux
	if s.wx2 == nil {
		s.wx2 = new(big.Int)
	}
	z := new(big.Int).Mul(big.NewInt(*x.flux), big.NewInt(*x.flux))
	z.Mul(z, big.NewInt(x.weight))
	s.wx2.Add(s.wx2, z)
}
func (s s120Stats) mean() *big.Rat {
	if s.w == 0 {
		return nil
	}
	return s120Rat(s.wx, s.w)
}
func (s s120Stats) err(m *big.Rat) *big.Rat {
	if s.w == 0 {
		return new(big.Rat)
	}
	z := new(big.Rat).SetInt(s.wx2)
	z.Sub(z, s120Mul(s120Rat(2*s.wx, 1), m))
	z.Add(z, s120Mul(s120Rat(s.w, 1), s120Square(m)))
	return z
}
func s120Wire(v *big.Rat) any {
	if v == nil {
		return nil
	}
	return v.RatString()
}
func s120Fold(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := s120Observations(in["observations"], 0)
	if e != nil {
		return nil, e
	}
	ep, e := s120N(in["epoch"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	p, e := s120N(in["period"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	k, e := s120N(in["bins"], 1, 64)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	stats := make([]s120Stats, k)
	for i, x := range a {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		z := s120Phase(x.tick, ep, p)
		b := z * k / p
		stats[b].add(x)
		rows = append(rows, al.Inputs{"ordinal": i, "phase": s120Rat(z, p).RatString(), "bin": b})
	}
	out := []any{}
	for i, s := range stats {
		out = append(out, al.Inputs{"bin": i, "measured": s.count, "missing": s.missing, "weight": s.w, "mean": s120Wire(s.mean())})
	}
	return wave12Finish(ctx, al.Inputs{"observations": rows, "bins": out})
}

type s120Candidate struct{ p, e, o, w int64 }

func s120Group(a []s120Obs, c s120Candidate) (s120Stats, s120Stats) {
	var i, o s120Stats
	for _, x := range a {
		if s120Phase(x.tick, c.e+c.o, c.p) < c.w {
			i.add(x)
		} else {
			o.add(x)
		}
	}
	return i, o
}
func s120Box(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := s120Observations(in["training"], 1)
	if e != nil {
		return nil, e
	}
	b, e := s120Observations(in["holdout"], 1)
	if e != nil {
		return nil, e
	}
	last := a[0].tick
	for _, x := range a {
		if x.tick > last {
			last = x.tick
		}
	}
	for _, x := range b {
		if x.tick <= last {
			return s120Err(al.Invalid)
		}
	}
	mn, e := s120N(in["minimum_count"], 1, 128)
	if e != nil {
		return nil, e
	}
	xs, e := s120Arr(in["candidates"], 1, 64)
	if e != nil {
		return nil, e
	}
	cs := []s120Candidate{}
	seen := map[s120Candidate]bool{}
	rows := []any{}
	best := -1
	tie := false
	var score *big.Rat
	var bi, bo, bmean *big.Rat
	for j, x := range xs {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 4 {
			return s120Err(al.Invalid)
		}
		p, e := s120N(m["period"], 2, 1000000000)
		if e != nil {
			return nil, e
		}
		ep, e := s120N(m["epoch"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		o, e := s120N(m["offset"], 0, p-1)
		if e != nil {
			return nil, e
		}
		w, e := s120N(m["width"], 1, p-1)
		if e != nil {
			return nil, e
		}
		c := s120Candidate{p, ep, o, w}
		if seen[c] {
			return s120Err(al.Invalid)
		}
		seen[c] = true
		cs = append(cs, c)
		i, z := s120Group(a, c)
		im, om := i.mean(), z.mean()
		var depth, improve any
		eligible := false
		if im != nil && om != nil {
			d := s120Sub(om, im)
			depth = d.RatString()
			if int64(i.count) >= mn && int64(z.count) >= mn && d.Sign() > 0 {
				eligible = true
				s := s120Mul(s120Rat(i.w*z.w, i.w+z.w), s120Square(d))
				improve = s.RatString()
				if score == nil || s.Cmp(score) > 0 {
					best = j
					score = s
					tie = false
					bi, bo = im, om
					bmean = s120Rat(i.wx+z.wx, i.w+z.w)
				} else if s.Cmp(score) == 0 {
					tie = true
				}
			}
		}
		rows = append(rows, al.Inputs{"ordinal": j, "inside": i.count, "outside": z.count, "inside_missing": i.missing, "outside_missing": z.missing, "inside_mean": s120Wire(im), "outside_mean": s120Wire(om), "depth": depth, "eligible": eligible, "improvement": improve})
	}
	var selected, hold any
	status := "no_eligible"
	if best >= 0 {
		if tie {
			status = "tie"
		} else {
			status = "selected"
			selected = best
			i, o := s120Group(b, cs[best])
			var fixed, baseline, delta, depth any
			if i.count+o.count > 0 {
				x := s120Add(i.err(bi), o.err(bo))
				y := s120Add(i.err(bmean), o.err(bmean))
				fixed, baseline, delta = x.RatString(), y.RatString(), s120Sub(y, x).RatString()
			}
			if i.mean() != nil && o.mean() != nil {
				depth = s120Sub(o.mean(), i.mean()).RatString()
			}
			hold = al.Inputs{"inside": i.count, "outside": o.count, "inside_missing": i.missing, "outside_missing": o.missing, "fixed_training_sse": fixed, "training_null_sse": baseline, "improvement": delta, "observed_depth": depth}
		}
	}
	return wave12Finish(ctx, al.Inputs{"candidates": rows, "status": status, "selected": selected, "holdout": hold})
}
func s120Coverage(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 6); e != nil {
		return nil, e
	}
	ep, e := s120N(in["epoch"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	p, e := s120N(in["period"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	d, e := s120N(in["duration"], 1, p)
	if e != nil {
		return nil, e
	}
	l, e := s120N(in["start"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	r, e := s120N(in["end"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	if l >= r {
		return s120Err(al.Invalid)
	}
	a, e := s120Arr(in["exposures"], 0, 256)
	if e != nil {
		return nil, e
	}
	ranges := [][2]int64{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return s120Err(al.Invalid)
		}
		s, e := s120N(m["start"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		z, e := s120N(m["end"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if s >= z {
			return s120Err(al.Invalid)
		}
		ranges = append(ranges, [2]int64{s, z})
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	merged := [][2]int64{}
	for _, x := range ranges {
		if len(merged) == 0 || merged[len(merged)-1][1] < x[0] {
			merged = append(merged, x)
		} else if x[1] > merged[len(merged)-1][1] {
			merged[len(merged)-1][1] = x[1]
		}
	}
	start := l - s120Phase(l, ep, p)
	if start+d <= l {
		start += p
	}
	rows := []any{}
	total, covered := int64(0), int64(0)
	for x := start; x < r; x += p {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		if len(rows) >= 128 {
			return s120Err(al.Limit)
		}
		lo, hi := x, x+d
		if lo < l {
			lo = l
		}
		if hi > r {
			hi = r
		}
		if lo >= hi {
			continue
		}
		w := int64(0)
		for _, v := range merged {
			a, b := lo, hi
			if v[0] > a {
				a = v[0]
			}
			if v[1] < b {
				b = v[1]
			}
			if b > a {
				w += b - a
			}
		}
		total += hi - lo
		covered += w
		rows = append(rows, al.Inputs{"window_start": x, "start": lo, "end": hi, "covered_ticks": w, "fraction": s120Rat(w, hi-lo).RatString()})
	}
	var frac any
	if total > 0 {
		frac = s120Rat(covered, total).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"windows": rows, "modeled_ticks": total, "covered_ticks": covered, "fraction": frac})
}

type s120Grid [][]*int64

func s120ReadGrid(v any, lo, hi int64) (s120Grid, error) {
	a, e := s120Arr(v, 1, 32)
	if e != nil {
		return nil, e
	}
	o := s120Grid{}
	n := -1
	for _, x := range a {
		b, e := s120Arr(x, 1, 32)
		if e != nil {
			return nil, e
		}
		if n < 0 {
			n = len(b)
		}
		if len(b) != n {
			return nil, al.Reject(al.Invalid)
		}
		r := []*int64{}
		for _, z := range b {
			if z == nil {
				r = append(r, nil)
				continue
			}
			v, e := s120N(z, lo, hi)
			if e != nil {
				return nil, e
			}
			r = append(r, &v)
		}
		o = append(o, r)
	}
	return o, nil
}
func s120Same(a, b s120Grid) bool { return len(a) == len(b) && len(a[0]) == len(b[0]) }
func s120Mask(v any, h, w int) ([][]bool, error) {
	a, e := s120Arr(v, h, h)
	if e != nil {
		return nil, e
	}
	o := [][]bool{}
	for _, x := range a {
		b, e := s120Arr(x, w, w)
		if e != nil {
			return nil, e
		}
		r := []bool{}
		for _, z := range b {
			v, ok := z.(bool)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			r = append(r, v)
		}
		o = append(o, r)
	}
	return o, nil
}
func s120Aperture(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 4); e != nil {
		return nil, e
	}
	p, e := s120ReadGrid(in["pixels"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	v, e := s120ReadGrid(in["variances"], 0, 1000000000)
	if e != nil {
		return nil, e
	}
	if !s120Same(p, v) {
		return s120Err(al.Invalid)
	}
	h, w := len(p), len(p[0])
	src, e := s120Mask(in["source_mask"], h, w)
	if e != nil {
		return nil, e
	}
	bg, e := s120Mask(in["background_mask"], h, w)
	if e != nil {
		return nil, e
	}
	var sc, bc, sm, bm int64
	ss, bs, sv, bv := int64(0), int64(0), int64(0), int64(0)
	varUnknown := false
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		for x := 0; x < w; x++ {
			if src[y][x] && bg[y][x] {
				return s120Err(al.Invalid)
			}
			if !src[y][x] && !bg[y][x] {
				continue
			}
			z := p[y][x]
			if z == nil {
				if src[y][x] {
					sm++
				} else {
					bm++
				}
				continue
			}
			if src[y][x] {
				sc++
				ss += *z
				if v[y][x] != nil {
					sv += *v[y][x]
				} else {
					varUnknown = true
				}
			} else {
				bc++
				bs += *z
				if v[y][x] != nil {
					bv += *v[y][x]
				} else {
					varUnknown = true
				}
			}
		}
	}
	if sc+sm == 0 || bc+bm == 0 {
		return s120Err(al.Invalid)
	}
	var sky, net, variance any
	if bc > 0 {
		m := s120Rat(bs, bc)
		sky = m.RatString()
		if sc > 0 {
			net = s120Sub(s120Rat(ss, 1), s120Mul(s120Rat(sc, 1), m)).RatString()
			if !varUnknown {
				variance = s120Add(s120Rat(sv, 1), s120Rat(sc*sc*bv, bc*bc)).RatString()
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"source_measured": sc, "source_missing": sm, "background_measured": bc, "background_missing": bm, "source_sum": ss, "background_mean": sky, "net_flux": net, "independent_variance": variance})
}
func s120Median(a []*big.Rat) *big.Rat {
	b := append([]*big.Rat{}, a...)
	sort.Slice(b, func(i, j int) bool { return b[i].Cmp(b[j]) < 0 })
	return s120Mul(s120Add(b[(len(b)-1)/2], b[len(b)/2]), s120Rat(1, 2))
}
func s120Annulus(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 7); e != nil {
		return nil, e
	}
	p, e := s120ReadGrid(in["pixels"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	h, w := len(p), len(p[0])
	mask, e := s120Mask(in["eligible"], h, w)
	if e != nil {
		return nil, e
	}
	cx, e := s120N(in["center_x"], 0, int64(w-1))
	if e != nil {
		return nil, e
	}
	cy, e := s120N(in["center_y"], 0, int64(h-1))
	if e != nil {
		return nil, e
	}
	inner, e := s120N(in["inner_squared"], 0, 4096)
	if e != nil {
		return nil, e
	}
	outer, e := s120N(in["outer_squared"], 1, 4096)
	if e != nil {
		return nil, e
	}
	if inner >= outer {
		return s120Err(al.Invalid)
	}
	clip, e := s120N(in["clip_mad"], 0, 16)
	if e != nil {
		return nil, e
	}
	values := []*big.Rat{}
	idx := []any{}
	missing := 0
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		for x := 0; x < w; x++ {
			dx, dy := int64(x)-cx, int64(y)-cy
			d := dx*dx + dy*dy
			if !mask[y][x] || d < inner || d >= outer {
				continue
			}
			if p[y][x] == nil {
				missing++
				continue
			}
			values = append(values, s120Rat(*p[y][x], 1))
			idx = append(idx, []int{y, x})
		}
	}
	var med, mad, bg any
	kept := []any{}
	if len(values) > 0 {
		m := s120Median(values)
		dev := []*big.Rat{}
		for _, v := range values {
			dev = append(dev, new(big.Rat).Abs(s120Sub(v, m)))
		}
		a := s120Median(dev)
		med, mad = m.RatString(), a.RatString()
		limit := s120Mul(a, s120Rat(clip, 1))
		v := []*big.Rat{}
		for i, d := range dev {
			if d.Cmp(limit) <= 0 {
				kept = append(kept, idx[i])
				v = append(v, values[i])
			}
		}
		if len(v) > 0 {
			bg = s120Median(v).RatString()
		}
	}
	return wave12Finish(ctx, al.Inputs{"measured": len(values), "missing": missing, "median": med, "mad": mad, "retained_pixels": kept, "clipped_background": bg})
}
func s120Calibration(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 7); e != nil {
		return nil, e
	}
	grids := []s120Grid{}
	for _, k := range []string{"science", "bias", "dark", "flat"} {
		v, e := s120ReadGrid(in[k], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if len(grids) > 0 && !s120Same(grids[0], v) {
			return s120Err(al.Invalid)
		}
		grids = append(grids, v)
	}
	n, e := s120N(in["exposure_numerator"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := s120N(in["exposure_denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	f, e := s120N(in["flat_reference"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	issues := []any{}
	for y, row := range grids[0] {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		out := []any{}
		for x, s := range row {
			b, dk, fl := grids[1][y][x], grids[2][y][x], grids[3][y][x]
			var z any
			reason := ""
			if s == nil || b == nil || dk == nil || fl == nil {
				reason = "missing"
			} else if *fl <= 0 {
				reason = "nonpositive_flat"
			} else {
				v := s120Sub(s120Rat(*s-*b, 1), s120Mul(s120Rat(*dk, 1), s120Rat(n, d)))
				z = s120Mul(v, s120Rat(f, *fl)).RatString()
			}
			if reason != "" {
				issues = append(issues, al.Inputs{"row": y, "column": x, "reason": reason})
			}
			out = append(out, z)
		}
		rows = append(rows, out)
	}
	return wave12Finish(ctx, al.Inputs{"corrected": rows, "issues": issues})
}
func s120Difference(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 6); e != nil {
		return nil, e
	}
	a, e := s120ReadGrid(in["reference"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	b, e := s120ReadGrid(in["moving"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	dx, e := s120N(in["offset_x"], -32, 32)
	if e != nil {
		return nil, e
	}
	dy, e := s120N(in["offset_y"], -32, 32)
	if e != nil {
		return nil, e
	}
	n, e := s120N(in["scale_numerator"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := s120N(in["scale_denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	scale := s120Rat(n, d)
	rows := []any{}
	count, overlap := 0, 0
	sum, sq := new(big.Rat), new(big.Rat)
	for y, r := range a {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		out := []any{}
		for x, v := range r {
			mx, my := int64(x)-dx, int64(y)-dy
			var z any
			if mx >= 0 && mx < int64(len(b[0])) && my >= 0 && my < int64(len(b)) {
				overlap++
				w := b[my][mx]
				if v != nil && w != nil {
					s := s120Sub(s120Rat(*v, 1), s120Mul(scale, s120Rat(*w, 1)))
					z = s.RatString()
					count++
					sum.Add(sum, s)
					sq.Add(sq, s120Square(s))
				}
			}
			out = append(out, z)
		}
		rows = append(rows, out)
	}
	var mean any
	if count > 0 {
		mean = s120Mul(sq, s120Rat(1, int64(count))).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"difference": rows, "overlap_pixels": overlap, "measured_pixels": count, "sum": sum.RatString(), "squared_sum": sq.RatString(), "mean_squared": mean})
}
func s120Vector(ctx context.Context, v any) ([]int64, int64, error) {
	a, e := r80Ints(ctx, v, 3, 3)
	if e != nil {
		return nil, 0, e
	}
	n := int64(0)
	for _, x := range a {
		if x < -1000000 || x > 1000000 {
			return nil, 0, al.Reject(al.Invalid)
		}
		n += x * x
	}
	if n == 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	return a, n, nil
}
func s120Angular(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 2); e != nil {
		return nil, e
	}
	q, qn, e := s120Vector(ctx, in["query"])
	if e != nil {
		return nil, e
	}
	a, e := s120Arr(in["catalogue"], 0, 128)
	if e != nil {
		return nil, e
	}
	type cand struct {
		id            string
		ordinal, sign int
		sq            *big.Rat
	}
	rows := []cand{}
	seen := map[string]bool{}
	for i, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return s120Err(al.Invalid)
		}
		id, e := s120Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return s120Err(al.Invalid)
		}
		seen[id] = true
		v, n, e := s120Vector(ctx, m["vector"])
		if e != nil {
			return nil, e
		}
		dot := int64(0)
		for j, z := range q {
			dot += z * v[j]
		}
		num := new(big.Int).Mul(big.NewInt(dot), big.NewInt(dot))
		den := new(big.Int).Mul(big.NewInt(qn), big.NewInt(n))
		rows = append(rows, cand{id, i, big.NewInt(dot).Sign(), new(big.Rat).SetFrac(num, den)})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		x, y := rows[i], rows[j]
		if x.sign != y.sign {
			return x.sign > y.sign
		}
		c := x.sq.Cmp(y.sq)
		if x.sign < 0 {
			return c < 0
		}
		return c > 0
	})
	out := []any{}
	for _, x := range rows {
		out = append(out, al.Inputs{"id": x.id, "ordinal": x.ordinal, "sign": x.sign, "cosine_squared": x.sq.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"ranked": out})
}

type s120Spectrum struct {
	w, c int64
	f    *int64
}

func s120SpectrumRead(v any) ([]s120Spectrum, error) {
	a, e := s120Arr(v, 1, 256)
	if e != nil {
		return nil, e
	}
	o := []s120Spectrum{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		w, e := s120N(m["wavelength"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		if len(o) > 0 && w <= o[len(o)-1].w {
			return nil, al.Reject(al.Invalid)
		}
		c, e := s120N(m["continuum"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		var f *int64
		if z, ok := m["flux"]; !ok || z != nil {
			n, e := s120N(z, -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			f = &n
		}
		o = append(o, s120Spectrum{w, c, f})
	}
	return o, nil
}
func s120Width(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := s120SpectrumRead(in["samples"])
	if e != nil {
		return nil, e
	}
	s := new(big.Rat)
	covered := int64(0)
	rows := []any{}
	for i := 1; i < len(a); i++ {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		x, y := a[i-1], a[i]
		if x.f == nil || y.f == nil {
			continue
		}
		z := s120Mul(s120Add(s120Rat(x.c-*x.f, x.c), s120Rat(y.c-*y.f, y.c)), s120Rat(y.w-x.w, 2))
		s.Add(s, z)
		covered += y.w - x.w
		rows = append(rows, al.Inputs{"left": i - 1, "right": i, "width": z.RatString()})
	}
	var width any
	if covered > 0 {
		width = s.RatString()
	}
	return wave12Finish(ctx, al.Inputs{"equivalent_width": width, "covered_wavelength": covered, "segments": rows})
}
func s120Centroid(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 5); e != nil {
		return nil, e
	}
	a, e := s120SpectrumRead(in["samples"])
	if e != nil {
		return nil, e
	}
	lo, e := s120N(in["lower"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	hi, e := s120N(in["upper"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	if lo > hi {
		return s120Err(al.Invalid)
	}
	rest, e := s120N(in["rest"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	k, ok := in["kind"].(string)
	if !ok || k != "emission" && k != "absorption" {
		return s120Err(al.Invalid)
	}
	sum, weight := int64(0), int64(0)
	missing := 0
	idx := []int{}
	for i, x := range a {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		if x.w < lo || x.w > hi {
			continue
		}
		if x.f == nil {
			missing++
			continue
		}
		w := *x.f - x.c
		if k == "absorption" {
			w = -w
		}
		if w <= 0 {
			continue
		}
		idx = append(idx, i)
		weight += w
		sum += x.w * w
	}
	var center, shift any
	if weight > 0 {
		v := s120Rat(sum, weight)
		center = v.RatString()
		shift = s120Sub(s120Mul(v, s120Rat(1, rest)), s120Rat(1, 1)).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"indices": idx, "missing": missing, "weight": weight, "centroid": center, "fractional_wavelength_shift": shift})
}
func s120Coadd(ctx context.Context, in al.Inputs) (any, error) {
	if e := s120Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := s120Arr(in["frames"], 1, 16)
	if e != nil {
		return nil, e
	}
	values, vars := []s120Grid{}, []s120Grid{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return s120Err(al.Invalid)
		}
		v, e := s120ReadGrid(m["values"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		s, e := s120ReadGrid(m["variances"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		if !s120Same(v, s) || len(values) > 0 && !s120Same(values[0], v) {
			return s120Err(al.Invalid)
		}
		values = append(values, v)
		vars = append(vars, s)
	}
	means, variance, counts := []any{}, []any{}, []any{}
	for y, row := range values[0] {
		if ctx.Err() != nil {
			return s120Err(al.Canceled)
		}
		mr, vr, cr := []any{}, []any{}, []int{}
		for x := range row {
			w, z := new(big.Rat), new(big.Rat)
			count := 0
			for i, v := range values {
				p, s := v[y][x], vars[i][y][x]
				if p == nil || s == nil {
					continue
				}
				q := s120Rat(1, *s)
				w.Add(w, q)
				z.Add(z, s120Mul(q, s120Rat(*p, 1)))
				count++
			}
			var mean, va any
			if count > 0 {
				mean = new(big.Rat).Quo(z, w).RatString()
				va = new(big.Rat).Inv(w).RatString()
			}
			mr = append(mr, mean)
			vr = append(vr, va)
			cr = append(cr, count)
		}
		means = append(means, mr)
		variance = append(variance, vr)
		counts = append(counts, cr)
	}
	return wave12Finish(ctx, al.Inputs{"mean": means, "independent_variance": variance, "contributing_frames": counts})
}
