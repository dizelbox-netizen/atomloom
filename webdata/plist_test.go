package webdata

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedPlist(t *testing.T) {
	const name = "plist.decode_xml_dict@1.0.0"
	r := new(al.Registry)
	if err := Register(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || spec.Output != al.Object || len(spec.Capabilities) != 0 || !reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String}) {
		t.Fatal("unexpected contract")
	}
	call := func(s string) (any, error) { return c.Invoke(t.Context(), name, al.Inputs{"text": s}, al.Limits{}) }
	doc := func(s string) string { return `<plist version="1.0"><dict>` + s + `</dict></plist>` }
	check := func(s string, want any) {
		t.Helper()
		got, err := call(s)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected value %v, %v", got, err)
		}
	}
	refuse := func(s string, code al.Code) {
		t.Helper()
		got, err := call(s)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("expected atomic %s, got %v %v", code, got, err)
		}
	}
	check("\ufeff"+plistXML+"\r\n"+plistDOCTYPE+"\n"+doc(`<key> a </key><array><string>000&lt;&amp; </string><false/><integer>0</integer><integer>-9223372036854775808</integer><dict><key>key</key><integer>9223372036854775807</integer></dict><array/><string/></array>`), al.Inputs{" a ": []any{"000<& ", false, int64(0), int64(-9223372036854775808), al.Inputs{"key": int64(9223372036854775807)}, []any{}, ""}})
	check(doc(""), al.Inputs{})
	for _, raw := range []string{
		doc(`<key>x</key><string>private-marker</string><key>&#120;</key><string/>`),
		doc(`<key>private-marker</key>`), doc(`<key/><string/>`), doc(`<key>a&#9;b</key><string/>`),
		doc(`<key>x</key><string>&custom;</string>`), doc(`<key>x</key><string xmlns=""/>`), doc(`<key>x</key><string xmlns:unused="urn:example"/>`),
		doc(`<key>x</key><dict bad="1"/>`), doc(`<key>x</key><true> </true>`), doc(`<key>x</key><string><key>x</key></string>`),
		doc(`<key>x</key><date/>`), doc(`<key>x</key><real/>`), doc(`<key>x</key><data/>`),
		doc(`<key>x</key><integer>-0</integer>`), doc(`<key>x</key><integer>01</integer>`), doc(`<key>x</key><integer>+1</integer>`),
		`<plist version="1.0"><array/></plist>`, `<plist version="1.0" version="1.0"><dict/></plist>`,
		plistDOCTYPE + doc(""), plistXML + plistDOCTYPE + plistDOCTYPE + doc(""),
		plistXML + `<!DOCTYPE plist [<!ENTITY private-marker "x">]>` + doc(""),
		plistXML + `<!DOCTYPE plist SYSTEM "file:///private-marker">` + doc(""),
		plistXML + "<!--private-marker-->" + doc(""), "\ufeff\ufeff" + doc(""), plistXML + "\ufeff" + doc(""),
	} {
		refuse(raw, al.Invalid)
	}
	key := func(n int) string { return doc("<key>" + strings.Repeat("k", n) + "</key><string/>") }
	check(key(plistKeyBytes), al.Inputs{strings.Repeat("k", plistKeyBytes): ""})
	refuse(key(plistKeyBytes+1), al.Limit)
	refuse(doc(`<key>x</key><integer>9223372036854775808</integer>`), al.Limit)
	refuse(doc("<key>x</key><array>"+strings.Repeat("<true/>", plistItems+1)+"</array>"), al.Limit)
	depth := func(n int) string {
		return doc("<key>x</key>" + strings.Repeat("<array>", n) + "<true/>" + strings.Repeat("</array>", n))
	}
	if _, err := call(depth(22)); err != nil {
		t.Fatal(err)
	}
	refuse(depth(23), al.Limit)
	refuse(strings.Repeat(" ", plistMaxBytes+1), al.Limit)
	if _, err := call(strings.Repeat(" ", plistMaxBytes-len(doc(""))) + doc("")); err != nil {
		t.Fatal(err)
	}
	batch := func(full int, last int) string {
		return doc("<key>x</key><array>" + strings.Repeat("<array>"+strings.Repeat("<true/>", 256)+"</array>", full) + "<array>" + strings.Repeat("<true/>", last) + "</array></array>")
	}
	if _, err := call(batch(15, 238)); err != nil {
		t.Fatal(err)
	}
	refuse(batch(15, 239), al.Limit)
	refuse(doc("<key>x</key><string>"+strings.Repeat(">", 45000)+"</string>"), al.Limit)
}
