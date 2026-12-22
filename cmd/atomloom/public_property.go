//go:build !atomloom_experimental_no_property_demo

package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	baltimore "github.com/dizelbox-netizen/atomloom/examples/baltimore-public-property"
)

func publicPropertyCommand(ctx context.Context, args []string) (any, error) {
	if len(args) != 3 || args[1] != "--state" {
		return nil, al.Reject(al.Invalid)
	}
	return baltimore.Refresh(ctx, args[2])
}
