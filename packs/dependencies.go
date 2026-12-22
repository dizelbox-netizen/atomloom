package packs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxDependencyPacks       = 32
	maxDependencySourceBytes = 8 << 20
	maxDependencyReferences  = 32768
	maxDependencyIssues      = 256
)

// PinnedSource supplies exact local manifest bytes and their trusted external
// pin. The planner neither opens paths nor finds or downloads dependencies.
type PinnedSource struct {
	Bytes  []byte
	SHA256 string
}

type PackDependencies struct {
	Pack           string   `json:"pack"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	Requires       []string `json:"requires"`
}

type DependencyIssue struct {
	Pack      string  `json:"pack"`
	Operation string  `json:"operation,omitempty"`
	Required  string  `json:"required,omitempty"`
	Stage     string  `json:"stage"`
	Code      al.Code `json:"code"`
}

type InstallPlan struct {
	Ready        bool               `json:"ready"`
	Order        []string           `json:"order"`
	Dependencies []PackDependencies `json:"dependencies"`
	Issues       []DependencyIssue  `json:"issues"`
	Truncated    bool               `json:"truncated"`
}

type dependencySource struct {
	source   PinnedSource
	formulas map[string]al.Formula
}

// PlanPinnedInstall checks a closed set of manifests against a trusted native
// snapshot, without changing any caller Library or running any formula. A Ready
// report gives a dependency-first order usable with the same exact bytes/pins.
// No report is returned for malformed manifests, pin mismatches or exceeding
// source/analysis bounds; normal compatibility issues return an unready report.
func PlanPinnedInstall(atoms al.Snapshot, sources []PinnedSource) (InstallPlan, error) {
	return planPinnedInstall(atoms, sources, nil)
}

// PreparedInstall is a read-only handle to the detached, compiled operation set.
// It cannot install more manifests or change any host library.
type PreparedInstall struct {
	library *Library
}

// Lookup returns one exact compiled pack operation. Native atoms are not
// entries in a prepared pack set.
func (p *PreparedInstall) Lookup(key string) (*al.Plan, bool) {
	if p == nil || p.library == nil {
		return nil, false
	}
	return p.library.Lookup(key)
}

// Catalog returns detached, operation-key-sorted metadata for the prepared pack set.
func (p *PreparedInstall) Catalog() []Entry {
	if p == nil || p.library == nil {
		return nil
	}
	return p.library.Catalog()
}

// PreparePinnedInstall returns the same report as PlanPinnedInstall, together
// with a detached operation set only if the report is ready. It never runs an
// operation or mutates a caller's library.
func PreparePinnedInstall(atoms al.Snapshot, sources []PinnedSource) (InstallPlan, *PreparedInstall, error) {
	var prepared *PreparedInstall
	report, err := planPinnedInstall(atoms, sources, &prepared)
	return report, prepared, err
}

func planPinnedInstall(atoms al.Snapshot, sources []PinnedSource, prepared **PreparedInstall) (InstallPlan, error) {
	if len(sources) == 0 {
		return InstallPlan{}, al.Reject(al.Invalid)
	}
	if len(sources) > maxDependencyPacks {
		return InstallPlan{}, al.Reject(al.Limit)
	}
	packs := make(map[string]dependencySource, len(sources))
	owners := map[string]string{}
	size := 0
	for _, src := range sources {
		if !validManifestPin(src.SHA256) {
			return InstallPlan{}, al.Reject(al.Invalid)
		}
		if len(src.Bytes) > 1<<20 || len(src.Bytes) > maxDependencySourceBytes-size {
			return InstallPlan{}, al.Reject(al.Limit)
		}
		size += len(src.Bytes)
		src.Bytes = bytes.Clone(src.Bytes)
		d := sha256.Sum256(src.Bytes)
		if hex.EncodeToString(d[:]) != src.SHA256 {
			return InstallPlan{}, al.Reject(al.Conflict)
		}
		id, forms, e := decodeManifest(src.Bytes)
		if e != nil {
			return InstallPlan{}, al.Reject(al.CodeOf(e))
		}
		if _, ok := packs[id]; ok {
			return InstallPlan{}, al.Reject(al.Conflict)
		}
		for key := range forms {
			_, known := owners[key]
			_, native := atoms.Lookup(key)
			if known || native {
				return InstallPlan{}, al.Reject(al.Conflict)
			}
			owners[key] = id
		}
		packs[id] = dependencySource{src, forms}
	}
	out := InstallPlan{Order: []string{}, Dependencies: []PackDependencies{}, Issues: []DependencyIssue{}}
	issue := func(v DependencyIssue) {
		if len(out.Issues) == maxDependencyIssues {
			out.Truncated = true
			return
		}
		out.Issues = append(out.Issues, v)
	}
	keys := slices.Sorted(maps.Keys(packs))
	deps := make(map[string]map[string]bool, len(packs))
	count := 0
	for _, id := range keys {
		src := packs[id]
		requires := map[string]bool{}
		for _, operation := range slices.Sorted(maps.Keys(src.formulas)) {
			f := src.formulas[operation]
			references := map[string]bool{}
			for _, step := range f.Steps {
				count++
				if count > maxDependencyReferences {
					return InstallPlan{}, al.Reject(al.Limit)
				}
				references[step.Use] = true
				if step.Control != nil {
					count += len(step.Control.Cases)
					if count > maxDependencyReferences {
						return InstallPlan{}, al.Reject(al.Limit)
					}
					for _, key := range step.Control.Cases {
						references[key] = true
					}
				}
			}
			for _, required := range slices.Sorted(maps.Keys(references)) {
				if owner, ok := owners[required]; ok {
					if owner != id {
						requires[owner] = true
					}
					continue
				}
				native, ok := atoms.Lookup(required)
				switch {
				case !ok:
					issue(DependencyIssue{id, operation, required, "resolve", al.Version})
				case native.Effect != al.Pure || len(native.Capabilities) != 0:
					issue(DependencyIssue{id, operation, required, "resolve", al.Denied})
				}
			}
		}
		deps[id] = requires
		out.Dependencies = append(out.Dependencies, PackDependencies{id, src.source.SHA256, slices.Sorted(maps.Keys(requires))})
		// slices.Sorted of an empty map is nil; keep an explicit empty JSON list.
		if len(requires) == 0 {
			out.Dependencies[len(out.Dependencies)-1].Requires = []string{}
		}
	}
	if len(out.Issues) > 0 {
		return out, nil
	}
	installed := map[string]bool{}
	order := make([]string, 0, len(keys))
	for len(order) < len(keys) {
		ready := ""
		for _, id := range keys {
			if installed[id] {
				continue
			}
			blocked := false
			for dep := range deps[id] {
				if !installed[dep] {
					blocked = true
					break
				}
			}
			if !blocked {
				ready = id
				break
			}
		}
		if ready == "" {
			break
		}
		order = append(order, ready)
		installed[ready] = true
	}
	if len(order) != len(keys) {
		var reaches func(string, string, map[string]bool) bool
		reaches = func(node, goal string, seen map[string]bool) bool {
			if seen[node] {
				return false
			}
			seen[node] = true
			for next := range deps[node] {
				if next == goal || reaches(next, goal, seen) {
					return true
				}
			}
			return false
		}
		for _, id := range keys {
			if installed[id] {
				continue
			}
			stage := "blocked_by_cycle"
			if reaches(id, id, map[string]bool{}) {
				stage = "dependency_cycle"
			}
			issue(DependencyIssue{Pack: id, Stage: stage, Code: al.Conflict})
		}
		return out, nil
	}
	// Use the actual installer/compiler on a disconnected library. This
	// checks signatures, internal recursion and expansion bounds without
	// invoking any handler or mutating callers' state.
	lib := New(atoms)
	for _, id := range order {
		src := packs[id].source
		if e := lib.InstallPinned(src.Bytes, src.SHA256); e != nil {
			issue(DependencyIssue{Pack: id, Stage: "compile", Code: al.CodeOf(e)})
			return out, nil
		}
	}
	out.Ready, out.Order = true, order
	if prepared != nil {
		*prepared = &PreparedInstall{library: lib}
	}
	return out, nil
}
