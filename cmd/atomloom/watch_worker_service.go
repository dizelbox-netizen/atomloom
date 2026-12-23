package main

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/jobs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// watchWorkerService is a separate, explicit pure owner-local foreground
// lifecycle. It never accepts inline formula/worker commands, URLs, or a
// queue-wide drain. Its single private store is exclusively held until exit.
func watchWorkerService(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 22 || !queueCLIPath(args[1]) {
		return al.Reject(al.Invalid)
	}
	allowed := map[string]bool{"--state-dir": true, "--every": true, "--initial": true, "--config": true,
		"--expect-plan": true, "--enqueue-worker": true, "--expect-worker-plan": true, "--worker-attempts": true, "--node": true, "--max-slots": true}
	values := map[string]string{}
	for i := 2; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		if !allowed[k] || values[k] != "" || v == "" || strings.HasPrefix(v, "--") {
			return al.Reject(al.Invalid)
		}
		values[k] = v
	}
	for _, k := range []string{"--state-dir", "--initial", "--config", "--enqueue-worker"} {
		if !queueCLIPath(values[k]) {
			return al.Reject(al.Invalid)
		}
	}
	pin, wpin := values["--expect-plan"], values["--expect-worker-plan"]
	if !formulaPin(pin) || !formulaPin(wpin) {
		return al.Reject(al.Invalid)
	}
	every, e := time.ParseDuration(values["--every"])
	if e != nil {
		return al.Reject(al.Invalid)
	}
	n, e := intervalDecimal(values["--worker-attempts"])
	if e != nil || n < 1 || n > 16 {
		return al.Reject(al.Invalid)
	}
	target, e := intervalDecimal(values["--max-slots"])
	if e != nil || target < 1 || target > 32 {
		return al.Reject(al.Invalid)
	}
	node := values["--node"]
	if node != "local-a" && node != "local-b" {
		return al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	r := std.Registry()
	if e = webdata.Register(r); e != nil {
		return e
	}
	atoms := r.Snapshot()
	raw, e := read(args[1])
	if e != nil {
		return e
	}
	p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: atoms})
	if e != nil {
		return e
	}
	if p.Hash() != pin {
		return al.Reject(al.Version)
	}
	initial, e := readJobObject(values["--initial"])
	if e != nil {
		return e
	}
	config, e := readJobObject(values["--config"])
	if e != nil {
		return e
	}
	worker, e := read(values["--enqueue-worker"])
	if e != nil {
		return e
	}
	spec := jobs.Spec{ID: p.FormulaName(), Every: every, Initial: initial, Config: config}
	// Compile all reviewed inputs and the route before opening a user store.
	if _, e = jobs.NewQueuedCompiled(&al.Memory{}, p, spec, atoms, serviceartifact.QueueConfig(), worker, wpin, int(n)); e != nil {
		return e
	}
	return launchWorkerService(ctx, atoms, p, spec, worker, wpin, int(n), node, target, values["--state-dir"], out)
}

func launchWorkerService(ctx context.Context, atoms al.Snapshot, p *al.Plan, spec jobs.Spec, worker []byte, wpin string, n int, node string, target int64, dir string, out io.Writer) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	db, closeDB, e := openQueueCLISubmitStore(dir)
	if e != nil {
		return e
	}
	defer closeDB()
	service, e := jobs.OpenWorkerService(ctx, db, p, spec, atoms, serviceartifact.QueueConfig(), worker, wpin, n, node, target, nil)
	if e != nil {
		return e
	}
	report, e := service.Run(ctx, runSelfWorker)
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(report)
}
