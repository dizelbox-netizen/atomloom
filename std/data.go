package std

import (
	"encoding/csv"
	"io"
	"math"
	"regexp"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func dataOps(r *al.Registry) error {
	for _, s := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  handler
	}{
		{"jsonl.decode", al.Ports{"text": al.String}, al.Records, jsonLines},
		{"csv.decode", al.Ports{"text": al.String}, al.Records, parseCSV},
		{"csv.export", al.Ports{"rows": al.Records, "columns": al.Array}, al.String, exportCSV},
		{"records.join", al.Ports{"rows": al.Records, "right": al.Records, "key": al.String}, al.Records, join},
		{"records.sum", al.Ports{"rows": al.Records, "key": al.String}, al.Int, sum},
		{"records.concat", al.Ports{"rows": al.Records, "more": al.Records}, al.Records, func(i al.Inputs) (any, error) { return append(rows(i), i["more"].([]any)...), nil }},
		{"text.match", al.Ports{"text": al.String, "pattern": al.String}, al.Bool, func(i al.Inputs) (any, error) {
			p := i["pattern"].(string)
			if len(p) > 1024 {
				return bad()
			}
			re, e := regexp.Compile(p)
			if e != nil {
				return bad()
			}
			return re.MatchString(i["text"].(string)), nil
		}},
		{"time.normalize", al.Ports{"time": al.String}, al.String, func(i al.Inputs) (any, error) {
			t, e := time.Parse(time.RFC3339Nano, i["time"].(string))
			if e != nil {
				return bad()
			}
			return t.UTC().Format(time.RFC3339Nano), nil
		}},
		{"time.delta", al.Ports{"start": al.String, "end": al.String}, al.Int, func(i al.Inputs) (any, error) {
			a, e := time.Parse(time.RFC3339Nano, i["start"].(string))
			b, f := time.Parse(time.RFC3339Nano, i["end"].(string))
			if e != nil || f != nil {
				return bad()
			}
			return b.Unix() - a.Unix(), nil
		}},
		{"time.window", al.Ports{"rows": al.Records, "end": al.Int, "seconds": al.Int}, al.Records, window},
		{"monitor.crossed", al.Ports{"base": al.Int, "current": al.Int, "threshold": al.Int}, al.Bool, func(i al.Inputs) (any, error) {
			n := i["threshold"].(int64)
			return i["base"].(int64) < n && i["current"].(int64) >= n, nil
		}},
		{"monitor.changes", al.Ports{"rows": al.Records, "field": al.String, "terminal": al.String}, al.Records, changes},
		{"monitor.alerts", al.Ports{"rows": al.Records, "field": al.String, "limit": al.Int}, al.Records, alerts},
	} {
		if e := add(r, s.name, s.in, s.out, s.run); e != nil {
			return e
		}
	}
	return nil
}

func sum(i al.Inputs) (any, error) {
	var n int64
	for _, v := range rows(i) {
		m, ok := v.(al.Inputs)[i["key"].(string)].(int64)
		if !ok || m > 0 && n > math.MaxInt64-m || m < 0 && n < math.MinInt64-m {
			return bad()
		}
		n += m
	}
	return n, nil
}

func join(i al.Inputs) (any, error) {
	k := i["key"].(string)
	b := i["right"].([]any)
	idx, e := index(b, k, "error")
	if e != nil {
		return nil, e
	}
	ks, e := keys(rows(i), k)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for j, v := range ks {
		if pos, ok := idx[v]; ok {
			out = append(out, al.Inputs{"left": rows(i)[j], "right": b[pos]})
		}
	}
	return out, nil
}

func jsonLines(i al.Inputs) (any, error) {
	out := []any{}
	for line := range strings.SplitSeq(i["text"].(string), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) > 65536 || len(out) >= 50000 {
			return nil, al.Reject(al.Limit)
		}
		v, e := al.Decode([]byte(line))
		if e != nil || !al.Matches(al.Object, v) || len(v.(al.Inputs)) > 256 {
			return bad()
		}
		out = append(out, v)
	}
	return out, nil
}

func parseCSV(i al.Inputs) (any, error) {
	src := i["text"].(string)
	for line := range strings.SplitSeq(src, "\n") {
		if len(line) > 65536 {
			return nil, al.Reject(al.Limit)
		}
	}
	r := csv.NewReader(strings.NewReader(src))
	keys, e := r.Read()
	if e != nil || len(keys) > 256 {
		return bad()
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] || len(k) > 128 {
			return bad()
		}
		seen[k] = true
	}
	a := []any{}
	size := 0
	for {
		row, e := r.Read()
		if e == io.EOF {
			return a, nil
		}
		if e != nil {
			return bad()
		}
		o := al.Inputs{}
		for j, v := range row {
			size += len(keys[j]) + len(v) + 6
			if len(v) > 65536 || size > al.MaxBytes {
				return nil, al.Reject(al.Limit)
			}
			o[keys[j]] = v
		}
		a = append(a, o)
	}
}

func safeCell(s string) string {
	t := strings.TrimLeft(s, " \t\r\n")
	if t != "" && strings.ContainsRune("=+-@", rune(t[0])) || strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") || strings.HasPrefix(s, "\n") {
		return "'" + s
	}
	return s
}

func exportCSV(i al.Inputs) (any, error) {
	cols := i["columns"].([]any)
	if len(cols) < 1 || len(cols) > 256 {
		return bad()
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	line := make([]string, len(cols))
	for j, c := range cols {
		k, ok := c.(string)
		if !ok || len(k) > 128 {
			return bad()
		}
		line[j] = safeCell(k)
	}
	w.Write(line)
	for _, x := range rows(i) {
		for j, c := range cols {
			v, ok := x.(al.Inputs)[c.(string)].(string)
			if !ok || len(v) > 65536 {
				return bad()
			}
			line[j] = safeCell(v)
		}
		w.Write(line)
		if b.Len() > al.MaxBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	w.Flush()
	return b.String(), w.Error()
}

func window(i al.Inputs) (any, error) {
	end, d := i["end"].(int64), i["seconds"].(int64)
	if d <= 0 || end < math.MinInt64+d {
		return bad()
	}
	a := []any{}
	for _, x := range rows(i) {
		o := x.(al.Inputs)
		ts, ok := o["at"].(int64)
		received, r := o["received"].(int64)
		if !ok || !r {
			return bad()
		}
		if ts > end-d && ts <= end && received <= end {
			a = append(a, x)
		}
	}
	return a, nil
}

func changes(i al.Inputs) (any, error) {
	a := []any{}
	prev := ""
	for j, x := range rows(i) {
		v, ok := x.(al.Inputs)[i["field"].(string)].(string)
		if !ok {
			return bad()
		}
		if j > 0 && v != prev {
			a = append(a, al.Inputs{"from": prev, "to": v})
		}
		prev = v
		if v == i["terminal"] {
			break
		}
	}
	return a, nil
}

func alerts(i al.Inputs) (any, error) {
	a := []any{}
	n := i["limit"].(int64)
	if n < 1 {
		return bad()
	}
	counts := map[string]int64{}
	for _, x := range rows(i) {
		v, ok := x.(al.Inputs)[i["field"].(string)].(string)
		if !ok {
			return bad()
		}
		counts[v]++
		if counts[v] == n {
			a = append(a, al.Inputs{"key": v, "count": n})
		}
	}
	return a, nil
}
