package std_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestINILiteralClosedBehavior(t *testing.T) {
	const decode = "ini.decode_literal@1.0.0"
	const encode = "ini.encode_literal@1.0.0"
	s := std.Registry().Snapshot()
	var roster []string
	for _, spec := range s.Catalog() {
		if strings.HasPrefix(spec.Name, "ini.") {
			roster = append(roster, spec.Name+"@"+spec.Version)
		}
	}
	if !reflect.DeepEqual(roster, []string{decode, encode}) {
		t.Fatalf("review INI behavior ledger: %v", roster)
	}
	c := al.Compiler{Atoms: s}
	ctx := context.Background()
	row := func(section, key, value string) al.Inputs {
		return al.Inputs{"section": section, "key": key, "value": value}
	}
	want := []any{row("Display", "Code", "00042"), row("Display", "Empty", ""), row("Display", "Label", "Дом # literal = 100%"), row("display", "line", "a\tb")}
	input := "  # Comment\r\n[Display] \r\nCode  = \t00042 \r\nEmpty=\r\nLabel=Дом # literal = 100%\r\n\r\n[display]\r\nline=a\tb"
	d, err := c.Invoke(ctx, decode, al.Inputs{"text": input}, al.Limits{})
	if err != nil || !reflect.DeepEqual(d, want) {
		t.Fatalf("decode: %v %v", d, err)
	}
	out, err := c.Invoke(ctx, encode, al.Inputs{"entries": want}, al.Limits{})
	if err != nil || out != "[Display]\nCode=00042\nEmpty=\nLabel=Дом # literal = 100%\n[display]\nline=a\tb\n" {
		t.Fatalf("encode: %v %v", out, err)
	}
	repeat, err := c.Invoke(ctx, decode, al.Inputs{"text": out}, al.Limits{})
	if err != nil || !reflect.DeepEqual(repeat, want) {
		t.Fatal("round trip changed logical data", err)
	}
	for _, test := range []struct {
		name  string
		input al.Inputs
		code  al.Code
	}{
		{decode, al.Inputs{"text": "[one]\na=hidden\na=y"}, al.Conflict},
		{decode, al.Inputs{"text": "[one]\na=x\n[one]\nb=y"}, al.Conflict},
		{decode, al.Inputs{"text": "[oNe]\na=x\n[DEFAULT]\nb=y"}, al.Invalid},
		{decode, al.Inputs{"text": "[one]\n[two]\nb=y"}, al.Invalid},
		{decode, al.Inputs{"text": "[one]\na=x\n  b=y"}, al.Invalid},
		{decode, al.Inputs{"text": "[one]\na=x\r"}, al.Invalid},
		{decode, al.Inputs{"text": "[one]\na=\u00a0x"}, al.Invalid},
		{decode, al.Inputs{"text": "[one]\na=" + strings.Repeat("x", 4097)}, al.Limit},
		{decode, al.Inputs{"text": strings.Repeat("\n", 128<<10+1)}, al.Limit},
		{encode, al.Inputs{"entries": []any{row("one", "a", "x"), row("one", "a", "y")}}, al.Conflict},
		{encode, al.Inputs{"entries": []any{row("one", "a", "x"), row("two", "a", "y"), row("one", "b", "z")}}, al.Conflict},
		{encode, al.Inputs{"entries": []any{row("one", "a", " x")}}, al.Invalid},
		{encode, al.Inputs{"entries": []any{row("one", "a", "x\ny")}}, al.Invalid},
		{encode, al.Inputs{"entries": []any{row("default", "a", "x")}}, al.Invalid},
	} {
		result, err := c.Invoke(ctx, test.name, test.input, al.Limits{})
		if !al.Is(err, test.code) || result != nil || strings.Contains(err.Error(), "hidden") {
			t.Errorf("expected redacted %s: %v %v", test.code, result, err)
		}
	}
	empty, err := c.Invoke(ctx, decode, al.Inputs{"text": " # literal\r\n"}, al.Limits{})
	if err != nil || !reflect.DeepEqual(empty, []any{}) {
		t.Fatal("empty profile", err)
	}
	encoded, err := c.Invoke(ctx, encode, al.Inputs{"entries": empty}, al.Limits{})
	if err != nil || encoded != "" {
		t.Fatal("empty inverse", err)
	}
}
