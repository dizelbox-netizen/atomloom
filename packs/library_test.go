package packs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
	"net/http"
	"net/http/httptest"
)

func bundle(t *testing.T, id string, ops map[string]al.Formula) []byte {
	t.Helper()
	b, e := json.Marshal(al.Inputs{"schema": 1, "id": id, "operations": ops})
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func constant(value int64) al.Formula {
	f := al.New("constant", al.Ports{})
	f.Outputs["result"] = al.Value(value)
	return f
}

func TestVersionedCompositionAndAtomicInstallation(t *testing.T) {
	lib := packs.New(std.Registry().Snapshot())
	a, b := "one.value@1.0.0", "two.nested@1.0.0"
	parent := al.New("nested", al.Ports{})
	here := parent.Add("call", a, al.Args{})
	parent.Outputs["result"] = parent.Add("extract", "object.get_int64@1.0.0", al.Args{"object": here, "field": al.Value("result")})
	second := bundle(t, "two@1.0.0", map[string]al.Formula{b: parent})
	if err := lib.Install(second); !al.Is(err, al.Version) || len(lib.Catalog()) != 0 {
		t.Fatalf("not atomic: %v", err)
	}
	first := bundle(t, "one@1.0.0", map[string]al.Formula{a: constant(7)})
	if err := lib.Install(first); err != nil {
		t.Fatal(err)
	}
	if err := lib.Install(first); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	if err := lib.Install(second); err != nil {
		t.Fatal(err)
	}
	if _, exists := lib.Lookup("two.nested@2.0.0"); exists {
		t.Fatal("floating version")
	}
	p, ok := lib.Lookup(b)
	if !ok {
		t.Fatal("missing operation")
	}
	out, err := p.Run(context.Background(), al.Inputs{})
	if err != nil || out["result"] != int64(7) {
		t.Fatal(out, err)
	}
	c := lib.Compiler()
	delete(c.Formulas, a)
	if _, ok := lib.Lookup(a); !ok {
		t.Fatal("compiler mutated library")
	}
	appJSON := []byte("{\"schema\":1,\"name\":\"linked\",\"operations\":{},\"routes\":[{\"method\":\"GET\",\"path\":\"/\",\"use\":\"two.nested@1.0.0\",\"format\":\"json\",\"output\":\"result\"}]}")
	app, err := apphost.CompileWith(appJSON, lib.Compiler())
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusOK || w.Body.String() != "7" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestIndexTwoThousandVersionedOperations(t *testing.T) {
	lib := packs.New(std.Registry().Snapshot())
	for i := range 16 {
		namespace := fmt.Sprintf("testpack%d", i)
		ops := map[string]al.Formula{}
		for j := range 128 {
			ops[fmt.Sprintf("%s.op%d@1.0.0", namespace, j)] = constant(int64(j))
		}
		if err := lib.Install(bundle(t, namespace+"@1.0.0", ops)); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(lib.Catalog()); got != 2048 {
		t.Fatalf("got %d operations", got)
	}
	p, ok := lib.Lookup("testpack15.op127@1.0.0")
	if !ok {
		t.Fatal("lookup")
	}
	out, err := p.Run(context.Background(), al.Inputs{})
	if err != nil || out["result"] != int64(127) {
		t.Fatal(out, err)
	}
}
