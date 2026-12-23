package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"net/url"
	"strconv"
	"strings"
)

func registerRedirectAudit(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "http.audit_saved_redirect_chain", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: auditSavedRedirectChain})
}

type redirectOrigin struct {
	scheme, host string
	port         uint64
}
type redirectKey struct {
	origin      redirectOrigin
	path, query string
	forced      bool
}

func redirectIdentity(u *url.URL) redirectKey {
	port := uint64(80)
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, _ = strconv.ParseUint(u.Port(), 10, 16)
	} // validated by urlDataHTTP
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return redirectKey{redirectOrigin{u.Scheme, strings.ToLower(u.Hostname()), port}, path, u.RawQuery, u.ForceQuery && u.RawQuery == ""}
}
func redirectRead(s string) (*url.URL, error) {
	if len(s) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	return urlDataURL(s)
}
func auditSavedRedirectChain(ctx context.Context, in al.Inputs) (any, error) {
	bad := al.Reject(al.Invalid)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if len(in) != 1 || !ok || len(rows) == 0 {
		return nil, bad
	}
	if len(rows) > 32 {
		return nil, al.Reject(al.Limit)
	}
	type hop struct {
		from, to redirectKey
		redirect bool
	}
	hops := make([]hop, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		request, r := row["request_url"].(string)
		status, s := row["status"].(int64)
		location, l := row["location"]
		if !ok || len(row) != 3 || !r || !s || !l {
			return nil, bad
		}
		req, e := redirectRead(request)
		if e != nil {
			return nil, e
		}
		if e = urlDataHTTP(req); e != nil {
			return nil, e
		}
		hops[i].from = redirectIdentity(req)
		switch status {
		case 301, 302, 303, 307, 308:
			target, ok := location.(string)
			if !ok || target == "" {
				return nil, bad
			}
			ref, e := redirectRead(target)
			if e != nil {
				return nil, e
			}
			resolved := req.ResolveReference(ref)
			if e = urlDataHTTP(resolved); e != nil {
				return nil, e
			}
			if len(resolved.String()) > 2048 {
				return nil, al.Reject(al.Limit)
			}
			hops[i].redirect = true
			hops[i].to = redirectIdentity(resolved)
		default:
			if location != nil || !(status >= 200 && status <= 299 || status >= 400 && status <= 599) {
				return nil, bad
			}
		}
	}
	mismatch, repeated, origin, downgrade, early := []any{}, []any{}, []any{}, []any{}, []any{}
	seen := make(map[redirectKey]bool, len(hops))
	for i, h := range hops {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := int64(i)
		if seen[h.from] {
			repeated = append(repeated, n)
		}
		seen[h.from] = true
		if h.redirect {
			if h.from.origin != h.to.origin {
				origin = append(origin, n)
			}
			if h.from.origin.scheme == "https" && h.to.origin.scheme == "http" {
				downgrade = append(downgrade, n)
			}
			if i+1 < len(hops) && h.to != hops[i+1].from {
				mismatch = append(mismatch, n)
			}
		} else if i+1 < len(hops) {
			early = append(early, n)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"row_count": int64(len(hops)), "mismatch_ordinals": mismatch, "repeat_ordinals": repeated,
		"origin_change_ordinals": origin, "downgrade_ordinals": downgrade, "early_terminal_ordinals": early,
		"unresolved_tail": hops[len(hops)-1].redirect}, nil
}
