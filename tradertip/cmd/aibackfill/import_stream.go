package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
)

func streamImportKind(j *importJob, ticker string, client candleSource) (bool, error) {
	legacy, stream := false, false
	for _, event := range j.events {
		if event.Ticker != ticker {
			continue
		}
		legacy = legacy || event.Kind == "source" || event.Kind == "progress"
		stream = stream || event.Kind == "archive_source" || event.Kind == "archive_progress"
	}
	if legacy && stream {
		return false, fmt.Errorf("historical import mixed incompatible source protocols")
	}
	if legacy {
		return false, nil
	}
	_, bounded := client.(boundedCandleSource)
	return stream || bounded, nil
}

func runStreamTicker(ctx context.Context, cfg aistrat.Config, ai *aistrat.AIStrategy, j *importJob, ticker string, client candleSource, notice func(string)) (version string, labeled int, cause error) {
	policy, err := cfg.CatchUpWork.Effective()
	if err != nil {
		return "", 0, err
	}
	limits := moex.CandleLimits{MaxRows: policy.MaxRows, MaxBytes: policy.MaxInputBytes, MaxRequests: policy.MaxInputFiles}
	root, err := filepath.Abs(filepath.Join(j.root, "jobs", j.id, "acquisition", ticker))
	if err != nil {
		return "", 0, err
	}
	source := moex.CandleCaptureRequest{Binding: j.id, Ticker: ticker, Interval: j.plan.Interval, From: j.plan.From, Through: j.plan.AsOf}
	var capture moex.CandleCapture
	bounded, cancel := context.WithTimeout(ctx, time.Duration(policy.TimeoutSeconds)*time.Second)
	defer cancel()
	if acquisition, ok := client.(boundedCandleSource); ok {
		capture, err = acquisition.CaptureCandles(bounded, root, source, limits)
	} else {
		capture, err = moex.InspectCandleCapture(bounded, root, source, limits)
	}
	if err != nil {
		if errors.Is(err, moex.ErrCandleBudget) {
			err = errors.Join(aistrat.ErrWorkBudget, err)
		}
		return "", 0, err
	}
	if !capture.Complete {
		return "", 0, fmt.Errorf("historical archive acquisition incomplete")
	}
	previous, sourceID := "", ""
	for _, event := range j.events {
		if event.Ticker != ticker {
			continue
		}
		if event.Kind == "archive_source" {
			if sourceID != "" {
				return "", 0, fmt.Errorf("historical archive source duplicated")
			}
			sourceID = event.Source
		}
		if event.Kind == "archive_progress" {
			if event.Source != sourceID {
				return "", 0, fmt.Errorf("historical archive progress has changed source")
			}
			previous = event.Receipt
		}
	}
	if sourceID == "" {
		sourceID = capture.SnapshotID
		if err := j.append(ctx, importEvent{Kind: "archive_source", Ticker: ticker, Source: sourceID}); err != nil {
			return "", 0, err
		}
		notice("import source committed ticker=" + ticker)
	}
	if sourceID != capture.SnapshotID {
		return "", 0, fmt.Errorf("historical archive snapshot changed")
	}
	request := aistrat.HistoricalArchiveRequest{Root: root, Source: source, Snapshot: sourceID}
	// Every step must acknowledge a different immutable state. The finite bound
	// is derived from the observed source, not an open-ended retry/parameter scan.
	if capture.Rows > (int(^uint(0)>>1)-16)/4 {
		return "", 0, fmt.Errorf("historical continuation bound overflow")
	}
	maximum := capture.Rows*4 + 16
	for calls := 0; calls < maximum; calls++ {
		result, err := ai.ImportHistoricalArchiveContext(ctx, request, previous)
		if result.StateID != "" && result.StateID != previous {
			if saveErr := j.append(ctx, importEvent{Kind: "archive_progress", Ticker: ticker, Source: sourceID, Receipt: result.StateID, Complete: result.DataComplete}); saveErr != nil {
				return "", 0, saveErr
			}
			notice("import progress committed ticker=" + ticker + " phase=" + result.Phase)
		}
		if err != nil {
			if result.RequestID != "" {
				notice("historical import pending request=" + result.RequestID + "; status: --history-import-status")
			}
			return "", 0, err
		}
		if result.DataComplete {
			return result.TrainingVersion, result.Labeled, nil
		}
		if result.StateID == "" || result.StateID == previous {
			return "", 0, fmt.Errorf("historical archive continuation made no acknowledged progress")
		}
		previous = result.StateID
	}
	return "", 0, fmt.Errorf("finite historical archive continuation budget exhausted")
}
