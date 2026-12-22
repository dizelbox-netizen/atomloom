// Package kirovsavedcardbatch assembles a local, pure example bundle.
package kirovsavedcardbatch

import (
	_ "embed"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	reconcile "github.com/dizelbox-netizen/atomloom/examples/kirov-observation-reconcile"
	twocard "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

//go:embed batch-tail.loom
var tail string

// Bundle copies only the exact detached parser declarations and the stock
// record-validation declaration. It never loads HTML, providers, or state.
func Bundle() (string, error) {
	card, _ := twocard.Fixture()
	prior, _ := reconcile.Fixture()
	var out strings.Builder
	out.WriteString("loom bundle 1;\n")
	seen := map[string]bool{}
	for _, src := range []string{card, prior} {
		doc, err := textdsl.ParseBundle([]byte(src))
		if err != nil {
			return "", err
		}
		for _, def := range doc.Declarations {
			switch def.Key {
			case "local.m2_card@1.0.0", "local.mir_card@1.0.0", "local.kirov_validate_record@1.0.0":
				if seen[def.Key] {
					return "", al.Reject(al.Conflict)
				}
				seen[def.Key] = true
				out.WriteString("def " + def.Key + " {")
				out.WriteString(src[def.Start:def.End])
				out.WriteString("}\n")
			}
		}
	}
	if len(seen) != 3 {
		return "", al.Reject(al.Invalid)
	}
	out.WriteString(tail)
	return out.String(), nil
}
