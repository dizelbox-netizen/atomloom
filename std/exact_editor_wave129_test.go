package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestEditorWave129Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	input := read("../examples/editor-wave129/input.json")
	want := read("../examples/editor-wave129/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"decode_frames", w129FrameDecode, []string{"wire"}},
		{"encode_frames", w129FrameEncode, []string{"bodies"}},
		{"positions", w129Position, []string{"text", "encoding", "positions"}},
		{"offsets", w129Offset, []string{"text", "encoding", "offsets"}},
		{"changes", w129Changes, []string{"text", "base_sha256", "encoding", "version", "updates"}},
		{"edits", w129Edits, []string{"text", "base_sha256", "encoding", "edits"}},
		{"decode_tokens", w129TokenDecode, []string{"text", "encoding", "legend", "data"}},
		{"encode_tokens", w129TokenEncode, []string{"text", "encoding", "legend", "tokens"}},
		{"delta", w129TokenDelta, []string{"text", "encoding", "legend", "data", "base_sha256", "edits"}},
		{"symbols", w129Symbols, []string{"text", "encoding", "symbols", "cursor"}},
		{"diagnostics", w129Diagnostics, []string{"text", "base_sha256", "encoding", "edits", "diagnostics"}},
	} {
		t.Run(q.name, func(t *testing.T) {
			i := al.Inputs{}
			for _, k := range q.keys {
				i[k] = input[q.name+"_"+k]
			}
			before, _ := json.Marshal(i)
			got, e := q.fn(t.Context(), i)
			if e != nil {
				t.Fatal(e)
			}
			x, _ := json.Marshal(got)
			y, _ := json.Marshal(want[q.name])
			if !bytes.Equal(x, y) {
				t.Fatalf("got %s want %s", x, y)
			}
			after, _ := json.Marshal(i)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := q.fn(ctx, i); v != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled %v %v", v, e)
			}
		})
	}
}
func TestEditorWave129Refusals(t *testing.T) {
	for _, q := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{w129FrameDecode, "{\"wire\":\"Content-Length: 02\\r\\n\\r\\n{}\"}", al.Invalid},
		{w129FrameDecode, "{\"wire\":\"Content-Length: 2\\r\\n\\r\\n{\"}", al.Invalid},
		{w129FrameDecode, "{\"wire\":\"Content-Length: 2\\r\\nContent-Type: x\\r\\n\\r\\n{}\"}", al.Invalid},
		{w129FrameEncode, "{\"bodies\":[\"{\\\"x\\\":1,\\\"x\\\":2}\"]}", al.Invalid},
		{w129FrameEncode, "{\"bodies\":[\"{\\\"x\\\":\\\"\\\\ud800\\\"}\"]}", al.Invalid},
		{w129FrameEncode, "{\"bodies\":[\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\",\"{}\"]}", al.Limit},
		{w129Position, "{\"text\":\"😀\",\"encoding\":\"utf16\",\"positions\":[{\"line\":0,\"character\":1}]}", al.Invalid},
		{w129Position, "{\"text\":\"a\\rb\",\"encoding\":\"utf8\",\"positions\":[]}", al.Invalid},
		{w129Offset, "{\"text\":\"a\\r\\nb\",\"encoding\":\"utf16\",\"offsets\":[2]}", al.Invalid},
		{w129Offset, "{\"text\":\"β\",\"encoding\":\"utf8\",\"offsets\":[1]}", al.Invalid},
		{w129Changes, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"0000000000000000000000000000000000000000000000000000000000000000\",\"encoding\":\"utf16\",\"version\":7,\"updates\":[{\"version\":8,\"changes\":[{\"range\":{\"start\":{\"line\":0,\"character\":1},\"end\":{\"line\":0,\"character\":3}},\"text\":\"Ω\",\"range_length\":2},{\"range\":{\"start\":{\"line\":0,\"character\":2},\"end\":{\"line\":0,\"character\":2}},\"text\":\"!\"}]},{\"version\":10,\"changes\":[{\"range\":{\"start\":{\"line\":1,\"character\":0},\"end\":{\"line\":1,\"character\":2}},\"text\":\"z\"}]}]}", al.Conflict},
		{w129Changes, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc\",\"encoding\":\"utf16\",\"version\":7,\"updates\":[{\"version\":7,\"changes\":[{\"text\":\"new\"}]}]}", al.Conflict},
		{w129Changes, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc\",\"encoding\":\"utf16\",\"version\":7,\"updates\":[{\"version\":8,\"changes\":[{\"range\":{\"start\":{\"line\":0,\"character\":1},\"end\":{\"line\":0,\"character\":3}},\"text\":\"Ω\",\"range_length\":1}]}]}", al.Conflict},
		{w129Edits, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc\",\"encoding\":\"utf16\",\"edits\":[{\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":0}},\"text\":\"!\"},{\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":0}},\"text\":\"!\"}]}", al.Conflict},
		{w129Edits, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc\",\"encoding\":\"utf16\",\"edits\":[{\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":3}},\"text\":\"X\"},{\"range\":{\"start\":{\"line\":0,\"character\":1},\"end\":{\"line\":0,\"character\":3}},\"text\":\"Q\"}]}", al.Conflict},
		{w129Edits, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc\",\"encoding\":\"utf16\",\"edits\":[{\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":0}},\"text\":\"\\r\"}]}", al.Invalid},
		{w129TokenDecode, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,0,1,0]}", al.Invalid},
		{w129TokenDecode, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,0,2,0,4]}", al.Invalid},
		{w129TokenDecode, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,0,2,0,1,0,1,1,0,0]}", al.Conflict},
		{w129TokenDecode, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,2,1,0,0]}", al.Invalid},
		{w129TokenEncode, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"tokens\":[{\"line\":1,\"character\":2,\"length\":2,\"type\":0,\"modifiers\":3},{\"line\":1,\"character\":0,\"length\":1,\"type\":0,\"modifiers\":2},{\"line\":0,\"character\":2,\"length\":2,\"type\":1,\"modifiers\":0},{\"line\":0,\"character\":0,\"length\":2,\"type\":0,\"modifiers\":1}]}", al.Conflict},
		{w129TokenDelta, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,0,2,0,1,0,2,2,1,0,1,0,1,0,2,0,2,2,0,3],\"base_sha256\":\"0000000000000000000000000000000000000000000000000000000000000000\",\"edits\":[{\"start\":19,\"delete_count\":1,\"data\":[1]},{\"start\":3,\"delete_count\":1,\"data\":[1]}]}", al.Conflict},
		{w129TokenDelta, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,0,2,0,1,0,2,2,1,0,1,0,1,0,2,0,2,2,0,3],\"base_sha256\":\"ef9bb557abe9b766778fbbd2ffe0771904da861a9844d09faee6dc822315405c\",\"edits\":[{\"start\":0,\"delete_count\":1,\"data\":[]}]}", al.Invalid},
		{w129TokenDelta, "{\"text\":\"ab😀c\\nx yz\",\"encoding\":\"utf16\",\"legend\":{\"types\":[\"word\",\"symbol\"],\"modifiers\":[\"decl\",\"local\"]},\"data\":[0,0,2,0,1,0,2,2,1,0,1,0,1,0,2,0,2,2,0,3],\"base_sha256\":\"ef9bb557abe9b766778fbbd2ffe0771904da861a9844d09faee6dc822315405c\",\"edits\":[{\"start\":0,\"delete_count\":1,\"data\":[0]},{\"start\":0,\"delete_count\":1,\"data\":[0]}]}", al.Conflict},
		{w129Symbols, "{\"text\":\"root:\\n  a\\n  b\\n\",\"encoding\":\"utf16\",\"symbols\":[{\"name\":\"root\",\"parent\":0,\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":3,\"character\":0}},\"selection_range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":4}}}],\"cursor\":{\"line\":2,\"character\":2}}", al.Invalid},
		{w129Diagnostics, "{\"text\":\"A😀\\r\\nβx\\nend\",\"base_sha256\":\"449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc\",\"encoding\":\"utf16\",\"edits\":[{\"range\":{\"start\":{\"line\":1,\"character\":0},\"end\":{\"line\":1,\"character\":1}},\"text\":\"γγ\"},{\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":0}},\"text\":\"!\"}],\"diagnostics\":[{\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":0}}}]}", al.Invalid},
	} {
		v, e := al.Decode([]byte(q.raw))
		if e != nil {
			t.Fatal(e)
		}
		i := v.(al.Inputs)
		before, _ := json.Marshal(i)
		got, e := q.fn(t.Context(), i)
		if got != nil || !al.Is(e, q.code) {
			t.Fatalf("got %v %v want %s input %s", got, e, q.code, q.raw)
		}
		after, _ := json.Marshal(i)
		if !bytes.Equal(before, after) {
			t.Fatal("mutation on refusal")
		}
	}
}

func TestEditorWave129LexicalMixedBodyRefusals(t *testing.T) {
	wide := "[" + strings.Repeat("0,", 4095) + "0]"
	// Both use reverse JSON insertion order. Renaming the two keys changes
	// which invalidity occurs first under lexical traversal.
	for _, q := range []struct {
		body string
		code al.Code
	}{
		{`{"b":` + wide + `,"a":"\ufffd"}`, al.Invalid},
		{`{"b":"\ufffd","a":` + wide + `}`, al.Limit},
	} {
		wire := "Content-Length: " + strconv.Itoa(len(q.body)) + "\r\n\r\n" + q.body
		for j := 0; j < 50; j++ {
			if got, e := w129FrameEncode(t.Context(), al.Inputs{"bodies": []any{q.body}}); got != nil || !al.Is(e, q.code) {
				t.Fatalf("encode repeat %d: %v %v want %s", j, got, e, q.code)
			}
			if got, e := w129FrameDecode(t.Context(), al.Inputs{"wire": wire}); got != nil || !al.Is(e, q.code) {
				t.Fatalf("decode repeat %d: %v %v want %s", j, got, e, q.code)
			}
		}
	}
}
