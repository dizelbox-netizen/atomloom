//go:build darwin || linux || freebsd

package projectdata

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const RegistryPath = "/api/project-data/storages"

// MetadataHTTP is an opt-in, read-only handler. The host must supply verified
// owner authentication (not user-supplied body/header identity); no default
// mount, no registration HTTP route and no raw filesystem path input.
func MetadataHTTP(r *DurableRegistry, host string, authenticate func(*http.Request) (string, bool)) (http.Handler, error) {
	h, p, e := net.SplitHostPort(host)
	ip := net.ParseIP(h)
	port, pe := strconv.Atoi(p)
	if r == nil || authenticate == nil || e != nil || ip == nil || !ip.IsLoopback() || pe != nil || port < 1 || port > 65535 {
		return nil, al.Reject(al.Denied)
	}
	origin := "http://" + host
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		refuse := func(status int) { w.WriteHeader(status); _, _ = w.Write([]byte("{\"error\":\"refused\"}")) }
		peer, peerPort, pe := net.SplitHostPort(q.RemoteAddr)
		peerIP := net.ParseIP(peer)
		peerN, pne := strconv.Atoi(peerPort)
		if pe != nil || peerIP == nil || !peerIP.IsLoopback() || pne != nil || peerN < 1 || peerN > 65535 {
			refuse(403)
			return
		}
		if q.Host != host || q.Method != http.MethodPost || q.URL.Path != RegistryPath || q.URL.EscapedPath() != RegistryPath || q.URL.RawQuery != "" || q.URL.ForceQuery || q.URL.IsAbs() || q.URL.Host != "" || len(q.Header.Values("Origin")) != 1 || q.Header.Get("Origin") != origin || len(q.Header.Values("Content-Type")) != 1 || q.Header.Get("Content-Type") != "application/json" {
			refuse(403)
			return
		}
		if site := q.Header.Values("Sec-Fetch-Site"); len(site) > 1 || len(site) == 1 && site[0] != "same-origin" {
			refuse(403)
			return
		}
		owner, ok := authenticate(q)
		if !ok || !ownerOK(owner) {
			refuse(403)
			return
		}
		if len(q.TransferEncoding) != 0 || q.ContentLength < 1 || q.ContentLength > 4096 {
			refuse(413)
			return
		}
		raw, e := io.ReadAll(io.LimitReader(q.Body, 4097))
		if e != nil || len(raw) > 4096 || int64(len(raw)) != q.ContentLength {
			refuse(413)
			return
		}
		if !scalarJSONStrings(string(raw)) {
			refuse(422)
			return
		}
		v, e := al.Decode(raw)
		if e != nil {
			refuse(422)
			return
		}
		m, ok := v.(al.Inputs)
		if !ok {
			refuse(422)
			return
		}
		action, ok := m["action"].(string)
		if !ok {
			refuse(422)
			return
		}
		var out any
		switch action {
		case "list":
			if len(m) != 1 {
				refuse(422)
				return
			}
			var x []any
			x, e = r.List(q.Context(), owner)
			out = al.Inputs{"storages": x}
		case "inspect":
			id, ok := m["project_id"].(string)
			if len(m) != 2 || !ok || !pinPattern.MatchString(id) {
				refuse(422)
				return
			}
			out, e = r.Inspect(q.Context(), owner, id)
		case "history":
			id, ok := m["project_id"].(string)
			lim, lk := m["limit"].(int64)
			if len(m) != 3 || !ok || !pinPattern.MatchString(id) || !lk || lim < 1 || lim > 128 {
				refuse(422)
				return
			}
			out, e = r.History(q.Context(), owner, id, int(lim))
		default:
			refuse(422)
			return
		}
		if e != nil {
			refuse(403)
			return
		}
		body, e := json.Marshal(out)
		if e != nil || len(body) > 256<<10 {
			refuse(500)
			return
		}
		_, _ = w.Write(body)
	}), nil
}

// ServeMetadata owns an explicitly bound numeric loopback TCP listener after
// validation. No proxy headers or wildcard listeners; bounded HTTP lifecycle.
// The owner authenticator must be local, trusted and context-bounded.
func ServeMetadata(ctx context.Context, l *net.TCPListener, r *DurableRegistry, authenticate func(*http.Request) (string, bool)) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if l == nil {
		return al.Reject(al.Denied)
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || addr.IP == nil || !addr.IP.IsLoopback() || addr.Zone != "" || addr.Port < 1 || addr.Port > 65535 {
		return al.Reject(al.Denied)
	}
	h, e := MetadataHTTP(r, addr.String(), authenticate)
	if e != nil {
		return e
	}
	server := &http.Server{Handler: h, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if server.Shutdown(stop) != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	e = server.Serve(l)
	close(done)
	<-stopped
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
