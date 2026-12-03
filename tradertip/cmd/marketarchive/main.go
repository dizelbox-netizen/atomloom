// marketarchive records public non-price observations in a separate research
// directory. It has no trading configuration or credential loader.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
)

type captureFunc func(context.Context, string, int) (*marketmeta.Archive, error)

func run(args []string, out io.Writer, capture captureFunc) error {
	f := flag.NewFlagSet("marketarchive", flag.ContinueOnError)
	// flag errors include untrusted argv; never echo possible tokens or accounts.
	f.SetOutput(io.Discard)
	collect := f.Bool("capture", false, "capture one official non-price response")
	kind := f.String("source", "", "splits or listing")
	start := f.Int("start", 0, "one listing page offset")
	directory := f.String("directory", "", "separate research output directory")
	inspect := f.String("inspect", "", "exact offline receipt path")
	expected := f.String("expected-sha256", "", "independently expected artifact identity")
	reviewAt := f.String("review-at", "", "optional offline field review as of RFC3339 time; cannot predate source receipt")
	if err := f.Parse(args); err != nil || f.NArg() != 0 {
		return fmt.Errorf("invalid archive options; use capture/source/directory or inspect/expected-sha256")
	}
	provided := map[string]bool{}
	f.Visit(func(v *flag.Flag) { provided[v.Name] = true })
	var decisionTime time.Time
	if provided["review-at"] {
		var err error
		decisionTime, err = time.Parse(time.RFC3339Nano, *reviewAt)
		if err != nil || decisionTime.IsZero() || decisionTime.Year() < 1 || decisionTime.Year() > 9999 {
			return fmt.Errorf("review time must be a nonzero RFC3339 timestamp")
		}
	}
	var observation *marketmeta.Archive
	path, status := "", "INSPECTED_RAW_ARCHIVE_ONLY"
	if *collect {
		if *directory == "" || *inspect != "" || *expected != "" || capture == nil || provided["review-at"] {
			return fmt.Errorf("capture requires source/directory without inspection options")
		}
		if _, err := marketmeta.ArchiveURL(*kind, *start); err != nil {
			return fmt.Errorf("unsupported archive source or offset")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		observation, err = capture(ctx, *kind, *start)
		if err != nil || observation == nil || observation.Info().Kind != *kind || observation.Info().Start != *start {
			return fmt.Errorf("archive capture unavailable or incompatible")
		}
		path, err = marketmeta.SaveArchive(*directory, observation)
		if err != nil {
			return fmt.Errorf("archive evidence could not be saved")
		}
		status = "CAPTURED_RAW_ARCHIVE_ONLY"
	} else {
		decoded, err := hex.DecodeString(*expected)
		if *inspect == "" || err != nil || len(decoded) != 32 || strings.ToLower(*expected) != *expected ||
			provided["source"] || provided["start"] || provided["directory"] {
			return fmt.Errorf("inspection requires only artifact and exact expected SHA256")
		}
		raw, err := researchstore.ReadFile(*inspect, marketmeta.MaxArchiveArtifactBytes)
		if err != nil {
			return fmt.Errorf("archive evidence unavailable or outside byte budget")
		}
		observation, err = marketmeta.ParseArchive(raw)
		if err != nil || observation.Info().ID != *expected {
			return fmt.Errorf("archive artifact invalid or differs from expected identity")
		}
	}
	var review *marketmeta.ArchiveReview
	if provided["review-at"] {
		var err error
		review, err = observation.ReviewAt(decisionTime)
		if err != nil {
			return err
		}
	}
	if err := json.NewEncoder(out).Encode(struct {
		Status   string                    `json:"status"`
		Path     string                    `json:"path,omitempty"`
		ReadOnly bool                      `json:"readOnly"`
		Review   *marketmeta.ArchiveReview `json:"review,omitempty"`
		marketmeta.ArchiveInfo
	}{Status: status, Path: path, ReadOnly: !*collect, Review: review, ArchiveInfo: observation.Info()}); err != nil {
		return err
	}
	if observation.Info().StructureIssue != "" {
		return fmt.Errorf("archive source rejected: %s", observation.Info().StructureIssue)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout, func(ctx context.Context, kind string, start int) (*marketmeta.Archive, error) {
		return marketmeta.FetchArchive(ctx, nil, kind, start, nil)
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
