//go:build darwin || linux || freebsd

package projectstudiocmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/projectdata"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/studio"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

type grants []projectdata.Permission

func (g *grants) String() string { return "exact atom:name grants" }
func (g *grants) Set(v string) error {
	atom, name, ok := strings.Cut(v, ":")
	if !ok {
		return al.Reject(al.Invalid)
	}
	*g = append(*g, projectdata.Permission{Atom: atom, Name: name})
	return nil
}
func Run(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("atomloom studio --project-storage", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var g grants
	addr := f.String("addr", "127.0.0.1:7072", "numeric loopback address")
	root := f.String("project-root", "", "existing owner-selected project directory")
	server := f.String("registry-root", "", "existing private server registry directory")
	owner := f.String("owner", "", "local owner identity")
	label := f.String("label", "", "safe project label for new registration")
	id := f.String("project-id", "", "exact registered opaque project ID for rehydrate")
	initialize := f.Bool("init-registry", false, "explicitly initialize absent registry only")
	create := f.Bool("create-project-data", false, "explicitly create absent project data")
	register := f.Bool("register-project", false, "explicitly register selected project")
	f.Var(&g, "grant", "exact versioned storage atom:name (list uses empty name); repeat")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *root == "" || *server == "" || *owner == "" || len(g) == 0 || (*register && (*id != "" || *label == "")) || (!*register && (*id == "" || *label != "" || *create)) {
		return al.Reject(al.Invalid)
	}
	// Refuse physical nested/equal roots, including case aliases, before
	// binding the listener or creating either data directory.
	if e := projectdata.ValidateDisjointRoots(*root, *server); e != nil {
		return e
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	l, e := apphost.OpenLoopback(ctx, *addr)
	if e != nil {
		return al.Reject(al.Denied)
	}
	defer l.Close()
	r, e := projectdata.OpenDurableRegistry(*server, *initialize)
	if e != nil {
		return e
	}
	defer r.Close()
	var p *projectdata.Project
	if *register {
		p, e = projectdata.Open(*root, *create)
		if e != nil {
			return e
		}
		defer p.Close()
		if _, e = p.Guard(al.Identity{Subject: *owner, Host: "project-storage-studio-v1", Run: "setup", Operation: "setup"}, g); e != nil {
			return e
		}
		if e = r.Register(ctx, *owner, *label, p); e != nil {
			return e
		}
		*id = p.ID()
	} else {
		if e = r.Rehydrate(ctx, *owner, *id, *root); e != nil {
			return e
		}
		p, e = r.HostProject(ctx, *owner, *id, *root)
		if e != nil {
			return e
		}
	}
	var raw [32]byte
	if _, e = rand.Read(raw[:]); e != nil {
		return al.Reject(al.Unavailable)
	}
	token := hex.EncodeToString(raw[:])
	atoms := std.Registry()
	if e = webdata.Register(atoms); e != nil {
		return e
	}
	// Only an owner-local console receives the ephemeral secret. Do not
	// redirect this console output to shared logs or expose through a proxy.
	if _, e = fmt.Fprintf(out, "AtomLoom Studio: http://%s/\nProject ID: %s\nLocal startup token (secret): %s\n", l.Addr(), *id, token); e != nil {
		return e
	}
	return studio.ServeWithProjectStorage(ctx, l, atoms.Snapshot(), studio.StorageHost{Registry: r, Project: p, Owner: *owner, Token: token, ApprovedRoot: *root, Permissions: g})
}
