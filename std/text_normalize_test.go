package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTextNormalizeAtomsUseLiteralExactContracts(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"lower", al.Inputs{"text": " ЁЖ Σ ABC "}, " ёж σ abc ", ""},
		{"split_exact", al.Inputs{"text": ",адрес,,дом,", "separator": ","}, []any{"", "адрес", "", "дом", ""}, ""},
		{"split_exact", al.Inputs{"text": "", "separator": "—"}, []any{""}, ""},
		{"split_exact", al.Inputs{"text": "abc", "separator": ""}, nil, al.Invalid},
		{"split_exact", al.Inputs{"text": strings.Repeat(",", maxNormalizePositions), "separator": ","}, nil, al.Limit},
		{"regex_replace_literal", al.Inputs{"text": "линия-30; линия-19", "pattern": `[0-9]+`, "replacement": "$1"}, "линия-$1; линия-$1", ""},
		{"regex_replace_literal", al.Inputs{"text": "é", "pattern": "^", "replacement": "#"}, "#é", ""},
		{"regex_replace_literal", al.Inputs{"text": "abc", "pattern": "(", "replacement": "z"}, nil, al.Invalid},
		{"regex_replace_literal", al.Inputs{"text": "aa", "pattern": "a", "replacement": strings.Repeat("z", maxNormalizeText/2+1)}, nil, al.Limit},
		{"regex_replace_literal", al.Inputs{"text": strings.Repeat("a", maxNormalizePositions+1), "pattern": "a", "replacement": ""}, nil, al.Limit},
	} {
		got, e := c.Invoke(context.Background(), "text."+tc.name+"@1.0.0", tc.in, al.Limits{})
		if !reflect.DeepEqual(got, tc.want) || (tc.code == "" && e != nil) || (tc.code != "" && !al.Is(e, tc.code)) {
			t.Fatalf("%s got %#v %v (want %#v %v)", tc.name, got, e, tc.want, tc.code)
		}
	}
}
