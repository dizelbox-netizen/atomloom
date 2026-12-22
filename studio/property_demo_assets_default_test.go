//go:build !atomloom_experimental_no_property_demo

package studio

import (
	"io/fs"
	"slices"
	"testing"
)

func TestDedicatedPropertyAssetInventory(t *testing.T) {
	entries, e := fs.ReadDir(propertyAssetFiles, "assets")
	if e != nil {
		t.Fatal(e)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"public-property.html", "public-property.js"}) {
		t.Fatalf("property assets: %v", names)
	}
}
