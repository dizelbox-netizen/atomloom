package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"tradertip/internal/buildcandidate"
	"tradertip/internal/executionprofile"
	"tradertip/internal/release"
)

type candidateInputs struct {
	Only                                      bool
	Build, ReportID, Definition, DefinitionID string
}

func (c candidateInputs) used() bool {
	return c.Only || c.Build != "" || c.ReportID != "" || c.Definition != "" || c.DefinitionID != ""
}

// This binds retained evidence, not an issuer's identity or an admission grant.
// Absolute locations and check time are excluded: a byte-identical candidate
// has the same ID when its retained evidence moves to another private tree.
type candidateBinding struct {
	Schema              string `json:"schema"`
	Scope               string `json:"scope"`
	CodeSHA256          string `json:"codeSHA256"`
	SourceArchiveSHA256 string `json:"sourceArchiveSHA256"`
	BinarySHA256        string `json:"binarySHA256"`
	BuildReportSHA256   string `json:"buildReportSHA256"`
	DefinitionSHA256    string `json:"definitionSHA256"`
}

type candidateCheck struct {
	Status                  string                       `json:"status"`
	ReadOnly                bool                         `json:"readOnly"`
	CandidateSHA256         string                       `json:"candidateSHA256"`
	Binding                 candidateBinding             `json:"binding"`
	Components              []executionprofile.Component `json:"components"`
	BinaryLinked            bool                         `json:"binaryLinked"`
	SourceInventoryAttested bool                         `json:"sourceInventoryAttested"`
	ToolchainAttested       bool                         `json:"toolchainAttested"`
	FullProfileReady        bool                         `json:"fullProfileReady"`
	RuntimeConfigured       bool                         `json:"runtimeConfigured"`
	ExecutionAuthorized     bool                         `json:"executionAuthorized"`
	LiveAuthorized          bool                         `json:"liveAuthorized"`
	Blockers                []string                     `json:"blockers"`
}

func (c candidateInputs) check(flags *flag.FlagSet, out io.Writer) error {
	if !c.Only || c.Build == "" || c.ReportID == "" || c.Definition == "" || c.DefinitionID == "" || flags.NArg() != 0 {
		return fmt.Errorf("candidate-only requires an explicit retained build, definition and both expected identities")
	}
	mixed := false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "candidate-only", "build-candidate", "expected-build-report-sha256", "definition", "expected-definition-sha256":
		default:
			mixed = true
		}
	})
	if mixed {
		return fmt.Errorf("candidate-only cannot mix source-only, certificate or other release inputs")
	}
	raw, err := buildcandidate.ReadRegular(c.Definition, executionprofile.MaxBytes)
	if err != nil || release.Hash(raw) != c.DefinitionID {
		return fmt.Errorf("definition unavailable or different from its expected identity")
	}
	definition, err := executionprofile.ParseDefinition(raw)
	if err != nil {
		return fmt.Errorf("complete canonical frozen definition required: %w", err)
	}
	build, err := buildcandidate.Inspect(c.Build, c.ReportID)
	if err != nil {
		return fmt.Errorf("retained build not verified: %w", err)
	}
	binding := candidateBinding{
		Schema: "execution-build-binding-v1", Scope: "declared_build_and_frozen_definition",
		CodeSHA256: build.CodeSHA256, SourceArchiveSHA256: build.ArchiveSHA256,
		BinarySHA256: build.BinarySHA256, BuildReportSHA256: build.ReportSHA256,
		DefinitionSHA256: definition.Info().ID,
	}
	identity, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	result := candidateCheck{
		Status: "VERIFIED_DECLARED_BUILD_AND_DEFINITION", ReadOnly: true,
		CandidateSHA256: release.Hash(identity), Binding: binding,
		Components: definition.Info().Components, BinaryLinked: true,
		Blockers: []string{
			"source_inventory_not_independently_attested", "toolchain_not_independently_attested",
			"data_provenance_missing", "independent_full_profile_evaluation_missing",
			"full_profile_publisher_missing", "runtime_definition_equality_not_checked",
		},
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	n, err := out.Write(encoded)
	if err == nil && n != len(encoded) {
		return io.ErrShortWrite
	}
	return err
}
