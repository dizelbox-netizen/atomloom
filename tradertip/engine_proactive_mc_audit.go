package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"tradertip/internal/durablefile"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
)

// Closed data are content-addressed once; each candidate receipt retains its
// original observation/parameters/seed/result. This journal grants no authority.
func (e *Engine) recordProactiveMC(report proactive.MCGate) error {
	if e.statePath == "" {
		return fmt.Errorf("durable MC audit path required")
	}
	if info, err := os.Lstat(e.statePath + ".mc.jsonl"); err == nil {
		if !info.Mode().IsRegular() || info.Size() >= 64<<20 {
			return fmt.Errorf("MC journal unavailable or 64 MiB budget exhausted; archive required")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if report.Input.DataID != "" {
		raw, err := report.Input.DataArtifact()
		if err != nil {
			return err
		}
		path := filepath.Join(e.statePath+".mc-data", report.Input.DataID+".json")
		stored, err := researchstore.ReadFile(path, 1<<20)
		if err == nil {
			if !bytes.Equal(stored, raw) {
				return fmt.Errorf("MC data object changed")
			}
		} else if os.IsNotExist(err) {
			if entries, err := os.ReadDir(filepath.Dir(path)); err == nil {
				if len(entries) >= 4096 {
					return fmt.Errorf("MC data object budget exhausted; archive required")
				}
			} else if !os.IsNotExist(err) {
				return err
			}
			if err := durablefile.Write(path, raw, 0600); err != nil {
				return err
			}
		} else {
			return err
		}
	}
	report.Input.Bars = nil
	report.Input.Increments = nil
	return appendAccountingJSON(e.statePath+".mc.jsonl", struct {
		Schema string           `json:"schema"`
		Report proactive.MCGate `json:"report"`
	}{"mc-candidate-report-v1", report})
}
