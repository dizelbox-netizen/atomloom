package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func textCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	run := args[0] == "run-text"
	if len(args) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	opts, err := parseFormulaOptions(args[2:], run, false)
	if err != nil {
		return nil, err
	}
	compiler, err := opts.compiler(atoms)
	if err != nil {
		return nil, err
	}
	source, err := readHubFile(args[1], textdsl.MaxBytes)
	if err != nil {
		return nil, err
	}
	if textdsl.IsBundle(source) {
		bundle, err := textdsl.ParseBundle(source)
		if err != nil {
			return nil, err
		}
		plan, err := bundle.Compile(compiler)
		if err != nil {
			return nil, err
		}
		if !run {
			return bundle.JSONDocument(plan), nil
		}
		return executeTextPlan(ctx, plan, opts.input)
	}
	f, err := textdsl.Parse(source)
	if err != nil {
		return nil, err
	}
	return executeTextFormula(ctx, compiler, f, run, opts.input)
}

func executeTextFormula(ctx context.Context, compiler al.Compiler, f al.Formula, run bool, input string) (any, error) {
	plan, err := compiler.Compile(f)
	if err != nil {
		return nil, err
	}
	if !run {
		return json.RawMessage(plan.Canonical()), nil
	}
	return executeTextPlan(ctx, plan, input)
}

func executeTextPlan(ctx context.Context, plan *al.Plan, input string) (any, error) {
	in := al.Inputs{}
	if input != "" {
		raw, err := readHubFile(input, al.MaxBytes)
		if err != nil {
			return nil, err
		}
		v, err := al.Decode(raw)
		if err != nil {
			return nil, err
		}
		var ok bool
		in, ok = v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return plan.Run(ctx, in)
}

// renderedText is plain authored source, not a JSON string response.
type renderedText []byte

func renderTextCommand(atoms al.Snapshot, args []string) (any, error) {
	if len(args) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	opts, err := parseFormulaOptions(args[2:], false, false)
	if err != nil {
		return nil, err
	}
	compiler, err := opts.compiler(atoms)
	if err != nil {
		return nil, err
	}
	raw, err := readHubFile(args[1], textdsl.MaxBytes)
	if err != nil {
		return nil, err
	}
	before, err := textdsl.CompileDocumentJSON(raw, compiler)
	if err != nil {
		return nil, err
	}
	source, err := textdsl.RenderDocumentJSON(raw)
	if err != nil {
		return nil, err
	}
	after, err := textdsl.CompileWorkflowDocument(source, compiler)
	if err != nil {
		return nil, err
	}
	if before.Hash() != after.Hash() {
		return nil, al.Reject(al.Conflict)
	}
	return renderedText(source), nil
}
