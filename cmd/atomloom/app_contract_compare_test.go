package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAppContractCompareNeverDispatches(t *testing.T) {
	fixture := newAppShadowFixture(t)
	args := append([]string(nil), fixture.args[2:]...)
	got, err := appContractCompareCommand(t.Context(), fixture.atoms, args)
	want := appContractCompareReport{Schema: 1, Status: "changed", BaselineLockSHA256: args[3],
		CandidateLockSHA256: args[7], SharedRoutePlanChanged: true,
		Routes: []appContractRouteChange{{"POST", "/api/check", []string{"plan_changed"}}}}
	if err != nil || !reflect.DeepEqual(got, want) || fixture.calls.Load() != 0 {
		t.Fatalf("wrong compile-only verdict: %+v, %v, calls=%d", got, err, fixture.calls.Load())
	}
	badPack := append([]string(nil), args...)
	badPack[9] = fixture.replacement
	badPin := append([]string(nil), args...)
	badPin[7] = strings.Repeat("0", 64)
	for _, bad := range [][]string{badPack, badPin} {
		got, err = appContractCompareCommand(t.Context(), fixture.atoms, bad)
		if got != nil || !al.Is(err, al.Conflict) || fixture.calls.Load() != 0 {
			t.Fatalf("stale artifacts were usable: %+v, %v, calls=%d", got, err, fixture.calls.Load())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err = appContractCompareCommand(ctx, fixture.atoms, args); got != nil || !al.Is(err, al.Canceled) || fixture.calls.Load() != 0 {
		t.Fatal(got, err, fixture.calls.Load())
	}
}

func TestAppContractCompareStockCLI(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the stock CLI")
	}
	root := t.TempDir()
	binary := filepath.Join(root, "atomloom")
	ctx, stop := context.WithTimeout(t.Context(), 90*time.Second)
	defer stop()
	build := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-p=1", "-buildvcs=false", "-mod=readonly", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOFLAGS=", "GOAUTH=off", "GOPRIVATE=", "GONOPROXY=none", "GONOSUMDB=none", "GOVCS=*:off", "GOMAXPROCS=2")
	if raw, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build stock CLI: %v: %s", err, raw)
	}
	run := func(input []byte, code al.Code, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Dir = root
		cmd.Stdin = bytes.NewReader(input)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		e := cmd.Run()
		if code != "" {
			var response struct {
				Code al.Code `json:"code"`
			}
			exit, ok := e.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || stdout.Len() != 0 ||
				json.Unmarshal(stderr.Bytes(), &response) != nil || response.Code != code {
				t.Fatalf("expected %s for %s: %v %s", code, args[0], e, stderr.Bytes())
			}
			return nil
		}
		if e != nil || stderr.Len() != 0 {
			t.Fatalf("unexpected native error: %s %v %s", args[0], e, stderr.Bytes())
		}
		return stdout.Bytes()
	}
	write := func(name string, raw []byte) string {
		t.Helper()
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}

	const checker = "fixture.compare@1.0.0"
	const renderer = "fixture.report@1.0.0"
	manifest := func(step int64, candidate bool) []byte {
		t.Helper()
		sum := al.New("sum", al.Ports{"n": al.Int})
		sum.Outputs["value"] = sum.Add("sum", "integer.add@1.0.0",
			al.Args{"left": al.Ref("inputs.n"), "right": al.Value(step)})
		report := al.New("report", al.Ports{"label": al.String})
		report.Outputs["value"] = al.Ref("inputs.label")
		exclusive, format := "/old", "text"
		if candidate {
			report = al.New("report", al.Ports{"n": al.Int})
			report.Outputs["value"] = al.Ref("inputs.n")
			exclusive, format = "/new", "json"
		}
		route := func(path, use, format string) al.Inputs {
			return al.Inputs{"method": "POST", "path": path, "use": use, "format": format, "output": "value"}
		}
		raw, err := json.Marshal(al.Inputs{"schema": 1, "name": "comparison-fixture",
			"operations": map[string]al.Formula{checker: sum, renderer: report},
			"routes": []al.Inputs{route("/check", checker, "json"), route(exclusive, checker, "json"),
				route("/report", renderer, format)}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	lock := func(which string, raw []byte) (paths []string, pin, checkPlan string) {
		t.Helper()
		path := write(which+".json", raw)
		lockRaw := run(nil, "", "app-lock", path)
		lockPath := write(which+".lock.json", lockRaw)
		d, err := decodeAppLock(lockRaw)
		if err != nil {
			t.Fatal(err)
		}
		return []string{path, lockPath}, appShadowSHA(lockRaw), d.Operations[checker]
	}
	beforeManifest := manifest(0, false)
	afterManifest := manifest(1, true)
	before, beforePin, beforePlan := lock("before", beforeManifest)
	after, afterPin, afterPlan := lock("after", afterManifest)
	args := func(a []string, ap string, b []string, bp string) []string {
		return []string{"compare-app-contracts", "--baseline", a[0], a[1], ap, "--candidate", b[0], b[1], bp}
	}
	comparison := run(nil, "", args(before, beforePin, after, afterPin)...)
	want := appContractCompareReport{
		Schema: 1, Status: "changed", BaselineLockSHA256: beforePin, CandidateLockSHA256: afterPin,
		StructuralChanged: true, SharedRoutePlanChanged: true, Routes: []appContractRouteChange{
			{"POST", "/check", []string{"plan_changed"}},
			{"POST", "/new", []string{"added"}},
			{"POST", "/old", []string{"removed"}},
			{"POST", "/report", []string{"request_schema_changed", "response_media_changed", "response_schema_changed", "plan_changed"}},
		},
	}
	decode := func(raw []byte, want appContractCompareReport) {
		t.Helper()
		expected, err := json.Marshal(want)
		if err != nil || !bytes.Equal(raw, append(expected, '\n')) {
			t.Fatalf("expected exact metadata only: %v\n%s\n%s", err, raw, expected)
		}
	}
	decode(comparison, want)
	if repeated := run(nil, "", args(before, beforePin, after, afterPin)...); !bytes.Equal(comparison, repeated) {
		t.Fatal("comparison is not deterministic")
	}
	zero := appContractCompareReport{Schema: 1, Status: "unchanged", BaselineLockSHA256: beforePin,
		CandidateLockSHA256: beforePin, Routes: []appContractRouteChange{}}
	decode(run(nil, "", args(before, beforePin, before, beforePin)...), zero)
	whitespace, whitespacePin, _ := lock("whitespace", append(beforeManifest, '\n'))
	zero.CandidateLockSHA256 = whitespacePin
	decode(run(nil, "", args(before, beforePin, whitespace, whitespacePin)...), zero)
	run(nil, al.Conflict, args(before, beforePin, after, strings.Repeat("9", 64))...)
	stale := []string{write("stale.json", append(afterManifest, '\n')), after[1]}
	run(nil, al.Conflict, args(before, beforePin, stale, afterPin)...)

	// Separate, explicit invocations demonstrate a numerical behavior change the
	// compile-only /check route can flag but cannot itself measure.
	for _, tc := range []struct {
		files              []string
		lock, plan, result string
	}{{before, beforePin, beforePlan, "9223372036854775806"},
		{after, afterPin, afterPlan, "9223372036854775807"}} {
		raw := run([]byte(`{"n":9223372036854775806}`), "", "app-invoke", tc.files[0], "POST", "/check",
			"--lock", tc.files[1], "--lock-sha256", tc.lock, "--expect-plan", tc.plan)
		if string(raw) != `{"value":`+tc.result+"}\n" {
			t.Fatal("unexpected exact independently executed result", string(raw))
		}
	}
}
