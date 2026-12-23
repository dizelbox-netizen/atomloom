package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestSavedLinuxResource(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, x := range []struct{ name, good, bad, want string }{
		{"meminfo_bytes", "MemTotal: 17 kB\r\nMemAvailable: 0 kB\r\nHugePages_Total: 3", "MemTotal: 9007199254740992 kB", `{"total_bytes":17408,"available_bytes":0}`},
		{"loadavg", "1.02 2.00 0.07 5/8 921", "1.02 2.00 0.07 9/8 921", `{"load1_hundredths":102,"load5_hundredths":200,"load15_hundredths":7,"runnable_entities":5,"total_entities":8}`},
		{"pressure", "some avg10=10.25 avg60=0.01 avg300=0.00 total=9223372036854775807\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0", "some avg10=100.01 avg60=0.00 avg300=0.00 total=0", `[{"scope":"some","avg10_hundredths_percent":1025,"avg60_hundredths_percent":1,"avg300_hundredths_percent":0,"total_microseconds":9223372036854775807},{"scope":"full","avg10_hundredths_percent":0,"avg60_hundredths_percent":0,"avg300_hundredths_percent":0,"total_microseconds":0}]`},
		{"cpu_max", "max 100000", "0 100000", `{"quota_microseconds":null,"period_microseconds":100000}`},
		{"memory_events", "low 0\nhigh 4\nmax 8\noom 3\noom_kill 2", "low 0\nhigh 4\nmax 8\noom 3\noom_kill 2\nhigh 9", `{"low":0,"high":4,"max":8,"oom":3,"oom_kill":2}`},
		{"io_stat", "8:0 rbytes=0 rios=2\n8:1 wbytes=9223372036854775807", "8:0 rbytes=0\n08:00 rios=2", `[{"ordinal":0,"rbytes":0,"rios":2},{"ordinal":1,"wbytes":9223372036854775807}]`},
	} {
		t.Run(x.name, func(t *testing.T) {
			run := func(ctx context.Context, s string) (any, error) {
				return c.Invoke(ctx, "linux.decode_saved_"+x.name+"@1.0.0", al.Inputs{"text": s}, al.Limits{Steps: 2, Bytes: 2 << 20})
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
	if got, e := c.Invoke(t.Context(), "linux.decode_saved_cpu_max@1.0.0", al.Inputs{"text": "75000 100000"}, al.Limits{}); e != nil || !reflect.DeepEqual(got, al.Inputs{"quota_microseconds": int64(75000), "period_microseconds": int64(100000)}) {
		t.Fatalf("finite quota %#v %v", got, e)
	}
}
