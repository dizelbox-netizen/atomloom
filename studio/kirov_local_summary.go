package studio

import (
	"encoding/json"
	"strconv"
	"sync"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
	batch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
)

const kirovLocalSummaryKey = "kirov_local_summary"
const kirovLocalCoverage = "partial_saved_cards"
const kirovLocalSummaryRows = 10
const kirovLocalSummaryMax = 256

var kirovSummarySources = sync.OnceValues(func() (string, string) {
	pair, _, _ := replay.Fixture()
	many, _ := batch.Bundle()
	return pair, many
})

type kirovSummaryPrice struct {
	Source string `json:"source"`
	Price  string `json:"price_rub"`
}

type kirovSummaryChange struct {
	Source string `json:"source"`
	Before string `json:"before_price_rub"`
	After  string `json:"after_price_rub"`
}

type kirovSummaryGroup[T any] struct {
	Total int `json:"total"`
	Rows  []T `json:"rows"`
}

type kirovLocalSummary struct {
	Schema     int                                   `json:"schema"`
	Profile    string                                `json:"profile"`
	Coverage   string                                `json:"coverage"`
	New        kirovSummaryGroup[kirovSummaryPrice]  `json:"new"`
	Changes    kirovSummaryGroup[kirovSummaryChange] `json:"price_changes"`
	Unobserved kirovSummaryGroup[kirovSummaryPrice]  `json:"unobserved"`
}

// kirovLocalProfile accepts only the exact two stock authored sources, never
// another bundle that merely exposes similarly named outputs.
func kirovLocalProfile(source string, bundle bool, graph graphView) string {
	if !bundle || source == "" || graph.Outputs["new"] != al.Records ||
		graph.Outputs["price_changes"] != al.Records || graph.Outputs["unobserved"] != al.Records ||
		graph.Outputs["next_snapshot"] != al.Records {
		return ""
	}
	pair, many := kirovSummarySources()
	refs := graph.OutputRefs
	switch {
	case source == pair && refs["new"] == "steps.arrivals" && refs["price_changes"] == "steps.prices" &&
		refs["unobserved"] == "steps.unmatched" && refs["next_snapshot"] == "steps.snapshot_next":
		return "two_saved_cards"
	case source == many && refs["new"] == "steps.new" && refs["price_changes"] == "steps.price_changes" &&
		refs["unobserved"] == "steps.unobserved" && refs["next_snapshot"] == "steps.next_snapshot" &&
		graph.Outputs["coverage"] == al.String && refs["coverage"] == "steps.coverage" &&
		graph.Outputs["card_outcomes"] == al.Records && refs["card_outcomes"] == "steps.source_outcomes":
		return "saved_card_batch"
	default:
		return ""
	}
}

func kirovSummarySource(row al.Inputs) string {
	source, _ := row["source"].(string)
	switch source {
	case "m2bomber", "mirkvartir":
		return source
	}
	return ""
}

func kirovSummaryRUB(row al.Inputs, field string) string {
	n, ok := row[field].(int64)
	if !ok || n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func kirovSummaryProject[T any](raw any, format func(al.Inputs) (T, bool)) (kirovSummaryGroup[T], bool) {
	rows, ok := raw.([]any)
	if !ok || rows == nil || len(rows) > kirovLocalSummaryMax {
		return kirovSummaryGroup[T]{}, false
	}
	out := kirovSummaryGroup[T]{Total: len(rows), Rows: make([]T, 0, min(len(rows), kirovLocalSummaryRows))}
	// Preserve the formula's native row order. Validate also rows not displayed
	// so detached counts describe only the supported typed result shape.
	for i, value := range rows {
		row, ok := value.(al.Inputs)
		if !ok {
			return kirovSummaryGroup[T]{}, false
		}
		item, ok := format(row)
		if !ok {
			return kirovSummaryGroup[T]{}, false
		}
		if i < kirovLocalSummaryRows {
			out.Rows = append(out.Rows, item)
		}
	}
	return out, true
}

func describeKirovLocalResult(profile string, output al.Inputs) *kirovLocalSummary {
	if profile != "two_saved_cards" && profile != "saved_card_batch" ||
		profile == "saved_card_batch" && output["coverage"] != kirovLocalCoverage {
		return nil
	}
	summary := &kirovLocalSummary{Schema: 1, Profile: profile, Coverage: kirovLocalCoverage}
	priceRow := func(row al.Inputs) (kirovSummaryPrice, bool) {
		v := kirovSummaryPrice{kirovSummarySource(row), kirovSummaryRUB(row, "price_rub")}
		return v, v.Source != "" && v.Price != ""
	}
	changeRow := func(row al.Inputs) (kirovSummaryChange, bool) {
		v := kirovSummaryChange{kirovSummarySource(row), kirovSummaryRUB(row, "before_price_rub"), kirovSummaryRUB(row, "after_price_rub")}
		return v, v.Source != "" && v.Before != "" && v.After != "" && v.Before != v.After
	}
	var ok bool
	if summary.New, ok = kirovSummaryProject(output["new"], priceRow); !ok {
		return nil
	}
	if summary.Changes, ok = kirovSummaryProject(output["price_changes"], changeRow); !ok {
		return nil
	}
	if summary.Unobserved, ok = kirovSummaryProject(output["unobserved"], priceRow); !ok {
		return nil
	}
	return summary
}

// A bounded optional projection never changes raw successful output.
func attachKirovLocalSummary(reply al.Inputs, summary *kirovLocalSummary) {
	if summary == nil {
		return
	}
	reply[kirovLocalSummaryKey] = summary
	if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
		delete(reply, kirovLocalSummaryKey)
	}
}
