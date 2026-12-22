package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
)

func workerJobPin(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func workerJobFixture(t *testing.T, atoms al.Snapshot, id string) ([]byte, string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "queued-pure-flow", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := parseQueueCLIJob(raw)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := (al.Compiler{Atoms: atoms}).Compile(job.Formula)
	if err != nil {
		t.Fatal(err)
	}
	return raw, plan.Hash()
}

func TestPinnedWorkerJobExactAndSingleAttempt(t *testing.T) {
	atoms := std.Registry().Snapshot()
	for _, tc := range []struct {
		id   string
		want int64
	}{{"max-boundary", math.MaxInt64}, {"min-boundary", math.MinInt64}} {
		t.Run(tc.id, func(t *testing.T) {
			raw, pin := workerJobFixture(t, atoms, tc.id)
			args := []string{"worker-run-job", "--expect-plan", pin, "--sha256", workerJobPin(raw)}
			calls := 0
			exec := func(ctx context.Context, work process.Work) (process.WorkResult, error) {
				calls++
				p, e := (al.Compiler{Atoms: atoms}).CompileJSON(work.Formula)
				if e != nil || p.Hash() != pin || work.PlanHash != pin {
					t.Fatalf("wrong worker plan: %v", e)
				}
				v, e := al.Decode(work.Inputs)
				if e != nil {
					t.Fatal(e)
				}
				result, e := p.Execute(ctx, v.(al.Inputs), al.Limits{})
				if e != nil {
					t.Fatal(e)
				}
				out, e := json.Marshal(result)
				return process.WorkResult{Binding: work.Binding, PlanHash: pin, Outputs: out}, e
			}
			got, e := workerJob(context.Background(), atoms, args, bytes.NewReader(raw), exec)
			receipt, ok := got.(workerJobReceipt)
			if !ok || e != nil || calls != 1 || receipt.Job != tc.id || receipt.PlanSHA256 != pin ||
				receipt.SHA256 != workerJobPin(raw) || receipt.Outputs["result"] != tc.want {
				t.Fatalf("wrong exact receipt: %#v, %v; calls=%d", got, e, calls)
			}
			calls = 0
			got, e = workerJob(context.Background(), atoms, args, bytes.NewReader(raw), func(context.Context, process.Work) (process.WorkResult, error) {
				calls++
				return process.WorkResult{}, fmt.Errorf("fixture secret marker: %w", al.Reject(al.Temporary))
			})
			if got != nil || !al.Is(e, al.Temporary) || calls != 1 || strings.Contains(e.Error(), "secret marker") {
				t.Fatalf("worker failure retried or leaked: %#v, %v; calls=%d", got, e, calls)
			}
		})
	}
}

func TestPinnedWorkerJobRejectsBeforeDispatch(t *testing.T) {
	reg := std.Registry()
	if err := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.worker_read", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int},
			Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.worker_read"}},
		Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("effect invoked"); return nil, nil },
	}); err != nil {
		t.Fatal(err)
	}
	atoms := reg.Snapshot()
	raw, pin := workerJobFixture(t, atoms, "max-boundary")
	pinned := func(data []byte, plan string) []string {
		return []string{"worker-run-job", "--sha256", workerJobPin(data), "--expect-plan", plan}
	}
	effect := bytes.Replace(raw, []byte("integer.add@1.0.0"), []byte("fixture.worker_read@1.0.0"), 1)
	invalidInput := bytes.Replace(raw, []byte("9223372036854775806"), []byte(`"not an int"`), 1)
	badID := bytes.Replace(raw, []byte(`"id": "max-boundary"`), []byte(`"id": "private.id"`), 1)
	malformed := []byte("fixture secret marker")
	invalidPlan := strings.Repeat("a", 64)
	large := bytes.Repeat([]byte{' '}, queueCLIJobBytes+1)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		data []byte
		args []string
		ctx  context.Context
		want al.Code
	}{
		{"before parse", malformed, pinned(raw, pin), t.Context(), al.Conflict},
		{"malformed", malformed, pinned(malformed, pin), t.Context(), al.Invalid},
		{"wrong plan", raw, pinned(raw, invalidPlan), t.Context(), al.Conflict},
		{"effect", effect, pinned(effect, pin), t.Context(), al.Denied},
		{"typed input", invalidInput, pinned(invalidInput, pin), t.Context(), al.Invalid},
		{"invalid queue id", badID, pinned(badID, pin), t.Context(), al.Invalid},
		{"duplicates", raw, []string{"worker-run-job", "--sha256", workerJobPin(raw), "--sha256", pin}, t.Context(), al.Invalid},
		{"bounded", large, pinned(large, pin), t.Context(), al.Limit},
		{"canceled", raw, pinned(raw, pin), canceled, al.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, e := workerJob(tc.ctx, atoms, tc.args, bytes.NewReader(tc.data),
				func(context.Context, process.Work) (process.WorkResult, error) {
					t.Fatal("invalid job was dispatched")
					return process.WorkResult{}, nil
				})
			if result != nil || !al.Is(e, tc.want) || strings.Contains(e.Error(), "secret marker") ||
				strings.Contains(e.Error(), "fixture.worker_read") {
				t.Fatalf("wanted sanitized %s; got %#v, %v", tc.want, result, e)
			}
		})
	}
}
