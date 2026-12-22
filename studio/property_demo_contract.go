package studio

import (
	"io"
	"mime"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

// Retain just the last finished Studio attempt, not any response data or
// credentials. Its presence is diagnostic and never determines registry state.
type propertyReceipt struct {
	FinishedAt int64   `json:"finished_at"`
	ElapsedMS  int64   `json:"elapsed_ms"`
	Outcome    string  `json:"outcome"`
	Code       al.Code `json:"code,omitempty"`
	Diagnostic string  `json:"diagnostic,omitempty"`
}

// admitPublicPropertyAPI keeps the dedicated route's original guards
// identical in both builds, before any state access or feature decision.
func admitPublicPropertyAPI(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		respondError(w, 405, al.Reject(al.Denied))
		return "", false
	}
	// Browser POSTs must carry the exact numeric authority. No CORS or form fallback.
	if r.Header.Get("Origin") != "http://"+r.Host ||
		(r.Header.Get("Sec-Fetch-Site") != "" && r.Header.Get("Sec-Fetch-Site") != "same-origin") {
		respondError(w, 403, al.Reject(al.Denied))
		return "", false
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || (params["charset"] != "" && params["charset"] != "utf-8") {
		respondError(w, 415, al.Reject(al.Invalid))
		return "", false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128))
	if err != nil {
		respondError(w, 400, al.Reject(al.Invalid))
		return "", false
	}
	raw, err := al.Decode(body)
	m, ok := raw.(al.Inputs)
	op, hasOp := m["op"].(string)
	if err != nil || !ok || len(m) != 1 || !hasOp || (op != "refresh" && op != "saved") {
		respondError(w, 400, al.Reject(al.Invalid))
		return "", false
	}
	return op, true
}
