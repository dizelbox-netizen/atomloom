package main

import (
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func atomSearch(s al.Snapshot, args []string) (any, error) {
	q := al.AtomQuery{Inputs: al.Ports{}, PureOnly: true}
	seen := map[string]bool{}
	if len(args)%2 != 0 || len(args) > 40 {
		return nil, al.Reject(al.Invalid)
	}
	for i := 0; i < len(args); i += 2 {
		f, v := args[i], args[i+1]
		if v == "" || strings.HasPrefix(v, "--") || (f != "--input" && seen[f]) {
			return nil, al.Reject(al.Invalid)
		}
		seen[f] = true
		switch f {
		case "--text":
			q.Text = v
		case "--input":
			name, kind, ok := strings.Cut(v, ":")
			if !ok || kind == "" || q.Inputs[name] != "" {
				return nil, al.Reject(al.Invalid)
			}
			q.Inputs[name] = al.Kind(kind)
		case "--output":
			q.Output = al.Kind(v)
		case "--after":
			q.After = v
		case "--limit":
			n, e := strconv.Atoi(v)
			if e != nil || n < 1 || strconv.Itoa(n) != v {
				return nil, al.Reject(al.Invalid)
			}
			q.Limit = n
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return s.Search(q)
}
