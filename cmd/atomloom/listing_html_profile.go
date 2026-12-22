package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func listingHTMLProfileCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 5 || !packWrapPath(args[1]) || !formulaPin(args[2]) || args[3] != "--scope" {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(args[1], lab.MaxListingHTMLProfileBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	review, err := lab.ReviewListingHTMLProfile(ctx, atoms, raw, args[2], args[4])
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return review, nil
}
