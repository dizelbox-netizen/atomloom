package buildcandidate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"tradertip/internal/strictjson"
)

func records(raw []byte, visit func(json.RawMessage) error) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	count := 0
	for {
		var row json.RawMessage
		err := d.Decode(&row)
		if err == io.EOF {
			break
		}
		count++
		if err != nil || count > 8192 || strictjson.Check(row) != nil {
			return fmt.Errorf("invalid or over-budget Go inventory")
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	if count == 0 {
		return fmt.Errorf("empty Go inventory")
	}
	return nil
}

func modules(raw []byte, mainPath string) ([]Module, error) {
	seen := map[string]Module{}
	mainCount := 0
	err := records(raw, func(raw json.RawMessage) error {
		var row struct {
			Module
			Replace json.RawMessage
			Error   json.RawMessage
		}
		if json.Unmarshal(raw, &row) != nil || row.Path == "" || len(row.Replace) > 0 && string(row.Replace) != "null" || len(row.Error) > 0 && string(row.Error) != "null" {
			return fmt.Errorf("module inventory has an error or replacement")
		}
		if _, exists := seen[row.Path]; exists {
			return fmt.Errorf("duplicate module inventory entry")
		}
		if row.Main {
			if row.Path != mainPath || row.Version != "" {
				return fmt.Errorf("main module identity changed")
			}
			mainCount++
		} else if row.Version == "" {
			return fmt.Errorf("unversioned dependency module")
		}
		seen[row.Path] = row.Module
		return nil
	})
	if err != nil || mainCount != 1 {
		return nil, fmt.Errorf("incomplete module inventory: %v", err)
	}
	return sortedModules(seen), nil
}

func inputs(raw []byte, root string, declared map[string]string, mainPath string) ([]Input, error) {
	result := []Input{}
	seen := map[string]bool{}
	mainCount := 0
	err := records(raw, func(raw json.RawMessage) error {
		var row struct {
			ImportPath, Name, Dir             string
			GoFiles, CgoFiles, EmbedFiles     []string
			SFiles, CFiles, HFiles, SysoFiles []string
			Incomplete                        bool
			Error                             json.RawMessage
			Module                            *Module
		}
		if json.Unmarshal(raw, &row) != nil || row.ImportPath == "" || row.Incomplete || len(row.Error) > 0 && string(row.Error) != "null" {
			return fmt.Errorf("incomplete package inventory")
		}
		if row.Module == nil || !row.Module.Main {
			return nil
		}
		if row.Module.Path != mainPath || !filepath.IsAbs(row.Dir) {
			return fmt.Errorf("main-module package has invalid provenance")
		}
		rel, err := filepath.Rel(root, row.Dir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("main-module package escaped declared source")
		}
		if rel == "." {
			if row.Name != "main" || row.ImportPath != mainPath {
				return fmt.Errorf("candidate entry package is not the declared main")
			}
			mainCount++
		}
		for _, group := range [][]string{row.GoFiles, row.CgoFiles, row.EmbedFiles, row.SFiles, row.CFiles, row.HFiles, row.SysoFiles} {
			for _, name := range group {
				if name == "" || filepath.IsAbs(name) || filepath.Clean(name) != name || strings.HasPrefix(name, "..") {
					return fmt.Errorf("unsupported build input path")
				}
				path := filepath.ToSlash(filepath.Join(rel, name))
				if declared[path] == "" {
					return fmt.Errorf("Go uses an undeclared build input")
				}
				key := row.ImportPath + ":" + path
				if !seen[key] {
					result = append(result, Input{Path: path, SHA256: declared[path], Package: row.ImportPath})
					seen[key] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if mainCount != 1 || len(result) == 0 {
		return nil, fmt.Errorf("declared main package inputs are missing")
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		return result[i].Package < result[j].Package
	})
	return result, nil
}
