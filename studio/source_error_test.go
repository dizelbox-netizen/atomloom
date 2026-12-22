package studio

import (
	"strings"
	"testing"
	"unicode/utf16"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSourceErrorsSelectOnlyStructuredTokens(t *testing.T) {
	formula := `{"outputs":{"hint":{"value":"🧪 \"text\""}},"steps":[{"id":"count","with":{"other":{"value":{"text":"not target"}},"t\u0065xt":{"ref":"inputs.n"}}}]}`
	sample := `{"extra":{"n":"private"},"caption":"🧪","n":"bad"}`
	for _, tc := range []struct{ name, doc, inputs, stage, node, editor, want string }{
		{"compile-argument", formula, "", "compile", "count.with.text", "formula", `"t\u0065xt"`},
		{"compile-step", formula, "", "compile", "count.with.missing", "formula", `"count"`},
		{"unknown-step", formula, "", "compile", "absent.with.text", "formula", ""},
		{"duplicate-step", `{"steps":[{"id":"count"},{"id":"count"}]}`, "", "compile", "count", "formula", ""},
		{"input-key", "", sample, "inputs", "inputs.n", "inputs", `"n"`},
		{"input-missing", "", sample, "inputs", "inputs.absent", "inputs", ""},
		{"input-duplicate", "", `{"n":1,"n":2}`, "inputs", "inputs.n", "inputs", ""},
		{"parse-fallback", `{"steps":[`, "", "parse", "$", "formula", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			where := sourceLocation(tc.doc, tc.inputs, &al.Error{Code: al.Invalid, Stage: tc.stage, Node: tc.node}, tc.editor)
			if where["editor"] != tc.editor {
				t.Fatal(where)
			}
			if tc.want == "" {
				if len(where) != 1 {
					t.Fatal(where)
				}
				return
			}
			source := tc.doc
			if tc.editor == "inputs" {
				source = tc.inputs
			}
			text := utf16.Encode([]rune(source))
			a, ok := where["start"].(int)
			b, bOK := where["end"].(int)
			if !ok || !bOK || a < 0 || b <= a || b > len(text) {
				t.Fatal(where)
			}
			got := string(utf16.Decode(text[a:b]))
			if got != tc.want {
				t.Fatalf("%q != %q", got, tc.want)
			}
			if tc.name == "input-key" && a != len(utf16.Encode([]rune(sample[:strings.LastIndex(sample, `"n"`)]))) {
				t.Fatal("not direct input key")
			}
		})
	}
	if safeErrorField("/Users/private", 128) || !safeErrorField("count.with.text", 128) {
		t.Fatal("incorrect structured-field filter")
	}
}
