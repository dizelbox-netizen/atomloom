//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	draftcomparison "github.com/dizelbox-netizen/atomloom/examples/draft-comparison"
	latestrevisions "github.com/dizelbox-netizen/atomloom/examples/latest-record-revisions"
	tuneintliteral "github.com/dizelbox-netizen/atomloom/examples/tune-int-literal"
)

// Keep built-in Lab fixture dependencies in this adapter. The generic
// compare and tune handlers do not depend on any example package.
func embedLabExample(page []byte) []byte {
	data, err := json.Marshal(latestrevisions.EditorFixture())
	if err != nil || len(data) > 64<<10 {
		data = []byte("{}")
	}
	page = bytes.Replace(page, []byte("ATOMLOOM_LAB_EDITOR_EXAMPLE"), data, 1)
	data, err = json.Marshal(draftcomparison.EditorFixture())
	if err != nil || len(data) > 64<<10 {
		data = []byte("{}")
	}
	return bytes.Replace(page, []byte("ATOMLOOM_LAB_SPLIT_EXAMPLE"), data, 1)
}

func embedLabTuneExample(page []byte) []byte {
	data, e := json.Marshal(tuneintliteral.EditorFixture())
	if e != nil || len(data) > 64<<10 {
		data = []byte("{}")
	}
	return bytes.Replace(page, []byte("ATOMLOOM_LAB_TUNE_EXAMPLE"), data, 1)
}

func (wb *local) labDemo(w http.ResponseWriter, r *http.Request, request al.Inputs) {
	if len(request) != 1 || request["example"] != "latest-record-revisions" {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	report, err := latestrevisions.Compare(r.Context(), wb.snapshot)
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, al.Reject(al.CodeOf(err)))
		return
	}
	respondJSON(w, al.Inputs{"schema": int64(1), "report": report})
}
