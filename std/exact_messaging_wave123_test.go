package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestMessagingWave123Example(t *testing.T) {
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
	d := read("../examples/messaging-wave123/input.json")
	want := read("../examples/messaging-wave123/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"match", m123Match, []string{"topic", "filters"}},
		{"inclusion", m123Inclusion, []string{"subset", "superset"}},
		{"retained", m123Retained, []string{"events"}},
		{"qos", m123QoS, []string{"events"}},
		{"assignment", m123Assignment, []string{"owners", "targets"}},
		{"visibility", m123Visibility, []string{"messages", "events", "visibility"}},
		{"outbox", m123Outbox, []string{"transactions", "messages", "observations"}},
		{"ack", m123Ack, []string{"partitions", "acks"}},
		{"dedup", m123Dedup, []string{"events", "ttl"}},
		{"fanout", m123Fanout, []string{"subscriptions", "topics"}},
		{"fence", m123Fence, []string{"events"}},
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
func TestMessagingWave123Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{m123Match, `{"topic":false,"filters":["site/+/temp","site/#","#","site/+","$SYS/#"]}`, al.Invalid},
		{m123Inclusion, `{"subset":false,"superset":"site/+/temp"}`, al.Invalid},
		{m123Retained, `{"events":false}`, al.Invalid},
		{m123QoS, `{"events":false}`, al.Invalid},
		{m123Assignment, `{"owners":false,"targets":[2,2,1]}`, al.Invalid},
		{m123Visibility, `{"messages":false,"visibility":3,"events":[{"at":0,"id":"a","kind":"claim","receipt":"r1"},{"at":3,"id":"a","kind":"ack","receipt":"r1"},{"at":3,"id":"a","kind":"claim","receipt":"r2"},{"at":4,"id":"a","kind":"release","receipt":"r2"},{"at":4,"id":"a","kind":"claim","receipt":"r2"},{"at":5,"id":"a","kind":"claim","receipt":"r3"},{"at":6,"id":"a","kind":"ack","receipt":"r3"}]}`, al.Invalid},
		{m123Outbox, `{"transactions":false,"messages":[{"id":"a","tx":"t","digest":"d"},{"id":"b","tx":"u","digest":"e"},{"id":"c","tx":"v","digest":"f"}],"observations":[{"id":"a","kind":"publish","digest":"d","at":1},{"id":"a","kind":"ack","digest":"d","at":2},{"id":"b","kind":"publish","digest":"e","at":2},{"id":"a","kind":"publish","digest":"d","at":2},{"id":"a","kind":"ack","digest":"d","at":3},{"id":"a","kind":"ack","digest":"d","at":4},{"id":"c","kind":"publish","digest":"f","at":4}]}`, al.Invalid},
		{m123Ack, `{"partitions":false,"acks":[{"partition":"p","offset":4},{"partition":"p","offset":2},{"partition":"p","offset":4},{"partition":"p","offset":3},{"partition":"p","offset":1},{"partition":"p","offset":5}]}`, al.Invalid},
		{m123Dedup, `{"ttl":false,"events":[{"key":"k","digest":"a","at":0},{"key":"k","digest":"a","at":1},{"key":"k","digest":"b","at":2},{"key":"k","digest":"b","at":3},{"key":"k","digest":"a","at":4}]}`, al.Invalid},
		{m123Fanout, `{"subscriptions":false,"topics":["site/x","site/y","site/x","site/x","$SYS/a"]}`, al.Invalid},
		{m123Fence, `{"events":false}`, al.Invalid},
		{m123Match, `{"topic":"a","filters":["#/x"]}`, al.Invalid},
		{m123Inclusion, `{"subset":"a/b/c/d/e/f/g/h/i","superset":"#"}`, al.Limit},
		{m123Assignment, `{"owners":[0,0],"targets":[1]}`, al.Invalid},
		{m123Visibility, `{"messages":[],"events":[],"visibility":1}`, al.Invalid},
		{m123Dedup, `{"ttl":1,"events":[{"key":"k","digest":"d","at":2},{"key":"k","digest":"d","at":1}]}`, al.Invalid},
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
