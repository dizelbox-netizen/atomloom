package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

func registerDataTransformWave26(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.materialize_snapshot_presence_int", Version: "1.0.0", Inputs: al.Ports{"keys": al.Array, "snapshots": al.Records, "observed": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializeSnapshotPresence},
		{Descriptor: al.Spec{Name: "records.extract_presence_spell_windows_int", Version: "1.0.0", Inputs: al.Ports{"keys": al.Array, "ticks": al.Array, "rows": al.Records, "end": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: extractPresenceSpellWindows},
		{Descriptor: al.Spec{Name: "records.count_snapshot_presence_transitions_int", Version: "1.0.0", Inputs: al.Ports{"keys": al.Array, "ticks": al.Array, "rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: countSnapshotPresenceTransitions},
		{Descriptor: al.Spec{Name: "records.build_observed_presence_cohorts_int", Version: "1.0.0", Inputs: al.Ports{"keys": al.Array, "ticks": al.Array, "rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildObservedPresenceCohorts},
		{Descriptor: al.Spec{Name: "records.align_ranked_list_positions", Version: "1.0.0", Inputs: al.Ports{"before": al.Array, "after": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: alignRankedListPositions},
		{Descriptor: al.Spec{Name: "records.plan_keyed_rank_reorder", Version: "1.0.0", Inputs: al.Ports{"before": al.Array, "after": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: planKeyedRankReorder},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave26Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave26Names(v any, nonempty bool) ([]string, error) {
	a, ok := v.([]any)
	if !ok || nonempty && len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave12Text(raw)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func materializeSnapshotPresence(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave26Start(ctx, in, 3); e != nil {
		return nil, e
	}
	keys, e := wave26Names(in["keys"], true)
	if e != nil {
		return nil, e
	}
	snaps, e := wave12Rows(in["snapshots"])
	if e != nil {
		return nil, e
	}
	obs, e := wave12Rows(in["observed"])
	if e != nil {
		return nil, e
	}
	if len(snaps) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(keys)*len(snaps) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	kset := map[string]bool{}
	for _, k := range keys {
		kset[k] = true
	}
	ticks := make([]int64, 0, len(snaps))
	complete := map[int64]bool{}
	for _, raw := range snaps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, p := r["at"].(int64)
		c, q := r["complete"].(bool)
		if !p || !q || len(ticks) > 0 && t <= ticks[len(ticks)-1] {
			return nil, al.Reject(al.Invalid)
		}
		ticks = append(ticks, t)
		complete[t] = c
	}
	type cell struct {
		k string
		t int64
	}
	seen := map[cell]bool{}
	for _, raw := range obs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		t, p := r["at"].(int64)
		_, q := complete[t]
		if !p || !q || !kset[k] {
			return nil, al.Reject(al.Invalid)
		}
		key := cell{k, t}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
	}
	out := make([]any, 0, len(keys)*len(ticks))
	for _, t := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, k := range keys {
			status := "unknown"
			if seen[cell{k, t}] {
				status = "present"
			} else if complete[t] {
				status = "absent"
			}
			out = append(out, al.Inputs{"key": k, "at": t, "status": status})
		}
	}
	return wave12Finish(ctx, out)
}
func wave26Matrix(ctx context.Context, in al.Inputs, n int) ([]string, []int64, []string, error) {
	if e := wave26Start(ctx, in, n); e != nil {
		return nil, nil, nil, e
	}
	keys, e := wave26Names(in["keys"], true)
	if e != nil {
		return nil, nil, nil, e
	}
	raw, ok := in["ticks"].([]any)
	if !ok || len(raw) == 0 {
		return nil, nil, nil, al.Reject(al.Invalid)
	}
	if len(raw) > 4096 || len(raw)*len(keys) > 4096 {
		return nil, nil, nil, al.Reject(al.Limit)
	}
	ticks := make([]int64, len(raw))
	for i, v := range raw {
		t, p := v.(int64)
		if !p || i > 0 && t <= ticks[i-1] {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		ticks[i] = t
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, nil, nil, e
	}
	if len(rows) != len(ticks)*len(keys) {
		return nil, nil, nil, al.Reject(al.Invalid)
	}
	statuses := make([]string, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		k, p := r["key"].(string)
		t, q := r["at"].(int64)
		s, z := r["status"].(string)
		if !p || !q || !z || k != keys[i%len(keys)] || t != ticks[i/len(keys)] || (s != "present" && s != "absent" && s != "unknown") {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		statuses[i] = s
	}
	return keys, ticks, statuses, nil
}
func extractPresenceSpellWindows(ctx context.Context, in al.Inputs) (any, error) {
	keys, ticks, m, e := wave26Matrix(ctx, in, 4)
	if e != nil {
		return nil, e
	}
	end, ok := in["end"].(int64)
	if !ok || end <= ticks[len(ticks)-1] {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	for i, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := 0; j < len(ticks); {
			if m[j*len(keys)+i] != "present" {
				j++
				continue
			}
			start := j
			for j < len(ticks) && m[j*len(keys)+i] == "present" {
				j++
			}
			stop := end
			boundary := "horizon"
			if j < len(ticks) {
				stop = ticks[j]
				boundary = m[j*len(keys)+i]
			}
			out = append(out, al.Inputs{"key": k, "start": ticks[start], "end": stop, "present_count": int64(j - start), "boundary": boundary})
		}
	}
	return wave12Finish(ctx, out)
}
func countSnapshotPresenceTransitions(ctx context.Context, in al.Inputs) (any, error) {
	keys, ticks, m, e := wave26Matrix(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(ticks)-1)
	for j := 1; j < len(ticks); j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g, l, r, a, u := int64(0), int64(0), int64(0), int64(0), int64(0)
		for i := range keys {
			x, y := m[(j-1)*len(keys)+i], m[j*len(keys)+i]
			switch {
			case x == "unknown" || y == "unknown":
				u++
			case x == "present" && y == "present":
				r++
			case x == "present":
				l++
			case y == "present":
				g++
			default:
				a++
			}
		}
		out = append(out, al.Inputs{"before": ticks[j-1], "after": ticks[j], "gained": g, "lost": l, "retained": r, "absent": a, "unknown": u})
	}
	return wave12Finish(ctx, out)
}
func buildObservedPresenceCohorts(ctx context.Context, in al.Inputs) (any, error) {
	keys, ticks, m, e := wave26Matrix(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	groups := map[int][]int{}
	for i := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := range ticks {
			if m[j*len(keys)+i] == "present" {
				groups[j] = append(groups[j], i)
				break
			}
		}
	}
	out := make([]any, 0)
	for j, cohort := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[j]
		if len(g) == 0 {
			continue
		}
		for k := j; k < len(ticks); k++ {
			if len(out) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			present, absent, unknown := int64(0), int64(0), int64(0)
			for _, i := range g {
				switch m[k*len(keys)+i] {
				case "present":
					present++
				case "absent":
					absent++
				default:
					unknown++
				}
			}
			out = append(out, al.Inputs{"cohort": cohort, "at": ticks[k], "cohort_size": int64(len(g)), "present": present, "absent": absent, "unknown": unknown})
		}
	}
	return wave12Finish(ctx, out)
}
func alignRankedListPositions(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave26Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave26Names(in["before"], false)
	if e != nil {
		return nil, e
	}
	b, e := wave26Names(in["after"], false)
	if e != nil {
		return nil, e
	}
	left, right := map[string]int64{}, map[string]int64{}
	for i, k := range a {
		left[k] = int64(i)
	}
	for i, k := range b {
		right[k] = int64(i)
	}
	out := make([]any, 0)
	for i, k := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j, p := right[k]
		status := "removed"
		var after any
		if p {
			after = j
			status = "unchanged"
			if j != int64(i) {
				status = "moved"
			}
		}
		out = append(out, al.Inputs{"key": k, "before": int64(i), "after": after, "status": status})
	}
	for i, k := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if _, p := left[k]; !p {
			if len(out) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"key": k, "before": nil, "after": int64(i), "status": "added"})
		}
	}
	return wave12Finish(ctx, out)
}
func planKeyedRankReorder(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave26Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave26Names(in["before"], false)
	if e != nil {
		return nil, e
	}
	b, e := wave26Names(in["after"], false)
	if e != nil {
		return nil, e
	}
	if len(a) != len(b) {
		return nil, al.Reject(al.Conflict)
	}
	pos := map[string]int{}
	for i, k := range a {
		pos[k] = i
	}
	// Longest increasing sequence of original ordinals in target order.
	tails := make([]int, 0)
	tailIndex := make([]int, 0)
	prev := make([]int, len(b))
	for i, k := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, ok := pos[k]
		if !ok {
			return nil, al.Reject(al.Conflict)
		}
		j := sort.SearchInts(tails, p)
		prev[i] = -1
		if j > 0 {
			prev[i] = tailIndex[j-1]
		}
		if j == len(tails) {
			tails = append(tails, p)
			tailIndex = append(tailIndex, i)
		} else {
			tails[j] = p
			tailIndex[j] = i
		}
	}
	keep := map[string]bool{}
	if len(tailIndex) > 0 {
		for i := tailIndex[len(tailIndex)-1]; i >= 0; i = prev[i] {
			keep[b[i]] = true
		}
	}
	current := append([]string{}, a...)
	moves := make([]any, 0, len(b)-len(keep))
	find := func(k string) int {
		for i, x := range current {
			if x == k {
				return i
			}
		}
		return -1
	}
	for i := len(b) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := b[i]
		if keep[k] {
			continue
		}
		from := find(k)
		copy(current[from:], current[from+1:])
		current = current[:len(current)-1]
		to := len(current)
		if i+1 < len(b) {
			to = find(b[i+1])
		}
		current = append(current, "")
		copy(current[to+1:], current[to:])
		current[to] = k
		moves = append(moves, al.Inputs{"key": k, "from": int64(from), "to": int64(to)})
	}
	for i, k := range b {
		if current[i] != k {
			return nil, al.Reject(al.Conflict)
		}
	}
	kept := make([]any, 0, len(keep))
	for _, k := range b {
		if keep[k] {
			kept = append(kept, k)
		}
	}
	return wave12Finish(ctx, al.Inputs{"moves": moves, "kept": kept})
}
