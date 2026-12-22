#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
go_bin=$(command -v "${GO:-go}")
case "$go_bin" in /*) ;; *) go_bin="$(pwd -P)/$go_bin";; esac
scratch=$(mktemp -d /tmp/atomloom-go-apphost.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM
cp "$root/examples/pinned-workbench/app.json" "$root/examples/pinned-workbench/input.json" "$scratch/"
cp "$root/examples/pinned-map/lookup.pack.json" "$root/examples/pinned-map/mapper.pack.json" "$scratch/"
cd "$scratch"
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOAUTH=off
export GOFLAGS= GOPRIVATE= GONOPROXY=none GONOSUMDB=none
"$go_bin" mod init example.invalid/apphost-consumer
"$go_bin" mod edit -require=github.com/dizelbox-netizen/atomloom@v0.0.0 \
    "-replace=github.com/dizelbox-netizen/atomloom=$root"
cat > "$scratch/main.go" <<'GO'
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"reflect"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
)

func must(err error) {
	if err != nil { log.Fatal(err) }
}

func read(name string) []byte {
	raw, e := os.ReadFile(name)
	must(e)
	return raw
}

func main() {
	l := packs.New(std.Registry().Snapshot())
	must(l.InstallPinned(read("lookup.pack.json"), "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e"))
	must(l.InstallPinned(read("mapper.pack.json"), "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"))
	app, e := apphost.CompileWith(read("app.json"), l.Compiler())
	must(e)
	const pin = "8cb0489fb72416a7cf9d7941f54781daf84f202c8d358818c81e1f0ebb57727f"
	routes := app.Contract().Routes
	if len(routes) != 1 || routes[0].PlanHash != pin { log.Fatal("unexpected route contract") }
	v, e := al.Decode(read("input.json"))
	must(e)
	input := v.(al.Inputs)
	ctx := context.Background()
	if got, e := app.InvokeRoute(ctx, "POST", "/api/check", strings.Repeat("0", 64), input); got != nil || !al.Is(e, al.Conflict) {
		log.Fatal("stale route did not fail closed")
	}
	out, e := app.InvokeRoute(ctx, "POST", "/api/check", pin, input)
	must(e)
	want := al.Inputs{"rows": []any{
		al.Inputs{"id":"zulu","value":al.Inputs{"amount":int64(math.MaxInt64)}},
		al.Inputs{"id":"alpha","value":al.Inputs{"amount":int64(math.MinInt64)}},
	}}
	if !reflect.DeepEqual(out,want) { log.Fatal("unexpected exact typed route result") }
	fmt.Printf("External Go apphost: plan %s; exact signed int64, stale pin refused, no listener\n", pin)
}
GO
"$go_bin" run -mod=mod .
