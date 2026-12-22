package main

import (
	"context"
	"encoding/json"
	"io"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func foldJSONLCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 8 || !queueCLIPath(args[1]) || args[2] != "--expect-plan" || !formulaPin(args[3]) ||
		args[4] != "--initial" || !queueCLIPath(args[5]) || args[6] != "--max-records" {
		return al.Reject(al.Invalid)
	}
	n, err := strconv.Atoi(args[7])
	if err != nil || n < 1 || strconv.Itoa(n) != args[7] {
		return al.Reject(al.Invalid)
	}
	if n > process.MaxJSONLFoldRecords {
		return al.Reject(al.Limit)
	}
	p, err := compileJSONLPlan(ctx, args[1])
	if err != nil {
		return err
	}
	if err := process.CheckPureJSONLFold(ctx, p, args[3], n); err != nil {
		return err
	}
	initial, err := readHubFile(args[5], process.MaxJSONLFoldStateBytes)
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	result, err := process.FoldPureJSONL(ctx, p, args[3], in, initial, n)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if err = json.NewEncoder(out).Encode(result); err != nil {
		return al.Reject(al.Unavailable)
	}
	return nil
}
