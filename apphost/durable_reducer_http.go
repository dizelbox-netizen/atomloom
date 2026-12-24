package apphost

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const DurableReducerTokenBytes = 64

// CheckDurableReducerToken accepts a fixed 64-byte lowercase hexadecimal
// bearer token. It does not generate one, test its entropy, or log it.
func CheckDurableReducerToken(token []byte) error {
	if len(token) != DurableReducerTokenBytes {
		return al.Reject(al.Invalid)
	}
	for _, c := range token {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

// NewDurableReducerHandler exposes only the explicitly selected durable
// reducer and one bearer-authenticated local POST route. Callers must bind
// 127.0.0.1 and use ServeHandler with its numeric listener authority check.
// This profile is intentionally for owner-controlled native clients, not
// browser credentials, cross-origin requests, public deployment, or TLS.
// The token is digested immediately; this handler retains no raw token.
func NewDurableReducerHandler(reducer *DurableReducer, authority string, token []byte) (http.Handler, error) {
	if reducer == nil {
		return nil, al.Reject(al.Invalid)
	}
	point, e := netip.ParseAddrPort(authority)
	if e != nil || point.Addr() != netip.AddrFrom4([4]byte{127, 0, 0, 1}) || point.Port() == 0 || point.String() != authority {
		return nil, al.Reject(al.Denied)
	}
	if e := CheckDurableReducerToken(token); e != nil {
		return nil, e
	}
	expected := sha256.Sum256(token)
	slots := make(chan struct{}, 8)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// No browser ambient action. The stock outer ServeHandler also
		// requires the exact bound authority. Reject every Origin (including
		// an empty, same-origin or repeated Origin), cookies and browser
		// Fetch Metadata. No CORS response headers or preflight handler.
		if r.Host != authority || len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("Cookie")) != 0 ||
			len(r.Header.Values("Sec-Fetch-Site")) != 0 || len(r.Header.Values("Sec-Fetch-Mode")) != 0 ||
			len(r.Header.Values("Sec-Fetch-Dest")) != 0 || len(r.Header.Values("Sec-Fetch-User")) != 0 {
			replyError(w, 403, "authority_denied")
			return
		}
		if r.URL.IsAbs() || r.URL.Host != "" || r.URL.Path != "/api/apply" || r.URL.EscapedPath() != r.URL.Path ||
			r.URL.RawQuery != "" || r.URL.ForceQuery {
			replyError(w, 404, "route_not_found")
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			replyError(w, 405, "method_not_allowed")
			return
		}
		// Verify exactly one unambiguous Bearer header before the handler
		// reads the application body or enters the reducer/Store. The HTTP
		// transport itself may receive or drain bytes from a refused request.
		// A fixed-length digest comparison does not branch on the matching
		// prefix. Malformed and
		// wrong tokens produce the same small response with no token data.
		auth := r.Header.Values("Authorization")
		authorized := false
		if len(auth) == 1 && strings.HasPrefix(auth[0], "Bearer ") &&
			len(auth[0]) == len("Bearer ")+DurableReducerTokenBytes {
			candidate := []byte(auth[0][len("Bearer "):])
			digest := sha256.Sum256(candidate)
			wellFormed := CheckDurableReducerToken(candidate) == nil
			clear(candidate)
			authorized = subtle.ConstantTimeCompare(digest[:], expected[:]) == 1 && wellFormed
		}
		if !authorized {
			w.Header().Set("WWW-Authenticate", "Bearer")
			replyError(w, 401, "unauthorized")
			return
		}
		ids := r.Header.Values("Idempotency-Key")
		if len(ids) != 1 || !durableReducerRequestID.MatchString(ids[0]) {
			replyError(w, 400, "invalid_input")
			return
		}
		content := r.Header.Values("Content-Type")
		if len(content) != 1 || len(r.Header.Values("Content-Encoding")) != 0 || len(r.Trailer) != 0 {
			replyError(w, 415, "expected_json_body")
			return
		}
		media, params, e := mime.ParseMediaType(content[0])
		if e != nil || media != "application/json" || len(params) != 0 && !(len(params) == 1 && strings.EqualFold(params["charset"], "utf-8")) {
			replyError(w, 415, "expected_json_body")
			return
		}
		if r.Body == nil {
			replyError(w, 400, "invalid_input")
			return
		}
		if r.ContentLength > MaxDurableReducerRequestBytes {
			replyError(w, 413, "limit")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			replyError(w, 503, "busy")
			return
		}
		body := http.MaxBytesReader(w, r.Body, MaxDurableReducerRequestBytes)
		defer body.Close()
		raw, e := io.ReadAll(body)
		if e != nil {
			var maximum *http.MaxBytesError
			if errors.As(e, &maximum) {
				replyError(w, 413, "limit")
			} else {
				replyError(w, 400, "invalid_input")
			}
			return
		}
		// Trailers are not used or accepted as late request metadata.
		if len(r.Trailer) != 0 {
			replyError(w, 400, "invalid_input")
			return
		}
		receipt, e := reducer.Apply(r.Context(), ids[0], raw)
		if e != nil {
			code := al.CodeOf(e)
			status := 422
			switch code {
			case al.Invalid:
				status = 400
			case al.Conflict:
				status = 409
			case al.Limit:
				status = 413
			case al.Denied:
				status = 403
			case al.Unavailable, al.Temporary:
				status = 503
			case al.Canceled:
				status = 504
			case al.Failed:
				status = 500
			}
			// Never disclose a handler error's stage, source node, body,
			// token, paths, state, or exception message.
			replyError(w, status, string(code))
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(receipt)
	}), nil
}
