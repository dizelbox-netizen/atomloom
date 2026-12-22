package lab

import (
	"context"
	"maps"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxAvailabilityRequestBytes = 256

type AvailabilityRelation string

const (
	AvailabilityUsable  AvailabilityRelation = "available_minus_blocked"
	AvailabilityOverlap AvailabilityRelation = "overlap"
)

// AvailabilityIntent is a closed semantic frame. It contains no proposed
// formula, atom names, input values, paths, or execution authority.
type AvailabilityIntent struct {
	Schema   int                  `json:"schema"`
	Relation AvailabilityRelation `json:"relation"`
	Count    bool                 `json:"count"`
}

// AvailabilityIntentSemantics describes the static set operation, not any
// actual data or a promise to execute it.
type AvailabilityIntentSemantics struct {
	Rule         string            `json:"rule"`
	Operands     map[string]string `json:"operands"`
	Boundary     string            `json:"boundary"`
	Units        string            `json:"units"`
	Explanation  string            `json:"explanation"`
	CountMeaning string            `json:"count_meaning,omitempty"`
}

// AvailabilityIntentReview is detached compiler metadata. Clarification
// responses include no formula; a review candidate is never applied or run
// by this API.
type AvailabilityIntentReview struct {
	Status     string                       `json:"status"`
	Intent     *AvailabilityIntent          `json:"intent,omitempty"`
	Semantics  *AvailabilityIntentSemantics `json:"semantics,omitempty"`
	PlanSHA256 string                       `json:"plan_sha256,omitempty"`
	Canonical  string                       `json:"canonical,omitempty"`
}

// ParseAvailabilityRequest recognizes only four full English/Russian base
// phrases and the matching-language optional count clause. Case and a final
// period are ignored. Unknown, mixed or extra text abstains without echo.
func ParseAvailabilityRequest(text string) (AvailabilityIntent, bool, error) {
	if len(text) > MaxAvailabilityRequestBytes {
		return AvailabilityIntent{}, false, al.Reject(al.Limit)
	}
	if !utf8.ValidString(text) {
		return AvailabilityIntent{}, false, al.Reject(al.Invalid)
	}
	text = strings.TrimSuffix(strings.ToLower(strings.Trim(text, " ")), ".")
	for _, phrase := range [...]struct {
		base, suffix string
		relation     AvailabilityRelation
	}{
		{"show usable windows", " and count them", AvailabilityUsable},
		{"show conflicting windows", " and count them", AvailabilityOverlap},
		{"покажи доступные интервалы", " и посчитай их", AvailabilityUsable},
		{"покажи конфликтующие интервалы", " и посчитай их", AvailabilityOverlap},
	} {
		if text == phrase.base || text == phrase.base+phrase.suffix {
			return AvailabilityIntent{Schema: 1, Relation: phrase.relation, Count: text != phrase.base}, true, nil
		}
	}
	return AvailabilityIntent{}, false, nil
}

func availabilityReviewAtom(s al.Snapshot, exact string, inputs al.Ports, output al.Kind) error {
	spec, exists := s.Lookup(exact)
	if !exists {
		return al.Reject(al.Version)
	}
	if spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
		return al.Reject(al.Denied)
	}
	if !maps.Equal(spec.Inputs, inputs) || spec.Output != output {
		return al.Reject(al.Conflict)
	}
	return nil
}

// ReviewAvailabilityIntent lowers a closed frame to a fixed ordinary pure
// plan. It checks the exact local catalog and compiles without invoking it.
func ReviewAvailabilityIntent(ctx context.Context, s al.Snapshot, intent AvailabilityIntent) (AvailabilityIntentReview, error) {
	var empty AvailabilityIntentReview
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	if intent.Schema != 1 {
		return empty, al.Reject(al.Invalid)
	}
	semantics := AvailabilityIntentSemantics{
		Rule:     string(intent.Relation),
		Boundary: "start_inclusive_end_exclusive",
		Units:    "same_coordinate_units",
	}
	var op string
	var a, b string
	switch intent.Relation {
	case AvailabilityUsable:
		op, a, b = "time.interval_subtract@1.0.0", "base", "remove"
		semantics.Explanation = "Remove blocked coverage from available coverage."
	case AvailabilityOverlap:
		op, a, b = "time.interval_intersection@1.0.0", "left", "right"
		semantics.Explanation = "Keep only coverage shared by available and blocked windows."
	default:
		return empty, al.Reject(al.Invalid)
	}
	semantics.Operands = map[string]string{a: "available", b: "blocked"}
	if err := availabilityReviewAtom(s, op, al.Ports{a: al.Records, b: al.Records}, al.Records); err != nil {
		return empty, err
	}
	f := al.New("availability_intent", al.Ports{"available": al.Records, "blocked": al.Records})
	windows := f.Add("windows", op, al.Args{a: al.Ref("inputs.available"), b: al.Ref("inputs.blocked")})
	f.Outputs["windows"] = windows
	if intent.Count {
		const count = "records.count@1.0.0"
		if err := availabilityReviewAtom(s, count, al.Ports{"rows": al.Records}, al.Int); err != nil {
			return empty, err
		}
		f.Outputs["count"] = f.Add("count", count, al.Args{"rows": windows})
		semantics.CountMeaning = "Number of normalized result windows."
	}
	p, err := al.Compile(s, f)
	if err != nil {
		return empty, err
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	return AvailabilityIntentReview{
		Status: "review_candidate", Intent: &intent, Semantics: &semantics,
		PlanSHA256: p.Hash(), Canonical: string(p.Canonical()),
	}, nil
}

// ReviewAvailabilityRequest parses the fixed language and compiles only
// recognized requests. Abstention is a normal outcome, not a native error.
func ReviewAvailabilityRequest(ctx context.Context, s al.Snapshot, text string) (AvailabilityIntentReview, error) {
	if ctx.Err() != nil {
		return AvailabilityIntentReview{}, al.Reject(al.Canceled)
	}
	intent, ok, err := ParseAvailabilityRequest(text)
	if err != nil {
		return AvailabilityIntentReview{}, err
	}
	if !ok {
		return AvailabilityIntentReview{Status: "needs_clarification"}, nil
	}
	return ReviewAvailabilityIntent(ctx, s, intent)
}
