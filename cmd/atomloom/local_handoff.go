package main

import (
	"context"
	"encoding/hex"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func localHandoffCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 9 || args[5] != "--review" || args[7] != "--sha256" {
		return nil, al.Reject(al.Invalid)
	}
	pin := args[8]
	if len(pin) != 64 || pin != strings.ToLower(pin) {
		return nil, al.Reject(al.Invalid)
	}
	if _, e := hex.DecodeString(pin); e != nil {
		return nil, al.Reject(al.Invalid)
	}
	var src lab.LocalHandoffSources
	// The local read helper rejects non-regular file types and oversize files.
	// Only these explicit operand paths are read, once each. Verify receives
	// the exact bytes rather than reparsing paths or exposing the raw contents.
	for _, item := range []struct {
		path  string
		max   int64
		bytes *[]byte
	}{
		{args[6], lab.MaxHandoffReviewBytes, &src.Review},
		{args[1], lab.MaxHandoffContractBytes, &src.Contract},
		{args[2], lab.MaxHandoffCandidateBytes, &src.Candidate},
		{args[3], lab.MaxHandoffOracleBytes, &src.Oracle},
		{args[4], lab.MaxHandoffJobBytes, &src.Job},
	} {
		raw, err := readHubFile(item.path, item.max)
		if err != nil {
			return nil, err
		}
		*item.bytes = raw
	}
	return lab.VerifyLocalHandoff(ctx, s, src, pin)
}
