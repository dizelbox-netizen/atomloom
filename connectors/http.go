package connectors

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// JSONEndpoint registers a single host-owned, read-only HTTPS endpoint. The
// formula supplies no URL, method, headers, credentials or request body.
type JSONEndpoint struct {
	Name    string
	Version string
	URL     string
	Output  al.Kind
	// Transport is trusted embedding code and may set local credentials. A nil
	// value disables environment proxies and uses the system TLS trust roots.
	Transport http.RoundTripper
}

func (x JSONEndpoint) Register(r *al.Registry) (al.Terms, error) {
	u, err := url.Parse(x.URL)
	if r == nil || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Opaque != "" || len(x.URL) > 2048 {
		return al.Terms{}, al.Reject(al.Invalid)
	}
	transport := x.Transport
	if transport == nil {
		if defaults, ok := http.DefaultTransport.(*http.Transport); ok {
			t := defaults.Clone()
			t.Proxy = nil
			transport = t
		} else {
			// The global default is mutable; do not silently use an injected transport.
			return al.Terms{}, al.Reject(al.Denied)
		}
	}
	target := u.String()
	client := &http.Client{Transport: transport, Timeout: 4 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	atom := al.Func{Descriptor: al.Spec{Name: x.Name, Version: x.Version, Inputs: al.Ports{}, Output: x.Output,
		Effect: al.Read, Capabilities: []string{"https.read"}}, Apply: func(ctx context.Context, _ al.Inputs) (any, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		req.Header.Set("Accept", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return nil, al.Reject(al.Unavailable)
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, al.Reject(al.Unavailable)
		}
		content, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if err != nil || (content != "application/json" && !strings.HasSuffix(content, "+json")) {
			return nil, al.Reject(al.Invalid)
		}
		const limit = 512 << 10
		if res.ContentLength > limit {
			return nil, al.Reject(al.Limit)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil {
			return nil, al.Reject(al.Unavailable)
		}
		if len(body) > limit {
			return nil, al.Reject(al.Limit)
		}
		out, err := al.Decode(body)
		if err != nil || !al.Matches(x.Output, out) {
			return nil, al.Reject(al.Invalid)
		}
		return out, nil
	}}
	if err = r.Register(atom); err != nil {
		return al.Terms{}, err
	}
	return al.Terms{Resource: target}, nil
}
