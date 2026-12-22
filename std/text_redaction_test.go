package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTextRedaction(t *testing.T) {
	var r al.Registry
	if err := registerTextRedaction(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs, w any, code al.Code) {
		t.Helper()
		got, e := c.Invoke(context.Background(), "text."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
		if code != "" {
			if got != nil || !al.Is(e, code) {
				t.Fatalf("%s: wanted %s, got %T (%v)", op, code, got, e)
			}
			return
		}
		if e != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("%s: wanted %v, got %v (%v)", op, w, got, e)
		}
	}
	span := func(a, b int64) al.Inputs { return al.Inputs{"start_byte": a, "end_byte": b} }
	find := func(text, needle string, w any, code al.Code) {
		t.Helper()
		call("find_literal_spans", al.Inputs{"text": text, "needle": needle}, w, code)
	}
	redact := func(text, marker string, spans []any, w any, code al.Code) {
		t.Helper()
		call("redact_spans", al.Inputs{"text": text, "marker": marker, "spans": spans}, w, code)
	}
	find("сыр / сыр", "сыр", []any{span(0, 6), span(9, 15)}, "")
	find("aaaaa", "aa", []any{span(0, 2), span(2, 4)}, "")
	find("É e\u0301", "é", []any{}, "")
	find("x", "", nil, al.Invalid)
	find("x", strings.Repeat("x", textRedactionMaxTerm+1), nil, al.Limit)
	find(strings.Repeat("x", textRedactionMaxText+1), "x", nil, al.Limit)
	find(strings.Repeat("a", textRedactionMaxSpans+1), "a", nil, al.Limit)
	redact("сыр / сыр", "[x]", []any{span(9, 15), span(0, 6)}, "[x] / [x]", "")
	redact("a🧪b", "Ω", []any{span(1, 5), span(0, 1)}, "ΩΩb", "")
	redact("abc", "", []any{span(1, 2)}, "ac", "")
	redact("plain", "!", []any{}, "plain", "")
	redact("🧪", "", []any{span(1, 4)}, nil, al.Invalid)
	redact("🧪", "", []any{span(0, 3)}, nil, al.Invalid)
	redact("x", "", []any{span(-1, 1)}, nil, al.Invalid)
	redact("x", "", []any{span(0, math.MaxInt64)}, nil, al.Invalid)
	redact("x", "", []any{span(0, 0)}, nil, al.Invalid)
	redact("x", "", []any{al.Inputs{"start_byte": int64(0), "end_byte": int64(1), "source": "x"}}, nil, al.Invalid)
	redact("abc", "", []any{span(0, 3), span(1, 2)}, nil, al.Conflict)
	redact("abc", "", []any{span(0, 2), span(0, 2)}, nil, al.Conflict)
	redact("a"+strings.Repeat("x", textRedactionMaxText-1), "xx", []any{span(0, 1)}, nil, al.Limit)
	redact("a", strings.Repeat("x", textRedactionMaxTerm+1), []any{}, nil, al.Limit)
	spans := make([]any, textRedactionMaxSpans+1)
	for i := range spans {
		spans[i] = span(0, 1)
	}
	redact("x", "", spans, nil, al.Limit)
	// The handler additionally rejects malformed UTF-8 if called below Invoke.
	if _, e := textFindLiteralSpans(al.Inputs{"text": string([]byte{255}), "needle": "x"}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e := textRedactSpans(al.Inputs{"text": "x", "marker": string([]byte{255}), "spans": []any{}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
}
