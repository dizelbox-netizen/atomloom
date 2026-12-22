//go:build atomloom_experimental_no_property_demo

package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

func publicPropertyCommand(_ context.Context, _ []string) (any, error) {
	return nil, al.Reject(al.Unavailable)
}
