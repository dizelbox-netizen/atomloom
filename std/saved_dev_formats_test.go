package std

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedDeveloperFormatsGoldens(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	event := func(k string, id any) al.Inputs { return al.Inputs{"kind": k, "id": id} }
	c := al.Compiler{Atoms: Registry().Snapshot()}
	submodule := " " + strings.Repeat("a", 40) + " secret one (tag)\n" +
		"-" + strings.Repeat("b", 64) + " secret two\n+" + strings.Repeat("c", 40) + " secret three\nU" +
		strings.Repeat("d", 64) + " secret four"
	for _, tc := range []struct {
		name           string
		valid, invalid al.Inputs
		expected       string
	}{
		{"config.audit_dotenv_keys", text("# comment\r\nSECRET=unshown\r\nZERO=\r\nSECRET='x=y'\r\n"), text("A=ok\nexport B=no"),
			`{"assignment_count":3,"unique_key_count":2,"duplicate_line_ordinals":[3],"empty_value_line_ordinals":[2]}`},
		{"test.audit_junit_summary", text(`<?xml version="1.0"?><testsuites tests="4"><testsuite tests="2" failures="1">
			<testcase name="secret"><failure>secret</failure></testcase><testcase name="ok"/>
			</testsuite><testsuite tests="3" skipped="1"><testcase><skipped/></testcase><testcase><error/></testcase></testsuite></testsuites>`),
			text(`<testsuite><testcase><failure/><skipped/></testcase></testsuite>`),
			`{"suite_count":2,"tests":4,"failures":1,"errors":1,"skipped":1,"mismatched_suite_ordinals":[1],"aggregate_mismatch":false}`},
		{"build.audit_make_depfile", text("one.o two.o: secret\\ file.h common.h \\\n common.h\ncommon.h:\n"),
			text("one.o: a.h\nlate.o: $(unsafe)"), `{"rules":[{"target_count":2,"dependency_count":3,"duplicate_dependencies":1},{"target_count":1,"dependency_count":0,"duplicate_dependencies":0}]}`},
		{"api.audit_saved_jsonrpc", al.Inputs{"rows": []any{event("request", int64(math.MaxInt64)), event("request", "9223372036854775807"),
			event("notification", nil), event("error", int64(math.MaxInt64)), event("result", int64(math.MaxInt64)),
			event("result", "secret"), event("request", "secret")}}, al.Inputs{"rows": []any{event("request", int64(7)), event("request", int64(7))}},
			`{"notifications":1,"matched_error_ordinals":[3],"unmatched_response_ordinals":[5],"duplicate_response_ordinals":[4],"open_request_ordinals":[1,6]}`},
		{"git.audit_saved_submodule_status", text(submodule), text(submodule + "\n?" + strings.Repeat("a", 40) + " late"),
			`{"recorded_matches":1,"uninitialized_ordinals":[1],"different_revision_ordinals":[2],"conflict_ordinals":[3]}`},
		{"quality.audit_saved_sarif_results", text(`{"version":"2.1.0","runs":[{"results":[
			{"level":"error","message":{"text":"secret"},"suppressions":[{"status":"accepted"},{"status":"accepted"}]},
			{"level":"warning","suppressions":[{"status":"underReview"}]}, {}, {"level":"note"}]}, {},{"results":[{"level":"none"}]}]}`),
			text(`{"version":"2.1.0","runs":[{"results":[{"level":"error"},{"level":"fatal"}]}]}`),
			`{"run_count":3,"result_count":5,"error":1,"warning":2,"note":1,"none":1,"explicitly_suppressed_results":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invoke := func(ctx context.Context, in al.Inputs) (any, error) {
				return c.Invoke(ctx, tc.name+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(tc.expected))
			if e != nil {
				t.Fatal(e)
			}
			got, e := invoke(t.Context(), tc.valid)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v want %#v, err=%v", got, want, e)
			}
			wire, e := json.Marshal(got)
			if e != nil || strings.Contains(string(wire), "secret") {
				t.Fatal("raw value leaked")
			}
			if got, e := invoke(t.Context(), tc.invalid); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("expected invalid, got %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := invoke(ctx, tc.valid); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("expected canceled, got %v %v", got, e)
			}
			large := text(strings.Repeat("x", devFormatBytes+1))
			if _, ok := tc.valid["rows"]; ok {
				rs := make([]any, devFormatRows+1)
				for i := range rs {
					rs[i] = event("notification", nil)
				}
				large = al.Inputs{"rows": rs}
			}
			if got, e := invoke(t.Context(), large); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("expected cap refusal, got %v %v", got, e)
			}
		})
	}
}

func TestSavedDeveloperFormatsAdditionalMalformed(t *testing.T) {
	for _, tc := range []struct {
		fn  func(context.Context, al.Inputs) (any, error)
		raw string
	}{
		{auditDotenvKeys, "A=x\nA=\x00"},
		{auditJUnit, `<!DOCTYPE testsuite SYSTEM "https://invalid.example/"><testsuite/>`},
		{auditJUnit, `<testsuite tests="-1"/>`},
		{auditJUnit, `<testsuite tests="1"><testcase/></testsuite><testsuite/>`},
		{auditMakeDepfile, "a: b\\"},
		{auditMakeDepfile, "a: b | c"},
		{auditSubmoduleStatus, "+" + strings.Repeat("a", 63) + " path"},
		{auditSavedSARIF, `{"version":"2.1.0","version":"2.1.0","runs":[]}`},
		{auditSavedSARIF, `{"version":"2.1.0","runs":[{"results":[{"suppressions":[{"status":null}]}]}]}`},
	} {
		v, e := tc.fn(t.Context(), al.Inputs{"text": tc.raw})
		if v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("malformed fixture accepted: %v %v", v, e)
		}
	}
}
