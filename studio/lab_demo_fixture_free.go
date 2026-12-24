//go:build atomloom_experimental_no_lab_fixtures

package studio

import (
	"bytes"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

// This is an experimental alternate Lab bootstrap, not a fixture-free
// Studio. Gallery, property features and the generic Lab handlers are
// unchanged. All fixture-only DOM nodes remain for the shared editor JS.
func embedLabExample(page []byte) []byte {
	return replaceLabFixtureMarkers(page, [][2]string{
		{`<p id="lab-cookbook-launch" class="hint" lang="ru">`, `<p id="lab-cookbook-launch" class="hint" lang="ru" hidden>`},
		{"ATOMLOOM_LAB_EDITOR_EXAMPLE", "{}"},
		{"ATOMLOOM_LAB_SPLIT_EXAMPLE", "{}"},
		{`<details id="lab-demo">`, `<details id="lab-demo" hidden>`},
		{`<button id="run-revision-lab" type="button">`, `<button id="run-revision-lab" type="button" disabled hidden>`},
		{`<button id="load-lab-pair" type="button">`, `<button id="load-lab-pair" type="button" disabled hidden>`},
		{`<button id="load-lab-split" type="button">`, `<button id="load-lab-split" type="button" disabled hidden>`},
		{`<div aria-label="Учебный набор AtomLoom">`, `<div aria-label="Учебный набор AtomLoom" hidden>`},
		{`<button type="button" id="lab-replay-stock-load">`, `<button type="button" id="lab-replay-stock-load" disabled hidden>`},
		{`<button type="button" id="lab-replay-stock-run">`, `<button type="button" id="lab-replay-stock-run" disabled hidden>`},
	})
}

func embedLabTuneExample(page []byte) []byte {
	return replaceLabFixtureMarkers(page, [][2]string{
		{"ATOMLOOM_LAB_TUNE_EXAMPLE", "{}"},
		{`<button id="lab-tune-load" type="button">`, `<button id="lab-tune-load" type="button" disabled hidden>`},
	})
}

func replaceLabFixtureMarkers(page []byte, rules [][2]string) []byte {
	for _, pair := range rules {
		marker := []byte(pair[0])
		if bytes.Count(page, marker) != 1 {
			return nil
		}
		page = bytes.Replace(page, marker, []byte(pair[1]), 1)
	}
	return page
}

func (wb *local) labDemo(w http.ResponseWriter, _ *http.Request, _ al.Inputs) {
	// ServeHTTP still owns method, same-origin and JSON-envelope admission.
	// There is deliberately no canned operation to invoke or fall back to.
	respondError(w, http.StatusNotFound, al.Reject(al.Unavailable))
}

func (wb *local) labReplayStock(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if !admitLabStockReplay(w, r, m) {
		return
	}
	respondError(w, http.StatusNotFound, al.Reject(al.Unavailable))
}
