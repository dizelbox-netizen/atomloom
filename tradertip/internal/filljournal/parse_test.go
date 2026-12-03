package filljournal

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCapturedParseMatchesNativeFileValidationAndIdentity(t *testing.T) {
	path, raw := writeJournal(t, record(2, 2, 0, 0), record(3, 5, 0, 0))
	a, err := Read(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse(context.Background(), raw)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("captured and native parsers differ", err)
	}
	raw[0] = '['
	if b.Orders["order"].CumulativeShares != 5 || b.Orders["order"].CumulativeShares != a.Orders["order"].CumulativeShares {
		t.Fatal("captured input aliases returned evidence")
	}
}

func TestCapturedParseDistinguishesEmptyMissingCorruptAndCancelled(t *testing.T) {
	missing, err := Read(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if err != nil || missing.Available {
		t.Fatal("missing file invented")
	}
	empty, err := Parse(context.Background(), nil)
	if err != nil || !empty.Available || empty.SourceBytes != 0 {
		t.Fatal("explicit empty captured journal lost", err)
	}
	for _, raw := range [][]byte{[]byte("{}"), []byte("{}\n"), []byte("null\n")} {
		if _, err := Parse(context.Background(), raw); err == nil {
			t.Fatal("corrupt captured journal accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, nil); err == nil {
		t.Fatal("cancelled empty capture accepted")
	}
	path := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := Read(context.Background(), path)
	if err != nil || !reflect.DeepEqual(empty, fromFile) {
		t.Fatal("empty read/parse differ", err)
	}
}
