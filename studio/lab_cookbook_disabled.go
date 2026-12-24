//go:build atomloom_experimental_no_lab_fixtures

package studio

import "net/http"

// Preserve the opt-in profile's narrower canned Lab distribution. No
// cookbook fixture content, static script or HTML is embedded in this build.
func serveLabCookbookAsset(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}
