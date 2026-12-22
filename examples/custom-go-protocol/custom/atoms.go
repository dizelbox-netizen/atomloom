// Package custom contains independent, synthetic host-owned operations.
package custom

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

func Register(r *al.Registry) error {
	for _, v := range []struct {
		version string
		mirror  bool
	}{{"1.0.0", false}, {"2.0.0", true}} {
		err := r.Register(al.Func{
			Descriptor: al.Spec{Name: "custom.mirror", Version: v.version, Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				n, ok := in["n"].(int64)
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				if v.mirror {
					return -1 - n, nil
				}
				return n, nil
			},
		})
		if err != nil {
			return err
		}
	}
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "custom.read_fixture", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply: func(context.Context, al.Inputs) (any, error) {
			panic("the pure transport must never dispatch this fixture")
		},
	})
}
