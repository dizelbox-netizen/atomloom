package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
)

func registerDataTransformWave37(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.discover_group_ngrams", Version: "1.0.0", Inputs: al.Ports{"sequences": al.Records, "width": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: discoverGroupNgrams},
		{Descriptor: al.Spec{Name: "records.discover_group_precedence_pairs", Version: "1.0.0", Inputs: al.Ports{"sequences": al.Records, "max_distance": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: discoverGroupPrecedencePairs},
		{Descriptor: al.Spec{Name: "records.locate_disjoint_group_patterns", Version: "1.0.0", Inputs: al.Ports{"sequences": al.Records, "pattern": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: locateDisjointGroupPatterns},
		{Descriptor: al.Spec{Name: "records.profile_group_context_continuations", Version: "1.0.0", Inputs: al.Ports{"sequences": al.Records, "pattern": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: profileGroupContextContinuations},
		{Descriptor: al.Spec{Name: "records.build_sequence_prefix_trie", Version: "1.0.0", Inputs: al.Ports{"sequences": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildSequencePrefixTrie},
		{Descriptor: al.Spec{Name: "records.match_sequence_prefix_trie", Version: "1.0.0", Inputs: al.Ports{"trie": al.Records, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: matchSequencePrefixTrie},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave37Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave37Tokens(v any, maxLen int) ([]any, error) {
	xs, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(xs) > maxLen {
		return nil, al.Reject(al.Limit)
	}
	for _, x := range xs {
		switch x.(type) {
		case nil, bool, int64, string:
		default:
			return nil, al.Reject(al.Invalid)
		}
		b, e := json.Marshal(x)
		if e != nil || len(b) > 1024 {
			return nil, al.Reject(al.Limit)
		}
	}
	return xs, nil
}
func wave37Key(v []any) string {
	if len(v) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}
func wave37Copy(xs []any) []any { return append([]any{}, xs...) }

type wave37Sequence struct {
	key string
	vs  []any
}

func wave37Read(ctx context.Context, v any) ([]wave37Sequence, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([]wave37Sequence, 0, len(rows))
	seen := map[string]bool{}
	work := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		key, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		if len(r) != 2 || seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		xs, e := wave37Tokens(r["values"], 64)
		if e != nil {
			return nil, e
		}
		work += len(xs)
		if work > 4096 {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, wave37Sequence{key, xs})
	}
	return out, nil
}

type wave37Stat struct {
	values         []any
	count, support int64
}

func wave37Mine(ctx context.Context, in al.Inputs, pairs bool) (any, error) {
	if e := wave37Start(ctx, in, 2); e != nil {
		return nil, e
	}
	seqs, e := wave37Read(ctx, in["sequences"])
	if e != nil {
		return nil, e
	}
	field := "width"
	minWidth, maxWidth := int64(2), int64(8)
	if pairs {
		field = "max_distance"
		minWidth, maxWidth = 1, 64
	}
	n, ok := in[field].(int64)
	if !ok || n < minWidth || n > maxWidth {
		return nil, al.Reject(al.Invalid)
	}
	stats := map[string]*wave37Stat{}
	keys := make([]string, 0)
	work, keyBytes := 0, 0
	for _, s := range seqs {
		seen := map[string]bool{}
		add := func(v []any) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			work++
			if work > 32768 {
				return al.Reject(al.Limit)
			}
			k := wave37Key(v)
			p := stats[k]
			if p == nil {
				keyBytes += len(k)
				if len(keys) >= 4096 || keyBytes > 1048576 {
					return al.Reject(al.Limit)
				}
				keys = append(keys, k)
				p = &wave37Stat{values: wave37Copy(v)}
				stats[k] = p
			}
			p.count++
			if !seen[k] {
				p.support++
				seen[k] = true
			}
			return nil
		}
		for i := range s.vs {
			if pairs {
				for j := i + 1; j < len(s.vs) && j-i <= int(n); j++ {
					if e := add([]any{s.vs[i], s.vs[j]}); e != nil {
						return nil, e
					}
				}
			} else if i+int(n) <= len(s.vs) {
				if e := add(s.vs[i : i+int(n)]); e != nil {
					return nil, e
				}
			}
		}
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		v := stats[k]
		out = append(out, al.Inputs{"values": v.values, "occurrences": v.count, "support": v.support})
	}
	return wave12Finish(ctx, out)
}
func discoverGroupNgrams(ctx context.Context, in al.Inputs) (any, error) {
	return wave37Mine(ctx, in, false)
}
func discoverGroupPrecedencePairs(ctx context.Context, in al.Inputs) (any, error) {
	return wave37Mine(ctx, in, true)
}
func wave37Pattern(ctx context.Context, in al.Inputs) ([]wave37Sequence, []any, error) {
	if e := wave37Start(ctx, in, 2); e != nil {
		return nil, nil, e
	}
	seqs, e := wave37Read(ctx, in["sequences"])
	if e != nil {
		return nil, nil, e
	}
	p, e := wave37Tokens(in["pattern"], 8)
	if e != nil {
		return nil, nil, e
	}
	if len(p) == 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	return seqs, p, nil
}
func locateDisjointGroupPatterns(ctx context.Context, in al.Inputs) (any, error) {
	seqs, p, e := wave37Pattern(ctx, in)
	if e != nil {
		return nil, e
	}
	target := wave37Key(p)
	out := make([]any, 0)
	for _, s := range seqs {
		for i := 0; i+len(p) <= len(s.vs); {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if wave37Key(s.vs[i:i+len(p)]) == target {
				out = append(out, al.Inputs{"key": s.key, "start": int64(i), "end": int64(i + len(p))})
				i += len(p)
			} else {
				i++
			}
		}
	}
	return wave12Finish(ctx, out)
}
func profileGroupContextContinuations(ctx context.Context, in al.Inputs) (any, error) {
	seqs, p, e := wave37Pattern(ctx, in)
	if e != nil {
		return nil, e
	}
	target := wave37Key(p)
	counts := map[string]int64{}
	tokens := map[string]any{}
	keys := make([]string, 0)
	var total, terminal, support int64
	for _, s := range seqs {
		seen := false
		for i := 0; i+len(p) <= len(s.vs); i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if wave37Key(s.vs[i:i+len(p)]) != target {
				continue
			}
			seen = true
			total++
			end := i + len(p)
			if end == len(s.vs) {
				terminal++
				continue
			}
			x := s.vs[end]
			k := wave37Key([]any{x})
			if _, ok := counts[k]; !ok {
				keys = append(keys, k)
				tokens[k] = x
			}
			counts[k]++
		}
		if seen {
			support++
		}
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, al.Inputs{"value": tokens[k], "count": counts[k]})
	}
	return wave12Finish(ctx, al.Inputs{"occurrences": total, "support": support, "terminal": terminal, "continuations": out})
}

type wave37Node struct {
	prefix          []any
	count, terminal int64
}

func buildSequencePrefixTrie(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave37Start(ctx, in, 1); e != nil {
		return nil, e
	}
	seqs, e := wave37Read(ctx, in["sequences"])
	if e != nil {
		return nil, e
	}
	nodes := map[string]*wave37Node{"[]": {prefix: []any{}}}
	keys := []string{"[]"}
	keyBytes := 2
	for _, s := range seqs {
		for i := 0; i <= len(s.vs); i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k := wave37Key(s.vs[:i])
			n := nodes[k]
			if n == nil {
				keyBytes += len(k)
				if len(keys) >= 4096 || keyBytes > 1048576 {
					return nil, al.Reject(al.Limit)
				}
				keys = append(keys, k)
				n = &wave37Node{prefix: wave37Copy(s.vs[:i])}
				nodes[k] = n
			}
			n.count++
			if i == len(s.vs) {
				n.terminal++
			}
		}
	}
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		v := nodes[k]
		out = append(out, al.Inputs{"prefix": v.prefix, "count": v.count, "terminal": v.terminal})
	}
	return wave12Finish(ctx, out)
}
func matchSequencePrefixTrie(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave37Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["trie"])
	if e != nil {
		return nil, e
	}
	nodes := map[string]wave37Node{}
	childSum := map[string]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		p, e := wave37Tokens(r["prefix"], 64)
		if e != nil {
			return nil, e
		}
		count, ok := r["count"].(int64)
		terminal, ok2 := r["terminal"].(int64)
		if len(r) != 3 || !ok || !ok2 || count < 0 || count > 4096 || terminal < 0 || terminal > count || len(p) > 0 && count == 0 {
			return nil, al.Reject(al.Invalid)
		}
		k := wave37Key(p)
		if _, ok := nodes[k]; ok {
			return nil, al.Reject(al.Conflict)
		}
		nodes[k] = wave37Node{p, count, terminal}
		if len(p) > 0 {
			parent := wave37Key(p[:len(p)-1])
			childSum[parent] += count
		}
	}
	if _, ok := nodes["[]"]; !ok {
		return nil, al.Reject(al.Invalid)
	}
	for k := range childSum {
		if _, ok := nodes[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	for k, n := range nodes {
		if n.count != n.terminal+childSum[k] {
			return nil, al.Reject(al.Invalid)
		}
	}
	qs, ok := in["queries"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(qs) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(qs))
	work := 0
	for j, raw := range qs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, e := wave37Tokens(raw, 64)
		if e != nil {
			return nil, e
		}
		work += len(p)
		if work > 4096 {
			return nil, al.Reject(al.Limit)
		}
		last := nodes["[]"]
		matched := 0
		for i := 1; i <= len(p); i++ {
			n, ok := nodes[wave37Key(p[:i])]
			if !ok {
				break
			}
			last = n
			matched = i
		}
		var terminal int64
		if matched == len(p) {
			terminal = last.terminal
		}
		out = append(out, al.Inputs{"ordinal": int64(j), "matched_length": int64(matched), "prefix_count": last.count, "exact_terminal_count": terminal})
	}
	return wave12Finish(ctx, out)
}
