package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestPolicyWave117Example(t *testing.T) {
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
	d := read("../examples/policy-wave117/input.json")
	want := read("../examples/policy-wave117/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"shadow", y117Shadow, []string{"cases", "rules", "default"}},
		{"diff", y117Diff, []string{"cases", "before", "after", "before_default", "after_default"}},
		{"priority", y117Priority, []string{"cases", "rules", "default"}},
		{"equivalent", y117Equivalent, []string{"cases", "rules", "default"}},
		{"override", y117Override, []string{"cases", "overrides"}},
		{"roles", y117Roles, []string{"roles", "subjects", "conflicts"}},
		{"review", y117Review, []string{"slots", "evidence", "conflicts"}},
		{"approval", y117Approval, []string{"approvals", "revocations", "requests"}},
		{"budget", y117Budget, []string{"budget", "events", "horizon"}},
		{"delegation", y117Delegation, []string{"grants"}},
		{"obligation", y117Obligation, []string{"cases", "obligations"}},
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
func TestPolicyWave117Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{y117Shadow, `{"cases":[{"id":"a","values":["x","1"]},{"id":"b","values":["x","2"]},{"id":"c","values":["y","1"]},{"id":"d","values":["y","2"]}],"rules":[{"when":[null],"decision":"accept"}],"default":"reject"}`, al.Invalid},
		{y117Diff, `{"cases":[{"id":"a","values":["x","1"]},{"id":"b","values":["x","2"]},{"id":"c","values":["y","1"]},{"id":"d","values":["y","2"]}],"before":[{"when":[["x"],["1"]],"decision":"accept"},{"when":[["x"],["2"]],"decision":"review"},{"when":[["x"],null],"decision":"reject"},{"when":[["z"],null],"decision":"accept"}],"after":[{"when":[["x"],null],"decision":"review"}],"before_default":"other","after_default":"reject"}`, al.Invalid},
		{y117Priority, `{"cases":[{"id":"a","values":["x","1"]},{"id":"b","values":["x","2"]},{"id":"c","values":["y","1"]},{"id":"d","values":["y","2"]}],"rules":[{"when":[null,null],"decision":"other","priority":0}],"default":"reject"}`, al.Invalid},
		{y117Equivalent, `{"cases":[{"id":"a","values":["x","1"]},{"id":"b","values":["x","2"]},{"id":"c","values":["y","1"]},{"id":"d","values":["y","2"]}],"rules":[{"when":[["x"],["1"]],"decision":"accept"},{"when":[["x"],["2"]],"decision":"review"},{"when":[["x"],null],"decision":"reject"},{"when":[["z"],null],"decision":"accept"}],"default":"other"}`, al.Invalid},
		{y117Override, `{"cases":[{"id":"a","values":["x","1"],"baseline":"accept","requirement":"prohibited"},{"id":"b","values":["x","2"],"baseline":"accept","requirement":"preserve"},{"id":"c","values":["y","1"],"baseline":"review","requirement":"prohibited"}],"overrides":[{"when":[null],"cost":1}]}`, al.Invalid},
		{y117Roles, `{"roles":[{"id":"a","parents":["a"],"capabilities":[]}],"subjects":[{"id":"a","roles":["edit","review"]},{"id":"b","roles":["base"]}],"conflicts":[{"left":"approve","right":"write"}]}`, al.Invalid},
		{y117Review, `{"slots":[{"id":"one","eligible":["a","b"]},{"id":"two","eligible":["b","c"]},{"id":"three","eligible":["a","c"]}],"evidence":["c","b","a"],"conflicts":[{"left":"a","right":"unknown"}]}`, al.Invalid},
		{y117Approval, `{"approvals":[{"subject":"s","action":"a","scope":"scope","request":"req","id":"x","issued":0,"expires":5},{"subject":"s","action":"a","scope":"scope","request":"other","id":"y","issued":0,"expires":9}],"revocations":[{"approval":"x","tick":-1}],"requests":[{"subject":"s","action":"a","scope":"scope","request":"req","tick":-1},{"subject":"s","action":"a","scope":"scope","request":"req","tick":2},{"subject":"s","action":"a","scope":"scope","request":"req","tick":3},{"subject":"s","action":"a","scope":"scope","request":"req","tick":6}]}`, al.Invalid},
		{y117Budget, `{"budget":[5,4],"events":[{"tick":0,"kind":"reserve","id":"x","amounts":[0,0],"expires":2}],"horizon":5}`, al.Invalid},
		{y117Delegation, `{"grants":[{"id":"a","parent":"a","actions":[],"resources":[],"from":0,"to":1}]}`, al.Invalid},
		{y117Obligation, `{"cases":[{"id":"x","decision":"accept","facts":[{"key":"a","value":true},{"key":"b","value":null}]},{"id":"y","decision":"accept","facts":[{"key":"a","value":false},{"key":"b","value":true}]},{"id":"z","decision":"review","facts":[]}],"obligations":[{"decision":"accept","required":["x"],"prohibited":["x"]}]}`, al.Conflict},
		{y117Budget, `{"budget":[1],"events":[],"horizon":1000001}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.fn(t.Context(), v.(al.Inputs)); al.CodeOf(e) != c.code {
			t.Fatalf("%s: got %v expected %v", c.raw, e, c.code)
		}
	}
}
