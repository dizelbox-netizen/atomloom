// Package buildcandidate checks reproducibility of an explicitly declared
// source build. It never runs the built program or grants trading authority.
package buildcandidate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/sourcebundle"
)

const Schema = "declared-build-candidate-v2-fresh-cache"

type Options struct {
	Manifest, Archive, ExpectedCodeSHA256 string
	Go, ModuleCache, BuildCache, Output   string
	Timeout                               time.Duration
}

type Command struct {
	Stage         string   `json:"stage"`
	BuildCache    string   `json:"buildCache"`
	Args          []string `json:"args"`
	Exit          int      `json:"exit"`
	Stdout        string   `json:"stdout"`
	Stderr        string   `json:"stderr"`
	StdoutSHA256  string   `json:"stdoutSHA256"`
	StderrSHA256  string   `json:"stderrSHA256"`
	ElapsedMillis int64    `json:"elapsedMillis"`
}

type Input struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Package string `json:"package"`
}

type Module struct {
	Path     string `json:"path"`
	Version  string `json:"version,omitempty"`
	Sum      string `json:"sum,omitempty"`
	GoModSum string `json:"goModSum,omitempty"`
	Main     bool   `json:"main"`
}

type Build struct {
	Name          string            `json:"name"`
	BuildCache    string            `json:"buildCache"`
	CacheWasEmpty bool              `json:"cacheWasEmpty"`
	BinarySHA256  string            `json:"binarySHA256"`
	BinaryBytes   int               `json:"binaryBytes"`
	GoEnvironment map[string]string `json:"goEnvironment"`
	ToolSHA256    map[string]string `json:"toolSHA256"`
	Modules       []Module          `json:"modules"`
	Inputs        []Input           `json:"inputs"`
}

type Report struct {
	Schema                  string    `json:"schema"`
	Status                  string    `json:"status"`
	Issue                   string    `json:"issue,omitempty"`
	StartedAt               time.Time `json:"startedAt"`
	FinishedAt              time.Time `json:"finishedAt"`
	CodeSHA256              string    `json:"codeSHA256"`
	ArchiveSHA256           string    `json:"archiveSHA256"`
	SourceFiles             int       `json:"sourceFiles"`
	GoExecutable            string    `json:"goExecutable"`
	Environment             []string  `json:"environment"`
	CommandTimeoutSeconds   float64   `json:"commandTimeoutSeconds"`
	Commands                []Command `json:"commands"`
	Builds                  []Build   `json:"builds"`
	BinarySHA256            string    `json:"binarySHA256,omitempty"`
	Reproducible            bool      `json:"reproducible"`
	SourceInventoryAttested bool      `json:"sourceInventoryAttested"`
	ToolchainAttested       bool      `json:"toolchainAttested"`
	FullProfileReady        bool      `json:"fullProfileReady"`
	ExecutionAuthorized     bool      `json:"executionAuthorized"`
	LiveAuthorized          bool      `json:"liveAuthorized"`
}

func Run(ctx context.Context, o Options) (Report, error) { return run(ctx, o, execute) }

func run(ctx context.Context, o Options, executor executor) (report Report, resultErr error) {
	report = Report{Schema: Schema, Status: "FAILED", StartedAt: time.Now().UTC(), Commands: []Command{}, Builds: []Build{}}
	if ctx == nil || o.Timeout <= 0 || o.Timeout > 10*time.Minute || o.Output == "" {
		return report, fmt.Errorf("context, bounded command timeout and a new output directory are required")
	}
	parent, err := directory(filepath.Dir(o.Output))
	if err != nil || strings.HasPrefix(filepath.Base(o.Output), ".") {
		return report, fmt.Errorf("output parent must be an existing non-symbolic directory")
	}
	o.Output = filepath.Join(parent, filepath.Base(o.Output))
	if err := os.Mkdir(o.Output, 0700); err != nil {
		return report, fmt.Errorf("output must not exist: %w", err)
	}
	saveReport := func() error {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		return durablefile.Write(filepath.Join(o.Output, "report.json"), append(raw, '\n'), 0600)
	}
	defer func() {
		report.FinishedAt = time.Now().UTC()
		if resultErr != nil {
			report.Status, report.Reproducible = "FAILED", false
			report.Issue = resultErr.Error()
		}
		if err := saveReport(); err != nil {
			report.Status, report.Reproducible = "FAILED", false
			report.Issue = "build report persistence failed"
			resultErr = errors.Join(resultErr, err)
		}
	}()
	if err := saveReport(); err != nil {
		return report, err
	}
	manifest, err := ReadRegular(o.Manifest, sourcebundle.ManifestMaxBytes)
	if err != nil {
		return report, fmt.Errorf("source manifest unavailable: %w", err)
	}
	archive, err := ReadRegular(o.Archive, sourcebundle.ArchiveMaxBytes)
	if err != nil {
		return report, fmt.Errorf("source archive unavailable: %w", err)
	}
	identity, err := sourcebundle.Verify(manifest, archive, o.ExpectedCodeSHA256)
	if err != nil {
		return report, err
	}
	report.CodeSHA256, report.ArchiveSHA256, report.SourceFiles = identity.ID(), identity.ArchiveSHA256(), identity.Files()
	for name, raw := range map[string][]byte{"sources.json": manifest, "sources.tar.gz": archive} {
		if err := saveNew(filepath.Join(o.Output, name), raw); err != nil {
			return report, err
		}
	}
	var declared map[string]string
	if err := json.Unmarshal(manifest, &declared); err != nil {
		return report, err
	}
	if err := sourcebundle.RequireRunLedgerAssets(identity); err != nil {
		return report, err
	}
	// Resolve the explicitly selected executable (Homebrew commonly uses a
	// symlink). No PATH search, key discovery or automatic toolchain download.
	if !filepath.IsAbs(o.Go) {
		return report, fmt.Errorf("an absolute trusted Go executable is required")
	}
	o.Go, err = filepath.EvalSymlinks(o.Go)
	if err != nil {
		return report, fmt.Errorf("Go executable unavailable")
	}
	if _, err := ReadRegular(o.Go, binaryMaxBytes); err != nil {
		return report, fmt.Errorf("Go executable unavailable: %w", err)
	}
	if o.ModuleCache, err = directory(o.ModuleCache); err != nil {
		return report, fmt.Errorf("module cache: %w", err)
	}
	if o.BuildCache, err = directory(o.BuildCache); err != nil {
		return report, fmt.Errorf("build cache: %w", err)
	}
	tempRoot, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return report, err
	}
	tmp, err := os.MkdirTemp(tempRoot, "tradertip-candidate-")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(tmp)
	cacheRoot, err := os.MkdirTemp(o.BuildCache, "tradertip-candidate-")
	if err != nil {
		return report, fmt.Errorf("cannot create isolated compiler caches: %w", err)
	}
	defer os.RemoveAll(cacheRoot)
	for _, name := range []string{"tmp", "gopath"} {
		if err := os.Mkdir(filepath.Join(tmp, name), 0700); err != nil {
			return report, err
		}
	}
	report.GoExecutable = o.Go
	report.CommandTimeoutSeconds = o.Timeout.Seconds()
	report.Environment = []string{"PATH=" + filepath.Dir(o.Go) + ":/usr/bin:/bin", "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOAUTH=off", "GOPROXY=off", "GOSUMDB=off", "GOTELEMETRY=off", "GOFLAGS=-mod=readonly", "CGO_ENABLED=0", "GOMAXPROCS=2", "GOAMD64=v1", "GOARM64=v8.0", "GOPATH=" + filepath.Join(tmp, "gopath"), "GOMODCACHE=" + o.ModuleCache, "TMPDIR=" + filepath.Join(tmp, "tmp")}
	activeCache := ""
	call := func(stage, directory string, args ...string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		stepCtx, cancel := context.WithTimeout(ctx, o.Timeout)
		start := time.Now()
		commandEnv := append(append([]string(nil), report.Environment...), "GOCACHE="+activeCache)
		out, errs, commandErr := executor(stepCtx, invocation{Executable: o.Go, Directory: directory, Args: append([]string(nil), args...), Env: commandEnv})
		cancel()
		index := len(report.Commands) + 1
		entry := Command{Stage: stage, BuildCache: activeCache, Args: append([]string(nil), args...), Exit: 0, Stdout: fmt.Sprintf("step-%02d.stdout.log", index), Stderr: fmt.Sprintf("step-%02d.stderr.log", index), StdoutSHA256: hash(out), StderrSHA256: hash(errs), ElapsedMillis: time.Since(start).Milliseconds()}
		if commandErr != nil {
			entry.Exit = -1
			var exit *exec.ExitError
			if errors.As(commandErr, &exit) {
				entry.Exit = exit.ExitCode()
			}
		}
		if len(out) > commandMaxBytes || len(errs) > commandMaxBytes {
			return nil, fmt.Errorf("command output budget exceeded: %s", stage)
		}
		for name, raw := range map[string][]byte{entry.Stdout: out, entry.Stderr: errs} {
			if err := saveNew(filepath.Join(o.Output, name), raw); err != nil {
				return nil, err
			}
		}
		report.Commands = append(report.Commands, entry)
		if err := saveReport(); err != nil {
			return nil, err
		}
		if commandErr != nil {
			return nil, fmt.Errorf("build command failed: %s (%w)", stage, commandErr)
		}
		return out, nil
	}
	paths := []string{}
	for _, name := range []string{"a", "b"} {
		work := filepath.Join(tmp, name)
		activeCache = filepath.Join(cacheRoot, name)
		if err := os.Mkdir(activeCache, 0700); err != nil {
			return report, err
		}
		entries, err := os.ReadDir(activeCache)
		if err != nil || len(entries) != 0 {
			return report, fmt.Errorf("compiler cache is not initially empty")
		}
		if err := os.Mkdir(work, 0700); err != nil {
			return report, err
		}
		if err := materialize(work, archive, declared); err != nil {
			return report, err
		}
		// go mod edit -json parses only the local declaration. Reject replacements
		// before any dependency-loading command could follow an external path.
		raw, err := call(name+"-module", work, "mod", "edit", "-json")
		if err != nil {
			return report, err
		}
		var declaration struct {
			Module  struct{ Path string }
			Replace []json.RawMessage
			Tool    []json.RawMessage
		}
		if decodeOne(raw, &declaration) != nil || declaration.Module.Path == "" || len(declaration.Replace) != 0 || len(declaration.Tool) != 0 {
			return report, fmt.Errorf("module replacements and tool directives are unsupported")
		}
		raw, err = call(name+"-environment", work, "env", "-json", "GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED", "GOROOT", "GOTOOLDIR", "GOAMD64", "GOARM64")
		if err != nil {
			return report, err
		}
		b := Build{Name: name, BuildCache: activeCache, CacheWasEmpty: true}
		if decodeOne(raw, &b.GoEnvironment) != nil || b.GoEnvironment["GOVERSION"] == "" || b.GoEnvironment["GOOS"] == "" || b.GoEnvironment["GOARCH"] == "" || b.GoEnvironment["CGO_ENABLED"] != "0" {
			return report, fmt.Errorf("incomplete or unsupported Go environment")
		}
		b.ToolSHA256, err = toolHashes(o.Go, b.GoEnvironment["GOTOOLDIR"])
		if err != nil {
			return report, err
		}
		if _, err := call(name+"-verify-before", work, "mod", "verify"); err != nil {
			return report, err
		}
		raw, err = call(name+"-modules", work, "list", "-m", "-json", "all")
		if err != nil {
			return report, err
		}
		b.Modules, err = modules(raw, declaration.Module.Path)
		if err != nil {
			return report, err
		}
		raw, err = call(name+"-inputs", work, "list", "-deps", "-json", ".")
		if err != nil {
			return report, err
		}
		b.Inputs, err = inputs(raw, work, declared, declaration.Module.Path)
		if err != nil {
			return report, err
		}
		if err := unchanged(work, declared); err != nil {
			return report, err
		}
		binary := filepath.Join(tmp, name+".bin")
		if _, err := call(name+"-compile", work, "build", "-p=2", "-trimpath", "-buildvcs=false", "-ldflags=-buildid=", "-o", binary, "."); err != nil {
			return report, err
		}
		if _, err := call(name+"-verify-after", work, "mod", "verify"); err != nil {
			return report, err
		}
		if err := unchanged(work, declared); err != nil {
			return report, err
		}
		raw, err = ReadRegular(binary, binaryMaxBytes)
		if err != nil || len(raw) == 0 {
			return report, fmt.Errorf("compiled binary unavailable")
		}
		b.BinarySHA256, b.BinaryBytes = hash(raw), len(raw)
		after, err := toolHashes(o.Go, b.GoEnvironment["GOTOOLDIR"])
		if err != nil || !reflect.DeepEqual(after, b.ToolSHA256) {
			return report, fmt.Errorf("compiler tools changed during build")
		}
		report.Builds = append(report.Builds, b)
		paths = append(paths, binary)
		if err := saveReport(); err != nil {
			return report, err
		}
	}
	x, y := report.Builds[0], report.Builds[1]
	if x.BinarySHA256 != y.BinarySHA256 || x.BinaryBytes != y.BinaryBytes || !reflect.DeepEqual(x.GoEnvironment, y.GoEnvironment) || !reflect.DeepEqual(x.ToolSHA256, y.ToolSHA256) || !reflect.DeepEqual(x.Modules, y.Modules) || !reflect.DeepEqual(x.Inputs, y.Inputs) {
		return report, fmt.Errorf("independent declared builds differ")
	}
	equal, err := equalFiles(paths[0], paths[1])
	if err != nil || !equal {
		return report, fmt.Errorf("binary bytes differ between independent builds")
	}
	raw, err := ReadRegular(paths[0], binaryMaxBytes)
	if err != nil || hash(raw) != x.BinarySHA256 {
		return report, fmt.Errorf("binary changed before artifact publication")
	}
	if err := saveNew(filepath.Join(o.Output, "candidate.bin"), raw); err != nil {
		return report, err
	}
	report.BinarySHA256, report.Reproducible, report.Status = x.BinarySHA256, true, "REPRODUCIBLE_DECLARED_BUILD"
	return report, nil
}

func toolHashes(goPath, toolDir string) (map[string]string, error) {
	if !filepath.IsAbs(toolDir) {
		return nil, fmt.Errorf("compiler tool directory is not absolute")
	}
	tools := map[string]string{"go": goPath, "compile": filepath.Join(toolDir, "compile"), "link": filepath.Join(toolDir, "link"), "asm": filepath.Join(toolDir, "asm")}
	result := map[string]string{}
	for name, path := range tools {
		raw, err := ReadRegular(path, binaryMaxBytes)
		if err != nil || len(raw) == 0 {
			return nil, fmt.Errorf("compiler tool bytes unavailable: %s", name)
		}
		result[name] = hash(raw)
	}
	return result, nil
}

func sortedModules(values map[string]Module) []Module {
	result := make([]Module, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}
