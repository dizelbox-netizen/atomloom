package webdata

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func conditionalFields(method string, req, current, response []any, status, body int64) al.Inputs {
	return al.Inputs{"method": method, "request_values": req, "current_values": current, "response_values": response, "status": status, "body_bytes": body}
}

func TestSavedConditionalResponseCrossProduct(t *testing.T) {
	const tag = `"private-current"`
	const weak = `W/"private-current"`
	current := []any{tag}
	type request struct {
		header, basis string
		expected      int64
	}
	for _, req := range []request{
		{`"other", W/"private-current"`, "weak", 304},
		{`"private-CURRENT"`, "none", 200},
		{" \t*\t ", "wildcard", 304},
		{`"private-current,part","other"`, "none", 200},
	} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, s := range []int64{200, 304} {
				for _, body := range []int64{0, 1, math.MaxInt64} {
					for i, response := range []string{" \t" + tag + " ", weak, `"other"`} {
						in := conditionalFields(method, []any{req.header}, current, []any{response}, s, body)
						// Independent truth table: HEAD always forbids body
						// bytes; GET allows them only with observed status 200.
						bodyAllowed := method == "GET" && s == 200
						bodyOK := body == 0 || bodyAllowed
						statusOK := s == req.expected
						want := al.Inputs{"condition_matched": req.expected == 304, "match_basis": req.basis,
							"expected_status": req.expected, "status_consistent": statusOK, "etag_consistent": i == 0,
							"body_consistent": bodyOK, "consistent": statusOK && i == 0 && bodyOK}
						got, err := auditSavedConditionalResponse(t.Context(), in)
						if err != nil || !reflect.DeepEqual(got, want) {
							t.Fatal("conditional receipt mismatch", method, s, body, i, err)
						}
						raw, e := json.Marshal(got)
						if e != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "other") {
							t.Fatal("opaque metadata escaped")
						}
					}
				}
			}
		}
	}
	// Weak response metadata is consistent when the current tag is weak too.
	got, err := auditSavedConditionalResponse(t.Context(), conditionalFields("HEAD", []any{tag}, []any{weak}, []any{weak}, 304, 0))
	if err != nil || got.(al.Inputs)["consistent"] != true {
		t.Fatal("weak metadata identity should pass", err)
	}
}

func TestSavedConditionalResponseRejectsMalformedWhole(t *testing.T) {
	valid := []any{`"private"`}
	base := func() al.Inputs { return conditionalFields("GET", valid, valid, valid, 304, 0) }
	for _, tt := range []struct {
		key   string
		value any
		code  al.Code
	}{
		{"method", "POST", al.Invalid}, {"method", "get", al.Invalid}, {"status", int64(206), al.Invalid},
		{"status", int64(412), al.Invalid}, {"status", "304", al.Invalid}, {"body_bytes", int64(-1), al.Invalid},
		{"current_values", []any{}, al.Invalid}, {"response_values", []any{}, al.Invalid},
		{"response_values", []any{`"private"`, `"other"`}, al.Invalid},
		{"request_values", []any{`"private"`, `"private"`}, al.Invalid},
		{"current_values", []any{`"private"`, `"private"`}, al.Invalid},
		{"response_values", []any{`w/"private"`}, al.Invalid}, {"current_values", []any{`"with space"`}, al.Invalid},
		{"request_values", []any{}, al.Invalid}, {"request_values", []any{`*,"private"`}, al.Invalid},
		{"request_values", []any{`"private",`}, al.Invalid},
		{"request_values", []any{strings.Repeat(" ", savedValidatorFieldBytes) + `"private"`}, al.Limit},
		{"current_values", []any{`"` + strings.Repeat("a", savedValidatorOpaqueMax+1) + `"`}, al.Limit},
		{"response_values", []any{strings.Repeat(" ", savedValidatorFieldBytes) + `"private"`}, al.Limit},
		{"request_values", []any{strings.Repeat(`"private",`, savedValidatorListMax) + `"other"`}, al.Limit},
	} {
		in := base()
		in[tt.key] = tt.value
		if got, err := auditSavedConditionalResponse(t.Context(), in); got != nil || !al.Is(err, tt.code) || strings.Contains(err.Error(), "private") {
			t.Fatal("expected typed whole-result refusal", tt.key, tt.code)
		}
	}
	in := base()
	in["private_extra"] = "untrusted"
	delete(in, "method")
	if got, err := auditSavedConditionalResponse(t.Context(), in); got != nil || !al.Is(err, al.Invalid) {
		t.Fatal("ignored unexpected input key", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := auditSavedConditionalResponse(ctx, base()); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
}

func TestSavedConditionalResponseExistingParserCaps(t *testing.T) {
	tag := `"` + strings.Repeat("a", savedValidatorOpaqueMax) + `"`
	list := strings.Repeat(`"other",`, savedValidatorListMax-1) + tag
	list = strings.Repeat(" ", savedValidatorFieldBytes-len(list)) + list
	paddedTag := strings.Repeat(" ", savedValidatorFieldBytes-len(tag)) + tag
	got, err := auditSavedConditionalResponse(t.Context(), conditionalFields("GET", []any{list}, []any{paddedTag}, []any{paddedTag}, 304, 0))
	if err != nil || got.(al.Inputs)["consistent"] != true {
		t.Fatal("combined exact parser caps refused", err)
	}
}
