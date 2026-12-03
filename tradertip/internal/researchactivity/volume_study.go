package researchactivity

import (
	"encoding/json"
	"fmt"

	"tradertip/internal/marketmeta"
)

const VolumeDiagnosticSchema = "saved-volume-source-diagnostic-v1"

// VolumeDiagnostic stores observations rather than editable success counters.
// The reader recomputes reports from immutable input bytes. ProducerCodeID is
// the declared source inventory, not an attestation of the running binary.
type VolumeDiagnostic struct {
	Schema               string                         `json:"schema"`
	ResearchID           string                         `json:"researchID"`
	ProducerCodeID       string                         `json:"producerCodeID"`
	RegistrationSHA256   string                         `json:"registrationSHA256"`
	RegistrationPath     string                         `json:"registrationPath"`
	Inputs               []marketmeta.VolumeSourceInput `json:"inputs"`
	Decision             string                         `json:"decision"`
	NewFinancialRuns     *int                           `json:"newFinancialRuns"`
	BrokerCalls          *int                           `json:"brokerCalls"`
	TraderRestarts       *int                           `json:"traderRestarts"`
	PreviouslyViewedData *bool                          `json:"previouslyViewedData"`
	TrainingEligible     *bool                          `json:"trainingEligible"`
	ExecutionAuthorized  *bool                          `json:"executionAuthorized"`
	ValidatedOOS         *bool                          `json:"validatedOOS"`
	LiveApproved         *bool                          `json:"liveApproved"`
}

// VolumeStudy is a data-quality observation in the existing activity feed. It
// adds no portfolio attempts and cannot release training, execution or risk.
type VolumeStudy struct {
	Method              string                        `json:"method"`
	Status              string                        `json:"status"`
	Decision            string                        `json:"decision"`
	ConfigurationID     string                        `json:"configurationID"`
	Cases               []marketmeta.VolumeComparison `json:"cases"`
	Rows                int                           `json:"rows"`
	Matched             int                           `json:"matched"`
	Different           int                           `json:"different"`
	Insufficient        int                           `json:"insufficient"`
	GateReasons         []string                      `json:"gateReasons"`
	TrainingEligible    bool                          `json:"trainingEligible"`
	ExecutionAuthorized bool                          `json:"executionAuthorized"`
	ValidatedOOS        bool                          `json:"validatedOOS"`
	LiveApproved        bool                          `json:"liveApproved"`
}

func volumeStudy(s *snapshot) (Facts, string, error) {
	fail := func() (Facts, string, error) {
		return Facts{}, "", fmt.Errorf("activity volume source scope or provenance invalid")
	}
	var result VolumeDiagnostic
	var registration struct {
		Schema string `json:"schema"`
		ID     string `json:"id"`
		Cases  []struct {
			Ticker string `json:"ticker"`
			Day    string `json:"day"`
		} `json:"cases"`
		DefinitionSHA256 string `json:"dailyDefinitionSHA256"`
		FinancialBudget  *int   `json:"financialExperimentBudget"`
		BrokerBudget     *int   `json:"brokerRequestBudget"`
	}
	var code map[string]string
	if decode(s.objects["result"], &result) != nil || checkedJSON(s.objects["registration"], &registration) != nil || checkedJSON(s.objects["code"], &code) != nil {
		return fail()
	}
	if result.Schema != VolumeDiagnosticSchema || result.Decision != "NO_TRADE" || len(result.Inputs) == 0 || len(result.Inputs) > 16 ||
		!zero(result.NewFinancialRuns) || !zero(result.BrokerCalls) || !zero(result.TraderRestarts) || result.PreviouslyViewedData == nil || !*result.PreviouslyViewedData ||
		!isFalse(result.TrainingEligible) || !isFalse(result.ExecutionAuthorized) || !isFalse(result.ValidatedOOS) || !isFalse(result.LiveApproved) ||
		!digest(result.ProducerCodeID) || result.ProducerCodeID != Hash(s.objects["code"]) || !digest(result.RegistrationSHA256) || result.RegistrationSHA256 != Hash(s.objects["registration"]) ||
		!sourcePath(result.RegistrationPath) || code[result.RegistrationPath] != result.RegistrationSHA256 ||
		registration.Schema != "bounded-candle-vs-daily-volume-consistency-v1" || result.ResearchID == "" || result.ResearchID != registration.ID || len(result.ResearchID) > 80 ||
		len(registration.Cases) != len(result.Inputs) || !digest(registration.DefinitionSHA256) || !zero(registration.FinancialBudget) || !zero(registration.BrokerBudget) ||
		len(code) == 0 || len(code) > 20000 || !digest(code["internal/marketmeta/volume_source.go"]) {
		return fail()
	}
	for name, identity := range code {
		if !sourcePath("research/"+name) || !digest(identity) {
			return fail()
		}
	}
	study := &VolumeStudy{Method: "MINUTE_DAILY_OBSERVED_TOTALS", Decision: "NO_TRADE",
		ConfigurationID: result.RegistrationSHA256,
		GateReasons:     []string{"HISTORICAL_AVAILABILITY_UNVERIFIED", "LEGACY_UNITS_UNVERIFIED", "CALENDAR_LIQUIDITY_UNVERIFIED", "INDEPENDENT_EDGE_UNVALIDATED"}}
	seen := map[string]bool{}
	for index, input := range result.Inputs {
		declared := registration.Cases[index]
		key := input.Ticker + "/" + input.Day
		if declared.Ticker != input.Ticker || declared.Day != input.Day || seen[key] || Hash(input.Definition) != registration.DefinitionSHA256 {
			return fail()
		}
		seen[key] = true
		comparison, err := marketmeta.CompareVolumeSources(input)
		if err != nil {
			return fail()
		}
		study.Rows += comparison.Rows
		study.Cases = append(study.Cases, *comparison)
		switch comparison.Status {
		case "MATCHED_OBSERVED_TOTALS":
			study.Matched++
		case "DIFFERENT_OBSERVED_TOTALS":
			study.Different++
		case "ZERO_TOTALS_NO_UNIT_EVIDENCE":
			study.Insufficient++
		default:
			return fail()
		}
	}
	study.Status = "SAMPLE_MATCHES_REQUIRE_PROVENANCE"
	if study.Different > 0 || study.Insufficient > 0 {
		study.Status = "VOLUME_REVIEW_REQUIRED"
	}
	if study.Different > 0 {
		study.GateReasons = append(study.GateReasons, "OBSERVED_TOTALS_DIFFER")
	}
	if study.Insufficient > 0 {
		study.GateReasons = append(study.GateReasons, "INSUFFICIENT_NONZERO_VOLUME")
	}
	inputBytes, err := json.Marshal(result.Inputs)
	if err != nil {
		return fail()
	}
	return Facts{Scope: "OBSERVED_VOLUME_SOURCE_DIAGNOSTICS", Outcome: "NO_TRADE", CodeID: result.ProducerCodeID,
		SourceID: Hash(inputBytes), VolumeStudy: study}, "RECORDED_DIAGNOSTIC", nil
}
