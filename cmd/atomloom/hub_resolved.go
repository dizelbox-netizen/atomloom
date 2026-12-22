package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const resolvedHubTotalBytes = 8 << 20

// Preserve legacy processing unless the new flag occurs in an option position.
// In particular, a legacy filename may actually be named "--resolve-order".
func hubResolvesOrder(args []string) bool {
	for len(args) > 0 {
		switch args[0] {
		case "--resolve-order":
			return true
		case "--pack":
			if len(args) < 3 {
				return false
			}
			args = args[3:]
		case "--input":
			if len(args) < 2 {
				return false
			}
			args = args[2:]
		default:
			return false
		}
	}
	return false
}

func hubResolvedCommand(ctx context.Context, base al.Snapshot, operation string, args []string, export bool) (any, error) {
	if !al.ValidOperationKey(operation) {
		return nil, al.Reject(al.Invalid)
	}
	var files []formulaPack
	var input string
	var workspacePlan, workspaceInputs string
	mode := export
	paths := make(map[string]bool)
	addPath := func(s string) bool {
		if !formulaOptionPath(s) || strings.IndexByte(s, 0) >= 0 {
			return false
		}
		// Normalize only for duplicate detection; read the explicit original
		// path through the same bounded regular-file reader as the stock Hub.
		absolute, err := filepath.Abs(s)
		if err != nil || paths[absolute] {
			return false
		}
		paths[absolute] = true
		return true
	}
	for len(args) > 0 {
		switch args[0] {
		case "--resolve-order":
			if mode {
				return nil, al.Reject(al.Invalid)
			}
			mode = true
			args = args[1:]
		case "--pack":
			if len(args) < 3 || !addPath(args[1]) || !formulaPin(args[2]) {
				return nil, al.Reject(al.Invalid)
			}
			if len(files) == maxHubPacks {
				return nil, al.Reject(al.Limit)
			}
			files = append(files, formulaPack{args[1], args[2]})
			args = args[3:]
		case "--expect-plan":
			if !export || len(args) < 2 || workspacePlan != "" || !formulaPin(args[1]) {
				return nil, al.Reject(al.Invalid)
			}
			workspacePlan, args = args[1], args[2:]
		case "--workspace-inputs":
			if !export || len(args) < 2 || workspaceInputs != "" || !addPath(args[1]) {
				return nil, al.Reject(al.Invalid)
			}
			workspaceInputs, args = args[1], args[2:]
		case "--input":
			if export || len(args) < 2 || input != "" || !addPath(args[1]) {
				return nil, al.Reject(al.Invalid)
			}
			input, args = args[1], args[2:]
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if !mode || len(files) == 0 || (workspacePlan == "") != (workspaceInputs == "") {
		return nil, al.Reject(al.Invalid)
	}

	remaining := int64(resolvedHubTotalBytes)
	sources := make([]packs.PinnedSource, 0, len(files))
	for _, file := range files {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, err := readHubFile(file.path, min(remaining, int64(1<<20)))
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		remaining -= int64(len(raw))
		sources = append(sources, packs.PinnedSource{Bytes: raw, SHA256: file.pin})
	}
	report, prepared, err := packs.PreparePinnedInstall(base, sources)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if !report.Ready {
		if len(report.Issues) != 0 {
			return nil, al.Reject(report.Issues[0].Code)
		}
		return nil, al.Reject(al.Conflict)
	}
	plan, exists := prepared.Lookup(operation)
	if !exists {
		return nil, al.Reject(al.Version)
	}

	if export {
		raw, err := plan.PortableJSON()
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		// Refuse a transport representation that the stock compiler cannot
		// reconstruct with the same effective dependency graph.
		copy, err := textdsl.CompileDocumentJSON(raw, al.Compiler{Atoms: base})
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if copy.Hash() != plan.Hash() {
			return nil, al.Reject(al.Conflict)
		}
		if workspaceInputs != "" {
			return exportHubStudioWorkspace(ctx, raw, copy, workspacePlan, workspaceInputs)
		}
		return json.RawMessage(raw), nil
	}

	params := al.Inputs{}
	if input != "" {
		raw, err := readHubFile(input, al.MaxBytes)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		value, err := al.Decode(raw)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		var ok bool
		params, ok = value.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return plan.Run(ctx, params)
}
