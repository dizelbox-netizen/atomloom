// Package sourcebundle verifies the bytes of a declared Go source bundle.
// It never extracts files, reads the working tree, builds code or grants trading
// authority. A verified bundle does not prove source inventory completeness,
// dependency authenticity, binary provenance or the deployed runtime identity.
package sourcebundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"tradertip/internal/strictjson"
)

const (
	ManifestMaxBytes = 4 << 20
	ArchiveMaxBytes  = 32 << 20
	ExpandedMaxBytes = 64 << 20
	FileMaxBytes     = 8 << 20
	MaxFiles         = 8192
)

// Identity can only be obtained from a complete successful verification. It
// carries exact immutable identities, without approval or configurable limits.
type Identity struct {
	id, archive string
	files       int
	bytes       int64
	manifest    string
}

func (s Identity) ID() string            { return s.id }
func (s Identity) ArchiveSHA256() string { return s.archive }
func (s Identity) Files() int            { return s.files }
func (s Identity) Bytes() int64          { return s.bytes }
func (s Identity) Manifest() []byte      { return []byte(s.manifest) }

func hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func validHash(s string) bool {
	x, err := hex.DecodeString(s)
	return err == nil && len(x) == sha256.Size && hex.EncodeToString(x) == s
}

// No filesystem paths are opened, even for rejected archive entries. Restrict
// the interchange to portable source names; no hidden/config/credential paths.
func sourcePath(name string) bool {
	if name == "" || len(name) > 256 || path.IsAbs(name) || path.Clean(name) != name {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c == '/') {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return false
		}
	}
	// These data and model paths are explicitly embedded in the Go build.
	switch name {
	case "go.mod", "go.sum", RunLedgerJSONPath, RunLedgerCSVPath,
		"internal/aistrat/classifier_decade.json.gz",
		"internal/aistrat/forecast_chart_archive.json",
		"internal/aistrat/forecast_gap_range.json",
		"internal/aistrat/forecast_price_range.json",
		"internal/aistrat/forecast_quantile_range.json":
		return true
	}
	switch path.Ext(name) {
	case ".go", ".html", ".css", ".js", ".woff", ".woff2":
		return true
	}
	return false
}

func parseManifest(raw []byte, expected string) (map[string]string, error) {
	if len(raw) == 0 || len(raw) > ManifestMaxBytes || !validHash(expected) || hash(raw) != expected || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("source manifest is absent, ambiguous, over budget or differs from expected identity")
	}
	var files map[string]string
	if json.Unmarshal(raw, &files) != nil || len(files) == 0 || len(files) > MaxFiles {
		return nil, fmt.Errorf("invalid source manifest")
	}
	for name, digest := range files {
		if !sourcePath(name) || !validHash(digest) {
			return nil, fmt.Errorf("source manifest contains unsupported paths or identities")
		}
	}
	for _, name := range []string{"go.mod", "go.sum", "main.go"} {
		if files[name] == "" {
			return nil, fmt.Errorf("source bundle lacks required Go module entry files")
		}
	}
	return files, nil
}

// Verify checks every declared byte and rejects undeclared/duplicate members,
// links, path aliases, malformed gzip, concatenated streams and nonzero tar tails.
// Size budgets cover both file contents and decompressed archive metadata.
func Verify(manifest, archive []byte, expected string) (Identity, error) {
	files, err := parseManifest(manifest, expected)
	if err != nil {
		return Identity{}, err
	}
	if len(archive) == 0 || len(archive) > ArchiveMaxBytes {
		return Identity{}, fmt.Errorf("source archive size budget exceeded or empty")
	}
	compressed := bytes.NewReader(archive)
	gz, err := gzip.NewReader(compressed)
	if err != nil {
		return Identity{}, fmt.Errorf("invalid source gzip archive")
	}
	defer gz.Close()
	gz.Multistream(false)
	expanded := &io.LimitedReader{R: gz, N: ExpandedMaxBytes + 1}
	tr := tar.NewReader(expanded)
	seen := map[string]bool{}
	var total int64
	for {
		h, readErr := tr.Next()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return Identity{}, fmt.Errorf("invalid source tar archive")
		}
		if !sourcePath(h.Name) || files[h.Name] == "" || seen[h.Name] || len(seen) >= MaxFiles ||
			(h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA) || h.Linkname != "" || h.Size < 0 || h.Size > FileMaxBytes {
			return Identity{}, fmt.Errorf("unsupported, undeclared, duplicate or over-budget source member")
		}
		for name := range h.PAXRecords {
			if strings.HasPrefix(name, "GNU.sparse") || strings.HasPrefix(name, "SCHILY.") {
				return Identity{}, fmt.Errorf("source archive extensions are unsupported")
			}
		}
		sum := sha256.New()
		n, err := io.Copy(sum, tr)
		if err != nil || n != h.Size || hex.EncodeToString(sum.Sum(nil)) != files[h.Name] {
			return Identity{}, fmt.Errorf("source member differs from declared bytes")
		}
		total += n
		seen[h.Name] = true
	}
	if len(seen) != len(files) {
		return Identity{}, fmt.Errorf("source archive omits declared files")
	}
	// tar permits zero padding after the terminator. Consume it to check the
	// gzip CRC and expanded budget; a second hidden tar is never ignored.
	buf := make([]byte, 4096)
	for {
		n, err := expanded.Read(buf)
		for _, b := range buf[:n] {
			if b != 0 {
				return Identity{}, fmt.Errorf("source tar has undeclared trailing data")
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return Identity{}, fmt.Errorf("source gzip integrity check failed")
		}
	}
	if expanded.N <= 0 || compressed.Len() != 0 {
		return Identity{}, fmt.Errorf("expanded source budget exceeded or trailing gzip data")
	}
	return Identity{id: expected, archive: hash(archive), files: len(seen), bytes: total, manifest: string(manifest)}, nil
}

// Paths is an independent, stable inventory for a later profile evaluator.
func (s Identity) Paths() []string {
	if s.id == "" {
		return nil
	}
	var files map[string]string
	if json.Unmarshal([]byte(s.manifest), &files) != nil {
		return nil
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
