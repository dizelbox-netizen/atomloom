package main

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type shortAnnouncement struct{ line []byte }

func (w *shortAnnouncement) Write(p []byte) (int, error) {
	w.line = append(w.line, p...)
	return len(p) - 1, nil
}

func TestServeAnnounceShortWriteClosesListener(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	path := filepath.Join("..", "..", "examples", "workbench-capacity-app")
	w := new(shortAnnouncement)
	opts := appCLIOptions{address: "127.0.0.1:0", announce: true, lockPath: filepath.Join(path, "app.lock.json")}
	if e := serveAnnounced(ctx, std.Registry().Snapshot(), filepath.Join(path, "app.json"), opts, w); !al.Is(e, al.Failed) {
		t.Fatal(e)
	}
	var got struct {
		Address string `json:"address"`
	}
	if e := json.Unmarshal(w.line, &got); e != nil || got.Address == "" {
		t.Fatal("short write did not reach an owned listener", e)
	}
	c, e := net.DialTimeout("tcp", got.Address, time.Second)
	if e == nil {
		c.Close()
		t.Fatal("listener survived failed announcement")
	}
}
