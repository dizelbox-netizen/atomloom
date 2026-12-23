//go:build darwin || linux || freebsd

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTLSWorkerCLIIndependentProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("local standalone CLI build")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	dir := t.TempDir()
	cli := filepath.Join(dir, "atomloom")
	build := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-p=1", "-buildvcs=false", "-mod=readonly", "-o", cli, ".")
	build.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOFLAGS=", "GOAUTH=off", "GOPRIVATE=", "GONOPROXY=none", "GONOSUMDB=none", "GOVCS=*:off", "GOMAXPROCS=2")
	if b, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, b)
	}
	write := func(name string, data []byte) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if e := os.WriteFile(file, data, 0600); e != nil {
			t.Fatal(e)
		}
		return file
	}
	now := time.Now()
	material := func(serial int64) (*x509.Certificate, ed25519.PublicKey, ed25519.PrivateKey) {
		t.Helper()
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		return &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour)}, pub, priv
	}
	ca, caPublic, caKey := material(1)
	ca.IsCA, ca.BasicConstraintsValid, ca.KeyUsage = true, true, x509.KeyUsageCertSign
	root, e := x509.CreateCertificate(rand.Reader, ca, ca, caPublic, caKey)
	if e != nil {
		t.Fatal(e)
	}
	ca, e = x509.ParseCertificate(root)
	if e != nil {
		t.Fatal(e)
	}
	caFile := write("test-ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root}))
	identity := func(name string, serial int64, server bool) ([]string, string) {
		t.Helper()
		c, pub, priv := material(serial)
		c.KeyUsage = x509.KeyUsageDigitalSignature
		if server {
			c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
			c.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
		} else {
			c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		leaf, e := x509.CreateCertificate(rand.Reader, c, ca, pub, caKey)
		if e != nil {
			t.Fatal(e)
		}
		secret, e := x509.MarshalPKCS8PrivateKey(priv)
		if e != nil {
			t.Fatal(e)
		}
		return []string{"--cert", write(name+".pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf})),
				"--key", write(name+"-key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})), "--ca", caFile},
			fmt.Sprintf("%x", sha256.Sum256(leaf))
	}
	server, _ := identity("server", 2, true)
	client, pin := identity("worker", 3, false)
	untrusted, _ := identity("unpinned", 4, false)
	run := func(want al.Code, args ...string) al.Inputs {
		t.Helper()
		cmd := exec.CommandContext(ctx, cli, args...)
		cmd.Dir = dir
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		raw := stdout.Bytes()
		if want != "" {
			if err == nil || len(raw) != 0 {
				t.Fatalf("%s expected failure", args[0])
			}
			raw = stderr.Bytes()
		} else if err != nil || stderr.Len() != 0 {
			t.Fatalf("%s: %v %s", args[0], err, stderr.String())
		}
		value, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		got := value.(al.Inputs)
		if want != "" && got["code"] != string(want) {
			t.Fatalf("%s: %v wanted %s", args[0], got, want)
		}
		return got
	}
	src := write("calculation.loom", []byte(`loom bundle 1;
def pilot.transfer@1.0.0 {
 loom 1;
 formula transfer;
 input n: int64;
 output n = $inputs.n;
}
entry {
 loom 1;
 formula pilot;
 input n: int64;
 let row = pilot.transfer@1.0.0(n = $inputs.n);
 let result = object.get_int64@1.0.0(object = $steps.row, field = "n");
 output result = $steps.result;
}`))
	formula := run("", "compile-text", src)
	wire, e := json.Marshal(al.Inputs{"schema": 1, "id": "test_job", "formula": formula,
		"inputs": al.Inputs{"n": int64(math.MinInt64)}, "max_attempts": 1})
	if e != nil {
		t.Fatal(e)
	}
	store := filepath.Join(dir, "queue")
	queued := run("", "queue-submit", "--dir", store, "--job", write("synthetic-job.json", wire))
	if queued["status"] != "queued" {
		t.Fatal(queued)
	}
	cmd := exec.CommandContext(ctx, cli, append([]string{"queue-tls-serve", "--dir", store, "--addr", "127.0.0.1:0", "--worker-a", pin}, server...)...)
	cmd.Dir = dir
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	done := false
	defer func() {
		if !done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	line, e := bufio.NewReader(stdout).ReadBytes('\n')
	ready, e2 := al.Decode(line)
	if e != nil || e2 != nil {
		t.Fatalf("startup %v %v", e, e2)
	}
	endpoint := ready.(al.Inputs)["bound"].(string)
	if !strings.HasPrefix(endpoint, "https://127.0.0.1:") {
		t.Fatal("test not on loopback")
	}
	workerArgs := []string{"worker-tls-once", "--url", endpoint}
	run(al.Denied, append(append([]string{}, workerArgs...), untrusted...)...)
	doneReply := run("", append(workerArgs, client...)...)
	if doneReply["processed"] != int64(1) || doneReply["receipts"].([]any)[0].(al.Inputs)["status"] != "succeeded" {
		t.Fatal(doneReply)
	}
	if idle := run("", append(workerArgs, client...)...); idle["processed"] != int64(0) {
		t.Fatal(idle)
	}
	if e = cmd.Process.Signal(os.Interrupt); e != nil {
		t.Fatal(e)
	}
	e = cmd.Wait()
	done = true
	if e != nil {
		t.Fatal(e)
	}
	result := run("", "queue-result", "--dir", store, "--job", "test_job")
	if result["result"].(al.Inputs)["result"] != int64(math.MinInt64) {
		t.Fatal(result)
	}
}
