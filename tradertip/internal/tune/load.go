// Загрузка обогащённого архива сделок (data/tune/enriched/**), созданного
// tunehist.Enrich, для атрибуции и обучения. Все сделки архива несут снимок
// контекста: "snapshot" (живой) или "raw-replay" (восстановленный).

package tune

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/trades"
)

type EnrichedFile struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Records int    `json:"records"`
}

// EnrichedArchive identifies all bytes read, including empty days. Structural
// integrity establishes neither broker authenticity nor strategy validity.
type EnrichedArchive struct {
	Version int            `json:"version"`
	Files   []EnrichedFile `json:"files"`
	Records int            `json:"records"`
	SHA256  string         `json:"sha256"`
	Trades  []trades.Trade `json:"-"`
}

func LoadEnriched(dataRoot string) ([]trades.Trade, error) {
	a, err := LoadEnrichedArchive(dataRoot)
	if err != nil {
		return nil, err
	}
	return a.Trades, nil
}

// LoadEnrichedArchive rejects the entire snapshot on a bad, linked or duplicate
// file. A successfully read prefix is never presented as a complete history.
func LoadEnrichedArchive(dataRoot string) (*EnrichedArchive, error) {
	root := filepath.Join(dataRoot, "tune", "enriched")
	for _, p := range []string{dataRoot, filepath.Join(dataRoot, "tune"), root} {
		info, err := os.Lstat(p)
		if err != nil {
			return nil, fmt.Errorf("enriched archive unavailable (%s): %w", p, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("enriched directory is not regular: %s", p)
		}
	}
	a := &EnrichedArchive{Version: 1}
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if de.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("enriched archive contains a symlink: %s", path)
		}
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			return nil
		}
		before, err := de.Info()
		if err != nil {
			return err
		}
		if !before.Mode().IsRegular() {
			return fmt.Errorf("non-regular enriched file: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read enriched file %s: %w", path, err)
		}
		after, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !after.Mode().IsRegular() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return fmt.Errorf("enriched file changed while reading: %s", path)
		}
		var day []trades.Trade
		if err := json.Unmarshal(data, &day); err != nil {
			return fmt.Errorf("invalid enriched file %s: %w", path, err)
		}
		if day == nil {
			return fmt.Errorf("null enriched day: %s", path)
		}
		for _, tr := range day {
			if strings.TrimSpace(tr.ID) == "" || seen[tr.ID] {
				return fmt.Errorf("missing or duplicate enriched trade identity in %s", path)
			}
			seen[tr.ID] = true
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		a.Files = append(a.Files, EnrichedFile{Path: filepath.ToSlash(rel), SHA256: historicalHash(data), Records: len(day)})
		a.Trades = append(a.Trades, day...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(a.Trades) == 0 {
		return nil, fmt.Errorf("обогащённый архив %s пуст — запустите --tune-enrich", root)
	}
	a.Records = len(a.Trades)
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	a.SHA256 = historicalHash(b)
	return a, nil
}
