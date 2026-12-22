package webdata

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"net/http"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxHTTPPoolRuns bounds all admitted live runs, including the active one.
const MaxHTTPPoolRuns = 16

// HTTPPool owns one HTTPS transport for one trusted host profile. Live runs
// are serialized, including the guarded POST and its verification read.
// Use NewHTTPPool. Copies of the handle share the same lifecycle.
type HTTPPool struct {
	state *httpPoolState
}

type httpPoolState struct {
	mu         sync.Mutex
	roots      *x509.CertPool
	client     *http.Client
	origin     string
	credential [sha256.Size]byte
	active     chan struct{}
	admitted   int
	cancel     context.CancelFunc
	changed    chan struct{}
	closed     bool
}

// NewHTTPPool copies the host's TLS trust anchors. A nil pool of roots uses
// the system trust store. The HTTPS URL determines the TLS server name.
func NewHTTPPool(roots *x509.CertPool) *HTTPPool {
	if roots != nil {
		roots = roots.Clone()
	}
	return &HTTPPool{state: &httpPoolState{
		roots: roots, active: make(chan struct{}, 1), changed: make(chan struct{}),
	}}
}

// Invalidate cancels active and queued live runs and discards the current
// transport. Call it when revoking permissions, even if the token is unchanged.
// A request already sent may still have reached the destination.
func (p *HTTPPool) Invalidate() { p.reset(false) }

// Close invalidates the pool and permanently rejects further live runs.
// Offline replay remains independent of the pool.
func (p *HTTPPool) Close() error {
	p.reset(true)
	return nil
}

func (p *HTTPPool) reset(final bool) {
	if p == nil || p.state == nil {
		return
	}
	s := p.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = final
	close(s.changed)
	if !final {
		s.changed = make(chan struct{})
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.discard()
}

func (s *httpPoolState) discard() {
	if s.client != nil {
		s.client.CloseIdleConnections()
	}
	s.client = nil
	s.origin = ""
	s.credential = [sha256.Size]byte{}
}

// begin takes a bounded slot before compilation and before any journal
// reservation. A waiter from a prior generation can never acquire a new one.
func (p *HTTPPool) begin(ctx context.Context) (context.Context, error) {
	if p == nil || p.state == nil {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s := p.state
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, al.Reject(al.Denied)
	}
	if s.admitted >= MaxHTTPPoolRuns {
		s.mu.Unlock()
		return nil, al.Reject(al.Limit)
	}
	s.admitted++
	changed := s.changed
	s.mu.Unlock()
	acquired := false
	select {
	case s.active <- struct{}{}:
		acquired = true
	case <-changed:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !acquired || ctx.Err() != nil || s.closed || s.changed != changed {
		if acquired {
			<-s.active
		}
		s.admitted--
		return nil, al.Reject(al.Canceled)
	}
	ctx, s.cancel = context.WithCancel(ctx)
	return ctx, nil
}

func (s *httpPoolState) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.cancel = nil
	s.admitted--
	<-s.active
}

// RunHTTPSequence uses the same manifest checks as RunHTTPSequence and
// reuses the pool's connection only with the same HTTPS authority and bearer.
func (p *HTTPPool) RunHTTPSequence(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPSequenceOptions) (HTTPResult, error) {
	if opts.Replay != nil {
		return RunHTTPSequence(ctx, registry, formula, input, opts)
	}
	ctx, err := p.begin(ctx)
	if err != nil {
		return HTTPResult{}, err
	}
	defer p.state.end()
	return httpRunner{pool: p.state}.sequence(ctx, registry, formula, input, opts, false)
}

// RunHTTPAction reuses only the transport. The host still supplies a fresh
// registry, the reviewed plan hash, a stable operation ID and a durable store.
func (p *HTTPPool) RunHTTPAction(ctx context.Context, registry *al.Registry, formula []byte, input al.Inputs, opts HTTPActionOptions) (HTTPActionResult, error) {
	if opts.Replay != nil {
		return RunHTTPAction(ctx, registry, formula, input, opts)
	}
	ctx, err := p.begin(ctx)
	if err != nil {
		return HTTPActionResult{}, err
	}
	defer p.state.end()
	return httpRunner{pool: p.state}.action(ctx, registry, formula, input, opts)
}

type httpRunner struct {
	roots *x509.CertPool
	pool  *httpPoolState
}

// The caller has already checked every exact URL and the single origin.
// The host cannot substitute a transport, redirect policy or cookie jar.
func (r httpRunner) client(ctx context.Context, firstURL, bearer string, reuse bool) (*http.Client, func(), error) {
	s := r.pool
	if s == nil {
		client := httpGETClient(r.roots, reuse)
		return client, client.CloseIdleConnections, nil
	}
	u, err := urlDataURL(firstURL)
	if err != nil {
		return nil, nil, al.Reject(al.Invalid)
	}
	credential := sha256.Sum256([]byte(bearer))
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.closed {
		return nil, nil, al.Reject(al.Canceled)
	}
	if s.client == nil || s.origin != u.Host || s.credential != credential {
		s.discard()
		s.origin, s.credential = u.Host, credential
		s.client = httpGETClient(s.roots, true)
		s.client.Transport.(*http.Transport).IdleConnTimeout = 30 * time.Second
	}
	client := s.client
	return client, func() {
		// A connection could finish dialing concurrently with invalidation.
		s.mu.Lock()
		defer s.mu.Unlock()
		if client != s.client {
			client.CloseIdleConnections()
		}
	}, nil
}

type httpOnStepKey struct{}

// WithHTTPOnStep observes each completed top-level step of a guarded HTTP
// or browser run, including pure atoms and offline replay. The callback runs synchronously
// in plan order. Keep it short and do not start another run on the same pool.
func WithHTTPOnStep(ctx context.Context, fn func(id string, completed, total int)) context.Context {
	return context.WithValue(ctx, httpOnStepKey{}, fn)
}

func (r *HTTPResult) onStep(ctx context.Context) func(string, int, int) {
	return observeSteps(ctx, &r.Steps)
}

func observeSteps(ctx context.Context, steps *[]string) func(string, int, int) {
	fn, _ := ctx.Value(httpOnStepKey{}).(func(string, int, int))
	return func(id string, completed, total int) {
		*steps = append(*steps, id)
		if fn != nil {
			fn(id, completed, total)
		}
	}
}

type httpAuthorizationKey struct{}

type httpAuthorization struct {
	check func(context.Context, string) error
	prior *httpAuthorization
}

// WithHTTPAuthorization adds a live pre-dispatch authorization check to the
// guarded HTTP runners. Each callback must return nil for the named request.
// A nil function fails closed. Replay and skipped submissions perform no check.
// The caller's error details are never returned to the formula.
func WithHTTPAuthorization(ctx context.Context, fn func(ctx context.Context, step string) error) context.Context {
	prior, _ := ctx.Value(httpAuthorizationKey{}).(*httpAuthorization)
	return context.WithValue(ctx, httpAuthorizationKey{}, &httpAuthorization{check: fn, prior: prior})
}

func authorizeHTTP(ctx context.Context, step string) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	gate, _ := ctx.Value(httpAuthorizationKey{}).(*httpAuthorization)
	for ; gate != nil; gate = gate.prior {
		if gate.check == nil || gate.check(ctx, step) != nil {
			return al.Reject(al.Denied)
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
	}
	return nil
}
