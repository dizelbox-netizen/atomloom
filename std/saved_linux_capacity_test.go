package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSavedLinuxCapacity(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/saved-linux-capacity-measurements/" + name)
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
	for name, key := range map[string]string{"limits": "proc_limits", "memory": "smaps_rollup", "scheduler": "schedstat", "files": "file_nr", "storage": "df_posix_kib", "pids": "cgroup_pids"} {
		t.Run(key, func(t *testing.T) {
			in := al.Inputs{"text": sample[name]}
			if name == "pids" {
				in = al.Inputs{"current": sample["current"], "maximum": sample["maximum"], "events": sample["events"]}
			}
			run := func() (any, error) {
				return c.Invoke(t.Context(), "linux.decode_saved_"+key+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			v, e := run()
			a, ae := json.Marshal(v)
			b, be := json.Marshal(want[name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			if name == "pids" {
				in["maximum"] = "\x00"
			} else {
				in["text"] = sample[name].(string) + "\n\x00"
			}
			if v, e := run(); v != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("bad input accepted: %v %v", v, e)
			}
		})
	}
}
