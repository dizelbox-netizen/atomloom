package main

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func checkpointTaskCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(c al.Code) (any, error) { return nil, al.Reject(c) }
	if len(args) == 0 || ctx == nil {
		return fail(al.Invalid)
	}
	command := args[0]
	args = args[1:]
	fields := map[string]bool{"--id": true, "--expect-plan": true}
	var source string
	switch command {
	case "checkpoint-task-review", "checkpoint-task-start", "checkpoint-task-advance":
		if len(args) == 0 || !checkpointPath(args[0]) {
			return fail(al.Invalid)
		}
		source, args = args[0], args[1:]
	case "checkpoint-task-status", "checkpoint-task-result":
	default:
		return fail(al.Invalid)
	}
	if command != "checkpoint-task-review" {
		fields["--store"] = true
		fields["--expect-task"] = true
	}
	if command == "checkpoint-task-advance" || command == "checkpoint-task-result" {
		fields["--revision"] = true
	}
	if command == "checkpoint-task-review" || command == "checkpoint-task-start" {
		for _, k := range []string{"--input", "--nonce-file", "--steps", "--bytes", "--retries", "--timeout-ms", "--workers"} {
			fields[k] = true
		}
	}
	if len(args) != 2*len(fields) {
		return fail(al.Invalid)
	}
	opts := make(map[string]string, len(fields))
	for i := 0; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		if !fields[k] || opts[k] != "" || !checkpointPath(v) {
			return fail(al.Invalid)
		}
		opts[k] = v
	}
	id, planPin, taskPin, store := opts["--id"], opts["--expect-plan"], opts["--expect-task"], opts["--store"]
	if len(id) > 128 || strings.IndexFunc(id, func(c rune) bool {
		return !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-')
	}) >= 0 || !formulaPin(planPin) || fields["--expect-task"] && !formulaPin(taskPin) {
		return fail(al.Invalid)
	}
	var revision uint64
	if fields["--revision"] {
		n, e := checkpointNumber(opts["--revision"], ^uint64(0))
		if e != nil {
			return fail(al.CodeOf(e))
		}
		revision = n
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if source == "" {
		state, e := readEventStore(store)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		host := process.PrefixHost{DB: eventSnapshotStore{state}}
		var out any
		if command == "checkpoint-task-status" {
			out, e = host.TaskStatus(id, planPin, taskPin)
		} else {
			out, e = host.TaskResult(id, planPin, taskPin, revision)
		}
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if e != nil {
			return fail(al.CodeOf(e))
		}
		return out, nil
	}
	var limits process.PrefixLimits
	var workers int
	if fields["--input"] {
		for _, x := range []struct {
			key string
			max uint64
			dst *int
		}{
			{"--steps", 100000, &limits.Steps}, {"--bytes", 1 << 20, &limits.Bytes}, {"--retries", 32, &limits.Retries},
			{"--timeout-ms", 30000, &limits.TimeoutMS}, {"--workers", 128, &workers},
		} {
			n, e := checkpointNumber(opts[x.key], x.max)
			if e != nil {
				return fail(al.CodeOf(e))
			}
			*x.dst = int(n)
		}
	}
	raw, e := readHubFile(source, 1<<20)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	plan, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: s})
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if plan.Hash() != planPin {
		return fail(al.Conflict)
	}
	if e = plan.RequirePure(); e != nil {
		return fail(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if command == "checkpoint-task-advance" {
		db, closeStore, e := openExistingEventStore(store)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		defer closeStore()
		out, e := (process.PrefixHost{DB: db}).AdvanceTask(ctx, id, revision, plan, taskPin)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		return out, nil
	}
	nonce, e := readHubFile(opts["--nonce-file"], 64)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if !formulaPin(string(nonce)) {
		return fail(al.Invalid)
	}
	raw, e = readHubFile(opts["--input"], 256<<10)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	decoded, e := al.Decode(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	input, ok := decoded.(al.Inputs)
	if !ok {
		return fail(al.Invalid)
	}
	preview, e := process.ReviewPrefixTask(ctx, id, plan, input, limits, workers, string(nonce))
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if command == "checkpoint-task-review" {
		return preview, nil
	}
	if preview.TaskSHA256 != taskPin {
		return fail(al.Conflict)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	db, closeStore, e := openWatchStore(store)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	defer closeStore()
	out, e := (process.PrefixHost{DB: db}).StartTask(ctx, id, plan, input, limits, workers, string(nonce), taskPin)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	return out, nil
}
