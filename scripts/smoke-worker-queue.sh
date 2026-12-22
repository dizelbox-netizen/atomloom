#!/bin/sh
# Exercise the public workerqueue API from a standalone module and three local process invocations.
set -eu

case "$(uname -s)" in
    Darwin|Linux|FreeBSD) ;;
    *) printf '%s\n' 'This smoke test requires native AtomLoom FileStore support (macOS/Linux/FreeBSD).' >&2; exit 1 ;;
esac

requested_go=${GO:-go}
go_bin=$(command -v "$requested_go") || {
    printf 'FAIL: could not locate Go: %s\n' "$requested_go" >&2
    exit 1
}
case "$go_bin" in
    /*) ;;
    */*) go_bin="$(pwd -P)/$go_bin" ;;
    *) printf 'FAIL: Go did not resolve to an executable path: %s\n' "$go_bin" >&2; exit 1 ;;
esac

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d /tmp/atomloom-worker-smoke.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM
cd "$scratch"

export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
export GOFLAGS= GOPRIVATE= GONOPROXY=none GONOSUMDB=none
# Respect the host's native GOOS/GOARCH rather than an inherited cross target.
unset GOOS GOARCH
"$go_bin" mod init example.org/atomloom-worker-smoke
"$go_bin" mod edit -require=github.com/dizelbox-netizen/atomloom@v0.0.0 \
    "-replace=github.com/dizelbox-netizen/atomloom=$repo"

cat > main.go <<'GO'
package main

import (
    "bytes"
    "context"
    "encoding/json"
    "fmt"
    "log"
    "math"
    "os"
    "time"

    al "github.com/dizelbox-netizen/atomloom"
    "github.com/dizelbox-netizen/atomloom/std"
    "github.com/dizelbox-netizen/atomloom/workerqueue"
)

const job = "smoke"
const exact = `{"result":9223372036854775807}`
const source = `{
  "schema": 1, "name": "worker_smoke", "inputs": {"n":"int64"},
  "steps": [{"id":"add","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":1}}}],
  "outputs": {"result":{"ref":"steps.add"}}
}`

type clock struct{ at time.Time }
func (c clock) Now() time.Time { return c.at }
func (c clock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }

type proof struct {
    Completion workerqueue.Completion
    Receipt    workerqueue.Receipt
}

func pass(ok bool, message string) {
    if !ok { log.Fatal(message) }
}

func check(err error) {
    if err != nil { log.Fatal(err) }
}

func encode(path string, value any) {
    raw, err := json.Marshal(value)
    check(err)
    check(os.WriteFile(path, raw, 0600))
}

func read(path string, value any) {
    raw, err := os.ReadFile(path)
    check(err)
    check(json.Unmarshal(raw, value))
}

func compute(ctx context.Context, atoms al.Snapshot, a workerqueue.Assignment) workerqueue.Completion {
    p, err := (al.Compiler{Atoms: atoms}).CompileJSON(a.Formula)
    check(err)
    pass(p.Hash() == a.PlanHash && bytes.Equal(a.Formula, p.Canonical()), "assignment plan identity differs")
    input, err := al.Decode(a.Inputs)
    check(err)
    out, err := p.Run(ctx, input.(al.Inputs))
    check(err)
    pass(out["result"] == int64(math.MaxInt64), "computed value lost int64 precision")
    raw, err := json.Marshal(out)
    check(err)
    pass(string(raw) == exact, "serialized value lost int64 precision")
    return workerqueue.Completion{Token:a.Token, PlanHash:a.PlanHash, TaskHash:a.TaskHash, Attempt:a.Attempt, Outputs:raw}
}

func run(stage string) error {
    ctx := context.Background()
    config := workerqueue.Config{Nodes:[]string{"node-a","node-b"}, Lease:10*time.Second, RetryDelay:time.Second}
    c := clock{at:time.Unix(1000,0).UTC()}
    atoms := std.Registry().Snapshot()
    store, err := al.OpenFileStore("coordinator-state")
    check(err)
    defer func() { check(store.Close()) }()
    q, err := workerqueue.New(store, atoms, &c, config)
    check(err)
    switch stage {
    case "claim":
        f, err := al.Parse([]byte(source))
        check(err)
        s, err := q.Submit(ctx, job, f, al.Inputs{"n":int64(math.MaxInt64-1)}, 2)
        check(err)
        pass(s.Status == workerqueue.Queued, "submission did not queue")
        _, got, err := q.Claim(ctx, "unexpected-node")
        pass(!got && al.Is(err, al.Denied), "unconfigured node was not denied")
        a, got, err := q.Claim(ctx, "node-a")
        check(err)
        pass(got && a.Job == job && a.Node == "node-a" && a.Attempt == 1, "first claim incorrect")
        encode("claim-a.json", compute(ctx, atoms, a))
    case "reclaim":
        _, got, err := q.Claim(ctx, "node-b")
        check(err)
        pass(!got, "node B reclaimed before the lease expired")
        c.at = c.at.Add(config.Lease)
        a, got, err := q.Claim(ctx, "node-b")
        check(err)
        pass(got && a.Job == job && a.Node == "node-b" && a.Attempt == 2, "second claim incorrect")
        var old workerqueue.Completion
        read("claim-a.json", &old)
        pass(a.Token != old.Token && a.TaskHash == old.TaskHash && a.PlanHash == old.PlanHash, "reclaim identity mismatch")
        _, err = q.Finish(ctx, "node-a", job, old)
        pass(al.Is(err, al.Conflict), "stale node A completion was not rejected")
        completion := compute(ctx, atoms, a)
        _, err = q.Finish(ctx, "node-a", job, completion)
        pass(al.Is(err, al.Conflict), "current completion accepted from a different configured node")
        receipt, err := q.Finish(ctx, "node-b", job, completion)
        check(err)
        pass(receipt.Status == workerqueue.Succeeded && receipt.Attempt == 2, "result did not settle")
        encode("receipt-b.json", proof{Completion:completion, Receipt:receipt})
    case "replay":
        c.at = c.at.Add(2*config.Lease)
        var prior proof
        read("receipt-b.json", &prior)
        receipt, err := q.Finish(ctx, "node-b", job, prior.Completion)
        check(err)
        pass(receipt == prior.Receipt, "identical replay did not return original receipt")
        prior.Completion.Outputs = []byte(`{"result":0}`)
        _, err = q.Finish(ctx, "node-b", job, prior.Completion)
        pass(al.Is(err, al.Conflict), "changed replay was not rejected")
        s, err := q.Get(job)
        check(err)
        pass(s.Status == workerqueue.Succeeded && s.Attempt == 2 && string(s.Result) == exact, "stored exact result changed")
        _, got, err := q.Claim(ctx, "node-a")
        check(err)
        pass(!got, "terminal job was assigned again")
    default:
        return fmt.Errorf("invalid smoke stage %q", stage)
    }
    fmt.Println("Worker queue:", stage, "passed")
    return nil
}

func main() {
    check(run(os.Args[1]))
}
GO

"$go_bin" build -mod=mod -o "$scratch/consumer" .
"$scratch/consumer" claim
if [ -n "${ATOMLOOM_WORKER_TEST_BINARY:-}" ]; then
    cp "$scratch/coordinator-state/state.json" "$scratch/before-lease.json"
    before=$("$ATOMLOOM_WORKER_TEST_BINARY" queue-status --dir "$scratch/coordinator-state" --at 1970-01-01T00:16:49.999999999Z)
    expired=$("$ATOMLOOM_WORKER_TEST_BINARY" queue-status --dir "$scratch/coordinator-state" --at 1970-01-01T00:16:50Z)
    case $before in *'"running_active":1,"running_expired":0'*) ;; *) exit 1;; esac
    case $expired in *'"running_active":0,"running_expired":1'*) ;; *) exit 1;; esac
    cmp "$scratch/before-lease.json" "$scratch/coordinator-state/state.json"
    printf '%s\n' 'Built queue-status CLI: exact lease boundary observed without mutating the store.'
fi
"$scratch/consumer" reclaim
"$scratch/consumer" replay
if [ -n "${ATOMLOOM_WORKER_TEST_BINARY:-}" ]; then
    cp "$scratch/coordinator-state/state.json" "$scratch/before-status.json"
    status=$("$ATOMLOOM_WORKER_TEST_BINARY" queue-status --dir "$scratch/coordinator-state")
    expected='{"status":"ok","counts":{"queued":0,"running":0,"retrying":0,"succeeded":1,"rejected":0,"canceled":0},"retained":1,"retired":0,"retained_limit":32,"retired_limit":65536}'
    [ "$status" = "$expected" ] || { printf '%s\n' 'Unexpected queue-status diagnostic' >&2; exit 1; }
    cmp "$scratch/before-status.json" "$scratch/coordinator-state/state.json"
    if "$ATOMLOOM_WORKER_TEST_BINARY" queue-status --dir "$scratch/absent-store" >"$scratch/absent-out" 2>"$scratch/absent-error"; then
        printf '%s\n' 'Missing queue unexpectedly reported success' >&2
        exit 1
    fi
    [ ! -e "$scratch/absent-store" ]
    [ ! -s "$scratch/absent-out" ]
    printf '%s\n' 'Built queue-status CLI: aggregate metadata only, no state changes.'
fi
printf '%s\n' 'Worker queue smoke: 3 local coordinator processes, 2 synthetic nodes, exact int64, durable reclaim and receipt replay; no network.'
