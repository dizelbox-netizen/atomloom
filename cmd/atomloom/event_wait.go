package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func eventFlags(cmd string, args []string) (map[string]string, error) {
	allowed := map[string]bool{"--store": true, "--id": true}
	switch cmd {
	case "event-arm":
		for _, k := range []string{"--source", "--type", "--not-before", "--deadline"} {
			allowed[k] = true
		}
	case "event-signal":
		allowed["--event"], allowed["--revision"] = true, true
	case "event-tick":
		allowed["--revision"] = true
	case "event-cancel":
		allowed["--revision"], allowed["--expect-plan"] = true, true
	case "event-status":
		if len(args) == 6 {
			allowed["--at"] = true
		}
	case "event-result":
	default:
		return nil, al.Reject(al.Invalid)
	}
	if (cmd == "event-arm" || cmd == "event-signal" || cmd == "event-tick") && len(args) == 2*len(allowed)+2 {
		allowed["--expect-plan"] = true
	}
	if len(args) != 2*len(allowed) {
		return nil, al.Reject(al.Invalid)
	}
	out := make(map[string]string, len(allowed))
	for i := 0; i < len(args); i += 2 {
		flag, value := args[i], args[i+1]
		if !allowed[flag] || out[flag] != "" || value == "" || strings.HasPrefix(value, "--") {
			return nil, al.Reject(al.Invalid)
		}
		out[flag] = value
	}
	if pin := out["--expect-plan"]; pin != "" && !formulaPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	id := out["--id"]
	if len(id) > 128 || strings.IndexFunc(id, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.')
	}) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}

func eventSummary(r process.Run) al.Inputs {
	out := al.Inputs{"id": r.ID, "status": r.Status, "revision": r.Revision, "plan_sha256": r.Hash}
	if r.Error != "" {
		out["error"] = r.Error
	}
	return out
}

// eventSnapshotStore adapts one committed snapshot to the same typed run
// reader used by the writable commands. It cannot initialize or advance it.
type eventSnapshotStore struct{ state al.State }

func (s eventSnapshotStore) View(fn func(al.State) error) error { return fn(s.state) }
func (eventSnapshotStore) Update(func(*al.State) error) error   { return al.Reject(al.Denied) }

func localEventRun(host process.Host, id string) (process.Run, error) {
	r, e := host.Get(id)
	if e != nil {
		return process.Run{}, e
	}
	if r.Event == nil || r.Worker != nil {
		return process.Run{}, al.Reject(al.Denied)
	}
	return r, nil
}

func eventInspect(ctx context.Context, cmd, dir, id string, at *time.Time) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	state, e := readEventStore(dir)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, e := localEventRun(process.Host{DB: eventSnapshotStore{state}}, id)
	if e != nil {
		return nil, e
	}
	if cmd == "event-status" {
		out := eventSummary(r)
		if at != nil {
			gate, err := eventGateStatus(r, *at)
			if err != nil {
				return nil, err
			}
			out["event_gate"] = gate
		}
		return out, nil
	}
	if r.Status != process.Succeeded || len(r.Results) != 1 {
		return nil, al.Reject(al.Conflict)
	}
	result, e := al.Decode(r.Results[0])
	if e != nil {
		return nil, e
	}
	obj, ok := result.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return obj, nil
}

func eventCommand(ctx context.Context, snapshot al.Snapshot, args []string) (any, error) {
	if len(args) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	cmd := args[0]
	var formula string
	options := args[1:]
	if cmd != "event-status" && cmd != "event-result" {
		formula, options = args[1], args[2:]
		if formula == "" || strings.HasPrefix(formula, "--") {
			return nil, al.Reject(al.Invalid)
		}
	}
	flags, err := eventFlags(cmd, options)
	if err != nil {
		return nil, err
	}
	dir, id := flags["--store"], flags["--id"]
	if cmd == "event-status" || cmd == "event-result" {
		var at *time.Time
		if raw := flags["--at"]; raw != "" {
			parsed, err := parseEventStatusAt(raw)
			if err != nil {
				return nil, err
			}
			at = &parsed
		}
		return eventInspect(ctx, cmd, dir, id, at)
	}

	var rev uint64
	if raw := flags["--revision"]; raw != "" {
		rev, err = strconv.ParseUint(raw, 10, 64)
		if err != nil || rev == 0 || cmd == "event-cancel" && raw != strconv.FormatUint(rev, 10) {
			return nil, al.Reject(al.Invalid)
		}
	}
	var due, deadline time.Time
	if cmd == "event-arm" {
		due, err = time.Parse(time.RFC3339, flags["--not-before"])
		if err != nil || due.IsZero() {
			return nil, al.Reject(al.Invalid)
		}
		deadline, err = time.Parse(time.RFC3339, flags["--deadline"])
		if err != nil || !deadline.After(due) || !deadline.After(time.Now()) {
			return nil, al.Reject(al.Invalid)
		}
	}
	var plan *al.Plan
	if formula != "" {
		raw, err := readHubFile(formula, 1<<20)
		if err != nil {
			return nil, err
		}
		plan, err = textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: snapshot})
		if err != nil {
			return nil, err
		}
	}
	if pin := flags["--expect-plan"]; pin != "" && plan.Hash() != pin {
		return nil, al.Reject(al.Version)
	}
	if cmd == "event-cancel" {
		if err := plan.RequirePure(); err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
	}
	open := openExistingEventStore
	if cmd == "event-arm" {
		open = openWatchStore
	}
	db, closeStore, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer closeStore()
	host := process.Host{DB: db}
	if cmd == "event-arm" {
		r, err := host.StartEventWait(id, plan, flags["--source"], flags["--type"], due, deadline, 3)
		if err != nil {
			return nil, err
		}
		return eventSummary(r), nil
	}
	current, err := localEventRun(host, id)
	if err != nil {
		return nil, err
	}
	switch cmd {
	case "event-cancel":
		if current.Hash != plan.Hash() {
			return nil, al.Reject(al.Version)
		}
		if current.Revision != rev || current.Status != process.Waiting && current.Status != process.Queued {
			return nil, al.Reject(al.Conflict)
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// The exclusive existing-store lock spans the kind/status check and
		// Control's revision CAS. Control clears staged event input at commit.
		r, err := host.Control(id, rev, process.Stopped)
		if err != nil {
			return nil, err
		}
		return eventSummary(r), nil
	case "event-tick":
		r, err := host.Tick(ctx, id, rev, plan, nil, al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: 1 << 20, Workers: 2})
		if err != nil {
			return nil, err
		}
		return eventSummary(r), nil
	case "event-signal":
		raw, err := readHubFile(flags["--event"], 256<<10)
		if err != nil {
			return nil, err
		}
		r, accepted, err := host.SignalEvent(id, rev, plan, raw)
		if err != nil {
			return nil, err
		}
		out := eventSummary(r)
		out["accepted"] = accepted
		return out, nil
	default:
		return nil, al.Reject(al.Invalid)
	}
}
