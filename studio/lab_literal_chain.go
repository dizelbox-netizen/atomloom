package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Shared native compile-only profile result. The caller's raw goal is parsed
// according to its explicit route; no fallback/coercion between profiles.
type studioLiteralCompilation struct {
	report     any
	candidates []lab.LiteralChainCandidate
	inputs     al.Ports
	output     al.Kind
	allow      []string
}

func compileStudioLiteralGoal(ctx context.Context, s al.Snapshot, raw []byte, expression bool) (studioLiteralCompilation, error) {
	if expression {
		g, e := lab.ParseLiteralExpressionGoal(raw)
		if e != nil {
			return studioLiteralCompilation{}, e
		}
		r, e := lab.GenerateLiteralExpressionCandidates(ctx, s, g)
		if e != nil {
			return studioLiteralCompilation{}, e
		}
		return studioLiteralCompilation{r, r.Candidates, g.Inputs, g.Output, g.Allow}, nil
	}
	g, e := lab.ParseLiteralChainGoal(raw)
	if e != nil {
		return studioLiteralCompilation{}, e
	}
	r, e := lab.GenerateLiteralChainCandidates(ctx, s, g)
	if e != nil {
		return studioLiteralCompilation{}, e
	}
	return studioLiteralCompilation{r, r.Candidates, al.Ports{"value": g.Input}, g.Output, g.Allow}, nil
}

// Compile-only; no atom handler, input data, evaluation or file is admitted.
func (wb *local) labLiteralChainCandidates(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" ||
		r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	b64, bok := m["goal_base64"].(string)
	pin, pok := m["expected_goal"].(string)
	action, aok := m["action"].(string)
	if len(m) != 3 || !aok || (action != "lab_literal_chain_candidates" && action != "lab_literal_expression_candidates") || !bok || !pok || !labSplitPin(pin) || b64 == "" {
		deny(400, al.Invalid)
		return
	}
	refuse := func(err error) {
		status := http.StatusUnprocessableEntity
		switch al.CodeOf(err) {
		case al.Conflict:
			status = http.StatusConflict
		case al.Limit:
			status = http.StatusRequestEntityTooLarge
		}
		deny(status, al.CodeOf(err))
	}
	// Never pass the goal through an enclosing JSON string decoder.
	limit := lab.MaxLiteralChainGoalBytes
	expression := action == "lab_literal_expression_candidates"
	if expression {
		limit = lab.MaxLiteralExpressionGoalBytes
	}
	raw, err := serviceartifact.DecodeTransport(b64, limit)
	if err != nil {
		refuse(err)
		return
	}
	sum := sha256.Sum256([]byte(raw))
	if hex.EncodeToString(sum[:]) != pin {
		deny(409, al.Conflict)
		return
	}
	compiled, err := compileStudioLiteralGoal(r.Context(), wb.snapshot, []byte(raw), expression)
	if err != nil {
		refuse(err)
		return
	}
	body, err := json.Marshal(al.Inputs{"schema": 1, "goal_sha256": pin, "report": compiled.report})
	if err != nil {
		deny(500, al.Failed)
		return
	}
	if len(body) > 64<<10 {
		deny(413, al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}
