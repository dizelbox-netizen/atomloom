package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func must(ok bool, message string) {
	if !ok {
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
}
func fixture(directory, name, pin string) []byte {
	// The caller owns this reviewed local directory. This is not a
	// general untrusted-directory capability or a file-serving boundary.
	path := filepath.Join(directory, name)
	before, err := os.Lstat(path)
	must(err == nil && before.Mode().IsRegular(), "fixed local fixture unavailable")
	f, err := os.Open(path)
	must(err == nil, "fixed local fixture unavailable")
	defer f.Close()
	opened, err := f.Stat()
	must(err == nil && opened.Mode().IsRegular() && os.SameFile(before, opened), "fixed local fixture changed while opening")
	raw, err := io.ReadAll(io.LimitReader(f, 32<<10))
	must(err == nil && len(raw) < 32<<10, "invalid fixture bounds")
	h := sha256.Sum256(raw)
	must(hex.EncodeToString(h[:]) == pin, "fixture pin changed")
	return raw
}

func main() {
	must(len(os.Args) == 2, "usage: go run check.go PATH_TO_REVIEWED_EXAMPLE")
	dir := os.Args[1]
	info, err := os.Lstat(dir)
	must(err == nil && info.IsDir(), "reviewed local directory unavailable")
	r := std.Registry()
	hits := 0
	for _, item := range []struct {
		name   string
		effect al.Effect
		caps   []string
	}{
		{"fixture.counted", al.Pure, nil}, {"fixture.read", al.Read, []string{"fixture.read"}},
	} {
		err := r.Register(al.Func{Descriptor: al.Spec{Name: item.name, Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: item.effect, Capabilities: item.caps},
			Apply: func(_ context.Context, in al.Inputs) (any, error) { hits++; return in["value"], nil }})
		must(err == nil, "failed to register fixed synthetic policy fixture")
	}
	atoms := r.Snapshot()
	const packPin = "8c050f95889c837269deebe017d294b0cd37d21e512434fe4cc4038b66c15c74"
	const deniedPin = "dac2e3421e54215575e36660b3a622d83f3b330f7a9ebfb5eabfe2baa58b4844"
	lib := packs.New(atoms)
	must(lib.InstallPinned(fixture(dir, "catalog.pack.json", packPin), packPin) == nil, "reviewed catalog did not compile")
	denied, prepared, err := packs.PreparePinnedInstall(atoms, []packs.PinnedSource{{Bytes: fixture(dir, "non-pure.pack.json", deniedPin), SHA256: deniedPin}})
	must(err == nil && !denied.Ready && prepared == nil && len(denied.Issues) == 1 && denied.Issues[0].Code == al.Denied, "effectful catalog not excluded")
	goalIn, goalOut := al.Ports{"n": al.Int}, al.Ports{"result": al.Int}
	typed, err := lib.SearchInterface(packs.InterfaceQuery{Inputs: goalIn, Outputs: goalOut, Limit: 8})
	must(err == nil && typed.Total == 4 && typed.Next == "", "unexpected typed catalog scope")

	// The literal host allowlist includes an old version whose extra input no
	// longer fits this goal. This is not equivalent to Hub's subset filter.
	allowed := map[string]string{
		"telemetry.review_summary@1.0.0": "7e2d48205cabea122e9123a877c7d1789fb34a05cee017a1f0e4121b4a20b7a7",
		"telemetry.review_archive@1.0.0": "d65098be727c2f30881ffc75e7c9683968e2f1ec31d0a4e0d0177a00b6fc608e",
		"telemetry.incompatible@1.0.0":   "617a7f41adcd932485c325d350096fded0a46ced00ef453b2aabc1292373477a",
	}
	query := []any{"humidity", "audit", "daily"}
	tags := map[string][]any{
		"telemetry.review_summary@1.0.0": {"humidity", "audit"},
		"telemetry.review_archive@1.0.0": {"humidity", "baseline"},
		"telemetry.incompatible@1.0.0":   query,
		"telemetry.unreviewed@1.0.0":     query,
		"connector.read@1.0.0":           query,
	}
	qualified := []any{}
	for _, match := range typed.Operations {
		p, ok := lib.Lookup(match.Key)
		must(ok && p.Hash() == match.Hash && match.ManifestSHA256 == packPin, "incoherent reviewed catalog")
		expected, ok := allowed[match.Key]
		if !ok {
			continue
		}
		must(expected == p.Hash(), "reviewed plan pin changed")
		if !maps.Equal(p.Inputs(), goalIn) || !maps.Equal(p.Outputs(), goalOut) {
			continue
		}
		must(p.RequirePure() == nil && len(p.Capabilities()) == 0, "non-pure plan in admitted catalog")
		qualified = append(qualified, al.Inputs{"id": match.Key, "tags": tags[match.Key]})
	}
	must(len(qualified) == 2 && hits == 0, "candidate qualification dispatched or admitted extra plans")
	rank, err := textdsl.CompileWorkflowDocument(fixture(dir, "rank.loom", "a9c1e98401250d85f1b831d847e89975ad9ab351c5579da990cfb6d82cf7eb65"), al.Compiler{Atoms: atoms})
	must(err == nil && rank.RequirePure() == nil && len(rank.Capabilities()) == 0, "ranking formula failed purity preflight")
	out, err := rank.Execute(context.Background(), al.Inputs{"qualified": qualified, "tags": query}, al.Limits{Steps: 16, Bytes: 4 << 10})
	must(err == nil && hits == 0, "a candidate was dispatched")
	raw, err := json.Marshal(out)
	const golden = `{"shortlist":[{"id":"telemetry.review_summary@1.0.0","shared":2,"union":3},{"id":"telemetry.review_archive@1.0.0","shared":1,"union":4}]}`
	must(err == nil && string(raw) == golden, "unexpected exact ranked metadata")
	fmt.Println(string(raw))
}
