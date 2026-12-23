#!/bin/sh
# Exercise the public API from a standalone Go module; no network is needed.
set -eu

atomloom_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d /tmp/atomloom-go-sdk.XXXXXXXX)
trap 'rm -rf -- "$scratch"' EXIT
trap 'exit 1' HUP INT TERM
cd -- "$scratch"

export GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
# Do not inherit build flags that could select an overlay or a different module.
export GOFLAGS=
go_bin=${GO:-go}
"$go_bin" mod init example.org/atomloom-sdk-smoke
"$go_bin" mod edit -require=github.com/dizelbox-netizen/atomloom@v0.0.0 \
    "-replace=github.com/dizelbox-netizen/atomloom=$atomloom_dir"

cat > consumer.loom <<'LOOM'
loom 1;
formula consumer_inventory_label;
input text: string;
let trim = consumer.trim@1.0.0(text = $inputs.text);
let label = text.concat@1.0.0(left = "SKU: ", right = $steps.trim);
output result = $steps.label;
LOOM

cat > main.go <<'GO'
package main

import (
	"context"
	"encoding/json"
	"os"
	"fmt"
	"log"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func main() {
	var registry al.Registry
	if err := registry.Register(al.Func{
		Descriptor: al.Spec{
			Name: "consumer.trim", Version: "1.0.0",
			Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure,
		},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			text, ok := in["text"].(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			return strings.TrimSpace(text), nil
		},
	}); err != nil {
		log.Fatal(err)
	}

	formula, err := al.Parse([]byte(`{
		"schema":1,"name":"consumer_smoke","inputs":{"text":"string"},
		"steps":[{"id":"trim","use":"consumer.trim@1.0.0","with":{"text":{"ref":"inputs.text"}}}],
		"outputs":{"result":{"ref":"steps.trim"}}
	}`))
	if err != nil {
		log.Fatal(err)
	}
	plan, err := al.Compile(registry.Snapshot(), formula)
	if err != nil {
		log.Fatal(err)
	}
	for _, tc := range []struct{ in, want string }{{"  Oslo ", "Oslo"}, {"  ", ""}} {
		out, err := plan.Execute(context.Background(), al.Inputs{"text": tc.in}, al.Limits{Steps: 8, Bytes: 4096})
		if err != nil {
			log.Fatal(err)
		}
		actual, ok := out["result"].(string)
		if len(out) != 1 || !ok || actual != tc.want {
			log.Fatalf("input %q: got %#v, want result %q", tc.in, out, tc.want)
		}
	}
	fmt.Println("Go SDK smoke: 2/2 external consumer cases passed")
	authored()
}
func require(ok bool, message string) {
	if !ok {
		log.Fatal(message)
	}
}

func authored() {
	src, err := os.ReadFile("consumer.loom")
	require(err == nil, "authored fixture unavailable")
	formula, err := textdsl.Parse(src)
	require(err == nil, "authored fixture malformed")
	portable, err := json.Marshal(formula)
	require(err == nil, "portable serialization failed")
	stock := std.Registry()
	_, err = al.Compile(stock.Snapshot(), formula)
	require(al.Is(err, al.Version), "stock unexpectedly compiled the extension")

	registry := stock.Fork()
	pureCalls, readCalls := 0, 0
	custom := al.Func{
		Descriptor: al.Spec{Name: "consumer.trim", Version: "1.0.0", Inputs: al.Ports{"text": al.String},
			Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			pureCalls++
			return strings.TrimSpace(in["text"].(string)), nil
		},
	}
	require(registry.Register(custom) == nil, "custom atom registration failed")
	shadow := custom
	shadow.Apply = func(context.Context, al.Inputs) (any, error) { return "wrong handler", nil }
	require(al.Is(registry.Register(shadow), al.Conflict), "duplicate atom did not refuse")
	require(registry.Register(al.Func{
		Descriptor: al.Spec{Name: "consumer.read", Version: "1.0.0", Inputs: al.Ports{"text": al.String},
			Output: al.String, Effect: al.Read, Capabilities: []string{"fixture.local"}},
		Apply: func(context.Context, al.Inputs) (any, error) { readCalls++; return "", nil },
	}) == nil, "Read sentinel registration failed")

	snapshot := registry.Snapshot()
	compiler := al.Compiler{Atoms: snapshot}
	parseVariant := func(key string) al.Formula {
		f, e := textdsl.Parse([]byte(strings.Replace(string(src), "consumer.trim@1.0.0", key, 1)))
		require(e == nil, "negative authored fixture malformed")
		return f
	}
	require(al.Is(compiler.Validate(parseVariant("consumer.trim@2.0.0")), al.Version), "wrong version did not refuse")
	readFormula := parseVariant("consumer.read@1.0.0")
	require(al.Is(compiler.Validate(readFormula), al.Denied), "default compiler admitted Read")
	// Compile with the explicit effect policy only to inspect the pure gate;
	// never execute the Read plan.
	effectCompiler := al.Compiler{Atoms: snapshot, Allow: map[al.Effect]bool{al.Read: true}}
	effect, err := effectCompiler.Compile(readFormula)
	require(err == nil && al.Is(effect.RequirePure(), al.Denied), "pure gate did not refuse Read")

	textPlan, err := al.Compile(snapshot, formula)
	require(err == nil, "authored plan compile failed")
	jsonPlan, err := textdsl.CompileDocumentJSON(portable, compiler)
	require(err == nil, "portable plan compile failed")
	require(textPlan.Hash() == jsonPlan.Hash(), "portable plan hash changed")
	require(textPlan.RequirePure() == nil && jsonPlan.RequirePure() == nil, "pure admission failed")
	input := al.Inputs{"text": " \t0007 Склад \n "}
	require(textPlan.ValidateInputs(input) == nil, "typed input rejected")
	require(jsonPlan.ValidateInputs(al.Inputs{"text": int64(7)}) != nil, "wrong input type admitted")
	require(pureCalls == 0 && readCalls == 0, "compile/admission dispatched an atom")
	for _, plan := range []*al.Plan{textPlan, jsonPlan} {
		out, e := plan.Execute(context.Background(), input, al.Limits{Steps: 8, Bytes: 4096})
		require(e == nil && len(out) == 1 && out["result"] == "SKU: 0007 Склад",
			"authored/portable result differed or duplicate shadowed the atom")
	}
	require(pureCalls == 2 && readCalls == 0, "unexpected dispatch count")
	_, err = al.Compile(stock.Snapshot(), formula)
	require(al.Is(err, al.Version), "stock catalog changed")
	fmt.Println("Go SDK authored extension: exact portable parity, 2 explicit pure runs, no negative dispatch")
}

GO

"$go_bin" run -mod=mod .
