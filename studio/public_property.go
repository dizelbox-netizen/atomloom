//go:build !atomloom_experimental_no_property_demo

package studio

import (
	"context"
	"embed"
	"errors"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	baltimore "github.com/dizelbox-netizen/atomloom/examples/baltimore-public-property"
)

//go:embed assets/public-property.html assets/public-property.js
var propertyAssetFiles embed.FS

func configurePublicProperty(wb *local) {
	wb.publicPropertyRefresh = refreshPublicProperty
	wb.publicPropertySaved = savedPublicProperty
	wb.propertyReceiptRead = loadPropertyReceipt
	wb.propertyReceiptWrite = savePropertyReceipt
}

func publicPropertyPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", al.Reject(al.Unavailable)
	}
	return filepath.Join(home, "baltimore-property-registry.json"), nil
}

func refreshPublicProperty(ctx context.Context, onStep func(string, int, int)) (al.Inputs, error) {
	path, err := publicPropertyPath()
	if err != nil {
		return nil, err
	}
	return baltimore.RefreshObserved(ctx, path, onStep)
}

func savedPublicProperty() (al.Inputs, bool, error) {
	path, err := publicPropertyPath()
	if err != nil {
		return nil, false, err
	}
	return baltimore.ReadSaved(path)
}

func (wb *local) handlePublicProperty(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/public-property" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			respondError(w, 405, al.Reject(al.Denied))
			return
		}
		file, media := "assets/public-property.html", "text/html; charset=utf-8"
		if r.URL.Path == "/public-property.js" {
			file, media = "assets/public-property.js", "text/javascript; charset=utf-8"
		}
		b, err := propertyAssetFiles.ReadFile(file)
		if err != nil {
			respondError(w, 500, al.Reject(al.Unavailable))
			return
		}
		w.Header().Set("Content-Type", media)
		content := string(b)
		if r.URL.Path == "/public-property" {
			// A no-referrer policy can serialize a same-origin POST's Origin
			// as null. Preserve the numeric loopback origin on this page only;
			// browsers still send no Referer to external pages.
			w.Header().Set("Referrer-Policy", "same-origin")
			content = strings.Replace(content, "ATOMLOOM_PUBLIC_FORMULA", html.EscapeString(baltimore.Formula()), 1)
		}
		_, _ = io.WriteString(w, content)
		return
	}
	op, admitted := admitPublicPropertyAPI(w, r)
	if !admitted {
		return
	}
	if op == "saved" {
		if wb.publicPropertySaved == nil {
			respondError(w, 503, al.Reject(al.Unavailable))
			return
		}
		data, found, err := wb.publicPropertySaved()
		if err != nil {
			respondError(w, 422, err)
			return
		}
		reply := al.Inputs{"found": found, "saved": data}
		if wb.propertyReceiptRead != nil {
			receipt, err := wb.propertyReceiptRead()
			if err == nil {
				reply["last_run"] = receipt
			}
		}
		respondJSON(w, reply)
		return
	}
	if wb.publicPropertyRefresh == nil {
		respondError(w, 503, al.Reject(al.Unavailable))
		return
	}
	// This authenticated manual route has a longer deadline than pure Studio
	// previews. Limit the override to this response, not the whole server.
	wc := http.NewResponseController(w)
	if err := wc.SetWriteDeadline(time.Now().Add(28 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		respondError(w, 503, al.Reject(al.Unavailable))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 26*time.Second)
	defer cancel()
	// Use the existing bounded NDJSON protocol. Keep the JSON route for API
	// clients; streaming is opt-in and never changes authorization or inputs.
	if r.Header.Get("Accept") == "application/x-ndjson" {
		stream := startPreviewStream(w, cancel)
		if stream == nil {
			respondError(w, 503, al.Reject(al.Unavailable))
			return
		}
		stream.line([]byte(`{"type":"accepted"}`))
		if ctx.Err() != nil {
			return
		}
		steps := []stepView{{ID: "published", Output: al.Records}, {ID: "changes", Output: al.Records}}
		out, err := wb.runPublicProperty(ctx, stream.observer(steps))
		if err != nil {
			stream.failDetail(al.CodeOf(err), baltimore.Diagnostic(err))
			return
		}
		stream.finish(out)
		return
	}
	out, err := wb.runPublicProperty(ctx, nil)
	if err != nil {
		status := http.StatusBadGateway
		if al.Is(err, al.Conflict) {
			status = http.StatusConflict
		}
		respondError(w, status, err)
		return
	}
	respondJSON(w, out)
}

func (wb *local) runPublicProperty(ctx context.Context, onStep func(string, int, int)) (al.Inputs, error) {
	start := time.Now()
	out, err := wb.publicPropertyRefresh(ctx, onStep)
	if wb.propertyReceiptWrite != nil {
		// A concurrent duplicate attempt must not displace actual run evidence.
		if !al.Is(err, al.Conflict) {
			_ = wb.propertyReceiptWrite(makePropertyReceipt(start, time.Now(), err))
		}
	}
	return out, err
}
