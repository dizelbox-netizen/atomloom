package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type relabelMonth struct {
	Month  string            `json:"month"`
	Files  map[string]string `json:"files"`
	Inputs map[string]string `json:"inputs"`
}

// Only months touched by the current labeling units are loaded and rewritten.
// Older month objects remain reachable from the acknowledged stage.
type relabelHistory struct {
	cfg    Config
	stage  *fullRelabelStage
	loaded map[string]*relabelMonth
	dirty  map[string]bool
}

func newRelabelHistory(cfg Config, stage *fullRelabelStage) *relabelHistory {
	return &relabelHistory{cfg: cfg, stage: stage, loaded: map[string]*relabelMonth{}, dirty: map[string]bool{}}
}

func (h *relabelHistory) readMonth(ctx context.Context, month string) (*relabelMonth, error) {
	id := h.stage.History[month]
	if id == "" {
		return &relabelMonth{Month: month, Files: map[string]string{}, Inputs: map[string]string{}}, nil
	}
	raw, err := trainingBlobContext(ctx, h.cfg, id)
	if err != nil {
		return nil, fmt.Errorf("relabel history month %s unavailable: %w", month, err)
	}
	var part relabelMonth
	if trainingJSON(raw, &part) != nil || part.Month != month || part.Files == nil || part.Inputs == nil {
		return nil, fmt.Errorf("invalid relabel history month %s", month)
	}
	for key, hash := range part.Files {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(key, month+"/") || !trainingKey(key) || !trainingDigest(hash) {
			return nil, fmt.Errorf("invalid relabel history label reference")
		}
	}
	for key, hash := range part.Inputs {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(key, "raw/"+month+"/") || !strings.HasSuffix(key, ".txt") || !trainingKey(strings.TrimPrefix(key, "raw/")) || hash != "" && !trainingDigest(hash) {
			return nil, fmt.Errorf("invalid relabel history source reference")
		}
	}
	return &part, nil
}

func (h *relabelHistory) loadMonth(ctx context.Context, month string) (*relabelMonth, error) {
	if part := h.loaded[month]; part != nil {
		return part, nil
	}
	part, err := h.readMonth(ctx, month)
	if err != nil {
		return nil, err
	}
	h.loaded[month] = part
	return part, nil
}

func (h *relabelHistory) recordInputs(ctx context.Context, inputs map[string]string) error {
	for path, hash := range inputs {
		rel, err := filepath.Rel(h.cfg.BaseDir(), path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		key := strings.TrimPrefix(rel, "raw/")
		const dateLen = len("2006/01/02")
		if len(key) <= dateLen+1 || key == rel || !strings.HasSuffix(key, ".txt") || !trainingKey(key) {
			return fmt.Errorf("invalid relabel history source path")
		}
		day := strings.ReplaceAll(key[:dateLen], "/", "-")
		if _, listed := slices.BinarySearch(h.stage.Catalog[day], key[dateLen+1:]); listed != (hash != "") {
			return fmt.Errorf("staged full relabel source differs from raw catalog: %s", rel)
		}
		target := h.stage.Inputs
		month := ""
		if h.stage.Schema == fullRelabelMonthlyStage {
			month = key[:len("2006/01")]
			part, err := h.loadMonth(ctx, month)
			if err != nil {
				return err
			}
			target = part.Inputs
		}
		if old, exists := target[rel]; exists {
			if old != hash {
				return fmt.Errorf("staged full relabel source version changed")
			}
			continue
		}
		target[rel] = hash
		if month != "" {
			h.dirty[month] = true
		}
	}
	return nil
}

func (h *relabelHistory) append(ctx context.Context, day time.Time, rows []LabeledBar) (string, error) {
	if len(rows) == 0 {
		return "", nil
	}
	key, err := trainingLabelKey(rows[0])
	if err != nil {
		return "", err
	}
	files := h.stage.Files
	month := day.Format("2006/01")
	if h.stage.Schema == fullRelabelMonthlyStage {
		part, err := h.loadMonth(ctx, month)
		if err != nil {
			return "", err
		}
		files = part.Files
		for _, row := range rows {
			if dayKeyOf(row.Bar.Time) != dayKeyOf(day) {
				return "", fmt.Errorf("staged relabel row outside target day")
			}
		}
	}
	_, existing := files[key]
	if err := appendTrainingRowsContext(ctx, h.cfg, files, rows, func(key string) ([]byte, error) {
		return trainingBlobContext(ctx, h.cfg, files[key])
	}); err != nil {
		return "", err
	}
	if h.stage.Schema == fullRelabelMonthlyStage {
		h.dirty[month] = true
	}
	if existing {
		return "", nil // This unit does not own the whole label file.
	}
	return files[key], nil
}

func (h *relabelHistory) flush(ctx context.Context) error {
	for month := range h.dirty {
		raw, err := json.Marshal(h.loaded[month])
		if err != nil {
			return err
		}
		id, err := putTrainingBlobContext(ctx, h.cfg, raw)
		if err != nil {
			return err
		}
		h.stage.History[month] = id
	}
	clear(h.dirty)
	return nil
}

// Keep the complete derived dataset while selecting only the source receipts
// relevant to the requested fitting window. An empty bound includes all sources.
func (h *relabelHistory) collect(ctx context.Context, from string) (map[string]string, map[string]string, error) {
	files := h.stage.Files
	inputs := map[string]string{}
	copyInputs := func(source map[string]string) {
		for key, hash := range source {
			if strings.TrimPrefix(key, "raw/") >= from {
				inputs[key] = hash
			}
		}
	}
	if h.stage.Schema != fullRelabelMonthlyStage {
		copyInputs(h.stage.Inputs)
		return files, inputs, nil
	}
	files = map[string]string{}
	months := make([]string, 0, len(h.stage.History))
	for month := range h.stage.History {
		months = append(months, month)
	}
	sort.Strings(months)
	for _, month := range months {
		part, err := h.readMonth(ctx, month)
		if err != nil {
			return nil, nil, err
		}
		for key, hash := range part.Files {
			files[key] = hash
		}
		copyInputs(part.Inputs)
	}
	return files, inputs, nil
}
