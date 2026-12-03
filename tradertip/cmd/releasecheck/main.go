// releasecheck is a read-only certificate/artifact check. It does not publish
// anything, configure runtime trust, create a trading client or authorize LIVE.
package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/release"
	"tradertip/internal/sourcebundle"
)

func readRegular(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return nil, fmt.Errorf("missing/nonregular input or size limit exceeded")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("input changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	finished, statErr := f.Stat()
	if err != nil || int64(len(raw)) > limit || statErr != nil || int64(len(raw)) != opened.Size() ||
		finished.Size() != opened.Size() || !finished.ModTime().Equal(opened.ModTime()) {
		return nil, fmt.Errorf("cannot read bounded input")
	}
	return raw, nil
}

func run(args []string, out, errors io.Writer) error {
	flags := flag.NewFlagSet("releasecheck", flag.ContinueOnError)
	flags.SetOutput(errors)
	bindingPath := flags.String("binding", "", "expected binding from an independently prepared profile")
	certificatePath := flags.String("certificate", "", "independent signed certificate")
	artifactPath := flags.String("artifact", "", "exact prediction artifact")
	public := flags.String("trusted-public-key", "", "independently pinned Ed25519 public key in hex")
	manifestPath := flags.String("source-manifest", "", "exact declared Go source SHA256 table")
	archivePath := flags.String("source-archive", "", "matching bounded tar.gz source bundle; never extracted")
	sourceOnly := flags.Bool("source-only", false, "check only declared source bytes; no certificate or full profile claim")
	codeID := flags.String("expected-code-sha256", "", "independently expected table SHA256; required with --source-only")
	var candidate candidateInputs
	flags.BoolVar(&candidate.Only, "candidate-only", false, "bind a retained build to an exact frozen definition; no execution authorization")
	flags.StringVar(&candidate.Build, "build-candidate", "", "retained reproducible build directory; candidate binary is never run")
	flags.StringVar(&candidate.ReportID, "expected-build-report-sha256", "", "independently expected exact build report identity")
	flags.StringVar(&candidate.Definition, "definition", "", "complete immutable strategy, configuration and frozen model definition")
	flags.StringVar(&candidate.DefinitionID, "expected-definition-sha256", "", "independently expected exact definition identity")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if candidate.used() {
		return candidate.check(flags, out)
	}
	if *manifestPath == "" || *archivePath == "" || flags.NArg() != 0 {
		return fmt.Errorf("explicit source manifest and archive required")
	}
	if *sourceOnly {
		if *codeID == "" || *bindingPath != "" || *certificatePath != "" || *artifactPath != "" || *public != "" {
			return fmt.Errorf("source-only requires expected code identity and no certificate arguments")
		}
		source, err := checkSource(*manifestPath, *archivePath, *codeID)
		if err != nil {
			return err
		}
		return writeResult(out, "VERIFIED_DECLARED_SOURCE", "source_bundle_only", "", source)
	}
	key, err := hex.DecodeString(*public)
	if err != nil || len(key) != ed25519.PublicKeySize || *bindingPath == "" || *certificatePath == "" || *artifactPath == "" {
		return fmt.Errorf("explicit binding, certificate, artifact and trusted public key required")
	}
	raw, err := readRegular(*bindingPath, 1<<20)
	if err != nil || release.CheckJSON(raw) != nil {
		return fmt.Errorf("expected binding input unavailable or ambiguous")
	}
	var expected release.Binding
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&expected); err != nil || expected.Validate() != nil {
		return fmt.Errorf("invalid expected sandbox binding")
	}
	if *codeID != "" && *codeID != expected.CodeSHA256 {
		return fmt.Errorf("expected code identity differs from independent binding")
	}
	source, err := checkSource(*manifestPath, *archivePath, expected.CodeSHA256)
	if err != nil {
		return err
	}
	artifact, err := readRegular(*artifactPath, 16<<20)
	if err != nil || release.Hash(artifact) != expected.ArtifactSHA256 || release.CheckJSON(artifact) != nil {
		return fmt.Errorf("artifact differs from independently expected content")
	}
	raw, err = readRegular(*certificatePath, 1<<20)
	if err != nil {
		return fmt.Errorf("independent certificate unavailable")
	}
	certificate, err := release.Decode(raw)
	if err != nil {
		return fmt.Errorf("invalid independent certificate")
	}
	grant, err := release.Verify(certificate, ed25519.PublicKey(key), expected, time.Now())
	if err != nil {
		return err
	}
	return writeResult(out, "VERIFIED_SANDBOX_CERTIFICATE", "certificate_and_declared_source", grant.ID(), source)
}

func checkSource(manifestPath, archivePath, expected string) (sourcebundle.Identity, error) {
	manifest, err := readRegular(manifestPath, sourcebundle.ManifestMaxBytes)
	if err != nil {
		return sourcebundle.Identity{}, fmt.Errorf("source manifest unavailable")
	}
	archive, err := readRegular(archivePath, sourcebundle.ArchiveMaxBytes)
	if err != nil {
		return sourcebundle.Identity{}, fmt.Errorf("source archive unavailable")
	}
	return sourcebundle.Verify(manifest, archive, expected)
}

func writeResult(out io.Writer, status, scope, releaseID string, source sourcebundle.Identity) error {
	return json.NewEncoder(out).Encode(struct {
		Status                  string   `json:"status"`
		Scope                   string   `json:"scope"`
		ReleaseID               string   `json:"releaseID,omitempty"`
		CodeSHA256              string   `json:"codeSHA256"`
		ArchiveSHA256           string   `json:"sourceArchiveSHA256"`
		SourceFiles             int      `json:"sourceFiles"`
		SourceBytes             int64    `json:"sourceBytes"`
		SourceInventoryAttested bool     `json:"sourceInventoryAttested"`
		BinaryLinked            bool     `json:"binaryLinked"`
		FullProfileReady        bool     `json:"fullProfileReady"`
		RuntimeConfigured       bool     `json:"runtimeConfigured"`
		LiveAuthorized          bool     `json:"liveAuthorized"`
		Blockers                []string `json:"blockers"`
	}{Status: status, Scope: scope, ReleaseID: releaseID, CodeSHA256: source.ID(), ArchiveSHA256: source.ArchiveSHA256(), SourceFiles: source.Files(), SourceBytes: source.Bytes(),
		Blockers: []string{"source_inventory_not_independently_attested", "compiled_binary_binding_missing", "complete_strategy_profile_missing", "independent_full_profile_evaluation_missing", "full_profile_publisher_missing"}})
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
