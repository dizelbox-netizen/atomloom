package std

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const jsonSeqAtom = "jsonseq.decode@1.0.0"

func frameJSONSeq(s string) string { return "\x1e" + s + "\n" }

func TestJSONSeqFramingAndTypes(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(jsonSeqAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Array || !reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String}) {
		t.Fatal("unexpected JSON sequence contract")
	}
	object := "{\n \"source\": \"учебный\\u001eархив\",\n \"reading\": 9223372036854775807\r\n}\r"
	text := frameJSONSeq(object) + frameJSONSeq(" [-9223372036854775808,0] ") +
		frameJSONSeq("true") + frameJSONSeq("false") + frameJSONSeq("null") +
		frameJSONSeq(`"pair-\uD83D\uDE00-isolated-\uDEAD"`) + frameJSONSeq("\t{}\r\n")
	want := []any{al.Inputs{"source": "учебный\x1eархив", "reading": int64(9223372036854775807)},
		[]any{int64(-9223372036854775808), int64(0)}, true, false, nil, "pair-😀-isolated-�", al.Inputs{}}
	for _, tc := range []struct {
		text string
		want []any
	}{{text, want}, {"", []any{}}} {
		got, err := c.Invoke(context.Background(), jsonSeqAtom, al.Inputs{"text": tc.text}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v / %v want %#v", got, err, tc.want)
		}
	}
}

func TestJSONSeqAtomicRefusal(t *testing.T) {
	first := frameJSONSeq(`{"marker":"no-echo-jsonseq"}`)
	cases := []string{
		" ", "\n", "\xef\xbb\xbf" + frameJSONSeq("null"), " " + frameJSONSeq("[]"), "{}\n", "{}\n{}\n",
		first + "\x1e", first + "\x1e\n", first + "\x1e \n", first + "\x1e" + frameJSONSeq("1"),
		first + "\x1e12", first + "\x1e12 ", first + "\x1etrue", first + "\x1efalse\t", first + "\x1enull",
		first + "\x1e{}", first + "\x1e[]", first + "\x1e\"x\"", first + "\x1e{}\n ",
		first + frameJSONSeq("tru"), first + frameJSONSeq("12e"), first + frameJSONSeq("truefalse"),
		first + frameJSONSeq("{}\n23"), first + frameJSONSeq("{"), first + frameJSONSeq("[]\v"),
		first + frameJSONSeq(`{"a":[{"x":0,"\u0078":1}]}`), first + frameJSONSeq("9223372036854775808"),
		first + frameJSONSeq("-9223372036854775809"), first + frameJSONSeq("1.0"), first + frameJSONSeq("1e2"),
		first + frameJSONSeq("\"\xff\""), first + frameJSONSeq("\"a\x1eb\""), first + frameJSONSeq("\xef\xbb\xbf{}"),
	}
	for i, text := range cases {
		got, err := decodeJSONSeq(al.Inputs{"text": text})
		if got != nil || !al.Is(err, al.Invalid) || strings.Contains(err.Error(), "no-echo-jsonseq") {
			t.Errorf("case %d unexpectedly returned %#v / %v", i, got, err)
		}
	}
}

func TestJSONSeqBounds(t *testing.T) {
	spaces := func(n int) string { return frameJSONSeq(strings.Repeat(" ", n-1) + "0") }
	deep := func(n int) string { return frameJSONSeq(strings.Repeat("[", n) + "0" + strings.Repeat("]", n)) }
	arr := func(n int) string { return frameJSONSeq("[" + strings.Repeat("0,", n-1) + "0]") }
	output := func(padding int) string {
		// Array punctuation is 7 bytes; escaped '&' grows to 6 bytes.
		return frameJSONSeq("\""+strings.Repeat("&", 44000)+"\"") +
			frameJSONSeq("\""+strings.Repeat("&", (jsonSeqMaxOutput-7)/6-44000)+
				strings.Repeat("x", (jsonSeqMaxOutput-7)%6+padding)+"\"")
	}
	inputBoundary := strings.Repeat(spaces(jsonSeqMaxRecord), 3) + spaces(jsonSeqMaxRecord-8)
	bounds := []struct{ name, yes, no string }{
		{"input", inputBoundary, strings.Repeat(spaces(jsonSeqMaxRecord), 3) + spaces(jsonSeqMaxRecord-7)},
		{"frame", spaces(jsonSeqMaxRecord), spaces(jsonSeqMaxRecord + 1)},
		{"count", strings.Repeat(frameJSONSeq("0"), jsonSeqMaxItems), strings.Repeat(frameJSONSeq("0"), jsonSeqMaxItems+1)},
		{"depth", deep(jsonIntakeMaxDepth - 2), deep(jsonIntakeMaxDepth - 1)},
		{"nodes", arr(16000) + arr(jsonIntakeMaxNodes-16002), arr(16000) + arr(jsonIntakeMaxNodes-16001)},
		{"output", output(0), output(1)},
	}
	if len(inputBoundary) != jsonSeqMaxInput {
		t.Fatal("broken input boundary fixture")
	}
	for _, tc := range bounds {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := decodeJSONSeq(al.Inputs{"text": tc.yes})
			if err != nil || ok == nil {
				t.Fatalf("boundary refused: %v", err)
			}
			if tc.name == "output" {
				raw, err := json.Marshal(ok)
				if err != nil || len(raw) != jsonSeqMaxOutput {
					t.Fatalf("wrong encoded bytes: %d / %v", len(raw), err)
				}
			}
			if tc.name == "depth" {
				c := al.Compiler{Atoms: Registry().Snapshot()}
				invoke := func(text string) (any, error) {
					return c.Invoke(context.Background(), jsonSeqAtom, al.Inputs{"text": text}, al.Limits{})
				}
				if actual, err := invoke(tc.yes); err != nil || !reflect.DeepEqual(actual, ok) {
					t.Fatalf("depth boundary failed through the compiled plan: %v", err)
				}
				if actual, err := invoke(tc.no); !al.Is(err, al.Limit) || actual != nil {
					t.Fatalf("one over depth through the compiled plan: nil=%v error=%v", actual == nil, err)
				}
			}
			bad, err := decodeJSONSeq(al.Inputs{"text": tc.no})
			if bad != nil || !al.Is(err, al.Limit) {
				t.Fatalf("one over: nil=%v error=%v", bad == nil, err)
			}
		})
	}
}
