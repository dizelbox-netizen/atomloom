package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/evidence"
)

func validateEvidenceCaptureRequest(enabled, trade bool, fromText, toText string) (time.Time, time.Time, error) {
	if !enabled {
		if fromText != "" || toText != "" {
			return time.Time{}, time.Time{}, fmt.Errorf("evidence dates require --collect-broker-evidence")
		}
		return time.Time{}, time.Time{}, nil
	}
	if trade {
		return time.Time{}, time.Time{}, fmt.Errorf("historical evidence collection cannot run with --trade")
	}
	from, err := time.Parse(time.RFC3339, fromText)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("--evidence-from requires RFC3339 with time zone")
	}
	to, err := time.Parse(time.RFC3339, toText)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("--evidence-to requires RFC3339 with time zone")
	}
	if !to.After(from) || to.Sub(from) > 31*24*time.Hour || to.After(time.Now()) {
		return time.Time{}, time.Time{}, fmt.Errorf("evidence interval must be in the past and at most 31 days")
	}
	return from, to, nil
}

func collectBrokerEvidence(ctx context.Context, reader broker.EvidenceReader, root string, from, to time.Time) (string, error) {
	capture, readErr := reader.ReadAccountEvidence(ctx, from, to)
	path, err := evidence.Store(root, capture)
	if err != nil {
		return "", fmt.Errorf("cannot preserve broker observation")
	}
	if readErr != nil || !capture.Complete {
		return path, fmt.Errorf("incomplete broker capture retained: %s", capture.Failure)
	}
	return path, nil
}

// Sequential read-only observations, outside execution locks. Re-read recent
// history to retain fee revisions; an API failure cannot turn into an empty day.
func brokerEvidenceLoop(ctx context.Context, reader broker.EvidenceReader, root string) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		to := time.Now().UTC()
		capture, readErr := reader.ReadAccountEvidence(ctx, to.Add(-7*24*time.Hour), to)
		if _, err := evidence.Store(root, capture); err != nil {
			log.Printf("[evidence] cannot preserve broker observation; collection incomplete")
		} else if readErr != nil || !capture.Complete {
			log.Printf("[evidence] incomplete broker observation retained (%s)", capture.Failure)
		} else {
			log.Printf("[evidence] broker observation retained: %d documents; fees and historical boundary balances still require verification", len(capture.Documents))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
