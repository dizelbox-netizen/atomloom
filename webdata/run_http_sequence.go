package webdata

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxHTTPGets bounds the exact host-approved requests in one execution.
const MaxHTTPGets = 8

// HTTPGet authorizes a single named step and exact URL. Repeating a URL
// requires a separate entry with a different step ID.
type HTTPGet struct {
	Step string `json:"step"`
	URL  string `json:"url"`
}

// HTTPReply supplies one offline response body in the authorized order.
type HTTPReply struct {
	Step string `json:"step"`
	Body string `json:"body"`
}

type HTTPSequenceOptions struct {
	Gets   []HTTPGet   `json:"gets"`
	Bearer string      `json:"-"`
	Replay []HTTPReply `json:"-"`
}

func (o HTTPSequenceOptions) validate(single bool) error {
	if len(o.Gets) > MaxHTTPGets || len(o.Replay) > MaxHTTPGets {
		return al.Reject(al.Limit)
	}
	if len(o.Gets) == 0 || single && len(o.Gets) != 1 || o.Replay != nil && len(o.Replay) != len(o.Gets) {
		return al.Reject(al.Invalid)
	}
	if o.Bearer != "" && (o.Replay != nil || len(o.Bearer) > MaxHTTPBearerBytes || !bearerSyntax.MatchString(o.Bearer)) {
		return al.Reject(al.Invalid)
	}
	origin := ""
	seen := map[string]bool{}
	for i, item := range o.Gets {
		if !single && (item.Step == "" || len(item.Step) > 64 || seen[item.Step]) {
			return al.Reject(al.Invalid)
		}
		seen[item.Step] = true
		u, err := urlDataURL(item.URL)
		if err != nil || urlDataHTTP(u) != nil || u.Scheme != "https" || strings.Contains(item.URL, "#") || u.String() != item.URL ||
			i != 0 && u.Host != origin {
			return al.Reject(al.Denied)
		}
		origin = u.Host
		if o.Replay != nil {
			reply := o.Replay[i]
			if len(reply.Body) > 1<<20 {
				return al.Reject(al.Limit)
			}
			if reply.Step != item.Step || !utf8.ValidString(reply.Body) {
				return al.Reject(al.Invalid)
			}
		}
	}
	return nil
}

// RunHTTPSequence requires the host's exact, ordered step IDs and URLs.
// Each URL is compared to the formula's resolved argument at dispatch.
// A non-nil Replay must provide every reply and disables all networking.
func RunHTTPSequence(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPSequenceOptions) (HTTPResult, error) {
	return runHTTPProfile(ctx, registry, formula, input, opts, nil, false)
}

type connectionKey struct{}

// Go can transparently retry a GET on a fresh connection when a reused
// socket breaks. With a serial HTTP/1 pool of size one, marking the first
// acquired connection and refusing a redial prevents a second transmission.
func oneHTTPConnection(ctx context.Context) context.Context {
	taken := new(atomic.Bool)
	ctx = context.WithValue(ctx, connectionKey{}, taken)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { taken.Store(true) },
	})
}

func httpGETClient(roots *x509.CertPool, reuse bool) *http.Client {
	tr := readerTransport()
	tr.TLSClientConfig.RootCAs = roots
	if reuse {
		tr.DisableKeepAlives = false
		tr.MaxConnsPerHost = 1
		tr.MaxIdleConns = 1
		tr.MaxIdleConnsPerHost = 1
		tr.Protocols = new(http.Protocols)
		tr.Protocols.SetHTTP1(true)
		dial := net.Dialer{Timeout: 3 * time.Second}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			taken, ok := ctx.Value(connectionKey{}).(*atomic.Bool)
			if !ok || !taken.CompareAndSwap(false, true) {
				return nil, al.Reject(al.Denied)
			}
			return dial.DialContext(ctx, network, addr)
		}
	}
	return &http.Client{Transport: tr, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
