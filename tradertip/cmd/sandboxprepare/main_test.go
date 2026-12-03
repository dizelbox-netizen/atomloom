package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type prepareFixture struct {
	mode           string
	called, closed bool
	crash          bool
}

func (c *prepareFixture) Prepare(ctx context.Context, record func(broker.SandboxProvisionEvent) error) (broker.SandboxProvisionResult, error) {
	c.called = true
	r := broker.SandboxProvisionResult{Schema: "sandbox-test-account-v1", Environment: "SANDBOX", Endpoint: broker.EndpointSandbox,
		AccountID: "00000000-0000-4000-8000-000000000002", Ready: true, Created: true, Funded: true, CreateAttempts: 1, FundingAttempts: 1, RPCAttempts: 8, FundingRUB: broker.SandboxTestAccountFundingRUB}
	if err := record(broker.SandboxProvisionEvent{Phase: "CREATE_PREPARED", At: time.Now(), FundingRUB: broker.SandboxTestAccountFundingRUB}); err != nil {
		return r, err
	}
	if err := record(broker.SandboxProvisionEvent{Phase: "CREATE_ACKNOWLEDGED", At: time.Now(), AccountID: r.AccountID, FundingRUB: broker.SandboxTestAccountFundingRUB}); err != nil {
		return r, err
	}
	if c.crash {
		os.Exit(73)
	}
	if c.mode == "refusal" {
		r.Ready = false
		r.Failure = "fixture_refusal"
		return r, errors.New("private-secret")
	}
	if c.mode == "authority" {
		r.ExecutionAuthorized = true
	}
	if c.mode == "production" {
		r.Environment = "LIVE"
	}
	if c.mode == "incomplete" {
		r.RPCAttempts = 7
	}
	return r, nil
}
func (c *prepareFixture) Close() error {
	c.closed = true
	if c.mode == "close" {
		return errors.New("private-secret")
	}
	return nil
}

func newPreparePath(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, "new-account")
}

func TestSandboxPrepareRejectsUnsafeOptionsBeforeCredentials(t *testing.T) {
	for _, args := range [][]string{nil, {"--create"}, {"--out=/unused"}, {"--create", "--out=relative"}, {"--create", "--out=/a/../b"},
		{"--create", "--out=/unused", "--endpoint=" + broker.EndpointProd}, {"--create", "--out=/unused", "--account=existing"},
		{"--create", "--out=/unused", "--amount=2000000"}, {"--create", "--out=/unused", "--token=private-secret"},
		{"--create", "--out=/unused", "--live"}} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), args, &out, &errOut, func(string) string { t.Fatal("credential accessed"); return "" }, func(context.Context, string) (preparer, error) { t.Fatal("connection attempted"); return nil, nil })
		if code != 2 || out.Len() != 0 || strings.Contains(errOut.String(), "private-secret") {
			t.Fatal("unsafe arguments accepted", code, errOut.String())
		}
	}
}

func TestSandboxPrepareDurablePrivateArtifactsAndSanitizedSummary(t *testing.T) {
	for _, mode := range []string{"pass", "refusal", "authority", "production", "incomplete", "close", "connect", "missing"} {
		t.Run(mode, func(t *testing.T) {
			dir := newPreparePath(t)
			c := &prepareFixture{mode: mode}
			var out, errOut bytes.Buffer
			code := run(context.Background(), []string{"--create", "--out", dir}, &out, &errOut, func(key string) string {
				if key != "TINKOFF_TOKEN" {
					t.Fatal("unexpected environment access")
				}
				if mode == "missing" {
					return ""
				}
				return "private-secret"
			},
				func(ctx context.Context, token string) (preparer, error) {
					if token != "private-secret" {
						t.Fatal("wrong credential")
					}
					if _, ok := ctx.Deadline(); !ok {
						t.Fatal("unbounded lifecycle")
					}
					if mode == "connect" {
						return nil, errors.New("private-secret")
					}
					return c, nil
				})
			want := 3
			if mode == "pass" {
				want = 0
			}
			if mode == "connect" || mode == "missing" {
				want = 2
			}
			if code != want || strings.Contains(out.String()+errOut.String(), "private-secret") || strings.Contains(out.String(), "00000000-0000-4000-8000-000000000002") {
				t.Fatal("unsafe summary", code, out.String(), errOut.String())
			}
			info, err := os.Stat(dir)
			if err != nil || info.Mode().Perm() != 0700 {
				t.Fatal("output directory not private")
			}
			for _, entry := range []string{"events.jsonl", "result.json"} {
				p := filepath.Join(dir, entry)
				raw, err := os.ReadFile(p)
				if entry == "result.json" && (mode == "connect" || mode == "missing") {
					if err == nil {
						t.Fatal("unconnected attempt published result")
					}
					continue
				}
				if err != nil || strings.Contains(string(raw), "private-secret") {
					t.Fatal("invalid private artifact", entry, err)
				}
				info, _ := os.Stat(p)
				if info.Mode().Perm() != 0600 {
					t.Fatal("artifact not private")
				}
				if entry == "result.json" {
					var v struct {
						Result broker.SandboxProvisionResult `json:"result"`
					}
					if json.Unmarshal(raw, &v) != nil || v.Result.Ready != (mode == "pass") {
						t.Fatal("unsafe readiness persisted", string(raw))
					}
				}
			}
			if mode != "connect" && mode != "missing" && (!c.called || !c.closed) {
				t.Fatal("connection leaked")
			}
			before, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
			code = run(context.Background(), []string{"--create", "--out", dir}, io.Discard, io.Discard, func(string) string { t.Fatal("retry accessed credential"); return "" }, func(context.Context, string) (preparer, error) { t.Fatal("retry connected"); return nil, nil })
			after, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
			if code != 2 || !bytes.Equal(before, after) {
				t.Fatal("existing attempt overwritten")
			}
		})
	}
}

func TestSandboxPrepareCrashAfterCreationRetainsIntentAndProhibitsRetry(t *testing.T) {
	if os.Getenv("TRADERTIP_PREPARE_CRASH_CHILD") == "1" {
		dir := os.Getenv("TRADERTIP_PREPARE_CRASH_OUTPUT")
		code := run(context.Background(), []string{"--create", "--out", dir}, io.Discard, io.Discard, func(string) string { return "fixture-secret" }, func(context.Context, string) (preparer, error) { return &prepareFixture{crash: true}, nil })
		os.Exit(code)
		return
	}
	dir := newPreparePath(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSandboxPrepareCrashAfterCreationRetainsIntentAndProhibitsRetry$")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "TRADERTIP_PREPARE_CRASH_CHILD=1", "TRADERTIP_PREPARE_CRASH_OUTPUT=" + dir}
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatal("child did not die at intended boundary", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	if len(lines) != 3 || !bytes.Contains(lines[2], []byte("CREATE_ACKNOWLEDGED")) {
		t.Fatal("created account acknowledgement not durable", string(raw))
	}
	if _, err := os.Stat(filepath.Join(dir, "result.json")); !os.IsNotExist(err) {
		t.Fatal("crash published complete result")
	}
	code := run(context.Background(), []string{"--create", "--out", dir}, io.Discard, io.Discard, func(string) string { t.Fatal("crash retry accessed credential"); return "" }, func(context.Context, string) (preparer, error) { t.Fatal("crash retried mutation"); return nil, nil })
	if code != 2 {
		t.Fatal("crash retry accepted")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if !bytes.Equal(raw, after) {
		t.Fatal("crash evidence overwritten")
	}
}

func TestSandboxPrepareRefusesSymlinkOutputParent(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(link, "attempt")} {
		code := run(context.Background(), []string{"--create", "--out", dir}, io.Discard, io.Discard, func(string) string { t.Fatal("unsafe output accessed credential"); return "" }, func(context.Context, string) (preparer, error) { t.Fatal("unsafe output connected"); return nil, nil })
		if code != 2 {
			t.Fatal("unsafe output accepted")
		}
	}
}
