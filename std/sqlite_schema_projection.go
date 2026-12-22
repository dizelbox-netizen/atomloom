package std

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const sqliteSchemaNameBytes = 120
const sqliteSchemaTextBytes = 16 << 10

func registerSQLiteSchemaProjection(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "sql.sqlite_schema_projection", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply:      sqliteSchemaProjection,
	})
}

func sqliteSchemaProjection(ctx context.Context, in al.Inputs) (any, error) {
	invalid := func() (any, error) { return nil, al.Reject(al.Invalid) }
	raw, ok := in["rows"].([]any)
	if !ok {
		return invalid()
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > snapshotDiffRows {
		return nil, al.Reject(al.Limit)
	}
	type ordinal struct {
		table string
		cid   int64
	}
	seen := make(map[string]bool, len(raw))
	ranks := make(map[ordinal]bool, len(raw))
	rows := make([]al.Inputs, 0, len(raw))
	total := 2
	validText := func(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 8 {
			return invalid()
		}
		table, tok := r["table"].(string)
		name, nok := r["name"].(string)
		cid, cok := r["cid"].(int64)
		declared, dok := r["type"].(string)
		nn, nno := r["notnull"].(int64)
		pk, pko := r["pk"].(int64)
		hidden, ho := r["hidden"].(int64)
		def, hasDef := r["dflt_value"]
		if !tok || !nok || !cok || !dok || !nno || !pko || !ho || !hasDef || table == "" || name == "" || cid < 0 || nn < 0 || nn > 1 || pk < 0 || hidden < 0 || hidden > 3 {
			return invalid()
		}
		defText, defOK := def.(string)
		if def != nil && !defOK {
			return invalid()
		}
		if len(table) > sqliteSchemaNameBytes || len(name) > sqliteSchemaNameBytes || len(declared) > sqliteSchemaTextBytes || len(defText) > sqliteSchemaTextBytes {
			return nil, al.Reject(al.Limit)
		}
		if !validText(table) || !validText(name) || !validText(declared) || !validText(defText) {
			return invalid()
		}
		// An injective length prefix leaves names as literal data and fits the
		// snapshot_diff key limit even with multi-byte identifiers or delimiters.
		id := strconv.Itoa(len(table)) + ":" + table + name
		rank := ordinal{table, cid}
		if seen[id] || ranks[rank] {
			return invalid()
		}
		out := al.Inputs{"id": id, "table": table, "name": name, "cid": cid, "type": declared, "notnull": nn, "pk": pk, "hidden": hidden, "dflt_value": def}
		b, e := json.Marshal(out)
		if e != nil {
			return invalid()
		}
		total += len(b)
		if len(rows) > 0 {
			total++
		}
		if total > snapshotDiffBytes {
			return nil, al.Reject(al.Limit)
		}
		seen[id] = true
		ranks[rank] = true
		rows = append(rows, out)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a["table"] != b["table"] {
			return a["table"].(string) < b["table"].(string)
		}
		return a["cid"].(int64) < b["cid"].(int64)
	})
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r
	}
	return out, nil
}
