package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVCardEncode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ctx := context.Background()
	call := func(contacts []any) (any, error) {
		return c.Invoke(ctx, "contact.encode_vcard@1.0.0", al.Inputs{"contacts": contacts}, al.Limits{})
	}
	makeContact := func(id, name string) al.Inputs {
		return al.Inputs{"uid": id, "formatted_name": name, "name": nil, "emails": []any{}, "phones": []any{}}
	}
	memo := strings.Repeat("x", 70) + "🚦Киров\nстрока"
	first := makeContact("synthetic;alpha", memo)
	first["name"] = al.Inputs{"family": "Семья;одна", "given": "Имя,точно", "additional": "", "prefix": "", "suffix": "\\"}
	first["emails"] = []any{al.Inputs{"value": "Case@fixture.invalid", "types": []any{"work", "home"}}, al.Inputs{"value": "alt@fixture.invalid", "types": []any{}}}
	first["phones"] = []any{al.Inputs{"value": " 00, ext 04 ", "types": []any{"voice", "home"}, "kind": "text"}, al.Inputs{"value": "tel:+0-(000).01", "types": []any{"cell"}, "kind": "tel_uri"}}
	second := makeContact("urn:uuid:00000000-0000-4000-8000-000000000001", "Другой")
	v, e := call([]any{first, second})
	if e != nil {
		t.Fatal(e)
	}
	wire := v.(string)
	want := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID;VALUE=text:synthetic\\;alpha\r\nFN:" + strings.Repeat("x", 70) + "\r\n 🚦Киров\\nстрока\r\n" +
		"N:Семья\\;одна;Имя\\,точно;;;\\\\\r\nEMAIL;TYPE=work,home:Case@fixture.invalid\r\nEMAIL:alt@fixture.invalid\r\n" +
		"TEL;VALUE=text;TYPE=voice,home: 00\\, ext 04 \r\nTEL;VALUE=uri;TYPE=cell:tel:+0-(000).01\r\nEND:VCARD\r\n" +
		"BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:00000000-0000-4000-8000-000000000001\r\nFN:Другой\r\nEND:VCARD\r\n"
	if wire != want {
		t.Fatalf("got %q want %q", wire, want)
	}
	for l := range strings.SplitSeq(strings.TrimSuffix(wire, "\r\n"), "\r\n") {
		if len(l) > 75 || !utf8.ValidString(l) {
			t.Fatal(l)
		}
	}
	wantRows := []any{first, second}
	back, e := c.Invoke(ctx, "contact.decode_vcard@1.0.0", al.Inputs{"text": wire}, al.Limits{})
	if e != nil || !reflect.DeepEqual(back, wantRows) {
		t.Fatal(back, e)
	}
	if empty, e := call([]any{}); e != nil || empty != "" {
		t.Fatal(empty, e)
	}
	if v, e := call([]any{first, first}); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	for _, bad := range []struct {
		field string
		value any
	}{
		{"unknown", true}, {"uid", "a\tb"}, {"uid", "a\nb"}, {"formatted_name", " \t"}, {"formatted_name", "a\rb"},
		{"name", al.Inputs{"family": "fixture"}}, {"name", "name"},
		{"emails", []any{al.Inputs{"value": "bad", "types": []any{}}}},
		{"emails", []any{al.Inputs{"value": "a@fixture.invalid", "types": []any{"work", "work"}}}},
		{"emails", []any{al.Inputs{"value": "a@fixture.invalid", "types": []any{"home;VALUE=uri"}}}},
		{"phones", []any{al.Inputs{"value": "https://fixture.invalid", "types": []any{}, "kind": "tel_uri"}}},
		{"phones", []any{al.Inputs{"value": "tel:00;ext=1", "types": []any{}, "kind": "tel_uri"}}},
		{"phones", []any{al.Inputs{"value": "00", "types": []any{}, "kind": "unknown"}}},
	} {
		card := makeContact("fixture", "Demo")
		card[bad.field] = bad.value
		if v, e := call([]any{card}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e, bad.field)
		}
	}
	for _, tc := range []struct {
		n    int
		name string
	}{
		{1, strings.Repeat("\\", 4096)},
		{40, strings.Repeat("x", 8000)},
		{24, strings.Repeat("&", 8000)},
	} {
		cards := make([]any, tc.n)
		for j := range cards {
			cards[j] = makeContact(fmt.Sprintf("fixture-%d", j), tc.name)
		}
		if v, e := call(cards); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
}
