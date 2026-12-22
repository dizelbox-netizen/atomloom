package workerhttp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

var wireDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Client makes explicit, bounded requests to one configured HTTPS origin.
// It never submits, retries or starts a worker loop on its own.
type Client struct {
	origin    string
	http      *http.Client
	transport *http.Transport
}

// NewClient requires a caller-specified trust store and a client identity.
// The hostname in origin is verified using the standard TLS implementation.
func NewClient(origin string, roots *x509.CertPool, identity tls.Certificate, timeout time.Duration) (*Client, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") || roots == nil ||
		len(identity.Certificate) == 0 || identity.PrivateKey == nil || timeout <= 0 || timeout > 30*time.Second {
		return nil, al.Reject(al.Invalid)
	}
	// Use a dedicated transport with no proxy and no cross-origin redirect.
	tr := &http.Transport{
		TLSClientConfig:    &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots.Clone(), Certificates: []tls.Certificate{identity}},
		DisableCompression: true, MaxIdleConns: 2, MaxIdleConnsPerHost: 2, MaxConnsPerHost: 4,
		IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: timeout,
		ResponseHeaderTimeout: timeout, MaxResponseHeaderBytes: 16 << 10,
	}
	c := &http.Client{Transport: tr, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{origin: "https://" + u.Host, http: c, transport: tr}, nil
}

func (c *Client) CloseIdleConnections() { c.transport.CloseIdleConnections() }

func (c *Client) request(ctx context.Context, path string, doc al.Inputs) (al.Inputs, error) {
	body, e := json.Marshal(doc)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(body) > maxRequest {
		return nil, al.Reject(al.Limit)
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+path, bytes.NewReader(body))
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := c.http.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		return nil, al.Reject(al.Unavailable)
	}
	defer resp.Body.Close()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, al.Reject(al.Denied)
	}
	if media != "application/json" || resp.Header.Get("Content-Encoding") != "" {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, maxRequest+1))
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	if len(raw) > maxRequest {
		return nil, al.Reject(al.Limit)
	}
	value, e := al.Decode(raw)
	msg, ok := value.(al.Inputs)
	if e != nil || !ok || msg["version"] != int64(1) {
		return nil, al.Reject(al.Invalid)
	}
	if resp.StatusCode != http.StatusOK {
		if len(msg) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		code, _ := msg["error"].(string)
		switch al.Code(code) {
		case al.Denied, al.Invalid, al.Unavailable, al.Conflict, al.Version, al.Limit, al.Temporary, al.Canceled, al.Failed:
			return nil, al.Reject(al.Code(code))
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if _, hasError := msg["error"]; hasError {
		return nil, al.Reject(al.Invalid)
	}
	return msg, nil
}

// Claim returns the assignment authorized for the client's certificate.
func (c *Client) Claim(ctx context.Context) (workerqueue.Assignment, bool, error) {
	msg, e := c.request(ctx, "/v1/claim", al.Inputs{"version": int64(1)})
	if e != nil {
		return workerqueue.Assignment{}, false, e
	}
	if msg["state"] == "empty" && len(msg) == 2 {
		return workerqueue.Assignment{}, false, nil
	}
	a := workerqueue.Assignment{}
	a.Job, _ = msg["job"].(string)
	a.Token, _ = msg["token"].(string)
	a.PlanHash, _ = msg["plan_hash"].(string)
	a.TaskHash, _ = msg["task_hash"].(string)
	attempt, _ := msg["attempt"].(int64)
	expires, _ := msg["lease_until"].(string)
	a.LeaseUntil, e = time.Parse(time.RFC3339Nano, expires)
	formula, formulaOK := msg["formula"].(al.Inputs)
	inputs, inputOK := msg["inputs"].(al.Inputs)
	if len(msg) != 10 || msg["state"] != "assigned" || !nodeName.MatchString(a.Job) || !wireDigest.MatchString(a.Token) ||
		!wireDigest.MatchString(a.PlanHash) || !wireDigest.MatchString(a.TaskHash) || attempt < 1 || attempt > 16 ||
		e != nil || !formulaOK || !inputOK {
		return workerqueue.Assignment{}, false, al.Reject(al.Invalid)
	}
	a.Attempt = int(attempt)
	a.Formula, _ = json.Marshal(formula)
	a.Inputs, _ = json.Marshal(inputs)
	return a, true, nil
}

// Finish sends one result or a typed failure for a previously received lease.
// Replay is explicit: callers decide whether to retry an ambiguous response.
func (c *Client) Finish(ctx context.Context, a workerqueue.Assignment, outputs al.Inputs, failure al.Code) (workerqueue.Receipt, error) {
	if (outputs == nil) == (failure == "") || !nodeName.MatchString(a.Job) || a.Attempt < 1 || a.Attempt > 16 ||
		!wireDigest.MatchString(a.Token) || !wireDigest.MatchString(a.PlanHash) || !wireDigest.MatchString(a.TaskHash) {
		return workerqueue.Receipt{}, al.Reject(al.Invalid)
	}
	doc := al.Inputs{"version": int64(1), "job": a.Job, "attempt": a.Attempt, "token": a.Token, "plan_hash": a.PlanHash, "task_hash": a.TaskHash}
	if outputs != nil {
		doc["outputs"] = outputs
	} else {
		doc["failure"] = failure
	}
	msg, e := c.request(ctx, "/v1/finish", doc)
	if e != nil {
		return workerqueue.Receipt{}, e
	}
	status, _ := msg["status"].(string)
	code, ok := msg["failure"].(string)
	due, _ := msg["due"].(string)
	t, e := time.Parse(time.RFC3339Nano, due)
	if len(msg) != 7 || msg["state"] != "committed" || msg["job"] != a.Job || msg["attempt"] != int64(a.Attempt) ||
		!ok || e != nil {
		return workerqueue.Receipt{}, al.Reject(al.Invalid)
	}
	switch workerqueue.Status(status) {
	case workerqueue.Succeeded:
		if code != "" {
			return workerqueue.Receipt{}, al.Reject(al.Invalid)
		}
	case workerqueue.Retrying, workerqueue.Rejected:
		if code == "" {
			return workerqueue.Receipt{}, al.Reject(al.Invalid)
		}
	default:
		return workerqueue.Receipt{}, al.Reject(al.Invalid)
	}
	return workerqueue.Receipt{Job: a.Job, Attempt: a.Attempt, Status: workerqueue.Status(status), Error: al.Code(code), Due: t}, nil
}
