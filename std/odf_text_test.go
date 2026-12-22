package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestODFDirectTextParagraphs(t *testing.T) {
	r := new(al.Registry)
	if e := registerODFText(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(raw string) (any, error) {
		return c.Invoke(context.Background(), "odf.direct_text_paragraphs@1.0.0", al.Inputs{"text": raw}, al.Limits{})
	}
	wrap := func(body string) string {
		return `<o:document-content o:version="1.3" xmlns:o="` + odfOffice + `" xmlns:t="` + odfText + `"><o:body><o:text>` + body + `</o:text></o:body></o:document-content>`
	}
	raw := wrap("<t:p> \t А  <t:span> Б\n </t:span><t:s t:c=\"2\"/><t:tab/><t:line-break/><t:span> В  </t:span>  </t:p><t:p/><t:p>  <t:s/> end<t:s t:c=\"2\"/>  </t:p>")
	expected := []any{al.Inputs{"index": int64(0), "text": "А Б   \t\n В"}, al.Inputs{"index": int64(1), "text": ""}, al.Inputs{"index": int64(2), "text": "  end  "}}
	if v, e := call(raw); e != nil || !reflect.DeepEqual(v, expected) {
		t.Fatalf("got %v / %v", v, e)
	}
	for _, bad := range []string{
		wrap(`<t:p>safe</t:p><t:p><t:a>link</t:a></t:p>`), wrap(`<t:p/><t:h>heading</t:h>`), wrap(`<t:p><t:s t:c="0"/></t:p>`),
		wrap(`<t:p><t:tab> </t:tab></t:p>`), wrap(`<t:p t:style-name="plain" t:style-name="dup"/>`),
		wrap(`<t:p><t:sequence/></t:p>`), wrap(`<t:p/><t:sequence-decls/>`),
		wrap(`<t:p/><table xmlns="urn:other"/>`), `<!DOCTYPE note>` + wrap(""),
		strings.Replace(wrap("<t:p/>"), "<o:body>", "<o:scripts><t:p/></o:scripts><o:body>", 1),
		strings.Replace(wrap("<t:p/>"), "<o:body>", `<o:font-face-decls xmlns:s="`+odfStyle+`"><s:font-face s:name="Font" href="local"/></o:font-face-decls><o:body>`, 1),
	} {
		if v, e := call(bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("wanted invalid: %v / %v", v, e)
		}
	}
	for _, bad := range []string{wrap(strings.Repeat("<t:p/>", 2049)), wrap(`<t:p><t:s t:c="16385"/></t:p>`)} {
		if v, e := call(bad); v != nil || !al.Is(e, al.Limit) {
			t.Fatalf("wanted limit: %v / %v", v, e)
		}
	}
}
