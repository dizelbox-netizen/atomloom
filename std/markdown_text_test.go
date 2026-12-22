package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPlainMarkdownAtoms(t *testing.T) {
	var r al.Registry
	if e := registerPlainMarkdown(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, text string, level int64) (any, error) {
		in := al.Inputs{"text": text}
		if op == "sections" {
			in["level"] = level
		}
		return c.Invoke(context.Background(), "markdown."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	h := func(line, lv int64, title string) al.Inputs {
		return al.Inputs{"line": line, "level": lv, "title": title}
	}
	b := func(start, end int64, info, text string) al.Inputs {
		return al.Inputs{"start_line": start, "end_line": end, "info": info, "text": text}
	}
	s := func(line, end int64, title, text string) al.Inputs {
		return al.Inputs{"line": line, "end_line": end, "title": title, "text": text}
	}
	const source = "preamble\r\n# A ###\r  ## child\r\n~~~ info\r\n# literal\r\n<script>raw</script>\r\n~~~\r\n# B\r\nend"
	const firstBody = "  ## child\n~~~ info\n# literal\n<script>raw</script>\n~~~\n"
	for _, tc := range []struct {
		op, text string
		level    int64
		want     []any
		code     al.Code
	}{
		{"headings", source, 0, []any{h(2, 1, "A"), h(3, 2, "child"), h(8, 1, "B")}, ""},
		{"code_blocks", source, 0, []any{b(4, 7, "info", "# literal\n<script>raw</script>\n")}, ""},
		{"sections", source, 1, []any{s(2, 7, "A", firstBody), s(8, 9, "B", "end")}, ""},
		{"sections", source + "\r\n", 1, []any{s(2, 7, "A", firstBody), s(8, 9, "B", "end\n")}, ""},
		{"sections", source, 2, []any{s(3, 7, "child", "~~~ info\n# literal\n<script>raw</script>\n~~~\n")}, ""},
		{"sections", "# A\n# B\n", 1, []any{s(1, 1, "A", ""), s(2, 2, "B", "")}, ""},
		{"headings", "#### Opening#\n## Tag# ##\n######\n    # indented\n###No\n> # quote\n", 0, []any{h(1, 4, "Opening#"), h(2, 2, "Tag#"), h(3, 6, "")}, ""},
		{"code_blocks", "```` go\n```\n# nope\n `````\r\n~~~\n~~~\n", 0, []any{b(1, 4, "go", "```\n# nope\n"), b(5, 6, "", "")}, ""},
		{"code_blocks", "```\n~~~\n", 0, nil, al.Invalid},
		{"headings", strings.Repeat("# h\n", plainMarkdownMaxStructures+1), 0, nil, al.Limit},
		{"headings", strings.Repeat("x\n", plainMarkdownMaxLines+1), 0, nil, al.Limit},
		{"headings", strings.Repeat("x", plainMarkdownInputBytes+1), 0, nil, al.Limit},
		{"code_blocks", "~~~\n" + strings.Repeat("<", plainMarkdownInputBytes-20) + "\n~~~\n", 0, nil, al.Limit},
		{"sections", "plain text", 7, nil, al.Invalid},
		{"sections", "plain text", 1, []any{}, ""},
	} {
		got, e := call(tc.op, tc.text, tc.level)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
}
