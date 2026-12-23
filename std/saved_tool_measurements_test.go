package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedToolMeasurements(t *testing.T) {
	vm := "procs -----------memory---------- ---swap-- -----io---- -system-- -------cpu-------\nr b swpd free buff cache si so bi bo in cs us sy id wa st\n"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, x := range []struct{ name, good, bad, want string }{
		{"build.decode_saved_go_benchmark", "BenchmarkDemo-8 17 1.250 ns/op 100 B/op 2 allocs/op 3.025 MB/s", "BenchmarkDemo 17 1.2501 ns/op", `[{"ordinal":0,"iterations":17,"picoseconds_per_op":1250,"bytes_per_op":100,"allocations_per_op":2,"decimal_bytes_per_second":3025000}]`},
		{"build.decode_saved_ninja_stats", "metric count avg (us) total (ms)\nnode stat 4 1.50 0.006", "metric count avg (us) total (ms)\nnode stat 4 1.5001 0.006", `[{"ordinal":0,"count":4,"average_nanoseconds":1500,"total_nanoseconds":6000}]`},
		{"build.decode_saved_posix_time", "real 0.012345\r\nuser 1.0\r\nsys 0", "real 0.0000001\nuser 1\nsys 0", `{"real_microseconds":12345,"user_microseconds":1000000,"sys_microseconds":0}`},
		{"test.decode_saved_pytest_counts", "=== 3 passed, 1 skipped, 2 warnings in 0.20s ===", "2 error, 3 errors in 1s", `{"no_tests_ran":false,"passed":3,"skipped":1,"warnings":2,"duration_microseconds":200000}`},
		{"build.decode_saved_du_kib", "0\tdemo\n9223372036854775807\tother", "9223372036854775808\tdemo", `[{"ordinal":0,"allocated_kib":0},{"ordinal":1,"allocated_kib":9223372036854775807}]`},
		{"linux.decode_saved_vmstat_rows", vm + "0 1 2 3 4 5 6 7 8 9 10 11 12 13 70 4 1", vm + "0 1 2 3 4 5 6 7 8 9 10 11 101 0 0 0 0", `[{"ordinal":0,"runnable":0,"blocked":1,"swapped":2,"free":3,"buffers":4,"cache":5,"swap_in":6,"swap_out":7,"blocks_in":8,"blocks_out":9,"interrupts":10,"context_switches":11,"user_percent":12,"system_percent":13,"idle_percent":70,"io_wait_percent":4,"stolen_percent":1}]`},
	} {
		t.Run(x.name, func(t *testing.T) {
			run := func(ctx context.Context, s string) (any, error) {
				return c.Invoke(ctx, x.name+"@1.0.0", al.Inputs{"text": s}, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(x.want))
			if e != nil {
				t.Fatal(e)
			}
			if got, e := run(t.Context(), x.good); e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v want %#v err=%v", got, want, e)
			}
			for _, s := range []string{x.bad, x.good + "\nmalformed", x.good + "\n\x00"} {
				if got, e := run(t.Context(), s); got != nil || !al.Is(e, al.Invalid) {
					t.Fatalf("invalid accepted %#v %v", got, e)
				}
			}
			if got, e := run(t.Context(), strings.Repeat("x", (64<<10)+1)); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("limit accepted %#v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := run(ctx, x.good); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled yielded %#v %v", got, e)
			}
		})
	}
}
