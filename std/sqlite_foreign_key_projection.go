package std

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const sqliteFKMaxRows = 4096
const sqliteFKMaxColumns = 64
const sqliteFKMaxBytes = 512 << 10

func registerSQLiteForeignKeyProjection(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "sql.sqlite_foreign_key_projection", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply:      sqliteForeignKeyProjection,
	})
}

// sqliteFKAction accepts only observed SQLite pragma action names.
func sqliteFKAction(s string) bool {
	switch s {
	case "NO ACTION", "RESTRICT", "SET NULL", "SET DEFAULT", "CASCADE":
		return true
	}
	return false
}

func sqliteFKName(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func sqliteForeignKeyProjection(ctx context.Context, in al.Inputs) (any, error) {
	reject := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if !ok {
		return reject(al.Invalid)
	}
	if len(rows) > sqliteFKMaxRows {
		return reject(al.Limit)
	}
	type key struct {
		child string
		id    int64
	}
	type rule struct {
		parent, update, delete string
		implicit               bool
		columns                map[int64]al.Inputs
	}
	rules := map[key]*rule{}
	keys := make([]key, 0, len(rows))
	for _, v := range rows {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 9 {
			return reject(al.Invalid)
		}
		child, a := r["child"].(string)
		id, b := r["id"].(int64)
		seq, c := r["seq"].(int64)
		parent, d := r["parent"].(string)
		from, e := r["from"].(string)
		to, f := r["to"]
		update, g := r["on_update"].(string)
		del, h := r["on_delete"].(string)
		match, i := r["match"].(string)
		if !a || !b || !c || !d || !e || !f || !g || !h || !i || id < 0 || seq < 0 {
			return reject(al.Invalid)
		}
		target, explicit := to.(string)
		if to != nil && !explicit {
			return reject(al.Invalid)
		}
		if seq >= sqliteFKMaxColumns || len(child) > sqliteSchemaNameBytes || len(parent) > sqliteSchemaNameBytes ||
			len(from) > sqliteSchemaNameBytes || len(target) > sqliteSchemaNameBytes {
			return reject(al.Limit)
		}
		if !sqliteFKName(child) || !sqliteFKName(parent) || !sqliteFKName(from) || (explicit && !sqliteFKName(target)) ||
			!sqliteFKAction(update) || !sqliteFKAction(del) || match != "NONE" {
			return reject(al.Invalid)
		}
		k := key{child, id}
		found := rules[k]
		if found == nil {
			found = &rule{parent: parent, update: update, delete: del, implicit: !explicit, columns: map[int64]al.Inputs{}}
			rules[k] = found
			keys = append(keys, k)
		}
		if found.parent != parent || found.update != update || found.delete != del || found.implicit == explicit {
			return reject(al.Invalid)
		}
		if _, exists := found.columns[seq]; exists {
			return reject(al.Invalid)
		}
		found.columns[seq] = al.Inputs{"from": from, "to": to}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].child != keys[j].child {
			return keys[i].child < keys[j].child
		}
		return keys[i].id < keys[j].id
	})
	out := make([]any, 0, len(keys))
	total := 2
	for _, k := range keys {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		r := rules[k]
		columns := make([]any, 0, len(r.columns))
		for i := int64(0); i < int64(len(r.columns)); i++ {
			col, exists := r.columns[i]
			if !exists {
				return reject(al.Invalid)
			}
			columns = append(columns, col)
		}
		result := al.Inputs{"child": k.child, "parent": r.parent, "columns": columns, "on_update": r.update, "on_delete": r.delete, "match": "NONE"}
		b, e := json.Marshal(result)
		if e != nil {
			return reject(al.Invalid)
		}
		total += len(b)
		if len(out) != 0 {
			total++
		}
		if total > sqliteFKMaxBytes {
			return reject(al.Limit)
		}
		out = append(out, result)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	return out, nil
}
