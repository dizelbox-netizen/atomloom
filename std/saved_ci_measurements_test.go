package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSavedCIMeasurements(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/saved-ci-measurements/" + name)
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
	for name, key := range map[string]string{"ctest": "test.decode_saved_ctest_progress", "libtest": "test.decode_saved_libtest_rows", "eslint": "build.decode_saved_eslint_compact", "mypy": "build.decode_saved_mypy_summary", "coverage": "build.decode_saved_lcov_lines", "container": "logs.decode_saved_docker_json_metadata"} {
		t.Run(key, func(t *testing.T) {
			run := func(text string) (any, error) {
				return c.Invoke(t.Context(), key+"@1.0.0", al.Inputs{"text": text}, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			v, e := run(sample[name].(string))
			a, ae := json.Marshal(v)
			b, be := json.Marshal(want[name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			if v, e := run(sample[name].(string) + "\n\x00"); v != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("bad input accepted: %v %v", v, e)
			}
		})
	}
}
