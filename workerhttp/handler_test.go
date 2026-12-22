package workerhttp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func workerCertificates(t *testing.T) (*x509.CertPool, []tls.Certificate) {
	t.Helper()
	now := time.Now()
	key, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	root, e := x509.CreateCertificate(rand.Reader, ca, ca, key, priv)
	if e != nil {
		t.Fatal(e)
	}
	issuer, e := x509.ParseCertificate(root)
	if e != nil {
		t.Fatal(e)
	}
	pool := x509.NewCertPool()
	pool.AddCert(issuer)
	workers := make([]tls.Certificate, 0, 3)
	for i := int64(2); i < 5; i++ {
		pub, private, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		c := &x509.Certificate{SerialNumber: big.NewInt(i), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		der, e := x509.CreateCertificate(rand.Reader, c, issuer, pub, priv)
		if e != nil {
			t.Fatal(e)
		}
		workers = append(workers, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private})
	}
	return pool, workers
}

func TestWorkerHTTPAuthenticatedClaimAndReplay(t *testing.T) {
	q, e := workerqueue.New(new(al.Memory), std.Registry().Snapshot(), al.RealClock{}, workerqueue.Config{
		Nodes: []string{"first", "second"}, Lease: 30 * time.Second, RetryDelay: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	f := al.New("remote_fixture", al.Ports{"value": al.Int})
	f.Outputs["result"] = al.Ref("inputs.value")
	if _, e = q.Submit(context.Background(), "sample", f, al.Inputs{"value": int64(math.MaxInt64)}, 1); e != nil {
		t.Fatal(e)
	}
	roots, certs := workerCertificates(t)
	pins := map[[sha256.Size]byte]string{sha256.Sum256(certs[0].Certificate[0]): "first", sha256.Sum256(certs[1].Certificate[0]): "second"}
	h, e := NewHandler(q, pins, 2)
	if e != nil {
		t.Fatal(e)
	}
	delete(pins, sha256.Sum256(certs[0].Certificate[0]))

	insecure := httptest.NewRecorder()
	h.ServeHTTP(insecure, httptest.NewRequest(http.MethodPost, "http://localhost/v1/claim", bytes.NewBufferString(`{"version":1}`)))
	if insecure.Code != http.StatusForbidden {
		t.Fatalf("non-TLS accepted: %s", insecure.Body.String())
	}
	server := httptest.NewUnstartedServer(h)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
	server.StartTLS()
	defer server.Close()
	client := func(i int) *http.Client {
		transport := server.Client().Transport.(*http.Transport).Clone()
		defer t.Cleanup(transport.CloseIdleConnections)
		if i >= 0 {
			transport.TLSClientConfig.Certificates = []tls.Certificate{certs[i]}
		}
		return &http.Client{Transport: transport, Timeout: 5 * time.Second}
	}
	first, second, unknown := client(0), client(1), client(2)
	call := func(c *http.Client, path string, obj al.Inputs, code int) al.Inputs {
		t.Helper()
		payload, e := json.Marshal(obj)
		if e != nil {
			t.Fatal(e)
		}
		resp, e := c.Post(server.URL+path, "application/json", bytes.NewReader(payload))
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		if e != nil || resp.StatusCode != code || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s %v", path, resp.StatusCode, raw, e)
		}
		body, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		return body.(al.Inputs)
	}
	claim := al.Inputs{"version": int64(1)}
	if e := call(unknown, "/v1/claim", claim, http.StatusForbidden); e["error"] != "policy_denied" {
		t.Fatal(e)
	}
	call(first, "/v1/claim", al.Inputs{"version": int64(1), "node": "second"}, http.StatusBadRequest)
	a := call(first, "/v1/claim", claim, http.StatusOK)
	if a["state"] != "assigned" || a["inputs"].(al.Inputs)["value"] != int64(math.MaxInt64) {
		t.Fatal(a)
	}
	if res := call(second, "/v1/claim", claim, http.StatusOK); res["state"] != "empty" {
		t.Fatal(res)
	}
	finish := al.Inputs{"version": int64(1), "job": a["job"], "attempt": a["attempt"], "token": a["token"],
		"plan_hash": a["plan_hash"], "task_hash": a["task_hash"], "outputs": al.Inputs{"result": int64(math.MaxInt64)}}
	if e := call(second, "/v1/finish", finish, http.StatusConflict); e["error"] != "conflict" {
		t.Fatal(e)
	}
	done := call(first, "/v1/finish", finish, http.StatusOK)
	replay := call(first, "/v1/finish", finish, http.StatusOK)
	if done["status"] != "succeeded" || done["due"] != replay["due"] || replay["job"] != done["job"] {
		t.Fatal(done, replay)
	}
	finish["outputs"] = al.Inputs{"result": int64(-1)}
	call(first, "/v1/finish", finish, http.StatusConflict)
}

func TestWorkerClientComputesPortableBundledAssignment(t *testing.T) {
	ctx := context.Background()
	atoms := std.Registry().Snapshot()
	q, e := workerqueue.New(new(al.Memory), atoms, nil, workerqueue.Config{Nodes: []string{"worker"}, Lease: 10 * time.Second, RetryDelay: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	bundle := `loom bundle 1;
def worker.copy@1.0.0 {
 loom 1;
 formula mirror;
 input n: int64;
 output n = $inputs.n;
}
entry {
 loom 1;
 formula job;
 input n: int64;
 let result = worker.copy@1.0.0(n = $inputs.n);
 output result = $steps.result;
}`
	comp := al.Compiler{Atoms: atoms}
	p, e := textdsl.CompileWorkflowDocument([]byte(bundle), comp)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = q.SubmitDocument(ctx, "portable", raw, al.Inputs{"n": int64(math.MinInt64)}, 1); e != nil {
		t.Fatal(e)
	}
	workerRoots, ids := workerCertificates(t)
	h, e := NewHandler(q, map[[sha256.Size]byte]string{sha256.Sum256(ids[0].Certificate[0]): "worker"}, 1)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(h)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: workerRoots}
	server.StartTLS()
	defer server.Close()
	coordinatorRoots := x509.NewCertPool()
	coordinatorRoots.AddCert(server.Certificate())
	withoutTrust, e := NewClient(server.URL, x509.NewCertPool(), ids[0], 2*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer withoutTrust.CloseIdleConnections()
	if _, ok, e := withoutTrust.Claim(ctx); ok || !al.Is(e, al.Unavailable) {
		t.Fatalf("unauthenticated coordinator: %t %v", ok, e)
	}
	client, e := NewClient(server.URL, coordinatorRoots, ids[0], 2*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer client.CloseIdleConnections()
	a, ok, e := client.Claim(ctx)
	if e != nil || !ok || a.Attempt != 1 || a.Job != "portable" || a.PlanHash != p.Hash() {
		t.Fatalf("claim: %v %t %v", a, ok, e)
	}
	drift := a
	drift.PlanHash = strings.Repeat("f", 64)
	if _, err := Compute(ctx, atoms, drift); !al.Is(err, al.Version) {
		t.Fatalf("mismatched plan: %v", err)
	}
	drift = a
	drift.LeaseUntil = time.Now().Add(-time.Second)
	if _, err := Compute(ctx, atoms, drift); !al.Is(err, al.Conflict) {
		t.Fatalf("stale assignment: %v", err)
	}
	out, e := Compute(ctx, atoms, a)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := client.Finish(ctx, a, out, al.Failed); !al.Is(e, al.Invalid) {
		t.Fatalf("ambiguous completion: %v", e)
	}
	res, e := client.Finish(ctx, a, out, "")
	if e != nil || res.Status != workerqueue.Succeeded {
		t.Fatalf("completion: %v %v", res, e)
	}
	next, e := client.Finish(ctx, a, out, "")
	if e != nil || next != res {
		t.Fatalf("retry: %v %v", next, e)
	}
	confirmed, e := q.Get(a.Job)
	if e != nil || !bytes.Contains(confirmed.Result, []byte("-9223372036854775808")) {
		t.Fatalf("result: %v %v", confirmed, e)
	}
	if _, ok, e := client.Claim(ctx); ok || e != nil {
		t.Fatalf("terminal job was leased again: %t %v", ok, e)
	}
}
