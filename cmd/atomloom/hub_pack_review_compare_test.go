package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

func TestHubPackReviewCompareStrictCanonical(t *testing.T) {
	const id = "local.review@1.0.0"
	a, b := "local.a@1.0.0", "local.b@1.0.0"
	pin := func(s string) string { return strings.Repeat(s, 64) }
	makeReceipt := func() hubPackReviewReceipt {
		return hubPackReviewReceipt{Schema: 1, Target: hubPackReviewTarget{ID: id, SHA256: pin("1"), Requires: []string{a, b}},
			Dependencies: []packs.PackDependencies{{Pack: a, ManifestSHA256: pin("2"), Requires: []string{}}, {Pack: b, ManifestSHA256: pin("3"), Requires: []string{}}},
			Operations: []hubPackReviewOperation{
				{Key: "local.review.a@1.0.0", PlanSHA256: pin("4"), Inputs: al.Ports{}, Outputs: al.Ports{"v": al.Int}},
				{Key: "local.review.b@1.0.0", PlanSHA256: pin("5"), Inputs: al.Ports{"v": al.String}, Outputs: al.Ports{"v": al.String}},
			}}
	}
	marshal := func(x hubPackReviewReceipt) []byte {
		t.Helper()
		raw, e := json.Marshal(x)
		if e != nil {
			t.Fatal(e)
		}
		return append(raw, '\n')
	}
	good := marshal(makeReceipt())
	if _, e := decodeHubReviewForCompare(good); e != nil {
		t.Fatal(e)
	}
	for _, body := range [][]byte{
		bytes.TrimSuffix(good, []byte("\n")),
		append([]byte(" "), good...),
		bytes.Replace(good, []byte(`"schema":1`), []byte(`"schema":1,"schema":1`), 1),
		bytes.Replace(good, []byte(`"schema":1`), []byte(`"schema":1,"secret":"no"`), 1),
	} {
		if _, e := decodeHubReviewForCompare(body); !al.Is(e, al.Invalid) {
			t.Fatal(e)
		}
	}
	for name, change := range map[string]func(*hubPackReviewReceipt){
		"independent lexical tie swapped": func(r *hubPackReviewReceipt) {
			r.Dependencies[0], r.Dependencies[1] = r.Dependencies[1], r.Dependencies[0]
		},
		"unreachable dependency": func(r *hubPackReviewReceipt) { r.Target.Requires = []string{a} },
		"cycle": func(r *hubPackReviewReceipt) {
			r.Dependencies[0].Requires = []string{b}
			r.Dependencies[1].Requires = []string{a}
		},
		"undeclared dependency":     func(r *hubPackReviewReceipt) { r.Dependencies[0].Requires = []string{"local.unknown@1.0.0"} },
		"duplicate pin":             func(r *hubPackReviewReceipt) { r.Dependencies[0].ManifestSHA256 = r.Target.SHA256 },
		"unsorted rules":            func(r *hubPackReviewReceipt) { r.Target.Requires = []string{b, a} },
		"cross namespace operation": func(r *hubPackReviewReceipt) { r.Operations[0].Key = "local.unrelated.a@1.0.0" },
		"unsorted operations":       func(r *hubPackReviewReceipt) { r.Operations[0], r.Operations[1] = r.Operations[1], r.Operations[0] },
		"incorrect port type":       func(r *hubPackReviewReceipt) { r.Operations[0].Outputs["v"] = "double" },
		"null ports":                func(r *hubPackReviewReceipt) { r.Operations[0].Inputs = nil },
	} {
		t.Run(name, func(t *testing.T) {
			x := makeReceipt()
			change(&x)
			if _, e := decodeHubReviewForCompare(marshal(x)); !al.Is(e, al.Invalid) {
				t.Fatal(e)
			}
		})
	}
}
