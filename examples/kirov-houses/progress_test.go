package kirovhouses

import (
	"context"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSourceCompletionIsReportedBeforeOtherSourceReturns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	secondCanReturn := make(chan struct{})
	firstEnded := false
	events := []SourceProgress{}
	out, err := scanParallel(ctx, func(report SourceProgress) {
		events = append(events, report)
		if report.Source == "m2bomber" {
			firstEnded = true
			close(secondCanReturn)
		}
	}, func(context.Context) (al.Inputs, error) {
		return al.Inputs{"rows": []any{al.Inputs{"id": "test"}}, "cards_checked": int64(1), "card_errors": int64(0), "coverage_limited": false}, nil
	}, func(ctx context.Context) (al.Inputs, error) {
		select {
		case <-secondCanReturn:
			return nil, al.Reject(al.Unavailable)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if err != nil || !firstEnded || len(events) != 2 || events[0].Status != "read" || events[0].Candidates != 1 ||
		events[1].Source != "mirkvartir" || events[1].Status != "unavailable" ||
		out["coverage_limited"] != true || len(out["rows"].([]any)) != 1 {
		t.Fatal(out, err, events)
	}
}
