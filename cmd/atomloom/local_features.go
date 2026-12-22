package main

import (
	"runtime"

	al "github.com/dizelbox-netizen/atomloom"
)

type localFeatureReport struct {
	Schema   int             `json:"schema"`
	OS       string          `json:"os"`
	Arch     string          `json:"arch"`
	Compiled map[string]bool `json:"compiled"`
}

// Reports build surface, not runtime authorization, device readiness,
// deployment or platform support commitments. It performs no host I/O.
func localFeatures(args []string) (localFeatureReport, error) {
	if len(args) != 0 {
		return localFeatureReport{}, al.Reject(al.Invalid)
	}
	return localFeatureReport{Schema: 1, OS: runtime.GOOS, Arch: runtime.GOARCH, Compiled: map[string]bool{
		"pure_protocol": true, "local_hub": true,
		"local_watch": watchStoreBuilt, "local_checkpoint": watchStoreBuilt,
		"local_event": eventStoreBuilt, "local_queue": queueStoreBuilt, "worker_tls_loopback": queueStoreBuilt,
	}}, nil
}
