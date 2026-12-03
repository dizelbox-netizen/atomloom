package aistrat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrHistoricalReadPending signals progress on a batch that can use another budget.
var ErrHistoricalReadPending = fmt.Errorf("historical input has more work: %w", ErrWorkBudget)

// A batch retains decoded inputs in memory only. Completed reads are bound to
// source receipts before any caller uses them for publication.
type historicalReadBatch struct {
	report   HistoricalInputReport
	scanned  bool
	verified []relabelFileStamp
}

type historicalReadProgress struct {
	parsed, verified int
	scanned          bool
}

func (stage *historicalReadBatch) progress() historicalReadProgress {
	return historicalReadProgress{len(stage.report.Files), len(stage.verified), stage.scanned}
}

func (stage *historicalReadBatch) continueAfter(err error, before historicalReadProgress) error {
	progress := stage.progress()
	advancedWithinBudget := errors.Is(err, ErrWorkBudget) && progress != before
	historyAvailableAtDeadline := errors.Is(err, context.DeadlineExceeded) && progress.parsed > 0
	if errors.Is(err, ErrHistoricalReadPending) || !advancedWithinBudget && !historyAvailableAtDeadline {
		return err
	}
	return fmt.Errorf("%w (%d files parsed, %d verified)", ErrHistoricalReadPending, progress.parsed, progress.verified)
}

func (stage *historicalReadBatch) advance(ctx context.Context, root string, visit func(historicalDay)) error {
	if !stage.scanned {
		if err := stage.scan(ctx, root, visit); err != nil {
			return err
		}
		stage.scanned = true
	}
	if relabelStableRawIdentity {
		return stage.verifyBytes(ctx, root)
	}
	return nil
}

// The batch verifies the union of its callers' date windows. Each fit still
// records its own narrowed report, preserving the original input identities.
func (stage *historicalReadBatch) verify(ctx context.Context, root string, _ HistoricalInputReport) error {
	if relabelStableRawIdentity {
		return stage.verifySelection(ctx, root)
	}
	return verifyForecastSelection(ctx, root, stage.report)
}

func (stage *historicalReadBatch) scan(ctx context.Context, root string, visit func(historicalDay)) error {
	report := &stage.report
	prefix := len(report.Files)
	seen := 0
	err := walkHistoricalFiles(ctx, root, report.From, report.Before, func(path, rel string, date time.Time) error {
		if seen < prefix {
			if report.Files[seen].Path != rel {
				return fmt.Errorf("historical input selection changed during scan")
			}
			seen++
			return nil
		}
		if len(report.Files) >= historicalFileLimit {
			return fmt.Errorf("historical input file budget exceeded")
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !historicalReadFits(ctx, info.Size()) {
			return fmt.Errorf("history %s: %w", rel, ErrWorkBudget)
		}
		raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
		if err != nil {
			return fmt.Errorf("history %s: %w", rel, err)
		}
		if !workRowsFit(ctx, bytes.Count(raw, []byte{'\n'})+1) {
			return fmt.Errorf("history %s: %w", rel, ErrWorkBudget)
		}
		day, receipt, err := decodeHistoricalDay(ctx, raw, rel, date, report.IntervalMinutes)
		if err != nil {
			return err
		}
		visit(day)
		report.Files = append(report.Files, receipt)
		return nil
	})
	if err != nil {
		return err
	}
	if seen != prefix {
		return fmt.Errorf("historical input selection changed during scan")
	}
	return nil
}

func (stage *historicalReadBatch) verifyBytes(ctx context.Context, root string) error {
	for _, file := range stage.report.Files[len(stage.verified):] {
		if err := workCheck(ctx); err != nil {
			return err
		}
		path := filepath.Join(root, filepath.FromSlash(file.Path))
		stamp, err := relabelRawStamp(path)
		if err != nil {
			return err
		}
		if stamp.Inode == 0 {
			return fmt.Errorf("historical source changed before verification: %s", file.Path)
		}
		if !historicalReadFits(ctx, stamp.Size) {
			return ErrWorkBudget
		}
		if err := verifyRelabelRawStamp(ctx, path, file.SHA256, stamp); err != nil {
			return err
		}
		stage.verified = append(stage.verified, stamp)
	}
	return nil
}

func historicalReadFits(ctx context.Context, size int64) bool {
	work := workState(ctx)
	if work == nil || size > trainingMaxBytes {
		return true // Let the regular file reader report its own size violation.
	}
	usage := work.snapshot()
	bytesLeft := work.limits.MaxInputBytes - usage.Bytes
	filesLeft := work.limits.MaxInputFiles - usage.Files
	if researchCapture(ctx) != nil {
		// Capture may read a previously archived copy as well as the source.
		bytesLeft /= 2
		filesLeft--
	}
	return size <= bytesLeft && filesLeft > 0
}

// Each content read is captured by its worker. Compare the exact selected
// paths and their change times again before using the combined verification.
func (stage *historicalReadBatch) verifySelection(ctx context.Context, root string) error {
	report := stage.report
	if len(stage.verified) != len(report.Files) {
		return fmt.Errorf("incomplete historical input verification")
	}
	next := 0
	err := walkHistoricalFiles(ctx, root, report.From, report.Before, func(path, relative string, _ time.Time) error {
		if next >= len(report.Files) || report.Files[next].Path != relative {
			return fmt.Errorf("historical input selection changed during verification")
		}
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		actual, err := relabelRawStamp(path)
		if err != nil || actual != stage.verified[next] {
			return fmt.Errorf("historical source changed after verification: %s", relative)
		}
		next++
		return nil
	})
	if err != nil {
		return err
	}
	if next != len(report.Files) {
		return fmt.Errorf("historical input selection changed during verification")
	}
	return workCheck(ctx)
}
