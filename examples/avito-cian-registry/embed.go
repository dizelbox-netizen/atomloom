// Package avitocianregistry exposes the exact pinned, capture-free local
// preview workflow to Studio. It exposes neither data nor a connector.
package avitocianregistry

import (
	"bytes"
	_ "embed"
)

//go:embed flow.loom
var formula string

//go:embed sources.pack.json
var pack []byte

// Workflow returns the immutable authored text and a detached pack copy.
func Workflow() (string, []byte) { return formula, bytes.Clone(pack) }
