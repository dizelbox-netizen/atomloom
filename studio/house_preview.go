package studio

import al "github.com/dizelbox-netizen/atomloom"

// Report data availability separately from logical step completion. In this
// exact local scenario a provided snapshot was supplied in the request, not fetched.
func housePreviewSummary(output al.Inputs) al.Inputs {
	registry, ok := output["registry"].(al.Inputs)
	if !ok {
		return nil
	}
	sources, ok := registry["observed_sources"].(int64)
	events, eventsOK := registry["events"].([]any)
	rows, rowsOK := registry["listings"].([]any)
	diagnostics, diagnosticsOK := registry["diagnostics"].(al.Inputs)
	if !ok || sources < 0 || sources > 2 || !eventsOK || !rowsOK || !diagnosticsOK {
		return nil
	}
	statuses := al.Inputs{}
	candidates := 0
	provided := int64(0)
	for _, source := range []string{"avito", "cian"} {
		data, ok := diagnostics[source].(al.Inputs)
		if !ok {
			return nil
		}
		switch data["availability"] {
		case "provided":
			statuses[source] = "provided"
			provided++
		case "not_obtained":
			statuses[source] = "not_obtained"
			items, ok := data["unverified_candidates"].([]any)
			if !ok {
				return nil
			}
			candidates += len(items)
		default:
			return nil
		}
	}
	if provided != sources || (provided == 0 && len(events) != 0) {
		return nil
	}
	return al.Inputs{"sources": statuses, "observed_sources": sources,
		"listing_count": len(rows), "event_count": len(events), "unverified_candidates": candidates}
}
