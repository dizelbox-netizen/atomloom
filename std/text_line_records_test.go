package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestTextLineRecordsExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(s string) (any, error) {
		return c.Invoke(context.Background(), "text.line_records_exact@1.0.0", al.Inputs{"text": s}, al.Limits{})
	}
	row := func(text, end string, offset int64) al.Inputs {
		return al.Inputs{"text": text, "ending": end, "byte_offset": offset}
	}
	for _, tc := range []struct {
		input string
		want  []any
	}{
		{"", []any{}}, {"\r\n", []any{row("", "\r\n", 0)}},
		{"Я\r\n\r猫\n🤍", []any{row("Я", "\r\n", 0), row("", "\r", 4), row("猫", "\n", 5), row("🤍", "", 9)}},
		{"a\u2028b\n", []any{row("a\u2028b", "\n", 0)}},
	} {
		v, e := call(tc.input)
		if e != nil || !reflect.DeepEqual(v, tc.want) {
			t.Fatal(v, e)
		}
		var rebuilt strings.Builder
		for _, raw := range v.([]any) {
			r := raw.(al.Inputs)
			rebuilt.WriteString(r["text"].(string))
			rebuilt.WriteString(r["ending"].(string))
		}
		if rebuilt.String() != tc.input {
			t.Fatal("not lossless")
		}
	}
	for _, large := range []string{strings.Repeat("x", lineRecordSourceLimit+1), strings.Repeat("\n", lineRecordCountLimit+1)} {
		if v, e := call(large); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
}
