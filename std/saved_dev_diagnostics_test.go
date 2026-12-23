package std

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedDeveloperDiagnosticGoldens(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	a := `{"mediaType":"fixture","digest":"` + digest + `","size":10,"platform":{"os":"linux","architecture":"amd64"}}`
	b := `{"mediaType":"fixture","digest":"` + digest + `","size":2}`
	for _, tc := range []struct{ name, valid, invalid, oracle string }{
		{"git.audit_saved_unified_hunks", "@@ -1,2 +1,2 @@ secret\n secret line\n-old\n+new\n@@ -4,0 +5,2 @@\n+x", "@@ -1 +1 @@\n-foo\n\\ unsupported",
			`{"hunks":2,"added":2,"removed":1,"context":1,"count_mismatch_line_ordinals":[4]}`},
		{"build.audit_saved_pip_freeze", "Secret_Pkg==1.0\nsecret-pkg==1.0\nsecret.pkg==2.0\nOther==1", "name @ https://invalid.example",
			`{"unique_packages":2,"duplicate_ordinals":[1],"conflict_ordinals":[2]}`},
		{"build.audit_saved_ldd_lines", "\tlibsecret.so => not found\nlibsecret.so => /private/a (0x10)\nlibok.so => /private/b (0x20)", "libx.so => /secret/x (0xz)",
			`{"rows":3,"missing_ordinals":[0],"duplicate_ordinals":[1]}`},
		{"api.audit_saved_graphql_envelope", `{"data":null,"errors":[{"message":"secret","path":["secret",0]},{"message":"secret"}]}`,
			`{"data":{},"errors":[{"message":"secret","path":[-1]}]}`, `{"data_present":true,"data_is_null":true,"errors":2,"errors_with_path":1}`},
		{"build.audit_saved_oci_index", `{"schemaVersion":2,"manifests":[` + a + "," + b + "," + a + `]}`,
			`{"schemaVersion":2,"manifests":[{"mediaType":"fixture","digest":"` + digest + `","size":-1}]}`,
			`{"descriptors":3,"declared_bytes":22,"missing_platform_ordinals":[1],"repeat_platform_ordinals":[2]}`},
		{"logs.audit_saved_statsd", "secret.c:2|c|@0.5\nsecret.g:-1.2|g\nsecret.ms:0|ms\nsecret.s:opaque|s\nsecret.c:1|c", "ok:1|c\nlate:3|c|@0.0",
			`{"counters":2,"gauges":1,"timers":1,"sets":1,"sampled_counters":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := al.Compiler{Atoms: Registry().Snapshot()}
			call := func(ctx context.Context, s string) (any, error) {
				return c.Invoke(ctx, tc.name+"@1.0.0", al.Inputs{"text": s}, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(tc.oracle))
			if e != nil {
				t.Fatal(e)
			}
			actual, e := call(t.Context(), tc.valid)
			if e != nil || !reflect.DeepEqual(actual, want) {
				t.Fatalf("got %#v want %#v error %v", actual, want, e)
			}
			wire, e := json.Marshal(actual)
			if e != nil || strings.Contains(string(wire), "secret") || strings.Contains(string(wire), "/private") || strings.Contains(string(wire), digest) {
				t.Fatal("raw content leaked")
			}
			if got, e := call(t.Context(), tc.invalid); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("invalid accepted: %v %v", got, e)
			}
			if got, e := call(t.Context(), strings.Repeat("x", sd605Bytes+1)); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("cap accepted: %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := call(ctx, tc.valid); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled accepted: %v %v", got, e)
			}
		})
	}
}

func TestSavedDiagnosticEdgeRefusals(t *testing.T) {
	for _, tc := range []struct {
		fn  func(context.Context, string) (any, error)
		raw string
	}{
		{auditSavedHunks, "@@ -0 +1 @@\n+x"},
		{auditSavedFreeze, "-e ../private"},
		{auditSavedLDD, "/lib/loader.so (0x1)"},
		{auditSavedGraphQL, `{"data":{},"data":{"a":true}}`},
		{auditSavedGraphQL, `{"extensions":{}}`},
		{auditSavedOCI, `{"schemaVersion":2,"manifests":[{"mediaType":"fixture","digest":"sha256:bad","size":0}]}`},
		{auditSavedStatsD, "name:1|g|@0.5"},
		{auditSavedStatsD, "name:-1|ms"},
	} {
		if got, e := tc.fn(t.Context(), tc.raw); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("edge accepted: %v %v", got, e)
		}
	}
}
