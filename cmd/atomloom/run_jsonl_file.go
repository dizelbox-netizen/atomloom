package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func runJSONLFileCommand(ctx context.Context, args []string, in io.Reader) error {
	if len(args) != 12 || !queueCLIPath(args[1]) || args[2] != "--expect-plan" || !formulaPin(args[3]) || args[4] != "--max-records" ||
		args[6] != "--directory" || !queueCLIPath(args[7]) || args[8] != "--name" || args[10] != "--max-output-bytes" {
		return al.Reject(al.Invalid)
	}
	count, e := strconv.Atoi(args[5])
	if e != nil || count < 1 || strconv.Itoa(count) != args[5] {
		return al.Reject(al.Invalid)
	}
	max, e := strconv.ParseInt(args[11], 10, 64)
	if e != nil || max < 1 || strconv.FormatInt(max, 10) != args[11] {
		return al.Reject(al.Invalid)
	}
	if count > process.MaxJSONLRecords || max > process.MaxJSONLFileBytes {
		return al.Reject(al.Limit)
	}
	p, e := compileJSONLPlan(ctx, args[1])
	if e != nil {
		return e
	}
	if p.Hash() != args[3] {
		return al.Reject(al.Conflict)
	}
	directory := filepath.Clean(args[7])
	initial, e := os.Lstat(directory)
	if e != nil || !initial.IsDir() {
		return al.Reject(al.Unavailable)
	}
	root, e := os.OpenRoot(directory)
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer root.Close()
	current, e := root.Stat(".")
	if e != nil || !os.SameFile(initial, current) {
		return al.Reject(al.Unavailable)
	}
	return process.RunPureJSONLToFile(ctx, p, args[3], in, root, args[9], count, max)
}
