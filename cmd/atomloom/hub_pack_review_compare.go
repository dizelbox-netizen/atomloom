package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

type hubReviewDelta struct {
	Key     string   `json:"key"`
	Reasons []string `json:"reasons"`
}

type hubReviewDependencyMeta struct {
	pin      string
	requires []string
}

type hubReviewDiff struct {
	Schema                int              `json:"schema"`
	BaselineSHA256        string           `json:"baseline_sha256"`
	CandidateSHA256       string           `json:"candidate_sha256"`
	TargetIDChanged       bool             `json:"target_id_changed"`
	TargetManifestChanged bool             `json:"target_manifest_changed"`
	TargetRequiresChanged bool             `json:"target_requires_changed"`
	Operations            []hubReviewDelta `json:"operations"`
	Dependencies          []hubReviewDelta `json:"dependencies"`
}

func compareHubPackReviewsCommand(ctx context.Context, args []string) (any, error) {
	refuse := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 9 || args[0] != "compare-hub-pack-reviews" || args[1] != "--profile" || args[2] != "v1" ||
		args[3] != "--baseline" || args[6] != "--candidate" ||
		!packWrapPath(args[4]) || !packWrapPath(args[7]) || !formulaPin(args[5]) || !formulaPin(args[8]) {
		return refuse(al.Invalid)
	}
	var receipt [2]hubPackReviewReceipt
	for j, i := range []int{4, 7} {
		if ctx.Err() != nil {
			return refuse(al.Canceled)
		}
		raw, e := readHubFile(args[i], hubPackReviewMaxBytes)
		if e != nil {
			return refuse(al.CodeOf(e))
		}
		if appShadowSHA(raw) != args[i+1] {
			return refuse(al.Conflict)
		}
		receipt[j], e = decodeHubReviewForCompare(raw)
		if e != nil {
			return refuse(al.CodeOf(e))
		}
	}
	left, right := receipt[0], receipt[1]
	if hubReviewNamespace(left.Target.ID) != hubReviewNamespace(right.Target.ID) {
		return refuse(al.Conflict)
	}
	result := buildHubReviewDiff(left, right, args[5], args[8])
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	raw, e := json.Marshal(result)
	if e != nil {
		return refuse(al.Failed)
	}
	if len(raw)+1 > hubPackReviewMaxBytes {
		return refuse(al.Limit)
	}
	return json.RawMessage(raw), nil
}

func hubReviewNamespace(key string) string {
	namespace, _, _ := strings.Cut(key, "@")
	return namespace
}

func decodeHubReviewForCompare(raw []byte) (hubPackReviewReceipt, error) {
	var receipt, zero hubPackReviewReceipt
	invalid := func() (hubPackReviewReceipt, error) { return zero, al.Reject(al.Invalid) }
	if len(raw) > hubPackReviewMaxBytes {
		return zero, al.Reject(al.Limit)
	}
	if _, e := al.Decode(raw); e != nil {
		return zero, al.Reject(al.CodeOf(e))
	}
	if json.Unmarshal(raw, &receipt) != nil || receipt.Schema != 1 ||
		receipt.Dependencies == nil || len(receipt.Dependencies) >= maxHubPacks ||
		len(receipt.Operations) == 0 || len(receipt.Operations) > 256 {
		return invalid()
	}
	canonical, e := json.Marshal(receipt)
	if e != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		return invalid()
	}

	prefix := hubReviewNamespace(receipt.Target.ID) + "."
	prev := ""
	for _, op := range receipt.Operations {
		if !al.ValidOperationKey(op.Key) || !strings.HasPrefix(op.Key, prefix) || op.Key <= prev ||
			!formulaPin(op.PlanSHA256) || !al.ValidPorts(op.Inputs) || !al.ValidPorts(op.Outputs) || len(op.Outputs) == 0 {
			return invalid()
		}
		prev = op.Key
	}
	entries := map[string]hubReviewDependencyMeta{}
	pins := map[string]bool{}
	add := func(key, pin string, requires []string) bool {
		if !al.ValidOperationKey(key) || !formulaPin(pin) || pins[pin] || requires == nil || len(requires) >= maxHubPacks {
			return false
		}
		if _, found := entries[key]; found {
			return false
		}
		prev := ""
		for _, req := range requires {
			if !al.ValidOperationKey(req) || req <= prev || req == key {
				return false
			}
			prev = req
		}
		pins[pin] = true
		entries[key] = hubReviewDependencyMeta{pin: pin, requires: requires}
		return true
	}
	if !add(receipt.Target.ID, receipt.Target.SHA256, receipt.Target.Requires) {
		return invalid()
	}
	for _, dep := range receipt.Dependencies {
		if !add(dep.Pack, dep.ManifestSHA256, dep.Requires) {
			return invalid()
		}
	}
	reachable := map[string]bool{}
	pending := []string{receipt.Target.ID}
	for len(pending) > 0 {
		last := len(pending) - 1
		id := pending[last]
		pending = pending[:last]
		if reachable[id] {
			continue
		}
		entry, ok := entries[id]
		if !ok {
			return invalid()
		}
		reachable[id] = true
		pending = append(pending, entry.requires...)
	}
	if len(reachable) != len(entries) {
		return invalid()
	}
	order := slices.Sorted(maps.Keys(entries))
	done := map[string]bool{}
	for i := 0; i < len(entries); i++ {
		expected := receipt.Target.ID
		if i < len(receipt.Dependencies) {
			expected = receipt.Dependencies[i].Pack
		}
		ready := ""
		for _, potential := range order {
			if done[potential] {
				continue
			}
			if !slices.ContainsFunc(entries[potential].requires, func(key string) bool { return !done[key] }) {
				ready = potential
				break
			}
		}
		if ready == "" || ready != expected {
			return invalid()
		}
		done[ready] = true
	}
	return receipt, nil
}

func hubReviewChanges[T any](before, after map[string]T, compare func(T, T) []string) []hubReviewDelta {
	keys := make(map[string]struct{}, len(before)+len(after))
	for k := range before {
		keys[k] = struct{}{}
	}
	for k := range after {
		keys[k] = struct{}{}
	}
	out := []hubReviewDelta{}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		a, hasA := before[k]
		b, hasB := after[k]
		var reasons []string
		switch {
		case !hasA:
			reasons = []string{"added"}
		case !hasB:
			reasons = []string{"removed"}
		default:
			reasons = compare(a, b)
		}
		if len(reasons) != 0 {
			out = append(out, hubReviewDelta{Key: k, Reasons: reasons})
		}
	}
	return out
}

func buildHubReviewDiff(before, after hubPackReviewReceipt, baseline, candidate string) hubReviewDiff {
	ops := func(r hubPackReviewReceipt) map[string]hubPackReviewOperation {
		m := make(map[string]hubPackReviewOperation, len(r.Operations))
		for _, op := range r.Operations {
			m[op.Key] = op
		}
		return m
	}
	deps := func(r hubPackReviewReceipt) map[string]hubReviewDependencyMeta {
		m := make(map[string]hubReviewDependencyMeta, len(r.Dependencies))
		for _, d := range r.Dependencies {
			m[d.Pack] = hubReviewDependencyMeta{d.ManifestSHA256, d.Requires}
		}
		return m
	}
	return hubReviewDiff{
		Schema: 1, BaselineSHA256: baseline, CandidateSHA256: candidate,
		TargetIDChanged:       before.Target.ID != after.Target.ID,
		TargetManifestChanged: before.Target.SHA256 != after.Target.SHA256,
		TargetRequiresChanged: !slices.Equal(before.Target.Requires, after.Target.Requires),
		Operations: hubReviewChanges(ops(before), ops(after), func(l, r hubPackReviewOperation) []string {
			var reasons []string
			if !maps.Equal(l.Inputs, r.Inputs) {
				reasons = append(reasons, "inputs_changed")
			}
			if !maps.Equal(l.Outputs, r.Outputs) {
				reasons = append(reasons, "outputs_changed")
			}
			if l.PlanSHA256 != r.PlanSHA256 {
				reasons = append(reasons, "plan_changed")
			}
			return reasons
		}),
		Dependencies: hubReviewChanges(deps(before), deps(after), func(l, r hubReviewDependencyMeta) []string {
			var reasons []string
			if l.pin != r.pin {
				reasons = append(reasons, "manifest_changed")
			}
			if !slices.Equal(l.requires, r.requires) {
				reasons = append(reasons, "requires_changed")
			}
			return reasons
		}),
	}
}
