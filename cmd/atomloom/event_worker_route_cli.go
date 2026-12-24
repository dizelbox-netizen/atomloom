package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const eventWorkerCLIFileCap = 256 << 10
const eventWorkerCLISpecCap = 16 << 10

type eventWorkerCLIProfile struct {
	event, worker                                       []byte
	eventSHA, workerSHA, eventPlan, workerPlan, specSHA string
	attempts                                            int
}

func eventWorkerCLIDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func eventWorkerCLIRead(path, pin string, cap int64) ([]byte, error) {
	if !queueCLIPath(path) || !formulaPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	b, e := readHubFile(path, cap)
	if e != nil {
		return nil, e
	}
	if eventWorkerCLIDigest(b) != pin {
		return nil, al.Reject(al.Conflict)
	}
	return b, nil
}
func eventWorkerCLIFlags(args []string) (map[string]string, error) {
	if len(args) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	fields := []string{"--event-document", "--worker-document", "--route-spec", "--expect-route-spec"}
	if args[0] != "event-worker-review" {
		fields = append(fields, "--store", "--id", "--expect-binding")
	}
	switch args[0] {
	case "event-worker-review", "event-worker-status":
	case "event-worker-arm":
		fields = append(fields, "--source", "--type", "--not-before", "--deadline")
	case "event-worker-signal":
		fields = append(fields, "--event", "--expect-event-file", "--revision")
	case "event-worker-advance":
		fields = append(fields, "--expect-event", "--revision")
	case "event-worker-cancel":
		fields = append(fields, "--revision")
	case "event-worker-run":
		fields = append(fields, "--revision", "--job", "--expect-task", "--expect-worker-plan", "--node")
	default:
		return nil, al.Reject(al.Invalid)
	}
	if len(args) != 1+2*len(fields) {
		return nil, al.Reject(al.Invalid)
	}
	allow := map[string]bool{}
	for _, k := range fields {
		allow[k] = true
	}
	out := map[string]string{}
	for i := 1; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		if !allow[k] || out[k] != "" || v == "" || strings.HasPrefix(v, "--") || strings.ContainsRune(v, 0) {
			return nil, al.Reject(al.Invalid)
		}
		out[k] = v
	}
	for _, k := range []string{"--event-document", "--worker-document", "--route-spec", "--store", "--event"} {
		if v := out[k]; v != "" && !queueCLIPath(v) {
			return nil, al.Reject(al.Invalid)
		}
	}
	for _, k := range []string{"--expect-route-spec", "--expect-binding", "--expect-event-file", "--expect-event", "--expect-task", "--expect-worker-plan"} {
		if v := out[k]; v != "" && !formulaPin(v) {
			return nil, al.Reject(al.Invalid)
		}
	}
	id := out["--id"]
	if len(id) > 128 || strings.IndexFunc(id, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.')
	}) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if cmd := args[0]; cmd == "event-worker-run" && (!queueResultID(out["--job"]) || out["--node"] != "local-a" && out["--node"] != "local-b") {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}
func eventWorkerCLIProfileRead(opts map[string]string) (eventWorkerCLIProfile, error) {
	var p eventWorkerCLIProfile
	raw, e := eventWorkerCLIRead(opts["--route-spec"], opts["--expect-route-spec"], eventWorkerCLISpecCap)
	if e != nil {
		return p, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return p, e
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 7 || m["schema"] != int64(1) || m["queue_profile"] != "local-v1" {
		return p, al.Reject(al.Invalid)
	}
	a, ok := m["attempts"].(int64)
	if !ok || a < 1 || a > 16 {
		return p, al.Reject(al.Invalid)
	}
	values := []*string{&p.eventSHA, &p.eventPlan, &p.workerSHA, &p.workerPlan}
	for i, k := range []string{"event_sha256", "event_plan_sha256", "worker_sha256", "worker_plan_sha256"} {
		s, ok := m[k].(string)
		if !ok || !formulaPin(s) {
			return p, al.Reject(al.Invalid)
		}
		*values[i] = s
	}
	p.attempts = int(a)
	p.specSHA = opts["--expect-route-spec"]
	p.event, e = eventWorkerCLIRead(opts["--event-document"], p.eventSHA, eventWorkerCLIFileCap)
	if e != nil {
		return p, e
	}
	p.worker, e = eventWorkerCLIRead(opts["--worker-document"], p.workerSHA, eventWorkerCLIFileCap)
	return p, e
}
func (p eventWorkerCLIProfile) route(store al.Store, atoms al.Snapshot) (*process.EventWorkerRoute, error) {
	return process.NewEventWorkerRoute(store, nil, atoms, p.event, p.eventPlan, queueCLIConfig(), p.worker, p.workerPlan, p.attempts)
}
func eventWorkerCLIReceipt(cmd string, x process.EventWorkerRecord, changed *bool) al.Inputs {
	// Never expose an accepted envelope, arbitrary error/stage, or lease credentials.
	rec := al.Inputs{"id": x.ID, "binding": x.Binding, "event_plan_sha256": x.EventPlanSHA256, "worker_plan_sha256": x.WorkerPlanSHA256, "status": x.Status, "revision": x.Revision, "source": x.Source, "type": x.Type, "not_before": x.NotBefore, "deadline": x.Deadline}
	if x.EventID != "" {
		rec["event_id"] = x.EventID
		rec["event_sha256"] = x.EventSHA256
	}
	if x.Status == process.EventWorkerAdmitted {
		rec["worker_inputs"] = x.Result
		rec["admission"] = x.Admission
	}
	out := al.Inputs{"schema": 1, "operation": cmd, "record": rec}
	if changed != nil {
		out["changed"] = *changed
	}
	return out
}
func eventWorkerCLIReply(ctx context.Context, out al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	return out, nil
}
func eventWorkerRouteCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	v, e := eventWorkerRouteCLI(ctx, atoms, args, runSelfWorker)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return v, nil
}
func eventWorkerRouteCLI(ctx context.Context, atoms al.Snapshot, args []string, execute process.WorkerExecutor) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	opts, e := eventWorkerCLIFlags(args)
	if e != nil {
		return nil, e
	}
	p, e := eventWorkerCLIProfileRead(opts)
	if e != nil {
		return nil, e
	}
	// Compile and prove all raw + semantic pins before opening any owner store.
	inert, e := p.route(&al.Memory{}, atoms)
	if e != nil {
		return nil, e
	}
	cmd := args[0]
	if cmd == "event-worker-review" {
		return eventWorkerCLIReply(ctx, al.Inputs{"schema": 1, "operation": cmd, "binding": inert.Binding(), "route_spec_sha256": p.specSHA, "event_sha256": p.eventSHA, "worker_sha256": p.workerSHA, "event_plan_sha256": p.eventPlan, "worker_plan_sha256": p.workerPlan, "attempts": p.attempts, "queue_profile": "local-v1"})
	}
	if inert.Binding() != opts["--expect-binding"] {
		return nil, al.Reject(al.Conflict)
	}
	id, dir := opts["--id"], opts["--store"]
	var rev uint64
	if s := opts["--revision"]; s != "" {
		rev, e = strconv.ParseUint(s, 10, 64)
		if e != nil || rev == 0 || strconv.FormatUint(rev, 10) != s {
			return nil, al.Reject(al.Invalid)
		}
	}
	var due, deadline time.Time
	if cmd == "event-worker-arm" {
		due, e = parseEventStatusAt(opts["--not-before"])
		if e != nil {
			return nil, e
		}
		deadline, e = parseEventStatusAt(opts["--deadline"])
		if e != nil {
			return nil, e
		}
		// Native validation on a throwaway memory store before an explicit arm
		// can initialize a disk store. No event/Worker formula executes.
		if _, e = inert.Arm(id, opts["--source"], opts["--type"], due, deadline); e != nil {
			return nil, e
		}
	}
	var envelope []byte
	if cmd == "event-worker-signal" {
		envelope, e = eventWorkerCLIRead(opts["--event"], opts["--expect-event-file"], eventWorkerCLIFileCap)
		if e != nil {
			return nil, e
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if cmd == "event-worker-status" {
		state, e := readEventStore(dir)
		if e != nil {
			return nil, e
		}
		route, e := p.route(eventSnapshotStore{state}, atoms)
		if e != nil {
			return nil, e
		}
		x, e := route.Get(id)
		if e != nil {
			return nil, e
		}
		return eventWorkerCLIReply(ctx, eventWorkerCLIReceipt(cmd, x, nil))
	}
	// Only arm may initialize. Every later command needs the already existing
	// private store; the write lock spans retrieval and exact task claim.
	open := openExistingEventStore
	if cmd == "event-worker-arm" {
		open = openQueueCLISubmitStore
	}
	db, closeStore, e := open(dir)
	if e != nil {
		return nil, e
	}
	defer closeStore()
	route, e := p.route(db, atoms)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	var x process.EventWorkerRecord
	changed := true
	switch cmd {
	case "event-worker-arm":
		x, e = route.Arm(id, opts["--source"], opts["--type"], due, deadline)
	case "event-worker-signal":
		x, changed, e = route.Signal(id, rev, envelope)
	case "event-worker-advance":
		x, changed, e = route.Advance(ctx, id, rev, opts["--expect-event"])
	case "event-worker-cancel":
		x, e = route.Cancel(id, rev)
	case "event-worker-run":
		x, e = route.Get(id)
		if e != nil {
			return nil, e
		}
		if x.Status != process.EventWorkerAdmitted || x.Revision != rev || x.Admission == nil || x.Admission.Job != opts["--job"] || x.Admission.PlanSHA256 != opts["--expect-worker-plan"] || x.Admission.TaskSHA256 != opts["--expect-task"] {
			return nil, al.Reject(al.Conflict)
		}
		return eventWorkerCLIClaim(ctx, db, atoms, x, opts["--node"], execute)
	default:
		return nil, al.Reject(al.Invalid)
	}
	if e != nil {
		return nil, e
	}
	return eventWorkerCLIReply(ctx, eventWorkerCLIReceipt(cmd, x, &changed))
}
func eventWorkerCLIClaim(ctx context.Context, db al.Store, atoms al.Snapshot, x process.EventWorkerRecord, node string, execute process.WorkerExecutor) (any, error) {
	if execute == nil {
		return nil, al.Reject(al.Invalid)
	}
	q, e := workerqueue.OpenExisting(db, atoms, nil, queueCLIConfig())
	if e != nil {
		return nil, e
	}
	pin := workerqueue.JobPin{Job: x.Admission.Job, PlanSHA256: x.Admission.PlanSHA256, TaskSHA256: x.Admission.TaskSHA256}
	a, ok, e := q.ClaimPinned(ctx, node, pin)
	if e != nil {
		return nil, e
	}
	out := eventWorkerCLIReceipt("event-worker-run", x, nil)
	out["claimed"] = ok
	if !ok {
		s, e := q.Get(pin.Job)
		if e != nil {
			return nil, e
		}
		if s.PlanHash != pin.PlanSHA256 || s.TaskHash != pin.TaskSHA256 {
			return nil, al.Reject(al.Conflict)
		}
		out["worker"] = al.Inputs{"job": s.Job, "attempt": s.Attempt, "status": s.Status, "plan_sha256": s.PlanHash, "task_sha256": s.TaskHash}
		return eventWorkerCLIReply(ctx, out)
	}
	if a.Job != pin.Job || a.PlanHash != pin.PlanSHA256 || a.TaskHash != pin.TaskSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	result, e := execute(ctx, process.Work{Binding: a.Token, PlanHash: a.PlanHash, Formula: a.Formula, Inputs: a.Inputs})
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	c := workerqueue.Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt}
	if e != nil {
		switch code := al.CodeOf(e); code {
		case al.Canceled:
			c.Error = al.Temporary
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
		return nil, e
	}
	w := al.Inputs{"job": r.Job, "attempt": r.Attempt, "status": r.Status, "plan_sha256": pin.PlanSHA256, "task_sha256": pin.TaskSHA256}
	if r.Error != "" {
		w["code"] = r.Error
	}
	out["worker"] = w
	return eventWorkerCLIReply(ctx, out)
}
