package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func writeTextSource(t *testing.T, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "formula.loom")
	if e := os.WriteFile(path, []byte(source), 0600); e != nil {
		t.Fatal(e)
	}
	return path
}

func TestTextCLI(t *testing.T) {
	ctx := context.Background()
	dir := "../../examples/civil-sla"
	source := filepath.Join(dir, "flow.loom")
	var canonical, errorsOut, output, expected bytes.Buffer
	if execute(ctx, []string{"compile-text", source}, &canonical, &errorsOut) != 0 {
		t.Fatal(errorsOut.String())
	}
	if _, e := al.Parse(canonical.Bytes()); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "canonical.json")
	if e := os.WriteFile(path, canonical.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	input := filepath.Join(dir, "input.json")
	if execute(ctx, []string{"run-text", source, "--input", input}, &output, &errorsOut) != 0 ||
		execute(ctx, []string{"run", path, "--input", input}, &expected, &errorsOut) != 0 {
		t.Fatal(errorsOut.String())
	}
	if !bytes.Equal(output.Bytes(), expected.Bytes()) {
		t.Fatalf("output %s != %s", output.Bytes(), expected.Bytes())
	}
	source = writeTextSource(t, `loom 1; formula exact; output n = 9223372036854775807;`)
	output.Reset()
	if execute(ctx, []string{"run-text", source}, &output, &errorsOut) != 0 || output.String() != "{\"n\":9223372036854775807}\n" {
		t.Fatalf("%s %s", output.String(), errorsOut.String())
	}
}

func TestTextCLIDeniesEffect(t *testing.T) {
	r := new(al.Registry)
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.String, Effect: al.Read, Capabilities: []string{"fixture.read"}}, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("effect executed"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	s := writeTextSource(t, `loom 1; formula denied; let x = fixture.read@1.0.0(); output y = $steps.x;`)
	for _, cmd := range []string{"compile-text", "run-text"} {
		if _, e := textCommand(context.Background(), r.Snapshot(), []string{cmd, s}); !al.Is(e, al.Denied) {
			t.Fatalf("%s: %v", cmd, e)
		}
	}
}
