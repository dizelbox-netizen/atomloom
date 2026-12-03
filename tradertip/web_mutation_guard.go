package main

import (
	"net/http"
	"net/url"
	"strings"
)

// Browser request provenance protects every mutating dashboard route, including
// trading, funding and runtime switches. CLI clients without browser headers
// remain supported. This is CSRF protection, not authentication or LIVE approval.
func protectDashboardMutations(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		refuse := func() {
			noStore(w)
			http.Error(w, "управляющий запрос с другого сайта отклонён", http.StatusForbidden)
		}
		if sites := r.Header.Values("Sec-Fetch-Site"); len(sites) > 1 || len(sites) == 1 && sites[0] != "same-origin" && sites[0] != "none" {
			refuse()
			return
		}
		if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && !dashboardSameOrigin(r, origins[0]) {
			refuse()
			return
		}
		next.ServeHTTP(w, r)
	})
}

func dashboardSameOrigin(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Opaque != "" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if u.Scheme != scheme {
		return false
	}
	// Browsers omit a scheme's default port in Origin. Accept both equivalent
	// spellings while keeping different ports (and subdomains) separate.
	host := func(value string) string {
		value = strings.ToLower(value)
		if scheme == "http" {
			return strings.TrimSuffix(value, ":80")
		}
		return strings.TrimSuffix(value, ":443")
	}
	return host(u.Host) == host(r.Host)
}
