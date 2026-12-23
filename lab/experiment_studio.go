package lab

import al "github.com/dizelbox-netizen/atomloom"

// CheckExperimentScalarJSON is an opt-in lexical UTF-8/scalar check before
// the existing experiment decoders. It does not parse or execute a document.
func CheckExperimentScalarJSON(raw []byte) error {
	if len(raw) > MaxExperimentArtifactBytes {
		return al.Reject(al.Limit)
	}
	return literalChainScalarJSON(string(raw))
}

// FrozenExperimentIdentity reveals only the pinned plan and committed holdout
// digest from an already opened artifact, not the document or case values.
type FrozenExperimentIdentity struct {
	Schema         int    `json:"schema"`
	Status         string `json:"status"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	Winner         string `json:"winner"`
	PlanSHA256     string `json:"plan_sha256"`
	HoldoutSHA256  string `json:"holdout_sha256"`
}

func (f *FrozenExperiment) Identity() (FrozenExperimentIdentity, error) {
	if f == nil || f.plan == nil {
		return FrozenExperimentIdentity{}, al.Reject(al.Invalid)
	}
	return FrozenExperimentIdentity{1, "frozen_experiment", f.pin, f.winner, f.plan.Hash(), f.spec.HoldoutSHA256}, nil
}
