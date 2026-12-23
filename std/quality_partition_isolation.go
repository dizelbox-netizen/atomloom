package std

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	partitionIsolationPartitionCap = 8
	partitionIsolationRowCap       = 1024
	partitionIsolationIdentityCap  = 4
	partitionIsolationLabelCap     = 32
	partitionIsolationKeyCap       = 128
	partitionIsolationWitnessCap   = 16
)

type partitionIsolationIdentity struct {
	namespace, key string
}

type partitionIsolationComponent struct {
	anchor int64
	counts [partitionIsolationPartitionCap]int64
	first  [partitionIsolationPartitionCap]int64
}

func registerPartitionIsolationAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "quality.audit_partition_isolation", Version: "1.0.0",
			Inputs: al.Ports{"partitions": al.Array, "rows": al.Records, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditPartitionIsolation,
	})
}

func partitionIsolationToken(value any, capBytes int) (string, error) {
	s, ok := value.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > capBytes {
		return "", al.Reject(al.Limit)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alphaNum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alphaNum && (i == 0 || c != '_' && c != '-' && c != '.' && c != ':') {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}

func auditPartitionIsolation(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	partitions := in["partitions"].([]any)
	rows := in["rows"].([]any)
	limit := in["witness_limit"].(int64)
	if len(partitions) < 2 || limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(partitions) > partitionIsolationPartitionCap || len(rows) > partitionIsolationRowCap ||
		limit > partitionIsolationWitnessCap {
		return nil, al.Reject(al.Limit)
	}
	splits := make(map[string]int, len(partitions))
	for i, value := range partitions {
		label, err := partitionIsolationToken(value, partitionIsolationLabelCap)
		if err != nil {
			return nil, err
		}
		if _, duplicate := splits[label]; duplicate {
			return nil, al.Reject(al.Invalid)
		}
		splits[label] = i
	}
	parent, size, assignment := make([]int, len(rows)), make([]int, len(rows)), make([]int, len(rows))
	for i := range rows {
		parent[i], size[i] = i, 1
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	join := func(i, j int) {
		i, j = find(i), find(j)
		if i == j {
			return
		}
		if size[i] < size[j] {
			i, j = j, i
		}
		parent[j] = i
		size[i] += size[j]
	}
	owners := make(map[partitionIsolationIdentity]int)
	var totals, affected [partitionIsolationPartitionCap]int64
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		label, err := partitionIsolationToken(row["partition"], partitionIsolationLabelCap)
		if err != nil {
			return nil, err
		}
		split, known := splits[label]
		identities, ok := row["identities"].([]any)
		if !known || !ok || len(identities) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(identities) > partitionIsolationIdentityCap {
			return nil, al.Reject(al.Limit)
		}
		assignment[i] = split
		totals[split]++
		var seen [partitionIsolationIdentityCap]partitionIsolationIdentity
		for k, rawID := range identities {
			id, ok := rawID.(al.Inputs)
			if !ok || len(id) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			ns, err := partitionIsolationToken(id["namespace"], partitionIsolationLabelCap)
			if err != nil {
				return nil, err
			}
			key, err := partitionIsolationToken(id["key"], partitionIsolationKeyCap)
			if err != nil {
				return nil, err
			}
			pair := partitionIsolationIdentity{namespace: ns, key: key}
			for _, prev := range seen[:k] {
				if pair == prev {
					return nil, al.Reject(al.Invalid)
				}
			}
			seen[k] = pair
			if other, found := owners[pair]; found {
				join(i, other)
			} else {
				owners[pair] = i
			}
		}
	}
	// Traverse already validated rows in ordinal order. DSU representative
	// choice and Go map iteration cannot influence witness order.
	index := make(map[int]int)
	groups := make([]partitionIsolationComponent, 0, len(rows))
	for i, split := range assignment {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rep, ordinal := find(i), int64(i+1)
		k, found := index[rep]
		if !found {
			k = len(groups)
			index[rep] = k
			groups = append(groups, partitionIsolationComponent{anchor: ordinal})
		}
		g := &groups[k]
		g.counts[split]++
		if g.first[split] == 0 {
			g.first[split] = ordinal
		}
	}
	var spanning, affectedRows int64
	witnesses := make([]any, 0, int(limit))
	for _, group := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		parts := 0
		for _, n := range group.counts {
			if n != 0 {
				parts++
			}
		}
		if parts < 2 {
			continue
		}
		spanning++
		for split, n := range group.counts {
			affected[split] += n
			affectedRows += n
		}
		if int64(len(witnesses)) < limit {
			members := make([]any, 0, parts)
			for split, first := range group.first {
				if first != 0 {
					members = append(members, al.Inputs{"partition": int64(split + 1), "first_row": first})
				}
			}
			witnesses = append(witnesses, al.Inputs{"first_row": group.anchor, "partitions": members})
		}
	}
	byPartition := make([]any, 0, len(partitions))
	for i := range partitions {
		byPartition = append(byPartition, al.Inputs{"partition": int64(i + 1), "rows": totals[i], "affected_rows": affected[i]})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{
		"rows": int64(len(rows)), "components": int64(len(groups)), "spanning_components": spanning,
		"affected_rows": affectedRows, "partitions": byPartition, "witnesses": witnesses,
		"truncated": spanning > int64(len(witnesses)),
	}, nil
}
