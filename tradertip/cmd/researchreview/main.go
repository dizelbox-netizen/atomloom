// researchreview inspects or repairs the journal of an interrupted research job.
// It has no broker, training, runtime restart, model selection or LIVE mode.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"tradertip/internal/aistrat"
)

func run(args []string, out io.Writer) error {
	f := flag.NewFlagSet("researchreview", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	action := f.String("action", "inspect", "inspect, abandon, archive-checkpoint-tail, inspect-relabel, inspect-retired-relabel or retire-relabel")
	config := f.String("config", "", "existing AI configuration selecting the exact research storage")
	expected := f.String("expected-proposal", "", "exact proposal SHA256 from this command's inspection")
	event := f.String("expected-event", "", "exact SHA256 of the unacknowledged checkpoint event")
	reason := f.String("reason", "", "explicit bounded local review reason; not authenticated owner identity")
	if err := f.Parse(args); err != nil {
		return err
	}
	readAction := *action == "inspect" || *action == "inspect-relabel"
	archiveAction := *action == "inspect-retired-relabel"
	writeAction := *action == "abandon" || *action == "retire-relabel"
	tailAction := *action == "archive-checkpoint-tail"
	if f.NArg() != 0 || *config == "" || !readAction && !writeAction && !archiveAction && !tailAction ||
		readAction && (*expected != "" || *reason != "") || archiveAction && (*expected == "" || *reason != "") ||
		writeAction && (*expected == "" || *reason == "") || tailAction != (*event != "") ||
		tailAction && (*expected != "" || *reason != "") {
		return fmt.Errorf("existing --config and supported action required; abandonment and retirement require --expected-proposal and --reason, checkpoint archiving requires --expected-event")
	}
	cfg, evidence, err := aistrat.ReadConfigSource(*config)
	if err != nil {
		return err
	}
	if evidence.FilePresent == nil || !*evidence.FilePresent {
		return fmt.Errorf("implicit default configuration cannot select research storage")
	}
	ai := aistrat.NewAIStrategy(cfg, nil)
	var report any
	committed := false
	switch *action {
	case "inspect":
		report, err = ai.InspectResearchReviewContext(context.Background())
	case "abandon":
		report, err = ai.AbandonResearchReviewContext(context.Background(), *expected, *reason)
	case "archive-checkpoint-tail":
		var path string
		path, err = ai.ArchiveUnacknowledgedResearchEvent(context.Background(), *event)
		report = map[string]string{"archived_event": *event, "path": path}
	case "inspect-relabel":
		report, err = ai.InspectRelabelRetirementContext(context.Background())
	case "inspect-retired-relabel":
		report, err = ai.InspectRetiredRelabelContext(context.Background(), *expected)
	case "retire-relabel":
		var retired aistrat.RelabelRetirementReport
		retired, err = ai.RetireRelabelStageContext(context.Background(), *expected, *reason)
		report, committed = retired, retired.Committed
	}
	if err != nil {
		if committed {
			if encodeErr := json.NewEncoder(out).Encode(report); encodeErr != nil {
				return encodeErr
			}
		}
		return err
	}
	return json.NewEncoder(out).Encode(report)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "researchreview:", err)
		os.Exit(2)
	}
}
