package webdata

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerSavedConditionalAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "http.audit_saved_conditional_response", Version: "1.0.0",
			Inputs: al.Ports{"method": al.String, "request_values": al.Array, "current_values": al.Array,
				"response_values": al.Array, "status": al.Int, "body_bytes": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditSavedConditionalResponse,
	})
}

func auditSavedConditionalResponse(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	method, m := in["method"].(string)
	request, q := in["request_values"].([]any)
	current, c := in["current_values"].([]any)
	response, r := in["response_values"].([]any)
	status, s := in["status"].(int64)
	bodyBytes, b := in["body_bytes"].(int64)
	if len(in) != 6 || !m || !q || !c || !r || !s || !b ||
		(method != "GET" && method != "HEAD") || (status != 200 && status != 304) || bodyBytes < 0 {
		return nil, al.Reject(al.Invalid)
	}
	currentTag, err := oneSavedEntityTag(current)
	if err != nil {
		return nil, err
	}
	responseTag, err := oneSavedEntityTag(response)
	if err != nil {
		return nil, err
	}
	match, err := matchSavedIfNoneMatch(al.Inputs{"request_values": request, "current_values": current, "exists": true})
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	matched := match.(al.Inputs)["matched"].(bool)
	basis := match.(al.Inputs)["basis"].(string)
	expected := int64(200)
	if matched {
		expected = 304
	}
	statusOK := status == expected
	tagOK := responseTag == currentTag // Metadata, not byte identity.
	bodyOK := (method == "GET" && status == 200) || bodyBytes == 0
	return al.Inputs{"condition_matched": matched, "match_basis": basis, "expected_status": expected,
		"status_consistent": statusOK, "etag_consistent": tagOK, "body_consistent": bodyOK,
		"consistent": statusOK && tagOK && bodyOK}, nil
}
