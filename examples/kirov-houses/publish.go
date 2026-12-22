package kirovhouses

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/connectors"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const publishKey = "kirov.publish_registry@1.0.0"
const publishFormula = `loom 1;
formula publish_registry;
input document: object;
# Путь выбран локальным оператором, не формулой.
let saved = state.replace_bound_json@1.0.0(document = $inputs.document);
output saved = $steps.saved;
`

func checkPublication(source string) error {
	want, e := textdsl.Parse([]byte(publishFormula))
	if e != nil {
		return e
	}
	got, e := textdsl.Parse([]byte(source))
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(want, got) {
		return al.Reject(al.Denied)
	}
	return nil
}

func publicationSource(source string) (string, error) {
	if !textdsl.IsBundle([]byte(source)) {
		return publishFormula, nil
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return "", e
	}
	for _, d := range b.Declarations {
		if d.Key == publishKey {
			return source[d.Start:d.End], nil
		}
	}
	return publishFormula, nil
}

func publishRegistry(ctx context.Context, path, source string, out al.Inputs) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if e := checkPublication(source); e != nil {
		return e
	}
	raw, e := json.Marshal(out)
	if e != nil || len(raw) > maxState {
		return al.Reject(al.Limit)
	}
	dir, e := os.OpenRoot(filepath.Dir(path))
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer dir.Close()
	name := filepath.Base(path)
	writer, e := connectors.NewBoundJSONWriter(connectors.Files{Root: dir, Overwrite: true}, name, out)
	if e != nil {
		return e
	}
	reg := new(al.Registry)
	if e = connectors.RegisterBoundJSONReplace(reg); e != nil {
		return e
	}
	f, e := textdsl.Parse([]byte(source))
	if e != nil {
		return e
	}
	p, e := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Write: true}}).Compile(f)
	if e != nil {
		return e
	}
	journal, e := openPublicationJournal(filepath.Join(filepath.Dir(path), "."+name+"-journal"))
	if e != nil {
		return e
	}
	defer journal.Close()
	sum := sha256.Sum256(raw)
	identity := "publish-" + hex.EncodeToString(sum[:])
	guard := &al.Guard{
		Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: identity},
		Store:    journal,
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			if s.Key() != connectors.BoundJSONReplaceKey || len(in) != 1 || !reflect.DeepEqual(in["document"], out) {
				return al.Terms{}, al.Reject(al.Denied)
			}
			return al.Terms{Resource: name}, nil
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if q.Atom == connectors.BoundJSONReplaceKey && q.Effect == al.Write && q.Resource == name {
				return al.Allow
			}
			return al.Deny
		},
		Providers: map[string]al.Provider{connectors.BoundJSONReplaceKey: writer},
	}
	saved, e := p.Execute(ctx, al.Inputs{"document": out}, al.Limits{Guard: guard, Bytes: 2 << 20})
	if e != nil {
		return e
	}
	if saved["saved"] != true {
		return al.Reject(al.Unknown)
	}
	// A journal-confirmed replay must still match the physical snapshot.
	confirm, e := writer.Lookup(ctx, identity)
	if e != nil || !confirm.Confirmed {
		return al.Reject(al.Unknown)
	}
	return nil
}
