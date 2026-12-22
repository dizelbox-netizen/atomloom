package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestAppLockExplicitArtifactPins(t *testing.T) {
	ctx, atoms := t.Context(), std.Registry().Snapshot()
	manifest, a, b := appPinFixture(t)
	dir := filepath.Dir(manifest)
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	sha := func(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
	raw := read(manifest)
	pin := sha(raw)
	legacy, err := appLockCommand(ctx, atoms, appPinArgs("app-lock", manifest, a, b))
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := appLockCommand(ctx, atoms, appPinArgs("app-lock", manifest, []string{"--expect-manifest", pin}, a, b))
	if err != nil || !reflect.DeepEqual(legacy, pinned) {
		t.Fatal("pinned output differs", err)
	}
	lock, err := json.Marshal(pinned)
	if err != nil {
		t.Fatal(err)
	}
	lock = append(lock, '\n')
	path := appLockTestFile(t, dir, "explicit.lock.json", lock)
	verify := func(source, sourcePin, lockPath, lockPin string) (any, error) {
		return appLockCommand(ctx, atoms, appPinArgs("verify-app-lock", source,
			[]string{"--lock", lockPath, "--expect-manifest", sourcePin, "--expect-lock", lockPin}, a, b))
	}
	match, err := verify(manifest, pin, path, sha(lock))
	if err != nil || !reflect.DeepEqual(match, appLockComparison{Status: "unchanged", Changed: []string{}}) {
		t.Fatal("pinned verification differs", err)
	}
	edited := append(bytes.Clone(raw), '\n')
	editedPath := appLockTestFile(t, dir, "explicit.edited.json", edited)
	diff, err := verify(editedPath, sha(edited), path, sha(lock))
	if err != nil || !reflect.DeepEqual(diff, appLockComparison{Status: "changed", Changed: []string{"manifest"}}) {
		t.Fatal("pinned comparison must still report changes", err)
	}

	refuse := func(argv []string, code al.Code) {
		t.Helper()
		out, err := appLockCommand(ctx, atoms, argv)
		if out != nil || !al.Is(err, code) {
			t.Fatal("wrong refusal", err)
		}
	}
	missing := filepath.Join(dir, "must-not-open")
	refuse(appPinArgs("app-lock", manifest, []string{"--expect-manifest", strings.Repeat("0", 64)},
		[]string{"--pinned-pack", missing, a[2]}), al.Conflict)
	badManifest := appLockTestFile(t, dir, "explicit.bad-manifest.json", []byte("not json"))
	refuse(appPinArgs("app-lock", badManifest, []string{"--expect-manifest", pin}, a, b), al.Conflict)
	badLock := appLockTestFile(t, dir, "explicit.bad-lock.json", []byte("not json"))
	refuse(appPinArgs("verify-app-lock", missing,
		[]string{"--lock", badLock, "--expect-manifest", pin, "--expect-lock", sha(lock)}, a, b), al.Conflict)
	for _, flags := range [][]string{
		{"--lock", missing, "--expect-manifest", pin},
		{"--lock", missing, "--expect-lock", sha(lock)},
		{"--lock", missing, "--expect-manifest", pin, "--expect-lock", "malformed"},
	} {
		refuse(appPinArgs("verify-app-lock", missing, flags, a, b), al.Invalid)
	}
}
