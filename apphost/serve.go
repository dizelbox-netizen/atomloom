package apphost

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Listen binds to a numeric loopback address. Embedders can use Application
// as an http.Handler with their own authentication and deployment boundary.
func Listen(ctx context.Context, addr string, app *Application) error {
	l, err := OpenLoopback(ctx, addr)
	if err != nil {
		return err
	}
	defer l.Close()
	return Serve(ctx, l, app)
}

// OpenLoopback allows a supervisor to reserve its port before starting workers.
func OpenLoopback(ctx context.Context, addr string) (net.Listener, error) {
	address, err := netip.ParseAddrPort(addr)
	if err != nil || !address.Addr().IsLoopback() || address.Addr().Zone() != "" {
		return nil, errors.New("serve requires a numeric loopback address")
	}
	return (&net.ListenConfig{}).Listen(ctx, "tcp", address.String())
}

// Serve owns the listener until graceful shutdown. The TCP listener must be loopback.
func Serve(ctx context.Context, l net.Listener, app *Application) error {
	if app == nil {
		return errors.New("compiled application required")
	}
	return ServeHandler(ctx, l, app)
}

// ServeHandler provides the same loopback authority checks for other local handlers.
func ServeHandler(ctx context.Context, l net.Listener, handler http.Handler) error {
	if l == nil || handler == nil {
		return errors.New("loopback listener and handler required")
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() {
		return errors.New("serve requires a loopback TCP listener")
	}
	s := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 8 * time.Second,
		IdleTimeout: 20 * time.Second, MaxHeaderBytes: 16 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Require the bound numeric authority: no DNS rebinding or cross-origin calls.
			if r.Host != addr.String() || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+addr.String() {
				replyError(w, 403, "authority_denied")
				return
			}
			handler.ServeHTTP(w, r)
		}),
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := s.Shutdown(stop); err != nil {
			_ = s.Close()
			<-done
			return err
		}
		<-done
		return nil
	}
}
