package kirovhouses

import (
	"context"
	"reflect"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func reportScopedParallel(ctx context.Context, specs []sourceDoc, first, second getPublic, pause func(context.Context) error,
	program combinedProgram, notify func(SourceProgress)) (al.Inputs, error) {
	raw, sessions, e := executeScopedParallel(ctx, specs, first, second, pause, program)
	if e != nil {
		return nil, e
	}
	return measuredParallelReport(raw, specs, sessions, notify)
}

func measuredParallelReport(raw al.Inputs, specs []sourceDoc, sessions map[string]*scopedReadSession, notify func(SourceProgress)) (al.Inputs, error) {
	branches, ok := raw["branches"].(al.Inputs)
	if !ok || len(branches) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	results := []any{}
	sources := al.Inputs{}
	var checked, failed int64
	limited, success := false, false
	for _, spec := range []sourceDoc{specs[1], specs[3]} {
		key := "main"
		if spec.site == "mirkvartir" {
			key = "mirkvartir"
		}
		branch, bok := branches[key].(al.Inputs)
		attempt, aok := branch["result"].(al.Inputs)
		okBranch, typed := attempt["ok"].(bool)
		if !bok || !aok || !typed {
			return nil, al.Reject(al.Invalid)
		}
		session := sessions[spec.anchor]
		event := SourceProgress{Source: spec.site, Status: "unavailable"}
		code, codeOK := attempt["code"].(string)
		if !codeOK || okBranch != (code == "") {
			return nil, al.Reject(al.Invalid)
		}
		if okBranch {
			value, vok := attempt["value"].(al.Inputs)
			if !vok {
				return nil, al.Reject(al.Invalid)
			}
			rows, good, bad, capHit, err := checkedSource(spec, session, value)
			if err != nil && !al.Is(err, al.Unavailable) {
				return nil, err
			}
			if err == nil {
				success = true
				results = append(results, rows...)
				checked += int64(good + bad)
				failed += int64(bad)
				limited = limited || capHit
				counters := documentCounters{CatalogFetched: int64(session.pagesFetched), CatalogParsed: int64(session.pages), CardFetched: int64(session.cardsFetched), CardParsed: int64(good)}
				event.Status = "read"
				event.Candidates = int64(len(rows))
				event.DocumentSteps = counters.report()
				sources[spec.site] = al.Inputs{"status": "read", "cards_checked": int64(good + bad), "limited": capHit, "document_steps": event.DocumentSteps}
			} else {
				code = string(al.Unavailable)
			}
		}
		if event.Status != "read" {
			limited = true
			sources[spec.site] = al.Inputs{"status": "unavailable", "code": code}
		}
		if notify != nil {
			notify(event)
		}
	}
	if !success {
		return nil, al.Reject(al.Unavailable)
	}
	return al.Inputs{"rows": results, "cards_checked": checked, "card_errors": failed, "coverage_limited": limited, "sources": sources}, nil
}

func checkedSource(spec sourceDoc, session *scopedReadSession, value al.Inputs) ([]any, int, int, bool, error) {
	claimed, rok := value["rows"].([]any)
	cards, cok := value["cards"].([]any)
	limited, lok := value["limited"].(bool)
	if !rok || !cok || !lok || len(cards) != session.cards || session.pages == 0 {
		return nil, 0, 0, false, al.Reject(al.Invalid)
	}
	rows := []any{}
	seen := map[string]bool{}
	parsed, failed := 0, 0
	for _, r := range cards {
		item, ok := r.(al.Inputs)
		url, uok := item["id"].(string)
		path, pok := strings.CutPrefix(url, spec.anchor)
		if !ok || !uok || !pok || !session.seenCards[path] || seen[path] {
			return nil, 0, 0, false, al.Reject(al.Invalid)
		}
		seen[path] = true
		if code, bad := item["error"].(string); bad {
			if spec.site != "m2bomber" || code == "" || len(item) != 2 {
				return nil, 0, 0, false, al.Reject(al.Invalid)
			}
			failed++
			continue
		}
		tuple, vok := item["value"].(al.Inputs)
		doc, dok := tuple["card"].(al.Inputs)
		if !vok || !dok {
			return nil, 0, 0, false, al.Reject(al.Invalid)
		}
		if spec.site == "mirkvartir" {
			doc, dok = doc["result"].(al.Inputs)
			if !dok {
				return nil, 0, 0, false, al.Reject(al.Invalid)
			}
		}
		if e := spec.verifyCardResult(url, path, doc); e != nil {
			return nil, 0, 0, false, e
		}
		parsed++
		if record, ok := doc["record"].(al.Inputs); ok {
			rows = append(rows, record)
		}
	}
	if !reflect.DeepEqual(rows, claimed) {
		return nil, 0, 0, false, al.Reject(al.Invalid)
	}
	if parsed == 0 && (failed > 0 || spec.site == "m2bomber") {
		return nil, 0, 0, false, al.Reject(al.Unavailable)
	}
	return rows, parsed, failed, limited || failed > 0, nil
}
