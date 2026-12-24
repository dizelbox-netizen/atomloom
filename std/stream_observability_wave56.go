package std

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"unicode/utf8"
)

func registerStreamObservabilityWave56(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"records.replay_event_time_tumbling_windows_int", al.Ports{"events": al.Records, "origin": al.Int, "width": al.Int, "allowed_lateness": al.Int}, al.Object, w56Windows},
		{"records.replay_event_time_session_merges_int", al.Ports{"events": al.Records, "gap": al.Int, "allowed_lateness": al.Int}, al.Object, w56Sessions},
		{"metrics.rolling_slo_burn_exact_int", al.Ports{"rows": al.Records, "evaluations": al.Array, "width": al.Int, "allowed_num": al.Int, "allowed_den": al.Int}, al.Records, w56Burn},
		{"metrics.audit_multiwindow_slo_burn_int", al.Ports{"rows": al.Records, "evaluations": al.Array, "rules": al.Records, "allowed_num": al.Int, "allowed_den": al.Int}, al.Records, w56MultiBurn},
		{"metrics.rolling_weighted_top_categories_int", al.Ports{"rows": al.Records, "evaluations": al.Array, "width": al.Int, "k": al.Int}, al.Records, w56Top},
		{"metrics.build_count_min_sketch_int", al.Ports{"rows": al.Records, "width": al.Int, "depth": al.Int, "seed": al.String}, al.Object, w56CMBuild},
		{"metrics.merge_count_min_sketches_int", al.Ports{"left": al.Object, "right": al.Object}, al.Object, w56CMMerge},
		{"metrics.query_count_min_sketch_int", al.Ports{"sketch": al.Object, "keys": al.Array}, al.Records, w56CMQuery},
		{"metrics.summarize_weighted_misra_gries_int", al.Ports{"rows": al.Records, "capacity": al.Int}, al.Object, w56MGBuild},
		{"metrics.merge_weighted_misra_gries_int", al.Ports{"left": al.Object, "right": al.Object}, al.Object, w56MGMerge},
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
func w56N(v int64) *big.Int { return big.NewInt(v) }
func w56Text(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s)
}
func w56Rows(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w56Ratio(n, d *big.Int) al.Inputs {
	r := new(big.Rat).SetFrac(n, d)
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func w56RatValue(r *big.Rat) al.Inputs {
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func w56Nat(v any) (*big.Int, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > 1 && s[0] == '0' {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return nil, al.Reject(al.Invalid)
		}
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}
func w56CapInt(v *big.Int) error {
	if len(v.String()) > 128 {
		return al.Reject(al.Limit)
	}
	return nil
}

type w56Event struct {
	watermark bool
	key       string
	at, value int64
}

func w56Events(ctx context.Context, v any) ([]w56Event, error) {
	rows, e := w56Rows(v, 1024)
	if e != nil {
		return nil, e
	}
	out := []w56Event{}
	var watermark int64
	seen := false
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		kind, a := r["kind"].(string)
		tick, b := r["at"].(int64)
		if !a || !b {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "watermark":
			if len(r) != 2 || seen && tick < watermark {
				return nil, al.Reject(al.Invalid)
			}
			seen = true
			watermark = tick
			out = append(out, w56Event{watermark: true, at: tick})
		case "event":
			key, a := w56Text(r["key"])
			value, b := r["value"].(int64)
			if len(r) != 4 || !a || !b {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, w56Event{key: key, at: tick, value: value})
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return out, nil
}

type w56Window struct {
	key               string
	start, end, close *big.Int
	count             int64
	sum               big.Int
}

func (w *w56Window) output() al.Inputs {
	return al.Inputs{"key": w.key, "start": w.start.String(), "end": w.end.String(), "close_at": w.close.String(), "count": w.count, "sum": w.sum.String()}
}
func w56Windows(ctx context.Context, in al.Inputs) (any, error) {
	ev, e := w56Events(ctx, in["events"])
	if e != nil {
		return nil, e
	}
	origin, a := in["origin"].(int64)
	width, b := in["width"].(int64)
	late, c := in["allowed_lateness"].(int64)
	if !a || !b || !c || width <= 0 || late < 0 {
		return nil, al.Reject(al.Invalid)
	}
	type key struct{ k, start string }
	active := map[key]*w56Window{}
	obs, closed := []any{}, []any{}
	var water *big.Int
	sorted := func() []*w56Window {
		s := []*w56Window{}
		for _, w := range active {
			s = append(s, w)
		}
		sort.Slice(s, func(i, j int) bool {
			if s[i].key != s[j].key {
				return s[i].key < s[j].key
			}
			return s[i].start.Cmp(s[j].start) < 0
		})
		return s
	}
	for i, row := range ev {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if row.watermark {
			water = w56N(row.at)
			for _, w := range sorted() {
				if w.close.Cmp(water) <= 0 {
					v := w.output()
					v["watermark_ordinal"] = int64(i)
					v["watermark"] = row.at
					closed = append(closed, v)
					delete(active, key{w.key, w.start.String()})
				}
			}
			continue
		}
		q := new(big.Int).Div(new(big.Int).Sub(w56N(row.at), w56N(origin)), w56N(width))
		start := new(big.Int).Add(w56N(origin), new(big.Int).Mul(q, w56N(width)))
		end := new(big.Int).Add(start, w56N(width))
		close := new(big.Int).Add(end, w56N(late))
		state := "on_time"
		if water != nil && water.Cmp(close) >= 0 {
			state = "too_late"
		} else {
			if water != nil && water.Cmp(end) >= 0 {
				state = "late_accepted"
			}
			k := key{row.key, start.String()}
			w := active[k]
			if w == nil {
				w = &w56Window{key: row.key, start: start, end: end, close: close}
				active[k] = w
			}
			w.count++
			w.sum.Add(&w.sum, w56N(row.value))
		}
		obs = append(obs, al.Inputs{"ordinal": int64(i), "key": row.key, "start": start.String(), "end": end.String(), "state": state})
	}
	open := []any{}
	for _, w := range sorted() {
		open = append(open, w.output())
	}
	var watermark any
	if water != nil {
		watermark = water.Int64()
	}
	return al.Inputs{"observations": obs, "finalized": closed, "open": open, "last_watermark": watermark}, nil
}

type w56Session struct {
	key                    string
	first, last, count, id int64
	sum                    big.Int
}

func w56Close(last, gap, late int64) *big.Int {
	return new(big.Int).Add(new(big.Int).Add(w56N(last), w56N(gap)), w56N(late))
}
func (s *w56Session) output(gap, late int64) al.Inputs {
	return al.Inputs{"key": s.key, "session_id": s.id, "first": s.first, "last": s.last, "close_at": w56Close(s.last, gap, late).String(), "count": s.count, "sum": s.sum.String()}
}
func w56Within(at, first, last, gap int64) bool {
	if at < first {
		return new(big.Int).Sub(w56N(first), w56N(at)).Cmp(w56N(gap)) <= 0
	}
	if at > last {
		return new(big.Int).Sub(w56N(at), w56N(last)).Cmp(w56N(gap)) <= 0
	}
	return true
}
func w56Sessions(ctx context.Context, in al.Inputs) (any, error) {
	ev, e := w56Events(ctx, in["events"])
	if e != nil {
		return nil, e
	}
	gap, a := in["gap"].(int64)
	late, b := in["allowed_lateness"].(int64)
	if !a || !b || gap < 0 || late < 0 {
		return nil, al.Reject(al.Invalid)
	}
	active := []*w56Session{}
	obs, closed := []any{}, []any{}
	var water *big.Int
	sorted := func() {
		sort.Slice(active, func(i, j int) bool {
			if active[i].key != active[j].key {
				return active[i].key < active[j].key
			}
			return active[i].first < active[j].first
		})
	}
	for i, row := range ev {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if row.watermark {
			water = w56N(row.at)
			sorted()
			keep := []*w56Session{}
			for _, s := range active {
				if w56Close(s.last, gap, late).Cmp(water) <= 0 {
					v := s.output(gap, late)
					v["watermark_ordinal"] = int64(i)
					v["watermark"] = row.at
					closed = append(closed, v)
				} else {
					keep = append(keep, s)
				}
			}
			active = keep
			continue
		}
		candidate := &w56Session{key: row.key, first: row.at, last: row.at, count: 1, id: int64(i)}
		candidate.sum.SetInt64(row.value)
		keep := []*w56Session{}
		merged := []int64{}
		// Active sessions for each key are maximal gap-connected disjoint
		// clusters. Any new bridge must touch each merged cluster directly.
		for _, s := range active {
			if s.key == row.key && w56Within(row.at, s.first, s.last, gap) {
				candidate.first = min(candidate.first, s.first)
				candidate.last = max(candidate.last, s.last)
				candidate.count += s.count
				candidate.sum.Add(&candidate.sum, &s.sum)
				candidate.id = min(candidate.id, s.id)
				merged = append(merged, s.id)
			} else {
				keep = append(keep, s)
			}
		}
		state := "on_time"
		var id any
		if water != nil && w56Close(candidate.last, gap, late).Cmp(water) <= 0 {
			state = "too_late"
			merged = []int64{}
		} else {
			if water != nil && w56N(row.at).Cmp(water) < 0 {
				state = "late_accepted"
			}
			active = append(keep, candidate)
			id = candidate.id
		}
		sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
		ids := []any{}
		for _, m := range merged {
			ids = append(ids, m)
		}
		obs = append(obs, al.Inputs{"ordinal": int64(i), "key": row.key, "first": candidate.first, "last": candidate.last, "state": state, "session_id": id, "merged_session_ids": ids})
	}
	sorted()
	open := []any{}
	for _, s := range active {
		open = append(open, s.output(gap, late))
	}
	var watermark any
	if water != nil {
		watermark = water.Int64()
	}
	return al.Inputs{"observations": obs, "finalized": closed, "open": open, "last_watermark": watermark}, nil
}

type w56SloRow struct{ at, total, failed int64 }

func w56SloRows(ctx context.Context, v any) ([]w56SloRow, error) {
	rows, e := w56Rows(v, 2048)
	if e != nil {
		return nil, e
	}
	out := []w56SloRow{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		at, a := r["at"].(int64)
		total, b := r["total"].(int64)
		failed, c := r["failed"].(int64)
		if !a || !b || !c || total < 0 || failed < 0 || failed > total {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, w56SloRow{at, total, failed})
	}
	return out, nil
}
func w56Evals(v any) ([]int64, error) {
	a, e := w56Rows(v, 128)
	if e != nil {
		return nil, e
	}
	out := []int64{}
	for _, x := range a {
		v, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, v)
	}
	return out, nil
}
func w56Allowed(in al.Inputs) (int64, int64, error) {
	n, a := in["allowed_num"].(int64)
	d, b := in["allowed_den"].(int64)
	if !a || !b || n <= 0 || d <= 0 || n > d {
		return 0, 0, al.Reject(al.Invalid)
	}
	return n, d, nil
}
func w56InWindow(at, eval int64, start *big.Int) bool { return at <= eval && w56N(at).Cmp(start) > 0 }

type w56Slo struct {
	total, failed big.Int
	burn          *big.Rat
	remaining     *big.Rat
	start         *big.Int
}

func w56SloCalc(ctx context.Context, rows []w56SloRow, eval, width, num, den int64) (w56Slo, error) {
	s := w56Slo{start: new(big.Int).Sub(w56N(eval), w56N(width))}
	for i, r := range rows {
		if i%128 == 0 && ctx.Err() != nil {
			return s, al.Reject(al.Canceled)
		}
		if w56InWindow(r.at, eval, s.start) {
			s.total.Add(&s.total, w56N(r.total))
			s.failed.Add(&s.failed, w56N(r.failed))
		}
	}
	if s.total.Sign() > 0 {
		s.burn = new(big.Rat).SetFrac(new(big.Int).Mul(&s.failed, w56N(den)), new(big.Int).Mul(&s.total, w56N(num)))
	}
	s.remaining = new(big.Rat).Sub(new(big.Rat).SetFrac(new(big.Int).Mul(&s.total, w56N(num)), w56N(den)), new(big.Rat).SetInt(&s.failed))
	return s, nil
}
func (s w56Slo) output() al.Inputs {
	var ratio, burn any
	if s.burn != nil {
		ratio = w56Ratio(&s.failed, &s.total)
		burn = w56RatValue(s.burn)
	}
	return al.Inputs{"start_exclusive": s.start.String(), "total": s.total.String(), "failed": s.failed.String(), "failure_ratio": ratio, "burn_ratio": burn, "remaining_failure_budget": w56RatValue(s.remaining)}
}
func w56Burn(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w56SloRows(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	eval, e := w56Evals(in["evaluations"])
	if e != nil {
		return nil, e
	}
	n, d, e := w56Allowed(in)
	if e != nil {
		return nil, e
	}
	width, ok := in["width"].(int64)
	if !ok || width <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	for i, at := range eval {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, e := w56SloCalc(ctx, rows, at, width, n, d)
		if e != nil {
			return nil, e
		}
		v := s.output()
		v["ordinal"] = int64(i)
		v["evaluation"] = at
		out = append(out, v)
	}
	return out, nil
}
func w56MultiBurn(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w56SloRows(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	eval, e := w56Evals(in["evaluations"])
	if e != nil {
		return nil, e
	}
	n, d, e := w56Allowed(in)
	if e != nil {
		return nil, e
	}
	raw, e := w56Rows(in["rules"], 8)
	if e != nil {
		return nil, e
	}
	type rule struct {
		id               string
		short, long, min int64
		threshold        *big.Rat
	}
	rules := []rule{}
	seen := map[string]bool{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		id, a := w56Text(r["id"])
		short, b := r["short_width"].(int64)
		long, c := r["long_width"].(int64)
		num, f := r["threshold_num"].(int64)
		den, g := r["threshold_den"].(int64)
		minimum, h := r["minimum_total"].(int64)
		if !a || !b || !c || !f || !g || !h || short <= 0 || long < short || num <= 0 || den <= 0 || minimum <= 0 || seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		rules = append(rules, rule{id, short, long, minimum, new(big.Rat).SetFrac64(num, den)})
	}
	out := []any{}
	for i, at := range eval {
		for _, r := range rules {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s, e := w56SloCalc(ctx, rows, at, r.short, n, d)
			if e != nil {
				return nil, e
			}
			l, e := w56SloCalc(ctx, rows, at, r.long, n, d)
			if e != nil {
				return nil, e
			}
			var active any
			state := "insufficient"
			if s.total.Cmp(w56N(r.min)) >= 0 && l.total.Cmp(w56N(r.min)) >= 0 {
				yes := s.burn.Cmp(r.threshold) >= 0 && l.burn.Cmp(r.threshold) >= 0
				active = yes
				if yes {
					state = "active"
				} else {
					state = "inactive"
				}
			}
			out = append(out, al.Inputs{"ordinal": int64(i), "evaluation": at, "rule": r.id, "state": state, "active": active, "short": s.output(), "long": l.output()})
		}
	}
	return out, nil
}

type w56Frequency struct {
	key   string
	count *big.Int
}

func w56Frequencies(ctx context.Context, v any) ([]w56Frequency, error) {
	rows, e := w56Rows(v, 2048)
	if e != nil {
		return nil, e
	}
	out := []w56Frequency{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		key, a := w56Text(r["key"])
		count, b := r["count"].(int64)
		if !a || !b || count <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, w56Frequency{key, w56N(count)})
	}
	return out, nil
}
func w56Top(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w56Rows(in["rows"], 2048)
	if e != nil {
		return nil, e
	}
	eval, e := w56Evals(in["evaluations"])
	if e != nil {
		return nil, e
	}
	width, a := in["width"].(int64)
	k, b := in["k"].(int64)
	if !a || !b || width <= 0 || k < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if k > 32 {
		return nil, al.Reject(al.Limit)
	}
	type row struct {
		at    int64
		key   string
		count int64
	}
	rs := []row{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		at, a := r["at"].(int64)
		key, b := w56Text(r["key"])
		count, c := r["count"].(int64)
		if !a || !b || !c || count <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		rs = append(rs, row{at, key, count})
	}
	out := []any{}
	for i, at := range eval {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		start := new(big.Int).Sub(w56N(at), w56N(width))
		m := map[string]*big.Int{}
		total := new(big.Int)
		for j, r := range rs {
			if j%128 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if w56InWindow(r.at, at, start) {
				if m[r.key] == nil {
					m[r.key] = new(big.Int)
				}
				m[r.key].Add(m[r.key], w56N(r.count))
				total.Add(total, w56N(r.count))
			}
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			c := m[keys[i]].Cmp(m[keys[j]])
			if c != 0 {
				return c > 0
			}
			return keys[i] < keys[j]
		})
		top := []any{}
		for _, key := range keys[:min(len(keys), int(k))] {
			top = append(top, al.Inputs{"key": key, "count": m[key].String()})
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "evaluation": at, "start_exclusive": start.String(), "distinct": int64(len(keys)), "total": total.String(), "top": top})
	}
	return out, nil
}

// Count-Min uses explicit SHA-256 domain and length framing, no secret seed
// and no unverified probability or cryptographic identity claim.
type w56CM struct {
	width, depth int
	seed         string
	total        big.Int
	counters     [][]big.Int
}

func w56CMNew(width, depth int, seed string) *w56CM {
	s := &w56CM{width: width, depth: depth, seed: seed, counters: make([][]big.Int, depth)}
	for i := range s.counters {
		s.counters[i] = make([]big.Int, width)
	}
	return s
}
func w56CMIndex(seed, key string, row, width int) int {
	h := sha256.New()
	h.Write([]byte("atomloom-count-min-v1\x00"))
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(row))
	h.Write(b[:])
	binary.BigEndian.PutUint32(b[:], uint32(len(seed)))
	h.Write(b[:])
	h.Write([]byte(seed))
	binary.BigEndian.PutUint32(b[:], uint32(len(key)))
	h.Write(b[:])
	h.Write([]byte(key))
	sum := h.Sum(nil)
	return int(binary.BigEndian.Uint64(sum[:8]) % uint64(width))
}
func w56Dims(v, w any) (int, int, error) {
	n, a := v.(int64)
	d, b := w.(int64)
	if !a || !b || n < 2 || d < 1 {
		return 0, 0, al.Reject(al.Invalid)
	}
	if n > 256 || d > 8 {
		return 0, 0, al.Reject(al.Limit)
	}
	return int(n), int(d), nil
}
func (s *w56CM) output() (al.Inputs, error) {
	if e := w56CapInt(&s.total); e != nil {
		return nil, e
	}
	rows := []any{}
	for _, r := range s.counters {
		row := []any{}
		for i := range r {
			if e := w56CapInt(&r[i]); e != nil {
				return nil, e
			}
			row = append(row, r[i].String())
		}
		rows = append(rows, row)
	}
	return al.Inputs{"width": int64(s.width), "depth": int64(s.depth), "seed": s.seed, "total": s.total.String(), "counters": rows}, nil
}
func w56CMParse(ctx context.Context, v any) (*w56CM, error) {
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 5 {
		return nil, al.Reject(al.Invalid)
	}
	w, d, e := w56Dims(r["width"], r["depth"])
	if e != nil {
		return nil, e
	}
	seed, ok := w56Text(r["seed"])
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	total, e := w56Nat(r["total"])
	if e != nil {
		return nil, e
	}
	rows, ok := r["counters"].([]any)
	if !ok || len(rows) != d {
		return nil, al.Reject(al.Invalid)
	}
	s := w56CMNew(w, d, seed)
	s.total.Set(total)
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.([]any)
		if !ok || len(row) != w {
			return nil, al.Reject(al.Invalid)
		}
		sum := new(big.Int)
		for j, v := range row {
			n, e := w56Nat(v)
			if e != nil {
				return nil, e
			}
			s.counters[i][j].Set(n)
			sum.Add(sum, n)
		}
		if sum.Cmp(total) != 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func w56CMBuild(ctx context.Context, in al.Inputs) (any, error) {
	w, d, e := w56Dims(in["width"], in["depth"])
	if e != nil {
		return nil, e
	}
	seed, ok := w56Text(in["seed"])
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := w56Frequencies(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	s := w56CMNew(w, d, seed)
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s.total.Add(&s.total, r.count)
		for i := 0; i < d; i++ {
			j := w56CMIndex(seed, r.key, i, w)
			s.counters[i][j].Add(&s.counters[i][j], r.count)
		}
	}
	return s.output()
}
func w56CMMerge(ctx context.Context, in al.Inputs) (any, error) {
	a := []any{in["left"], in["right"]}
	var out *w56CM
	for _, v := range a {
		s, e := w56CMParse(ctx, v)
		if e != nil {
			return nil, e
		}
		if out == nil {
			out = s
			continue
		}
		if s.width != out.width || s.depth != out.depth || s.seed != out.seed {
			return nil, al.Reject(al.Invalid)
		}
		out.total.Add(&out.total, &s.total)
		for i := range out.counters {
			for j := range out.counters[i] {
				out.counters[i][j].Add(&out.counters[i][j], &s.counters[i][j])
			}
		}
	}
	return out.output()
}
func w56CMQuery(ctx context.Context, in al.Inputs) (any, error) {
	s, e := w56CMParse(ctx, in["sketch"])
	if e != nil {
		return nil, e
	}
	keys, e := w56Rows(in["keys"], 1024)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, v := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, ok := w56Text(v)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		var best *big.Int
		for row := 0; row < s.depth; row++ {
			n := &s.counters[row][w56CMIndex(s.seed, key, row, s.width)]
			if best == nil || n.Cmp(best) < 0 {
				best = n
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "key": key, "estimate": best.String()})
	}
	return out, nil
}

type w56MG struct {
	capacity    int
	total, debt big.Int
	counts      map[string]*big.Int
}

func w56MGNew(k int) *w56MG { return &w56MG{capacity: k, counts: map[string]*big.Int{}} }
func w56Capacity(v any) (int, error) {
	k, ok := v.(int64)
	if !ok || k < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if k > 128 {
		return 0, al.Reject(al.Limit)
	}
	return int(k), nil
}
func (s *w56MG) add(ctx context.Context, key string, raw *big.Int) error {
	remaining := new(big.Int).Set(raw)
	for remaining.Sign() > 0 {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if c := s.counts[key]; c != nil {
			c.Add(c, remaining)
			return nil
		}
		if len(s.counts) < s.capacity {
			s.counts[key] = new(big.Int).Set(remaining)
			return nil
		}
		delta := new(big.Int).Set(remaining)
		for _, v := range s.counts {
			if v.Cmp(delta) < 0 {
				delta.Set(v)
			}
		}
		for k, v := range s.counts {
			v.Sub(v, delta)
			if v.Sign() == 0 {
				delete(s.counts, k)
			}
		}
		s.debt.Add(&s.debt, delta)
		remaining.Sub(remaining, delta)
	}
	return nil
}
func (s *w56MG) keys() []string {
	ks := []string{}
	for k := range s.counts {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
func (s *w56MG) output() (al.Inputs, error) {
	if e := w56CapInt(&s.total); e != nil {
		return nil, e
	}
	if e := w56CapInt(&s.debt); e != nil {
		return nil, e
	}
	rows := []any{}
	for _, key := range s.keys() {
		v := s.counts[key]
		if e := w56CapInt(v); e != nil {
			return nil, e
		}
		rows = append(rows, al.Inputs{"key": key, "count": v.String()})
	}
	return al.Inputs{"capacity": int64(s.capacity), "total": s.total.String(), "decrements": s.debt.String(), "counters": rows}, nil
}
func w56MGParse(ctx context.Context, v any) (*w56MG, error) {
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	k, e := w56Capacity(r["capacity"])
	if e != nil {
		return nil, e
	}
	total, e := w56Nat(r["total"])
	if e != nil {
		return nil, e
	}
	debt, e := w56Nat(r["decrements"])
	if e != nil {
		return nil, e
	}
	rows, e := w56Rows(r["counters"], k)
	if e != nil {
		return nil, e
	}
	s := w56MGNew(k)
	s.total.Set(total)
	s.debt.Set(debt)
	sum := new(big.Int).Mul(debt, w56N(int64(k+1)))
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		key, ok := w56Text(r["key"])
		if !ok || s.counts[key] != nil {
			return nil, al.Reject(al.Invalid)
		}
		n, e := w56Nat(r["count"])
		if e != nil {
			return nil, e
		}
		if n.Sign() <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		s.counts[key] = n
		sum.Add(sum, n)
	}
	if sum.Cmp(total) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return s, nil
}
func w56MGBuild(ctx context.Context, in al.Inputs) (any, error) {
	k, e := w56Capacity(in["capacity"])
	if e != nil {
		return nil, e
	}
	rows, e := w56Frequencies(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	s := w56MGNew(k)
	for _, r := range rows {
		s.total.Add(&s.total, r.count)
		if e := s.add(ctx, r.key, r.count); e != nil {
			return nil, e
		}
	}
	return s.output()
}
func w56MGMerge(ctx context.Context, in al.Inputs) (any, error) {
	a := []any{in["left"], in["right"]}
	var out *w56MG
	for _, v := range a {
		s, e := w56MGParse(ctx, v)
		if e != nil {
			return nil, e
		}
		if out == nil {
			out = w56MGNew(s.capacity)
		}
		if s.capacity != out.capacity {
			return nil, al.Reject(al.Invalid)
		}
		out.total.Add(&out.total, &s.total)
		out.debt.Add(&out.debt, &s.debt)
		for _, key := range s.keys() {
			if e := out.add(ctx, key, s.counts[key]); e != nil {
				return nil, e
			}
		}
	}
	return out.output()
}
