package sourcebundle

import "fmt"

// These are existing static UI resources, not general data/config extensions.
const (
	RunLedgerScriptPath = "webui/assets/research_runs.js"
	RunLedgerJSONPath   = "webui/assets/portfolio_runs.json"
	RunLedgerCSVPath    = "webui/assets/portfolio_runs.csv"
)

// RequireRunLedgerAssets checks this known component before a new app build.
// It does not reinterpret a historical content identity or attest all sources.
// Verify remains usable by old registry/build-record inspection independently.
func RequireRunLedgerAssets(identity Identity) error {
	if identity.ID() == "" {
		return fmt.Errorf("verified source identity required for asset inventory")
	}
	paths := map[string]bool{}
	for _, name := range identity.Paths() {
		paths[name] = true
	}
	if !paths[RunLedgerScriptPath] && !paths[RunLedgerJSONPath] && !paths[RunLedgerCSVPath] {
		return nil
	}
	for _, name := range []string{RunLedgerScriptPath, RunLedgerJSONPath, RunLedgerCSVPath} {
		if !paths[name] {
			return fmt.Errorf("declared run-ledger build lacks required static resource: %s", name)
		}
	}
	return nil
}
