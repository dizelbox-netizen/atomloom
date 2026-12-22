package apphost

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestApplicationExportsBundleEntryButNotInternalOperation(t *testing.T) {
	atoms := std.Registry()
	src := `loom bundle 1;
def pages.private@1.0.0 {
 loom 1;
 formula prefix;
 input text: string;
 let result = text.concat@1.0.0(left = "hello ", right = $inputs.text);
 output text = $steps.result;
}
entry {
 loom 1;
 formula page;
 input text: string;
 let private = pages.private@1.0.0(text = $inputs.text);
 let result = object.get_string@1.0.0(object = $steps.private, field = "text");
 output body = $steps.result;
}
`
	bundle, e := textdsl.ParseBundle([]byte(src))
	if e != nil {
		t.Fatal(e)
	}
	p, e := bundle.Compile(al.Compiler{Atoms: atoms.Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	routes := []map[string]string{{"method": "GET", "path": "/hello", "use": "pages.hello@1.0.0", "format": "text", "output": "body"}}
	doc := al.Inputs{"schema": 1, "name": "demo", "operations": al.Inputs{"pages.hello@1.0.0": bundle.JSONDocument(p)}, "routes": routes}
	raw, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	app, e := Compile(raw, atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/hello?text=world", nil))
	if w.Code != 200 || w.Body.String() != "hello world" || len(app.Report().Operations) != 1 || app.Report().Operations["pages.hello@1.0.0"] != p.Hash() {
		t.Fatal(w.Code, w.Body.String(), app.Report())
	}
	routes[0]["use"] = "pages.private@1.0.0"
	raw, _ = json.Marshal(doc)
	if _, e = Compile(raw, atoms.Snapshot()); !al.Is(e, al.Denied) {
		t.Fatalf("private route: %v", e)
	}
	routes[0]["use"] = "pages.hello@1.0.0"
	if e = atoms.Register(al.Func{Descriptor: al.Spec{Name: "foreign.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.String, Effect: al.Read, Capabilities: []string{"private.read"}}, Apply: func(context.Context, al.Inputs) (any, error) {
		t.Fatal("host called forbidden operation")
		return nil, nil
	}}); e != nil {
		t.Fatal(e)
	}
	dangerous := strings.Replace(src, "text.concat@1.0.0(left = \"hello \", right = $inputs.text)", "foreign.read@1.0.0()", 1)
	risky, e := textdsl.ParseBundle([]byte(dangerous))
	if e != nil {
		t.Fatal(e)
	}
	compiler := al.Compiler{Atoms: atoms.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}
	p, e = risky.Compile(compiler)
	if e != nil {
		t.Fatal(e)
	}
	doc["operations"].(al.Inputs)["pages.hello@1.0.0"] = risky.JSONDocument(p)
	raw, _ = json.Marshal(doc)
	if _, e = CompileWith(raw, compiler); !al.Is(e, al.Denied) {
		t.Fatalf("HTTP profile accepted read: %v", e)
	}
}
