package buildcandidate

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"tradertip/internal/sourcebundle"
	"tradertip/internal/strictjson"
)

const ReportMaxBytes = 4 << 20

type Inspection struct {
	Status                  string `json:"status"`
	ReportSHA256            string `json:"reportSHA256"`
	CodeSHA256              string `json:"codeSHA256"`
	ArchiveSHA256           string `json:"archiveSHA256"`
	BinarySHA256            string `json:"binarySHA256"`
	Builds                  int    `json:"builds"`
	CheckedLogs             int    `json:"checkedLogs"`
	SourceInventoryAttested bool   `json:"sourceInventoryAttested"`
	ToolchainAttested       bool   `json:"toolchainAttested"`
	FullProfileReady        bool   `json:"fullProfileReady"`
	ExecutionAuthorized     bool   `json:"executionAuthorized"`
	LiveAuthorized          bool   `json:"liveAuthorized"`
}

func validHash(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == s
}

// Inspect checks a record against an independently expected exact report hash.
// It checks retained bytes and internal consistency, without executing a build,
// authenticating an issuer or conferring authority on self-reported JSON.
func Inspect(folder, expected string) (Inspection, error) {
	failed := Inspection{}
	folder, err := directory(folder)
	if err != nil || !validHash(expected) {
		return failed, fmt.Errorf("explicit artifact directory and expected report hash required")
	}
	raw, err := ReadRegular(filepath.Join(folder, "report.json"), ReportMaxBytes)
	if err != nil || hash(raw) != expected || strictjson.Check(raw) != nil {
		return failed, fmt.Errorf("build report missing, ambiguous or different from expected bytes")
	}
	var r Report
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || r.Schema != Schema || r.Status != "REPRODUCIBLE_DECLARED_BUILD" || r.Issue != "" || !r.Reproducible || len(r.Builds) != 2 || r.StartedAt.IsZero() || r.FinishedAt.Before(r.StartedAt) || r.CommandTimeoutSeconds <= 0 || r.CommandTimeoutSeconds > 600 || r.SourceInventoryAttested || r.ToolchainAttested || r.FullProfileReady || r.ExecutionAuthorized || r.LiveAuthorized || !validHash(r.BinarySHA256) {
		return failed, fmt.Errorf("build report is incomplete or overstates authority")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return failed, fmt.Errorf("build report object required")
	}
	for _, name := range []string{"sourceInventoryAttested", "toolchainAttested", "fullProfileReady", "executionAuthorized", "liveAuthorized"} {
		if !bytes.Equal(bytes.TrimSpace(fields[name]), []byte("false")) {
			return failed, fmt.Errorf("authority declarations must be explicitly false")
		}
	}
	var exits []struct {
		Exit *int `json:"exit"`
	}
	if json.Unmarshal(fields["commands"], &exits) != nil || len(exits) != len(r.Commands) {
		return failed, fmt.Errorf("command exit declarations incomplete")
	}
	for _, command := range exits {
		if command.Exit == nil || *command.Exit != 0 {
			return failed, fmt.Errorf("command outcome unknown or failed")
		}
	}
	manifest, err := ReadRegular(filepath.Join(folder, "sources.json"), sourcebundle.ManifestMaxBytes)
	if err != nil {
		return failed, err
	}
	archive, err := ReadRegular(filepath.Join(folder, "sources.tar.gz"), sourcebundle.ArchiveMaxBytes)
	if err != nil {
		return failed, err
	}
	id, err := sourcebundle.Verify(manifest, archive, r.CodeSHA256)
	if err != nil || id.ArchiveSHA256() != r.ArchiveSHA256 || id.Files() != r.SourceFiles {
		return failed, fmt.Errorf("build report source identity mismatch")
	}
	binary, err := ReadRegular(filepath.Join(folder, "candidate.bin"), binaryMaxBytes)
	if err != nil || len(binary) == 0 || hash(binary) != r.BinarySHA256 {
		return failed, fmt.Errorf("candidate binary mismatch")
	}
	x, y := r.Builds[0], r.Builds[1]
	if x.Name != "a" || y.Name != "b" || !x.CacheWasEmpty || !y.CacheWasEmpty || !filepath.IsAbs(x.BuildCache) || !filepath.IsAbs(y.BuildCache) || x.BuildCache == y.BuildCache || x.BinarySHA256 != r.BinarySHA256 || y.BinarySHA256 != r.BinarySHA256 || x.BinaryBytes != len(binary) || y.BinaryBytes != len(binary) || len(x.Inputs) == 0 || len(x.Modules) == 0 || x.GoEnvironment["CGO_ENABLED"] != "0" || !reflect.DeepEqual(x.GoEnvironment, y.GoEnvironment) || !reflect.DeepEqual(x.ToolSHA256, y.ToolSHA256) || !reflect.DeepEqual(x.Inputs, y.Inputs) || !reflect.DeepEqual(x.Modules, y.Modules) {
		return failed, fmt.Errorf("independent build records are inconsistent")
	}
	if len(x.ToolSHA256) != 4 {
		return failed, fmt.Errorf("compiler tool identities incomplete")
	}
	for _, name := range []string{"go", "compile", "link", "asm"} {
		if !validHash(x.ToolSHA256[name]) {
			return failed, fmt.Errorf("invalid compiler identity")
		}
	}
	var declared map[string]string
	if err := json.Unmarshal(manifest, &declared); err != nil {
		return failed, err
	}
	for _, input := range x.Inputs {
		if input.Package == "" || declared[input.Path] != input.SHA256 || !validHash(input.SHA256) {
			return failed, fmt.Errorf("compiled input is not bound to declared source")
		}
	}
	stages := []string{"module", "environment", "verify-before", "modules", "inputs", "compile", "verify-after"}
	// Derive the exact command/log sequence instead of trusting file paths.
	if len(r.Commands) != 2*len(stages) {
		return failed, fmt.Errorf("build command count mismatch")
	}
	for index, command := range r.Commands {
		prefix := "a"
		if index >= len(stages) {
			prefix = "b"
		}
		cache := x.BuildCache
		if prefix == "b" {
			cache = y.BuildCache
		}
		if command.Stage != prefix+"-"+stages[index%len(stages)] || command.BuildCache != cache || command.Exit != 0 || command.Stdout != fmt.Sprintf("step-%02d.stdout.log", index+1) || command.Stderr != fmt.Sprintf("step-%02d.stderr.log", index+1) {
			return failed, fmt.Errorf("build command identity mismatch")
		}
		if !validCommandArgs(command, r.Environment) {
			return failed, fmt.Errorf("build recipe differs from the supported isolated commands")
		}
		for name, digest := range map[string]string{command.Stdout: command.StdoutSHA256, command.Stderr: command.StderrSHA256} {
			raw, err := ReadRegular(filepath.Join(folder, name), commandMaxBytes)
			if err != nil || !validHash(digest) || hash(raw) != digest {
				return failed, fmt.Errorf("build command log mismatch")
			}
		}
	}
	if err := inspectEnvironment(r); err != nil {
		return failed, err
	}
	return Inspection{Status: "VERIFIED_DECLARED_BUILD_RECORD", ReportSHA256: expected,
		CodeSHA256: id.ID(), ArchiveSHA256: id.ArchiveSHA256(), BinarySHA256: r.BinarySHA256,
		Builds: 2, CheckedLogs: 2 * len(r.Commands)}, nil
}

func validCommandArgs(c Command, environment []string) bool {
	stage := strings.TrimPrefix(strings.TrimPrefix(c.Stage, "a-"), "b-")
	var expected []string
	switch stage {
	case "module":
		expected = []string{"mod", "edit", "-json"}
	case "environment":
		expected = []string{"env", "-json", "GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED", "GOROOT", "GOTOOLDIR", "GOAMD64", "GOARM64"}
	case "verify-before", "verify-after":
		expected = []string{"mod", "verify"}
	case "modules":
		expected = []string{"list", "-m", "-json", "all"}
	case "inputs":
		expected = []string{"list", "-deps", "-json", "."}
	case "compile":
		root := ""
		for _, variable := range environment {
			if strings.HasPrefix(variable, "GOPATH=") {
				root = filepath.Dir(strings.TrimPrefix(variable, "GOPATH="))
			}
		}
		if root == "" {
			return false
		}
		name := strings.SplitN(c.Stage, "-", 2)[0]
		expected = []string{"build", "-p=2", "-trimpath", "-buildvcs=false", "-ldflags=-buildid=", "-o", filepath.Join(root, name+".bin"), "."}
	default:
		return false
	}
	return reflect.DeepEqual(c.Args, expected)
}

func inspectEnvironment(r Report) error {
	values := map[string]string{}
	for _, entry := range r.Environment {
		pair := strings.SplitN(entry, "=", 2)
		if len(pair) != 2 || pair[1] == "" || values[pair[0]] != "" {
			return fmt.Errorf("ambiguous build environment")
		}
		values[pair[0]] = pair[1]
	}
	fixed := map[string]string{"GOENV": "off", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOAUTH": "off", "GOPROXY": "off", "GOSUMDB": "off", "GOTELEMETRY": "off", "GOFLAGS": "-mod=readonly", "CGO_ENABLED": "0", "GOMAXPROCS": "2", "GOAMD64": "v1", "GOARM64": "v8.0"}
	if len(values) != len(fixed)+4 || !filepath.IsAbs(r.GoExecutable) || values["PATH"] != filepath.Dir(r.GoExecutable)+":/usr/bin:/bin" {
		return fmt.Errorf("unsupported or incomplete build environment")
	}
	for key, value := range fixed {
		if values[key] != value {
			return fmt.Errorf("build environment changed fixed isolation settings")
		}
	}
	for _, key := range []string{"GOPATH", "GOMODCACHE", "TMPDIR"} {
		if !filepath.IsAbs(values[key]) {
			return fmt.Errorf("build environment lacks explicit absolute caches")
		}
	}
	return nil
}
