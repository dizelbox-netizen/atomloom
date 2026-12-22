//go:build atomloom_experimental_no_property_demo

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExperimentalPublicPropertyCLIUnavailable(t *testing.T) {
	state := filepath.Join(t.TempDir(), "never-created.json")
	got, e := publicPropertyCommand(context.Background(), []string{"public-property-sync", "--state", state})
	if got != nil || !al.Is(e, al.Unavailable) {
		t.Fatalf("got %v (%v)", got, e)
	}
	if _, e := os.Lstat(state); !os.IsNotExist(e) {
		t.Fatalf("disabled command touched scratch state: %v", e)
	}
}
