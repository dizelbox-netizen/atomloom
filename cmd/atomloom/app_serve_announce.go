package main

import (
	"context"
	"encoding/json"
	"io"
	"net"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

// serveAnnounced uses the existing serve lock comparison. The announcement
// proves only a successful local bind, not provenance, health or readiness.
func serveAnnounced(ctx context.Context, atoms al.Snapshot, manifest string, opts appCLIOptions, out io.Writer) error {
	if opts.lockPath == "" || !opts.announce {
		return al.Reject(al.Invalid)
	}
	app, e := compileAppOptions(ctx, atoms, manifest, opts)
	if e != nil {
		return e
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	l, e := apphost.OpenLoopback(ctx, opts.address)
	if e != nil {
		return e
	}
	defer l.Close()
	return announceThenServe(ctx, l, app, out)
}

func announceThenServe(ctx context.Context, l net.Listener, app *apphost.Application, out io.Writer) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() || addr.Zone != "" || addr.Port < 1 || addr.Port > 65535 || out == nil {
		return al.Reject(al.Invalid)
	}
	line, e := json.Marshal(struct {
		Address string `json:"address"`
	}{addr.String()})
	if e != nil {
		return al.Reject(al.Failed)
	}
	line = append(line, '\n')
	if n, e := out.Write(line); e != nil || n != len(line) {
		return al.Reject(al.Failed)
	}
	return apphost.Serve(ctx, l, app)
}
