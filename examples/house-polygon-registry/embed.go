// Package housepolygonregistry exposes the house registry without fabricated inputs.
package housepolygonregistry

import _ "embed"

//go:embed flow.loom.json
var formula string

//go:embed kirov-prepared.json
var kirovPrepared string

func Formula() string { return formula }

// KirovPrepared returns a draft outline and source availability, not a feed.
func KirovPrepared() string { return kirovPrepared }

//go:embed normalized-input.schema.json
var normalizedInputSchema string

// NormalizedInputSchema provides the authored shape for this exact formula.
func NormalizedInputSchema() string { return normalizedInputSchema }
