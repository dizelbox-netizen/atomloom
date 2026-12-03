package aistrat

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
)

const relabelLegacyIndexLimit = 100000
const relabelIndexPageSize = 1024

func relabelPageName(page int) string      { return fmt.Sprintf("%06d", page) }
func relabelIndexName(sequence int) string { return fmt.Sprintf("%012d.json", sequence) }

func relabelPage(head relabelStageHead) (page, count int) {
	offset := head.Sequence - head.LegacyCount - 1
	return offset / relabelIndexPageSize, offset%relabelIndexPageSize + 1
}

func relabelIndexPath(root string, head relabelStageHead) string {
	if head.Version < 3 {
		return filepath.Join(root, "versions", fmt.Sprintf("%06d.json", head.Sequence))
	}
	page, _ := relabelPage(head)
	return filepath.Join(root, "ledger", relabelPageName(page), relabelIndexName(head.Sequence))
}

func verifyRelabelIndexCopy(ctx context.Context, root string, head relabelStageHead, expected []byte) error {
	raw, err := trainingReadContext(ctx, relabelIndexPath(root, head), 4096)
	if err != nil || !bytes.Equal(raw, expected) {
		return fmt.Errorf("relabel stage pointer differs from immutable index")
	}
	return nil
}

// Recovery may be looking at the acknowledged prefix immediately before the
// pending index was written. A new page may be missing or present but empty.
func verifyRelabelIndexLayout(ctx context.Context, root string, head relabelStageHead, missingTail bool) error {
	if head.Version < 3 {
		indices, err := researchReadDirContext(ctx, filepath.Join(root, "versions"))
		count := head.Sequence
		if missingTail {
			count--
		}
		if err != nil || len(indices) != count {
			return fmt.Errorf("relabel stage index/tail mismatch")
		}
		for i, entry := range indices {
			if entry.Name() != fmt.Sprintf("%06d.json", i+1) || !entry.Type().IsRegular() {
				return fmt.Errorf("invalid relabel stage index")
			}
		}
		return nil
	}

	page, count := relabelPage(head)
	firstSequence := head.Sequence - count + 1
	if missingTail {
		count--
	}
	if head.LegacyCount > 0 {
		legacy := head
		legacy.Version, legacy.Sequence, legacy.LegacyCount = 2, head.LegacyCount, 0
		if err := verifyRelabelIndexBoundary(ctx, root, legacy); err != nil {
			return err
		}
	}
	ledger := filepath.Join(root, "ledger")
	pages, err := researchReadDirContext(ctx, ledger)
	if page == 0 && count == 0 && os.IsNotExist(err) {
		return nil
	}
	if err != nil || len(pages) != page+1 && !(len(pages) == page && count == 0) {
		return fmt.Errorf("relabel stage ledger/tail mismatch")
	}
	for i, entry := range pages {
		if entry.Name() != relabelPageName(i) || !entry.IsDir() {
			return fmt.Errorf("invalid relabel stage ledger page")
		}
	}
	// Older checkpoints remain in their pages. The active page and the
	// preceding page's boundary are the indexes needed to resume a cursor.
	if page > 0 {
		previous := head
		previous.Sequence = firstSequence - 1
		if err := verifyRelabelIndexBoundary(ctx, root, previous); err != nil {
			return err
		}
	}
	if len(pages) == page {
		return nil
	}
	indices, err := researchReadDirContext(ctx, filepath.Join(ledger, relabelPageName(page)))
	if err != nil || len(indices) != count {
		return fmt.Errorf("relabel stage page/tail mismatch")
	}
	for i, entry := range indices {
		if entry.Name() != relabelIndexName(firstSequence+i) || !entry.Type().IsRegular() {
			return fmt.Errorf("invalid relabel stage index")
		}
	}
	return nil
}

func verifyRelabelIndexBoundary(ctx context.Context, root string, expected relabelStageHead) error {
	raw, err := trainingReadContext(ctx, relabelIndexPath(root, expected), 4096)
	var boundary relabelStageHead
	if err != nil || trainingJSON(raw, &boundary) != nil || !validRelabelHead(boundary) ||
		(boundary.Version == 3) != (expected.Version == 3) || boundary.Sequence != expected.Sequence ||
		boundary.Storage != expected.Storage || boundary.LegacyCount != expected.LegacyCount {
		return fmt.Errorf("relabel stage preceding index boundary unavailable")
	}
	return nil
}
