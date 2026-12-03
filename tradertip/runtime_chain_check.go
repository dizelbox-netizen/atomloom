package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
)

func runRuntimeChainCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("runtime-chain-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	type input struct {
		name      string
		path, pin *string
	}
	files := []input{}
	for _, name := range []string{"audit", "profiles", "preflights", "submissions", "fills", "checkpoint"} {
		files = append(files, input{name, f.String(name, "", "explicit captured "+name), f.String("expected-"+name+"-sha256", "", "independently pinned "+name+" identity")})
	}
	code := f.String("code-sha256", "", "independently expected source identity")
	definition := f.String("definition", "", "optional exact frozen definition")
	definitionID := f.String("expected-definition-sha256", "", "optional exact definition identity")
	outcomes := f.String("outcome-histories", "", "optional exact consumed outcome dataset catalogue")
	outcomesID := f.String("expected-outcome-histories-sha256", "", "independently pinned outcome catalogue identity")
	opening := f.String("opening", "", "optional original opening checkpoint/account boundary")
	openingID := f.String("expected-opening-sha256", "", "independently pinned opening evidence identity")
	adaptiveReplay := f.Bool("adaptive-replay", false, "independently replay current adaptive aggregates against exact consumed outcomes")
	adaptiveSources := f.String("adaptive-sources", "", "optional original adaptive epoch catalogue")
	adaptiveSourcesID := f.String("expected-adaptive-sources-sha256", "", "independently pinned original epoch catalogue identity")
	adaptiveSourceReplay := f.Bool("adaptive-source-replay", false, "join consumed reads to original adaptive transitions using current deterministic code")
	accountingReplay := f.Bool("accounting-replay", false, "join mandatory original accounting guards to runtime requests and positions")
	accountingSources := f.String("accounting-sources", "", "explicit original accounting stream/session catalogue")
	accountingSourcesID := f.String("expected-accounting-sources-sha256", "", "expected exact accounting catalogue identity")
	max := f.Int("max-mib", 256, "shared input budget, MiB, 1–256")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || !decisionValidHash(*code) || *max < 1 || *max > 256 {
		return fmt.Errorf("pinned runtime chain and bounded budget required")
	}
	remaining := *max << 20
	data := map[string][]byte{}
	for _, item := range files {
		if *item.path == "" || !decisionValidHash(*item.pin) || remaining <= 0 {
			return fmt.Errorf("complete runtime input paths and hashes required")
		}
		raw, err := researchstore.ReadFile(*item.path, remaining)
		if err != nil || researchstore.Hash(raw) != *item.pin {
			return fmt.Errorf("runtime input unavailable, over budget or different: %s", item.name)
		}
		data[item.name] = raw
		remaining -= len(raw)
	}
	in := runtimeChainInputs{Events: data["audit"], Profiles: data["profiles"], Preflights: data["preflights"], Submissions: data["submissions"], Fills: data["fills"], Checkpoint: data["checkpoint"], CodeID: *code, AdaptiveReplay: *adaptiveReplay}
	if *accountingReplay || *accountingSources != "" || *accountingSourcesID != "" {
		if !*accountingReplay || *accountingSources == "" || !decisionValidHash(*accountingSourcesID) || remaining <= 0 {
			return fmt.Errorf("runtime accounting replay requires explicit catalogue, pin and opt-in")
		}
		raw, err := researchstore.ReadFile(*accountingSources, remaining)
		if err != nil || researchstore.Hash(raw) != *accountingSourcesID {
			return fmt.Errorf("runtime accounting catalogue unavailable or different")
		}
		in.AccountingReplay, in.AccountingSources = true, raw
		remaining -= len(raw)
	}
	if *adaptiveSourceReplay || *adaptiveSources != "" || *adaptiveSourcesID != "" {
		if !*adaptiveSourceReplay || *adaptiveSources == "" || !decisionValidHash(*adaptiveSourcesID) || remaining <= 0 {
			return fmt.Errorf("original adaptive replay requires catalogue, expected identity and opt-in")
		}
		raw, err := researchstore.ReadFile(*adaptiveSources, remaining)
		if err != nil || researchstore.Hash(raw) != *adaptiveSourcesID {
			return fmt.Errorf("original adaptive catalogue unavailable or different")
		}
		in.AdaptiveSources, in.AdaptiveSourceReplay = raw, true
		remaining -= len(raw)
	}
	if *opening != "" || *openingID != "" {
		if *opening == "" || !decisionValidHash(*openingID) || remaining <= 0 {
			return fmt.Errorf("opening evidence requires its expected identity and shared budget")
		}
		raw, err := researchstore.ReadFile(*opening, remaining)
		if err != nil || researchstore.Hash(raw) != *openingID {
			return fmt.Errorf("runtime opening evidence unavailable or different")
		}
		in.Opening = raw
		remaining -= len(raw)
	}
	if *outcomes != "" || *outcomesID != "" {
		if *outcomes == "" || !decisionValidHash(*outcomesID) || remaining <= 0 {
			return fmt.Errorf("outcome catalogue requires its expected identity and shared budget")
		}
		raw, err := researchstore.ReadFile(*outcomes, remaining)
		if err != nil || researchstore.Hash(raw) != *outcomesID {
			return fmt.Errorf("runtime outcome catalogue unavailable or different")
		}
		in.OutcomeHistories = raw
		remaining -= len(raw)
	}
	if *definition != "" || *definitionID != "" {
		if *definition == "" || !decisionValidHash(*definitionID) || remaining <= 0 {
			return fmt.Errorf("definition requires its expected identity and shared budget")
		}
		raw, err := researchstore.ReadFile(*definition, remaining)
		if err != nil || researchstore.Hash(raw) != *definitionID {
			return fmt.Errorf("runtime definition unavailable or different")
		}
		in.Definition, err = executionprofile.ParseDefinition(raw)
		if err != nil {
			return err
		}
	}
	result, err := verifyRuntimeChain(in)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
