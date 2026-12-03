package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/buildcandidate"
	"tradertip/internal/execution"
	"tradertip/internal/executionprofile"
	"tradertip/internal/release"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// Structural fixture only. The production Engine's captures have independent
// tests; this does not claim that disabled models are a release workaround.
func candidateDefinitionFixture(t *testing.T, buffer float64) []byte {
	t.Helper()
	cfg := map[string]any{
		"schema":               "execution-configuration-v1",
		"configuredComponents": map[string]bool{"adaptive": false, "tuning": false, "ai": false, "ai2": false, "forecastBuffer": false, "experienceModel": false},
		"safetyLatches":        map[string]bool{"experienceRequired": false, "tuningRequired": false},
		"behaviorPassports":    nil, "activeProactiveConfig": nil,
		"engine": map[string]any{"MinEntryScore": .5}, "fieldRoles": map[string]string{"MinEntryScore": "parameter"},
		"regimeSizing": false, "ownerControls": map[string]bool{"manual": false, "short": false},
		"risk": risk.Config{MaxPosShare: .05, PerTradeRisk: .01, MaxDailyLoss: .03}, "costs": execution.CostModel{},
	}
	for _, key := range strings.Fields("intraday activeRules declaredRules declaredProactiveConfig behaviorPolicy aiResearchConfig observerContract intradayPolicy") {
		cfg[key] = nil
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	source, err := executionprofile.Build(executionprofile.Input{Artifacts: map[string][]byte{"configuration": raw}})
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := strategy.NewSet(strategy.SetConfig{}).SnapshotDefinition()
	if err != nil {
		t.Fatal(err)
	}
	definition, err := executionprofile.CaptureDefinition(source, parameters, executionprofile.Pipeline{IntervalMinutes: 5, HistoryDays: 5, BuyBuffer: buffer, Universe: []string{"SBER"}})
	if err != nil {
		t.Fatal(err)
	}
	return definition.Artifact()
}

func TestCandidateCheckRejectsIncompleteMixedAndUnpinnedInputs(t *testing.T) {
	base := []string{"--candidate-only", "--build-candidate", "unused-build", "--expected-build-report-sha256", strings.Repeat("a", 64), "--definition", "unused-definition", "--expected-definition-sha256", strings.Repeat("b", 64)}
	for _, args := range [][]string{
		base[:1], base[:5], base[1:], append(append([]string{}, base...), "unexpected"),
		append(append([]string{}, base...), "--source-only=false"),
		append(append([]string{}, base...), "--source-manifest", "unused"),
		append(append([]string{}, base...), "--trusted-public-key", strings.Repeat("c", 64)),
		append(append([]string{}, base...), "--trade"),
	} {
		var out, errs bytes.Buffer
		if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("incomplete or mixed candidate check produced success", args)
		}
	}
}

type candidateShortWriter struct{}

func (candidateShortWriter) Write(raw []byte) (int, error) { return len(raw) - 1, nil }

// Explicit integration: two genuine Go builds with fresh separate caches,
// followed by the public CLI path. No broker or candidate execution occurs.
func TestCandidateCheckRealBuildBindsDefinitionAndRejectsTampering(t *testing.T) {
	goPath, modules, cache := os.Getenv("TRADERTIP_BUILD_GO"), os.Getenv("TRADERTIP_BUILD_MODULE_CACHE"), os.Getenv("TRADERTIP_BUILD_CACHE")
	if goPath == "" || modules == "" || cache == "" {
		t.Skip("explicit local toolchain and caches required for real compiler integration")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if export := os.Getenv("TRADERTIP_CANDIDATE_CHECK_EXPORT"); export != "" {
		dir = export
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	sentinel := filepath.Join(dir, "candidate-was-executed")
	args, codeID := sourceBundleFixture(t, dir, map[string][]byte{
		"go.mod": []byte("module fixture\n\ngo 1.21\n"), "go.sum": {},
		"main.go": []byte("package main\nimport \"os\"\nfunc init(){_ = os.WriteFile(" + strconv.Quote(sentinel) + ", []byte(\"EXECUTED\"),0600)}\nfunc main(){panic(\"never run\")}\n"),
	})
	folder := filepath.Join(dir, "build")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	report, err := buildcandidate.Run(ctx, buildcandidate.Options{Manifest: args[1], Archive: args[3], ExpectedCodeSHA256: codeID, Go: goPath, ModuleCache: modules, BuildCache: cache, Output: folder, Timeout: 120 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	reportRaw, err := os.ReadFile(filepath.Join(folder, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	definitionRaw := candidateDefinitionFixture(t, 0)
	definitionPath := filepath.Join(dir, "definition.json")
	if err := os.WriteFile(definitionPath, definitionRaw, 0600); err != nil {
		t.Fatal(err)
	}
	inputs := []string{"--candidate-only", "--build-candidate", folder, "--expected-build-report-sha256", release.Hash(reportRaw), "--definition", definitionPath, "--expected-definition-sha256", release.Hash(definitionRaw)}
	check := func(args []string, success bool) []byte {
		t.Helper()
		var out, errs bytes.Buffer
		err := run(args, &out, &errs)
		if success && err != nil || !success && (err == nil || out.Len() != 0) {
			t.Fatalf("unexpected result, success=%t, err=%v, out=%s", success, err, out.String())
		}
		return out.Bytes()
	}
	original := check(inputs, true)
	if !bytes.Equal(original, check(inputs, true)) {
		t.Fatal("unchanged evidence produced a different candidate")
	}
	var result candidateCheck
	if json.Unmarshal(original, &result) != nil || result.Status != "VERIFIED_DECLARED_BUILD_AND_DEFINITION" || !result.ReadOnly || !result.BinaryLinked || result.Binding.CodeSHA256 != codeID || result.Binding.BinarySHA256 != report.BinarySHA256 || len(result.Components) != 9 || len(result.Blockers) != 6 {
		t.Fatal("incorrect build/definition evidence binding", string(original))
	}
	if result.SourceInventoryAttested || result.ToolchainAttested || result.FullProfileReady || result.RuntimeConfigured || result.ExecutionAuthorized || result.LiveAuthorized {
		t.Fatal("composition conferred trading authority")
	}
	identity, _ := json.Marshal(result.Binding)
	if release.Hash(identity) != result.CandidateSHA256 {
		t.Fatal("candidate is not bound to all declared identities")
	}
	for _, index := range []int{4, 8} {
		changed := append([]string{}, inputs...)
		changed[index] = strings.Repeat("f", 64)
		check(changed, false)
	}
	for _, raw := range [][]byte{append(append([]byte{}, definitionRaw...), '\n'), []byte(`{"schema":"execution-definition-v1"}`), candidateDefinitionFixture(t, .01)} {
		if err := os.WriteFile(definitionPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		check(inputs, false)
		changed := append([]string{}, inputs...)
		changed[8] = release.Hash(raw)
		got := check(changed, bytes.Equal(raw, candidateDefinitionFixture(t, .01)))
		if len(got) > 0 {
			var next candidateCheck
			if json.Unmarshal(got, &next) != nil || next.CandidateSHA256 == result.CandidateSHA256 {
				t.Fatal("changed pipeline kept original candidate identity")
			}
		}
	}
	if err := os.WriteFile(definitionPath, definitionRaw, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "definition-link.json")
	if err := os.Symlink(definitionPath, link); err != nil {
		t.Fatal(err)
	}
	changed := append([]string{}, inputs...)
	changed[6] = link
	check(changed, false)
	if err := run(inputs, candidateShortWriter{}, io.Discard); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("short output was reported as success", err)
	}
	binary := filepath.Join(folder, "candidate.bin")
	binaryRaw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	binaryRaw[0] ^= 1
	if err := os.WriteFile(binary, binaryRaw, 0600); err != nil {
		t.Fatal(err)
	}
	check(inputs, false)
	binaryRaw[0] ^= 1
	if err := os.WriteFile(binary, binaryRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, check(inputs, true)) {
		t.Fatal("candidate changed after restoring exact bytes")
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatal("inspection executed candidate initialization")
	}
	if export := os.Getenv("TRADERTIP_CANDIDATE_CHECK_EXPORT"); export != "" {
		for name, value := range map[string][]byte{"result.json": original, "inputs.json": mustJSON(t, inputs)} {
			if err := os.WriteFile(filepath.Join(dir, name), value, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
