package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const (
	propertyServeRenderer = "render.table_page@1.0.0"
	propertyServeCSP      = "sandbox; default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
	propertyServeSlots    = 2
)

type propertyServeOptions struct {
	dir, addr string
	side      appShadowSide
}

func parsePropertyServe(args []string) (propertyServeOptions, error) {
	var opts propertyServeOptions
	if len(args) != 10 || args[0] != "property-serve" ||
		args[1] != "--store" || !packWrapPath(args[2]) ||
		args[3] != "--app" || !packWrapPath(args[4]) ||
		args[5] != "--lock" || !packWrapPath(args[6]) || !formulaPin(args[7]) ||
		args[8] != "--addr" {
		return opts, al.Reject(al.Invalid)
	}
	addr, err := netip.ParseAddrPort(args[9])
	if err != nil || !addr.Addr().IsLoopback() || addr.Addr().Zone() != "" {
		return opts, al.Reject(al.Invalid)
	}
	opts.dir, opts.addr = args[2], addr.String()
	opts.side = appShadowSide{manifest: args[4], lock: args[6], pin: args[7]}
	return opts, nil
}

// A lock proves exact plan bytes but does not sanitize arbitrary HTML. The
// served page must come directly from the unwrapped stock renderer, whose
// fixed template escapes every cell and has no external assets or links.
func sealPropertyServeRenderer(s al.Snapshot, raw []byte) error {
	decoded, err := al.Decode(raw)
	if err != nil {
		return err
	}
	doc, ok := decoded.(al.Inputs)
	if !ok {
		return al.Reject(al.Denied)
	}
	routes, ok := doc["routes"].([]any)
	if !ok {
		return al.Reject(al.Denied)
	}
	op := ""
	for _, v := range routes {
		route, ok := v.(al.Inputs)
		if ok && route["path"] == propertyReportPath && route["method"] == http.MethodPost {
			op, _ = route["use"].(string)
			break
		}
	}
	operations, _ := doc["operations"].(al.Inputs)
	f, ok := operations[op].(al.Inputs)
	if op == "" || !ok {
		return al.Reject(al.Denied)
	}
	outputs, _ := f["outputs"].(al.Inputs)
	page, ok := outputs["page"].(al.Inputs)
	if !ok || len(page) != 1 {
		return al.Reject(al.Denied)
	}
	ref, ok := page["ref"].(string)
	step, starts := strings.CutPrefix(ref, "steps.")
	if !ok || !starts || step == "" {
		return al.Reject(al.Denied)
	}
	nodes, ok := f["steps"].([]any)
	if !ok {
		return al.Reject(al.Denied)
	}
	for _, v := range nodes {
		n, ok := v.(al.Inputs)
		if !ok || n["id"] != step {
			continue
		}
		if n["use"] != propertyServeRenderer {
			return al.Reject(al.Denied)
		}
		if _, control := n["control"]; control {
			return al.Reject(al.Denied)
		}
		spec, found := s.Lookup(propertyServeRenderer)
		if !found || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.String ||
			!maps.Equal(spec.Inputs, al.Ports{"title": al.String, "columns": al.Array, "rows": al.Records}) {
			return al.Reject(al.Denied)
		}
		return nil
	}
	return al.Reject(al.Denied)
}

func propertyServeHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", propertyServeCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func propertyServeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(al.Inputs{"error": code})
}

func propertyServeHandler(dir string, report preparedPropertyReport) http.Handler {
	slots := make(chan struct{}, propertyServeSlots)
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
		rendered, err := renderPropertyReport(r.Context(), dir, report)
		if err != nil {
			switch al.CodeOf(err) {
			case al.Unavailable, al.Temporary:
				propertyServeError(w, http.StatusServiceUnavailable, "source_unavailable")
			case al.Limit:
				propertyServeError(w, http.StatusUnprocessableEntity, "limit")
			case al.Canceled:
				propertyServeError(w, http.StatusGatewayTimeout, "canceled")
			default:
				propertyServeError(w, http.StatusInternalServerError, "report_unavailable")
			}
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, rendered.HTML)
	})
}

func propertyServe(ctx context.Context, s al.Snapshot, args []string, out io.Writer) error {
	return propertyServeWithListener(ctx, s, args, out, apphost.OpenLoopback, apphost.ServeHandler)
}

func propertyServeWithListener(
	ctx context.Context, s al.Snapshot, args []string, out io.Writer,
	open func(context.Context, string) (net.Listener, error),
	serve func(context.Context, net.Listener, http.Handler) error,
) error {
	opts, err := parsePropertyServe(args)
	if err != nil {
		return err
	}
	prepareCtx, cancel := context.WithTimeout(ctx, propertyReportTimeout)
	defer cancel()
	prepared, err := preparePropertyReport(prepareCtx, s, opts.side)
	if err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if err = sealPropertyServeRenderer(s, prepared.manifest); err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if _, err = readPropertyReportRegistry(opts.dir); err != nil {
		return al.Reject(al.CodeOf(err))
	}
	if prepareCtx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	cancel()
	listener, err := open(ctx, opts.addr)
	if err != nil {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		return al.Reject(al.Unavailable)
	}
	defer listener.Close()
	if out == nil {
		out = io.Discard
	}
	if _, err := fmt.Fprintf(out, "AtomLoom Property: http://%s/\n", listener.Addr()); err != nil {
		return al.Reject(al.Unavailable)
	}
	if err := serve(ctx, listener, propertyServeHandler(opts.dir, prepared)); err != nil {
		return al.Reject(al.Unavailable)
	}
	return nil
}
