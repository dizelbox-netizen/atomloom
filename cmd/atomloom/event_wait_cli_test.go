//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestEventWaitCLISubprocess(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and executes the standalone CLI")
	}
	dir := t.TempDir()
	fixture, e := filepath.Abs("../../examples/event-wait-cli")
	if e != nil {
		t.Fatal(e)
	}
	artifact := func(name string) string { return filepath.Join(fixture, name) }
	decode := func(b []byte) al.Inputs {
		t.Helper()
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		m, ok := v.(al.Inputs)
		if !ok {
			t.Fatalf("not an object: %s", b)
		}
		return m
	}
	read := func(path string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return decode(b)
	}
	store := filepath.Join(dir, "store")
	if e := os.Mkdir(store, 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	binary := filepath.Join(dir, "atomloom")
	build := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-p=1", "-buildvcs=false", "-mod=readonly", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOFLAGS=", "GOAUTH=off", "GOPRIVATE=", "GONOPROXY=none", "GONOSUMDB=none", "GOVCS=*:off", "GOMAXPROCS=2")
	if b, e := build.CombinedOutput(); e != nil {
		t.Fatalf("offline CLI build: %v\n%s", e, b)
	}
	now := time.Now().UTC()
	due := now.Add(-time.Minute).Format(time.RFC3339Nano)
	deadline := now.Add(5 * time.Minute).Format(time.RFC3339Nano)
	template := read(artifact("event.template.json"))
	template["time"] = now.Add(-time.Second).Format(time.RFC3339Nano)
	source, kind := template["source"].(string), template["type"].(string)
	id := "inventory-reconciliation"
	formula := artifact("flow.loom.json")
	storeArgs := []string{"--store", store, "--id", id}
	expect := read(artifact("expected.json"))
	write := func(name string, v al.Inputs) string {
		t.Helper()
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		path := filepath.Join(dir, name)
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	good := write("good.json", template)
	template["source"] = "urn:synthetic:unmatched"
	wrong := write("wrong-source.json", template)
	template["source"] = source
	template["data"].(al.Inputs)["item"] = "altered inventory item"
	replay := write("altered-replay.json", template)
	invoke := func(op string, args []string, code al.Code) al.Inputs {
		t.Helper()
		argv := append([]string{op}, args...)
		argv = append(argv, storeArgs...)
		cmd := exec.CommandContext(ctx, binary, argv...)
		cmd.Dir = dir
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if code != "" {
			if err == nil || stdout.Len() != 0 {
				t.Fatalf("%s unexpectedly published stdout: %s", op, stdout.String())
			}
			v := decode(stderr.Bytes())
			if v["code"] != string(code) {
				t.Fatalf("%s error: %s; want %s", op, stderr.String(), code)
			}
			return v
		}
		if err != nil || stderr.Len() != 0 {
			t.Fatalf("%s: %v: %s", op, err, stderr.String())
		}
		if op != "event-result" && (bytes.Contains(stdout.Bytes(), []byte("sample inventory item")) || bytes.Contains(stdout.Bytes(), []byte("9223372036854775807"))) {
			t.Fatalf("%s disclosed event data", op)
		}
		report := decode(stdout.Bytes())
		if op != "event-result" {
			allowed := 4
			if op == "event-signal" || (op == "event-status" && len(args) > 0) {
				allowed++
			}
			hash, ok := report["plan_sha256"].(string)
			if len(report) != allowed || !ok || len(hash) != 64 || report["id"] != id {
				t.Fatalf("%s returned unexpected report fields: %v", op, report)
			}
		}
		return report
	}
	revision := func(report al.Inputs) string {
		t.Helper()
		rev, ok := report["revision"].(int64)
		if !ok || rev <= 0 {
			t.Fatalf("missing revision: %v", report)
		}
		return fmt.Sprint(rev)
	}
	state := func(report al.Inputs, want string) {
		t.Helper()
		if report["status"] != want {
			t.Fatalf("wrong status %v, want %s", report, want)
		}
	}
	armed := invoke("event-arm", []string{formula, "--source", source, "--type", kind, "--not-before", due, "--deadline", deadline}, "")
	state(armed, "waiting")
	initial := revision(armed)
	state(invoke("event-status", nil, ""), "waiting")
	snapshot := func() []byte {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(store, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	checkGate := func(at time.Time, phase string, accepted bool, wantStatus, wantRevision string) {
		t.Helper()
		report := invoke("event-status", []string{"--at", at.Format(time.RFC3339Nano)}, "")
		state(report, wantStatus)
		want := al.Inputs{"as_of": at.UTC().Format(time.RFC3339Nano), "not_before": due, "deadline": deadline, "phase": phase, "accepted": accepted}
		if revision(report) != wantRevision || !reflect.DeepEqual(report["event_gate"], want) {
			t.Fatalf("gate report %v, want %v with revision %s", report, want, wantRevision)
		}
	}
	before := snapshot()
	checkGate(now.Add(-time.Minute-time.Nanosecond), "not_open", false, "waiting", initial)
	checkGate(now.Add(-time.Minute), "waiting", false, "waiting", initial)
	checkGate(now.Add(5*time.Minute-time.Nanosecond), "waiting", false, "waiting", initial)
	checkGate(now.Add(5*time.Minute), "expired", false, "waiting", initial)
	invoke("event-status", []string{"--at", "not-a-timestamp"}, al.Invalid)
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("gate projection changed waiting state")
	}
	invoke("event-result", nil, al.Conflict)
	invoke("event-signal", []string{formula, "--revision", initial, "--event", wrong}, al.Denied)
	queued := invoke("event-signal", []string{formula, "--revision", initial, "--event", good}, "")
	state(queued, "queued")
	before = snapshot()
	checkGate(now.Add(6*time.Minute), "matched", true, "queued", revision(queued))
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("gate projection changed accepted state")
	}
	if queued["accepted"] != true {
		t.Fatalf("signal not accepted: %v", queued)
	}
	invoke("event-tick", []string{formula, "--revision", initial}, al.Conflict)
	queuedRev := revision(queued)
	completed := invoke("event-tick", []string{formula, "--revision", queuedRev}, "")
	state(completed, "succeeded")
	state(invoke("event-status", nil, ""), "succeeded")
	invoke("event-tick", []string{formula, "--revision", queuedRev}, al.Conflict)
	duplicate := invoke("event-signal", []string{formula, "--revision", initial, "--event", good}, "")
	state(duplicate, "succeeded")
	if duplicate["accepted"] != false || revision(duplicate) != revision(completed) {
		t.Fatalf("replay changed completed run: %v", duplicate)
	}
	invoke("event-signal", []string{formula, "--revision", revision(completed), "--event", replay}, al.Conflict)
	got := invoke("event-result", nil, "")
	if !reflect.DeepEqual(got, expect) {
		t.Fatalf("result %v, want %v", got, expect)
	}

	// Reuse the same built program, but start each operation in a fresh
	// process. Source and portable JSON must bind to the same compiled identity.
	id = "portable-inventory"
	storeArgs = []string{"--store", store, "--id", id}
	sourcePath := artifact("bundle.loom")
	sourceBytes, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	changedPath := filepath.Join(dir, "changed.loom")
	changed := strings.Replace(string(sourceBytes), `text = $inputs.item`, `text = "fixed replacement"`, 1)
	if changed == string(sourceBytes) {
		t.Fatal("fixture no longer has nested trim")
	}
	if err := os.WriteFile(changedPath, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	compile := exec.CommandContext(ctx, binary, "compile-text", sourcePath)
	compiled, err := compile.Output()
	if err != nil {
		t.Fatal(err)
	}
	converted := write("portable.json", decode(compiled))
	armed = invoke("event-arm", []string{sourcePath, "--source", source, "--type", kind, "--not-before", due, "--deadline", deadline}, "")
	state(armed, "waiting")
	initial = revision(armed)
	before = snapshot()
	invoke("event-signal", []string{changedPath, "--revision", initial, "--event", good}, al.Version)
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("changed nested definition altered waiting run")
	}
	queued = invoke("event-signal", []string{converted, "--revision", initial, "--event", good}, "")
	state(queued, "queued")
	queuedRev = revision(queued)
	before = snapshot()
	invoke("event-tick", []string{changedPath, "--revision", queuedRev}, al.Version)
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("changed nested definition altered queued run")
	}
	completed = invoke("event-tick", []string{converted, "--revision", queuedRev}, "")
	state(completed, "succeeded")
	if got := invoke("event-result", nil, ""); !reflect.DeepEqual(got, expect) {
		t.Fatalf("portable result %v, want %v", got, expect)
	}

	{
		portablePin := completed["plan_sha256"].(string)
		// Independent fixture pin, not read from whichever run is selected.
		const pin = "e7c728bae6ba105a50caee30ad84365124761ed401e5e7044acc5a6202fb9ff3"
		cancelArgs := func(rev string) []string {
			return []string{formula, "--revision", rev, "--expect-plan", pin}
		}
		selectRun := func(runID string) {
			id = runID
			storeArgs = []string{"--store", store, "--id", id}
		}
		arm := func(id string) al.Inputs {
			selectRun(id)
			r := invoke("event-arm", []string{formula, "--source", source, "--type", kind,
				"--not-before", due, "--deadline", deadline, "--expect-plan", pin}, "")
			state(r, "waiting")
			return r
		}
		unchanged := func(before []byte) {
			t.Helper()
			if !bytes.Equal(before, snapshot()) {
				t.Fatal("refusal or read-only replay modified event store")
			}
		}

		missing := filepath.Join(dir, "cancel-missing-store")
		storeArgs = []string{"--store", missing, "--id", "missing"}
		invoke("event-cancel", cancelArgs("1"), al.Unavailable)
		if _, err := os.Lstat(missing); !os.IsNotExist(err) {
			t.Fatal("cancel initialized a missing store", err)
		}

		waiting := arm("cancel-waiting")
		old := snapshot()
		invoke("event-cancel", []string{formula, "--revision", revision(waiting)}, al.Invalid)
		invoke("event-cancel", []string{formula, "--revision", revision(waiting), "--expect-plan", strings.Repeat("0", 64)}, al.Version)
		invoke("event-cancel", []string{converted, "--revision", revision(waiting), "--expect-plan", portablePin}, al.Version)
		invoke("event-cancel", cancelArgs("01"), al.Invalid)
		invoke("event-cancel", cancelArgs("2"), al.Conflict)
		unchanged(old)
		stopped := invoke("event-cancel", cancelArgs(revision(waiting)), "")
		state(stopped, "canceled")
		if stopped["plan_sha256"] != pin || revision(stopped) != "2" {
			t.Fatal(stopped)
		}
		old = snapshot()
		invoke("event-signal", []string{formula, "--revision", revision(stopped), "--event", good}, al.Conflict)
		invoke("event-cancel", cancelArgs(revision(stopped)), al.Conflict)
		unchanged(old)

		waiting = arm("cancel-queued")
		queuedEvent := read(good)
		const label = "synthetic-cancel-unique-marker"
		queuedEvent["data"].(al.Inputs)["item"] = label
		stagedEvent := write("cancel-queued.json", queuedEvent)
		queued := invoke("event-signal", []string{formula, "--revision", revision(waiting), "--event", stagedEvent}, "")
		state(queued, "queued")
		old = snapshot()
		if !bytes.Contains(old, []byte(label)) {
			t.Fatal("fixture payload was not staged")
		}
		invoke("event-cancel", cancelArgs(revision(waiting)), al.Conflict)
		unchanged(old)
		stopped = invoke("event-cancel", cancelArgs(revision(queued)), "")
		state(stopped, "canceled")
		if revision(stopped) != "3" || bytes.Contains(snapshot(), []byte(label)) {
			t.Fatal("cancellation did not clear the staged input", stopped)
		}
		old = snapshot()
		repeated := invoke("event-signal", []string{formula, "--revision", revision(waiting), "--event", stagedEvent}, "")
		state(repeated, "canceled")
		if repeated["accepted"] != false || revision(repeated) != revision(stopped) {
			t.Fatal("already accepted delivery revived the canceled run", repeated)
		}
		queuedEvent["data"].(al.Inputs)["item"] = "changed-synthetic-cancel"
		invoke("event-signal", []string{formula, "--revision", revision(stopped), "--event",
			write("cancel-replay-altered.json", queuedEvent)}, al.Conflict)
		invoke("event-tick", []string{formula, "--revision", revision(stopped)}, al.Conflict)
		invoke("event-result", nil, al.Conflict)
		invoke("event-cancel", cancelArgs(revision(stopped)), al.Conflict)
		unchanged(old)

		// Model a durable lease left by a running synthetic event without
		// starting its handler. The actual stock command must refuse it.
		activeID := "cancel-running-fixture"
		waiting = arm(activeID)
		queued = invoke("event-signal", []string{formula, "--revision", revision(waiting), "--event", good}, "")
		activeStore, closeActive, err := openExistingEventStore(store)
		if err != nil {
			t.Fatal(err)
		}
		var active process.Run
		err = activeStore.Update(func(s *al.State) error {
			key := "run/" + activeID
			if err := json.Unmarshal(s.Data[key], &active); err != nil {
				return err
			}
			active.Status, active.Revision, active.LeaseUntil = process.Running, active.Revision+1, now.Add(time.Minute)
			active.Remaining--
			raw, err := json.Marshal(active)
			if err == nil {
				s.Data[key] = raw
			}
			return err
		})
		closeActive()
		if err != nil {
			t.Fatal(err)
		}
		old = snapshot()
		invoke("event-cancel", cancelArgs(fmt.Sprint(active.Revision)), al.Conflict)
		unchanged(old)

		waiting = arm("cancel-unaffected")
		queued = invoke("event-signal", []string{formula, "--revision", revision(waiting), "--event", good}, "")
		completed = invoke("event-tick", []string{formula, "--revision", revision(queued)}, "")
		state(completed, "succeeded")
		if got := invoke("event-result", nil, ""); !reflect.DeepEqual(got, expect) {
			t.Fatal("independent pure run changed", got)
		}
		old = snapshot()
		invoke("event-cancel", cancelArgs(revision(completed)), al.Conflict)
		unchanged(old)

		// Seed only a synthetic ordinary process run using the public Go API.
		// It shares the Store, but it is not an event run.
		raw, err := os.ReadFile(formula)
		if err != nil {
			t.Fatal(err)
		}
		p, err := (al.Compiler{Atoms: std.Registry().Snapshot()}).CompileJSON(raw)
		if err != nil {
			t.Fatal(err)
		}
		db, closeStore, err := openExistingEventStore(store)
		if err != nil {
			t.Fatal(err)
		}
		ordinary := "cancel-ordinary-process"
		_, err = (process.Host{DB: db}).Start(ordinary, p, 1, 1)
		closeStore()
		if err != nil {
			t.Fatal(err)
		}
		old = snapshot()
		selectRun(ordinary)
		invoke("event-cancel", cancelArgs("1"), al.Denied)
		unchanged(old)
	}

	{
		const pin = "e7c728bae6ba105a50caee30ad84365124761ed401e5e7044acc5a6202fb9ff3"
		id = "cancel-tick-same-revision"
		storeArgs = []string{"--store", store, "--id", id}
		waiting := invoke("event-arm", []string{formula, "--expect-plan", pin, "--source", source,
			"--type", kind, "--not-before", due, "--deadline", deadline}, "")
		queued := invoke("event-signal", []string{formula, "--expect-plan", pin, "--revision",
			revision(waiting), "--event", good}, "")
		if queued["status"] != "queued" || queued["accepted"] != true || queued["plan_sha256"] != pin {
			t.Fatal("fixture not queued at the reviewed identity", queued)
		}
		type outcome struct {
			op              string
			out, diagnostic []byte
			err             error
		}
		start, ready, done := make(chan struct{}), make(chan struct{}, 2), make(chan outcome, 2)
		qrev := revision(queued)
		for _, op := range []string{"event-cancel", "event-tick"} {
			argv := append([]string{op, formula, "--revision", qrev, "--expect-plan", pin}, storeArgs...)
			go func(op string, argv []string) {
				cmd := exec.CommandContext(ctx, binary, argv...)
				cmd.Dir = dir
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				ready <- struct{}{}
				<-start
				e := cmd.Run()
				done <- outcome{op, stdout.Bytes(), stderr.Bytes(), e}
			}(op, argv)
		}
		<-ready
		<-ready
		close(start)
		first, second := <-done, <-done
		winner, loser := first, second
		if winner.err != nil {
			winner, loser = loser, winner
		}
		if winner.err != nil || len(winner.diagnostic) != 0 || loser.err == nil || len(loser.out) != 0 {
			t.Fatalf("expected one winner and one refusal: %+v %+v", first, second)
		}
		exit, ok := loser.err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 1 || decode(loser.diagnostic)["code"] != string(al.Conflict) {
			t.Fatalf("%s did not report an ordinary lock/revision conflict: %v %s",
				loser.op, loser.err, loser.diagnostic)
		}

		want, next := "canceled", queued["revision"].(int64)+1
		if winner.op == "event-tick" {
			want, next = "succeeded", next+1 // Running and terminal commits.
		}
		receipt := decode(winner.out)
		expected := al.Inputs{"id": id, "status": want, "revision": next, "plan_sha256": pin}
		if !reflect.DeepEqual(receipt, expected) {
			t.Fatalf("winning %s receipt %v, want %v", winner.op, receipt, expected)
		}
		after := snapshot()
		if readBack := invoke("event-status", nil, ""); !reflect.DeepEqual(readBack, expected) {
			t.Fatalf("fresh durable read disagrees with %s: %v", winner.op, readBack)
		}
		if want == "canceled" {
			invoke("event-result", nil, al.Conflict)
		} else if got := invoke("event-result", nil, ""); !reflect.DeepEqual(got, expect) {
			t.Fatalf("winning tick lost the exact output: %v", got)
		}
		replay := invoke("event-signal", []string{formula, "--revision", revision(waiting),
			"--expect-plan", pin, "--event", good}, "")
		expected["accepted"] = false
		if !reflect.DeepEqual(replay, expected) || !bytes.Equal(snapshot(), after) {
			t.Fatal("durable read or accepted-event redelivery changed the winning state", replay)
		}
		t.Logf("same-revision stock event race: %s committed %s; %s conflict", winner.op, want, loser.op)
	}
}
