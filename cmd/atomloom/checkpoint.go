package main

import (
	"context"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type checkpointOptions struct {
	command, store, id, formula, pin, input string
	revision                                uint64
	limits                                  process.PrefixLimits
	workers                                 int
}

func checkpointPath(s string) bool {
	return formulaOptionPath(s) && strings.IndexByte(s, 0) < 0
}

func checkpointNumber(raw string, cap uint64) (uint64, error) {
	if raw == "" || raw[0] == '0' || strings.IndexFunc(raw, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, al.Reject(al.Invalid)
	}
	number, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || number > cap {
		return 0, al.Reject(al.Limit)
	}
	return number, nil
}

func parseCheckpoint(args []string) (checkpointOptions, error) {
	var opts checkpointOptions
	if len(args) == 0 {
		return opts, al.Reject(al.Invalid)
	}
	opts.command = args[0]
	mutate := opts.command == "checkpoint-start" || opts.command == "checkpoint-advance"
	fields := map[string]bool{"--store": true, "--id": true}
	args = args[1:]
	if mutate {
		if len(args) == 0 || !checkpointPath(args[0]) {
			return opts, al.Reject(al.Invalid)
		}
		opts.formula, args = args[0], args[1:]
		fields["--expect-plan"] = true
	}
	switch opts.command {
	case "checkpoint-start":
		for _, k := range []string{"--input", "--steps", "--bytes", "--retries", "--timeout-ms"} {
			fields[k] = true
		}
		if len(args) == (len(fields)+1)*2 {
			fields["--workers"] = true
		}
	case "checkpoint-advance":
		fields["--revision"] = true
	case "checkpoint-result-pinned":
		fields["--expect-plan"] = true
		fields["--expect-revision"] = true
	case "checkpoint-status", "checkpoint-result":
	default:
		return opts, al.Reject(al.Invalid)
	}
	if len(args) != len(fields)*2 {
		return opts, al.Reject(al.Invalid)
	}
	values := make(map[string]string, len(fields))
	for i := 0; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		if !fields[k] || values[k] != "" || !checkpointPath(v) {
			return opts, al.Reject(al.Invalid)
		}
		values[k] = v
	}
	opts.id, opts.store, opts.pin, opts.input = values["--id"], values["--store"], values["--expect-plan"], values["--input"]
	if len(opts.id) > 128 || strings.IndexFunc(opts.id, func(c rune) bool {
		return !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-')
	}) >= 0 || ((mutate || opts.command == "checkpoint-result-pinned") && !formulaPin(opts.pin)) {
		return opts, al.Reject(al.Invalid)
	}
	if opts.command == "checkpoint-advance" {
		var err error
		opts.revision, err = checkpointNumber(values["--revision"], ^uint64(0))
		if err != nil {
			return opts, err
		}
	}
	if opts.command == "checkpoint-result-pinned" {
		var err error
		opts.revision, err = checkpointNumber(values["--expect-revision"], ^uint64(0))
		if err != nil {
			return opts, err
		}
	}
	if opts.command == "checkpoint-start" {
		opts.workers = 1
		if raw, ok := values["--workers"]; ok {
			n, err := checkpointNumber(raw, 128)
			if err != nil {
				return opts, err
			}
			opts.workers = int(n)
		}
		// Bounds are the durable PrefixHost contract and are checked there
		// again before any owner-private state can be created.
		for _, field := range []struct {
			key string
			cap uint64
			out *int
		}{
			{"--steps", 100_000, &opts.limits.Steps},
			{"--bytes", 1 << 20, &opts.limits.Bytes},
			{"--retries", 32, &opts.limits.Retries},
			{"--timeout-ms", 30_000, &opts.limits.TimeoutMS},
		} {
			n, err := checkpointNumber(values[field.key], field.cap)
			if err != nil {
				return opts, err
			}
			*field.out = int(n)
		}
	}
	return opts, nil
}

func checkpointCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	opts, err := parseCheckpoint(args)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if opts.command == "checkpoint-status" || opts.command == "checkpoint-result" || opts.command == "checkpoint-result-pinned" {
		state, err := readEventStore(opts.store)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		owner := process.PrefixHost{DB: eventSnapshotStore{state}}
		if opts.command == "checkpoint-status" {
			v, err := owner.Status(opts.id)
			return checkpointReply(v, err)
		}
		if opts.command == "checkpoint-result-pinned" {
			v, err := owner.ResultPinned(opts.id, opts.pin, opts.revision)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return checkpointReply(v, err)
		}
		v, err := owner.Result(opts.id)
		return checkpointReply(v, err)
	}
	source, err := readHubFile(opts.formula, 1<<20)
	if err != nil {
		return nil, err
	}
	plan, err := textdsl.CompileWorkflowDocument(source, al.Compiler{Atoms: s})
	if err != nil {
		return nil, err
	}
	if plan.Hash() != opts.pin {
		return nil, al.Reject(al.Conflict)
	}
	if opts.command == "checkpoint-advance" {
		db, closeStore, err := openExistingEventStore(opts.store)
		if err != nil {
			return nil, err
		}
		defer closeStore()
		v, err := (process.PrefixHost{DB: db}).Advance(ctx, opts.id, opts.revision, plan)
		return checkpointReply(v, err)
	}

	raw, err := readHubFile(opts.input, 256<<10)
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
	// Run the identical creation preflight against disposable memory.
	// PrefixHost.Start never invokes atoms. Invalid input, purity, limits
	// or state size therefore cannot cause creation of an on-disk store.
	probe := process.PrefixHost{DB: &al.Memory{}}
	if _, err := probe.StartWithWorkers(ctx, opts.id, plan, in, opts.limits, opts.workers); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	db, closeStore, err := openWatchStore(opts.store)
	if err != nil {
		return nil, err
	}
	defer closeStore()
	v, err := (process.PrefixHost{DB: db}).StartWithWorkers(ctx, opts.id, plan, in, opts.limits, opts.workers)
	return checkpointReply(v, err)
}

func checkpointReply(value any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return value, nil
}
