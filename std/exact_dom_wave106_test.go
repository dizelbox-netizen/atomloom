package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestDOMWave106Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/dom-wave106/input.json")
	want := read("../examples/dom-wave106/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"bind", d106Bind, []string{"nodes", "owners", "candidates"}},
		{"repeat", d106Repeated, []string{"nodes"}},
		{"predicates", d106Conjunction, []string{"nodes", "positive", "negative", "predicates"}},
		{"address", d106Address, []string{"nodes", "target", "anchor_attribute"}},
		{"changes", d106Changes, []string{"before", "after", "identity_attribute"}},
		{"cardinality", d106Cardinality, []string{"owners", "bindings", "rules"}},
		{"choice", d106ImageChoice, []string{"candidates", "slot_width", "dpr_milli"}},
		{"image_audit", d106ImageAudit, []string{"observations"}},
		{"pages", d106Pages, []string{"start", "pages"}},
		{"headers", d106Headers, []string{"before", "after", "rows"}},
		{"text", d106Text, []string{"runs"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				if c.name == "cardinality" && k == "bindings" {
					in[k] = want["bind"].(al.Inputs)["bindings"]
				} else {
					in[k] = d[c.name+"_"+k]
				}
			}
			before, _ := json.Marshal(in)
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, _ := json.Marshal(want[c.name])
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestDOMWave106Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{d106Bind, `{"nodes":[{"parent":-1,"tag":"main","attributes":{"id":"r"},"text":""},{"parent":0,"tag":"section","attributes":{"id":"a","role":"card"},"text":""},{"parent":1,"tag":"h2","attributes":{"id":"x"},"text":"Alpha"},{"parent":1,"tag":"section","attributes":{"id":"b","role":"card"},"text":""},{"parent":3,"tag":"h2","attributes":{"id":"y"},"text":"Beta"},{"parent":0,"tag":"section","attributes":{"id":"c","role":"card"},"text":""},{"parent":5,"tag":"h2","attributes":{"id":"z"},"text":"Gamma"},{"parent":0,"tag":"aside","attributes":{"id":"Q"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"d"},"text":""},{"parent":8,"tag":"span","attributes":{"id":"s"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"e"},"text":""},{"parent":10,"tag":"span","attributes":{"id":"t"},"text":""}],"owners":[1],"candidates":[{"node":99,"field":"title","value":"x"}]}`, al.Invalid},
		{d106Repeated, `{"nodes":[{"parent":0,"tag":"main","attributes":{"id":"r"},"text":""}]}`, al.Invalid},
		{d106Conjunction, `{"nodes":[{"parent":-1,"tag":"main","attributes":{"id":"r"},"text":""},{"parent":0,"tag":"section","attributes":{"id":"a","role":"card"},"text":""},{"parent":1,"tag":"h2","attributes":{"id":"x"},"text":"Alpha"},{"parent":1,"tag":"section","attributes":{"id":"b","role":"card"},"text":""},{"parent":3,"tag":"h2","attributes":{"id":"y"},"text":"Beta"},{"parent":0,"tag":"section","attributes":{"id":"c","role":"card"},"text":""},{"parent":5,"tag":"h2","attributes":{"id":"z"},"text":"Gamma"},{"parent":0,"tag":"aside","attributes":{"id":"Q"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"d"},"text":""},{"parent":8,"tag":"span","attributes":{"id":"s"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"e"},"text":""},{"parent":10,"tag":"span","attributes":{"id":"t"},"text":""}],"positive":[1],"negative":[1],"predicates":[]}`, al.Invalid},
		{d106Address, `{"nodes":[{"parent":-1,"tag":"main","attributes":{"id":"r"},"text":""},{"parent":0,"tag":"section","attributes":{"id":"a","role":"card"},"text":""},{"parent":1,"tag":"h2","attributes":{"id":"x"},"text":"Alpha"},{"parent":1,"tag":"section","attributes":{"id":"b","role":"card"},"text":""},{"parent":3,"tag":"h2","attributes":{"id":"y"},"text":"Beta"},{"parent":0,"tag":"section","attributes":{"id":"c","role":"card"},"text":""},{"parent":5,"tag":"h2","attributes":{"id":"z"},"text":"Gamma"},{"parent":0,"tag":"aside","attributes":{"id":"Q"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"d"},"text":""},{"parent":8,"tag":"span","attributes":{"id":"s"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"e"},"text":""},{"parent":10,"tag":"span","attributes":{"id":"t"},"text":""}],"target":99,"anchor_attribute":"id"}`, al.Invalid},
		{d106Changes, `{"before":[{"parent":-1,"tag":"main","attributes":{"id":"r"},"text":""},{"parent":0,"tag":"div","attributes":{"id":"r"},"text":""}],"after":[{"parent":-1,"tag":"main","attributes":{"id":"r"},"text":""},{"parent":0,"tag":"section","attributes":{"id":"c","role":"card"},"text":""},{"parent":1,"tag":"h2","attributes":{"id":"z"},"text":"Gamma"},{"parent":0,"tag":"section","attributes":{"id":"a","role":"updated"},"text":""},{"parent":3,"tag":"h2","attributes":{"id":"x"},"text":"Alpha!"},{"parent":0,"tag":"section","attributes":{"id":"b","role":"card"},"text":""},{"parent":5,"tag":"h2","attributes":{"id":"y"},"text":"Beta"},{"parent":0,"tag":"aside","attributes":{"id":"Q"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"e"},"text":""},{"parent":8,"tag":"span","attributes":{"id":"t"},"text":""},{"parent":7,"tag":"div","attributes":{"id":"d"},"text":""},{"parent":10,"tag":"span","attributes":{"id":"s"},"text":""},{"parent":0,"tag":"footer","attributes":{"id":"new"},"text":""}],"identity_attribute":"id"}`, al.Conflict},
		{d106Cardinality, `{"owners":[5],"bindings":[{"node":2,"field":"title","value":"Alpha","candidate":0,"owner":1,"distance":1},{"node":4,"field":"title","value":"Beta","candidate":1,"owner":3,"distance":1},{"node":6,"field":"title","value":"Beta","candidate":2,"owner":5,"distance":1},{"node":0,"field":"title","value":"Outside","candidate":3,"owner":null,"distance":null}],"rules":[{"field":"title","min":1,"max":1,"unique_across_owners":true}]}`, al.Invalid},
		{d106ImageChoice, `{"candidates":[{"url":"a","mode":"w","value":1},{"url":"b","mode":"x","value":1}],"slot_width":1,"dpr_milli":1}`, al.Invalid},
		{d106ImageAudit, `{"observations":[{"url":"a","mode":"w","value":2,"intrinsic_width":null,"intrinsic_height":4}]}`, al.Invalid},
		{d106Pages, `{"start":"a","pages":[{"id":"b","next":[],"card_ids":[]}]}`, al.Invalid},
		{d106Headers, `{"before":[["a"],["a"]],"after":[["b"]],"rows":[]}`, al.Conflict},
		{d106Text, `{"runs":[{"node":128,"text":"x","break_before":false}]}`, al.Invalid},
		{d106ImageChoice, `{"candidates":[{"url":"x","mode":"w","value":1}],"slot_width":10001,"dpr_milli":1000}`, al.Limit},
		{d106ImageAudit, `{"observations":[{"url":"x","mode":"w","value":1,"intrinsic_width":1000001,"intrinsic_height":1}]}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatal(c.raw, got, e)
		}
	}
}
