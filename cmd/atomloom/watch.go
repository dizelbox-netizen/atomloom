package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/jobs"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func watch(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 2 {
		return al.Reject(al.Invalid)
	}
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		return err
	}
	library := packs.New(r.Snapshot())
	var every time.Duration
	var dir, initial, config, addr, expectedPlan string
	var once, status, inspect, inspectReport, result bool
	var workerFile, workerPlan string
	var workerAttempts int
	var asOf, expectedSlot, expectedTick int64
	seen := map[string]bool{}
	for i := 2; i < len(args); i++ {
		flag := args[i]
		if flag != "--pack" && seen[flag] {
			return al.Reject(al.Invalid)
		}
		seen[flag] = true
		if flag == "--once" {
			once = true
			continue
		}
		if flag == "--inspect" {
			inspect = true
			continue
		}
		if flag == "--inspect-report" {
			inspectReport = true
			continue
		}
		if flag == "--result" {
			result = true
			continue
		}
		if flag == "--status" {
			status = true
			continue
		}
		i++
		if i >= len(args) || args[i] == "" {
			return al.Reject(al.Invalid)
		}
		value := args[i]
		switch flag {
		case "--as-of":
			var e error
			asOf, e = intervalDecimal(value)
			if e != nil || asOf < 0 || asOf > 253402300799 {
				return al.Reject(al.Invalid)
			}
		case "--expect-slot":
			var e error
			expectedSlot, e = intervalDecimal(value)
			if e != nil || expectedSlot < 0 || expectedSlot > 253402300799 {
				return al.Reject(al.Invalid)
			}
		case "--expect-tick":
			var e error
			expectedTick, e = intervalDecimal(value)
			if e != nil || expectedTick < 1 {
				return al.Reject(al.Invalid)
			}
		case "--addr":
			addr = value
		case "--expect-plan":
			if !formulaPin(value) {
				return al.Reject(al.Invalid)
			}
			expectedPlan = value
		case "--state-dir":
			dir = value
		case "--every":
			var err error
			every, err = time.ParseDuration(value)
			if err != nil {
				return al.Reject(al.Invalid)
			}
		case "--initial":
			initial = value
		case "--config":
			config = value
		case "--enqueue-worker":
			workerFile = value
		case "--expect-worker-plan":
			if !formulaPin(value) {
				return al.Reject(al.Invalid)
			}
			workerPlan = value
		case "--worker-attempts":
			n, e := intervalDecimal(value)
			if e != nil || n < 1 || n > 16 {
				return al.Reject(al.Invalid)
			}
			workerAttempts = int(n)
		case "--pack":
			data, e := read(value)
			if e != nil {
				return e
			}
			if e = library.Install(data); e != nil {
				return e
			}
		default:
			return al.Reject(al.Invalid)
		}
	}
	if inspect && inspectReport || (inspect || inspectReport) != seen["--as-of"] ||
		(inspect || inspectReport) && (once || status || seen["--addr"] || expectedPlan == "" || !queueCLIPath(dir)) {
		return al.Reject(al.Invalid)
	}
	if result != seen["--expect-slot"] || result != seen["--expect-tick"] ||
		result && (once || status || inspect || inspectReport || seen["--addr"] || expectedPlan == "" || !queueCLIPath(dir)) {
		return al.Reject(al.Invalid)
	}
	routed := seen["--enqueue-worker"]
	if routed != seen["--expect-worker-plan"] || routed != seen["--worker-attempts"] ||
		routed && (!once || status || inspect || inspectReport || result || addr != "" || expectedPlan == "" || seen["--pack"] || !queueCLIPath(dir)) {
		return al.Reject(al.Invalid)
	}
	if dir == "" || every <= 0 || once && status || addr != "" && (once || status) {
		return al.Reject(al.Invalid)
	}
	raw, err := read(args[1])
	if err != nil {
		return err
	}
	plan, err := textdsl.CompileWorkflowDocument(raw, library.Compiler())
	if err != nil {
		return err
	}
	if expectedPlan != "" && expectedPlan != plan.Hash() {
		return al.Reject(al.Version)
	}
	initialData, err := readJobObject(initial)
	if err != nil {
		return err
	}
	configData, err := readJobObject(config)
	if err != nil {
		return err
	}
	if status {
		// A read of missing state must not create it.
		if _, err := os.Lstat(filepath.Join(dir, "state.json")); err != nil {
			return al.Reject(al.Unavailable)
		}
	}
	spec := jobs.Spec{ID: plan.FormulaName(), Every: every, Initial: initialData, Config: configData}
	// Validate first so an invalid formula cannot create an on-disk state file.
	var workerDoc []byte
	var prepared *jobs.Runner
	if routed {
		workerDoc, err = read(workerFile)
		if err != nil {
			return err
		}
		prepared, err = jobs.NewQueuedCompiled(&al.Memory{}, plan, spec, r.Snapshot(), queueCLIConfig(), workerDoc, workerPlan, workerAttempts)
	} else {
		prepared, err = jobs.NewCompiled(&al.Memory{}, plan, spec)
	}
	if err != nil {
		return err
	}
	if inspect || inspectReport || result {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		st, e := readWatchStore(dir)
		if e != nil {
			return al.Reject(al.CodeOf(e))
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if result {
			receipt, e := prepared.CommittedResult(st, expectedSlot, expectedTick)
			if e != nil {
				return al.Reject(al.CodeOf(e))
			}
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			return json.NewEncoder(out).Encode(receipt)
		}
		if inspectReport {
			report, e := prepared.InspectCommittedReport(st, asOf)
			if e != nil {
				return al.Reject(al.CodeOf(e))
			}
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			return json.NewEncoder(out).Encode(report)
		}
		metadata, e := prepared.InspectCommitted(st, asOf)
		if e != nil {
			return al.Reject(al.CodeOf(e))
		}
		return json.NewEncoder(out).Encode(metadata)
	}
	store, closeStore, err := openWatchStore(dir)
	if err != nil {
		return err
	}
	defer closeStore()
	var job *jobs.Runner
	if routed {
		job, err = jobs.NewQueuedCompiled(store, plan, spec, r.Snapshot(), queueCLIConfig(), workerDoc, workerPlan, workerAttempts)
	} else {
		job, err = jobs.NewCompiled(store, plan, spec)
	}
	if err != nil {
		return err
	}
	printer := json.NewEncoder(out)
	if status {
		s, ok, e := job.Snapshot()
		if e != nil {
			return e
		}
		if !ok {
			return al.Reject(al.Unavailable)
		}
		return printer.Encode(s)
	}
	if once {
		s, didRun, e := job.Tick(ctx, time.Now())
		if e != nil {
			return e
		}
		return printer.Encode(al.Inputs{"ran": didRun, "record": s})
	}
	onCommit := func(s jobs.Record) error { return printer.Encode(s) }
	if addr == "" {
		return job.Run(ctx, onCommit)
	}
	listener, err := apphost.OpenLoopback(ctx, addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- apphost.ServeHandler(child, listener, apphost.JobDashboard(job.Snapshot)) }()
	go func() { done <- job.Run(child, onCommit) }()
	first := <-done
	cancel()
	second := <-done
	if first != nil {
		return first
	}
	return second
}

func readJobObject(path string) (al.Inputs, error) {
	if path == "" {
		return al.Inputs{}, nil
	}
	raw, err := read(path)
	if err != nil {
		return nil, err
	}
	value, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	in, ok := value.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return in, nil
}
