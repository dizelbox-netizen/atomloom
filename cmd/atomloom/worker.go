package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const workerTimeout = 12 * time.Second

// workerCommand dispatches one pure plan to the fixed local invoke process.
// Its memory store scopes leases and result validation to this command.
func workerCommand(ctx context.Context, args []string) (any, error) {
	if len(args) != 4 || args[0] != "worker-run" || args[2] != "--input" {
		return nil, al.Reject(al.Invalid)
	}
	formula, err := read(args[1])
	if err != nil {
		return nil, err
	}
	input, err := read(args[3])
	if err != nil {
		return nil, err
	}
	inputValue, err := al.Decode(input)
	if err != nil {
		return nil, err
	}
	inputs, ok := inputValue.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		return nil, err
	}
	compiler := al.Compiler{Atoms: reg.Snapshot()}
	plan, err := textdsl.CompileDocumentJSON(formula, compiler)
	if err != nil {
		return nil, err
	}
	host := process.Host{DB: new(al.Memory)}
	run, err := host.StartWorker("local-worker", plan, inputs, 1)
	if err != nil {
		return nil, err
	}
	run, err = host.TickWorker(ctx, run.ID, run.Revision, plan, runSelfWorker, workerTimeout)
	if err != nil {
		return nil, err
	}
	if run.Status != process.Succeeded || len(run.Results) != 1 {
		return nil, al.Reject(normalizedWorkerCode(run.Error))
	}
	return al.Decode(run.Results[0])
}

func runSelfWorker(ctx context.Context, work process.Work) (process.WorkResult, error) {
	envelope, err := workerRequest(work)
	if err != nil {
		return process.WorkResult{}, err
	}
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		return process.WorkResult{}, al.Reject(al.Unavailable)
	}
	dir, err := os.MkdirTemp("", "atomloom-worker-")
	if err != nil {
		return process.WorkResult{}, al.Reject(al.Unavailable)
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithTimeout(ctx, workerTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "invoke")
	cmd.Dir = dir
	cmd.Env = []string{"LANG=C", "LC_ALL=C", "TZ=UTC", "HOME=" + dir, "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir}
	cmd.Stdin = bytes.NewReader(envelope)
	stdout := workerStream{left: al.MaxBytes, retain: true}
	stderr := workerStream{left: 4096}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return process.WorkResult{}, al.Reject(al.Canceled)
	}
	if stdout.exceeded || stderr.exceeded {
		return process.WorkResult{}, al.Reject(al.Limit)
	}
	if err != nil {
		return process.WorkResult{}, al.Reject(al.Unavailable)
	}
	return workerReply(stdout.buf.Bytes(), work)
}

func isWorkerDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func workerRequest(work process.Work) ([]byte, error) {
	if !isWorkerDigest(work.Binding) || !isWorkerDigest(work.PlanHash) {
		return nil, al.Reject(al.Invalid)
	}
	if len(work.Formula) > al.MaxBytes || len(work.Inputs) > al.MaxBytes-len(work.Formula) {
		return nil, al.Reject(al.Limit)
	}
	for _, raw := range []json.RawMessage{work.Formula, work.Inputs} {
		v, err := al.Decode(raw)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if _, ok := v.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}

	// Marshal RawMessage rather than map[string]any decoded by encoding/json,
	// which otherwise rounds values such as max int64 via float64.
	req := al.Inputs{
		"protocol": protocolVersion, "request_id": work.Binding, "op": "run",
		"payload": al.Inputs{"formula": work.Formula, "inputs": work.Inputs},
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(payload) > al.MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	return payload, nil
}

func workerReply(raw []byte, work process.Work) (process.WorkResult, error) {
	var zero process.WorkResult
	v, err := al.Decode(raw)
	if err != nil {
		return zero, al.Reject(al.CodeOf(err))
	}
	body, ok := v.(al.Inputs)
	if !ok {
		return zero, al.Reject(al.Invalid)
	}
	if body["protocol"] != int64(protocolVersion) {
		return zero, al.Reject(al.Version)
	}
	if body["request_id"] != work.Binding {
		return zero, al.Reject(al.Conflict)
	}
	switch body["state"] {
	case "failed":
		if len(body) != 4 || !fieldsOnly(body, "protocol", "request_id", "state", "error") {
			return zero, al.Reject(al.Invalid)
		}
		failure, ok := body["error"].(al.Inputs)
		if !ok || !fieldsOnly(failure, "code", "message", "stage", "node") {
			return zero, al.Reject(al.Invalid)
		}
		code, hasCode := failure["code"].(string)
		_, hasMessage := failure["message"].(string)
		if !hasCode || code == "" || !hasMessage {
			return zero, al.Reject(al.Invalid)
		}
		for _, name := range []string{"stage", "node"} {
			if value, exists := failure[name]; exists {
				if _, isString := value.(string); !isString {
					return zero, al.Reject(al.Invalid)
				}
			}
		}
		return zero, al.Reject(normalizedWorkerCode(al.Code(code)))
	case "completed":
		if len(body) != 5 || !fieldsOnly(body, "protocol", "request_id", "state", "plan_hash", "outputs") {
			return zero, al.Reject(al.Invalid)
		}
		if body["plan_hash"] != work.PlanHash {
			return zero, al.Reject(al.Conflict)
		}
		if _, ok := body["outputs"].(al.Inputs); !ok {
			return zero, al.Reject(al.Invalid)
		}
	default:
		return zero, al.Reject(al.Invalid)
	}
	var encoded struct {
		Outputs json.RawMessage `json:"outputs"`
	}
	if json.Unmarshal(raw, &encoded) != nil {
		return zero, al.Reject(al.Invalid)
	}
	return process.WorkResult{Binding: work.Binding, PlanHash: work.PlanHash, Outputs: encoded.Outputs}, nil
}

func normalizedWorkerCode(code al.Code) al.Code {
	return al.CodeOf(al.Reject(code))
}

// workerStream bounds both OS pipe drains. Stderr is never retained, reported
// or forwarded, even when the command fails.
type workerStream struct {
	buf      bytes.Buffer
	left     int
	retain   bool
	exceeded bool
}

func (w *workerStream) Write(p []byte) (int, error) {
	n := min(w.left, len(p))
	if w.retain {
		_, _ = w.buf.Write(p[:n])
	}
	w.left -= n
	if n != len(p) {
		w.exceeded = true
		return n, al.Reject(al.Limit)
	}
	return n, nil
}
