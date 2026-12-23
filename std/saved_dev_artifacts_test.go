package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedDeveloperArtifactGoldens(t *testing.T) {
	txt := func(v string) al.Inputs { return al.Inputs{"text": v} }
	grpc := func(v ...any) al.Inputs {
		if v == nil {
			v = []any{}
		}
		return al.Inputs{"values": v}
	}
	seg := func(at, n int64) al.Inputs { return al.Inputs{"offset": at, "size": n} }
	sumA := base64.StdEncoding.EncodeToString(make([]byte, 32))
	b := make([]byte, 32)
	b[0] = 9
	sumB := base64.StdEncoding.EncodeToString(b)
	key := "secret.example/project v1.2.3"
	sums := key + " h1:" + sumA + "\n" + key + "/go.mod h1:" + sumB + "\n" + key + " h1:" + sumB + "\n" + key + " h1:" + sumA
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name           string
		valid, invalid al.Inputs
		golden         string
	}{
		{"build.audit_saved_go_sum", txt(sums), txt(sums + "\n" + key + " h1:bad"),
			`{"row_count":4,"module_version_keys":1,"go_mod_keys":1,"duplicate_ordinals":[3],"conflicting_ordinals":[2]}`},
		{"build.audit_saved_compile_commands", txt(`[
			{"directory":"secret","file":"z.c","command":"cc -Dsecret z.c","output":"same.o"},
			{"directory":"secret","file":"z.c","arguments":["cc","","z.c"]},
			{"directory":"secret","file":"y.c","arguments":["cc","y.c"],"output":"same.o"},
			{"directory":"other","file":"z.c","arguments":["cc","z.c"],"output":"same.o"}]`),
			txt(`[{"directory":"demo","file":"a.c","command":"cc a.c","arguments":["cc","a.c"]}]`),
			`{"row_count":4,"unique_units":3,"argument_vector_rows":3,"missing_output_count":1,"repeat_unit_ordinals":[1],"repeat_output_ordinals":[2]}`},
		{"api.audit_saved_grpc_status", al.Inputs{"rows": []any{grpc("0"), grpc(), grpc("16"), grpc("13", "13"), grpc("0")}},
			al.Inputs{"rows": []any{grpc("0"), grpc("01")}},
			`{"by_code":[2,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1],"missing_ordinals":[1],"ambiguous_ordinals":[3]}`},
		{"test.audit_saved_tap", txt("TAP version 13\nok 1 - secret\nnot ok 2 - secret # TODO reason\nok 3 # SKIP reason\nnot ok 4\nok 5 # TODO unexpected pass\n1..6"),
			txt("TAP version 13\nok 1\nnot ok 1\n1..2"),
			`{"declared_tests":6,"observed_tests":5,"plan_matches":false,"passed":1,"skipped":1,"todo":2,"todo_unexpected_pass":1,"failed_line_ordinals":[4]}`},
		{"config.audit_saved_editorconfig", txt("root = true\r\n[secret.*]\r\nINDENT_SIZE=4\r\nindent_size=2\r\n[secret.*]\r\nindent_size=8"),
			txt("root=true\n[demo]\nroot=false"),
			`{"sections":2,"properties":3,"root_declared":true,"root":true,"duplicate_line_ordinals":[3]}`},
		{"logs.audit_saved_segment_offsets_int", al.Inputs{"length": int64(math.MaxInt64), "rows": []any{
			seg(10, 10), seg(0, 5), seg(4, 8), seg(math.MaxInt64-1, 1)}},
			al.Inputs{"length": int64(math.MaxInt64), "rows": []any{seg(math.MaxInt64-1, 2)}},
			`{"covered_bytes":21,"unobserved_bytes":9223372036854775786,"gap_count":1,"overlap_ordinals":[0,2]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(ctx context.Context, in al.Inputs) (any, error) {
				return c.Invoke(ctx, tc.name+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(tc.golden))
			if e != nil {
				t.Fatal(e)
			}
			got, e := call(t.Context(), tc.valid)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v want %#v err=%v", got, want, e)
			}
			wire, e := json.Marshal(got)
			if e != nil || strings.Contains(string(wire), "secret") || strings.Contains(string(wire), sumA) {
				t.Fatal("raw value leaked")
			}
			if got, e := call(t.Context(), tc.invalid); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("invalid input got %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := call(ctx, tc.valid); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel got %v %v", got, e)
			}
			large := txt(strings.Repeat("x", savedDevMaxText+1))
			if rs, ok := tc.valid["rows"].([]any); ok {
				big := make([]any, savedDevMaxRows+1)
				for i := range big {
					big[i] = rs[0]
				}
				large = al.Inputs{"rows": big}
				if length, exists := tc.valid["length"]; exists {
					large["length"] = length
				}
			}
			if got, e := call(t.Context(), large); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("over cap got %v %v", got, e)
			}
		})
	}
}

func TestSavedDeveloperArtifactsExactEdges(t *testing.T) {
	for _, tc := range []struct {
		fn         func(context.Context, al.Inputs) (any, error)
		text, want string
	}{
		{auditSavedCompileCommands, `[{"directory":"d","file":"a","arguments":["cc"],"output":"x"},{"directory":"d","file":"b","command":"cc","ignored":"bad"}]`, ""},
		{auditSavedCompileCommands, `[{"directory":"d","file":"a","command":"cc","output":"x","output":"y"}]`, ""},
		{auditSavedTAP, "TAP version 13\n1..0 # SKIP all", `{"declared_tests":0,"observed_tests":0,"plan_matches":true,"passed":0,"skipped":0,"todo":0,"todo_unexpected_pass":0,"failed_line_ordinals":[]}`},
		{auditSavedTAP, "TAP version 13\nnot ok 1 # SKIP\n1..1", ""},
		{auditSavedTAP, "TAP version 13\nok 1\n1..1\nok 2", ""},
		{auditSavedEditorConfig, "root=true\nroot=false", ""},
	} {
		got, e := tc.fn(t.Context(), al.Inputs{"text": tc.text})
		if tc.want == "" {
			if got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("expected atomic refusal: %v %v", got, e)
			}
			continue
		}
		want, err := al.Decode([]byte(tc.want))
		if err != nil || e != nil || !reflect.DeepEqual(want, got) {
			t.Fatalf("want %#v got %#v, err=%v", want, got, e)
		}
	}
}
