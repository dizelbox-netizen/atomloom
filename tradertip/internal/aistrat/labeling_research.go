package aistrat

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Later collection belongs to the next request. Within the staged horizon,
// both the day set and the sorted source names must still match.
func relabelCatalogMatches(stage *fullRelabelStage, files map[string][]string) bool {
	last := stage.Days[len(stage.Days)-1]
	count := 0
	for day, names := range files {
		if day <= last {
			if !slices.Equal(names, stage.Catalog[day]) {
				return false
			}
			count++
		}
	}
	return count == len(stage.Catalog)
}

func verifyRelabelDayCatalog(ctx context.Context, cfg Config, day time.Time, expected []string) error {
	root := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"))
	entries, err := researchReadDirContext(ctx, root)
	if err != nil {
		return err
	}
	var files []string
	for _, entry := range entries {
		if err := workCheck(ctx); err != nil {
			return err
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("invalid raw source link")
		}
		if !entry.IsDir() && strings.HasSuffix(name, ".txt") {
			files = append(files, name)
		}
	}
	if !slices.Equal(expected, files) {
		return fmt.Errorf("staged full relabel raw catalog changed for %s", day.Format(time.DateOnly))
	}
	return nil
}

// A full rebuild is distinct from incremental catch-up: every raw day is
// included, even outside the rolling fitting window and previously covered days.
// Discover filenames only; never load the entire archive into memory.
func fullRelabelDaysContext(ctx context.Context, cfg Config) (map[string][]string, []string, error) {
	root := filepath.Join(cfg.BaseDir(), "raw")
	if err := historicalSafeRoot(root); err != nil {
		return nil, nil, err
	}
	byDay := map[string][]string{}
	err := researchWalkDirContext(ctx, root, func(path string, entry fs.DirEntry, err error) error {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if path != root && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("invalid raw source link")
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 4 {
			return nil
		}
		day := strings.Join(parts[:3], "-")
		date, err := time.ParseInLocation("2006-01-02", day, mskZone)
		if err != nil || date.Format("2006-01-02") != day || !trainingTicker(strings.TrimSuffix(entry.Name(), ".txt")) {
			return fmt.Errorf("invalid raw source path")
		}
		byDay[day] = append(byDay[day], entry.Name())
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	days := make([]string, 0, len(byDay))
	for day := range byDay {
		sort.Strings(byDay[day])
		days = append(days, day)
	}
	sort.Strings(days)
	return byDay, days, nil
}
