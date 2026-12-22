package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

const hubPackReviewMaxBytes = 512 << 10

type hubPackReviewOperation struct {
	Key        string   `json:"key"`
	PlanSHA256 string   `json:"plan_sha256"`
	Inputs     al.Ports `json:"inputs"`
	Outputs    al.Ports `json:"outputs"`
}

type hubPackReviewTarget struct {
	ID       string   `json:"id"`
	SHA256   string   `json:"sha256"`
	Requires []string `json:"requires"`
}

type hubPackReviewReceipt struct {
	Schema       int                      `json:"schema"`
	Target       hubPackReviewTarget      `json:"target"`
	Dependencies []packs.PackDependencies `json:"dependencies"`
	Operations   []hubPackReviewOperation `json:"operations"`
}

func hubPackReviewCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	receipt, err := prepareHubPackReview(ctx, atoms, args)
	if err != nil {
		return nil, err
	}
	return receipt.raw, nil
}

type preparedHubReview struct {
	raw      json.RawMessage
	receipt  hubPackReviewReceipt
	prepared *packs.PreparedInstall
}

// prepareHubPackReview compile-checks an exact complete local closure without
// installing it anywhere or dispatching an operation.
func prepareHubPackReview(ctx context.Context, atoms al.Snapshot, args []string) (preparedHubReview, error) {
	refuse := func(code al.Code) (preparedHubReview, error) { return preparedHubReview{}, al.Reject(code) }
	if len(args) < 6 || (len(args)-3)%3 != 0 || args[0] != "hub-pack-review" || args[1] != "--profile" || args[2] != "v1" || args[3] != "--target" {
		return refuse(al.Invalid)
	}
	count := (len(args) - 3) / 3
	if count > maxHubPacks {
		return refuse(al.Limit)
	}
	files := make([]formulaPack, 0, count)
	seenPath, seenPin := map[string]bool{}, map[string]bool{}
	for i := 3; i < len(args); i += 3 {
		path, pin := args[i+1], args[i+2]
		if i > 3 && args[i] != "--pack" || !formulaOptionPath(path) || strings.IndexByte(path, 0) >= 0 || !formulaPin(pin) {
			return refuse(al.Invalid)
		}
		absolute, e := filepath.Abs(path)
		if e != nil || seenPath[absolute] || seenPin[pin] {
			return refuse(al.Invalid)
		}
		seenPath[absolute], seenPin[pin] = true, true
		files = append(files, formulaPack{path: path, pin: pin})
	}
	remaining := int64(resolvedHubTotalBytes)
	sources := make([]packs.PinnedSource, 0, count)
	for _, f := range files {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		raw, e := readHubFile(f.path, min(remaining, 1<<20))
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		// Refuse changed bytes before reading any later caller file.
		if appShadowSHA(raw) != f.pin {
			return refuse(al.Conflict)
		}
		sources = append(sources, packs.PinnedSource{Bytes: raw, SHA256: f.pin})
		remaining -= int64(len(raw))
	}
	report, prepared, e := packs.PreparePinnedInstall(atoms, sources)
	if e != nil {
		return refuse(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	if !report.Ready {
		if len(report.Issues) > 0 {
			return refuse(report.Issues[0].Code)
		}
		return refuse(al.Conflict)
	}
	receipt := hubPackReviewReceipt{Schema: 1, Dependencies: make([]packs.PackDependencies, 0, count-1), Operations: make([]hubPackReviewOperation, 0)}
	edges := map[string]packs.PackDependencies{}
	for _, d := range report.Dependencies {
		edges[d.Pack] = d
		if d.ManifestSHA256 == files[0].pin {
			receipt.Target = hubPackReviewTarget{ID: d.Pack, SHA256: d.ManifestSHA256, Requires: d.Requires}
		}
	}
	if receipt.Target.ID == "" {
		return refuse(al.Conflict)
	}
	visited := map[string]bool{}
	stack := []string{receipt.Target.ID}
	for len(stack) != 0 {
		last := len(stack) - 1
		id := stack[last]
		stack = stack[:last]
		if visited[id] {
			continue
		}
		d, exists := edges[id]
		if !exists {
			return refuse(al.Conflict)
		}
		visited[id] = true
		stack = append(stack, d.Requires...)
	}
	if len(visited) != len(sources) || len(report.Order) != len(sources) {
		return refuse(al.Conflict)
	}
	for _, id := range report.Order {
		if id != receipt.Target.ID {
			receipt.Dependencies = append(receipt.Dependencies, edges[id])
		}
	}
	used := 0
	for _, entry := range prepared.Catalog() {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		if entry.Pack != receipt.Target.ID {
			continue
		}
		plan, ok := prepared.Lookup(entry.Key)
		if !ok || entry.Hash != plan.Hash() {
			return refuse(al.Conflict)
		}
		if e := plan.RequirePure(); e != nil {
			return refuse(al.CodeOf(e))
		}
		if len(plan.Capabilities()) != 0 {
			return refuse(al.Denied)
		}
		op := hubPackReviewOperation{Key: entry.Key, PlanSHA256: entry.Hash, Inputs: plan.Inputs(), Outputs: plan.Outputs()}
		raw, e := json.Marshal(op)
		if e != nil {
			return refuse(al.Failed)
		}
		used += len(raw) + 1
		if used > hubPackReviewMaxBytes {
			return refuse(al.Limit)
		}
		receipt.Operations = append(receipt.Operations, op)
	}
	if len(receipt.Operations) == 0 {
		return refuse(al.Conflict)
	}
	// Stock output uses compact JSON for RawMessage, so this byte check also
	// bounds the final wire (except the final newline accounted for here).
	raw, e := json.Marshal(receipt)
	if e != nil {
		return refuse(al.Failed)
	}
	if len(raw)+1 > hubPackReviewMaxBytes {
		return refuse(al.Limit)
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	return preparedHubReview{raw: json.RawMessage(raw), receipt: receipt, prepared: prepared}, nil
}
