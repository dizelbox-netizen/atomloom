package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacejob"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const queueCLIMaxBatch = 8
const queueCLIJobBytes = workspacejob.MaxJobBytes

func queueCLIConfig() workerqueue.Config {
	return workerqueue.Config{
		Nodes:      []string{"local-a", "local-b"},
		Lease:      20 * time.Second,
		RetryDelay: time.Second,
	}
}

type queueCLISubmission workspacejob.Submission

type queueCLIReceipt struct {
	Job     string             `json:"job"`
	Attempt int                `json:"attempt"`
	Status  workerqueue.Status `json:"status"`
	Code    al.Code            `json:"code,omitempty"`
}

type queueCLIIdentityReceipt struct {
	queueCLIReceipt
	PlanSHA256 string `json:"plan_sha256"`
	TaskSHA256 string `json:"task_sha256"`
}

type queueCLIReport struct {
	Processed int               `json:"processed"`
	Receipts  []queueCLIReceipt `json:"receipts"`
}

func queueCLIPath(s string) bool {
	return formulaOptionPath(s) && strings.IndexByte(s, 0) < 0
}

func parseQueueCLIJob(raw []byte) (queueCLISubmission, error) {
	return parseQueueCLIJobMode(raw, false)
}

func parseQueueCLIJobMode(raw []byte, allowBundle bool) (queueCLISubmission, error) {
	job, err := workspacejob.DecodeJob(raw, allowBundle)
	return queueCLISubmission(job), err
}

func (j queueCLISubmission) submit(ctx context.Context, q *workerqueue.Queue) (workerqueue.Snapshot, error) {
	if j.Document != nil {
		return q.SubmitDocument(ctx, j.ID, j.Document, j.Inputs, j.Attempts)
	}
	return q.Submit(ctx, j.ID, j.Formula, j.Inputs, j.Attempts)
}

func safeQueueRunError(e error) error {
	if e == nil {
		return nil
	}
	return al.Reject(al.CodeOf(e))
}

func queueLifecycleCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) < 3 || args[1] != "--dir" || !queueCLIPath(args[2]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	dir := args[2]
	switch args[0] {
	case "queue-submit":
		includeIdentity := len(args) == 6 && args[5] == "--include-identity"
		if (len(args) != 5 && !includeIdentity) || args[3] != "--job" || !queueCLIPath(args[4]) {
			return nil, al.Reject(al.Invalid)
		}
		// Validate in memory before touching the owner store.
		job, _, e := prepareQueueCLISubmission(ctx, atoms, args[4])
		if e != nil {
			return nil, e
		}
		store, closeStore, e := openQueueCLISubmitStore(dir)
		if e != nil {
			return nil, safeQueueRunError(e)
		}
		defer closeStore()
		q, e := workerqueue.New(store, atoms, nil, queueCLIConfig())
		if e != nil {
			return nil, safeQueueRunError(e)
		}
		r, e := job.submit(ctx, q)
		if e != nil {
			return nil, safeQueueRunError(e)
		}
		receipt := queueCLIReceipt{r.Job, r.Attempt, r.Status, r.Error}
		if includeIdentity {
			return queueCLIIdentityReceipt{receipt, r.PlanHash, r.TaskHash}, nil
		}
		return receipt, nil
	case "queue-run":
		if len(args) != 7 || args[3] != "--node" || (args[4] != "local-a" && args[4] != "local-b") || args[5] != "--limit" {
			return nil, al.Reject(al.Invalid)
		}
		limit, e := strconv.Atoi(args[6])
		if e != nil || limit < 1 || limit > queueCLIMaxBatch || strconv.Itoa(limit) != args[6] {
			return nil, al.Reject(al.Invalid)
		}
		store, closeStore, e := openQueueCLIRunStore(dir)
		if e != nil {
			return nil, safeQueueRunError(e)
		}
		defer closeStore()
		q, e := workerqueue.OpenExisting(store, atoms, nil, queueCLIConfig())
		if e != nil {
			return nil, safeQueueRunError(e)
		}
		return runQueueCLI(ctx, q, args[4], limit, runSelfWorker)
	default:
		return nil, al.Reject(al.Invalid)
	}
}

func runQueueCLI(ctx context.Context, q *workerqueue.Queue, node string, limit int, worker process.WorkerExecutor) (queueCLIReport, error) {
	out := queueCLIReport{Receipts: make([]queueCLIReceipt, 0, limit)}
	for out.Processed < limit {
		a, ok, e := q.Claim(ctx, node)
		if e != nil {
			return queueCLIReport{}, safeQueueRunError(e)
		}
		if !ok {
			break
		}
		work := process.Work{Binding: a.Token, PlanHash: a.PlanHash, Formula: a.Formula, Inputs: a.Inputs}
		result, e := worker(ctx, work)
		// If the owner stops the command, do not commit an ambiguous result.
		// The persisted lease will expire and allow pure recomputation.
		if ctx.Err() != nil {
			return queueCLIReport{}, al.Reject(al.Canceled)
		}
		c := workerqueue.Completion{Token: a.Token, TaskHash: a.TaskHash, PlanHash: a.PlanHash, Attempt: a.Attempt}
		if e != nil {
			switch code := al.CodeOf(e); code {
			case al.Canceled:
				c.Error = al.Temporary // child deadline, owner still present
			case al.Temporary, al.Unavailable, al.Invalid:
				c.Error = code
			default:
				c.Error = al.Failed
			}
		} else if result.Binding != a.Token || result.PlanHash != a.PlanHash || len(result.Outputs) > 512<<10 {
			c.Error = al.Failed
		} else {
			c.Outputs = result.Outputs
		}
		r, e := q.Finish(ctx, node, a.Job, c)
		if e != nil {
			return queueCLIReport{}, safeQueueRunError(e)
		}
		out.Receipts = append(out.Receipts, queueCLIReceipt{r.Job, r.Attempt, r.Status, r.Error})
		out.Processed++
	}
	return out, nil
}
