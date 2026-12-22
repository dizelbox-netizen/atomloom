package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

const (
	packWrapMaxBytes   = 1 << 20
	packWrapTotalBytes = 8 << 20 // output manifest plus all supplied dependency manifests
)

type packWrapOptions struct {
	source, id, operation, expectedPlan, out string
	dependencies                             []formulaPack
}

func packWrapPath(path string) bool {
	return formulaOptionPath(path) && strings.IndexByte(path, 0) < 0
}

func parsePackWrap(args []string) (packWrapOptions, error) {
	var opts packWrapOptions
	if len(args) < 10 || args[0] != "pack-wrap" || !packWrapPath(args[1]) {
		return opts, al.Reject(al.Invalid)
	}
	opts.source = args[1]
	fields := map[string]*string{
		"--id": &opts.id, "--operation": &opts.operation, "--expect-plan": &opts.expectedPlan, "--out": &opts.out,
	}
	for i := 2; i < len(args); {
		if args[i] == "--pack" {
			if len(args)-i < 3 || !packWrapPath(args[i+1]) || !formulaPin(args[i+2]) {
				return packWrapOptions{}, al.Reject(al.Invalid)
			}
			// Reserve one entry of the closed inventory for the new pack.
			if len(opts.dependencies) == maxHubPacks-1 {
				return packWrapOptions{}, al.Reject(al.Limit)
			}
			opts.dependencies = append(opts.dependencies, formulaPack{path: args[i+1], pin: args[i+2]})
			i += 3
			continue
		}
		dst, ok := fields[args[i]]
		if !ok || len(args)-i < 2 || *dst != "" || args[i+1] == "" {
			return packWrapOptions{}, al.Reject(al.Invalid)
		}
		*dst = args[i+1]
		i += 2
	}
	if !al.ValidOperationKey(opts.id) || !al.ValidOperationKey(opts.operation) ||
		!formulaPin(opts.expectedPlan) || !packWrapPath(opts.out) {
		return packWrapOptions{}, al.Reject(al.Invalid)
	}
	namespace, _, _ := strings.Cut(opts.id, "@")
	if !strings.HasPrefix(opts.operation, namespace+".") {
		return packWrapOptions{}, al.Reject(al.Invalid)
	}
	if len(opts.dependencies) != 0 {
		// Only use normalized paths for duplicate detection; the reader still
		// opens each explicit regular-file path in the original spelling.
		source, err := filepath.Abs(opts.source)
		if err != nil {
			return packWrapOptions{}, al.Reject(al.Invalid)
		}
		seen := map[string]bool{source: true}
		for _, dependency := range opts.dependencies {
			path, err := filepath.Abs(dependency.path)
			if err != nil || seen[path] {
				return packWrapOptions{}, al.Reject(al.Invalid)
			}
			seen[path] = true
		}
	}
	return opts, nil
}

func packWrapCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	opts, err := parsePackWrap(args)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if _, collision := s.Lookup(opts.operation); collision {
		return nil, al.Reject(al.Conflict)
	}
	raw, err := readHubFile(opts.source, packWrapMaxBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	var canonical []byte
	if len(opts.dependencies) == 0 {
		// Keep the original native-only preflight and error order.
		plan, err := (al.Compiler{Atoms: s}).CompileJSON(raw)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if plan.Hash() != opts.expectedPlan {
			return nil, al.Reject(al.Conflict)
		}
		canonical = plan.Canonical()
	} else {
		// Canonicalize the strict authored document without linking it to an
		// implicit inventory. The detached compiler below binds exact reviewed
		// dependency bytes and must reproduce this document and expected plan.
		formula, err := al.Parse(raw)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		canonical, err = json.Marshal(formula)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
	}
	manifest := struct {
		Schema     int                        `json:"schema"`
		ID         string                     `json:"id"`
		Operations map[string]json.RawMessage `json:"operations"`
	}{1, opts.id, map[string]json.RawMessage{opts.operation: canonical}}
	payload, err := json.Marshal(manifest)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(payload) > packWrapMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	sum := sha256.Sum256(payload)
	pin := hex.EncodeToString(sum[:])

	remaining := int64(packWrapTotalBytes - len(payload))
	sources := make([]packs.PinnedSource, 0, len(opts.dependencies)+1)
	for _, dependency := range opts.dependencies {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		data, err := readHubFile(dependency.path, min(remaining, int64(packWrapMaxBytes)))
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		remaining -= int64(len(data))
		sources = append(sources, packs.PinnedSource{Bytes: data, SHA256: dependency.pin})
	}
	sources = append(sources, packs.PinnedSource{Bytes: payload, SHA256: pin})

	// Use the actual detached consumer path, not another manifest parser.
	// A compiled operation is checked but never invoked during export.
	report, prepared, err := packs.PreparePinnedInstall(s, sources)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if !report.Ready {
		if len(report.Issues) != 0 {
			return nil, al.Reject(report.Issues[0].Code)
		}
		return nil, al.Reject(al.Conflict)
	}
	for _, dependency := range report.Dependencies {
		// A dependency cannot become valid only because the proposed export
		// was introduced, including references from an unselected branch.
		if dependency.Pack != opts.id && slices.Contains(dependency.Requires, opts.id) {
			return nil, al.Reject(al.Conflict)
		}
	}
	wrapped, exists := prepared.Lookup(opts.operation)
	if !exists || wrapped.Hash() != opts.expectedPlan || !bytes.Equal(wrapped.Canonical(), canonical) {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err := publishChain(opts.out, payload); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return al.Inputs{"id": opts.id, "operation": opts.operation, "sha256": pin, "plan_sha256": wrapped.Hash()}, nil
}
