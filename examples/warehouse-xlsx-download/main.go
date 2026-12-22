package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	warehouse "github.com/dizelbox-netizen/atomloom/examples/warehouse-csv-xlsx"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const routePath = "/api/warehouse-report"
const output = "xlsx_base64"
const contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
const disposition = `attachment; filename="warehouse-report.xlsx"`
const maxBody = 256 << 10
const maxEncodedBytes = 1 << 20

func compile(pin string) (*apphost.Application, error) {
	digest, e := hex.DecodeString(pin)
	if e != nil || len(digest) != 32 || hex.EncodeToString(digest) != pin {
		return nil, al.Reject(al.Invalid)
	}
	source, _ := warehouse.Fixture()
	b, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	atoms := std.Registry().Snapshot()
	plan, e := b.Compile(al.Compiler{Atoms: atoms})
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if plan.Hash() != pin {
		return nil, al.Reject(al.Conflict)
	}
	const named = "local.warehouse_xlsx@1.0.0"
	raw, e := json.Marshal(al.Inputs{
		"schema": 1, "name": "warehouse-xlsx-download",
		"operations": map[string]textdsl.JSONDocument{named: b.JSONDocument(plan)},
		"routes":     []al.Inputs{{"method": "POST", "path": routePath, "use": named, "format": "json", "output": output}},
	})
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	app, e := apphost.Compile(raw, atoms)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	routes := app.Report().Routes
	if len(routes) != 1 || routes[0].Method != "POST" || routes[0].Path != routePath || routes[0].Format != "json" ||
		routes[0].Output != output || routes[0].Plan != pin || len(routes[0].Inputs) != 1 || routes[0].Inputs["text"] != al.String {
		return nil, al.Reject(al.Conflict)
	}
	return app, nil
}

func workbook(encoded string) ([]byte, error) {
	if len(encoded) == 0 || len(encoded) > maxEncodedBytes {
		return nil, al.Reject(al.Limit)
	}
	data, e := base64.StdEncoding.Strict().DecodeString(encoded)
	if e != nil || base64.StdEncoding.EncodeToString(data) != encoded || !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return nil, al.Reject(al.Invalid)
	}
	return data, nil
}

type attachment struct {
	app  *apphost.Application
	pin  string
	slot chan struct{}
}

func (h attachment) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	deny := func(status int, code string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"` + code + `"}`))
	}
	if r.URL.Path != routePath || r.URL.EscapedPath() != routePath || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.IsAbs() {
		deny(http.StatusNotFound, "not_found")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		deny(http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" || len(r.Header.Values("Origin")) > 1 ||
		(len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") != "http://"+r.Host) {
		deny(http.StatusForbidden, "authority_denied")
		return
	}
	t, p, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || e != nil || t != "application/json" ||
		(len(p) != 0 && !(len(p) == 1 && p["charset"] == "utf-8")) || len(r.Header.Values("Content-Encoding")) != 0 {
		deny(http.StatusUnsupportedMediaType, "expected_json")
		return
	}
	select {
	case h.slot <- struct{}{}:
		defer func() { <-h.slot }()
	default:
		deny(http.StatusServiceUnavailable, "unavailable")
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if e != nil {
		deny(http.StatusRequestEntityTooLarge, "body_unavailable")
		return
	}
	v, e := al.Decode(raw)
	in, ok := v.(al.Inputs)
	if e != nil || !ok || len(in) != 1 || al.KindOf(in["text"]) != al.String {
		deny(http.StatusBadRequest, "invalid_input")
		return
	}
	outputs, e := h.app.InvokeRoute(r.Context(), http.MethodPost, routePath, h.pin, in)
	if e != nil {
		if al.CodeOf(e) == al.Invalid {
			deny(http.StatusUnprocessableEntity, "invalid_report_input")
		} else {
			deny(http.StatusServiceUnavailable, "report_unavailable")
		}
		return
	}
	encoded, ok := outputs[output].(string)
	if !ok || len(outputs) != 1 {
		deny(http.StatusServiceUnavailable, "report_unavailable")
		return
	}
	data, e := workbook(encoded)
	if e != nil || r.Context().Err() != nil {
		deny(http.StatusServiceUnavailable, "report_unavailable")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func serve(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return al.Reject(al.Invalid)
	}
	pin := args[0]
	app, e := compile(pin)
	if e != nil {
		return e
	}
	l, e := apphost.OpenLoopback(ctx, "127.0.0.1:0")
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer l.Close()
	if e = json.NewEncoder(os.Stdout).Encode(al.Inputs{"addr": l.Addr().String()}); e != nil {
		return al.Reject(al.Unavailable)
	}
	return apphost.ServeHandler(ctx, l, attachment{app: app, pin: pin, slot: make(chan struct{}, 2)})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := serve(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, al.CodeOf(e))
		os.Exit(1)
	}
}
