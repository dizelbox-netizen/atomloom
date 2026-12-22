package studio

import (
	"net/http"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func scheduleNumber(value any) (int64, bool) {
	s, ok := value.(string)
	if !ok || len(s) == 0 || len(s) > 20 {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && strconv.FormatInt(n, 10) == s
}

func schedulePreview(w http.ResponseWriter, m al.Inputs) {
	start, a := scheduleNumber(m["next_due"])
	asOf, b := scheduleNumber(m["as_of"])
	period, c := scheduleNumber(m["period"])
	max, d := scheduleNumber(m["max_slots"])
	policy, e := m["policy"].(string)
	if len(m) != 5 || !a || !b || !c || !d || !e || max < 1 {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if max > process.MaxIntervalPreviewSlots {
		respondError(w, 422, al.Reject(al.Limit))
		return
	}
	plan, err := process.PlanIntervalSlots(start, asOf, period, policy, int(max))
	if err != nil {
		respondError(w, 422, al.Reject(al.CodeOf(err)))
		return
	}
	due := make([]string, 0, len(plan.Due))
	for _, value := range plan.Due {
		due = append(due, strconv.FormatInt(value, 10))
	}
	respondJSON(w, al.Inputs{"due": due, "skipped": strconv.FormatInt(plan.Skipped, 10),
		"next_due": strconv.FormatInt(plan.NextDue, 10), "remaining": strconv.FormatInt(plan.Remaining, 10)})
}
