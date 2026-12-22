package process

import (
	"context"
	"maps"

	al "github.com/dizelbox-netizen/atomloom"
)

// Policy and notification hooks may block past a takeover. Recheck the
// persisted revision and the deadline on return before authorizing dispatch.
func (h Host) fenceGuard(r Run, g *al.Guard) {
	live := func(ctx context.Context) bool {
		current, err := h.Get(r.ID)
		return err == nil && ctx.Err() == nil && current.Revision == r.Revision &&
			current.Status == Running && h.now().Before(current.LeaseUntil)
	}
	prior := g.Policy
	g.Policy = func(ctx context.Context, q al.Request) al.Decision {
		if prior == nil || !live(ctx) {
			return al.Deny
		}
		d := prior(ctx, q)
		if d != al.Deny && !live(ctx) {
			return al.Deny
		}
		return d
	}
	// Guard calls Notify("authorized") between its final policy check and
	// the provider. Never hold the store lock over an external callback.
	if g.Notify != nil {
		g.Providers = maps.Clone(g.Providers)
		for key, p := range g.Providers {
			if p != nil {
				g.Providers[key] = leasedProvider{p, live}
			}
		}
	}
}

type leasedProvider struct {
	al.Provider
	live func(context.Context) bool
}

func (p leasedProvider) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	if !p.live(ctx) {
		return al.Receipt{}, al.Reject(al.Conflict)
	}
	return p.Provider.Apply(ctx, key, in)
}

func (p leasedProvider) Lookup(ctx context.Context, key string) (al.Receipt, error) {
	if !p.live(ctx) {
		return al.Receipt{}, al.Reject(al.Conflict)
	}
	return p.Provider.Lookup(ctx, key)
}
