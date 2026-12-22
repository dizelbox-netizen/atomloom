package std

import (
	"cmp"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	observationMaxRows   = 1024
	observationMaxIDs    = 8192
	observationMaxVisits = 1 << 18
	observationMaxLabel  = 256
	observationMaxOutput = 1 << 20
)

type observationSubject struct{ scope, id string }
type observationReport struct {
	at       int64
	complete bool
	seen     map[string]bool
}

func registerObservationHistory(r *al.Registry) error {
	return add(r, "records.observation_history", al.Ports{"subjects": al.Records, "reports": al.Records}, al.Records, observationHistory)
}

func observationLabel(value any) (string, error) {
	s, ok := value.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > observationMaxLabel {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}

func observationHistory(in al.Inputs) (any, error) {
	subjects, reports := in["subjects"].([]any), in["reports"].([]any)
	if len(subjects) > observationMaxRows || len(reports) > observationMaxRows {
		return nil, al.Reject(al.Limit)
	}
	input := make([]observationSubject, 0, len(subjects))
	subjectSet := make(map[observationSubject]bool, len(subjects))
	counts := map[string]int{}
	for _, v := range subjects {
		row := v.(al.Inputs)
		if len(row) != 2 {
			return bad()
		}
		scope, e := observationLabel(row["scope"])
		if e != nil {
			return nil, e
		}
		id, e := observationLabel(row["id"])
		if e != nil {
			return nil, e
		}
		s := observationSubject{scope, id}
		if subjectSet[s] {
			return nil, al.Reject(al.Conflict)
		}
		subjectSet[s] = true
		input = append(input, s)
		counts[scope]++
	}
	type timedScope struct {
		scope string
		at    int64
	}
	reportSet := make(map[timedScope]bool, len(reports))
	byScope := make(map[string][]observationReport)
	totalIDs, visits := 0, 0
	for _, v := range reports {
		row := v.(al.Inputs)
		if len(row) != 4 {
			return bad()
		}
		scope, e := observationLabel(row["scope"])
		if e != nil {
			return nil, e
		}
		at, aOK := row["at"].(int64)
		complete, cOK := row["complete"].(bool)
		raw, uOK := row["seen"].([]any)
		if !aOK || !cOK || !uOK {
			return bad()
		}
		totalIDs += len(raw)
		visits += counts[scope]
		if totalIDs > observationMaxIDs || visits > observationMaxVisits {
			return nil, al.Reject(al.Limit)
		}
		k := timedScope{scope, at}
		if reportSet[k] {
			return nil, al.Reject(al.Conflict)
		}
		reportSet[k] = true
		seen := make(map[string]bool, len(raw))
		for _, value := range raw {
			id, e := observationLabel(value)
			if e != nil {
				return nil, e
			}
			if seen[id] {
				return nil, al.Reject(al.Conflict)
			}
			seen[id] = true
		}
		if counts[scope] != 0 {
			byScope[scope] = append(byScope[scope], observationReport{at, complete, seen})
		}
	}
	for _, group := range byScope {
		slices.SortFunc(group, func(a, b observationReport) int { return cmp.Compare(a.at, b.at) })
	}
	out := make([]any, 0, len(input))
	size := 2
	for _, sub := range input {
		var first, last, latest any
		var completeMiss, partialMiss int64
		evidence := "no_reports"
		for _, report := range byScope[sub.scope] {
			latest = report.at
			switch {
			case report.seen[sub.id]:
				if first == nil {
					first = report.at
				}
				last = report.at
				completeMiss, partialMiss = 0, 0
				evidence = "seen"
			case report.complete:
				if last != nil {
					completeMiss++
					evidence = "not_seen_complete"
				} else {
					evidence = "no_positive_baseline"
				}
			default:
				if last != nil {
					partialMiss++
				}
				evidence = "unknown_partial"
			}
		}
		row := al.Inputs{"scope": sub.scope, "id": sub.id, "first_seen": first, "last_seen": last,
			"latest_report_at": latest, "latest_evidence": evidence,
			"complete_misses_after_seen": completeMiss, "partial_misses_after_seen": partialMiss}
		b, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(b)
		if len(out) > 0 {
			size++
		}
		if size > observationMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
