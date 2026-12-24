//go:build atomloom_experimental_no_lab_fixtures

package studio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLabCookbookDisabledProfile(t *testing.T) {
	wb := &local{}
	for _, route := range []string{"/lab-cookbook", "/lab-cookbook.js", "/lab-cookbook.css", "/lab-cookbook-data.json"} {
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+route, nil))
		if w.Code != http.StatusNotFound {
			t.Fatal("cookbook unexpectedly exposed", route, w.Code)
		}
	}
	w := httptest.NewRecorder()
	wb.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<p id="lab-cookbook-launch" class="hint" lang="ru" hidden>`) {
		t.Fatal("canned cookbook link not hidden", w.Code)
	}
}
