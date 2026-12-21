package std_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func load() (*al.Plan, al.Inputs) {
	dir := "../examples/new-open-items/"
	b, _ := os.ReadFile(dir + "flow.loom.json")
	f, e := al.Parse(b)
	if e != nil {
		panic(e)
	}
	p, e := al.Compile(std.Registry().Snapshot(), f)
	if e != nil {
		panic(e)
	}
	b, _ = os.ReadFile(dir + "input.json")
	v, _ := al.Decode(b)
	return p, v.(al.Inputs)
}

func Example() {
	p, i := load()
	out, e := p.Run(context.Background(), i)
	if e != nil {
		panic(e)
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
	// Output: {"count":2,"items":[{"id":"C","status":"open"},{"id":"B","status":"open"}]}
}

func TestInputs(t *testing.T) {
	p, i := load()
	i["now"] = i["before"]
	for range 2 {
		v, e := p.Run(context.Background(), i)
		if e != nil || v["count"] != int64(0) || len(v["items"].([]any)) > 0 {
			t.Fatal(v, e)
		}
	}
	for _, bad := range []any{nil, 1, []any{al.Inputs{}}, []any{al.Inputs{"status": true}}, []any{al.Inputs{"status": "open", "id": "x"}, al.Inputs{"status": "open", "id": "x"}}} {
		i["now"] = bad
		if _, e := p.Run(context.Background(), i); e == nil {
			t.Fatal(bad)
		}
	}
}
