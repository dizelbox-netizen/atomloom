//go:build atomloom_experimental_no_preview_samples

package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
)

// Special sample requests must never fall through to ordinary Preview.
func previewSampleUnavailable(w http.ResponseWriter, r *http.Request, originRequired bool) {
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	origins := r.Header.Values("Origin")
	if len(origins) > 1 || (len(origins) == 0 && originRequired) || (len(origins) == 1 && origins[0] != "http://"+r.Host) {
		respondError(w, http.StatusForbidden, al.Reject(al.Denied))
		return
	}
	respondError(w, http.StatusNotFound, al.Reject(al.Unavailable))
}

func (wb *local) previewGPXSample(w http.ResponseWriter, r *http.Request, _ al.Inputs) {
	previewSampleUnavailable(w, r, false)
}

func (wb *local) previewWAVMonoSample(w http.ResponseWriter, r *http.Request, _ al.Inputs) {
	previewSampleUnavailable(w, r, true)
}

func (wb *local) previewJPEGGeometrySample(w http.ResponseWriter, r *http.Request, _ al.Inputs) {
	previewSampleUnavailable(w, r, true)
}

func (wb *local) previewPNGPairSample(w http.ResponseWriter, r *http.Request, _ al.Inputs) {
	previewSampleUnavailable(w, r, false)
}

func (wb *local) previewSRTTimingSample(w http.ResponseWriter, r *http.Request, _ al.Inputs) {
	previewSampleUnavailable(w, r, true)
}
