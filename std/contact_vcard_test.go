package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVCardDecode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(text string) (any, error) {
		return c.Invoke(context.Background(), "contact.decode_vcard@1.0.0", al.Inputs{"text": text}, al.Limits{})
	}
	const head = "BEGIN:VCARD\nVERSION:4.0\n"
	const tail = "END:VCARD"
	const one = "UID;VALUE=text:fixture\\,id\nFN:Киров 🚦\n  Склад\nN:Семья\\;одна;Имя;;;\nEMAIL;TYPE=work,home:Case@fixture.invalid\nEMAIL:alt@fixture.invalid\nTEL;VALUE=uri;TYPE=cell,voice:tel:+0-(000).01\nTEL;TYPE=home;VALUE=text: 00\\, ext 04 \n"
	const other = "UID:urn:uuid:00000000-0000-4000-8000-000000000001\nFN:Другой\n"
	want := []any{
		al.Inputs{"uid": "fixture,id", "formatted_name": "Киров 🚦 Склад", "name": al.Inputs{"family": "Семья;одна", "given": "Имя", "additional": "", "prefix": "", "suffix": ""},
			"emails": []any{al.Inputs{"value": "Case@fixture.invalid", "types": []any{"work", "home"}}, al.Inputs{"value": "alt@fixture.invalid", "types": []any{}}},
			"phones": []any{al.Inputs{"value": "tel:+0-(000).01", "types": []any{"cell", "voice"}, "kind": "tel_uri"}, al.Inputs{"value": " 00, ext 04 ", "types": []any{"home"}, "kind": "text"}}},
		al.Inputs{"uid": "urn:uuid:00000000-0000-4000-8000-000000000001", "formatted_name": "Другой", "name": nil, "emails": []any{}, "phones": []any{}},
	}
	doc := head + one + tail + "\n" + head + other + tail
	for _, s := range []string{doc, strings.ReplaceAll(doc+"\n", "\n", "\r\n")} {
		if got, e := call(s); e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e, want)
		}
	}
	if v, e := call(""); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	for _, s := range []string{
		" " + doc, doc + "\n\n", doc + "\r", strings.Replace(doc, "4.0", "3.0", 1),
		strings.Replace(doc, "FN:Киров", "FN;LANGUAGE=ru:Киров", 1),
		strings.Replace(doc, "EMAIL;TYPE", "item1.EMAIL;TYPE", 1),
		strings.Replace(doc, "EMAIL;TYPE=work,home", "EMAIL;TYPE=work,work", 1),
		strings.Replace(doc, "EMAIL;TYPE=work,home", "EMAIL;TYPE=work;TYPE=home", 1),
		strings.Replace(doc, "EMAIL;TYPE=work,home", "EMAIL;TYPE=cell", 1),
		strings.Replace(doc, "Case@fixture.invalid", " Case@fixture.invalid", 1),
		strings.Replace(doc, "Case@fixture.invalid", "Case@two@fixture.invalid", 1),
		strings.Replace(doc, "tel:+0-(000).01", "https://fixture.invalid/tel", 1),
		strings.Replace(doc, "tel:+0-(000).01", "tel:+0;ext=01", 1),
		strings.Replace(doc, "tel:+0-(000).01", "tel:+()", 1),
		strings.Replace(doc, "Семья\\;одна;Имя;;;", "Семья;Имя;;", 1),
		strings.Replace(doc, "Семья\\;одна;Имя;;;", "Семья;;x;;;;", 1),
		strings.Replace(doc, "urn:uuid:", "urn:UUID:", 1),
		strings.Replace(doc, "UID;VALUE=text", "UID", 1),
		strings.Replace(doc, "FN:Другой\n", "", 1),
		strings.Replace(doc, "FN:Другой\n", "FN:Другой\nFN:Duplicate\n", 1),
		strings.Replace(doc, "FN:Другой\n", "FN:Другой\nURL:https://fixture.invalid\n", 1),
		strings.Replace(doc, "FN:Другой\n", "FN:Другой\nPHOTO:https://fixture.invalid\n", 1),
		strings.Replace(doc, "FN:Другой\n", "FN:Другой\nNOTE:no\n", 1),
		strings.Replace(doc, "FN:Другой\n", "FN:\\q", 1),
	} {
		if v, e := call(s); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call(head + one + tail + "\n" + head + one + tail); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	base := "UID;VALUE=text:test\nFN:Fixture\n"
	for _, s := range []string{
		head + base + strings.Repeat("EMAIL:dummy@fixture.invalid\n", vcardMaxDetail+1) + tail,
		head + base + strings.Repeat("TEL:00\n", vcardMaxDetail+1) + tail,
		head + "UID;VALUE=text:" + strings.Repeat("a", 257) + "\nFN:Fixture\n" + tail,
		head + "UID;VALUE=text:a\nFN:" + strings.Repeat("x", 4096) + "\n " + strings.Repeat("y", 4096) + "\n" + tail,
		strings.Repeat("a", vcardMaxInput+1),
	} {
		if v, e := call(s); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
	var many strings.Builder
	for j := 0; j <= vcardMaxCards; j++ {
		fmt.Fprintf(&many, "%sUID;VALUE=text:test-%d\nFN:Fixture\n%s\n", head, j, tail)
	}
	if v, e := call(many.String()); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := decodeVCard(al.Inputs{"text": head + "\xff" + tail}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
