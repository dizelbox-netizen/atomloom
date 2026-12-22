package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func draftIntLiteralGridCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 16 || args[0] != "draft-int-literal-grid" ||
		args[4] != "--expect-request" || args[6] != "--expect-file" ||
		args[8] != "--expect-report" || args[10] != "--expect-incumbent" ||
		args[12] != "--first" || args[14] != "--second" || !formulaPin(args[11]) {
		return nil, al.Reject(al.Invalid)
	}
	paths, pins := args[1:4], [3]string{args[5], args[7], args[9]}
	for i, path := range paths {
		if !queueCLIPath(path) || path == "-" || !formulaPin(pins[i]) {
			return nil, al.Reject(al.Invalid)
		}
	}
	var values [2]int64
	for i, input := range []string{args[13], args[15]} {
		if len(input) == 0 || len(input) > 20 {
			return nil, al.Reject(al.Invalid)
		}
		number, err := strconv.ParseInt(input, 10, 64)
		if err != nil || strconv.FormatInt(number, 10) != input {
			return nil, al.Reject(al.Invalid)
		}
		values[i] = number
	}
	var data [3][]byte
	caps := [3]int64{512 << 10, lab.MaxDraftBytes, lab.MaxIntGridReportBytes}
	for i, path := range paths {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, err := readHubFile(path, caps[i])
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != pins[i] {
			return nil, al.Reject(al.Conflict)
		}
		data[i] = raw
	}
	req, err := decodeIntGrid(data[0])
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	draft, err := lab.DraftIntLiteralGrid(ctx, atoms, req.contract, data[1], args[11], req.axes, req.cases, req.budget, data[2], values)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return draft, nil
}
