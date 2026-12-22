// Run with go run ./examples/guard-repair [shift] from the module root.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"

	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

type evidence struct {
	Search       lab.ActionRepairReport       `json:"search"`
	Verification lab.ActionRepairVerification `json:"verification"`
}

func demonstrate(ctx context.Context, data fs.FS, shift bool) (evidence, error) {
	const holdoutPin = "1b5ac4f558047599ecc7f52125e3f774408fca6a7d4c1130f3cf7f860cb1ed33"
	file, pin := "holdout.json", holdoutPin
	if shift {
		file, pin = "shift.json", "14cb8f8857c7d14e01e7a35fecb10737076c4c07de56bfe6ef53a4c714c11395"
	}
	spec := lab.ActionRepairSpec{
		IncumbentPlan: "36e6511616efcc106106cbc2d10259e8149235dd1e44af1997956bdc870d0b2b",
		HistorySHA256: "d7443daf2c3308037466392174da2dd35a6f4c7cf03ffe6da985a623826fd25f",
		HoldoutSHA256: pin,
		Ports:         []lab.ActionRepairPort{{Step: "route", Port: "condition"}, {Step: "decision", Port: "condition"}},
		MaxEdits:      2,
	}
	source, err := fs.ReadFile(data, "broken.loom.json")
	if err != nil {
		return evidence{}, err
	}
	history, err := fs.ReadFile(data, "observed.json")
	if err != nil {
		return evidence{}, err
	}
	atoms := std.Registry().Snapshot()
	report, artifact, err := lab.SearchActionRepair(ctx, atoms, spec, source, history)
	if err != nil {
		return evidence{}, err
	}
	if report.Status != "review_only" {
		return evidence{}, fmt.Errorf("search stopped at %s", report.Status)
	}

	// The demonstration stays in one process. A real reviewer keeps the pin
	// through an independent trusted channel before releasing fresh data.
	review, err := lab.OpenActionRepair(ctx, atoms, artifact, report.ArtifactSHA256, history)
	if err != nil {
		return evidence{}, err
	}
	fresh, err := fs.ReadFile(data, file)
	if err != nil {
		return evidence{}, err
	}
	verification, err := review.Verify(ctx, fresh)
	if err != nil {
		return evidence{}, err
	}
	return evidence{report, verification}, nil
}

func main() {
	if len(os.Args) > 2 || len(os.Args) == 2 && os.Args[1] != "shift" {
		log.Fatal("usage: guard-repair [shift]")
	}
	report, err := demonstrate(context.Background(), os.DirFS("examples/guard-repair"), len(os.Args) == 2)
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		log.Fatal(err)
	}
}
