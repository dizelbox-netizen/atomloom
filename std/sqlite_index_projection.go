package std

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSQLiteIndexProjection(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{
		Name: "sql.sqlite_index_projection", Version: "1.0.0", Inputs: al.Ports{"indexes": al.Records, "columns": al.Records},
		Output: al.Records, Effect: al.Pure,
	}, Apply: sqliteIndexProjection})
}

func sqliteIndexName(s string) bool {
	return s != "" && len(s) <= 256 && !strings.ContainsRune(s, 0)
}

func sqliteIndexProjection(ctx context.Context, in al.Inputs) (any, error) {
	invalid := func() (any, error) { return nil, al.Reject(al.Invalid) }
	indexes, columns := in["indexes"].([]any), in["columns"].([]any)
	if len(indexes) > 256 || len(columns) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	type id struct{ table, index string }
	type index struct {
		result al.Inputs
		fields []al.Inputs
		seen   []bool
	}
	byID := map[id]*index{}
	ordinals := map[string]map[int64]bool{}
	order := make([]id, 0, len(indexes))
	for _, item := range indexes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		table, _ := row["table"].(string)
		name, _ := row["name"].(string)
		seq, seqOK := row["seq"].(int64)
		unique, uniqueOK := row["unique"].(int64)
		partial, partialOK := row["partial"].(int64)
		origin, _ := row["origin"].(string)
		count, countOK := row["column_count"].(int64)
		key := id{table, name}
		if len(row) != 7 || !sqliteIndexName(table) || !sqliteIndexName(name) || !seqOK || seq < 0 || seq >= 256 ||
			!uniqueOK || (unique != 0 && unique != 1) || !partialOK || partial != 0 ||
			(origin != "c" && origin != "u" && origin != "pk") || origin != "c" && unique != 1 ||
			!countOK || count < 1 || count > 128 || byID[key] != nil || ordinals[table][seq] {
			return invalid()
		}
		if ordinals[table] == nil {
			ordinals[table] = map[int64]bool{}
		}
		ordinals[table][seq] = true
		byID[key] = &index{result: al.Inputs{"table": table, "index": name, "unique": unique == 1, "origin": origin},
			fields: make([]al.Inputs, count), seen: make([]bool, count)}
		order = append(order, key)
	}
	for _, item := range columns {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		table, _ := row["table"].(string)
		name, _ := row["index"].(string)
		seq, seqOK := row["seqno"].(int64)
		cid, cidOK := row["cid"].(int64)
		desc, descOK := row["desc"].(int64)
		keyFlag, keyOK := row["key"].(int64)
		col, colOK := row["name"]
		colName, text := col.(string)
		coll, _ := row["coll"].(string)
		x := byID[id{table, name}]
		if len(row) != 8 || x == nil || !seqOK || seq < 0 || seq >= int64(len(x.seen)) || x.seen[seq] ||
			!cidOK || cid < -1 || !descOK || (desc != 0 && desc != 1) || !keyOK || (keyFlag != 0 && keyFlag != 1) ||
			!sqliteIndexName(coll) || !colOK ||
			(cid == -1 && (keyFlag != 0 || col != nil)) || (cid >= 0 && (!text || !sqliteIndexName(colName))) {
			return invalid()
		}
		x.seen[seq] = true
		if keyFlag == 1 {
			x.fields[seq] = al.Inputs{"column": colName, "descending": desc == 1, "collation": coll}
		}
	}
	slices.SortFunc(order, func(a, b id) int {
		if c := strings.Compare(a.table, b.table); c != 0 {
			return c
		}
		return strings.Compare(a.index, b.index)
	})
	out := make([]any, 0, len(order))
	for _, key := range order {
		x := byID[key]
		fields := make([]any, 0)
		hasAux := false
		for i, seen := range x.seen {
			if !seen {
				return invalid()
			}
			if x.fields[i] == nil {
				hasAux = true
				continue
			}
			if hasAux {
				return invalid()
			}
			fields = append(fields, x.fields[i])
		}
		if len(fields) == 0 {
			return invalid()
		}
		x.result["columns"] = fields
		out = append(out, x.result)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return invalid()
	}
	if len(raw) > 512<<10 {
		return nil, al.Reject(al.Limit)
	}
	return out, nil
}
