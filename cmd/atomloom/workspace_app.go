package main

import (
	"context"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/appartifact"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// workspaceAppCommand emits a portable, not deployed, AppHost manifest.
// The workspace sample is validated as an opaque bounded string, never used
// as formula parameters or embedded in the application.
func workspaceAppCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	bundle := len(args) == 9 && args[8] == "--bundle"
	if bundle {
		args = args[:8]
	}
	if len(args) != 8 || !formulaOptionPath(args[1]) ||
		args[2] != "--expect-workspace" || !formulaPin(args[3]) ||
		args[4] != "--expect-plan" || !formulaPin(args[5]) ||
		args[6] != "--output" || !appLockPort(args[7]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := readHubFile(args[1], al.MaxBytes)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return exportWorkspaceAppMode(ctx, atoms, raw, args[3], args[5], args[7], bundle)
}

func exportWorkspaceApp(ctx context.Context, atoms al.Snapshot, raw []byte, workspacePin, planPin, output string) (json.RawMessage, error) {
	return exportWorkspaceAppMode(ctx, atoms, raw, workspacePin, planPin, output, false)
}

func exportWorkspaceAppMode(ctx context.Context, atoms al.Snapshot, raw []byte, workspacePin, planPin, output string, bundle bool) (json.RawMessage, error) {
	source, e := reviewedWorkspaceSource(ctx, raw, workspacePin)
	if e != nil {
		return nil, e
	}
	if bundle {
		return appartifact.BuildBundle(ctx, atoms, source, planPin, output)
	}
	p, e := compileFlatWorkspaceApp(atoms, source)
	if e != nil {
		return nil, e
	}
	return appartifact.Build(ctx, atoms, p, planPin, output)
}

func reviewedWorkspaceSource(ctx context.Context, raw []byte, workspacePin string) ([]byte, error) {
	reject := func(code al.Code) ([]byte, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	if appShadowSHA(raw) != workspacePin {
		return reject(al.Conflict)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return reject(al.CodeOf(e))
	}
	w, ok := v.(al.Inputs)
	if !ok || len(w) != 4 || w["format"] != "atomloom.studio.workspace" || w["version"] != int64(1) {
		return reject(al.Invalid)
	}
	source, sok := w["formula"].(string)
	sample, iok := w["inputs"].(string)
	if !sok || !iok || strings.TrimSpace(source) == "" {
		return reject(al.Invalid)
	}
	if len(source) > 256<<10 || len(sample) > 512<<10 {
		return reject(al.Limit)
	}
	return []byte(source), nil
}

func compileFlatWorkspaceApp(atoms al.Snapshot, sourceBytes []byte) (*al.Plan, error) {
	reject := func(code al.Code) (*al.Plan, error) { return nil, al.Reject(code) }
	if textdsl.IsBundle(sourceBytes) {
		return reject(al.Denied)
	}
	if _, bundled, err := textdsl.ParseBundleDocumentJSON(sourceBytes); bundled && err == nil {
		return reject(al.Denied)
	}
	f, e := textdsl.Parse(sourceBytes)
	if e != nil {
		f, e = al.Parse(sourceBytes)
	}
	if e != nil {
		return reject(al.CodeOf(e))
	}
	p, e := al.Compile(atoms, f)
	if e != nil {
		return reject(al.CodeOf(e))
	}
	return p, nil
}
