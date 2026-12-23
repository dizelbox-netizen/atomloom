package std

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedConfigAuditGoldens(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	unit := func(s string) al.Inputs { return al.Inputs{"text": s, "singleton_keys": []any{"Type"}} }
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, x := range []struct {
		name           string
		valid, invalid al.Inputs
		want           string
	}{
		{"git.audit_saved_ignore_rules", text("# ignored\n!/private/\n\\#private\nprivate\\/\n/other\n"), text("foo\ntrail\\"),
			`{"rules":4,"negation_ordinals":[1],"root_anchor_ordinals":[1,4],"directory_ordinals":[1],"escaped_prefix_ordinals":[2]}`},
		{"build.audit_saved_dockerfile_stages", text("ARG private=secret\nFROM scratch AS Build\nRUN private\nFROM --platform=linux/amd64 scratch as build\nCOPY private there\nWORKDIR /private"), text("FROM scratch\nRUN <<doc"),
			`{"global_args":1,"stages":[{"from_line":1,"instructions":1},{"from_line":3,"instructions":2}],"duplicate_alias_ordinals":[3]}`},
		{"config.audit_saved_cron_table", text("SECRET=private\r\n*/10 1-3 * 1,2 7 private\n0 0 31 12 0 private"), text("0 0 1 1 0 private\n*/60 24 * * * invalid"),
			`{"environment_assignments":1,"job_ordinals":[1,2],"stepped_job_ordinals":[1]}`},
		{"config.audit_saved_java_properties", text("! ignored\npri\\ vate: secret\npri\\ vate=\\\n   next\nother=\nlast"), text("first=ok\nprivate\\"),
			`{"assignments":4,"duplicate_ordinals":[2],"empty_value_ordinals":[4,5],"continuation_ordinals":[2]}`},
		{"build.audit_saved_tsc_diagnostics", text("private/a.ts(7,2): error TS1005: private\nwarning TS9001: private"), text("error TS123: ok\nprivate(0,1): error TS1: late"),
			`{"diagnostics":[{"line_ordinal":0,"code":1005,"severity":"error","has_location":true},{"line_ordinal":1,"code":9001,"severity":"warning","has_location":false}]}`},
		{"config.audit_saved_systemd_unit", unit("[Service]\nType=private\nExecStart=\n[Unit]\nDescription=private\n[Service]\nType=other"), unit("Type=unsafe"),
			`{"distinct_sections":2,"directives":4,"repeat_singleton_ordinals":[6],"empty_assignment_ordinals":[2]}`},
	} {
		t.Run(x.name, func(t *testing.T) {
			run := func(ctx context.Context, in al.Inputs) (any, error) {
				return c.Invoke(ctx, x.name+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			want, e := al.Decode([]byte(x.want))
			if e != nil {
				t.Fatal(e)
			}
			got, e := run(t.Context(), x.valid)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v want %#v err=%v", got, want, e)
			}
			wire, e := json.Marshal(got)
			if e != nil || strings.Contains(string(wire), "private") || strings.Contains(string(wire), "secret") {
				t.Fatal("raw content leaked")
			}
			if got, e := run(t.Context(), x.invalid); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("invalid accepted %v %v", got, e)
			}
			over := al.Inputs{"text": strings.Repeat("x", configAuditBytes+1)}
			if keys, ok := x.valid["singleton_keys"]; ok {
				over["singleton_keys"] = keys
			}
			if got, e := run(t.Context(), over); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("cap accepted %v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := run(ctx, x.valid); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled yielded %v %v", got, e)
			}
		})
	}
}

func TestSavedConfigAuditStrictEdges(t *testing.T) {
	for _, x := range []struct {
		name, text string
		fn         func(context.Context, []string, al.Inputs) (any, error)
		extra      al.Inputs
	}{
		{"ignore", "!", auditSavedIgnoreRules, nil},
		{"Docker", "RUN echo private\nFROM scratch", auditSavedDockerStages, nil},
		{"cron", "0 0 1-0 * * private", auditSavedCron, nil},
		{"Java", "a\\u0062=private", auditSavedJavaProperties, nil},
		{"TSC", "private(1,1): error TS001: unsupported", auditSavedTSC, nil},
		{"systemd", "[Service]\nType=private", auditSavedSystemd, al.Inputs{"singleton_keys": []any{"Type", "Type"}}},
	} {
		if got, e := x.fn(t.Context(), strings.Split(x.text, "\n"), x.extra); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("%s accepted %v %v", x.name, got, e)
		}
	}
}
