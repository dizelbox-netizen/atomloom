package main

import "path/filepath"

// Passed by value to each study; dashboards never share a mutable global root.
type behaviorPaths struct{ Data, Raw string }

func defaultBehaviorPaths() behaviorPaths { return behaviorPaths{Data: "data", Raw: simRawRoot} }
func (p behaviorPaths) cacheDir() string  { return filepath.Join(p.Data, "behavior", "cache") }
func (p behaviorPaths) rulesPath() string {
	return filepath.Join(p.Data, "behavior", "stock-behavior.json")
}
func (p behaviorPaths) lastPath() string { return filepath.Join(p.Data, "behavior", "last-study.json") }
func (d *dashboard) behaviorPaths() behaviorPaths {
	if d.behPaths != nil {
		return *d.behPaths
	}
	p := defaultBehaviorPaths()
	if d.tuneDataDir != "" {
		p.Data = d.tuneDataDir
	}
	return p
}
