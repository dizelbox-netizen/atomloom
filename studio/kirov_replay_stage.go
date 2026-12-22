package studio

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
)

const kirovStageURLBytes = 2048

var (
	kirovStageM2URL  = regexp.MustCompile(`^https://ru\.m2bomber\.com/obj/[0-9]{3,20}/view/house-sell/[a-z0-9-]+/[a-z0-9-]+/?$`)
	kirovStageMirURL = regexp.MustCompile(`^https://dom\.mirkvartir\.ru/[0-9]{7,20}/$`)
)

// kirovReplayStage checks inputs for the exact bundled portable workspace.
// Neither the local card parsers nor any other atom handler is invoked.
func (wb *local) kirovReplayStage(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		fail(http.StatusForbidden, al.Denied)
		return
	}
	keys := [...]string{"action", "formula", "expected_plan", "m2_url", "m2_html", "mir_url", "mir_html", "previous_json", "polygon_json"}
	if len(m) != len(keys) || m["action"] != "kirov_replay_stage" {
		fail(http.StatusBadRequest, al.Invalid)
		return
	}
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		s, ok := m[key].(string)
		if !ok {
			fail(http.StatusBadRequest, al.Invalid)
			return
		}
		values[key] = s
	}
	source, pin := values["formula"], values["expected_plan"]
	if !labSplitPin(pin) {
		fail(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > replay.MaxSource || len(values["m2_url"]) > kirovStageURLBytes || len(values["mir_url"]) > kirovStageURLBytes {
		fail(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	for _, k := range []string{"m2_html", "mir_html", "previous_json", "polygon_json"} {
		if len(values[k]) > maxSampleTextFile {
			fail(http.StatusRequestEntityTooLarge, al.Limit)
			return
		}
	}
	approved, _, err := replay.Fixture()
	if err != nil {
		fail(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if source != approved {
		fail(http.StatusForbidden, al.Denied)
		return
	}
	p, bundled, err := wb.compilePreviewDocument(approved)
	if err != nil {
		fail(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if !bundled || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		fail(http.StatusForbidden, al.Denied)
		return
	}
	if p.Hash() != pin {
		fail(http.StatusConflict, al.Conflict)
		return
	}
	if !kirovStageM2URL.MatchString(values["m2_url"]) || !kirovStageMirURL.MatchString(values["mir_url"]) ||
		strings.TrimSpace(values["m2_html"]) == "" || strings.TrimSpace(values["mir_html"]) == "" {
		fail(http.StatusUnprocessableEntity, al.Invalid)
		return
	}
	in := al.Inputs{"m2_url": values["m2_url"], "m2_html": values["m2_html"], "mir_url": values["mir_url"], "mir_html": values["mir_html"]}
	for _, port := range []string{"previous", "polygon"} {
		v, err := al.Decode([]byte(values[port+"_json"]))
		if err != nil {
			fail(http.StatusUnprocessableEntity, al.CodeOf(err))
			return
		}
		in[port] = v
	}
	if err := p.ValidateInputs(in); err != nil {
		fail(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	// The plan exposes polygon as an array. Accept only its exact supported
	// vertex record shape here; topology and location remain Preview work.
	polygon := in["polygon"].([]any)
	if len(polygon) < 3 || len(polygon) > 64 {
		fail(http.StatusUnprocessableEntity, al.Invalid)
		return
	}
	for _, value := range polygon {
		point, ok := value.(al.Inputs)
		if !ok || len(point) != 2 {
			fail(http.StatusUnprocessableEntity, al.Invalid)
			return
		}
		if _, ok := point["lon_e6"].(int64); !ok {
			fail(http.StatusUnprocessableEntity, al.Invalid)
			return
		}
		if _, ok := point["lat_e6"].(int64); !ok {
			fail(http.StatusUnprocessableEntity, al.Invalid)
			return
		}
	}
	encoded, err := json.Marshal(in)
	if err != nil {
		fail(http.StatusUnprocessableEntity, al.Failed)
		return
	}
	if len(encoded) > maxInputs {
		fail(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	respondJSON(w, al.Inputs{"inputs": string(encoded), "hash": pin})
}
