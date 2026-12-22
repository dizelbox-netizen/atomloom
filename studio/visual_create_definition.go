package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualCreateDefinition(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	source, sourceOK := m["bundle"].(string)
	bundlePin, bundleOK := m["expected_bundle"].(string)
	entryPin, entryOK := m["expected_entry"].(string)
	operation, opOK := m["operation"].(string)
	in, inOK := m["input"].(string)
	out, outOK := m["output"].(string)
	kind, kindOK := m["kind"].(string)
	if len(m) != 8 || m["action"] != "visual_create_definition" || !sourceOK || !bundleOK || !entryOK ||
		!opOK || !inOK || !outOK || !kindOK || !labSplitPin(bundlePin) || !labSplitPin(entryPin) ||
		!al.ValidOperationKey(operation) || !authorID.MatchString(in) || !authorID.MatchString(out) ||
		!al.ValidPorts(al.Ports{in: al.Kind(kind)}) {
		fail(400, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		fail(413, al.Limit)
		return
	}
	deny := func(code al.Code) { fail(422, code) }
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	if visualBundleIdentity(source) != bundlePin {
		deny(al.Conflict)
		return
	}
	bundle, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if len(bundle.Definitions) >= 24 || !definitionDraftBundleFits(bundle) {
		deny(al.Limit)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	_, entry, err := pureRewireBundlePlans(bundle, base, "")
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	if entry.Hash() != entryPin {
		deny(al.Conflict)
		return
	}
	// The generated definition is deliberately only a named projection. It
	// contains no step, literal or guessed value. Future wiring is separate.
	draft := fmt.Sprintf("  loom 1;\n  formula identity_definition;\n  input %s:%s;\n  output %s=$inputs.%s;", in, kind, out, in)
	f, err := textdsl.Parse([]byte(draft))
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	plan, err := base.Compile(f)
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	digest := sha256.Sum256([]byte(draft))
	result, err := textdsl.ImportDefinitionDraft(r.Context(), wb.snapshot, []byte(source), []byte(draft), textdsl.DefinitionImportRequest{
		ExpectedBundle: bundlePin, ExpectedEntry: entryPin, ExpectedSource: hex.EncodeToString(digest[:]),
		ExpectedDefinition: plan.Hash(), Operation: operation,
	})
	if err != nil {
		deny(al.CodeOf(err))
		return
	}
	wire, err := json.Marshal(result)
	if err != nil {
		fail(500, al.Failed)
		return
	}
	if len(wire) > maxResponse {
		deny(al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(wire)
}
