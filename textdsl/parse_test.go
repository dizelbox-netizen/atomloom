package textdsl

import (
	"context"
	"errors"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"strings"
	"testing"
)

func TestParseParity(t *testing.T) {
	f, e := Parse([]byte("loom 1; # comment\nformula sample;\ninput title: string;\nlet trimmed = text.trim@1.0.0(text = $inputs.title);\noutput answer = $steps.trimmed;\noutput number = 9007199254740993;\noutput nested = {\"tags\":[\"#;\",null,true]};"))
	if e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	o, e := p.Run(context.Background(), al.Inputs{"title": " example  "})
	if e != nil || o["answer"] != "example" || o["number"] != int64(9007199254740993) {
		t.Fatal(o, e)
	}
}
func TestRejectMalformed(t *testing.T) {
	for _, src := range []string{
		"loom 2; formula f; output x=1;",
		"loom 1; formula f; input x: ANY; output a=1;",
		"loom 1; formula f; output a=1; output a=2;",
		"loom 1; formula f; let a=text.trim@1.0.0(text=\"x\",); output y=1;",
		"loom 1; formula f; output a={\"k\":1,\"k\":2};",
		"loom 1; formula f; output a=$steps.a.field;",
		"loom 1; formula f; output a=1e1;",
		"loom 1; formula f; output a=01;",
		"loom 1; formula f;",
	} {
		_, e := Parse([]byte(src))
		var detail *al.Error
		if !errors.As(e, &detail) || !strings.HasPrefix(detail.Node, "line ") {
			t.Fatal(src, e)
		}
	}
	if _, e := Parse([]byte(strings.Repeat("a", (1<<20)+1))); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}

func TestEncodingBoundaries(t *testing.T) {
	_, e := Parse([]byte("loom 1; formula f; output a=1; # bad \xff"))
	if !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	_, e = Parse([]byte("loom 1; formula f; output a=\"" + strings.Repeat("<", 200000) + "\";"))
	if !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
