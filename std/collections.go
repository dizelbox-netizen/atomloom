package std

import (
	"cmp"
	"encoding/json"
	"math/big"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const collectionLimit = 16384

func collections(r *al.Registry) error {
	for _, x := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"array.take", al.Ports{"items": al.Array, "count": al.Int}, al.Array, arrayTake},
		{"array.drop", al.Ports{"items": al.Array, "count": al.Int}, al.Array, arrayDrop},
		{"array.reverse", al.Ports{"items": al.Array}, al.Array, arrayReverse},
		{"array.chunk", al.Ports{"items": al.Array, "size": al.Int}, al.Array, arrayChunk},
		{"array.flatten", al.Ports{"items": al.Array}, al.Array, arrayFlatten},
		{"array.zip", al.Ports{"left": al.Array, "right": al.Array}, al.Records, arrayZip},
		{"array.distinct", al.Ports{"items": al.Array}, al.Array, arrayDistinct},
		{"array.union", al.Ports{"left": al.Array, "right": al.Array}, al.Array, arrayUnion},
		{"array.intersection", al.Ports{"left": al.Array, "right": al.Array}, al.Array, arrayIntersection},
		{"array.difference", al.Ports{"left": al.Array, "right": al.Array}, al.Array, arrayDifference},
		{"object.keys", al.Ports{"object": al.Object}, al.Array, objectKeys},
		{"object.remove", al.Ports{"object": al.Object, "fields": al.Array}, al.Object, objectRemove},
		{"object.merge_disjoint", al.Ports{"left": al.Object, "right": al.Object}, al.Object, objectMerge},
		{"records.where_present", al.Ports{"rows": al.Records, "field": al.String}, al.Records, recordsPresent},
		{"records.where_not_equal", al.Ports{"rows": al.Records, "field": al.String, "value": al.String}, al.Records, recordsNotEqual},
		{"records.where_int_range", al.Ports{"rows": al.Records, "field": al.String, "lower": al.Int, "upper": al.Int}, al.Records, recordsRange},
		{"records.rename_field", al.Ports{"rows": al.Records, "from": al.String, "to": al.String}, al.Records, recordsRename},
		{"records.count_distinct", al.Ports{"rows": al.Records, "field": al.String}, al.Int, recordsDistinct},
		{"records.min_int", al.Ports{"rows": al.Records, "field": al.String}, al.Int, func(in al.Inputs) (any, error) { return recordsExtremum(in, false) }},
		{"records.max_int", al.Ports{"rows": al.Records, "field": al.String}, al.Int, func(in al.Inputs) (any, error) { return recordsExtremum(in, true) }},
		{"records.mean_int", al.Ports{"rows": al.Records, "field": al.String}, al.Int, recordsMean},
		{"records.median_int", al.Ports{"rows": al.Records, "field": al.String}, al.Int, recordsMedian},
		{"records.top_int", al.Ports{"rows": al.Records, "field": al.String, "count": al.Int}, al.Records, recordsTop},
		{"records.group_rows", al.Ports{"rows": al.Records, "field": al.String}, al.Object, recordsGroup},
	} {
		if err := add(r, x.name, x.in, x.out, x.fn); err != nil {
			return err
		}
	}
	return nil
}
func bounds(items []any, n int64) (int, error) {
	if n < 0 {
		return 0, al.Reject(al.Invalid)
	}
	return int(min(n, int64(len(items)))), nil
}
func cloneList(v []any) []any { return append([]any{}, v...) }
func arrayTake(in al.Inputs) (any, error) {
	items := in["items"].([]any)
	n, e := bounds(items, in["count"].(int64))
	if e != nil {
		return nil, e
	}
	return cloneList(items[:n]), nil
}
func arrayDrop(in al.Inputs) (any, error) {
	items := in["items"].([]any)
	n, e := bounds(items, in["count"].(int64))
	if e != nil {
		return nil, e
	}
	return cloneList(items[n:]), nil
}
func arrayReverse(in al.Inputs) (any, error) {
	out := cloneList(in["items"].([]any))
	slices.Reverse(out)
	return out, nil
}
func arrayChunk(in al.Inputs) (any, error) {
	items := in["items"].([]any)
	n := in["size"].(int64)
	if n < 1 || n > collectionLimit || len(items) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for group := range slices.Chunk(items, int(n)) {
		out = append(out, cloneList(group))
	}
	return out, nil
}
func arrayFlatten(in al.Inputs) (any, error) {
	out := []any{}
	for _, v := range in["items"].([]any) {
		list, ok := v.([]any)
		if !ok {
			return bad()
		}
		if len(list) > collectionLimit-len(out) {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, list...)
	}
	return out, nil
}
func arrayZip(in al.Inputs) (any, error) {
	a, b := in["left"].([]any), in["right"].([]any)
	if len(a) != len(b) {
		return bad()
	}
	if len(a) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	result := make([]any, len(a))
	for j := range a {
		result[j] = al.Inputs{"left": a[j], "right": b[j]}
	}
	return result, nil
}
func stableSet(list []any) ([]string, map[string]any, error) {
	if len(list) > collectionLimit {
		return nil, nil, al.Reject(al.Limit)
	}
	keys := make([]string, 0, len(list))
	index := map[string]any{}
	size := 0
	for _, v := range list {
		data, e := json.Marshal(v)
		if e != nil {
			return nil, nil, al.Reject(al.Invalid)
		}
		size += len(data)
		if size > al.MaxBytes/2 {
			return nil, nil, al.Reject(al.Limit)
		}
		key := string(data)
		if _, ok := index[key]; ok {
			continue
		}
		index[key] = v
		keys = append(keys, key)
	}
	return keys, index, nil
}
func arrayDistinct(in al.Inputs) (any, error) {
	order, idx, e := stableSet(in["items"].([]any))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, k := range order {
		out = append(out, idx[k])
	}
	return out, nil
}
func combine(in al.Inputs, mode string) (any, error) {
	if mode == "union" {
		a, b := in["left"].([]any), in["right"].([]any)
		if len(a)+len(b) > collectionLimit {
			return nil, al.Reject(al.Limit)
		}
		return arrayDistinct(al.Inputs{"items": append(cloneList(a), b...)})
	}
	order, left, e := stableSet(in["left"].([]any))
	if e != nil {
		return nil, e
	}
	_, right, e := stableSet(in["right"].([]any))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, k := range order {
		_, ok := right[k]
		if ok == (mode == "intersection") {
			out = append(out, left[k])
		}
	}
	return out, nil
}
func arrayUnion(i al.Inputs) (any, error)        { return combine(i, "union") }
func arrayIntersection(i al.Inputs) (any, error) { return combine(i, "intersection") }
func arrayDifference(i al.Inputs) (any, error)   { return combine(i, "difference") }
func objectKeys(in al.Inputs) (any, error) {
	m := in["object"].(al.Inputs)
	if len(m) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	list := make([]string, 0, len(m))
	for k := range m {
		list = append(list, k)
	}
	slices.Sort(list)
	out := make([]any, len(list))
	for i, k := range list {
		out[i] = k
	}
	return out, nil
}
func fieldName(k string) bool { return len(k) <= 128 && strings.TrimSpace(k) != "" }
func objectRemove(in al.Inputs) (any, error) {
	o := in["object"].(al.Inputs)
	for _, raw := range in["fields"].([]any) {
		k, ok := raw.(string)
		if !ok || !fieldName(k) {
			return bad()
		}
		delete(o, k)
	}
	return o, nil
}
func objectMerge(in al.Inputs) (any, error) {
	l, r := in["left"].(al.Inputs), in["right"].(al.Inputs)
	for k, v := range r {
		if _, ok := l[k]; ok {
			return nil, al.Reject(al.Conflict)
		}
		l[k] = v
	}
	return l, nil
}
func recordFilter(in al.Inputs, allow func(any, bool) (bool, error)) (any, error) {
	field := in["field"].(string)
	if !fieldName(field) {
		return bad()
	}
	items := rows(in)
	if len(items) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for _, raw := range items {
		val, exists := raw.(al.Inputs)[field]
		take, e := allow(val, exists)
		if e != nil {
			return nil, e
		}
		if take {
			out = append(out, raw)
		}
	}
	return out, nil
}
func recordsPresent(in al.Inputs) (any, error) {
	return recordFilter(in, func(v any, exists bool) (bool, error) { return exists && v != nil, nil })
}
func recordsNotEqual(in al.Inputs) (any, error) {
	return recordFilter(in, func(v any, _ bool) (bool, error) {
		x, ok := v.(string)
		if !ok {
			return false, al.Reject(al.Invalid)
		}
		return x != in["value"].(string), nil
	})
}
func recordsRange(in al.Inputs) (any, error) {
	lo, hi := in["lower"].(int64), in["upper"].(int64)
	if lo > hi {
		return bad()
	}
	return recordFilter(in, func(v any, _ bool) (bool, error) {
		x, ok := v.(int64)
		if !ok {
			return false, al.Reject(al.Invalid)
		}
		return x >= lo && x <= hi, nil
	})
}
func recordsRename(in al.Inputs) (any, error) {
	from, to := in["from"].(string), in["to"].(string)
	if !fieldName(from) || !fieldName(to) || from == to {
		return bad()
	}
	for _, v := range rows(in) {
		m := v.(al.Inputs)
		x, ok := m[from]
		if !ok {
			return bad()
		}
		if _, ok := m[to]; ok {
			return nil, al.Reject(al.Conflict)
		}
		delete(m, from)
		m[to] = x
	}
	return rows(in), nil
}
func recordsDistinct(in al.Inputs) (any, error) {
	field := in["field"].(string)
	if !fieldName(field) {
		return bad()
	}
	items := rows(in)
	if len(items) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	list := make([]any, 0, len(items))
	for _, v := range items {
		x, ok := v.(al.Inputs)[field]
		if !ok {
			return bad()
		}
		list = append(list, x)
	}
	_, idx, e := stableSet(list)
	return int64(len(idx)), e
}
func recordInts(in al.Inputs) ([]int64, error) {
	field := in["field"].(string)
	items := rows(in)
	if !fieldName(field) || len(items) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(items) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	data := make([]int64, len(items))
	for j, row := range items {
		x, ok := row.(al.Inputs)[field].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		data[j] = x
	}
	return data, nil
}
func recordsExtremum(in al.Inputs, upper bool) (any, error) {
	data, e := recordInts(in)
	if e != nil {
		return nil, e
	}
	if upper {
		return slices.Max(data), nil
	}
	return slices.Min(data), nil
}
func recordsMean(in al.Inputs) (any, error) {
	data, e := recordInts(in)
	if e != nil {
		return nil, e
	}
	var sum, term big.Int
	for _, v := range data {
		sum.Add(&sum, term.SetInt64(v))
	}
	sum.Quo(&sum, term.SetInt64(int64(len(data))))
	return sum.Int64(), nil
}
func recordsMedian(in al.Inputs) (any, error) {
	data, e := recordInts(in)
	if e != nil {
		return nil, e
	}
	slices.Sort(data)
	i := len(data) / 2
	if len(data)%2 == 1 {
		return data[i], nil
	}
	var m, b big.Int
	m.Add(m.SetInt64(data[i-1]), b.SetInt64(data[i]))
	m.Quo(&m, b.SetInt64(2))
	return m.Int64(), nil
}
func recordsTop(in al.Inputs) (any, error) {
	data, e := recordInts(in)
	if e != nil {
		return nil, e
	}
	items := rows(in)
	n, e := bounds(items, in["count"].(int64))
	if e != nil {
		return nil, e
	}
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(data[b], data[a]) })
	out := make([]any, n)
	for i, j := range order[:n] {
		out[i] = items[j]
	}
	return out, nil
}
func recordsGroup(in al.Inputs) (any, error) {
	field := in["field"].(string)
	if !fieldName(field) {
		return bad()
	}
	items := rows(in)
	if len(items) > collectionLimit {
		return nil, al.Reject(al.Limit)
	}
	out := al.Inputs{}
	for _, v := range items {
		k, ok := v.(al.Inputs)[field].(string)
		if !ok || !fieldName(k) {
			return bad()
		}
		g, _ := out[k].([]any)
		out[k] = append(g, v)
	}
	return out, nil
}
