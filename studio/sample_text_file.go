package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	pngcontactsheet "github.com/dizelbox-netizen/atomloom/examples/png-contact-sheet"
	utf16tsvimport "github.com/dizelbox-netizen/atomloom/examples/utf16-tsv-import"
)

const maxSampleTextFile = 256 << 10

// sampleLoadText inserts text, structured JSON, or approved PNG bytes selected by the browser.
// It does not accept or read a file name or path and cannot run a formula.
func (wb *local) sampleLoadText(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, e error) { respondError(w, status, al.Reject(al.CodeOf(e))) }
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		fail(403, al.Reject(al.Denied))
		return
	}
	source, srcOK := m["formula"].(string)
	pin, pinOK := m["expected_plan"].(string)
	sample, sampleOK := m["sample"].(string)
	port, portOK := m["port"].(string)
	action, _ := m["action"].(string)
	wantKind := al.String
	var value any
	var exactJSON []byte
	if !srcOK || !pinOK || !sampleOK || !portOK || !authorID.MatchString(port) || !labSplitPin(pin) {
		fail(400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula || len(sample) > maxInputs {
		fail(413, al.Reject(al.Limit))
		return
	}
	switch action {
	case "sample_load_json":
		text, ok := m["text"].(string)
		if len(m) != 6 || !ok || !utf8.ValidString(text) {
			fail(400, al.Reject(al.Invalid))
			return
		}
		if len(text) > maxSampleTextFile {
			fail(413, al.Reject(al.Limit))
			return
		}
		exactJSON = []byte(text)
		var err error
		value, err = al.Decode(exactJSON)
		if err != nil {
			fail(422, err)
			return
		}
	case "sample_load_tiles":
		tiles, ok := m["tiles"].([]any)
		if len(m) != 6 || !ok || len(tiles) == 0 || len(tiles) > 16 {
			fail(400, al.Reject(al.Invalid))
			return
		}
		approved, _ := pngcontactsheet.Fixture()
		if source != approved || port != "tiles" {
			fail(403, al.Reject(al.Denied))
			return
		}
		totalEncoded := 0
		for _, entry := range tiles {
			tile, ok := entry.(string)
			if !ok {
				fail(400, al.Reject(al.Invalid))
				return
			}
			totalEncoded += len(tile)
			if totalEncoded > maxInputs {
				fail(413, al.Reject(al.Limit))
				return
			}
			if status := samplePNGStatus(tile); status != 0 {
				fail(status, sampleFileError(status))
				return
			}
		}
		wantKind, value = al.Array, tiles
	case "sample_load_utf16":
		text, ok := m["text"].(string)
		if len(m) != 6 || !ok {
			fail(400, al.Reject(al.Invalid))
			return
		}
		approved, _ := utf16tsvimport.Fixture()
		if source != approved || port != "data" {
			fail(403, al.Reject(al.Denied))
			return
		}
		if _, status := sampleBase64Bytes(text); status != 0 {
			fail(status, sampleFileError(status))
			return
		}
		value = text
	case "sample_load_png", "sample_load_text":
		text, ok := m["text"].(string)
		keys := 6
		if action == "sample_load_png" {
			keys = 7
		}
		if len(m) != keys || !ok || !utf8.ValidString(text) {
			fail(400, al.Reject(al.Invalid))
			return
		}
		if action == "sample_load_png" {
			var approvedSource string
			switch m["gallery"] {
			case "png-preparation":
				approvedSource, _ = pngPreparationSample()
			case "png-pixel-crop":
				approvedSource, _ = pngCropSample()
			case "raster-pixel-resize":
				approvedSource, _ = pngResizeSample()
			}
			if approvedSource == "" || source != approvedSource || port != "data" {
				fail(403, al.Reject(al.Denied))
				return
			}
			if status := samplePNGStatus(text); status != 0 {
				fail(status, sampleFileError(status))
				return
			}
		} else if len(text) > maxSampleTextFile {
			fail(413, al.Reject(al.Limit))
			return
		}
		value = text
	default:
		fail(400, al.Reject(al.Invalid))
		return
	}
	p, _, e := wb.compilePreviewDocument(source)
	if e != nil {
		fail(422, e)
		return
	}
	if e = p.RequirePure(); e != nil {
		fail(422, e)
		return
	}
	if p.Hash() != pin {
		fail(422, al.Reject(al.Conflict))
		return
	}
	if action == "sample_load_json" {
		wantKind = p.Inputs()[port]
		if (wantKind != al.Object && wantKind != al.Array && wantKind != al.Records) || !al.Matches(wantKind, value) {
			fail(422, al.Reject(al.Invalid))
			return
		}
	}
	if p.Inputs()[port] != wantKind {
		fail(422, al.Reject(al.Invalid))
		return
	}
	raw := []byte(sample)
	v, e := al.Decode(raw)
	if e != nil {
		fail(422, e)
		return
	}
	mSample, ok := v.(al.Inputs)
	if !ok {
		fail(422, al.Reject(al.Invalid))
		return
	}
	prior, exists := mSample[port]
	if !exists || !al.Matches(wantKind, prior) {
		fail(422, al.Reject(al.Invalid))
		return
	}
	field, ok := sourceField(raw, port)
	if !ok {
		fail(422, al.Reject(al.Invalid))
		return
	}
	mSample[port] = value
	if e = p.ValidateInputs(mSample); e != nil {
		fail(422, e)
		return
	}
	encoded := exactJSON
	if encoded == nil {
		encoded, e = json.Marshal(value)
		if e != nil {
			fail(422, e)
			return
		}
	}
	if len(raw)+len(encoded)-len(field.value) > maxInputs {
		fail(413, al.Reject(al.Limit))
		return
	}
	changed := slices.Replace(raw, field.valueStart, field.valueStart+len(field.value), encoded...)
	respondJSON(w, al.Inputs{"sample": string(changed), "plan_hash": p.Hash()})
}

func sampleBase64Bytes(text string) ([]byte, int) {
	if len(text) > base64.StdEncoding.EncodedLen(maxSampleTextFile) {
		return nil, 413
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(text)
	if len(decoded) > maxSampleTextFile {
		return nil, 413
	}
	if err != nil || base64.StdEncoding.EncodeToString(decoded) != text {
		return nil, 400
	}
	return decoded, 0
}

func samplePNGStatus(text string) int {
	decoded, status := sampleBase64Bytes(text)
	if status != 0 {
		return status
	}
	if !bytes.HasPrefix(decoded, []byte("\x89PNG\r\n\x1a\n")) {
		return 400
	}
	return 0
}

func sampleFileError(status int) error {
	if status == 413 {
		return al.Reject(al.Limit)
	}
	return al.Reject(al.Invalid)
}
