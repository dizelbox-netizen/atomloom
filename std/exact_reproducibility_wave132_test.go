package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestReproducibilityWave132Example(t *testing.T) {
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
	d := read("../examples/reproducibility-wave132/input.json")
	want := read("../examples/reproducibility-wave132/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"bases", r132Bases, []string{"parents", "heads"}},
		{"fingerprint", r132Fingerprint, []string{"artifacts"}},
		{"receipts", r132Receipts, []string{"receipts"}},
		{"frontier", r132Frontier, []string{"parents", "left", "right"}},
		{"replica", r132Replica, []string{"contents", "stores", "existing"}},
		{"cuts", r132Cuts, []string{"recipes", "sources", "target"}},
		{"migration", r132Migration, []string{"sizes", "edges", "source", "target"}},
		{"polynomial", r132Polynomial, []string{"variables", "nodes"}},
		{"leakage", r132Leakage, []string{"parents", "left", "right", "exempt_sources"}},
		{"merkle", r132Merkle, []string{"old_count", "new_count", "old_root", "new_root", "old_frontier", "suffix"}},
		{"retention", r132Retention, []string{"parents", "digests", "roots"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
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
			b, e := json.Marshal(want[c.name])
			if e != nil {
				t.Fatal(e)
			}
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
func TestReproducibilityWave132Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{r132Bases, `{"parents":false,"heads":[4,5]}`, al.Invalid},
		{r132Fingerprint, `{"artifacts":false}`, al.Invalid},
		{r132Receipts, `{"receipts":false}`, al.Invalid},
		{r132Frontier, `{"parents":false,"left":[{"pin":"5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9","output":"4a44dc15364204a80fe80e9039455cc1608281820fe2b24f1e5233ade6af1dd5"},{"pin":"6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b","output":"4fc82b26aecb47d2868c4efbe3581732a3e7cbcc6c2efb32062c08170a05eeb8"},{"pin":"d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35","output":"6b51d431df5d7f141cbececcf79edf3dd861c3b4069f0b11661a3eefacbba918"},{"pin":"4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce","output":"3fdba35f04dc8c462986c992bcf875546257113072a909c162f7e470e581e278"}],"right":[{"pin":"5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9","output":"f5ca38f748a1d6eaf726b8a42fb575c3c71f1864a8143301782de13da2d9202b"},{"pin":"6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b","output":"4fc82b26aecb47d2868c4efbe3581732a3e7cbcc6c2efb32062c08170a05eeb8"},{"pin":"785f3ec7eb32f30b90cd0fcf3657d388b5ff4297f2f9716ff66e9b69c05ddd09","output":"6b51d431df5d7f141cbececcf79edf3dd861c3b4069f0b11661a3eefacbba918"},{"pin":"4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce","output":null}]}`, al.Invalid},
		{r132Replica, `{"contents":false,"stores":[{"domain":0,"capacity":5,"write_cost":1},{"domain":1,"capacity":3,"write_cost":3},{"domain":2,"capacity":4,"write_cost":2}],"existing":[{"content":0,"store":0},{"content":1,"store":0}]}`, al.Invalid},
		{r132Cuts, `{"recipes":false,"sources":[0,1,2],"target":4}`, al.Invalid},
		{r132Migration, `{"sizes":false,"edges":[{"from":0,"to":1,"map":[0,1]},{"from":1,"to":3,"map":[1,0]},{"from":0,"to":2,"map":[1,0]},{"from":2,"to":3,"map":[1,null]}],"source":0,"target":3}`, al.Invalid},
		{r132Polynomial, `{"variables":false,"nodes":[{"variable":0},{"variable":1},{"sum":[0,1]},{"product":[2,2]},{"sum":[3,0]}]}`, al.Invalid},
		{r132Leakage, `{"parents":false,"left":[4],"right":[5],"exempt_sources":[1]}`, al.Invalid},
		{r132Merkle, `{"old_count":false,"new_count":11,"old_root":"b6748f6ed7a99de7da84fd97e1a3bac6fab8999f4a43695cab9528a2de431147","new_root":"65b07199c8192c9a287a06327b03fd799c694b9953aae4fc19c968a1700cf0d5","old_frontier":["9f4a3fc20d4162dc37d4e23d907848731a76043ffff6d69288bf1abfbcff478e","11e1f558223f4c71b6be1cecfd1f0de87146d2594877c27b29ec519f9040213c"],"suffix":["53304f5e3fd4bcd20b39abdef2fe118031cc5ae8217bcea008dea7e27869348a","f384a00ff1483ad123c05cb5035c9bfa46a2d925548a5fa36acf1776c9b0f448","083f26cb62e982bf2dee404ad94736c02b0fe4ec2fc3d3281f4c0f410d740462","5c889ef4c9cafba7f5124ffda20294a2d7b85bddeb60f899a2acd6f7c5e466a3"]}`, al.Invalid},
		{r132Retention, `{"parents":false,"digests":["5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9","6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b","d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35","d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35","4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a","ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d"],"roots":[{"node":4,"start":-5,"end":10},{"node":5,"start":10,"end":20},{"node":0,"start":30,"end":40}]}`, al.Invalid},
		{r132Bases, `{"parents":[[4],[],[0,1],[0,1],[2,3],[2,3]],"heads":[4,5]}`, al.Invalid},
		{r132Fingerprint, `{"artifacts":[{"digest":"5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9","inputs":[]},{"digest":"GGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGGG","inputs":[{"role":"left","artifact":0}]},{"digest":"d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35","inputs":[{"role":"b","artifact":1},{"role":"a","artifact":0}]}]}`, al.Invalid},
		{r132Replica, `{"contents":[{"size":2,"required_domains":2},{"size":3,"required_domains":2}],"stores":[{"domain":0,"capacity":5,"write_cost":1},{"domain":1,"capacity":3,"write_cost":3},{"domain":2,"capacity":4,"write_cost":2}],"existing":[{"content":0,"store":0},{"content":1,"store":0},{"content":0,"store":0}]}`, al.Invalid},
		{r132Migration, `{"sizes":[2,2,2,2],"edges":[{"from":0,"to":1,"map":[0,1]},{"from":1,"to":3,"map":[1,0]},{"from":0,"to":2,"map":[1,0]},{"from":2,"to":3,"map":[1,null]},{"from":3,"to":0,"map":[0,1]}],"source":0,"target":3}`, al.Invalid},
		{r132Merkle, `{"old_count":5,"new_count":11,"old_root":"b6748f6ed7a99de7da84fd97e1a3bac6fab8999f4a43695cab9528a2de431147","new_root":"65b07199c8192c9a287a06327b03fd799c694b9953aae4fc19c968a1700cf0d5","old_frontier":["9f4a3fc20d4162dc37d4e23d907848731a76043ffff6d69288bf1abfbcff478e","11e1f558223f4c71b6be1cecfd1f0de87146d2594877c27b29ec519f9040213c"],"suffix":[]}`, al.Invalid},
		{r132Retention, `{"parents":[[],[],[0,1],[0,1],[2,3],[2,3]],"digests":["5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9","6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b","d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35","d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35","4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a","ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d"],"roots":[{"node":4,"start":-5,"end":-6},{"node":5,"start":10,"end":20},{"node":0,"start":30,"end":40}]}`, al.Invalid},
		{r132Replica, `{"contents":[{"size":1000001,"required_domains":2},{"size":3,"required_domains":2}],"stores":[{"domain":0,"capacity":5,"write_cost":1},{"domain":1,"capacity":3,"write_cost":3},{"domain":2,"capacity":4,"write_cost":2}],"existing":[{"content":0,"store":0},{"content":1,"store":0}]}`, al.Limit},
		{r132Polynomial, `{"variables":9,"nodes":[{"variable":0},{"variable":1},{"sum":[0,1]},{"product":[2,2]},{"sum":[3,0]}]}`, al.Limit},
		{r132Merkle, `{"old_count":5,"new_count":1000000001,"old_root":"b6748f6ed7a99de7da84fd97e1a3bac6fab8999f4a43695cab9528a2de431147","new_root":"65b07199c8192c9a287a06327b03fd799c694b9953aae4fc19c968a1700cf0d5","old_frontier":["9f4a3fc20d4162dc37d4e23d907848731a76043ffff6d69288bf1abfbcff478e","11e1f558223f4c71b6be1cecfd1f0de87146d2594877c27b29ec519f9040213c"],"suffix":["53304f5e3fd4bcd20b39abdef2fe118031cc5ae8217bcea008dea7e27869348a","f384a00ff1483ad123c05cb5035c9bfa46a2d925548a5fa36acf1776c9b0f448","083f26cb62e982bf2dee404ad94736c02b0fe4ec2fc3d3281f4c0f410d740462","5c889ef4c9cafba7f5124ffda20294a2d7b85bddeb60f899a2acd6f7c5e466a3"]}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s: result=%v got %v want %v", c.raw, got, e, c.code)
		}
	}
}
