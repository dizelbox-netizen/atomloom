package webdata

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestXMLPathProfile(t *testing.T) {
	r := new(al.Registry)
	if err := registerXMLFeeds(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	run := func(src string) (any, error) {
		return c.Invoke(t.Context(), "xml.profile_element_paths@1.0.0", al.Inputs{"text": src}, al.Limits{})
	}
	src := `<set xmlns="urn:a" xmlns:p="urn:b" xmlns:q="urn:b"><p:item id="redacted">x<value/>tail</p:item><q:item xml:lang="ru"><value>  </value></q:item><item><value xmlns="">&#160;</value></item></set>`
	rec := func(i, p int64, ns, l string, n, ch, a, txt int64) al.Inputs {
		return al.Inputs{"index": i, "parent": p, "namespace": ns, "local": l, "occurrences": n, "with_children": ch, "with_attributes": a, "with_direct_text": txt}
	}
	want := []any{rec(1, 0, "urn:a", "set", 1, 1, 0, 0), rec(2, 1, "urn:b", "item", 2, 2, 2, 1),
		rec(3, 2, "urn:a", "value", 2, 0, 0, 0), rec(4, 1, "urn:a", "item", 1, 1, 0, 0), rec(5, 4, "", "value", 1, 0, 0, 1)}
	if got, err := run(src); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("shape: %v / %v", got, err)
	}
	for _, src := range []string{`<x/><y/>`, `<x><p:y/></x>`, `<x a="1" a="2"/>`, `<x><good/><bad></x>`, `<!DOCTYPE x><x/>`, `<x>&unknown;</x>`, `<x/><?bad a?>`} {
		if got, err := run(src); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("invalid XML: %v / %v", got, err)
		}
	}
	var capXML strings.Builder
	capXML.WriteString("<r>")
	for i := 0; i < xmlProfilePaths-1; i++ {
		fmt.Fprintf(&capXML, "<x%d/>", i)
	}
	if got, err := run(capXML.String() + "</r>"); err != nil || len(got.([]any)) != xmlProfilePaths {
		t.Fatalf("at path cap: %v", err)
	}
	if got, err := run(capXML.String() + "<over/></r>"); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("over path cap: %v / %v", got, err)
	}
	ns := strings.Repeat("z", 4096)
	if got, err := run(`<r xmlns="` + ns + `">` + strings.TrimPrefix(capXML.String(), "<r>") + "</r>"); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("over result cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := profileXMLElementPaths(ctx, al.Inputs{"text": src}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}
