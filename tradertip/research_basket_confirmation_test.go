package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"tradertip/internal/sessionstrategy"
)

func TestResearchBasketConfirmationModesAreExplicitCapabilities(t *testing.T) {
	for _, mode := range []string{"delay_one_bar", "hold_one_bar", "unsupported"} {
		task, _ := researchTaskFixture(t, "ORB")
		var cfg sessionstrategy.OpeningRangeConfig
		if err := json.Unmarshal(task.Candidate.Configuration, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg.Confirmation = mode
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		task.Candidate.Configuration = raw
		value, err := researchTaskStrategy(task.Candidate)
		if mode == "unsupported" {
			if err == nil {
				t.Fatal("unregistered confirmation accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		definition, err := value.(*sessionstrategy.OpeningRange).ResearchDefinition()
		if err != nil || !bytes.Contains(definition, []byte(mode)) {
			t.Fatal(string(definition), err)
		}
	}
}

func TestResearchBasketConfirmationAtPhaseEndCannotExecuteEarly(t *testing.T) {
	// The tiny tape closes its breakout at minute10 and its confirmation at
	// minute15, exactly at the exclusive phase end. No earlier purchase or
	// borrowed future execution bar is allowed. This is a software scenario.
	for _, mode := range []string{"delay_one_bar", "hold_one_bar"} {
		t.Run(mode, func(t *testing.T) {
			task, stocks := researchTaskFixture(t, "ORB")
			var cfg sessionstrategy.OpeningRangeConfig
			if err := json.Unmarshal(task.Candidate.Configuration, &cfg); err != nil {
				t.Fatal(err)
			}
			cfg.Confirmation = mode
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			task.Candidate.Configuration = raw
			_, args := putResearchTaskFixture(t, task, stocks)
			if err := runResearchBasketTask(append(append([]string{}, args...), "--check-only"), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := runResearchBasketTask(args, &out, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			var receipt researchBasketTaskResult
			if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.Status != "TESTED" || receipt.Result == nil || receipt.Result.Full.InputError != "" || receipt.Result.EntryExecution.Filled != 0 || receipt.Result.Cash != task.Parameters.Initial || len(receipt.Result.Trades) != 0 || receipt.ExecutionAuthorized || receipt.ValidatedOOS || receipt.LiveApproved {
				t.Fatal(out.String())
			}
		})
	}
}
