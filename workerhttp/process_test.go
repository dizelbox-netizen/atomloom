package workerhttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

type localPeerFixture struct {
	Origin                  string
	Roots, Certificate, Key []byte
	ExpectWork              bool
}

func TestLocalWorkerPeer(t *testing.T) {
	if os.Getenv("ATOMLOOM_TEST_LOCAL_PEER") != "1" {
		t.Skip("test subprocess only")
	}
	var setup localPeerFixture
	if e := json.NewDecoder(os.Stdin).Decode(&setup); e != nil {
		t.Fatal(e)
	}
	origin, e := url.Parse(setup.Origin)
	if e != nil || net.ParseIP(origin.Hostname()) == nil || !net.ParseIP(origin.Hostname()).IsLoopback() {
		t.Fatal("fixture requires a loopback origin")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(setup.Roots) {
		t.Fatal("test server trust not available")
	}
	id, e := tls.X509KeyPair(setup.Certificate, setup.Key)
	if e != nil {
		t.Fatal(e)
	}
	client, e := NewClient(setup.Origin, roots, id, 3*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer client.CloseIdleConnections()
	ctx := context.Background()
	a, ok, e := client.Claim(ctx)
	if e != nil || ok != setup.ExpectWork {
		t.Fatalf("claim did not match fixture: %t %v", ok, e)
	}
	if !ok {
		return
	}
	out, e := Compute(ctx, std.Registry().Snapshot(), a)
	if e != nil {
		t.Fatal(e)
	}
	receipt, e := client.Finish(ctx, a, out, "")
	if e != nil || receipt.Status != workerqueue.Succeeded {
		t.Fatalf("completion failed: %v", e)
	}
}

func TestWorkerInIndependentLocalProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	r := std.Registry()
	q, e := workerqueue.New(new(al.Memory), r.Snapshot(), nil, workerqueue.Config{Nodes: []string{"peer"}, Lease: 10 * time.Second, RetryDelay: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	f := al.New("process_fixture", al.Ports{"value": al.Int})
	f.Outputs["value"] = al.Ref("inputs.value")
	if _, e = q.Submit(ctx, "process_job", f, al.Inputs{"value": int64(math.MaxInt64)}, 1); e != nil {
		t.Fatal(e)
	}
	ca, ids := workerCertificates(t)
	handler, e := NewHandler(q, map[[sha256.Size]byte]string{sha256.Sum256(ids[0].Certificate[0]): "peer"}, 1)
	if e != nil {
		t.Fatal(e)
	}
	host := httptest.NewUnstartedServer(handler)
	host.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca}
	host.StartTLS()
	defer host.Close()
	encoded, e := x509.MarshalPKCS8PrivateKey(ids[0].PrivateKey)
	if e != nil {
		t.Fatal(e)
	}
	fixture := localPeerFixture{
		Origin:      host.URL,
		Roots:       pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: host.Certificate().Raw}),
		Certificate: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ids[0].Certificate[0]}),
		Key:         pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}),
	}
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	for _, expected := range []bool{true, false} {
		fixture.ExpectWork = expected
		body, e := json.Marshal(fixture)
		if e != nil {
			t.Fatal(e)
		}
		peer := exec.CommandContext(ctx, self, "-test.run=^TestLocalWorkerPeer$")
		peer.Env = []string{"ATOMLOOM_TEST_LOCAL_PEER=1"}
		peer.Stdin = bytes.NewReader(body)
		if output, e := peer.CombinedOutput(); e != nil {
			t.Fatalf("separate worker process failed: %v %s", e, output)
		}
	}
	result, e := q.Get("process_job")
	if e != nil || result.Attempt != 1 || result.Status != workerqueue.Succeeded ||
		!bytes.Equal(result.Result, []byte(`{"value":9223372036854775807}`)) {
		t.Fatalf("coordinator snapshot differs: %v %v", result, e)
	}
}
