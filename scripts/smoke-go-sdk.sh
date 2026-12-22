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

cat > main.go <<'GO'
package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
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
}
GO

"$go_bin" run -mod=mod .
