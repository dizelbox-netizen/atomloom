//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	stock "github.com/dizelbox-netizen/atomloom/examples/pinned-formula-replay"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) labReplayStock(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if !admitLabStockReplay(w, r, m) {
		return
	}
	source, contract, cases := stock.Fixture()
	if len(source) == 0 || len(contract) == 0 || len(cases) == 0 || len(source)+len(contract)+len(cases) > 4096 {
		respondError(w, http.StatusUnprocessableEntity, al.Reject(al.Limit))
		return
	}
	digest := sha256.Sum256([]byte(cases))
	if hex.EncodeToString(digest[:]) != stock.CasesSHA256 {
		respondError(w, http.StatusConflict, al.Reject(al.Conflict))
		return
	}
	// Check the reviewed fixed pin before exposing the stock token. Compile
	// only; deliberately use a separate explicit command for case execution.
	p, err := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: wb.snapshot})
	if err != nil || p.RequirePure() != nil || p.Hash() != stock.PlanSHA256 {
		respondError(w, http.StatusConflict, al.Reject(al.Conflict))
		return
	}
	respondJSON(w, al.Inputs{"schema": int64(1), "formula": source, "contract": contract,
		"cases": cases, "expected_plan": stock.PlanSHA256, "expected_cases": stock.CasesSHA256})
}
