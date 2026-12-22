package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type appShadowFixture struct {
	root        string
	atoms       al.Snapshot
	args        []string
	replacement string
	suiteRaw    string
	calls       atomic.Int64
}

func (f *appShadowFixture) write(t *testing.T, name, raw string) string {
	t.Helper()
	p := filepath.Join(f.root, name)
	if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func newAppShadowFixture(t *testing.T) *appShadowFixture {
	t.Helper()
	f := &appShadowFixture{root: t.TempDir()}
	var r al.Registry
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.echo", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			f.calls.Add(1)
			return in["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	f.atoms = r.Snapshot()
	side := func(id, input string) (manifest, lock, lockPin, pack, packPin string) {
		t.Helper()
		ns := "demo." + id
		op := ns + ".project@1.0.0"
		wire := fmt.Sprintf(`{"schema":1,"id":%q,"operations":{%q:{"schema":1,"name":"workbench","inputs":{"amount":"int64","shadow_amount":"int64"},"steps":[{"id":"echo","use":"fixture.echo@1.0.0","with":{"n":{"ref":%q}}}],"outputs":{"amount":{"ref":"steps.echo"}}}}}`,
			ns+"@1.0.0", op, "inputs."+input)
		pack, packPin = f.write(t, id+"-pack.json", wire), appShadowSHA([]byte(wire))
		if id == "baseline" {
			f.replacement = f.write(t, "modified-pack.json", wire+" ")
		}
		raw := fmt.Sprintf(`{"schema":1,"name":"shadow","operations":{},"routes":[{"method":"POST","path":"/api/check","use":%q,"format":"json","output":"amount"}]}`, op)
		manifest = f.write(t, id+"-app.json", raw)
		got, err := appLockCommand(context.Background(), f.atoms, []string{"app-lock", manifest, "--pinned-pack", pack, packPin})
		if err != nil {
			t.Fatal(err)
		}
		exact, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		lock, lockPin = f.write(t, id+"-lock.json", string(exact)), appShadowSHA(exact)
		return
	}
	b, bLock, bSHA, bPack, bPackSHA := side("baseline", "amount")
	c, cLock, cSHA, cPack, cPackSHA := side("candidate", "shadow_amount")
	f.suiteRaw = `{"schema":1,"cases":[
		{"method":"POST","target":"/api/check","input":{"amount":9007199254740993,"shadow_amount":9007199254740992},"status":200,"format":"json","expected":9007199254740993},
		{"method":"POST","target":"/api/check","input":{"amount":9223372036854775806,"shadow_amount":9223372036854775807},"status":200,"format":"json","expected":9223372036854775807},
		{"method":"POST","target":"/api/check","input":{"amount":-9223372036854775808,"shadow_amount":-9223372036854775808},"status":200,"format":"json","expected":-9223372036854775808},
		{"method":"POST","target":"/api/check","input":{"amount":"wrong","shadow_amount":"wrong"},"status":422,"format":"json","expected":{"error":"invalid_input"}},
		{"method":"GET","target":"/api/check","input":null,"status":405,"format":"json","expected":{"error":"method_not_allowed"}},
		{"method":"POST","target":"/api/check","input":{"amount":7,"shadow_amount":8},"status":200,"format":"json","expected":9}
	]}`
	suite := f.write(t, "suite.json", f.suiteRaw)
	f.args = []string{"compare-app-replay", suite, "--baseline", b, bLock, bSHA,
		"--candidate", c, cLock, cSHA, "--baseline-pack", bPack, bPackSHA, "--candidate-pack", cPack, cPackSHA}
	if f.calls.Load() != 0 {
		t.Fatal("lock creation invoked a handler")
	}
	return f
}

func TestAppShadowPairsLockedRevisionsAndExactOutcomes(t *testing.T) {
	f := newAppShadowFixture(t)
	want := appShadowReport{
		Schema: 1, Status: "compared", SuiteSHA256: appShadowSHA([]byte(f.suiteRaw)),
		BaselineLockSHA256: f.args[5], CandidateLockSHA256: f.args[9], Cases: 6,
		BaselineMatches: 4, CandidateMatches: 4, BothMatch: 3, BothMiss: 1, Regressions: 1, Improvements: 1,
		BodyDisagreements: 3,
	}
	var previous []byte
	for trial := range 2 {
		got, err := appShadowCommand(context.Background(), f.atoms, f.args)
		if err != nil || got != want || f.calls.Load() != int64((trial+1)*8) {
			t.Fatalf("bad paired verdict: %+v, err=%v, calls=%d", got, err, f.calls.Load())
		}
		body, err := json.Marshal(got)
		if err != nil || trial > 0 && string(previous) != string(body) {
			t.Fatalf("nondeterministic report: %s (%v)", body, err)
		}
		previous = body
	}
	var fields map[string]any
	if err := json.Unmarshal(previous, &fields); err != nil || len(fields) != 15 {
		t.Fatalf("report should expose only count and pin fields: %s (%v)", previous, err)
	}
	for _, forbidden := range []string{"9007199254740993", "9223372036854775807", "shadow_amount", "fixture.echo", "/api/check", f.root} {
		if strings.Contains(string(previous), forbidden) {
			t.Fatalf("report leaked case or manifest data: %s", previous)
		}
	}
}

func TestAppShadowPreflightRejectsBothWithoutDispatch(t *testing.T) {
	f := newAppShadowFixture(t)
	baselineManifest, err := os.ReadFile(f.args[3])
	if err != nil {
		t.Fatal(err)
	}
	candidateManifest, err := os.ReadFile(f.args[7])
	if err != nil {
		t.Fatal(err)
	}
	staleBaselineManifest := f.write(t, "stale-baseline.json", string(baselineManifest)+" ")
	staleCandidateManifest := f.write(t, "stale-candidate.json", string(candidateManifest)+" ")
	invalidLateTarget := f.write(t, "invalid-late.json", strings.Replace(f.suiteRaw,
		`"target":"/api/check","input":{"amount":7`, `"target":"//example.invalid","input":{"amount":7`, 1))
	invalidLateMethod := f.write(t, "invalid-method.json", strings.Replace(f.suiteRaw,
		`"method":"POST","target":"/api/check","input":{"amount":7`, `"method":"DELETE","target":"/api/check","input":{"amount":7`, 1))
	candidatePack, err := os.ReadFile(f.args[14])
	if err != nil {
		t.Fatal(err)
	}
	alteredCandidatePack := f.write(t, "stale-candidate-pack.json", string(candidatePack)+" ")
	candidateLock, err := os.ReadFile(f.args[8])
	if err != nil {
		t.Fatal(err)
	}
	alteredCandidateLock := f.write(t, "altered-lock.json", string(candidateLock)+" ")
	for _, tc := range []struct {
		name, value string
		index       int
		code        al.Code
	}{
		{"baseline lock pin", strings.Repeat("0", 64), 5, al.Conflict},
		{"candidate lock pin", strings.Repeat("0", 64), 9, al.Conflict},
		{"candidate lock bytes", alteredCandidateLock, 8, al.Conflict},
		{"stale baseline", staleBaselineManifest, 3, al.Conflict},
		{"stale candidate", staleCandidateManifest, 7, al.Conflict},
		{"baseline pack bytes", f.replacement, 11, al.Conflict},
		{"candidate pack bytes", alteredCandidatePack, 14, al.Conflict},
		{"bad final target", invalidLateTarget, 1, al.Invalid},
		{"bad final method", invalidLateMethod, 1, al.Invalid},
		{"wrong flag type", "--pack", 13, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := slices.Clone(f.args)
			args[tc.index] = tc.value
			got, err := appShadowCommand(context.Background(), f.atoms, args)
			if got != nil || !al.Is(err, tc.code) || f.calls.Load() != 0 {
				t.Fatalf("bad preflight produced partial output or calls: %+v (%v), calls=%d", got, err, f.calls.Load())
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := appShadowCommand(ctx, f.atoms, f.args); got != nil || !al.Is(err, al.Canceled) || f.calls.Load() != 0 {
		t.Fatalf("pre-canceled run dispatched: %+v (%v), calls=%d", got, err, f.calls.Load())
	}
}

func TestAppShadowIndependentOrderedFlagsAndSeparateComparisons(t *testing.T) {
	f := newAppShadowFixture(t)
	args := slices.Clone(f.args)
	args = append(args, "--baseline-pack", "/baseline-next", strings.Repeat("a", 64),
		"--candidate-pack", "/candidate-next", strings.Repeat("b", 64))
	o, err := parseAppShadowArgs(args)
	if err != nil || !reflect.DeepEqual(o.baseline.opts.pinned, []formulaPack{{f.args[11], f.args[12]}, {"/baseline-next", strings.Repeat("a", 64)}}) ||
		!reflect.DeepEqual(o.candidate.opts.pinned, []formulaPack{{f.args[14], f.args[15]}, {"/candidate-next", strings.Repeat("b", 64)}}) {
		t.Fatalf("ordered packs crossed sides: %+v (%v)", o, err)
	}
	tc := appReplayCase{status: 200, format: "json", expected: int64(9007199254740993)}
	var r appShadowReport
	l := appShadowResponse{status: 200, media: "application/json", body: int64(9007199254740993)}
	r.add(l, appShadowResponse{status: 201, media: "application/json", body: int64(9007199254740992)}, tc)
	r.add(l, appShadowResponse{status: 200, media: "text/plain", body: "9007199254740993"}, tc)
	if r.StatusDisagreements != 1 || r.FormatDisagreements != 1 || r.BodyDisagreements != 1 || r.Regressions != 2 {
		t.Fatalf("status, media, and same-media body must be separate: %+v", r)
	}
}
