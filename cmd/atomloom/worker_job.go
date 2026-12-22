package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type workerJobReceipt struct {
	Job        string    `json:"job"`
	SHA256     string    `json:"sha256"`
	PlanSHA256 string    `json:"plan_sha256"`
	Outputs    al.Inputs `json:"outputs"`
}

func workerJobCommand(ctx context.Context, atoms al.Snapshot, args []string, stdin io.Reader) (any, error) {
	return workerJob(ctx, atoms, args, stdin, runSelfWorker)
}

func workerJob(ctx context.Context, atoms al.Snapshot, args []string, stdin io.Reader, execute process.WorkerExecutor) (any, error) {
	reply, err := runPinnedWorkerJob(ctx, atoms, args, stdin, execute)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return reply, nil
}

func runPinnedWorkerJob(ctx context.Context, atoms al.Snapshot, args []string, stdin io.Reader, execute process.WorkerExecutor) (workerJobReceipt, error) {
	var zero workerJobReceipt
	if stdin == nil || execute == nil || len(args) != 5 || args[0] != "worker-run-job" {
		return zero, al.Reject(al.Invalid)
	}
	var jobPin, planPin string
	for i := 1; i < len(args); i += 2 {
		key, value := args[i], args[i+1]
		if !formulaPin(value) {
			return zero, al.Reject(al.Invalid)
		}
		switch {
		case key == "--sha256" && jobPin == "":
			jobPin = value
		case key == "--expect-plan" && planPin == "":
			planPin = value
		default:
			return zero, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, queueCLIJobBytes+1))
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if err != nil {
		return zero, al.Reject(al.Unavailable)
	}
	if len(raw) > queueCLIJobBytes {
		return zero, al.Reject(al.Limit)
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != jobPin {
		return zero, al.Reject(al.Conflict)
	}
	job, err := parseQueueCLIJobMode(raw, true)
	if err != nil {
		return zero, err
	}
	// Match the queue envelope ID contract but never open a queue.
	if len(job.ID) > 64 || strings.Contains(job.ID, ".") || !al.ValidOperationKey(job.ID+"@1.0.0") {
		return zero, al.Reject(al.Invalid)
	}
	c := al.Compiler{Atoms: atoms}
	var plan *al.Plan
	if job.Document != nil {
		plan, err = textdsl.CompileDocumentJSON(job.Document, c)
	} else {
		plan, err = c.Compile(job.Formula)
	}
	if err != nil {
		return zero, err
	}
	if plan.Hash() != planPin {
		return zero, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	host := process.Host{DB: new(al.Memory)}
	// StartWorker validates aggregate purity and frozen typed inputs. The
	// envelope's max_attempts is validated but not used to authorize retries.
	run, err := host.StartWorker("pinned-job", plan, job.Inputs, 1)
	if err != nil {
		return zero, err
	}
	run, err = host.TickWorker(ctx, run.ID, run.Revision, plan, execute, workerTimeout)
	if err != nil {
		return zero, err
	}
	if run.Status != process.Succeeded || len(run.Results) != 1 {
		return zero, al.Reject(normalizedWorkerCode(run.Error))
	}
	value, err := al.Decode(run.Results[0])
	if err != nil {
		return zero, err
	}
	outputs, ok := value.(al.Inputs)
	if !ok {
		return zero, al.Reject(al.Invalid)
	}
	return workerJobReceipt{Job: job.ID, SHA256: jobPin, PlanSHA256: planPin, Outputs: outputs}, nil
}
