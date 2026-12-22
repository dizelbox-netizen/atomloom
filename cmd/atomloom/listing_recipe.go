package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func listingRecipeCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 2 || !packWrapPath(args[1]) {
		return nil, al.Reject(al.Invalid)
	}
	raw, err := readHubFile(args[1], lab.MaxListingRecipeBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	out, err := lab.ReviewListingRecipe(ctx, s, raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return out, nil
}
