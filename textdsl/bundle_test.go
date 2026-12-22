package textdsl_test

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"strings"
	"testing"
)

func TestBundleNestedExecution(t *testing.T) {
	source := `# braces outside: }
loom bundle 1;
def demo.trim@1.0.0 {
 loom 1;
 formula trim;
 input text: string;
 # intentional }
 let s = text.trim@1.0.0(text = $inputs.text);
 output s = $steps.s;
}
entry {
 loom 1;
 formula main;
 let a = demo.trim@1.0.0(text = " } # { ");
 let s = object.get_string@1.0.0(object = $steps.a, field = "s");
 output text = $steps.s;
}
`
	if !textdsl.IsBundle([]byte(source)) {
		t.Fatal("not detected")
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		t.Fatal(e)
	}
	if len(b.Declarations) != 2 || !strings.Contains(source[b.Declarations[0].Start:b.Declarations[0].End], "formula trim;") {
		t.Fatal(b.Declarations)
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	plan, e := b.Compile(c)
	if e != nil {
		t.Fatal(e)
	}
	result, e := plan.Run(context.Background(), al.Inputs{})
	if e != nil || result["text"] != "} # {" {
		t.Fatal(result, e)
	}
	if c.Formulas != nil {
		t.Fatal("compiler leaked definitions")
	}
	bad := strings.Replace(source, "text.trim@1.0.0", "demo.trim@1.0.0", 1)
	b, e = textdsl.ParseBundle([]byte(bad))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.Compile(c); !al.Is(e, al.Limit) {
		t.Fatalf("cycle: %v", e)
	}
	bad = strings.ReplaceAll(source, "demo.trim@1.0.0", "text.trim@1.0.0")
	b, e = textdsl.ParseBundle([]byte(bad))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.Compile(c); !al.Is(e, al.Conflict) {
		t.Fatalf("shadow: %v", e)
	}
	if _, e = textdsl.ParseBundle([]byte(source + "entry { loom 1; formula extra; output yes = true; }")); !al.Is(e, al.Conflict) {
		t.Fatalf("duplicate entry: %v", e)
	}
}

func TestBundleEnvelopeCannotGrantReadPermissions(t *testing.T) {
	const source = `loom bundle 1;
def local.read@1.0.0 {
 loom 1;
 formula source;
 let data = protected.read@1.0.0();
 output data = $steps.data;
}
entry {
 loom 1;
 formula main;
 let result = local.read@1.0.0();
 output result = $steps.result;
}
`
	reg := std.Registry()
	if e := reg.Register(al.Func{Descriptor: al.Spec{Name: "protected.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.String, Effect: al.Read, Capabilities: []string{"protected.read"}}, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("compile must not run atom"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		t.Fatal(e)
	}
	read := al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}
	plan, e := b.Compile(read)
	if e != nil {
		t.Fatal(e)
	}
	wire, e := json.Marshal(b.JSONDocument(plan))
	if e != nil {
		t.Fatal(e)
	}
	second, e := textdsl.CompileDocumentJSON(wire, read)
	if e != nil || second.Hash() != plan.Hash() {
		t.Fatal(e)
	}
	if _, e = textdsl.CompileDocumentJSON(wire, al.Compiler{Atoms: reg.Snapshot()}); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
}
