package main

import (
	"context"
	"io"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func runJSONLCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 6 || !queueCLIPath(args[1]) || args[2] != "--expect-plan" || !formulaPin(args[3]) || args[4] != "--max-records" {
		return al.Reject(al.Invalid)
	}
	n, e := strconv.Atoi(args[5])
	if e != nil || n < 1 || strconv.Itoa(n) != args[5] {
		return al.Reject(al.Invalid)
	}
	if n > process.MaxJSONLRecords {
		return al.Reject(al.Limit)
	}
	p, e := compileJSONLPlan(ctx, args[1])
	if e != nil {
		return e
	}
	return process.RunPureJSONL(ctx, p, args[3], in, out, n)
}

func compileJSONLPlan(ctx context.Context, path string) (*al.Plan, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	doc, e := readHubFile(path, textdsl.MaxBytes)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	r := std.Registry()
	if e = webdata.Register(r); e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	p, e := textdsl.CompileWorkflowDocument(doc, al.Compiler{Atoms: r.Snapshot()})
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return p, nil
}
