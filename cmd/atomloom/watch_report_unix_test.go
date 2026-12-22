//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestWatchInspectReportCurrentSlot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	const source = `loom 1;
formula synthetic;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
let bad_tick = logic.equal_int64@1.0.0(a = $inputs.tick, b = 2);
let good_tick = logic.not@1.0.0(a = $steps.bad_tick);
assert selected when $steps.good_tick then object.get_string@1.0.0(object = $inputs.config, field = "note");
output state = $inputs.state;
output result = $steps.selected;
`
	root := t.TempDir()
	file, config, initial := filepath.Join(root, "formula.loom"), filepath.Join(root, "config.json"), filepath.Join(root, "initial.json")
	for p, b := range map[string]string{file: source, config: `{"note":"withheld-result"}`, initial: `{"note":"withheld-state"}`} {
		if e := os.WriteFile(p, []byte(b), 0600); e != nil {
			t.Fatal(e)
		}
	}
	dir := filepath.Join(root, "private")
	plan, e := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	base := []string{"watch", file, "--state-dir", dir, "--every", "10s", "--initial", initial, "--config", config, "--expect-plan", plan.Hash()}
	call := func(want string, code al.Code, args ...string) {
		t.Helper()
		var out, diagnostic bytes.Buffer
		if bin := os.Getenv("ATOMLOOM_TEST_STOCK_WATCH_CLI"); bin != "" {
			cmd := exec.CommandContext(ctx, bin, args...)
			cmd.Stdout, cmd.Stderr = &out, &diagnostic
			var errorReply struct {
				Code al.Code `json:"code"`
			}
			if e := cmd.Run(); e != nil {
				if code == "" || json.Unmarshal(diagnostic.Bytes(), &errorReply) != nil || errorReply.Code != code {
					t.Fatal(e, errorReply.Code, code)
				}
			} else if code != "" || diagnostic.Len() != 0 {
				t.Fatal("unexpected successful process", code)
			}
		} else if e := watch(ctx, args, &out); (code == "" && e != nil) || (code != "" && !al.Is(e, code)) {
			t.Fatal(e, code)
		}
		if code == "" {
			want += "\n"
		}
		if out.String() != want || strings.Contains(diagnostic.String(), "withheld-") {
			t.Fatal("unexpected wire response", out.String(), want)
		}
	}
	args := func(parent []string, extra ...string) []string {
		return append(append([]string{}, parent...), extra...)
	}
	inspect := func(asOf, want string, code al.Code, extra ...string) {
		t.Helper()
		call(want, code, args(base, append([]string{"--inspect-report", "--as-of", asOf}, extra...)...)...)
	}
	inspect("110", "", al.Unavailable)
	if _, e := os.Lstat(dir); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	store, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	r, e := jobs.NewCompiled(store, plan, jobs.Spec{ID: "synthetic", Every: 10 * time.Second,
		Initial: al.Inputs{"note": "withheld-state"}, Config: al.Inputs{"note": "withheld-result"}})
	if e != nil {
		t.Fatal(e)
	}
	tick := func(sec int64) jobs.Record {
		t.Helper()
		record, ran, e := r.Tick(ctx, time.Unix(sec, 0))
		if e != nil || !ran {
			t.Fatal(ran, e)
		}
		return record
	}
	tick(100)
	failed := tick(110)
	if failed.Error == "" || failed.LastResult != "withheld-result" {
		t.Fatal("fixture did not retain last good result on failure")
	}
	inspect("99", `{"schema":1,"as_of":99,"ticks":2,"succeeded":1,"failed":1,"last_slot":110,"next_due":120,"eligible_slot":null,"coalesced":0,"last_outcome":"failed"}`, "")
	inspect("120", `{"schema":1,"as_of":120,"ticks":2,"succeeded":1,"failed":1,"last_slot":110,"next_due":120,"eligible_slot":120,"coalesced":0,"last_outcome":"failed"}`, "")
	tick(120)
	stateFile := filepath.Join(dir, "state.json")
	prior, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	inspect("129", `{"schema":1,"as_of":129,"ticks":3,"succeeded":2,"failed":1,"last_slot":120,"next_due":130,"eligible_slot":null,"coalesced":0,"last_outcome":"succeeded"}`, "")
	inspect("150", `{"schema":1,"as_of":150,"ticks":3,"succeeded":2,"failed":1,"last_slot":120,"next_due":130,"eligible_slot":150,"coalesced":2,"last_outcome":"succeeded"}`, "")
	call(`{"ticks":3,"succeeded":2,"failed":1,"last_slot":120,"next_due":130,"eligible_slot":null,"coalesced":0}`, "", args(base, "--inspect", "--as-of", "129")...)
	for _, mode := range [][]string{{"--inspect"}, {"--result", "--expect-slot", "120", "--expect-tick", "3"}, {"--status"}, {"--once"}, {"--addr", "127.0.0.1:0"}} {
		inspect("129", "", al.Invalid, mode...)
	}
	call("", al.Invalid, args(base, "--inspect-report")...)
	stale := append([]string{}, base...)
	stale[5] = "11s"
	call("", al.Conflict, args(stale, "--inspect-report", "--as-of", "129")...)
	stale[5] = "10s"
	stale[len(stale)-1] = strings.Repeat("0", 64)
	call("", al.Version, args(stale, "--inspect-report", "--as-of", "129")...)
	updated, e := os.ReadFile(stateFile)
	if e != nil || !bytes.Equal(prior, updated) {
		t.Fatal("store changed", e)
	}
	updatedInfo, e := os.Stat(stateFile)
	if e != nil || !updatedInfo.ModTime().Equal(info.ModTime()) {
		t.Fatal("store mtime changed", e)
	}
}
