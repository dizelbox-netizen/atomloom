package std

import (
	"encoding/json"
	"sort"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	tagOverlapMaxRows   = 4096
	tagOverlapMaxTags   = 64
	tagOverlapMaxToken  = 128
	tagOverlapMaxResult = 256
	tagOverlapMaxBytes  = 1 << 20
)

func registerTagOverlap(r *al.Registry) error {
	return add(r, "records.rank_tag_overlap", al.Ports{"rows": al.Records, "query": al.Array, "limit": al.Int},
		al.Records, rankRecordTagOverlap)
}

func tagOverlapLiteral(value any) (string, error) {
	s, ok := value.(string)
	if !ok || s == "" || !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > tagOverlapMaxToken {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}

func tagOverlapSet(raw []any) (map[string]struct{}, error) {
	if len(raw) > tagOverlapMaxTags {
		return nil, al.Reject(al.Limit)
	}
	out := make(map[string]struct{}, len(raw))
	for _, token := range raw {
		tag, err := tagOverlapLiteral(token)
		if err != nil {
			return nil, err
		}
		out[tag] = struct{}{}
	}
	return out, nil
}

type tagOverlapScore struct {
	id            string
	shared, union int64
}

func rankRecordTagOverlap(in al.Inputs) (any, error) {
	rows, rawQuery, limit := in["rows"].([]any), in["query"].([]any), in["limit"].(int64)
	if len(rows) > tagOverlapMaxRows || limit > tagOverlapMaxResult {
		return nil, al.Reject(al.Limit)
	}
	if limit < 1 || len(rawQuery) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	query, err := tagOverlapSet(rawQuery)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(rawQuery)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	// Count both exact input arrays, including their brackets and commas.
	size := len(encoded) + 2
	seen := make(map[string]struct{}, len(rows))
	positive := make([]tagOverlapScore, 0, len(rows))
	for j, item := range rows {
		row := item.(al.Inputs)
		if len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, err := tagOverlapLiteral(row["id"])
		if err != nil {
			return nil, err
		}
		if _, dup := seen[id]; dup {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = struct{}{}
		rawTags, ok := row["tags"].([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		tags, err := tagOverlapSet(rawTags)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(encoded)
		if j > 0 {
			size++
		}
		if size > tagOverlapMaxBytes {
			return nil, al.Reject(al.Limit)
		}
		var shared int64
		for tag := range tags {
			if _, ok := query[tag]; ok {
				shared++
			}
		}
		if shared > 0 {
			positive = append(positive, tagOverlapScore{id, shared, int64(len(tags)+len(query)) - shared})
		}
	}
	sort.SliceStable(positive, func(i, j int) bool {
		a, b := positive[i], positive[j]
		return a.shared*b.union > b.shared*a.union
	})
	positive = positive[:min(len(positive), int(limit))]
	out := make([]any, 0, len(positive))
	for _, score := range positive {
		out = append(out, al.Inputs{"id": score.id, "shared": score.shared, "union": score.union})
	}
	return out, nil
}
