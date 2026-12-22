package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

type unreadableCachePair struct{ calls int }

func (r *unreadableCachePair) Read([]byte) (int, error) {
	r.calls++
	return 0, errors.New("private-marker")
}

func TestCachePairDraftStdinParity(t *testing.T) {
	raw := []byte(`{"schema":1,"name":"pinned","inputs":{"row":"object"},"steps":[{"id":"first","use":"object.get_int64@1.0.0","with":{"object":{"ref":"inputs.row"},"field":{"value":"private-marker"}}},{"id":"second","use":"object.get_int64@1.0.0","with":{"object":{"ref":"inputs.row"},"field":{"value":"private-marker"}}}],"outputs":{"first":{"ref":"steps.first"},"second":{"ref":"steps.second"}}}`)
	raw = append(raw, '\r', '\n')
	f, err := al.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := al.Compile(std.Registry().Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	pin := sha256.Sum256(raw)
	tail := []string{hex.EncodeToString(pin[:]), "--plan", plan.Hash(), "--first", "first", "--second", "second"}
	stdinArgs := append([]string{"draft-cache-pair", "--profile", "v1", "--source-stdin"}, tail...)
	path := filepath.Join(t.TempDir(), "formula.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	fileArgs := append([]string{"draft-cache-pair", "--profile", "v1", "--source", path}, tail...)
	unused := new(unreadableCachePair)
	a, err := cachePairDraftCommand(t.Context(), fileArgs, unused)
	if err != nil || unused.calls != 0 {
		t.Fatalf("path input failed: %v", err)
	}
	b, err := cachePairDraftCommand(t.Context(), stdinArgs, bytes.NewReader(raw))
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("stdin parity failed: %v", err)
	}
	var receipt lab.CachePairDraft
	if err := json.Unmarshal(b.(json.RawMessage), &receipt); err != nil || receipt.SourceSHA256 != tail[0] ||
		receipt.Status != "review_only" || receipt.First != "first" || receipt.Second != "second" {
		t.Fatalf("wrong receipt: %v", err)
	}
	check := func(ctx context.Context, args []string, reader interface{ Read([]byte) (int, error) }, code al.Code) {
		t.Helper()
		got, err := cachePairDraftCommand(ctx, args, reader)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("expected refusal %s: %v", code, err)
		}
	}
	check(t.Context(), stdinArgs, bytes.NewReader(raw[:len(raw)-2]), al.Conflict)
	check(t.Context(), stdinArgs, strings.NewReader(strings.Repeat(" ", lab.MaxDraftBytes+1)), al.Limit)
	check(t.Context(), stdinArgs, new(unreadableCachePair), al.Unavailable)
	check(t.Context(), stdinArgs, nil, al.Invalid)
	check(t.Context(), append([]string{"draft-cache-pair", "--profile", "v1", "--source-stdin", path}, tail...), unused, al.Invalid)
	check(t.Context(), append([]string{"draft-cache-pair", "--profile", "v1", "--source", "-"}, tail...), unused, al.Invalid)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	check(canceled, stdinArgs, unused, al.Canceled)
	if unused.calls != 0 {
		t.Fatal("invalid or canceled request consumed stdin")
	}
}
