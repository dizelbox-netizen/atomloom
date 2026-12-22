package main

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAppAdmissionCompareLocked(t *testing.T) {
	const manifest = `{"schema":5,"name":"audit","operations":{"local.review@1.0.0":{"schema":1,"name":"review","inputs":{"request":"object"},"steps":[{"id":"audit","use":"fixture.admission_only@1.0.0","with":{"request":{"ref":"inputs.request"}}}],"outputs":{"result":{"ref":"steps.audit"}}}},"routes":[{"method":"POST","path":"/review","use":"local.review@1.0.0","format":"json","output":"result","request_object":{"request":{"fields":{"note":{"kind":"string","nullable":false},"items":{"kind":"records","max_items":2,"fields":{"id":"int64"}}}}}}]}`
	const suite = `{"schema":1,"inputs":[{"request":{"note":"fixture-only-payload","items":[{"id":9223372036854775807}]}},{"request":{"note":"fixture-only-payload","items":[{"id":-9223372036854775808},{"id":2}]}},{"request":{"note":null,"items":[{"id":0}]}},{"request":{"note":null,"items":[{"id":0,"extra":false}]}},{"request":{"note":null,"items":[{"id":1},{"id":2}]}}]}`
	var reg al.Registry
	calls := 0
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.admission_only", Version: "1.0.0", Inputs: al.Ports{"request": al.Object}, Output: al.Object, Effect: al.Pure},
		Apply: func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Failed) }}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(path string, b []byte) string {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	side := func(name, body string) (string, string, string, string) {
		t.Helper()
		app := write(name+".json", []byte(body))
		manifestLock, err := appLockCommand(t.Context(), reg.Snapshot(), []string{"app-lock", app})
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(manifestLock)
		if err != nil {
			t.Fatal(err)
		}
		lock := write(name+".lock.json", b)
		return app, lock, appShadowSHA(b), manifestLock.(appLock).Routes[0].PlanSHA256
	}
	l, ll, lpin, lp := side("baseline", manifest)
	r, rl, rpin, rp := side("candidate", strings.NewReplacer("\"nullable\":false", "\"nullable\":true", "\"max_items\":2", "\"max_items\":1").Replace(manifest))
	if lp != rp || lpin == rpin {
		t.Fatal("fixture must change request guard but not formula plan")
	}
	input := write("suite.json", []byte(suite))
	args := []string{input, appShadowSHA([]byte(suite)), "POST", "/review", lp, rp, "--baseline", l, ll, lpin, "--candidate", r, rl, rpin}
	output, err := appAdmissionCompareCommand(t.Context(), reg.Snapshot(), args)
	want := appAdmissionCompareReport{Schema: 1, Status: "compared_admission", Method: "POST", Path: "/review",
		BaselineLockSHA256: lpin, CandidateLockSHA256: rpin, BaselinePlanSHA256: lp, CandidatePlanSHA256: rp, SuiteSHA256: args[1],
		Cases: 5, BothAdmitted: 1, BaselineOnly: 1, CandidateOnly: 1, NeitherAdmitted: 2,
		Outcomes: []appAdmissionCase{{1, "both_admitted"}, {2, "baseline_only"}, {3, "candidate_only"}, {4, "neither_admitted"}, {5, "neither_admitted"}}}
	if err != nil || !reflect.DeepEqual(output, want) || calls != 0 {
		t.Fatalf("admission: %#v / %v / %d", output, err, calls)
	}
	if encoded, _ := json.Marshal(output); strings.Contains(string(encoded), "fixture-only-payload") || strings.Contains(string(encoded), dir) {
		t.Fatal("receipt includes private fixture values")
	}
	zero := strings.Repeat("0", 64)
	for _, test := range []struct {
		i       int
		replace string
		want    al.Code
	}{
		{2, "GET", al.Invalid}, {3, "/other", al.Denied}, {4, zero, al.Conflict}, {5, zero, al.Conflict}, {9, zero, al.Conflict}, {13, zero, al.Conflict},
	} {
		bad := append([]string(nil), args...)
		bad[0] = filepath.Join(dir, "never-read.json")
		bad[test.i] = test.replace
		if got, err := appAdmissionCompareCommand(t.Context(), reg.Snapshot(), bad); got != nil || !al.Is(err, test.want) || calls != 0 {
			t.Fatalf("not preflighted against %d: %v / %v / %d", test.i, got, err, calls)
		}
	}
	bad := append([]string(nil), args...)
	bad[1] = zero
	if got, err := appAdmissionCompareCommand(t.Context(), reg.Snapshot(), bad); got != nil || !al.Is(err, al.Conflict) || calls != 0 {
		t.Fatal("suite pin", got, err, calls)
	}
	for _, sample := range []struct {
		raw  string
		want al.Code
	}{
		{`{"schema":1,"inputs":[{},false]}`, al.Invalid},
		{`{"schema":1,"inputs":[{},{"secret":"` + strings.Repeat("<", appAdmissionCompareCaseBytes/6+1) + `"}]}`, al.Limit},
		{`{"schema":1,"inputs":[{},{"same":1,"same":2}]}`, al.Invalid},
	} {
		bad[0], bad[1] = write("bad.json", []byte(sample.raw)), appShadowSHA([]byte(sample.raw))
		if got, err := appAdmissionCompareCommand(t.Context(), reg.Snapshot(), bad); got != nil || !al.Is(err, sample.want) || calls != 0 {
			t.Fatal("whole suite refused without receipt", got, err, calls)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := appAdmissionCompareCommand(ctx, reg.Snapshot(), args); got != nil || !al.Is(err, al.Canceled) || calls != 0 {
		t.Fatal("cancel", got, err, calls)
	}
}
