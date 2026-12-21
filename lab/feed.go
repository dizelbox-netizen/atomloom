package lab

import (
	"context"
	"slices"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
	"golang.org/x/net/html"
)

func (o Options) Formula(repaired bool) al.Formula {
	f := al.New("feed", al.Ports{"html": al.String, "seen": al.Array})
	key := "feed.select@1.0.0"
	if repaired {
		key = "feed.current@2.0.0"
	}
	f.Outputs["result"] = f.Add("select", key, al.Args{"html": al.Ref("inputs.html"), "seen": al.Ref("inputs.seen"), "options": al.Value(o)})
	return f
}

func Catalog() al.Snapshot {
	var r al.Registry
	for _, repair := range []bool{false, true} {
		name, version := "feed.select", "1.0.0"
		if repair {
			name, version = "feed.current", "2.0.0"
		}
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: version, Inputs: al.Ports{"html": al.String, "seen": al.Array, "options": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) {
			var opts Options
			v := i["options"].([]any)
			if len(v) != len(opts) {
				return nil, al.Reject(al.Invalid)
			}
			for j, x := range v {
				n, ok := x.(int64)
				if !ok || n < 0 || n >= int64(bounds[j]) {
					return nil, al.Reject(al.Invalid)
				}
				opts[j] = int(n)
			}
			return extract(i, opts, repair), nil
		}})
		if e != nil {
			panic(e)
		}
	}
	return r.Snapshot()
}

func normalize(x string) string { return strings.ToLower(strings.TrimSpace(x)) }
func extract(in al.Inputs, o Options, repair bool) al.Inputs {
	review := al.Inputs{"decision": "review"}
	root, e := webdata.Parse(in["html"].(string))
	if e != nil {
		return review
	}
	var section *html.Node
	count := 0
	attr := webdata.Attr
	webdata.Walk(root, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "section" && attr(n, "id") == "feed" {
			section = n
			count++
		}
	})
	if repair && (count != 1 || attr(section, "data-view") != "current") {
		return review
	}
	if o[4] > 0 && (count != 1 || attr(section, "data-complete") != "yes") {
		return review
	}
	rows := []*html.Node{}
	scope := root
	if o[0] >= 2 || repair {
		scope = section
	}
	webdata.Walk(scope, func(n *html.Node) {
		if n.Type != html.ElementNode || n == section {
			return
		}
		if repair {
			if n.Data == "article" {
				rows = append(rows, n)
			}
			return
		}
		hasID := false
		for _, a := range n.Attr {
			if a.Key == "data-id" {
				hasID = true
			}
		}
		if o[0] == 0 && slices.Contains(strings.Fields(attr(n, "class")), "ticket") || o[0] > 0 && hasID && (o[0] != 2 || n.Parent == section) {
			rows = append(rows, n)
		}
	})
	if o[4] > 0 || repair {
		n, e := strconv.Atoi(attr(section, "data-count"))
		if e != nil || n != len(rows) || attr(section, "data-complete") != "yes" {
			return review
		}
	}
	seen := map[string]bool{}
	for _, id := range in["seen"].([]any) {
		s, ok := id.(string)
		if !ok {
			return review
		}
		seen[s] = true
	}
	ids := []string{}
	known := map[string][2]string{}
	for _, row := range rows {
		id, svc, status := attr(row, "data-id"), attr(row, "data-service"), attr(row, "data-status")
		service, state := normalize(svc), normalize(status)
		active := state == "open" || state == "investigating" || state == "active"
		if o[4] == 2 || repair {
			if strings.TrimSpace(id) == "" || service == "" || !active && state != "closed" && state != "resolved" {
				return review
			}
			pair := [2]string{service, state}
			if last, ok := known[id]; ok && last != pair {
				return review
			}
			known[id] = pair
		}
		match := []bool{strings.Contains(svc, "HELP"), svc == "HELP", service == "help"}[o[1]]
		opened := []bool{status != "closed", status == "open" || status == "investigating", active}[o[2]]
		if match && opened && (o[3] == 0 || !seen[id]) {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	slices.Sort(ids)
	return al.Inputs{"decision": "ok", "ids": ids}
}
