package kirovhouses

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/connectors"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const certifyKey = "kirov.certify_observation@1.0.0"

type publicationBinding struct{ writer *connectors.BoundJSONWriter }

func (b *publicationBinding) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	if b.writer == nil {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	return b.writer.Apply(ctx, key, in)
}
func (b *publicationBinding) Lookup(ctx context.Context, key string) (al.Receipt, error) {
	if b.writer == nil {
		return al.Receipt{}, al.Reject(al.Denied)
	}
	return b.writer.Lookup(ctx, key)
}

func checkTransaction(source string) error {
	orig, e := textdsl.Parse([]byte(transactionFormula))
	if e != nil {
		return e
	}
	got, e := textdsl.Parse([]byte(source))
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(orig, got) {
		return al.Reject(al.Denied)
	}
	return nil
}

func countInPolygon(report al.Inputs, observed []any) al.Inputs {
	sources, _ := report["sources"].(al.Inputs)
	counts := map[string]int64{}
	for _, r := range observed {
		if raw, ok := r.(al.Inputs); ok {
			if site, ok := raw["source"].(string); ok {
				counts[site]++
			}
		}
	}
	for name, value := range sources {
		if source, ok := value.(al.Inputs); ok && source["status"] == "read" {
			source["in_polygon"] = counts[name]
		}
	}
	return report
}

func registerTransactionValidation(r *al.Registry, certify func(context.Context, al.Inputs) (al.Inputs, error)) error {
	bindings := []al.Func{
		{Descriptor: al.Spec{Name: "kirov.certify_observation", Version: "1.0.0", Effect: al.Read, Capabilities: []string{"local.metrics.read"}, Inputs: al.Ports{"report": al.Object}, Output: al.Object}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if certify == nil {
				return nil, al.Reject(al.Denied)
			}
			return certify(ctx, in["report"].(al.Inputs))
		}},
		{Descriptor: al.Spec{Name: "kirov.observation_counts", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"report": al.Object, "observed": al.Records}, Output: al.Object}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			return countInPolygon(in["report"].(al.Inputs), in["observed"].([]any)), nil
		}},
		{Descriptor: al.Spec{Name: "kirov.approve_snapshot", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"document": al.Object, "reconciled": al.Object, "timestamp": al.Int}, Output: al.Object}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			doc := in["document"].(al.Inputs)
			if e := validatePrepared(doc, in["reconciled"].(al.Inputs), in["timestamp"].(int64)); e != nil {
				return nil, e
			}
			return doc, nil
		}},
	}
	for _, binding := range bindings {
		if e := r.Register(binding); e != nil {
			return e
		}
	}
	return nil
}

func compileTransaction(compiler al.Compiler, sources map[string]string) (*al.Plan, error) {
	if e := checkTransaction(sources[transactionKey]); e != nil {
		return nil, e
	}
	if e := checkRegistryRead(sources[readRegistryKey]); e != nil {
		return nil, e
	}
	if e := checkPublication(sources[publishKey]); e != nil {
		return nil, e
	}
	if _, e := compilePreparation(sources[prepareKey]); e != nil {
		return nil, e
	}
	if _, e := compileSource(sources[reconciliationKey]); e != nil {
		return nil, e
	}
	compiler.Allow[al.Write] = true
	for k, source := range sources {
		if k == transactionKey {
			continue
		}
		f, e := textdsl.Parse([]byte(source))
		if e != nil {
			return nil, e
		}
		compiler.Formulas[k] = f
	}
	f, e := textdsl.Parse([]byte(sources[transactionKey]))
	if e != nil {
		return nil, e
	}
	return compiler.Compile(f)
}

func executeTransaction(ctx context.Context, path string, specs []sourceDoc, program combinedProgram, sources map[string]string,
	first, second getPublic, pause func(context.Context) error, onSource func(SourceProgress), onStep func(string, int, int), now int64) (al.Inputs, error) {
	if !filepath.IsAbs(path) || now <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if e := os.Mkdir(path+".lock", 0700); e != nil {
		return nil, al.Reject(al.Conflict)
	}
	defer os.Remove(path + ".lock")
	root, e := os.OpenRoot(filepath.Dir(path))
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer root.Close()
	name := filepath.Base(path)
	sessions := map[string]*scopedReadSession{
		origin:    newScopedReadSession(specs[0], specs[1]),
		mirOrigin: newScopedReadSession(specs[2], specs[3]),
	}
	compiler, e := scopedBranchCompiler(specs, sessions, map[string]getPublic{origin: first, mirOrigin: second}, pause, program, func(r *al.Registry) error {
		if e := registerRegistryRead(r, func(c context.Context) (al.Inputs, error) {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			previous, e := Saved(path)
			if e != nil {
				return nil, e
			}
			if previous == nil {
				return al.Inputs{"listings": []any{}, "price_history": al.Inputs{}, "saved_at": int64(0)}, nil
			}
			if _, ok := previous["price_history"]; !ok {
				previous["price_history"] = al.Inputs{}
			}
			return previous, nil
		}); e != nil {
			return e
		}
		if e := registerAddressGrouping(r); e != nil {
			return e
		}
		if e := registerTransactionValidation(r, func(c context.Context, raw al.Inputs) (al.Inputs, error) {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return measuredParallelReport(raw, specs, sessions, onSource)
		}); e != nil {
			return e
		}
		return connectors.RegisterBoundJSONReplace(r)
	})
	if e != nil {
		return nil, e
	}
	plan, e := compileTransaction(compiler, sources)
	if e != nil {
		return nil, e
	}
	journal, e := openPublicationJournal(filepath.Join(filepath.Dir(path), "."+name+"-journal"))
	if e != nil {
		return nil, e
	}
	defer journal.Close()
	binding := &publicationBinding{}
	identity := fmt.Sprintf("refresh-%d", now)
	guard := &al.Guard{
		Identity: al.Identity{Subject: "local-operator", Host: "kirov-houses", Run: "manual", Operation: identity},
		Store:    journal, ParallelReadAtoms: map[string]bool{readDocumentKey: true},
		Providers: map[string]al.Provider{connectors.BoundJSONReplaceKey: binding},
		Describe: func(s al.Spec, in al.Inputs) (al.Terms, error) {
			switch s.Key() {
			case readDocumentKey:
				url, ok := in["url"].(string)
				host, _ := in["origin"].(string)
				limit, correct := in["limit_bytes"].(int64)
				session, exists := sessions[host]
				if !ok || !exists || !correct || !session.check(url, limit) {
					return al.Terms{}, al.Reject(al.Denied)
				}
				return al.Terms{Resource: url}, nil
			case certifyKey:
				return al.Terms{Resource: "measured-branches"}, nil
			case readRegistryAtom:
				return al.Terms{Resource: name}, nil
			case connectors.BoundJSONReplaceKey:
				doc, ok := in["document"].(al.Inputs)
				raw, e := json.Marshal(doc)
				if !ok || doc["scope"] != scope || doc["saved_at"] != now || e != nil || len(raw) > maxState {
					return al.Terms{}, al.Reject(al.Denied)
				}
				writer, e := connectors.NewBoundJSONWriter(connectors.Files{Root: root, Overwrite: true}, name, doc)
				if e != nil {
					return al.Terms{}, e
				}
				binding.writer = writer
				return al.Terms{Resource: name}, nil
			}
			return al.Terms{}, al.Reject(al.Denied)
		},
		Policy: func(_ context.Context, q al.Request) al.Decision {
			switch q.Atom {
			case readDocumentKey:
				if q.Effect == al.Read && (strings.HasPrefix(q.Resource, origin+"/") || strings.HasPrefix(q.Resource, mirOrigin+"/")) {
					return al.Allow
				}
			case certifyKey:
				if q.Effect == al.Read && q.Resource == "measured-branches" {
					return al.Allow
				}
			case readRegistryAtom:
				if q.Effect == al.Read && q.Resource == name {
					return al.Allow
				}
			case connectors.BoundJSONReplaceKey:
				if q.Effect == al.Write && q.Resource == name {
					return al.Allow
				}
			}
			return al.Deny
		},
	}
	result, e := plan.Execute(ctx, al.Inputs{"timestamp": now, "polygon": polygonInput()}, al.Limits{Guard: guard, Workers: 2, Bytes: 80 << 20, Timeout: 32 * time.Second, OnStep: onStep})
	if e != nil {
		return nil, e
	}
	receipt, ok := result["publication"].(al.Inputs)
	if !ok || receipt["saved"] != true || binding.writer == nil {
		return nil, al.Reject(al.Unknown)
	}
	confirmed, e := binding.writer.Lookup(ctx, identity)
	if e != nil || !confirmed.Confirmed {
		return nil, al.Reject(al.Unknown)
	}
	return result["document"].(al.Inputs), nil
}
