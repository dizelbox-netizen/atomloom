package addresskeyreview

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestPairsBundleShowsEveryAddressAndCoordinateOperation(t *testing.T) {
	source, input := PairFixture()
	for _, key := range []string{"address.key@1.0.0", "geo.filter_polygon_e6@1.0.0", "geo.cross_source_pairs_e6@1.0.0", "text.regex_capture@1.0.0"} {
		if !strings.Contains(source, key) {
			t.Fatalf("missing transparent step %s", key)
		}
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, e := textdsl.CompileWorkflowDocument([]byte(source), c)
	if e != nil {
		t.Fatal(e)
	}
	in, e := al.Decode([]byte(input))
	if e != nil {
		t.Fatal(e)
	}
	want, e := os.ReadFile("pairs-expected.json")
	if e != nil {
		t.Fatal(e)
	}
	gold, e := al.Decode(want)
	if e != nil {
		t.Fatal(e)
	}
	got, e := p.Run(context.Background(), in.(al.Inputs))
	if e != nil || !reflect.DeepEqual(got, gold) {
		t.Fatalf("result %#v expected %#v: %v", got, gold, e)
	}
	b, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	q, e := textdsl.CompileDocumentJSON(b, c)
	if e != nil || p.Hash() != q.Hash() {
		t.Fatalf("export changed the graph: %v", e)
	}
	decoded, e := al.Decode(b)
	if e != nil {
		t.Fatal(e)
	}
	defs := decoded.(al.Inputs)["definitions"].(al.Inputs)
	delete(defs, "address.key@1.0.0")
	missing, e := json.Marshal(decoded)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.CompileJSON(missing); e == nil {
		t.Fatal("plain compiler accepted a missing bundle definition")
	}
	if _, e = textdsl.CompileDocumentJSON(missing, c); !al.Is(e, al.Version) {
		t.Fatalf("dangling definition: %v", e)
	}
}
