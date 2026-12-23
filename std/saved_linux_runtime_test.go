package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"strings"
	"testing"
)

func TestSavedLinuxRuntime(t *testing.T) {
	read := func(file string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/saved-linux-runtime-measurements/" + file)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	sample, want := read("input.json"), read("expected.json")
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for name, key := range map[string]string{"pages": "statm_pages", "uptime": "uptime_ticks", "network": "net_dev", "disks": "diskstats", "cpu": "cpu_stat", "memory": "memory_stat_bytes"} {
		t.Run(key, func(t *testing.T) {
			run := func(s any) (any, error) {
				return c.Invoke(t.Context(), "linux.decode_saved_"+key+"@1.0.0", al.Inputs{"text": s}, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			v, e := run(sample[name])
			a, ae := json.Marshal(v)
			b, be := json.Marshal(want[name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			if v, e := run(sample[name].(string) + "\nmalformed"); v != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("late invalid: %v %v", v, e)
			}
			if v, e := run(strings.Repeat("x", (64<<10)+1)); v != nil || !al.Is(e, al.Limit) {
				t.Fatalf("limit: %v %v", v, e)
			}
		})
	}
}
