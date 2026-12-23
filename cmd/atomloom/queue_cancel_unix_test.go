//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStockQueueCancelVsRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds stock CLI")
	}
	root := t.TempDir()
	binary := filepath.Join(root, "atomloom")
	ctx, stop := context.WithTimeout(t.Context(), 90*time.Second)
	defer stop()
	build := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-p=1", "-buildvcs=false", "-mod=readonly", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOFLAGS=", "GOAUTH=off", "GOPRIVATE=", "GONOPROXY=none", "GONOSUMDB=none", "GOVCS=*:off", "GOMAXPROCS=2")
	if raw, e := build.CombinedOutput(); e != nil {
		t.Fatalf("offline build: %v: %s", e, raw)
	}

	type reply struct {
		stdout, stderr []byte
		err            error
	}
	call := func(args ...string) reply {
		c := exec.CommandContext(ctx, binary, args...)
		c.Dir = root
		var stderr bytes.Buffer
		c.Stderr = &stderr
		raw, e := c.Output()
		return reply{raw, stderr.Bytes(), e}
	}
	ok := func(r reply, out any) {
		t.Helper()
		if r.err != nil || len(r.stderr) != 0 || json.Unmarshal(r.stdout, out) != nil {
			t.Fatal(r.err, string(r.stderr), string(r.stdout))
		}
	}
	code := func(r reply, want string) {
		t.Helper()
		var envelope struct{ Code string }
		c, ok := r.err.(*exec.ExitError)
		if !ok || c.ExitCode() != 1 || len(r.stdout) != 0 || json.Unmarshal(r.stderr, &envelope) != nil ||
			envelope.Code != want {
			t.Fatal(r.err, string(r.stderr), string(r.stdout), want)
		}
	}
	jobFile := filepath.Join(root, "job.json")
	if e := os.WriteFile(jobFile, []byte(queueTestJob), 0600); e != nil {
		t.Fatal(e)
	}
	submit := func(dir, file string) queueCLIIdentityReceipt {
		var out queueCLIIdentityReceipt
		reply := call("queue-submit", "--dir", dir, "--job", file, "--include-identity")
		ok(reply, &out)
		var fields map[string]json.RawMessage
		ok(reply, &fields)
		if len(fields) != 5 {
			t.Fatal("unexpected fields in detached submission receipt")
		}
		if out.Job != "exact" || out.Status != "queued" || out.Attempt != 0 || out.Code != "" ||
			!formulaPin(out.PlanSHA256) || !formulaPin(out.TaskSHA256) {
			t.Fatal(out)
		}
		return out
	}
	cancelArgs := func(dir, plan, task, attempt string) []string {
		return []string{"queue-cancel", "--dir", dir, "--job", "exact", "--expect-plan", plan, "--expect-task", task, "--attempt", attempt}
	}
	dir, alt, missing := filepath.Join(root, "queue"), filepath.Join(root, "alternate"), filepath.Join(root, "missing")
	p := submit(dir, jobFile)
	altFile := filepath.Join(root, "alternate.json")
	if e := os.WriteFile(altFile, []byte(strings.Replace(queueTestJob, "9223372036854775807", "1", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	q := submit(alt, altFile)
	if p.PlanSHA256 != q.PlanSHA256 || p.TaskSHA256 == q.TaskSHA256 {
		t.Fatal("invalid different-task fixture")
	}
	code(call(cancelArgs(missing, p.PlanSHA256, p.TaskSHA256, "0")...), "source_unavailable")
	if _, e := os.Lstat(missing); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	empty := filepath.Join(root, "empty")
	if e := os.Mkdir(empty, 0700); e != nil {
		t.Fatal(e)
	}
	code(call(cancelArgs(empty, p.PlanSHA256, p.TaskSHA256, "0")...), "source_unavailable")
	if items, e := os.ReadDir(empty); e != nil || len(items) != 0 {
		t.Fatal(items, e)
	}
	links := filepath.Join(root, "symlink")
	if e := os.Symlink(dir, links); e != nil {
		t.Fatal(e)
	}
	code(call(cancelArgs(links, p.PlanSHA256, p.TaskSHA256, "0")...), "policy_denied")
	read := func() []byte {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(dir, "state.json"))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	before := read()
	code(call(cancelArgs(dir, p.PlanSHA256, q.TaskSHA256, "0")...), "conflict")
	code(call(cancelArgs(dir, p.PlanSHA256, p.TaskSHA256, "1")...), "conflict")
	code(call(cancelArgs(dir, p.PlanSHA256, p.TaskSHA256, "00")...), "invalid_input")
	if !bytes.Equal(before, read()) {
		t.Fatal("refusal changed durable bytes")
	}

	barrier := make(chan struct{})
	cancelled, ran := make(chan reply, 1), make(chan reply, 1)
	go func() { <-barrier; cancelled <- call(cancelArgs(dir, p.PlanSHA256, p.TaskSHA256, "0")...) }()
	go func() { <-barrier; ran <- call("queue-run", "--dir", dir, "--node", "local-a", "--limit", "1") }()
	close(barrier)
	cancelReply, runReply := <-cancelled, <-ran
	var status struct {
		Status  string
		Attempt int
	}
	ok(call("queue-job-status", "--dir", dir, "--job", "exact"), &status)
	result := call("queue-result", "--dir", dir, "--job", "exact")
	switch status.Status {
	case "canceled":
		var cancel queueCLIReceipt
		ok(cancelReply, &cancel)
		var fields map[string]json.RawMessage
		ok(cancelReply, &fields)
		if len(fields) != 4 {
			t.Fatal("unexpected fields in detached cancellation receipt")
		}
		if status.Attempt != 0 || cancel != (queueCLIReceipt{"exact", 0, "canceled", "canceled"}) {
			t.Fatal(status, cancel)
		}
		if runReply.err != nil {
			code(runReply, "conflict")
		} else {
			var report queueCLIReport
			ok(runReply, &report)
			if report.Processed != 0 || len(report.Receipts) != 0 {
				t.Fatal(report)
			}
		}
		code(result, "source_unavailable")
	case "succeeded":
		code(cancelReply, "conflict")
		var report queueCLIReport
		ok(runReply, &report)
		if status.Attempt != 1 || report.Processed != 1 || len(report.Receipts) != 1 ||
			report.Receipts[0] != (queueCLIReceipt{"exact", 1, "succeeded", ""}) {
			t.Fatal(status, report)
		}
		if result.err != nil || len(result.stderr) != 0 ||
			string(result.stdout) != "{\"job\":\"exact\",\"status\":\"succeeded\",\"result\":{\"result\":9223372036854775807}}\n" {
			t.Fatal(result)
		}
	default:
		t.Fatal("expected a single terminal outcome", status)
	}
	t.Logf("fresh terminal status: %s", status.Status)
	before = read()
	code(call(cancelArgs(dir, p.PlanSHA256, p.TaskSHA256, "0")...), "conflict")
	if !bytes.Equal(before, read()) {
		t.Fatal("terminal repeat changed durable bytes")
	}
}
