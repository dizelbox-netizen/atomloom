package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestWordMLDirectBodyParagraphs(t *testing.T) {
	r := new(al.Registry)
	if e := registerWordML(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(text string) (any, error) {
		return c.Invoke(context.Background(), "wordml.direct_body_paragraphs@1.0.0", al.Inputs{"text": text}, al.Limits{})
	}
	wrap := func(body string) string {
		return `<w:document xmlns:w="` + wordMLNS + `"><w:body>` + body + `</w:body></w:document>`
	}
	sample := `<?xml version="1.0" encoding="UTF-8"?>` + wrap(`<w:p><w:r><w:t xml:space="preserve"> Отчёт &amp; </w:t><w:tab/><w:t>готов</w:t><w:br/><w:t>строка</w:t><w:cr/></w:r></w:p><w:p/><w:p><w:r><w:t>tail</w:t></w:r></w:p>`)
	want := []any{al.Inputs{"index": int64(0), "text": " Отчёт & \tготов\nстрока\n"}, al.Inputs{"index": int64(1), "text": ""}, al.Inputs{"index": int64(2), "text": "tail"}}
	if v, e := call(sample); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatalf("unexpected %v / %v", v, e)
	}
	for _, s := range []string{
		wrap(`<w:p/><w:tbl/>`), wrap(`<w:p><w:ins><w:r><w:t>new</w:t></w:r></w:ins></w:p>`),
		wrap(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`), wrap(`<w:p><w:r><w:t xml:space="preserve" xml:space="default">dup</w:t></w:r></w:p>`),
		wrap(`<w:p><w:r><w:t><text xmlns="urn:foreign">foreign</text></w:t></w:r></w:p>`),
		wrap(`<w:sectPr/><w:p/>`), wrap(`<w:sectPr/><w:sectPr/>`),
		wrap(`<w:p><w:pPr>hidden</w:pPr><w:r/></w:p>`),
		wrap(`<w:p><w:pPr><w:rPr><w:t>hidden</w:t></w:rPr></w:pPr></w:p>`),
		wrap(`<w:p><w:pPr><w:pPrChange/></w:pPr></w:p>`),
		wrap(`<w:p><w:r/><w:pPr/></w:p>`), wrap(`<w:p><w:r><w:t>x</w:t><w:rPr/></w:r></w:p>`),
		wrap(`<w:sectPr><w:headerReference/></w:sectPr>`),
		wrap(`<w:sectPr><w:pgSz w:w="10" w:h="20" w:unknown="1"/></w:sectPr>`),
		wrap(`<w:sectPr><w:type w:val="nextPage"><w:t>hidden</w:t></w:type></w:sectPr>`),
		wrap(`<w:p/>trailing data`), wrap(`<w:p><w:r><w:t>&unknown;</w:t></w:r></w:p>`),
		`<!DOCTYPE x>` + wrap(""), wrap("") + wrap(""), wrap(`<w:p>`),
	} {
		if v, e := call(s); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("wanted refusal: %v / %v", v, e)
		}
	}
	for _, s := range []string{wrap(strings.Repeat("<w:p/>", 2049)), wrap(`<w:p><w:r><w:t>` + strings.Repeat("a", (16<<10)+1) + `</w:t></w:r></w:p>`)} {
		if v, e := call(s); v != nil || !al.Is(e, al.Limit) {
			t.Fatalf("wanted limit: %v / %v", v, e)
		}
	}
}
