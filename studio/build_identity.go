package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"sync"

	al "github.com/dizelbox-netizen/atomloom"
)

type studioBuildIdentity struct {
	Schema int    `json:"schema"`
	HTML   string `json:"html_sha256"`
	JS     string `json:"js_sha256"`
	CSS    string `json:"css_sha256"`
}

type editorPageAsset struct {
	body        []byte
	contentType string
}

type studioEditorAssets struct {
	routes   map[string]editorPageAsset
	identity studioBuildIdentity
}

// This bounds rendered HTML, including the in-process bootstrap.
const maxEditorBootstrapBytes = 1 << 20

var editorAssets = sync.OnceValues(func() (studioEditorAssets, error) {
	return buildEditorAssets(editorAssetFiles)
})

func buildEditorAssets(files fs.FS) (studioEditorAssets, error) {
	return buildEditorAssetsWithBootstrap(files, func(page []byte) []byte {
		return embedLabTuneExample(embedLabExample(embedGallery(page)))
	})
}

// No route or runtime option selects this internal renderer. It runs on
// editor HTML only; the full-dev default remains the existing bootstrap.
func buildEditorAssetsWithBootstrap(files fs.FS, bootstrap func([]byte) []byte) (studioEditorAssets, error) {
	if bootstrap == nil {
		return studioEditorAssets{}, al.Reject(al.Invalid)
	}
	all := studioEditorAssets{routes: make(map[string]editorPageAsset, 3), identity: studioBuildIdentity{Schema: 1}}
	for _, asset := range []struct {
		route, path, typ string
		digest           *string
	}{
		{"/", "assets/index.html", "text/html; charset=utf-8", &all.identity.HTML},
		{"/studio.js", "assets/studio.js", "text/javascript; charset=utf-8", &all.identity.JS},
		{"/studio.css", "assets/studio.css", "text/css; charset=utf-8", &all.identity.CSS},
	} {
		body, err := fs.ReadFile(files, asset.path)
		if err != nil || len(body) == 0 {
			return studioEditorAssets{}, al.Reject(al.Unavailable)
		}
		if asset.route == "/" {
			if len(body) > maxEditorBootstrapBytes {
				return studioEditorAssets{}, al.Reject(al.Limit)
			}
			body = bootstrap(body)
			if len(body) == 0 {
				return studioEditorAssets{}, al.Reject(al.Unavailable)
			}
			if len(body) > maxEditorBootstrapBytes {
				return studioEditorAssets{}, al.Reject(al.Limit)
			}
		}
		all.routes[asset.route] = editorPageAsset{body, asset.typ}
		sum := sha256.Sum256(body)
		*asset.digest = hex.EncodeToString(sum[:])
	}
	return all, nil
}

func serveEditorAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		respondError(w, http.StatusMethodNotAllowed, al.Reject(al.Denied))
		return
	}
	page, err := editorAssets()
	if err != nil {
		respondError(w, http.StatusInternalServerError, al.Reject(al.Unavailable))
		return
	}
	asset, ok := page.routes[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", asset.contentType)
	_, _ = w.Write(asset.body)
}

// EmbeddedAssetReport identifies exactly the rendered assets served by this
// binary. It says nothing about which process is serving a given address.
func EmbeddedAssetReport() (al.Inputs, error) {
	page, err := editorAssets()
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	i := page.identity
	return al.Inputs{"schema": i.Schema, "html_sha256": i.HTML, "js_sha256": i.JS, "css_sha256": i.CSS}, nil
}

func serveStudioBuild(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		respondError(w, http.StatusMethodNotAllowed, al.Reject(al.Denied))
		return
	}
	site, origin := r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin")
	if site != "" && site != "same-origin" || origin != "" && origin != "http://"+r.Host {
		respondError(w, http.StatusForbidden, al.Reject(al.Denied))
		return
	}
	report, err := EmbeddedAssetReport()
	if err != nil {
		respondError(w, http.StatusInternalServerError, al.Reject(al.Unavailable))
		return
	}
	respondJSON(w, report)
}
