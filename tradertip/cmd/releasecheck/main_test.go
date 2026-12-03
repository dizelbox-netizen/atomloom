package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/release"
)

func TestReleaseCheckIsReadOnlyAndDoesNotAuthorizeRuntime(t *testing.T) {
	dir := t.TempDir()
	sourceArgs, codeID := sourceCheckFixture(t, dir)
	artifact := []byte(`{"synthetic":true}`)
	h := release.Hash([]byte("synthetic-not-an-OOS-result"))
	b := release.Binding{Scope: release.SandboxAI2, CodeSHA256: h, ProfileSHA256: h, ArtifactSHA256: release.Hash(artifact), ModelSHA256: h, DataSHA256: h, StrategySHA256: h, EvaluationSHA256: h}
	b.CodeSHA256 = codeID
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	c, err := release.Sign(release.Review{Version: release.Version, Binding: b, Status: "VALIDATED_OOS", ResearchID: "synthetic-research", ValidationID: "synthetic-evaluator", IssuedAt: now.Add(-time.Minute), NotBefore: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}, private)
	if err != nil {
		t.Fatal(err)
	}
	binding, _ := json.Marshal(b)
	certificate, _ := json.Marshal(c)
	for name, raw := range map[string][]byte{"binding.json": binding, "certificate.json": certificate, "artifact.json": artifact} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--binding", filepath.Join(dir, "binding.json"), "--certificate", filepath.Join(dir, "certificate.json"), "--artifact", filepath.Join(dir, "artifact.json"), "--trusted-public-key", hex.EncodeToString(public)}
	args = append(args, sourceArgs...)
	var out, errors bytes.Buffer
	if err := run(args, &out, &errors); err != nil {
		t.Fatal(err, errors.String())
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || result["runtimeConfigured"] != false || result["liveAuthorized"] != false || result["status"] != "VERIFIED_SANDBOX_CERTIFICATE" {
		t.Fatal("read-only checker claimed runtime/LIVE authorization", out.String())
	}
	if result["codeSHA256"] != codeID || result["sourceFiles"] != float64(3) || result["fullProfileReady"] != false || result["scope"] != "certificate_and_declared_source" {
		t.Fatal("certificate check did not bind declared source, or overstated completeness", out.String())
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 5 {
		t.Fatal("checker wrote extra artifacts")
	}
	for name, expected := range map[string][]byte{"binding.json": binding, "certificate.json": certificate, "artifact.json": artifact} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatal("checker modified input", name)
		}
	}
	out.Reset()
	if err := run(args[:len(args)-4], &out, &errors); err == nil || out.Len() != 0 {
		t.Fatal("legacy hash-only certificate check accepted without declared source proof")
	}
	if err := os.WriteFile(filepath.Join(dir, "artifact.json"), append(artifact, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(args, &out, &errors); err == nil || out.Len() != 0 {
		t.Fatal("changed artifact accepted")
	}
	if err := run(nil, &out, &errors); err == nil {
		t.Fatal("missing independent trust accepted")
	}
}
