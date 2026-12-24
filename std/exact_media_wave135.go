package std

import (
	"context"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"unicode/utf8"
)

func registerMediaWave135(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"media.decode_supported_smpte_timecode", al.Ports{"profile": al.String, "timecode": al.String}, m135TCDecode},
		{"media.encode_supported_smpte_timecode", al.Ports{"profile": al.String, "frame": al.Int}, m135TCEncode},
		{"media.rescale_cumulative_frame_durations_int", al.Ports{"durations": al.Array, "numerator": al.Int, "denominator": al.Int}, m135Rescale},
		{"media.project_source_cue_intervals_through_edits_int", al.Ports{"edits": al.Records, "cues": al.Records}, m135Project},
		{"media.compose_affine_edit_lists_int", al.Ports{"first": al.Records, "second": al.Records, "intermediate_id": al.String}, m135Compose},
		{"media.minimum_loss_adjacent_transition_overlaps_int", al.Ports{"durations": al.Array, "protected": al.Array, "targets": al.Array, "weights": al.Array}, m135Transitions},
		{"media.minimum_cost_timed_caption_line_segmentation_int", al.Ports{"tokens": al.Records, "line_width": al.Int, "max_lines": al.Int, "min_duration": al.Int, "max_duration": al.Int, "ticks_per_second": al.Int, "max_chars_per_second": al.Int, "cue_cost": al.Int}, m135Caption},
		{"media.minimum_weighted_cue_retiming_int", al.Ports{"cues": al.Records, "min_gap": al.Int}, m135Retime},
		{"media.audit_saved_packet_reorder_evidence_int", al.Ports{"packets": al.Records}, m135Packet},
		{"media.minimum_gop_seek_decode_cache_plan_int", al.Ports{"frame_count": al.Int, "keyframes": al.Array, "requests": al.Array, "cache_capacity": al.Int}, m135Seek},
		{"media.sample_declared_rational_frame_cadence_int", al.Ports{"boundaries": al.Array, "origin": al.Int, "step_numerator": al.Int, "step_denominator": al.Int, "count": al.Int}, m135Cadence},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func m135Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func m135N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func m135A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func m135Ints(v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := m135A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = m135N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func m135Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func m135Str(v any) (string, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func m135R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func m135Q(a, b int64) *big.Rat      { return new(big.Rat).SetFrac64(a, b) }
func m135Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func m135Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func m135Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func m135Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func m135Wire(a []int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x
	}
	return o
}
func m135Abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
func m135Min(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
func m135Max(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func m135Profile(v any) (int64, int64, error) {
	s, ok := v.(string)
	if !ok {
		return 0, 0, al.Reject(al.Invalid)
	}
	switch s {
	case "24":
		return 24, 0, nil
	case "25":
		return 25, 0, nil
	case "30":
		return 30, 0, nil
	case "50":
		return 50, 0, nil
	case "60":
		return 60, 0, nil
	case "29.97df":
		return 30, 2, nil
	case "59.94df":
		return 60, 4, nil
	}
	return 0, 0, al.Reject(al.Invalid)
}
func m135Day(f, d int64) int64 { return 86400*f - 1296*d }
func m135TCDecode(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 2); e != nil {
		return nil, e
	}
	f, d, e := m135Profile(in["profile"])
	if e != nil {
		return nil, e
	}
	s, ok := in["timecode"].(string)
	if !ok || len(s) != 11 || s[2] != ':' || s[5] != ':' || d == 0 && s[8] != ':' || d > 0 && s[8] != ';' {
		return nil, al.Reject(al.Invalid)
	}
	vals := []int64{}
	for _, i := range []int{0, 3, 6, 9} {
		a, b := s[i], s[i+1]
		if a < '0' || a > '9' || b < '0' || b > '9' {
			return nil, al.Reject(al.Invalid)
		}
		vals = append(vals, int64(a-'0')*10+int64(b-'0'))
	}
	h, m, z, k := vals[0], vals[1], vals[2], vals[3]
	if h >= 24 || m >= 60 || z >= 60 || k >= f || d > 0 && m%10 != 0 && z == 0 && k < d {
		return nil, al.Reject(al.Invalid)
	}
	min := h*60 + m
	frame := (h*3600+m*60+z)*f + k - d*(min-min/10)
	return map[string]any{"frame": frame, "frames_per_day": m135Day(f, d)}, nil
}
func m135TCEncode(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 2); e != nil {
		return nil, e
	}
	f, d, e := m135Profile(in["profile"])
	if e != nil {
		return nil, e
	}
	x, e := m135N(in["frame"], 0, m135Day(f, d)-1)
	if e != nil {
		return nil, e
	}
	minute := int64(0)
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		skip := int64(0)
		if minute%10 != 0 {
			skip = d
		}
		n := 60*f - skip
		if x < n {
			x += skip
			break
		}
		x -= n
		minute++
	}
	sep := ":"
	if d > 0 {
		sep = ";"
	}
	return map[string]any{"timecode": fmt.Sprintf("%02d:%02d:%02d%s%02d", minute/60, minute%60, x/f, sep, x%f), "frames_per_day": m135Day(f, d)}, nil
}
func m135Rescale(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 3); e != nil {
		return nil, e
	}
	a, e := m135Ints(in["durations"], 1, 512, 1, 1000000000)
	if e != nil {
		return nil, e
	}
	n, e := m135N(in["numerator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := m135N(in["denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	sum, last := int64(0), int64(0)
	out := []any{}
	for _, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum += x
		v := sum * n
		q, r := v/d, v%d
		if 2*r >= d {
			q++
		}
		if q <= last {
			return nil, al.Reject(al.Invalid)
		}
		err := m135Sub(m135R(q), m135Q(v, d))
		out = append(out, map[string]any{"end": q, "duration": q - last, "rounding_error": err.RatString()})
		last = q
	}
	return map[string]any{"frames": out, "total_source": sum, "total_target": last}, nil
}

type m135Edit struct {
	source     string
	s, e, d, f int64
	reverse    bool
}

func m135Edits(v any) ([]m135Edit, error) {
	a, e := m135A(v, 1, 128)
	if e != nil {
		return nil, e
	}
	out := []m135Edit{}
	for _, x := range a {
		r, e := m135Row(x, "source", "source_start", "source_end", "destination_start", "destination_end", "reverse")
		if e != nil {
			return nil, e
		}
		var q m135Edit
		q.source, e = m135Str(r["source"])
		if e != nil {
			return nil, e
		}
		v := []*int64{&q.s, &q.e, &q.d, &q.f}
		for i, k := range []string{"source_start", "source_end", "destination_start", "destination_end"} {
			*v[i], e = m135N(r[k], -1000000000, 1000000000)
			if e != nil {
				return nil, e
			}
		}
		rv, ok := r["reverse"].(bool)
		if !ok || q.s >= q.e || q.d >= q.f {
			return nil, al.Reject(al.Invalid)
		}
		q.reverse = rv
		for _, a := range out {
			if q.d < a.f && a.d < q.f {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, q)
	}
	return out, nil
}
func (e m135Edit) mapTime(x *big.Rat) *big.Rat {
	q := m135Mul(m135Sub(x, m135R(e.s)), m135Q(e.f-e.d, e.e-e.s))
	if e.reverse {
		return m135Sub(m135R(e.f), q)
	}
	return m135Add(m135R(e.d), q)
}
func (e m135Edit) inverse(x *big.Rat) *big.Rat {
	q := m135Sub(x, m135R(e.d))
	if e.reverse {
		q = m135Sub(m135R(e.f), x)
	}
	return m135Add(m135R(e.s), m135Mul(q, m135Q(e.e-e.s, e.f-e.d)))
}
func m135Order(a, b *big.Rat) (*big.Rat, *big.Rat) {
	if a.Cmp(b) > 0 {
		return b, a
	}
	return a, b
}
func m135Project(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 2); e != nil {
		return nil, e
	}
	es, e := m135Edits(in["edits"])
	if e != nil {
		return nil, e
	}
	a, e := m135A(in["cues"], 0, 256)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	unused := []any{}
	for i, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := m135Row(x, "source", "start", "end")
		if e != nil {
			return nil, e
		}
		s, e := m135Str(r["source"])
		if e != nil {
			return nil, e
		}
		l, e := m135N(r["start"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		h, e := m135N(r["end"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if l >= h {
			return nil, al.Reject(al.Invalid)
		}
		found := false
		for j, v := range es {
			if v.source != s {
				continue
			}
			p, q := m135Max(l, v.s), m135Min(h, v.e)
			if p >= q {
				continue
			}
			u, w := m135Order(v.mapTime(m135R(p)), v.mapTime(m135R(q)))
			rows = append(rows, map[string]any{"cue": int64(i), "edit": int64(j), "source_start": p, "source_end": q, "destination_start": u.RatString(), "destination_end": w.RatString(), "reverse": v.reverse})
			found = true
			if len(rows) > 4096 {
				return nil, al.Reject(al.Limit)
			}
		}
		if !found {
			unused = append(unused, int64(i))
		}
	}
	return map[string]any{"fragments": rows, "unmapped_cues": unused}, nil
}
func m135Compose(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 3); e != nil {
		return nil, e
	}
	a, e := m135Edits(in["first"])
	if e != nil {
		return nil, e
	}
	b, e := m135Edits(in["second"])
	if e != nil {
		return nil, e
	}
	id, e := m135Str(in["intermediate_id"])
	if e != nil {
		return nil, e
	}
	rows, gaps := []any{}, []any{}
	for j, y := range b {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if y.source != id {
			return nil, al.Reject(al.Invalid)
		}
		cov := [][2]int64{}
		for i, x := range a {
			l, h := m135Max(x.d, y.s), m135Min(x.f, y.e)
			if l >= h {
				continue
			}
			cov = append(cov, [2]int64{l, h})
			s, t := m135Order(x.inverse(m135R(l)), x.inverse(m135R(h)))
			u, v := m135Order(y.mapTime(m135R(l)), y.mapTime(m135R(h)))
			rows = append(rows, map[string]any{"first_edit": int64(i), "second_edit": int64(j), "source": x.source, "source_start": s.RatString(), "source_end": t.RatString(), "destination_start": u.RatString(), "destination_end": v.RatString(), "reverse": x.reverse != y.reverse})
			if len(rows) > 4096 {
				return nil, al.Reject(al.Limit)
			}
		}
		sort.Slice(cov, func(i, j int) bool { return cov[i][0] < cov[j][0] })
		pos := y.s
		addgap := func(l, h int64) {
			if l < h {
				u, v := m135Order(y.mapTime(m135R(l)), y.mapTime(m135R(h)))
				gaps = append(gaps, map[string]any{"second_edit": int64(j), "intermediate_start": l, "intermediate_end": h, "destination_start": u.RatString(), "destination_end": v.RatString()})
			}
		}
		for _, x := range cov {
			addgap(pos, x[0])
			pos = x[1]
		}
		addgap(pos, y.e)
		if len(gaps) > 4096 {
			return nil, al.Reject(al.Limit)
		}
	}
	return map[string]any{"fragments": rows, "unmapped_fragments": gaps}, nil
}
func m135Transitions(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 4); e != nil {
		return nil, e
	}
	d, e := m135Ints(in["durations"], 1, 32, 1, 256)
	if e != nil {
		return nil, e
	}
	n := len(d)
	p, e := m135Ints(in["protected"], n, n, 0, 256)
	if e != nil {
		return nil, e
	}
	t, e := m135Ints(in["targets"], n-1, n-1, 0, 256)
	if e != nil {
		return nil, e
	}
	w, e := m135Ints(in["weights"], n-1, n-1, 1, 1000000)
	if e != nil {
		return nil, e
	}
	avail := make([]int64, n)
	for i := range d {
		if p[i] > d[i] {
			return nil, al.Reject(al.Invalid)
		}
		avail[i] = d[i] - p[i]
	}
	const inf int64 = 1 << 60
	dp := make([][]int64, n)
	ch := make([][]int64, n)
	for i := range dp {
		dp[i] = make([]int64, 257)
		ch[i] = make([]int64, 257)
		for j := range dp[i] {
			dp[i][j] = inf
			ch[i][j] = -1
		}
	}
	for j := int64(0); j <= avail[n-1]; j++ {
		dp[n-1][j] = 0
	}
	work := 0
	for i := n - 2; i >= 0; i-- {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for prev := int64(0); prev <= avail[i]; prev++ {
			for next := int64(0); next <= m135Min(avail[i]-prev, avail[i+1]); next++ {
				work++
				if work > 2000000 {
					return nil, al.Reject(al.Limit)
				}
				if dp[i+1][next] == inf {
					continue
				}
				v := w[i]*m135Abs(next-t[i]) + dp[i+1][next]
				if v < dp[i][prev] {
					dp[i][prev] = v
					ch[i][prev] = next
				}
			}
		}
	}
	ov, starts := []int64{}, []int64{0}
	prev := int64(0)
	for i := 0; i < n-1; i++ {
		v := ch[i][prev]
		ov = append(ov, v)
		starts = append(starts, starts[i]+d[i]-v)
		prev = v
	}
	return map[string]any{"loss": dp[0][0], "overlaps": m135Wire(ov), "starts": m135Wire(starts), "duration": starts[n-1] + d[n-1]}, nil
}
func m135Caption(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 8); e != nil {
		return nil, e
	}
	a, e := m135A(in["tokens"], 1, 64)
	if e != nil {
		return nil, e
	}
	width, e := m135N(in["line_width"], 1, 128)
	if e != nil {
		return nil, e
	}
	lines, e := m135N(in["max_lines"], 1, 3)
	if e != nil {
		return nil, e
	}
	mn, e := m135N(in["min_duration"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	mx, e := m135N(in["max_duration"], mn, 1000000)
	if e != nil {
		return nil, e
	}
	ticks, e := m135N(in["ticks_per_second"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	cps, e := m135N(in["max_chars_per_second"], 1, 1000)
	if e != nil {
		return nil, e
	}
	fee, e := m135N(in["cue_cost"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	type token struct{ length, start, end int64 }
	ts := []token{}
	for _, x := range a {
		r, e := m135Row(x, "length", "start", "end")
		if e != nil {
			return nil, e
		}
		n, e := m135N(r["length"], 1, 128)
		if e != nil {
			return nil, e
		}
		s, e := m135N(r["start"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		f, e := m135N(r["end"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		if s >= f || len(ts) > 0 && s < ts[len(ts)-1].end {
			return nil, al.Reject(al.Invalid)
		}
		ts = append(ts, token{n, s, f})
	}
	const inf int64 = 1 << 60
	type result struct {
		cost   int64
		breaks []int64
	}
	n := len(ts)
	dp := make([]int64, n+1)
	ends := make([]int, n)
	chosen := make([][]int64, n)
	for i := range ends {
		dp[i] = inf
		ends[i] = -1
	}
	work := 0
	for i := n - 1; i >= 0; i-- {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		chars := int64(-1)
		for j := i; j < n; j++ {
			chars += ts[j].length + 1
			dur := ts[j].end - ts[i].start
			if dur > mx || chars > width*lines+lines-1 {
				break
			}
			if dur < mn || chars*ticks > cps*dur || dp[j+1] == inf {
				continue
			}
			best := result{cost: inf}
			var walk func(int, int64, int64, []int64) error
			walk = func(k int, left, co int64, br []int64) error {
				work++
				if work > 200000 {
					return al.Reject(al.Limit)
				}
				if c.Err() != nil {
					return al.Reject(al.Canceled)
				}
				if k > j {
					if co < best.cost {
						best = result{co, append([]int64{}, br...)}
					}
					return nil
				}
				if left == 0 {
					return nil
				}
				l := int64(-1)
				for z := k; z <= j; z++ {
					l += ts[z].length + 1
					if l > width {
						break
					}
					v := width - l
					if e := walk(z+1, left-1, co+v*v, append(br, int64(z+1))); e != nil {
						return e
					}
				}
				return nil
			}
			if e := walk(i, lines, 0, nil); e != nil {
				return nil, e
			}
			if best.cost < inf && fee+best.cost+dp[j+1] < dp[i] {
				dp[i] = fee + best.cost + dp[j+1]
				ends[i] = j + 1
				chosen[i] = best.breaks
			}
		}
	}
	rows := []any{}
	if dp[0] == inf {
		return map[string]any{"found": false, "cost": nil, "cues": rows}, nil
	}
	for i := 0; i < n; {
		j := ends[i]
		rows = append(rows, map[string]any{"token_start": int64(i), "token_end": int64(j), "start": ts[i].start, "end": ts[j-1].end, "line_end_tokens": m135Wire(chosen[i])})
		i = j
	}
	return map[string]any{"found": true, "cost": dp[0], "cues": rows}, nil
}
func m135Retime(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 2); e != nil {
		return nil, e
	}
	a, e := m135A(in["cues"], 1, 32)
	if e != nil {
		return nil, e
	}
	gap, e := m135N(in["min_gap"], 0, 512)
	if e != nil {
		return nil, e
	}
	type cue struct{ sa, ea, sl, sh, el, eh, mn, mx, w int64 }
	cs := []cue{}
	for _, x := range a {
		r, e := m135Row(x, "start_anchor", "end_anchor", "start_min", "start_max", "end_min", "end_max", "min_duration", "max_duration", "weight")
		if e != nil {
			return nil, e
		}
		z := cue{}
		ptr := []*int64{&z.sa, &z.ea, &z.sl, &z.sh, &z.el, &z.eh, &z.mn, &z.mx, &z.w}
		for i, k := range []string{"start_anchor", "end_anchor", "start_min", "start_max", "end_min", "end_max", "min_duration", "max_duration", "weight"} {
			min, max := int64(0), int64(512)
			if i >= 6 {
				min = 1
			}
			if i == 8 {
				max = 1000000
			}
			*ptr[i], e = m135N(r[k], min, max)
			if e != nil {
				return nil, e
			}
		}
		if z.sl > z.sh || z.el > z.eh || z.mn > z.mx || z.sa >= z.ea {
			return nil, al.Reject(al.Invalid)
		}
		cs = append(cs, z)
	}
	const inf int64 = 1 << 60
	type state struct {
		i    int
		prev int64
	}
	type result struct{ cost, s, f int64 }
	memo := map[state]result{}
	work := 0
	var solve func(int, int64) (result, error)
	solve = func(i int, prev int64) (result, error) {
		if c.Err() != nil {
			return result{}, al.Reject(al.Canceled)
		}
		if i == len(cs) {
			return result{}, nil
		}
		k := state{i, prev}
		if z, ok := memo[k]; ok {
			return z, nil
		}
		z := cs[i]
		best := result{cost: inf}
		for s := m135Max(prev, z.sl); s <= z.sh; s++ {
			for f := m135Max(z.el, s+z.mn); f <= m135Min(z.eh, s+z.mx); f++ {
				work++
				if work > 2000000 {
					return result{}, al.Reject(al.Limit)
				}
				q, e := solve(i+1, f+gap)
				if e != nil {
					return result{}, e
				}
				if q.cost == inf {
					continue
				}
				v := z.w*(m135Abs(s-z.sa)+m135Abs(f-z.ea)) + q.cost
				if v < best.cost {
					best = result{v, s, f}
				}
			}
		}
		memo[k] = best
		return best, nil
	}
	best, e := solve(0, 0)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	if best.cost == inf {
		return map[string]any{"found": false, "cost": nil, "cues": rows}, nil
	}
	prev := int64(0)
	for i := range cs {
		q := memo[state{i, prev}]
		rows = append(rows, map[string]any{"start": q.s, "end": q.f})
		prev = q.f + gap
	}
	return map[string]any{"found": true, "cost": best.cost, "cues": rows}, nil
}
func m135Packet(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := m135A(in["packets"], 1, 512)
	if e != nil {
		return nil, e
	}
	type packet struct {
		dts, pts, duration int64
		deps               []int64
	}
	ps := []packet{}
	reg, bad := []any{}, []any{}
	for i, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := m135Row(x, "dts", "pts", "duration", "deps")
		if e != nil {
			return nil, e
		}
		var p packet
		p.dts, e = m135N(r["dts"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		p.pts, e = m135N(r["pts"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		p.duration, e = m135N(r["duration"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		p.deps, e = m135Ints(r["deps"], 0, 16, 0, int64(len(a)-1))
		if e != nil {
			return nil, e
		}
		seen := map[int64]bool{}
		for _, j := range p.deps {
			if seen[j] {
				return nil, al.Reject(al.Invalid)
			}
			seen[j] = true
			if j >= int64(i) {
				bad = append(bad, map[string]any{"packet": int64(i), "dependency": j})
			}
		}
		if i > 0 && p.dts < ps[i-1].dts {
			reg = append(reg, int64(i))
		}
		ps = append(ps, p)
	}
	order := make([]int, len(ps))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if ps[a].pts != ps[b].pts {
			return ps[a].pts < ps[b].pts
		}
		return a < b
	})
	gaps, overlap := []any{}, []any{}
	end := ps[order[0]].pts
	for _, i := range order {
		p := ps[i]
		if p.pts > end {
			gaps = append(gaps, map[string]any{"start": end, "end": p.pts})
		} else if p.pts < end {
			overlap = append(overlap, map[string]any{"packet": int64(i), "start": p.pts, "end": m135Min(end, p.pts+p.duration)})
		}
		end = m135Max(end, p.pts+p.duration)
	}
	known := make([]bool, len(ps))
	pos, pending, peak, after := 0, 0, 0, 0
	for i := range ps {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		known[i] = true
		pending++
		if pending > peak {
			peak = pending
		}
		for pos < len(order) && known[order[pos]] {
			pos++
			pending--
		}
		if pending > after {
			after = pending
		}
	}
	o := []any{}
	for _, i := range order {
		o = append(o, int64(i))
	}
	return map[string]any{"presentation_order": o, "dts_regressions": reg, "nonprior_dependencies": bad, "presentation_gaps": gaps, "presentation_overlap_fragments": overlap, "peak_pending_before_emit": int64(peak), "peak_pending_after_emit": int64(after)}, nil
}
func m135Seek(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 4); e != nil {
		return nil, e
	}
	n, e := m135N(in["frame_count"], 1, 16)
	if e != nil {
		return nil, e
	}
	k, e := m135Ints(in["keyframes"], 1, int(n), 0, n-1)
	if e != nil {
		return nil, e
	}
	if k[0] != 0 {
		return nil, al.Reject(al.Invalid)
	}
	for i, x := range k {
		if i > 0 && x <= k[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	r, e := m135Ints(in["requests"], 1, 12, 0, n-1)
	if e != nil {
		return nil, e
	}
	cap, e := m135N(in["cache_capacity"], 1, 8)
	if e != nil {
		return nil, e
	}
	type state struct{ i, mask int }
	type result struct{ cost, start, next int }
	const inf = 1 << 30
	memo := map[state]result{}
	work := 0
	count := func(mask int) int64 {
		n := int64(0)
		for mask != 0 {
			mask &= mask - 1
			n++
		}
		return n
	}
	var solve func(int, int) (result, error)
	solve = func(i, mask int) (result, error) {
		if c.Err() != nil {
			return result{}, al.Reject(al.Canceled)
		}
		if i == len(r) {
			return result{}, nil
		}
		st := state{i, mask}
		if v, ok := memo[st]; ok {
			return v, nil
		}
		if len(memo) >= 8192 {
			return result{}, al.Reject(al.Limit)
		}
		target := int(r[i])
		bit := 1 << uint(target)
		key := 0
		for _, x := range k {
			if int(x) <= target {
				key = int(x)
			}
		}
		starts := []int{}
		if mask&bit != 0 {
			starts = append(starts, -1)
		}
		starts = append(starts, key)
		for j := key; j < target; j++ {
			if mask&(1<<uint(j)) != 0 {
				starts = append(starts, j+1)
			}
		}
		sort.Ints(starts)
		best := result{cost: inf}
		for _, s := range starts {
			avail := mask
			cost := 0
			if s >= 0 {
				cost = target - s + 1
				for j := s; j <= target; j++ {
					avail |= 1 << uint(j)
				}
			}
			subs := []int{}
			for sub := avail; sub > 0; sub = (sub - 1) & avail {
				work++
				if work > 200000 {
					return result{}, al.Reject(al.Limit)
				}
				if sub&bit != 0 && count(sub) <= cap {
					subs = append(subs, sub)
				}
			}
			sort.Ints(subs)
			for _, next := range subs {
				v, e := solve(i+1, next)
				if e != nil {
					return result{}, e
				}
				if cost+v.cost < best.cost {
					best = result{cost + v.cost, s, next}
				}
			}
		}
		if len(memo) >= 8192 {
			return result{}, al.Reject(al.Limit)
		}
		memo[st] = best
		return best, nil
	}
	best, e := solve(0, 0)
	if e != nil {
		return nil, e
	}
	out := []any{}
	mask := 0
	for i, x := range r {
		v := memo[state{i, mask}]
		ids := []any{}
		for j := int64(0); j < n; j++ {
			if v.next&(1<<uint(j)) != 0 {
				ids = append(ids, j)
			}
		}
		var start any
		if v.start >= 0 {
			start = int64(v.start)
		}
		out = append(out, map[string]any{"request": x, "decode_start": start, "decode_through": x, "cache": ids})
		mask = v.next
	}
	return map[string]any{"decoded_frames": int64(best.cost), "steps": out}, nil
}
func m135Cadence(c context.Context, in al.Inputs) (any, error) {
	if e := m135Start(c, in, 5); e != nil {
		return nil, e
	}
	b, e := m135Ints(in["boundaries"], 2, 1025, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	for i, x := range b {
		if i > 0 && x <= b[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	o, e := m135N(in["origin"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	n, e := m135N(in["step_numerator"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	d, e := m135N(in["step_denominator"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	ct, e := m135N(in["count"], 1, 1024)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	use := make([]int64, len(b)-1)
	missing, reuse := int64(0), int64(0)
	for i := int64(0); i < ct; i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t := m135Add(m135R(o), m135Q(i*n, d))
		k := sort.Search(len(b), func(i int) bool { return m135R(b[i]).Cmp(t) > 0 }) - 1
		var frame any
		if k < 0 || k >= len(use) {
			missing++
		} else {
			frame = int64(k)
			if use[k] > 0 {
				reuse++
			}
			use[k]++
		}
		rows = append(rows, map[string]any{"target": i, "time": t.RatString(), "source_frame": frame})
	}
	drop := int64(0)
	for _, v := range use {
		if v == 0 {
			drop++
		}
	}
	return map[string]any{"samples": rows, "source_use_counts": m135Wire(use), "reused_samples": reuse, "unused_source_frames": drop, "out_of_range": missing}, nil
}
