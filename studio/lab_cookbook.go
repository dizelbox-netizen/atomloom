//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"embed"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

// Static, public-safe synthetic examples only. Serving these bytes never
// compiles a formula, runs an atom, opens a file supplied by a visitor, or
// creates a workspace. The user's explicit download/import remains separate.
//
//go:embed assets/lab-cookbook.html assets/lab-cookbook.js assets/lab-cookbook.css assets/lab-cookbook-data.json
var labCookbookAssets embed.FS

const maxLabCookbookAssetBytes = 4 << 20

func serveLabCookbookAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		respondError(w, http.StatusMethodNotAllowed, al.Reject(al.Denied))
		return
	}
	site, origin := r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin")
	// A top-level typed/bookmarked navigation can use "none", but the data
	// and script/style requests must be same-origin if provenance is supplied.
	if (site != "" && site != "same-origin" && !(site == "none" && r.URL.Path == "/lab-cookbook")) ||
		(origin != "" && origin != "http://"+r.Host) {
		respondError(w, http.StatusForbidden, al.Reject(al.Denied))
		return
	}
	var path, typ string
	switch r.URL.Path {
	case "/lab-cookbook":
		path, typ = "assets/lab-cookbook.html", "text/html; charset=utf-8"
	case "/lab-cookbook.js":
		path, typ = "assets/lab-cookbook.js", "text/javascript; charset=utf-8"
	case "/lab-cookbook.css":
		path, typ = "assets/lab-cookbook.css", "text/css; charset=utf-8"
	case "/lab-cookbook-data.json":
		path, typ = "assets/lab-cookbook-data.json", "application/json; charset=utf-8"
	default:
		http.NotFound(w, r)
		return
	}
	body, err := labCookbookAssets.ReadFile(path)
	if err != nil || len(body) == 0 || len(body) > maxLabCookbookAssetBytes {
		respondError(w, http.StatusInternalServerError, al.Reject(al.Unavailable))
		return
	}
	w.Header().Set("Content-Type", typ)
	_, _ = w.Write(body)
}
