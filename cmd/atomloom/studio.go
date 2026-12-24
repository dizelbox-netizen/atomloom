package main

import (
	"context"
	"fmt"
	"io"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/internal/projectstudiocmd"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/studio"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// A view is an allowlisted URL fragment, not a formula or a run request.
func studioOptions(args []string) (addr, fragment string, err error) {
	addr = "127.0.0.1:7071"
	if len(args) == 0 || len(args)%2 == 0 {
		return "", "", al.Reject(al.Invalid)
	}
	seenAddress, seenView := false, false
	for i := 1; i < len(args); i += 2 {
		switch args[i] {
		case "--addr":
			if seenAddress {
				return "", "", al.Reject(al.Invalid)
			}
			seenAddress, addr = true, args[i+1]
		case "--view":
			if seenView {
				return "", "", al.Reject(al.Invalid)
			}
			seenView = true
			switch args[i+1] {
			case "catalog":
				fragment = "#catalog"
			case "houses", "houses-prepared":
				fragment = "#" + args[i+1]
			default:
				return "", "", al.Reject(al.Invalid)
			}
		default:
			return "", "", al.Reject(al.Invalid)
		}
	}
	return addr, fragment, nil
}

func studioCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) > 1 && args[1] == "--project-storage" {
		return projectstudiocmd.Run(ctx, args[2:], out)
	}
	addr, fragment, err := studioOptions(args)
	if err != nil {
		return err
	}
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		return err
	}
	l, err := apphost.OpenLoopback(ctx, addr)
	if err != nil {
		return al.Reject(al.Denied)
	}
	defer l.Close()
	if _, err = fmt.Fprintf(out, "AtomLoom Studio: http://%s/%s\n", l.Addr(), fragment); err != nil {
		return err
	}
	return studio.Serve(ctx, l, r.Snapshot())
}
