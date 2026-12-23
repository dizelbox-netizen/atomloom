package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"
)

const wave3Limit = 4096
const wave3Wire = 1 << 20

func registerDataTemporalWave3(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.audit_ordered_manifest", Version: "1.0.0", Inputs: al.Ports{"expected": al.Array, "observed": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: auditOrderedManifest},
		{Descriptor: al.Spec{Name: "records.audit_causal_links_int", Version: "1.0.0", Inputs: al.Ports{"events": al.Records, "links": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditCausalLinks},
		{Descriptor: al.Spec{Name: "time.quorum_availability_int", Version: "1.0.0", Inputs: al.Ports{"period": al.Object, "intervals": al.Records, "quorum": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: quorumAvailability},
		{Descriptor: al.Spec{Name: "records.audit_fifo_queue", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "events": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: auditFIFOQueue},
		{Descriptor: al.Spec{Name: "records.plan_capacity_batches_int", Version: "1.0.0", Inputs: al.Ports{"costs": al.Array, "max_count": al.Int, "capacity": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: planCapacityBatches},
		{Descriptor: al.Spec{Name: "records.audit_cumulative_budget_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Int, "minimum": al.Int, "maximum": al.Int, "movements": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: auditCumulativeBudget},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave3Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave3Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(b) > wave3Wire {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func auditOrderedManifest(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, aok := in["expected"].([]any)
	b, bok := in["observed"].([]any)
	if len(in) != 2 || !aok || !bok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > wave3Limit || len(b) > wave3Limit {
		return nil, al.Reject(al.Limit)
	}
	expected := map[string]int{}
	names := make([]string, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, e := wave3Text(v)
		if e != nil {
			return nil, e
		}
		if _, dup := expected[s]; dup {
			return nil, al.Reject(al.Conflict)
		}
		names[i] = s
		expected[s] = i
	}
	seen := map[string]bool{}
	var unexpected, repeated, matched, inversions int64
	var order []int
	issues := make([]any, 0)
	for i, v := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, e := wave3Text(v)
		if e != nil {
			return nil, e
		}
		j, known := expected[s]
		if !known {
			unexpected++
		}
		if seen[s] {
			repeated++
		}
		if known && !seen[s] {
			matched++
			for _, prior := range order {
				if prior > j {
					inversions++
				}
			}
			order = append(order, j)
		}
		if !known || seen[s] {
			issues = append(issues, al.Inputs{"ordinal": int64(i), "unexpected": !known, "repeated": seen[s]})
		}
		seen[s] = true
	}
	missing := make([]any, 0)
	for _, s := range names {
		if !seen[s] {
			missing = append(missing, s)
		}
	}
	return wave3Finish(ctx, al.Inputs{"matched_unique": matched, "unexpected_observations": unexpected, "repeated_observations": repeated, "inversions": inversions, "missing": missing, "issues": issues})
}
func auditCausalLinks(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	events, eok := in["events"].([]any)
	links, lok := in["links"].([]any)
	if len(in) != 2 || !eok || !lok {
		return nil, al.Reject(al.Invalid)
	}
	if len(events) > wave3Limit || len(links) > wave3Limit {
		return nil, al.Reject(al.Limit)
	}
	times := map[string]int64{}
	for _, raw := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave3Text(row["id"])
		if e != nil {
			return nil, e
		}
		at, ok := row["at"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, dup := times[id]; dup {
			return nil, al.Reject(al.Conflict)
		}
		times[id] = at
	}
	type edge struct{ from, to string }
	seen := map[edge]bool{}
	out := make([]any, 0, len(links))
	for i, raw := range links {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		from, e := wave3Text(row["from"])
		if e != nil {
			return nil, e
		}
		to, e := wave3Text(row["to"])
		if e != nil {
			return nil, e
		}
		lo, ok := row["min"].(int64)
		hi, hok := row["max"].(int64)
		if !ok || !hok || lo < 0 || hi < lo || from == to {
			return nil, al.Reject(al.Invalid)
		}
		id := edge{from, to}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		a, aok := times[from]
		b, bok := times[to]
		var delta any
		state := "within"
		switch {
		case !aok && !bok:
			state = "both_missing"
		case !aok:
			state = "from_missing"
		case !bok:
			state = "to_missing"
		default:
			d := new(big.Int).Sub(big.NewInt(b), big.NewInt(a))
			delta = d.String()
			if d.Cmp(big.NewInt(lo)) < 0 {
				state = "below"
			} else if d.Cmp(big.NewInt(hi)) > 0 {
				state = "above"
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "state": state, "delay": delta})
	}
	return wave3Finish(ctx, out)
}
func quorumAvailability(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, pok := in["period"].(al.Inputs)
	rows, ok := in["intervals"].([]any)
	q, qok := in["quorum"].(int64)
	if len(in) != 3 || !pok || !ok || !qok || len(p) != 2 || q < 1 || q > 16 {
		return nil, al.Reject(al.Invalid)
	}
	low, lok := p["start"].(int64)
	high, hok := p["end"].(int64)
	if !lok || !hok || low >= high {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave3Limit {
		return nil, al.Reject(al.Limit)
	}
	type change struct {
		source string
		delta  int
	}
	changes := map[int64][]change{low: {}, high: {}}
	labels := map[string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := wave3Text(row["source"])
		if e != nil {
			return nil, e
		}
		labels[s] = true
		if len(labels) > 16 {
			return nil, al.Reject(al.Limit)
		}
		a, aok := row["start"].(int64)
		b, bok := row["end"].(int64)
		if !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		a = max(a, low)
		b = min(b, high)
		if a < b {
			changes[a] = append(changes[a], change{s, 1})
			changes[b] = append(changes[b], change{s, -1})
		}
	}
	points := make([]int64, 0, len(changes))
	for x := range changes {
		points = append(points, x)
	}
	slices.Sort(points)
	counts := map[string]int{}
	out := make([]any, 0)
	active := 0
	for i := 0; i < len(points)-1; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, c := range changes[points[i]] {
			old := counts[c.source]
			n := old + c.delta
			counts[c.source] = n
			if old == 0 && n > 0 {
				active++
			} else if old > 0 && n == 0 {
				active--
			}
		}
		a, b := points[i], points[i+1]
		if int64(active) >= q {
			if len(out) > 0 {
				last := out[len(out)-1].(al.Inputs)
				if last["end"] == a {
					last["end"] = b
					continue
				}
			}
			out = append(out, al.Inputs{"start": a, "end": b})
		}
	}
	return wave3Finish(ctx, out)
}
func auditFIFOQueue(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	initial, iok := in["initial"].([]any)
	events, eok := in["events"].([]any)
	if len(in) != 2 || !iok || !eok {
		return nil, al.Reject(al.Invalid)
	}
	if len(initial) > wave3Limit || len(events) > wave3Limit {
		return nil, al.Reject(al.Limit)
	}
	queue := make([]string, 0, len(initial)+len(events))
	active := map[string]bool{}
	for _, v := range initial {
		s, e := wave3Text(v)
		if e != nil {
			return nil, e
		}
		if active[s] {
			return nil, al.Reject(al.Conflict)
		}
		active[s] = true
		queue = append(queue, s)
	}
	head := 0
	out := make([]any, 0, len(events))
	for i, raw := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave3Text(row["id"])
		if e != nil {
			return nil, e
		}
		op, ok := row["op"].(string)
		if !ok || (op != "enqueue" && op != "dequeue") {
			return nil, al.Reject(al.Invalid)
		}
		var expected any
		if head < len(queue) {
			expected = queue[head]
		}
		state := "accepted"
		if op == "enqueue" {
			if active[id] {
				state = "duplicate_enqueue"
			} else {
				active[id] = true
				queue = append(queue, id)
			}
		} else {
			if !active[id] {
				state = "unknown_dequeue"
			} else if head == len(queue) || queue[head] != id {
				state = "out_of_order"
			} else {
				delete(active, id)
				head++
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "state": state, "head_before": expected, "pending_count": int64(len(queue) - head)})
	}
	pending := make([]any, 0, len(queue)-head)
	for _, v := range queue[head:] {
		pending = append(pending, v)
	}
	return wave3Finish(ctx, al.Inputs{"events": out, "pending": pending})
}
func planCapacityBatches(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["costs"].([]any)
	cap, cok := in["capacity"].(int64)
	maxCount, mok := in["max_count"].(int64)
	if len(in) != 3 || !ok || !cok || !mok || cap < 1 || maxCount < 1 || maxCount > wave3Limit {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > wave3Limit {
		return nil, al.Reject(al.Limit)
	}
	costs := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || n < 0 || n > cap {
			return nil, al.Reject(al.Invalid)
		}
		costs[i] = n
	}
	out := make([]any, 0)
	for i := 0; i < len(costs); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i
		var total int64
		for j < len(costs) && int64(j-i) < maxCount && costs[j] <= cap-total {
			total += costs[j]
			j++
		}
		out = append(out, al.Inputs{"first": int64(i), "end": int64(j), "count": int64(j - i), "total": total})
		i = j
	}
	return wave3Finish(ctx, out)
}
func auditCumulativeBudget(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	initial, iok := in["initial"].(int64)
	lo, lok := in["minimum"].(int64)
	hi, hok := in["maximum"].(int64)
	raw, ok := in["movements"].([]any)
	if len(in) != 4 || !iok || !lok || !hok || !ok || lo > hi {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > wave3Limit {
		return nil, al.Reject(al.Limit)
	}
	balance, minimum, maximum := big.NewInt(initial), big.NewInt(lo), big.NewInt(hi)
	classify := func() string {
		if balance.Cmp(minimum) < 0 {
			return "below"
		}
		if balance.Cmp(maximum) > 0 {
			return "above"
		}
		return "within"
	}
	initialState := classify()
	out := make([]any, 0, len(raw))
	var violations int64
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		balance.Add(balance, big.NewInt(n))
		state := classify()
		if state != "within" {
			violations++
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "balance": balance.String(), "state": state})
	}
	return wave3Finish(ctx, al.Inputs{"initial_state": initialState, "rows": out, "final_balance": balance.String(), "violations": violations})
}
