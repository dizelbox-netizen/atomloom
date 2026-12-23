package main

import (
	"context"
	"encoding/json"
	"io"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/jobs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// These opt-in commands take an independently supplied exact package byte pin.
// Check is inert. Status reads a committed snapshot without a writer lock;
// only the explicit package run command may initialize or advance a directory.
func workerServicePackageCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 4 || !queueCLIPath(args[1]) || args[2] != "--expect-package" || !formulaPin(args[3]) {
		return al.Reject(al.Invalid)
	}
	run := args[0] == "watch-worker-service-package"
	status := args[0] == "watch-worker-service-status"
	if !run && !status && (args[0] != "watch-worker-service-check" || len(args) != 4) ||
		(run || status) && (len(args) != 6 || args[4] != "--state-dir" || !queueCLIPath(args[5])) {
		return al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	raw, e := read(args[1])
	if e != nil {
		return e
	}
	reg := std.Registry()
	if e = webdata.Register(reg); e != nil {
		return e
	}
	atoms := reg.Snapshot()
	checked, e := serviceartifact.Check(ctx, atoms, raw, args[3])
	if e != nil {
		return e
	}
	s := checked.Settings
	if status {
		// The exact package has already been revalidated without touching
		// state. Read one checksummed committed snapshot without a writer
		// lock, and compute all projections from that same immutable value.
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		st, e := readWatchStore(args[5])
		if e != nil {
			return al.Reject(al.CodeOf(e))
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		view, e := jobs.InspectWorkerService(ctx, st, checked.Schedule, checked.Spec, atoms, serviceartifact.QueueConfig(), checked.Worker, checked.WorkerPlan, int(s.WorkerAttempts), s.Node, s.MaxSlots)
		if e != nil {
			return e
		}
		wire, e := json.Marshal(struct {
			PackageSHA string `json:"package_sha256"`
			jobs.WorkerServiceStatusReport
		}{checked.Report.PackageSHA, view})
		if e != nil || len(wire)+1 > jobs.WorkerServiceStatusMaxBytes {
			return al.Reject(al.Limit)
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		wire = append(wire, '\n')
		if n, e := out.Write(wire); e != nil || n != len(wire) {
			return al.Reject(al.Failed)
		}
		return nil
	}
	if !run {
		return json.NewEncoder(out).Encode(checked.Report)
	}
	return launchWorkerService(ctx, atoms, checked.Schedule, checked.Spec, checked.Worker, checked.WorkerPlan, int(s.WorkerAttempts), s.Node, s.MaxSlots, args[5], out)
}
