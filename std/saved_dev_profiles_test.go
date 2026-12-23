package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedDeveloperProfiles(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct{ name, good, bad, want string }{
		{"build.decode_saved_ninja_log", "# ninja log v5\n2\t12\t0\tsecret-output\tabcd\n12\t15\t1\tignored\t1", "# ninja log v5\n3\t2\t0\tx\ta", `{"entries":[{"ordinal":0,"start_ms":2,"end_ms":12,"duration_ms":10},{"ordinal":1,"start_ms":12,"end_ms":15,"duration_ms":3}]}`},
		{"config.audit_saved_hosts_table", "127.0.0.1 demo Other\n127.0.0.1 DEMO\n::1 other", "not-ip demo", `{"alias_count":4,"repeated_aliases":[{"first_line":1,"line":2,"same_address":true},{"first_line":1,"line":3,"same_address":false}]}`},
		{"config.audit_saved_fstab", "abc /demo ext4 rw 0 2\ndef /demo ext4 ro 0 0\nfoo none swap rw 0 0", "d /x ext4 rw 0 3", `{"entry_count":3,"repeated_mounts":[{"first_line":1,"line":2}]}`},
		{"build.audit_saved_c_preprocessor_definitions", "#define SECRET 123\n#define F(x,...) x\n#define SECRET other", "#define F(x,x) x", `{"definitions":[{"line":1,"function_like":false,"fixed_arity":0,"variadic":false},{"line":2,"function_like":true,"fixed_arity":1,"variadic":true},{"line":3,"function_like":false,"fixed_arity":0,"variadic":false}],"redefinitions":[{"first_line":1,"line":3}]}`},
		{"git.decode_saved_shortstat", " 3 files changed, 17 insertions(+), 5 deletions(-)", "1 file changed, 01 insertions(+)", `{"files_changed":3,"insertions":17,"deletions":5}`},
		{"test.decode_saved_unittest_summary", "Ran 5 tests in 1.25s\n\nFAILED (failures=1, skipped=2)", "Ran 1 test in 0.1s\n\nOK (failures=1)", `{"tests":5,"duration_ns":1250000000,"ok":false,"outcome_counts":{"failures":1,"errors":0,"skipped":2,"expected failures":0,"unexpected successes":0}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, e := al.Decode([]byte(tc.want))
			if e != nil {
				t.Fatal(e)
			}
			invoke := func(ctx context.Context, s string) (any, error) {
				return c.Invoke(ctx, tc.name+"@1.0.0", al.Inputs{"text": s}, al.Limits{})
			}
			got, e := invoke(t.Context(), tc.good)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v want %#v error %v", got, want, e)
			}
			if got, e := invoke(t.Context(), tc.bad); got != nil || !al.Is(e, al.Invalid) {
				t.Fatal("invalid", got, e)
			}
			if got, e := invoke(t.Context(), strings.Repeat("x", 4097)); got != nil || !al.Is(e, al.Limit) {
				t.Fatal("limit", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := invoke(ctx, tc.good); got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", got, e)
			}
		})
	}
}
