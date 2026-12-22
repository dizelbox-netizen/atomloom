package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestWorkerTLSPilotRejectsNonLoopbackBeforeReadingIdentity(t *testing.T) {
	ctx := context.Background()
	identity := []string{"--cert", "missing.pem", "--key", "missing.key", "--ca", "missing-ca.pem"}
	worker := func(context.Context, process.Work) (process.WorkResult, error) {
		t.Fatal("unexpected execution")
		return process.WorkResult{}, nil
	}
	for _, host := range []string{"https://0.0.0.0:9090", "https://192.0.2.5:9090", "https://localhost:9090", "https://[::]:9090"} {
		args := append([]string{"worker-tls-once", "--url", host}, identity...)
		if v, e := workerTLSOnce(ctx, args, worker); v != nil || !al.Is(e, al.Denied) {
			t.Fatalf("unexpected remote URL outcome: %v %v", v, e)
		}
	}
	var out bytes.Buffer
	args := append([]string{"queue-tls-serve", "--addr", "0.0.0.0:9090", "--dir", "state", "--worker-a", strings.Repeat("1", 64)}, identity...)
	if e := queueTLSServe(ctx, args, &out); !al.Is(e, al.Denied) || out.Len() != 0 {
		t.Fatalf("unexpected bind: %v %s", e, out.Bytes())
	}
}
