package lab

import al "github.com/dizelbox-netizen/atomloom"

// FrozenBudgetedExperimentIdentity is a read-only view of an opened artifact.
// It neither executes the winner nor claims independent holdout provenance.
type FrozenBudgetedExperimentIdentity struct {
	Schema           int    `json:"schema"`
	Status           string `json:"status"`
	Winner           string `json:"winner"`
	ArtifactSHA256   string `json:"artifact_sha256"`
	PlanSHA256       string `json:"plan_sha256"`
	ScorerPlanSHA256 string `json:"scorer_plan_sha256"`
	HoldoutSHA256    string `json:"holdout_sha256"`
}

func (f *FrozenBudgetedExperiment) Identity() (FrozenBudgetedExperimentIdentity, error) {
	if f == nil || f.plan == nil || f.scorer == nil {
		return FrozenBudgetedExperimentIdentity{}, al.Reject(al.Invalid)
	}
	return FrozenBudgetedExperimentIdentity{1, "frozen_budgeted_experiment", f.winner, f.pin, f.plan.Hash(), f.scorer.Hash(), f.spec.Experiment.HoldoutSHA256}, nil
}

// BudgetedExperimentHoldoutPolicy exposes only the already validated floor
// and post-execution counters ceiling of an opened native artifact.
type BudgetedExperimentHoldoutPolicy struct {
	MinimumMean int64                    `json:"minimum_mean"`
	Budget      ExperimentResourceBudget `json:"budget"`
}

func (f *FrozenBudgetedExperiment) HoldoutPolicy() (BudgetedExperimentHoldoutPolicy, error) {
	if _, e := f.Identity(); e != nil {
		return BudgetedExperimentHoldoutPolicy{}, e
	}
	return BudgetedExperimentHoldoutPolicy{f.spec.Experiment.HoldoutMinMean, f.spec.HoldoutBudget}, nil
}
