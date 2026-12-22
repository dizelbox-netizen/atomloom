package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"html/template"
	"image/png"
	"io"
	"net/http"
	"net/netip"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const (
	propertyPhotoBundleBytes = 96 << 10
	propertyPhotoBytes       = 8 << 10
	propertyPhotoCount       = 8
	propertyPhotoDimension   = 64
	propertyPhotoPageBytes   = 512 << 10
	propertyPhotoCSP         = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
)

type propertyPhotoAsset struct {
	base64 string
	pin    string
}

type propertyPhotoOptions struct {
	dir, file, pin, addr string
}

func parsePropertyPhotoOptions(args []string) (propertyPhotoOptions, error) {
	var opts propertyPhotoOptions
	if len(args) != 8 || args[0] != "property-photo-preview" || args[1] != "--store" ||
		!packWrapPath(args[2]) || args[3] != "--bundle" || !packWrapPath(args[4]) ||
		!formulaPin(args[5]) || args[6] != "--addr" {
		return opts, al.Reject(al.Invalid)
	}
	addr, err := netip.ParseAddrPort(args[7])
	if err != nil || !addr.Addr().IsLoopback() || addr.Addr().Zone() != "" {
		return opts, al.Reject(al.Invalid)
	}
	return propertyPhotoOptions{dir: args[2], file: args[4], pin: args[5], addr: addr.String()}, nil
}

func canonicalPropertyPhoto(value string) (propertyPhotoAsset, error) {
	var zero propertyPhotoAsset
	if len(value) > base64.StdEncoding.EncodedLen(propertyPhotoBytes) {
		return zero, al.Reject(al.Limit)
	}
	if value == "" || len(value)%4 != 0 || strings.ContainsAny(value, "\r\n") {
		return zero, al.Reject(al.Invalid)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != value {
		return zero, al.Reject(al.Invalid)
	}
	if len(raw) > propertyPhotoBytes {
		return zero, al.Reject(al.Limit)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return zero, al.Reject(al.Invalid)
	}
	if cfg.Width > propertyPhotoDimension || cfg.Height > propertyPhotoDimension {
		return zero, al.Reject(al.Limit)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return zero, al.Reject(al.Invalid)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return zero, al.Reject(al.Failed)
	}
	if out.Len() > propertyPhotoBytes {
		return zero, al.Reject(al.Limit)
	}
	return propertyPhotoAsset{
		base64: base64.StdEncoding.EncodeToString(out.Bytes()),
		pin:    appShadowSHA(out.Bytes()),
	}, nil
}

func decodePropertyPhotoBundle(raw []byte, pin string) (map[string]propertyPhotoAsset, error) {
	if len(raw) > propertyPhotoBundleBytes {
		return nil, al.Reject(al.Limit)
	}
	if !formulaPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	if appShadowSHA(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	value, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	doc, ok := value.(al.Inputs)
	if !ok || len(doc) != 2 || doc["schema"] != int64(1) {
		return nil, al.Reject(al.Invalid)
	}
	photos, ok := doc["photos"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(photos) > propertyPhotoCount {
		return nil, al.Reject(al.Limit)
	}
	result := make(map[string]propertyPhotoAsset, len(photos))
	for _, raw := range photos {
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 || !propertyRegistryLabel(row["external_id"], 256) {
			return nil, al.Reject(al.Invalid)
		}
		id := row["external_id"].(string)
		data, ok := row["png_base64"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, dup := result[id]; dup {
			return nil, al.Reject(al.Conflict)
		}
		image, err := canonicalPropertyPhoto(data)
		if err != nil {
			return nil, err
		}
		result[id] = image
	}
	return result, nil
}

type propertyPhotoRow struct {
	ID, Title, Status, Currency string
	Minor                       int64
	Image                       template.URL
}

type propertyPhotoPage struct {
	Scope string
	Rows  []propertyPhotoRow
}

var propertyPhotoTemplate = template.Must(template.New("sealed-property-photos").Parse(`<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Локальные фото объявлений</title><style>body{max-width:60rem;margin:1rem auto;padding:0 1rem;font:16px system-ui;color:#161616;background:#fff}li{list-style:none;border-block-start:1px solid #ddd;padding:1rem 0;overflow-wrap:anywhere}ul{padding:0}img{width:64px;height:64px;object-fit:contain;vertical-align:middle}dt{font-weight:bold}dd{margin:0 0 .5rem}</style></head><body><main><h1>Локальные фото объявлений</h1><p>Только проверенные локальные изображения. Страницы объявлений и внешние изображения не загружаются.</p><h2>{{.Scope}}</h2><ul>{{range .Rows}}<li><h3>{{.Title}}</h3><dl><dt>ID</dt><dd>{{.ID}}</dd><dt>Статус</dt><dd>{{.Status}}</dd><dt>Цена в минимальных единицах</dt><dd>{{.Minor}} {{.Currency}}</dd></dl>{{if .Image}}<img src="{{.Image}}" alt="Локальное фото объявления">{{else}}<p>Локальное фото отсутствует</p>{{end}}</li>{{else}}<li>Нет объявлений</li>{{end}}</ul></main></body></html>`))

func renderPropertyPhotoPage(record propertyRegistryRecord, assets map[string]propertyPhotoAsset) ([]byte, error) {
	listings := record.State["listings"].([]any)
	if len(listings) > propertyReportMaxRows {
		return nil, al.Reject(al.Limit)
	}
	page := propertyPhotoPage{Scope: record.State["scope"].(string), Rows: make([]propertyPhotoRow, 0, len(listings))}
	for _, item := range listings {
		row := item.(al.Inputs)
		price := row["price"].(al.Inputs)
		display := propertyPhotoRow{
			ID: row["external_id"].(string), Title: row["title"].(string), Status: row["status"].(string),
			Currency: price["currency"].(string), Minor: price["minor"].(int64),
		}
		if image, ok := assets[display.ID]; ok && row["photo_ref"] == "sha256:"+image.pin {
			// This is a trusted URL solely because our own PNG encoder supplied
			// the payload; source refs and input URLs never reach template.URL.
			display.Image = template.URL("data:image/png;base64," + image.base64)
		}
		page.Rows = append(page.Rows, display)
	}
	var body bytes.Buffer
	if err := propertyPhotoTemplate.Execute(&body, page); err != nil {
		return nil, al.Reject(al.Failed)
	}
	if body.Len() > propertyPhotoPageBytes {
		return nil, al.Reject(al.Limit)
	}
	return body.Bytes(), nil
}

func propertyPhotoHandler(dir string, assets map[string]propertyPhotoAsset) http.Handler {
	slots := make(chan struct{}, 2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		propertyServeHeaders(w)
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			propertyServeError(w, http.StatusForbidden, "authority_denied")
			return
		}
		if r.URL == nil || r.URL.IsAbs() || r.URL.Host != "" || r.URL.Path != "/" || r.URL.EscapedPath() != "/" ||
			r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
			propertyServeError(w, http.StatusNotFound, "route_not_found")
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			propertyServeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			propertyServeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			propertyServeError(w, http.StatusServiceUnavailable, "report_busy")
			return
		}
		record, err := readPropertyReportRegistry(dir)
		if err != nil {
			propertyServeError(w, http.StatusServiceUnavailable, "source_unavailable")
			return
		}
		body, err := renderPropertyPhotoPage(record, assets)
		if err != nil {
			status := http.StatusInternalServerError
			if al.Is(err, al.Limit) {
				status = http.StatusUnprocessableEntity
			}
			propertyServeError(w, status, string(al.CodeOf(err)))
			return
		}
		// The default property-serve policy remains on every other response.
		w.Header().Set("Content-Security-Policy", propertyPhotoCSP)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(body)
	})
}

func propertyPhotoPreview(ctx context.Context, args []string, out io.Writer) error {
	opts, err := parsePropertyPhotoOptions(args)
	if err != nil {
		return err
	}
	raw, err := readHubFile(opts.file, propertyPhotoBundleBytes)
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	assets, err := decodePropertyPhotoBundle(raw, opts.pin)
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if _, err := readPropertyReportRegistry(opts.dir); err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	listener, err := apphost.OpenLoopback(ctx, opts.addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	if out == nil {
		out = io.Discard
	}
	if _, err := fmt.Fprintf(out, "AtomLoom Property Photos: http://%s/\n", listener.Addr()); err != nil {
		return al.Reject(al.Unavailable)
	}
	if err := apphost.ServeHandler(ctx, listener, propertyPhotoHandler(opts.dir, assets)); err != nil {
		return al.Reject(al.Unavailable)
	}
	return nil
}
