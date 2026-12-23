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

func TestSavedObservabilityIndependentGoldens(t *testing.T) {
	i := func(n int64) int64 { return n }
	span := func(id string, parent any, start, end int64) al.Inputs {
		return al.Inputs{"id": id, "parent": parent, "start": start, "end": end}
	}
	log := func(stream string, at int64, failed bool) al.Inputs {
		return al.Inputs{"stream": stream, "at": at, "failed": failed}
	}
	git := func(path string, stage int64, mode string) al.Inputs {
		return al.Inputs{"path": path, "stage": stage, "mode": mode}
	}
	retry := func(id string, attempt, at int64, flag bool) al.Inputs {
		return al.Inputs{"request": id, "attempt": attempt, "at": at, "retryable": flag}
	}
	const goodCover = "mode: count\nsecret/a.go:1.1,1.8 2 3\nsecret/a.go:2.1,2.7 5 0\nsecret/b.go:8.1,8.4 1 1\n"
	const testTranscript = `{"Action":"start","Package":"secret.a"}
{"Action":"run","Package":"secret.a","Test":"A"}
{"Action":"pause","Package":"secret.a","Test":"A"}
{"Action":"cont","Package":"secret.a","Test":"A"}
{"Action":"output","Package":"secret.a","Test":"A","Output":"secret test output\n"}
{"Action":"fail","Package":"secret.a","Test":"A","Elapsed":0.125}
{"Action":"fail","Package":"secret.a","Elapsed":1}
{"Action":"start","Package":"secret.b"}
{"Action":"run","Package":"secret.b","Test":"B"}
{"Action":"skip","Package":"secret.b","Test":"B"}
{"Action":"run","Package":"secret.b","Test":"C"}
{"Action":"pass","Package":"secret.b","Test":"C"}
{"Action":"run","Package":"secret.b","Test":"D"}
`
	for _, tc := range []struct {
		name           string
		input, invalid al.Inputs
		golden         string
	}{
		{"build.audit_go_coverprofile", al.Inputs{"text": goodCover},
			al.Inputs{"text": "mode: set\na:1.1,1.2 1 1\na:1.1,1.2 1 0"},
			`{"file_count":2,"block_count":3,"covered_blocks":2,"statements":8,"covered_statements":3}`},
		{"test.audit_go_test_json", al.Inputs{"text": testTranscript},
			al.Inputs{"text": `{"Action":"start","Action":"start","Package":"secret"}`},
			`{"event_count":13,"passed_tests":1,"skipped_tests":1,"failed_test_ordinals":[5],"open_test_start_ordinals":[12],"failed_packages":1,"open_packages":1}`},
		{"trace.audit_parent_relationships", al.Inputs{"rows": []any{
			span("secret.root", nil, math.MinInt64, math.MaxInt64), span("child", "secret.root", 0, 3),
			span("escape", "child", -1, 3), span("missing", "not-captured", 4, 4),
			span("cycle-a", "cycle-b", 0, 1), span("cycle-b", "cycle-a", 0, 1), span("into-cycle", "cycle-a", 0, 1)}},
			al.Inputs{"rows": []any{span("same", nil, 0, 0), span("same", nil, 0, 1)}},
			`{"span_count":7,"missing_parent_ordinals":[3],"outside_parent_ordinals":[2],"cycle_ordinals":[4,5]}`},
		{"logs.audit_failure_episodes_int", al.Inputs{"max_gap": i(2), "rows": []any{
			log("secret.a", 0, true), log("secret.b", math.MinInt64, true), log("secret.a", 2, true),
			log("secret.a", 3, false), log("secret.b", math.MaxInt64, false), log("secret.a", 3, true)}},
			al.Inputs{"max_gap": i(2), "rows": []any{log("same", 2, true), log("same", 1, false)}},
			`{"row_count":6,"episodes":[{"first_ordinal":0,"last_ordinal":2,"failures":2,"end_reason":"recovered"},{"first_ordinal":1,"last_ordinal":1,"failures":1,"end_reason":"gap"},{"first_ordinal":5,"last_ordinal":5,"failures":1,"end_reason":"open"}]}`},
		{"git.audit_unmerged_stages", al.Inputs{"rows": []any{
			git("secret-path", 3, "120000"), git("another", 1, "100644"), git("secret-path", 2, "100644"), git("another", 3, "100644")}},
			al.Inputs{"rows": []any{git("a", 2, "100644"), git("a", 2, "100755")}},
			`{"row_count":4,"groups":[{"first_ordinal":0,"base":false,"ours":true,"theirs":true,"side_modes_differ":true},{"first_ordinal":1,"base":true,"ours":false,"theirs":true,"side_modes_differ":false}]}`},
		{"http.audit_saved_retry_attempts_int", al.Inputs{"min_delay": i(2), "rows": []any{
			retry("secret.a", 1, math.MinInt64, true), retry("secret.b", 2, 0, true), retry("secret.a", 2, math.MinInt64+1, false),
			retry("secret.a", 3, math.MaxInt64, true), retry("secret.b", 4, 20, false)}},
			al.Inputs{"min_delay": i(2), "rows": []any{retry("a", 1, 0, true), retry("a", 1, 1, false)}},
			`{"row_count":5,"gap_ordinals":[1,4],"too_soon_ordinals":[2],"after_terminal_ordinals":[3],"retryable_tail_ordinals":[3]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			compiler := al.Compiler{Atoms: Registry().Snapshot()}
			key := tc.name + "@1.0.0"
			invoke := func(ctx context.Context, in al.Inputs) (any, error) {
				return compiler.Invoke(ctx, key, in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, err := al.Decode([]byte(tc.golden))
			if err != nil {
				t.Fatal(err)
			}
			got, err := invoke(ctx, tc.input)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v: %v", got, want, err)
			}
			wire, err := json.Marshal(got)
			if err != nil || strings.Contains(string(wire), "secret") {
				t.Fatal("redaction failed")
			}
			got, err = invoke(ctx, tc.invalid)
			if got != nil || !al.Is(err, al.Invalid) {
				t.Fatalf("expected atomic invalid_input, got %#v %v", got, err)
			}
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			got, err = invoke(canceled, tc.input)
			if got != nil || !al.Is(err, al.Canceled) {
				t.Fatalf("expected canceled, got %#v %v", got, err)
			}
			large := al.Inputs{}
			for k, v := range tc.input {
				large[k] = v
			}
			if v, ok := large["rows"].([]any); ok {
				over := make([]any, evidenceRows+1)
				for i := range over {
					over[i] = v[0]
				}
				large["rows"] = over
			} else {
				large["text"] = strings.Repeat("x", evidenceBytes+1)
			}
			got, err = invoke(ctx, large)
			if got != nil || !al.Is(err, al.Limit) {
				t.Fatalf("expected cap refusal, got %#v %v", got, err)
			}
		})
	}
}

func TestSavedObservabilityNarrowRefusals(t *testing.T) {
	cover := func(s string) (any, error) { return auditSavedCover(t.Context(), al.Inputs{"text": s}) }
	for _, s := range []string{"mode: set\na:1.1,1.2 1 2", "mode: count\na:2.2,1.1 1 0", "mode: atomic\na:1.1,1.2 1 -1"} {
		if v, e := cover(s); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("cover accepted malformed fixture: %v %v", v, e)
		}
	}
	if v, e := cover("mode: atomic\na:1.1,1.2 9223372036854775807 0\na:1.2,1.3 1 1"); v != nil || !al.Is(e, al.Limit) {
		t.Fatal("coverage count overflow")
	}
	for _, s := range []string{
		`{"Action":"start","Package":"a"}` + "\n" + `{"Action":"fail","Package":"a","Test":"not-started"}`,
		`{"Action":"start","Package":"\ud800"}`,
		`{"Action":"start","Package":"a"}` + "\n" + `{"Action":"output","Package":"a","Output":null}`,
		`{"Action":"start","Package":"a"}` + "\n" + `{"Action":"pass","Package":"a","Elapsed":-1}`,
	} {
		if v, e := auditSavedTestJSON(t.Context(), al.Inputs{"text": s}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("test JSON accepted malformed fixture: %v %v", v, e)
		}
	}
}
