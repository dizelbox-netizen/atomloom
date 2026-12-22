package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
	"github.com/dizelbox-netizen/atomloom/workerhttp"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func workerTLSFlags(args []string, required, optional []string) (map[string]string, error) {
	if len(args)%2 != 0 || len(args) < 2*len(required) || len(args) > 2*(len(required)+len(optional)) {
		return nil, al.Reject(al.Invalid)
	}
	known := map[string]bool{}
	for _, f := range required {
		known[f] = true
	}
	for _, f := range optional {
		known[f] = true
	}
	out := map[string]string{}
	for i := 0; i < len(args); i += 2 {
		f, v := args[i], args[i+1]
		if !known[f] || out[f] != "" || !queueCLIPath(v) {
			return nil, al.Reject(al.Invalid)
		}
		out[f] = v
	}
	for _, f := range required {
		if out[f] == "" {
			return nil, al.Reject(al.Invalid)
		}
	}
	return out, nil
}

func workerTLSCredentials(opts map[string]string) (tls.Certificate, *x509.CertPool, error) {
	cert, e := readHubFile(opts["--cert"], 64<<10)
	if e != nil {
		return tls.Certificate{}, nil, safeQueueRunError(e)
	}
	key, e := readHubFile(opts["--key"], 64<<10)
	if e != nil {
		return tls.Certificate{}, nil, safeQueueRunError(e)
	}
	defer clear(key)
	identity, e := tls.X509KeyPair(cert, key)
	if e != nil {
		return tls.Certificate{}, nil, al.Reject(al.Invalid)
	}
	ca, e := readHubFile(opts["--ca"], 64<<10)
	if e != nil {
		return tls.Certificate{}, nil, safeQueueRunError(e)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return tls.Certificate{}, nil, al.Reject(al.Invalid)
	}
	return identity, pool, nil
}

func workerTLSOnce(ctx context.Context, args []string, run process.WorkerExecutor) (any, error) {
	opts, e := workerTLSFlags(args[1:], []string{"--url", "--cert", "--key", "--ca"}, nil)
	if e != nil {
		return nil, e
	}
	u, e := url.Parse(opts["--url"])
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	n, e := netip.ParseAddrPort(u.Host)
	if e != nil || !n.Addr().IsLoopback() || n.Addr().Zone() != "" || n.Port() == 0 {
		return nil, al.Reject(al.Denied)
	}
	id, roots, e := workerTLSCredentials(opts)
	if e != nil {
		return nil, e
	}
	client, e := workerhttp.NewClient(opts["--url"], roots, id, 4*time.Second)
	if e != nil {
		return nil, e
	}
	defer client.CloseIdleConnections()
	a, ok, e := client.Claim(ctx)
	if e != nil {
		return nil, e
	}
	reply := queueCLIReport{Receipts: []queueCLIReceipt{}}
	if !ok {
		return reply, nil
	}
	if !time.Now().Before(a.LeaseUntil) {
		return nil, al.Reject(al.Conflict)
	}
	child, cancel := context.WithDeadline(ctx, a.LeaseUntil)
	result, e := run(child, process.Work{Binding: a.Token, PlanHash: a.PlanHash, Formula: a.Formula, Inputs: a.Inputs})
	cancel()
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	var outputs al.Inputs
	var code al.Code
	if e != nil {
		switch al.CodeOf(e) {
		case al.Canceled, al.Temporary, al.Unavailable:
			code = al.Temporary
		default:
			code = al.Failed
		}
	} else if result.Binding != a.Token || result.PlanHash != a.PlanHash || len(result.Outputs) > 512<<10 {
		code = al.Failed
	} else {
		raw, e := al.Decode(result.Outputs)
		outputs, _ = raw.(al.Inputs)
		if e != nil || outputs == nil {
			outputs = nil
			code = al.Failed
		}
	}
	r, e := client.Finish(ctx, a, outputs, code)
	if e != nil {
		return nil, e
	}
	reply.Processed = 1
	reply.Receipts = append(reply.Receipts, queueCLIReceipt{r.Job, r.Attempt, r.Status, r.Error})
	return reply, nil
}

// queueTLSServe is an explicit local pilot. It cannot bind a non-loopback
// interface or initialize a store, nor does it host submission routes.
func queueTLSServe(ctx context.Context, args []string, out io.Writer) error {
	opts, e := workerTLSFlags(args[1:], []string{"--dir", "--addr", "--cert", "--key", "--ca", "--worker-a"}, []string{"--worker-b"})
	if e != nil {
		return e
	}
	point, e := netip.ParseAddrPort(opts["--addr"])
	if e != nil || !point.Addr().IsLoopback() || point.Addr().Zone() != "" {
		return al.Reject(al.Denied)
	}
	pins := map[[sha256.Size]byte]string{}
	for flag, node := range map[string]string{"--worker-a": "local-a", "--worker-b": "local-b"} {
		if pin := opts[flag]; pin != "" {
			if !formulaPin(pin) {
				return al.Reject(al.Invalid)
			}
			var key [sha256.Size]byte
			decoded, _ := hex.DecodeString(pin)
			copy(key[:], decoded)
			if _, exists := pins[key]; exists {
				return al.Reject(al.Conflict)
			}
			pins[key] = node
		}
	}
	id, roots, e := workerTLSCredentials(opts)
	if e != nil {
		return e
	}
	r := std.Registry()
	if e = webdata.Register(r); e != nil {
		return safeQueueRunError(e)
	}
	db, closeDB, e := openQueueCLIRunStore(opts["--dir"])
	if e != nil {
		return safeQueueRunError(e)
	}
	defer closeDB()
	q, e := workerqueue.OpenExisting(db, r.Snapshot(), nil, queueCLIConfig())
	if e != nil {
		return safeQueueRunError(e)
	}
	handler, e := workerhttp.NewHandler(q, pins, 4)
	if e != nil {
		return e
	}
	listener, e := apphost.OpenLoopback(ctx, point.String())
	if e != nil {
		return al.Reject(al.Unavailable)
	}
	defer listener.Close()
	address := listener.Addr().String()
	srv := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 6 * time.Second,
		IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert,
			ClientCAs: roots, Certificates: []tls.Certificate{id}},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != address || r.Header.Get("Origin") != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			handler.ServeHTTP(w, r)
		}),
	}
	if e = json.NewEncoder(out).Encode(al.Inputs{"bound": "https://" + address, "profile": "local-worker-tls"}); e != nil {
		return al.Reject(al.Failed)
	}
	done := make(chan error, 1)
	go func() { done <- srv.ServeTLS(listener, "", "") }()
	select {
	case e = <-done:
		if !errors.Is(e, http.ErrServerClosed) {
			return al.Reject(al.Unavailable)
		}
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if e = srv.Shutdown(stop); e != nil {
			_ = srv.Close()
		}
		<-done
	}
	return nil
}
