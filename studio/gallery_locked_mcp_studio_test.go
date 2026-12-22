package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func assertStudioCapacityWorkspace(t *testing.T, fixture galleryExample, plan *al.Plan, raw string) {
	t.Helper()
	data, err := os.ReadFile("../examples/locked-mcp-studio/capacity.workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != "3bb1c28fa687a37ee1e263690aa67073534ae0a412a32a534470891fe5e6ed0e" {
		t.Fatal("unreviewed workspace bytes")
	}
	var workspace struct{ Formula, Inputs string }
	if err = json.Unmarshal(data, &workspace); err != nil || workspace.Inputs != fixture.Inputs || workspace.Formula != fixture.Formula {
		t.Fatal("workspace text changed during embedding", err)
	}
	nodes := plan.Explain().Nodes
	if plan.Hash() != "11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15" ||
		plan.RequirePure() != nil || !reflect.DeepEqual(plan.Inputs(), al.Ports{"capacity": al.Int, "demands": al.Records, "window": al.Object}) ||
		len(nodes) != 1 || nodes[0].Atom.Key() != "time.capacity_violations@1.0.0" {
		t.Fatal("unexpected pinned plan or typed signature")
	}
	got, err := al.Decode([]byte(raw))
	want := al.Inputs{"rows": []any{al.Inputs{"start": int64(0), "end": int64(8), "demand": int64(9223372036854775807), "capacity": int64(9223372036854775806), "excess": int64(1)}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
}
