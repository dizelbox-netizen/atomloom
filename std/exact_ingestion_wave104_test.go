package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestIngestionWave104Example(t *testing.T) {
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
	d := read("../examples/ingestion-wave104/input.json")
	want := read("../examples/ingestion-wave104/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"compat", i104Compatibility, []string{"old", "new"}},
		{"migrate", i104Migrate, []string{"writer", "reader", "rows"}},
		{"bag", i104BagApply, []string{"base", "delta"}},
		{"inner", i104Inner, []string{"left", "left_delta", "right", "right_delta", "left_key", "right_key"}},
		{"outer", i104Outer, []string{"left", "left_delta", "right", "right_delta", "left_key", "right_key"}},
		{"group", i104Group, []string{"base", "delta", "group_field", "value_field"}},
		{"distinct", i104Distinct, []string{"base", "delta", "fields"}},
		{"top", i104Top, []string{"base", "delta", "score_field", "k"}},
		{"barrier", i104Barrier, []string{"frontiers", "transactions", "batches"}},
		{"cdc", i104CDC, []string{"base", "transactions"}},
		{"lineage", i104Lineage, []string{"nodes", "sources", "edges"}},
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
func TestIngestionWave104Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{i104Compatibility, `{"old":[{"id":1,"name":"a","kind":"int64","required":true,"nullable":false,"has_default":false,"default":null},{"id":1,"name":"b","kind":"int64","required":true,"nullable":false,"has_default":false,"default":null}],"new":[]}`, al.Invalid},
		{i104Migrate, `{"writer":[{"id":1,"name":"a","kind":"int64","required":true,"nullable":false,"has_default":false,"default":null}],"reader":[{"id":1,"name":"a","kind":"bool","required":true,"nullable":false,"has_default":false,"default":null}],"rows":[]}`, al.Conflict},
		{i104BagApply, `{"base":[],"delta":[{"row":{"id":"a","key":1,"value":3},"count":-1}]}`, al.Conflict},
		{i104Inner, `{"left":[{"row":{"id":"a","key":1,"value":3},"count":2},{"row":{"id":"b","key":1,"value":9},"count":1},{"row":{"id":"c","key":2,"value":1},"count":1}],"left_delta":[{"row":{"id":"a","key":1,"value":3},"count":-2},{"row":{"id":"d","key":2,"value":7},"count":2}],"right":[{"row":{"key":1,"name":"one"},"count":2}],"right_delta":[{"row":{"key":1,"name":"one"},"count":-2},{"row":{"key":2,"name":"two"},"count":3}],"left_key":"missing","right_key":"key"}`, al.Invalid},
		{i104Outer, `{"left":[{"row":{"id":"a","key":1,"value":3},"count":2},{"row":{"id":"b","key":1,"value":9},"count":1},{"row":{"id":"c","key":2,"value":1},"count":1}],"left_delta":[{"row":{"id":"a","key":1,"value":3},"count":-2},{"row":{"id":"d","key":2,"value":7},"count":2}],"right":[{"row":{"key":1,"name":"one"},"count":2}],"right_delta":[{"row":{"key":1,"name":"one"},"count":-3}],"left_key":"key","right_key":"key"}`, al.Conflict},
		{i104Group, `{"base":[{"row":{"key":1,"value":true},"count":1}],"delta":[],"group_field":"key","value_field":"value"}`, al.Invalid},
		{i104Distinct, `{"base":[{"row":{"id":"a","key":1,"value":3},"count":2},{"row":{"id":"b","key":1,"value":9},"count":1},{"row":{"id":"c","key":2,"value":1},"count":1}],"delta":[],"fields":["key","key"]}`, al.Invalid},
		{i104Top, `{"base":[{"row":{"id":"a","key":1,"value":3},"count":2},{"row":{"id":"b","key":1,"value":9},"count":1},{"row":{"id":"c","key":2,"value":1},"count":1}],"delta":[],"score_field":"value","k":-1}`, al.Invalid},
		{i104Barrier, `{"frontiers":[{"partition":"a","start":0,"end":1}],"transactions":[{"tx":"t","partitions":["a"],"committed":true}],"batches":[{"tx":"t","partition":"b","start":0,"end":1,"committed":true}]}`, al.Invalid},
		{i104CDC, `{"base":[],"transactions":[{"tx":"t","events":[{"id":"a","before":null,"after":{"version":2,"value":{}}}]}]}`, al.Conflict},
		{i104Lineage, `{"nodes":["a","b"],"sources":[],"edges":[{"from":"a","to":"b","numerator":1,"denominator":1},{"from":"b","to":"a","numerator":1,"denominator":1}]}`, al.Conflict},
		{i104BagApply, `{"base":[{"row":{"a":1},"count":1000000}],"delta":[{"row":{"a":1},"count":1}]}`, al.Limit},
		{i104BagApply, `{"base":[{"row":{"a":1},"count":1000000}],"delta":[{"row":{"b":1},"count":-1},{"row":{"a":1},"count":1}]}`, al.Limit},
		{i104Lineage, `{"nodes":["a","b","c"],"sources":[{"node":"a","amount":1}],"edges":[{"from":"a","to":"b","numerator":2,"denominator":3},{"from":"a","to":"c","numerator":2,"denominator":3}]}`, al.Conflict},
		{i104CDC, `{"base":[{"id":"x","version":9223372036854775807,"value":{}}],"transactions":[{"tx":"t","events":[{"id":"x","before":{"version":9223372036854775807,"value":{}},"after":{"version":1,"value":{}}}]}]}`, al.Conflict},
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
