package kirovhouses

import (
	"context"
	"path/filepath"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const readRegistryKey = "kirov.read_registry@1.0.0"
const readRegistryAtom = "state.read_bound_json@1.0.0"
const readRegistryFormula = `loom 1;
formula read_registry;
# Отсутствие первого снимка означает пустой реестр. Путь разрешает оболочка.
let snapshot = state.read_bound_json@1.0.0();
output snapshot = $steps.snapshot;
`

func readRegistrySource(source string) (string, error) {
	if !textdsl.IsBundle([]byte(source)) {
		return readRegistryFormula, nil
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return "", e
	}
	for _, d := range b.Declarations {
		if d.Key == readRegistryKey {
			return source[d.Start:d.End], nil
		}
	}
	return readRegistryFormula, nil
}
func checkRegistryRead(source string) error {
	baseline, e := textdsl.Parse([]byte(readRegistryFormula))
	if e != nil {
		return e
	}
	candidate, e := textdsl.Parse([]byte(source))
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(baseline, candidate) {
		return al.Reject(al.Denied)
	}
	return nil
}

func registerRegistryRead(r *al.Registry, read func(context.Context) (al.Inputs, error)) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "state.read_bound_json", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Object,
		Effect: al.Read, Capabilities: []string{"local.state.read"}},
		Apply: func(ctx context.Context, _ al.Inputs) (any, error) {
			if read == nil {
				return nil, al.Reject(al.Denied)
			}
			v, e := read(ctx)
			if e != nil {
				return nil, e
			}
			if v == nil {
				v = al.Inputs{}
			}
			return v, nil
		}})
}

func readRegistry(ctx context.Context, path, source string) (al.Inputs, error) {
	if e := checkRegistryRead(source); e != nil {
		return nil, e
	}
	reg := new(al.Registry)
	if e := registerRegistryRead(reg, func(c context.Context) (al.Inputs, error) {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		return Saved(path)
	}); e != nil {
		return nil, e
	}
	f, e := textdsl.Parse([]byte(source))
	if e != nil {
		return nil, e
	}
	plan, e := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}).Compile(f)
	if e != nil {
		return nil, e
	}
	name := filepath.Base(path)
	guard := &al.Guard{
		Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: "read-registry"},
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			if s.Key() != readRegistryAtom || len(in) != 0 {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: name}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == readRegistryAtom && q.Resource == name && q.Effect == al.Read {
				return al.Allow
			}
			return al.Deny
		},
	}
	result, e := plan.Execute(ctx, al.Inputs{}, al.Limits{Guard: guard, Bytes: 2 << 20})
	if e != nil {
		return nil, e
	}
	return result["snapshot"].(al.Inputs), nil
}
