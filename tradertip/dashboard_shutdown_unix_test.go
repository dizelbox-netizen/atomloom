//go:build unix

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestDashboardBindFailureDoesNotStartTrading(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var started atomic.Bool
	err = runWeb(context.Background(), &dashboard{addr: listener.Addr().String()}, func(context.Context) {
		started.Store(true)
	})
	if err == nil || started.Load() {
		t.Fatalf("trade loop started without an available dashboard listener: %v", err)
	}
}

func TestDashboardSIGTERMSealsInFlightCycle(t *testing.T) {
	audit := filepath.Join(t.TempDir(), "decisions")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDashboardShutdownProcess$")
	cmd.Env = append(os.Environ(), "TRADERTIP_SHUTDOWN_TEST_AUDIT="+audit)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	var addr string
	if _, err := fmt.Fscan(bufio.NewReader(stdout), &addr); err != nil {
		t.Fatal("child did not open a decision and publish its listener:", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	body := bufio.NewReader(stream.Body)
	line, err := body.ReadString('\n')
	if stream.StatusCode != http.StatusOK || err != nil || line != "event: status\n" {
		t.Fatalf("stream was not active before shutdown: HTTP %d %q %v", stream.StatusCode, line, err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, body); err != nil {
		t.Fatal("shutdown did not close the active event stream:", err)
	}
	// Permit the last audit write only after the server has canceled its stream.
	if _, err := stdin.Write([]byte{1}); err != nil {
		t.Fatal("process exited before the in-flight decision could be recorded:", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	log, err := os.Open(filepath.Join(audit, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	records, err := readDecisionAudit(log, 2<<20)
	if err != nil || len(records) != 7 || records[len(records)-2].Stage != "cycle_end" {
		t.Fatalf("shutdown did not seal the final cycle: records=%d, error=%v", len(records), err)
	}
}

func TestDashboardShutdownProcess(t *testing.T) {
	dir := os.Getenv("TRADERTIP_SHUTDOWN_TEST_AUDIT")
	if dir == "" {
		return
	}
	ctx, stop := applicationSignalContext()
	defer stop()
	journal, err := newDecisionAuditJournal(dir, decisionTestCode, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	envelope := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{}, nil)
	cycle := &decisionCycleAudit{journal: journal, id: journal.cycleID()}
	if err := journal.write(decisionAuditRecord{Cycle: cycle.id, Stage: "decision", ActionIndex: -1, Envelope: envelope}); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{preview: true, hub: newRealtimeHub(), pf: NewBrokerPortfolio("")}
	err = serveDashboard(ctx, d, listener, func(ctx context.Context) {
		fmt.Println(listener.Addr())
		<-ctx.Done()
		var release [1]byte
		if _, err := io.ReadFull(os.Stdin, release[:]); err != nil {
			t.Error(err)
			return
		}
		cycle.stage("after_rebalance", envelope.Output.Actions)
		cycle.stage("execution_candidates", envelope.Output.Actions)
		cycle.action(0, envelope.Output.Actions[0], "risk_entry_denied")
		cycle.end()
	})
	if err != nil {
		t.Error(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
}
