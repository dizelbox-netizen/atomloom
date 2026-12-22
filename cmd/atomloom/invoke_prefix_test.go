package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestInvokePrefixCapabilities(t *testing.T) {
	reply, err := invokePrefixCommand(t.Context(), al.Snapshot{}, []string{"--capabilities"}, nil)
	if !eventStoreBuilt {
		if reply != nil || !al.Is(err, al.Unavailable) {
			t.Fatal(reply, err)
		}
		return
	}
	raw, _ := json.Marshal(reply)
	if err != nil || string(raw) != `{"operations":["start","resume"],"profile":"pure-prefix-v1","protocol":1}` {
		t.Fatal(string(raw), err)
	}
}

func TestInvokePrefixWireAndExactProfile(t *testing.T) {
	if !eventStoreBuilt {
		t.Skip("native file store unavailable")
	}
	reg := new(al.Registry)
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Read} {
		name := "fixture.prefix"
		var caps []string
		if effect == al.Read {
			name, caps = "fixture.read", []string{"fixture.read"}
		}
		if err := reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0",
			Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: effect, Capabilities: caps},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls++
				return in["n"], nil
			}}); err != nil {
			t.Fatal(err)
		}
	}
	atoms := reg.Snapshot()
	f := al.New("fixture", al.Ports{"n": al.Int})
	x := f.Add("first", "fixture.prefix@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	f.Outputs["result"] = f.Add("second", "fixture.prefix@1.0.0", al.Args{"n": x})
	plan, err := al.Compile(atoms, f)
	if err != nil {
		t.Fatal(err)
	}
	effect := f
	effect.Steps = append([]al.Step(nil), f.Steps...)
	effect.Steps[0].Use = "fixture.read@1.0.0"
	store := filepath.Join(t.TempDir(), "state")
	sensitive := "private-marker-never-echo"
	body := func(op string, payload al.Inputs) []byte {
		t.Helper()
		raw, err := json.Marshal(al.Inputs{"profile": prefixWireProfile, "protocol": prefixWireVersion,
			"request_id": "request-1", "op": op, "payload": payload})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	start := body("start", al.Inputs{"formula": f, "inputs": al.Inputs{"n": int64(math.MaxInt64)}})
	resume := body("resume", al.Inputs{"formula": f})
	args := func(id, pin string, revision int) []string {
		return []string{"--store", store, "--id", id, "--expect-plan", pin, "--expect-revision", strconv.Itoa(revision)}
	}
	call := func(raw []byte, a ...string) (any, error) {
		t.Helper()
		return invokePrefixCommand(t.Context(), atoms, a, bytes.NewReader(raw))
	}
	reject := func(raw []byte, code al.Code, a ...string) {
		t.Helper()
		before := calls
		got, err := call(raw, a...)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), sensitive) || calls != before {
			t.Fatalf("rejection drift or dispatch: %v %v calls=%d", got, err, calls)
		}
	}
	rid := "owner-run"
	a := args(rid, plan.Hash(), 0)
	reject(start, al.Invalid, append(a, "--id", "extra")...)
	reject(start, al.Conflict, args(rid, strings.Repeat("0", 64), 0)...)
	reject(bytes.Replace(start, []byte("request-1"), bytes.Repeat([]byte("x"), 97), 1), al.Invalid, a...)
	reject(bytes.Replace(start, []byte(`"op":"start"`), []byte(`"op":"start","op":"start"`), 1), al.Invalid, a...)
	reject(append(append([]byte(nil), start...), []byte(" {}")...), al.Invalid, a...)
	reject(bytes.Repeat([]byte{' '}, prefixWireBytes+1), al.Limit, a...)
	reject(body("start", al.Inputs{"formula": f, "inputs": al.Inputs{"n": sensitive}}), al.Invalid, a...)
	reject(body("start", al.Inputs{"formula": effect, "inputs": al.Inputs{"n": 0}}), al.Denied, a...)
	reject(resume, al.Invalid, a...)
	if _, err := os.Stat(store); !os.IsNotExist(err) || calls != 0 {
		t.Fatal("malformed start created state", err, calls)
	}

	check := func(raw []byte, revision, count int, done bool, prev int) prefixWireReply {
		t.Helper()
		got, err := call(raw, args(rid, plan.Hash(), revision)...)
		r, ok := got.(prefixWireReply)
		wantStatus := "waiting"
		if done {
			wantStatus = "completed"
		}
		if !ok || err != nil || r.Profile != prefixWireProfile || r.Protocol != 1 || r.RequestID != "request-1" ||
			r.Status != wantStatus || r.Checkpoint != (process.PrefixStatus{ID: rid, PlanSHA256: plan.Hash(),
			Revision: uint64(revision + 1), Completed: count, Total: 2, Done: done}) || (r.Outputs != nil) != done || calls != prev {
			t.Fatalf("wrong wire receipt %v %v, calls %d", got, err, calls)
		}
		return r
	}
	check(start, 0, 0, false, 0)
	reject(start, al.Conflict, a...)
	reject(body("resume", al.Inputs{"formula": f, "inputs": al.Inputs{}, "checkpoint": sensitive}), al.Invalid,
		args(rid, plan.Hash(), 1)...)
	check(resume, 1, 1, false, 1)
	reject(resume, al.Conflict, args(rid, plan.Hash(), 1)...)
	out := check(resume, 2, 2, true, 2)
	if (*out.Outputs)["result"] != int64(math.MaxInt64) {
		t.Fatal(*out.Outputs)
	}
	reject(resume, al.Conflict, args(rid, plan.Hash(), 3)...)
	if v, err := checkpointCommand(t.Context(), atoms, []string{"checkpoint-result", "--store", store, "--id", rid}); err != nil || v.(al.Inputs)["result"] != int64(math.MaxInt64) {
		t.Fatal(v, err)
	}

	db, closeDB, err := openExistingEventStore(store)
	if err != nil {
		t.Fatal(err)
	}
	// A generic checkpoint has no marker and is not enrolled by failure.
	_, err = (process.PrefixHost{DB: db}).Start(t.Context(), "generic", plan, al.Inputs{"n": 1},
		process.PrefixLimits{Steps: 1024, Bytes: 1 << 20, Retries: 1, TimeoutMS: 1000})
	closeDB()
	if err != nil {
		t.Fatal(err)
	}
	reject(start, al.Conflict, args("generic", plan.Hash(), 0)...)
	reject(resume, al.Conflict, args("generic", plan.Hash(), 1)...)
	if _, e := call(start, args("changed-limits", plan.Hash(), 0)...); e != nil {
		t.Fatal(e)
	}
	db, closeDB, err = openExistingEventStore(store)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(state *al.State) error {
		k := "prefix-checkpoint/v1/changed-limits"
		state.Data[k] = bytes.Replace(state.Data[k], []byte(`"bytes":524288`), []byte(`"bytes":1048576`), 1)
		return nil
	})
	closeDB()
	if err != nil {
		t.Fatal(err)
	}
	reject(resume, al.Conflict, args("changed-limits", plan.Hash(), 1)...)
}
