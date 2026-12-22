//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/jobs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestWatchInspectHeldWriter(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	const raw = `loom 1;
formula synthetic;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
output state = $inputs.state;
output result = $inputs.config;
`
	root := t.TempDir()
	formula := filepath.Join(root, "formula.loom")
	initial := filepath.Join(root, "initial.json")
	config := filepath.Join(root, "config.json")
	for path, content := range map[string]string{formula: raw, initial: `{"opaque":"state-not-for-reply"}`, config: `{"opaque":"result-not-for-reply"}`} {
		if e := os.WriteFile(path, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	plan, e := textdsl.CompileWorkflowDocument([]byte(raw), al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(root, "store")
	base := []string{"watch", formula, "--state-dir", dir, "--every", "10s", "--expect-plan", plan.Hash(), "--initial", initial, "--config", config}
	call := func(args []string, out *bytes.Buffer) error {
		t.Helper()
		if binary := os.Getenv("ATOMLOOM_TEST_STOCK_WATCH_CLI"); binary != "" {
			c := exec.CommandContext(ctx, binary, args...)
			var stderr bytes.Buffer
			c.Stdout, c.Stderr = out, &stderr
			if e := c.Run(); e != nil {
				for _, code := range []al.Code{al.Invalid, al.Unavailable, al.Version, al.Conflict} {
					if bytes.Contains(stderr.Bytes(), []byte(`"code":"`+string(code)+`"`)) {
						return al.Reject(code)
					}
				}
				t.Fatal(e, stderr.String())
			}
			return nil
		}
		return watch(ctx, args, out)
	}
	inspect := func(args []string, asOf, want string, code al.Code) {
		t.Helper()
		var out bytes.Buffer
		e := call(append(append([]string{}, args...), "--inspect", "--as-of", asOf), &out)
		if code != "" {
			if !al.Is(e, code) || out.Len() != 0 {
				t.Fatal(out.String(), e, code)
			}
			return
		}
		if e != nil || out.String() != want+"\n" {
			t.Fatal(out.String(), e, want)
		}
	}
	inspect(base, "205", "", al.Unavailable)
	if _, e := os.Lstat(dir); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	store, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	j, e := jobs.NewCompiled(store, plan, jobs.Spec{ID: "synthetic", Every: 10 * time.Second,
		Initial: al.Inputs{"opaque": "state-not-for-reply"}, Config: al.Inputs{"opaque": "result-not-for-reply"}})
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []int64{100, 170} {
		if _, ran, e := j.Tick(ctx, time.Unix(s, 0)); e != nil || !ran {
			t.Fatal(ran, e)
		}
	}
	file := filepath.Join(dir, "state.json")
	before, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	inspect(base, "179", `{"ticks":2,"succeeded":2,"failed":0,"last_slot":170,"next_due":180,"eligible_slot":null,"coalesced":0}`, "")
	inspect(base, "180", `{"ticks":2,"succeeded":2,"failed":0,"last_slot":170,"next_due":180,"eligible_slot":180,"coalesced":0}`, "")
	inspect(base, "205", `{"ticks":2,"succeeded":2,"failed":0,"last_slot":170,"next_due":180,"eligible_slot":200,"coalesced":2}`, "")
	stale := append([]string{}, base...)
	stale[5] = "11s"
	inspect(stale, "205", "", al.Conflict)
	var out bytes.Buffer
	if e := call(append(append([]string{}, base...), "--inspect", "--as-of", "205", "--status"), &out); !al.Is(e, al.Invalid) || out.Len() != 0 {
		t.Fatal(out.String(), e)
	}
	if e := call(append(append([]string{}, base...), "--inspect", "--as-of", "205", "--addr", ""), &out); !al.Is(e, al.Invalid) || out.Len() != 0 {
		t.Fatal(out.String(), e)
	}
	stale = append([]string{}, base...)
	stale[7] = strings.Repeat("0", 64)
	inspect(stale, "205", "", al.Version)
	if e := call(append(append([]string{}, base...), "--status"), &out); !al.Is(e, al.Conflict) || out.Len() != 0 {
		t.Fatal("legacy status should still use owner lock", out.String(), e)
	}
	after, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(after, before) {
		t.Fatal("snapshot changed", e)
	}
	// Inject inconsistent metadata only into this synthetic owned fixture.
	if e := store.Update(func(s *al.State) error {
		id := "jobs/v1/synthetic"
		s.Data[id] = bytes.Replace(s.Data[id], []byte(`"next_due":180`), []byte(`"next_due":181`), 1)
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	inspect(base, "205", "", al.Conflict)
}
