package studio

import (
	"encoding/json"
	"net/http"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func definitionImportError(w http.ResponseWriter, status int, code al.Code) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
}

func definitionImportOrigin(r *http.Request, deny func(int, al.Code)) bool {
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" ||
		r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return false
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return false
	}
	return true
}

// inspectDefinitionImportBundle provides only verified byte ranges into the
// caller's original text. Preparation still revalidates both entire sources.
func (wb *local) inspectDefinitionImportBundle(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	source, ok := m["definition"].(string)
	if len(m) != 2 || m["action"] != "inspect_definition_import_bundle" || !ok || strings.ContainsRune(source, '\r') {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	ctx := r.Context()
	unfit := func(code al.Code) { deny(http.StatusUnprocessableEntity, code) }
	if ctx.Err() != nil {
		unfit(al.Canceled)
		return
	}
	b, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		unfit(al.CodeOf(err))
		return
	}
	if !definitionDraftBundleFits(b) {
		unfit(al.Limit)
		return
	}
	p, err := b.Compile(al.Compiler{Atoms: wb.snapshot})
	if err != nil {
		unfit(al.CodeOf(err))
		return
	}
	if err := p.RequirePure(); err != nil {
		unfit(al.CodeOf(err))
		return
	}
	portable, err := p.PortableJSON()
	if err != nil {
		unfit(al.CodeOf(err))
		return
	}
	closure, bundled, err := textdsl.ParseBundleDocumentJSON(portable)
	if err != nil {
		unfit(al.CodeOf(err))
		return
	}
	if !bundled || len(b.Definitions) == 0 || len(b.Definitions) != len(closure.Definitions) {
		unfit(al.Denied)
		return
	}
	for key := range b.Definitions {
		if _, exists := closure.Definitions[key]; !exists {
			unfit(al.Denied)
			return
		}
	}
	type span struct {
		Key   string `json:"key"`
		Start int    `json:"start"`
		End   int    `json:"end"`
	}
	sections := make([]span, 0, len(b.Declarations))
	for _, decl := range b.Declarations {
		sections = append(sections, span{Key: decl.Key, Start: decl.Start, End: decl.End})
	}
	wire, err := json.Marshal(al.Inputs{
		"source_sha256":          visualBundleIdentity(source),
		"definition_plan_sha256": p.Hash(),
		"inputs":                 p.Inputs(),
		"outputs":                p.Outputs(),
		"sections":               sections,
	})
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	if len(wire) > maxResponse {
		unfit(al.Limit)
		return
	}
	if ctx.Err() != nil {
		unfit(al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(wire)
}
