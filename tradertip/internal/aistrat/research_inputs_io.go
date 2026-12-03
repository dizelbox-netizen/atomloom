package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type researchDirectoryEntry struct {
	Name string `json:"name"`
	Type uint32 `json:"type"`
}

func researchReadDirContext(ctx context.Context, path string) (entries []os.DirEntry, err error) {
	if researchCapture(ctx) == nil {
		return os.ReadDir(path)
	}
	var encoded []byte
	defer func() {
		if captureErr := observeResearchRead(ctx, path, "directory", encoded, err); captureErr != nil {
			entries = nil
			err = captureErr
		}
	}()
	if err = workSpend(ctx, path, 0, 0); err != nil {
		return nil, err
	}
	if err = dailySafeDirectory(path); err != nil {
		return nil, err
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	for {
		if err = workCheck(ctx); err != nil {
			return nil, err
		}
		chunk, readErr := dir.ReadDir(1024)
		if err = workSpend(ctx, "", 0, len(chunk)); err != nil {
			return nil, err
		}
		if len(entries) > researchReceiptMaxEntries-len(chunk) {
			return nil, fmt.Errorf("research directory entry capacity reached")
		}
		entries = append(entries, chunk...)
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	receipt := make([]researchDirectoryEntry, 0, len(entries))
	for _, entry := range entries {
		// AI readers explicitly ignore hidden entries. Do not copy their names into
		// research evidence, and never open them here.
		if !strings.HasPrefix(entry.Name(), ".") || entry.Name() == ".covered" {
			receipt = append(receipt, researchDirectoryEntry{entry.Name(), uint32(entry.Type())})
		}
	}
	encoded, err = json.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	if err = workSpend(ctx, "", int64(len(encoded)), 0); err != nil {
		return nil, err
	}
	return entries, nil
}

// Matches filepath.WalkDir callback order and SkipDir/SkipAll/error semantics;
// only the directory acquisition boundary is replaced when capture is active.
func researchWalkDirContext(ctx context.Context, root string, fn fs.WalkDirFunc) error {
	if researchCapture(ctx) == nil {
		return filepath.WalkDir(root, fn)
	}
	var walk func(string, fs.DirEntry) error
	walk = func(path string, entry fs.DirEntry) error {
		err := fn(path, entry, nil)
		if err != nil || !entry.IsDir() {
			if err == filepath.SkipDir && entry.IsDir() {
				return nil
			}
			return err
		}
		children, err := researchReadDirContext(ctx, path)
		if err != nil {
			err = fn(path, entry, err)
			if err == filepath.SkipDir {
				return nil
			}
			return err
		}
		for _, child := range children {
			err := walk(filepath.Join(path, child.Name()), child)
			if err != nil {
				if err == filepath.SkipDir {
					break
				}
				return err
			}
		}
		return nil
	}
	st, err := os.Lstat(root)
	if err != nil {
		captureErr := observeResearchRead(ctx, root, "directory", nil, err)
		if captureErr != nil {
			return captureErr
		}
		err = fn(root, nil, err)
	} else {
		err = walk(root, fs.FileInfoToDirEntry(st))
	}
	if err == filepath.SkipDir || err == filepath.SkipAll {
		return nil
	}
	return err
}
