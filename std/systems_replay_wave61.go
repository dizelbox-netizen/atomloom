package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"
	"sort"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSystemsReplayWave61(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"metrics.replay_set_associative_writeback_cache_int", al.Ports{"events": al.Records, "block_size": al.Int, "sets": al.Int, "ways": al.Int}, w61Cache},
		{"metrics.replay_asid_tagged_tlb_int", al.Ports{"events": al.Records, "entries": al.Int, "walk_levels": al.Int}, w61TLB},
		{"metrics.replay_buddy_allocator_int", al.Ports{"events": al.Records, "arena_order": al.Int}, w61Buddy},
		{"metrics.replay_copy_on_write_pages_int", al.Ports{"events": al.Records}, w61COW},
		{"metrics.replay_wal_checkpoint_crashes_int", al.Ports{"events": al.Records}, w61WAL},
		{"metrics.replay_append_only_segment_cleaning_int", al.Ports{"events": al.Records, "segments": al.Int, "segment_capacity": al.Int}, w61Segments},
		{"metrics.replay_disk_sstf_arrivals_int", al.Ports{"requests": al.Records, "start_tick": al.Int, "initial_head": al.Int, "seek_ticks": al.Int, "service_ticks": al.Int}, w61Disk},
		{"metrics.account_batched_parity_stripe_writes_int", al.Ports{"writes": al.Records, "data_disks": al.Int}, w61Raid},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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
func w61Rows(v any, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w61Num(v any, min, max int64) (int64, error) {
	n, ok := v.(int64)
	if !ok || n < min {
		return 0, al.Reject(al.Invalid)
	}
	if n > max {
		return 0, al.Reject(al.Limit)
	}
	return n, nil
}
func w61ID(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s)
}
func w61Event(v any) (al.Inputs, string, error) {
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, "", al.Reject(al.Invalid)
	}
	k, ok := m["kind"].(string)
	if !ok {
		return nil, "", al.Reject(al.Invalid)
	}
	return m, k, nil
}
func w61Keys[V any](m map[string]V) []string {
	xs := []string{}
	for k := range m {
		xs = append(xs, k)
	}
	sort.Strings(xs)
	return xs
}
func w61N(n int64) *big.Int { return big.NewInt(n) }
func w61Cache(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["events"], 1024)
	if e != nil {
		return nil, e
	}
	block, ok := in["block_size"].(int64)
	if !ok || block <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	sets, e := w61Num(in["sets"], 1, 64)
	if e != nil {
		return nil, e
	}
	ways, e := w61Num(in["ways"], 1, 8)
	if e != nil {
		return nil, e
	}
	type line struct {
		block int64
		dirty bool
	}
	cache := make([][]line, int(sets))
	var hits, misses, writebacks int64
	trace := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, k, e := w61Event(v)
		if e != nil {
			return nil, e
		}
		addr, ok := m["address"].(int64)
		if len(m) != 2 || !ok || addr < 0 || (k != "read" && k != "write") {
			return nil, al.Reject(al.Invalid)
		}
		b := addr / block
		s := b % sets
		a := cache[s]
		hit := -1
		for j, l := range a {
			if l.block == b {
				hit = j
				break
			}
		}
		var evicted any
		wb := false
		l := line{b, k == "write"}
		if hit >= 0 {
			hits++
			l.dirty = l.dirty || a[hit].dirty
			a = append(a[:hit], a[hit+1:]...)
		} else {
			misses++
			if int64(len(a)) == ways {
				old := a[0]
				evicted = old.block
				wb = old.dirty
				if wb {
					writebacks++
				}
				a = a[1:]
			}
		}
		cache[s] = append(a, l)
		trace = append(trace, al.Inputs{"ordinal": int64(i), "block": b, "set": s, "hit": hit >= 0, "evicted_block": evicted, "writeback": wb})
	}
	final := []any{}
	for i, a := range cache {
		ls := []any{}
		for _, l := range a {
			ls = append(ls, al.Inputs{"block": l.block, "dirty": l.dirty})
		}
		final = append(final, al.Inputs{"set": int64(i), "lines": ls})
	}
	return al.Inputs{"hits": hits, "misses": misses, "line_reads": misses, "dirty_writebacks": writebacks, "trace": trace, "sets": final}, nil
}
func w61TLB(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["events"], 1024)
	if e != nil {
		return nil, e
	}
	cap, e := w61Num(in["entries"], 1, 128)
	if e != nil {
		return nil, e
	}
	levels, e := w61Num(in["walk_levels"], 1, 8)
	if e != nil {
		return nil, e
	}
	type key struct {
		asid string
		page int64
	}
	cache := []key{}
	current := ""
	trace := []any{}
	var hits, misses, walks, invalidated, evictions int64
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, k, e := w61Event(v)
		if e != nil {
			return nil, e
		}
		entry := al.Inputs{"ordinal": int64(i), "kind": k, "hit": nil, "walk_reads": int64(0), "invalidated": int64(0), "evicted": nil}
		switch k {
		case "switch":
			id, ok := w61ID(m["asid"])
			if len(m) != 2 || !ok {
				return nil, al.Reject(al.Invalid)
			}
			current = id
		case "access":
			page, ok := m["page"].(int64)
			if len(m) != 2 || !ok || page < 0 || current == "" {
				return nil, al.Reject(al.Invalid)
			}
			q := key{current, page}
			j := slices.Index(cache, q)
			entry["hit"] = j >= 0
			if j >= 0 {
				hits++
				cache = append(cache[:j], cache[j+1:]...)
			} else {
				misses++
				walks += levels
				entry["walk_reads"] = levels
				if int64(len(cache)) == cap {
					evictions++
					old := cache[0]
					entry["evicted"] = al.Inputs{"asid": old.asid, "page": old.page}
					cache = cache[1:]
				}
			}
			cache = append(cache, q)
		case "invalidate", "invalidate_asid", "flush":
			id, present := w61ID(m["asid"])
			page, pageOK := m["page"].(int64)
			if k == "invalidate" && (len(m) != 3 || !present || !pageOK || page < 0) || k == "invalidate_asid" && (len(m) != 2 || !present) || k == "flush" && len(m) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			kept := []key{}
			var n int64
			for _, q := range cache {
				if k == "flush" || q.asid == id && (k == "invalidate_asid" || q.page == page) {
					n++
				} else {
					kept = append(kept, q)
				}
			}
			cache = kept
			invalidated += n
			entry["invalidated"] = n
		default:
			return nil, al.Reject(al.Invalid)
		}
		var asid any
		if current != "" {
			asid = current
		}
		entry["current_asid"] = asid
		trace = append(trace, entry)
	}
	var asid any
	if current != "" {
		asid = current
	}
	lines := []any{}
	for _, q := range cache {
		lines = append(lines, al.Inputs{"asid": q.asid, "page": q.page})
	}
	return al.Inputs{"current_asid": asid, "hits": hits, "misses": misses, "walk_reads": walks, "invalidated": invalidated, "evictions": evictions, "trace": trace, "entries": lines}, nil
}
func w61Buddy(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["events"], 1024)
	if e != nil {
		return nil, e
	}
	order, e := w61Num(in["arena_order"], 0, 20)
	if e != nil {
		return nil, e
	}
	type allocation struct {
		base      int64
		order     int
		requested int64
	}
	free := make([]map[int64]bool, int(order)+1)
	for i := range free {
		free[i] = map[int64]bool{}
	}
	free[order][0] = true
	alloc := map[string]allocation{}
	var used, reserved, peak, failed int64
	trace := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, k, e := w61Event(v)
		if e != nil {
			return nil, e
		}
		id, ok := w61ID(m["id"])
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		state := ""
		var base, units any
		switch k {
		case "alloc":
			n, ok := m["size"].(int64)
			if len(m) != 3 || !ok || n <= 0 {
				return nil, al.Reject(al.Invalid)
			}
			if _, exists := alloc[id]; exists {
				return nil, al.Reject(al.Invalid)
			}
			wanted := bits.Len64(uint64(n - 1))
			j := wanted
			for j <= int(order) && len(free[j]) == 0 {
				j++
			}
			if j > int(order) {
				state = "unavailable"
				failed++
			} else {
				addr := int64(1) << order
				for x := range free[j] {
					addr = min(addr, x)
				}
				delete(free[j], addr)
				for j > wanted {
					j--
					free[j][addr+(int64(1)<<j)] = true
				}
				a := allocation{addr, wanted, n}
				alloc[id] = a
				used += n
				reserved += int64(1) << wanted
				peak = max(peak, reserved)
				state = "allocated"
				base = addr
				units = int64(1) << wanted
			}
		case "free":
			if len(m) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			a, ok := alloc[id]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			delete(alloc, id)
			used -= a.requested
			reserved -= int64(1) << a.order
			state = "freed"
			base = a.base
			units = int64(1) << a.order
			addr, j := a.base, a.order
			for j < int(order) {
				buddy := addr ^ (int64(1) << j)
				if !free[j][buddy] {
					break
				}
				delete(free[j], buddy)
				addr = min(addr, buddy)
				j++
			}
			free[j][addr] = true
		default:
			return nil, al.Reject(al.Invalid)
		}
		trace = append(trace, al.Inputs{"ordinal": int64(i), "id": id, "state": state, "base": base, "reserved_units": units, "requested_total": used, "reserved_total": reserved})
	}
	live := []any{}
	for _, id := range w61Keys(alloc) {
		a := alloc[id]
		live = append(live, al.Inputs{"id": id, "base": a.base, "requested": a.requested, "reserved": int64(1) << a.order})
	}
	blocks := []any{}
	for j, m := range free {
		bases := []int64{}
		for x := range m {
			bases = append(bases, x)
		}
		slices.Sort(bases)
		for _, x := range bases {
			blocks = append(blocks, al.Inputs{"base": x, "size": int64(1) << j})
		}
	}
	return al.Inputs{"arena_size": int64(1) << order, "requested_total": used, "reserved_total": reserved, "internal_fragmentation": reserved - used, "peak_reserved": peak, "failed_allocations": failed, "allocations": live, "free_blocks": blocks, "trace": trace}, nil
}
func w61COW(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["events"], 1024)
	if e != nil {
		return nil, e
	}
	procs := map[string]map[int64]int64{}
	refs := map[int64]int64{}
	var next, peak, copies, mappings int64
	trace := []any{}
	addPage := func() int64 { x := next; next++; refs[x] = 1; return x }
	drop := func(x int64) {
		refs[x]--
		if refs[x] == 0 {
			delete(refs, x)
		}
	}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, k, e := w61Event(v)
		if e != nil {
			return nil, e
		}
		id, ok := w61ID(m["pid"])
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		p, exists := procs[id]
		state := ""
		var physical any
		switch k {
		case "create":
			if len(m) != 2 || exists {
				return nil, al.Reject(al.Invalid)
			}
			if len(procs) >= 64 {
				return nil, al.Reject(al.Limit)
			}
			procs[id] = map[int64]int64{}
			state = "created"
		case "fork":
			child, ok := w61ID(m["child"])
			if len(m) != 3 || !ok || !exists {
				return nil, al.Reject(al.Invalid)
			}
			if _, ok := procs[child]; ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(procs) >= 64 || mappings+int64(len(p)) > 4096 {
				return nil, al.Reject(al.Limit)
			}
			q := map[int64]int64{}
			for page, x := range p {
				q[page] = x
				refs[x]++
			}
			procs[child] = q
			mappings += int64(len(q))
			state = "forked"
		case "map", "write", "unmap":
			page, ok := m["page"].(int64)
			if len(m) != 3 || !ok || page < 0 || !exists {
				return nil, al.Reject(al.Invalid)
			}
			x, mapped := p[page]
			if k == "map" {
				if mapped {
					return nil, al.Reject(al.Invalid)
				}
				if mappings >= 4096 {
					return nil, al.Reject(al.Limit)
				}
				x = addPage()
				p[page] = x
				mappings++
				state = "mapped"
				physical = x
			} else if !mapped {
				return nil, al.Reject(al.Invalid)
			} else if k == "write" {
				state = "private_write"
				if refs[x] > 1 {
					drop(x)
					x = addPage()
					p[page] = x
					copies++
					state = "copied"
				}
				physical = x
			} else {
				drop(x)
				delete(p, page)
				mappings--
				state = "unmapped"
				physical = x
			}
		case "exit":
			if len(m) != 2 || !exists {
				return nil, al.Reject(al.Invalid)
			}
			for _, x := range p {
				drop(x)
			}
			mappings -= int64(len(p))
			delete(procs, id)
			state = "exited"
		default:
			return nil, al.Reject(al.Invalid)
		}
		peak = max(peak, int64(len(refs)))
		trace = append(trace, al.Inputs{"ordinal": int64(i), "pid": id, "state": state, "physical_page": physical, "live_physical": int64(len(refs)), "mappings": mappings})
	}
	processes := []any{}
	for _, id := range w61Keys(procs) {
		p := procs[id]
		pages := []int64{}
		for k := range p {
			pages = append(pages, k)
		}
		slices.Sort(pages)
		maps := []any{}
		for _, page := range pages {
			x := p[page]
			maps = append(maps, al.Inputs{"page": page, "physical_page": x, "references": refs[x]})
		}
		processes = append(processes, al.Inputs{"pid": id, "pages": maps})
	}
	return al.Inputs{"live_physical": int64(len(refs)), "peak_physical": peak, "cow_copies": copies, "allocated_physical_total": next, "mappings": mappings, "processes": processes, "trace": trace}, nil
}
func w61WAL(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["events"], 1024)
	if e != nil {
		return nil, e
	}
	type record struct {
		key   string
		value any
	}
	snapshot := map[string]int64{}
	durable := map[string]int64{}
	visible := map[string]int64{}
	log := []record{}
	flushed := 0
	var lost int64
	trace := []any{}
	apply := func(m map[string]int64, r record) {
		if r.value == nil {
			delete(m, r.key)
		} else {
			m[r.key] = r.value.(int64)
		}
	}
	copyMap := func(m map[string]int64) map[string]int64 {
		x := map[string]int64{}
		for k, v := range m {
			x[k] = v
		}
		return x
	}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, k, e := w61Event(v)
		if e != nil {
			return nil, e
		}
		var discarded, applied int64
		switch k {
		case "append":
			id, ok := w61ID(m["key"])
			value, present := m["value"]
			_, isInt := value.(int64)
			if len(m) != 3 || !ok || !present || value != nil && !isInt {
				return nil, al.Reject(al.Invalid)
			}
			r := record{id, value}
			log = append(log, r)
			apply(visible, r)
		case "flush":
			if len(m) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			for _, r := range log[flushed:] {
				apply(durable, r)
				applied++
			}
			flushed = len(log)
		case "checkpoint":
			if len(m) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			snapshot = copyMap(durable)
			applied = int64(flushed)
			log = slices.Clone(log[flushed:])
			flushed = 0
		case "crash":
			if len(m) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			discarded = int64(len(log) - flushed)
			lost += discarded
			log = log[:flushed]
			visible = copyMap(snapshot)
			for _, r := range log {
				apply(visible, r)
				applied++
			}
			durable = copyMap(visible)
		default:
			return nil, al.Reject(al.Invalid)
		}
		trace = append(trace, al.Inputs{"ordinal": int64(i), "kind": k, "durable_log_records": int64(flushed), "volatile_log_records": int64(len(log) - flushed), "applied_or_trimmed": applied, "discarded": discarded})
	}
	rowsOf := func(m map[string]int64) []any {
		out := []any{}
		for _, k := range w61Keys(m) {
			out = append(out, al.Inputs{"key": k, "value": m[k]})
		}
		return out
	}
	return al.Inputs{"snapshot": rowsOf(snapshot), "durable": rowsOf(durable), "visible": rowsOf(visible), "durable_log_records": int64(flushed), "volatile_log_records": int64(len(log) - flushed), "lost_records": lost, "trace": trace}, nil
}
func w61Segments(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["events"], 1024)
	if e != nil {
		return nil, e
	}
	n, e := w61Num(in["segments"], 2, 16)
	if e != nil {
		return nil, e
	}
	cap, e := w61Num(in["segment_capacity"], 1, 64)
	if e != nil {
		return nil, e
	}
	type loc struct{ seg, slot int }
	store := make([][]string, int(n))
	live := map[string]loc{}
	active := 0
	var writes, copies, erases, drops int64
	trace := []any{}
	empty := func(exclude int) int {
		for i, s := range store {
			if i != exclude && len(s) == 0 {
				return i
			}
		}
		return -1
	}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, k, e := w61Event(v)
		if e != nil {
			return nil, e
		}
		state := ""
		var segment any
		var moved int64
		switch k {
		case "put":
			id, ok := w61ID(m["key"])
			if len(m) != 2 || !ok {
				return nil, al.Reject(al.Invalid)
			}
			target := active
			if int64(len(store[target])) == cap {
				target = empty(-1)
			}
			if target < 0 {
				state = "unavailable"
			} else {
				active = target
				l := loc{target, len(store[target])}
				store[target] = append(store[target], id)
				live[id] = l
				writes++
				state = "written"
				segment = int64(target)
			}
		case "drop":
			id, ok := w61ID(m["key"])
			if len(m) != 2 || !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, ok := live[id]; !ok {
				return nil, al.Reject(al.Invalid)
			}
			delete(live, id)
			drops++
			state = "dropped"
		case "clean":
			s, ok := m["segment"].(int64)
			if len(m) != 2 || !ok || s < 0 || s >= n {
				return nil, al.Reject(al.Invalid)
			}
			segment = s
			victim := int(s)
			if len(store[victim]) == 0 {
				state = "already_empty"
				break
			}
			keys := []string{}
			for j, id := range store[victim] {
				if l, ok := live[id]; ok && l == (loc{victim, j}) {
					keys = append(keys, id)
				}
			}
			if len(keys) > 0 {
				target := empty(victim)
				if target < 0 {
					state = "unavailable"
					break
				}
				for _, id := range keys {
					l := loc{target, len(store[target])}
					store[target] = append(store[target], id)
					live[id] = l
				}
				moved = int64(len(keys))
				copies += moved
			}
			store[victim] = nil
			erases++
			state = "cleaned"
			if active == victim {
				active = victim
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		trace = append(trace, al.Inputs{"ordinal": int64(i), "kind": k, "state": state, "segment": segment, "copied": moved})
	}
	finals := []any{}
	var occupied int64
	for i, s := range store {
		var count int64
		for j, id := range s {
			if l, ok := live[id]; ok && l == (loc{i, j}) {
				count++
			}
		}
		occupied += int64(len(s))
		finals = append(finals, al.Inputs{"segment": int64(i), "occupied": int64(len(s)), "live": count, "invalid": int64(len(s)) - count})
	}
	locations := []any{}
	for _, k := range w61Keys(live) {
		l := live[k]
		locations = append(locations, al.Inputs{"key": k, "segment": int64(l.seg), "slot": int64(l.slot)})
	}
	return al.Inputs{"logical_writes": writes, "copy_writes": copies, "physical_writes": writes + copies, "erases": erases, "drops": drops, "occupied": occupied, "live": int64(len(live)), "invalid": occupied - int64(len(live)), "segments": finals, "locations": locations, "trace": trace}, nil
}
func w61Disk(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["requests"], 256)
	if e != nil {
		return nil, e
	}
	start, a := in["start_tick"].(int64)
	head, b := in["initial_head"].(int64)
	seek, c := in["seek_ticks"].(int64)
	service, d := in["service_ticks"].(int64)
	if !a || !b || !c || !d || head < 0 || seek < 0 || service <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	type req struct {
		arrival, pos int64
		done         bool
	}
	rs := []req{}
	for _, v := range rows {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		at, x := m["arrival"].(int64)
		pos, y := m["cylinder"].(int64)
		if !x || !y || pos < 0 {
			return nil, al.Reject(al.Invalid)
		}
		rs = append(rs, req{at, pos, false})
	}
	t := w61N(start)
	distance := new(big.Int)
	seekTotal := new(big.Int)
	trace := []any{}
	for len(trace) < len(rs) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		next := -1
		var dist int64
		for i, r := range rs {
			if r.done {
				continue
			}
			if w61N(r.arrival).Cmp(t) > 0 {
				if next < 0 || r.arrival < rs[next].arrival {
					next = i
				}
				continue
			}
			delta := max(head, r.pos) - min(head, r.pos)
			if best < 0 || delta < dist {
				best = i
				dist = delta
			}
		}
		if best < 0 {
			t = w61N(rs[next].arrival)
			continue
		}
		r := &rs[best]
		begin := t
		seekTime := new(big.Int).Mul(w61N(dist), w61N(seek))
		t = new(big.Int).Add(new(big.Int).Add(t, seekTime), w61N(service))
		distance.Add(distance, w61N(dist))
		seekTotal.Add(seekTotal, seekTime)
		r.done = true
		trace = append(trace, al.Inputs{"ordinal": int64(best), "from": head, "to": r.pos, "start": begin.String(), "end": t.String(), "distance": dist})
		head = r.pos
	}
	return al.Inputs{"distance": distance.String(), "seek_time": seekTotal.String(), "end_tick": t.String(), "final_head": head, "schedule": trace}, nil
}
func w61Raid(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := w61Rows(in["writes"], 1024)
	if e != nil {
		return nil, e
	}
	d, e := w61Num(in["data_disks"], 2, 16)
	if e != nil {
		return nil, e
	}
	trace := []any{}
	var totalReads, totalWrites, unique int64
	var batch int64
	first := true
	stripes := map[int64]uint64{}
	emit := func() {
		keys := []int64{}
		for k := range stripes {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			mask := stripes[k]
			t := int64(bits.OnesCount64(mask))
			var reads int64
			kind := "full_stripe"
			if t < d {
				rmw, reconstruct := t+1, d-t
				if rmw <= reconstruct {
					reads = rmw
					kind = "read_modify_write"
				} else {
					reads = reconstruct
					kind = "reconstruct_write"
				}
			}
			w := t + 1
			totalReads += reads
			totalWrites += w
			unique += t
			blocks := []any{}
			for j := int64(0); j < d; j++ {
				if mask&(1<<j) != 0 {
					blocks = append(blocks, j)
				}
			}
			trace = append(trace, al.Inputs{"batch": batch, "stripe": k, "positions": blocks, "strategy": kind, "reads": reads, "writes": w})
		}
	}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		b, a := m["batch"].(int64)
		block, c := m["block"].(int64)
		if !a || !c || b < 0 || block < 0 || !first && b < batch {
			return nil, al.Reject(al.Invalid)
		}
		if first || b != batch {
			if !first {
				emit()
			}
			batch = b
			first = false
			stripes = map[int64]uint64{}
		}
		stripes[block/d] |= 1 << uint(block%d)
	}
	if !first {
		emit()
	}
	return al.Inputs{"logical_requests": int64(len(rows)), "unique_data_writes": unique, "coalesced_duplicates": int64(len(rows)) - unique, "physical_reads": totalReads, "physical_writes": totalWrites, "stripes": trace}, nil
}
