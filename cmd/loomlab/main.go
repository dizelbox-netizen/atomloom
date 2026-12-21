// Command loomlab keeps selection, regression and independent scoring in separate phases.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

type checkpoint struct {
	Options              lab.Options
	Hash, Parent, Status string
	Seed                 uint64
	Metrics              lab.Metrics
	Candidates           int
	Document             al.Formula
}

func check(e error) {
	if e != nil {
		panic(e)
	}
}

func load(path string) []lab.Scenario {
	b, e := os.ReadFile(path)
	check(e)
	var s []lab.Scenario
	check(json.Unmarshal(b, &s))
	return s
}

func save(path string, x any) {
	b, e := json.MarshalIndent(x, "", "  ")
	check(e)
	check(os.WriteFile(path, b, 0600))
}

func main() {
	dir := flag.String("data", "lab/testdata", "dataset directory")
	out := flag.String("out", "", "new report directory")
	stage := flag.String("stage", "all", "train, repair or all")
	seed := flag.Uint64("seed", 42, "mutation seed")
	flag.Parse()
	if *out == "" {
		panic("provide -out")
	}
	check(os.Mkdir(*out, 0700))
	path := func(n string) string { return filepath.Join(*out, n+".json") }
	train := load(filepath.Join(*dir, "train.json"))
	if len(train) != 12 {
		panic("training size")
	}
	s := lab.Catalog()
	ctx := context.Background()
	score := func(o lab.Options, repair bool, set []lab.Scenario) checkpoint {
		f := o.Formula(repair)
		p, e := al.Compile(s, f)
		check(e)
		return checkpoint{Options: o, Hash: p.Hash(), Status: "draft", Document: f, Metrics: lab.Evaluate(ctx, p, set), Seed: *seed}
	}
	var best checkpoint
	var trials []checkpoint
	for _, o := range lab.OptionsList() {
		v := score(o, false, train)
		trials = append(trials, v)
		a, b := v.Metrics, best.Metrics
		if a.Eligible(0.75, 0.25) && (best.Hash == "" || a.Wrong < b.Wrong || a.Wrong == b.Wrong && a.ExtraReview < b.ExtraReview) {
			best = v
		}
	}
	save(path("trials"), trials)
	if best.Hash == "" {
		panic("no eligible draft")
	}
	best.Candidates = len(trials)
	save(path("winner"), best)
	fmt.Println("train", best.Options, best.Hash, best.Metrics)
	mut := score(best.Options.Mutate(*seed), false, train)
	mut.Parent = best.Hash
	save(path("mutation"), mut)
	if *stage == "train" {
		return
	}
	validation := load(filepath.Join(*dir, "validation.json"))
	if len(validation) != 12 {
		panic("validation size")
	}
	check(lab.Disjoint(train, validation))
	old := score(best.Options, false, validation)
	old.Status = "paused"
	save(path("baseline"), old)
	fmt.Println("validation", old.Metrics)
	repaired := score(best.Options, true, validation)
	repaired.Parent = best.Hash
	if !repaired.Metrics.Eligible(1, 0.1) || !score(best.Options, true, train).Metrics.Eligible(1, 0.1) {
		panic("repair rejected")
	}
	save(path("frozen"), repaired)
	fmt.Println("frozen", repaired.Hash, repaired.Metrics)
	if *stage == "repair" {
		return
	}
	holdout := load(filepath.Join(*dir, "holdout.json"))
	if len(holdout) != 6 {
		panic("independent size")
	}
	check(lab.Disjoint(train, validation, holdout))
	independent := score(best.Options, true, holdout)
	if independent.Hash != repaired.Hash {
		panic("drift")
	}
	save(path("independent"), independent)
	b, _ := json.Marshal(map[string]any{"train": best, "validation": old, "repair": repaired, "independent": independent})
	check(os.WriteFile(path("report"), b, 0600))
	fmt.Println("independent", independent.Metrics)
}
