package candlevolume

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// VisitCommitted reads selected receipts in the requested order from one
// committed journal, including a day directory of DailyStore. It pins the
// published head, checks the full frame chain, and never takes the writer lock
// or touches an uncommitted tail.
func VisitCommitted(ctx context.Context, root string, limits StoreLimits, ids []string, visit func(string, Receipt) error) error {
	if err := validateStoreLimits(ctx, limits); err != nil {
		return err
	}
	if err := storePath(root); err != nil {
		return err
	}
	if len(ids) == 0 || len(ids) > 512 || visit == nil {
		return fmt.Errorf("invalid committed receipt selection")
	}
	offsets := make(map[string]int64, len(ids))
	for _, id := range ids {
		if _, duplicate := offsets[id]; duplicate || !identityPattern.MatchString(id) {
			return fmt.Errorf("invalid or duplicate committed receipt ID")
		}
		offsets[id] = -1
	}
	raw, err := readStoreRegular(filepath.Join(root, "head.json"), 4096)
	if err != nil {
		return err
	}
	var head journalHead
	if storeJSON(raw, &head) != nil || head.Schema != journalSchema ||
		head.Offset <= 0 || head.Offset > limits.MaxBytes || head.Records <= 0 || head.Records > limits.MaxRecords ||
		!identityPattern.MatchString(head.Chain) {
		return fmt.Errorf("invalid committed receipt head")
	}
	path := filepath.Join(root, "receipts.log")
	if err := storePath(path); err != nil {
		return err
	}
	named, err := os.Lstat(path)
	if err != nil || !named.Mode().IsRegular() {
		return fmt.Errorf("committed receipt journal unavailable")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(named, opened) || opened.Size() < head.Offset {
		return fmt.Errorf("committed receipt journal changed")
	}
	reader := Store{root: root, file: file}
	chain := strings.Repeat("0", 64)
	var count int64
	missing := len(ids)
	for offset := int64(0); offset < head.Offset; {
		if err := ctx.Err(); err != nil {
			return err
		}
		if count == head.Records {
			return fmt.Errorf("committed receipt frame count differs")
		}
		payload, next, err := readStoreFrame(file, offset, head.Offset)
		if err != nil {
			return err
		}
		if missing > 0 {
			doc, err := decodeStored(payload)
			if err != nil {
				return err
			}
			if previous, wanted := offsets[doc.ID]; wanted && previous < 0 {
				offsets[doc.ID] = offset
				missing--
			}
		}
		chain = frameChain(chain, payload)
		count++
		offset = next
	}
	if chain != head.Chain || count != head.Records {
		return fmt.Errorf("committed receipt chain differs")
	}
	if missing > 0 {
		return fmt.Errorf("%d selected receipts missing from committed journal", missing)
	}
	for _, id := range ids {
		budget := int64(maxJournalFrame)
		r, err := reader.restore(ctx, offsets[id], head.Offset, 0, &budget)
		if err != nil {
			return err
		}
		if err := visit(id, r.receipt); err != nil {
			return err
		}
	}
	return nil
}
