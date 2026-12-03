package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const researchReviewSchema = "research-explicit-abandonment-v1"
const researchReviewBytes = 64 << 10

type researchReviewDecision struct {
	Schema   string                 `json:"schema"`
	Sequence int                    `json:"sequence"`
	Previous string                 `json:"previous,omitempty"`
	Proposal researchReviewEvidence `json:"proposal"`
	ID       string                 `json:"proposal_id"`
	At       time.Time              `json:"at"`
	Reason   string                 `json:"reason"`
	Action   string                 `json:"action"`
}

func researchReviewRoot(cfg Config) string {
	return filepath.Join(dailyBarrierRoot(cfg), "reviews")
}
func researchReviewObject(cfg Config, id string) string {
	return filepath.Join(researchReviewRoot(cfg), "objects", id[:2], id)
}
func researchReviewIndex(cfg Config, n int) string {
	return filepath.Join(researchReviewRoot(cfg), "events", fmt.Sprintf("%06d", n))
}
func readResearchReviewDecision(ctx context.Context, cfg Config, id string) (*researchReviewDecision, error) {
	if !trainingDigest(id) {
		return nil, fmt.Errorf("invalid research review reference")
	}
	raw, err := trainingReadContext(ctx, researchReviewObject(cfg, id), researchReviewBytes)
	if err != nil {
		return nil, err
	}
	var v researchReviewDecision
	if trainingHash(raw) != id || trainingJSON(raw, &v) != nil || v.Schema != researchReviewSchema || v.Action != "abandon_without_success" || v.Sequence < 1 || v.Sequence > dailyJobMaxEvents || v.Sequence == 1 && v.Previous != "" || v.Sequence > 1 && !trainingDigest(v.Previous) || v.At.IsZero() || v.At.After(time.Now()) || !validResearchReviewReason(v.Reason) || v.Proposal.Storage != rawStorageID(cfg) || validateResearchReviewEvidence(v.Proposal) != nil || v.ID != researchReviewProposalID(v.Proposal) {
		return nil, fmt.Errorf("invalid or changed research review decision")
	}
	return &v, nil
}

// One barrier head commits this immutable sequence. A single indexed successor
// is recognized only by an explicit review retry; ordinary workers reject it.
// Unindexed objects never grant authority and are retained after interruption.
func readResearchReviewLog(ctx context.Context, cfg Config, barrier *dailyJobBarrier, pendingAllowed bool) ([]*researchReviewDecision, []string, error) {
	count, last := 0, ""
	if barrier != nil {
		count, last = barrier.ReviewSequence, barrier.ReviewID
	}
	if count < 0 || count > dailyJobMaxEvents || (count == 0) != (last == "") || last != "" && !trainingDigest(last) {
		return nil, nil, fmt.Errorf("invalid research review head")
	}
	root := filepath.Join(researchReviewRoot(cfg), "events")
	if err := dailySafeDirectory(root); err != nil {
		return nil, nil, err
	}
	dir, err := os.Open(root)
	if os.IsNotExist(err) && count == 0 {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	entries, err := dir.ReadDir(dailyJobMaxEvents + 1)
	dir.Close()
	if err != nil && err != io.EOF {
		return nil, nil, err
	}
	if len(entries) != count && !(pendingAllowed && len(entries) == count+1 && count < dailyJobMaxEvents) {
		return nil, nil, fmt.Errorf("research review index tail or rollback; explicit review required")
	}
	for _, entry := range entries {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return nil, nil, err
		}
		var n int
		if _, err := fmt.Sscanf(entry.Name(), "%d", &n); err != nil || n < 1 || n > len(entries) || entry.Name() != fmt.Sprintf("%06d", n) || !entry.Type().IsRegular() {
			return nil, nil, fmt.Errorf("invalid research review index")
		}
	}
	var decisions []*researchReviewDecision
	var ids []string
	previous := ""
	var previousAt time.Time
	for n := 1; n <= len(entries); n++ {
		raw, err := trainingReadContext(ctx, researchReviewIndex(cfg, n), 128)
		if err != nil {
			return nil, nil, err
		}
		if len(raw) != 65 || raw[64] != '\n' || !trainingDigest(string(raw[:64])) {
			return nil, nil, fmt.Errorf("invalid research review index reference")
		}
		id := string(raw[:64])
		d, err := readResearchReviewDecision(ctx, cfg, id)
		if err != nil {
			return nil, nil, err
		}
		if d.Sequence != n || d.Previous != previous || d.At.Before(previousAt) || n <= count && n == count && id != last || d.Proposal.Before.ReviewSequence != n-1 || d.Proposal.Before.ReviewID != previous {
			return nil, nil, fmt.Errorf("research review chain mismatch")
		}
		decisions, ids = append(decisions, d), append(ids, id)
		previous, previousAt = id, d.At
	}
	return decisions, ids, nil
}

// A new start may cross exactly one reviewed old boundary. Staged/unindexed
// objects, another date/attempt/head, or a reused reference cannot authorize it.
func committedResearchReview(ctx context.Context, cfg Config, day, attempt, last, ref string, sequence int) (*researchReviewDecision, error) {
	barrier, err := readDailyBarrier(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// Inspection of a later explicit decision also validates historical starts.
	// Its single pending successor must not hide the already committed prefix.
	// Never grant that pending decision authority: only the barrier's prefix is
	// searchable here. Ordinary worker admission still rejects any pending tail.
	decisions, ids, err := readResearchReviewLog(ctx, cfg, barrier, true)
	if err != nil {
		return nil, err
	}
	committed := 0
	if barrier != nil {
		committed = barrier.ReviewSequence
	}
	for i, d := range decisions {
		if i < committed && ids[i] == ref && d.Proposal.Day == day && d.Proposal.Attempt == attempt && d.Proposal.DayHead.Last == last && d.Proposal.DayHead.Count == sequence {
			return d, nil
		}
	}
	return nil, fmt.Errorf("exact committed research review unavailable")
}

func researchReviewedBoundary(ctx context.Context, cfg Config, view *dailyJobView) (string, error) {
	barrier, err := readDailyBarrier(ctx, cfg)
	if err != nil {
		return "", err
	}
	decisions, ids, err := readResearchReviewLog(ctx, cfg, barrier, false)
	if err != nil {
		return "", err
	}
	for i := len(decisions) - 1; i >= 0; i-- {
		p := decisions[i].Proposal
		if p.Day == view.head.Day && p.Attempt == view.start.Attempt && p.DayHead == view.head {
			return ids[i], nil
		}
	}
	return "", nil
}

// Preserve the review chain even in old callers that construct a new terminal
// barrier without copying its predecessor. Only an exact indexed explicit
// decision can advance this reference; ordinary writers cannot reset it.
func inheritResearchReview(cfg Config, next *dailyJobBarrier, required bool) error {
	raw, err := trainingRead(filepath.Join(dailyBarrierRoot(cfg), "current.json"), 2048)
	if os.IsNotExist(err) {
		if required {
			return fmt.Errorf("existing research barrier disappeared before commit")
		}
		return nil
	}
	if err != nil {
		return err
	}
	var current dailyJobBarrier
	if trainingJSON(raw, &current) != nil {
		return fmt.Errorf("current research barrier cannot be replaced")
	}
	validated, err := readDailyBarrier(context.Background(), cfg)
	if err != nil || validated == nil || *validated != current {
		return fmt.Errorf("current research barrier is invalid or changed")
	}
	if next.ReviewSequence == 0 && next.ReviewID == "" {
		next.ReviewSequence, next.ReviewID = current.ReviewSequence, current.ReviewID
	}
	if next.ReviewSequence == current.ReviewSequence && next.ReviewID == current.ReviewID {
		return nil
	}
	if next.State != "reviewed" || next.ReviewSequence != current.ReviewSequence+1 {
		return fmt.Errorf("research review head cannot be reset or replaced")
	}
	d, err := readResearchReviewDecision(context.Background(), cfg, next.ReviewID)
	if err != nil || d.Sequence != next.ReviewSequence || d.Previous != current.ReviewID || d.Proposal.BarrierSHA256 != trainingHash(raw) || d.Proposal.Day != next.Day || d.Proposal.Attempt != next.Attempt || d.Proposal.DayHead.Last != next.Event {
		return fmt.Errorf("research review commit differs from exact predecessor")
	}
	index, err := trainingRead(researchReviewIndex(cfg, d.Sequence), 128)
	if err != nil || string(index) != next.ReviewID+"\n" {
		return fmt.Errorf("research review decision not durably indexed")
	}
	return nil
}

func researchReviewProposalID(v researchReviewEvidence) string {
	raw, _ := json.Marshal(v)
	return trainingHash(raw)
}
