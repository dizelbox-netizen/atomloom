//go:build darwin || linux || freebsd

package process

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestPrefixNestedTimeoutDoesNotSelectFallback(t *testing.T) {
	const source = `loom bundle 1;
def local.checked_document@1.0.0 {
  loom 1;
  formula checked_document;
  input text:string;
  timeout primary within_ms 1000 then fixture.document_primary@1.0.0(text=$inputs.text);
  output title=$steps.primary;
}
def local.alternate_document@1.0.0 {
  loom 1;
  formula alternate_document;
  input text:string;
  let alternative=fixture.document_alternate@1.0.0(text=$inputs.text);
  output title=$steps.alternative;
}
entry {
  loom 1;
  formula document_recovery;
  input text:string;
  let normalized=fixture.document_trim@1.0.0(text=$inputs.text);
  fallback chosen first local.checked_document@1.0.0 else local.alternate_document@1.0.0(text=$steps.normalized);
  output document=$steps.chosen;
}`
	var first, resumed []string
	entered, expired := make(chan struct{}), make(chan struct{})
	makePlan := func(formula string, restored bool) *al.Plan {
		t.Helper()
		var reg al.Registry
		observe := func(name string) {
			if restored {
				resumed = append(resumed, name)
			} else {
				first = append(first, name)
			}
		}
		atoms := []struct {
			name string
			read func(context.Context, string) (any, error)
		}{
			{"fixture.document_trim", func(_ context.Context, s string) (any, error) {
				observe("normalize")
				return strings.TrimSpace(s), nil
			}},
			{"fixture.document_primary", func(ctx context.Context, s string) (any, error) {
				if s != "title=Quarterly stocktake" {
					return nil, al.Reject(al.Invalid)
				}
				observe("primary")
				if restored {
					return nil, al.Reject(al.Temporary)
				}
				close(entered)
				<-ctx.Done()
				if ctx.Err() != context.DeadlineExceeded {
					return nil, al.Reject(al.Failed)
				}
				close(expired)
				// The outer TIMEOUT must supersede this temporary result.
				return nil, al.Reject(al.Temporary)
			}},
			{"fixture.document_alternate", func(_ context.Context, s string) (any, error) {
				observe("alternate")
				title, ready := strings.CutPrefix(s, "title=")
				if !ready || title == "" {
					return nil, al.Reject(al.Invalid)
				}
				return title, nil
			}},
		}
		for _, atom := range atoms {
			err := reg.Register(al.Func{Descriptor: al.Spec{Name: atom.name, Version: "1.0.0", Effect: al.Pure,
				Inputs: al.Ports{"text": al.String}, Output: al.String},
				Apply: func(ctx context.Context, i al.Inputs) (any, error) { return atom.read(ctx, i["text"].(string)) },
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		p, err := textdsl.CompileWorkflowDocument([]byte(formula), al.Compiler{Atoms: reg.Snapshot()})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	root := filepath.Join(t.TempDir(), "store")
	open := func() *al.FileStore {
		t.Helper()
		db, e := al.OpenFileStore(root)
		if e != nil {
			t.Fatal(e)
		}
		return db
	}
	db := open()
	defer db.Close()
	h := PrefixHost{DB: db}
	p := makePlan(source, false)
	const id = "document"
	limits := prefixTestLimits()
	limits.TimeoutMS = 20_000 // Keep the host slice well beyond the nested timeout.
	st, e := h.Start(t.Context(), id, p, al.Inputs{"text": " \n title=Quarterly stocktake \t"}, limits)
	if e != nil {
		t.Fatal(e)
	}
	ready, e := h.Advance(t.Context(), id, st.Revision, p)
	if e != nil || ready.Done || ready.Completed != 1 || ready.Revision != st.Revision+1 || !reflect.DeepEqual(first, []string{"normalize"}) {
		t.Fatal(ready, first, e)
	}
	file := filepath.Join(root, "state.json")
	before, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	incomplete := func() {
		t.Helper()
		after, e := os.ReadFile(file)
		if e != nil || !bytes.Equal(before, after) {
			t.Fatal("checkpoint mutation", e)
		}
		if s, e := h.Status(id); e != nil || !reflect.DeepEqual(s, ready) {
			t.Fatal(s, e)
		}
		if out, e := h.Result(id); out != nil || !al.Is(e, al.Unavailable) {
			t.Fatal(out, e)
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
	defer stop()
	if _, e = h.Advance(ctx, id, ready.Revision, p); !al.Is(e, al.Canceled) || ctx.Err() != nil {
		t.Fatal(e, ctx.Err())
	}
	for _, gate := range []chan struct{}{entered, expired} {
		select {
		case <-gate:
		default:
			t.Fatal("inner timeout was not observed")
		}
	}
	if !reflect.DeepEqual(first, []string{"normalize", "primary"}) {
		t.Fatal(first)
	}
	incomplete()
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	fresh := open()
	defer fresh.Close()
	h = PrefixHost{DB: fresh}
	reviewed := makePlan(source, true)
	if p.Hash() != reviewed.Hash() {
		t.Fatal("fresh plan changed")
	}
	wrong := makePlan(strings.Replace(source, "formula document_recovery", "formula changed_document", 1), true)
	if _, e = h.Advance(t.Context(), id, ready.Revision, wrong); !al.Is(e, al.Version) || len(resumed) != 0 {
		t.Fatal("changed plan reached a handler", resumed, e)
	}
	incomplete()
	st, e = h.Advance(t.Context(), id, ready.Revision, reviewed)
	if e != nil || !st.Done || st.Completed != 2 || st.Revision != ready.Revision+1 || !reflect.DeepEqual(resumed, []string{"primary", "alternate"}) {
		t.Fatal(st, resumed, e)
	}
	want := al.Inputs{"document": al.Inputs{"title": "Quarterly stocktake"}}
	if out, e := h.Result(id); e != nil || !reflect.DeepEqual(out, want) {
		t.Fatal(out, e)
	}
}
