package main

import (
	"context"
	"io"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func availabilityIntentCommand(ctx context.Context, s al.Snapshot, args []string, stdin io.Reader) (any, error) {
	if len(args) != 1 || stdin == nil {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	// Permit a single transport line ending, but no multiline request.
	const maxTransport = lab.MaxAvailabilityRequestBytes + 2
	raw, err := io.ReadAll(io.LimitReader(stdin, maxTransport+1))
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	if len(raw) > maxTransport {
		return nil, al.Reject(al.Limit)
	}
	text := string(raw)
	if strings.HasSuffix(text, "\n") {
		text = strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")
	}
	return lab.ReviewAvailabilityRequest(ctx, s, text)
}
