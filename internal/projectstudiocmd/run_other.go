//go:build !darwin && !linux && !freebsd

package projectstudiocmd

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
)

func Run(context.Context, []string, io.Writer) error { return al.Reject(al.Unavailable) }
