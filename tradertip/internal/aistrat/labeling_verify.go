package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

const relabelVerificationPartPaths = 512

type relabelVerification struct {
	InputsSHA256 string   `json:"inputs_sha256"`
	Total        int      `json:"total"`
	Verified     int      `json:"verified"`
	Parts        []string `json:"parts"`
}

type relabelVerificationPart struct {
	InputsSHA256 string             `json:"inputs_sha256"`
	First        int                `json:"first"`
	Files        []relabelFileStamp `json:"files"`
}

type relabelFileStamp struct {
	Device   uint64 `json:"device,omitempty"`
	Inode    uint64 `json:"inode,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Mode     uint32 `json:"mode,omitempty"`
	Modified int64  `json:"modified,omitempty"`
	Changed  int64  `json:"changed,omitempty"`
}

func (v *relabelVerification) valid() bool {
	if v == nil {
		return true
	}
	if !trainingDigest(v.InputsSHA256) || v.Total <= 0 || v.Total > classifierRawInputsMaxFiles ||
		v.Verified <= 0 || v.Verified > v.Total || len(v.Parts) == 0 || len(v.Parts) > v.Verified ||
		len(v.Parts)*relabelVerificationPartPaths < v.Verified {
		return false
	}
	for _, id := range v.Parts {
		if !trainingDigest(id) {
			return false
		}
	}
	return true
}

func relabelVerificationPlan(inputs map[string]string) ([]string, string, error) {
	if len(inputs) == 0 || len(inputs) > classifierRawInputsMaxFiles {
		return nil, "", fmt.Errorf("relabel source verification is outside the path boundary")
	}
	raw, err := json.Marshal(inputs)
	if err != nil {
		return nil, "", err
	}
	keys := make([]string, 0, len(inputs))
	for path := range inputs {
		keys = append(keys, path)
	}
	sort.Strings(keys)
	return keys, trainingHash(raw), nil
}

func relabelSourceVerificationShouldYield(ctx context.Context, started WorkUsage) bool {
	if capture := researchCapture(ctx); capture != nil {
		capture.mu.Lock()
		nearJournalLimit := capture.checkpoint != nil && capture.checkpoint.head.Count >= researchCheckpointMaxEvents/2
		capture.mu.Unlock()
		if nearJournalLimit {
			return true
		}
	}
	return relabelShouldYield(ctx, started)
}

func relabelRawStamp(path string) (relabelFileStamp, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return relabelFileStamp{}, nil
	}
	if err != nil {
		return relabelFileStamp{}, err
	}
	if !info.Mode().IsRegular() {
		return relabelFileStamp{}, fmt.Errorf("raw input is not a regular file")
	}
	device, inode, changed, err := relabelStatIdentity(info)
	if err != nil || inode == 0 {
		return relabelFileStamp{}, fmt.Errorf("stable raw file identity unavailable")
	}
	return relabelFileStamp{
		Device: device, Inode: inode, Size: info.Size(), Mode: uint32(info.Mode()),
		Modified: info.ModTime().UnixNano(), Changed: changed,
	}, nil
}

func verifyRelabelRawStamp(ctx context.Context, path, expected string, before relabelFileStamp) error {
	raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
	if expected == "" && before.Inode == 0 && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	after, err := relabelRawStamp(path)
	if err != nil || before.Inode == 0 || before != after || expected == "" || trainingHash(raw) != expected {
		return fmt.Errorf("relabel raw input changed during verification: %s", path)
	}
	return nil
}

// A part is complete only after all its checked bytes and stamps can be bound
// to the frozen input map. The acknowledged relabel stage references the part.
func verifyRelabelSourcePart(ctx context.Context, cfg Config, keys []string, inputs map[string]string, v *relabelVerification, shouldYield func() bool) error {
	part := relabelVerificationPart{InputsSHA256: v.InputsSHA256, First: v.Verified}
	for _, key := range keys[v.Verified:min(len(keys), v.Verified+relabelVerificationPartPaths)] {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if len(part.Files) > 0 && shouldYield() {
			break
		}
		path := filepath.Join(cfg.BaseDir(), filepath.FromSlash(key))
		stamp, err := relabelRawStamp(path)
		if err != nil {
			return err
		}
		if w := workState(ctx); w != nil && len(part.Files) > 0 && stamp.Size > w.limits.MaxInputBytes-w.snapshot().Bytes-w.limits.MaxInputBytes/8 {
			break
		}
		if err := verifyRelabelRawStamp(ctx, path, inputs[key], stamp); err != nil {
			return err
		}
		part.Files = append(part.Files, stamp)
	}
	if len(part.Files) == 0 {
		return fmt.Errorf("empty relabel verification part")
	}
	raw, err := json.Marshal(part)
	if err != nil {
		return err
	}
	id, err := putTrainingBlobContext(ctx, cfg, raw)
	if err != nil {
		return err
	}
	v.Parts = append(v.Parts, id)
	v.Verified += len(part.Files)
	return nil
}

// This final metadata pass uses a row of the work budget per path. Content
// reads were journaled when each part ran. Both present and absent entries
// must still match, including change time on files with restored mtimes.
func checkRelabelSourceStamps(ctx context.Context, cfg Config, keys []string, inputs map[string]string, v *relabelVerification) error {
	if !v.valid() || v.Verified != len(keys) || v.Total != len(keys) {
		return fmt.Errorf("incomplete relabel source verification")
	}
	next := 0
	for _, id := range v.Parts {
		raw, err := trainingBlobContext(ctx, cfg, id)
		if err != nil {
			return err
		}
		var part relabelVerificationPart
		if trainingJSON(raw, &part) != nil || part.InputsSHA256 != v.InputsSHA256 || part.First != next ||
			len(part.Files) == 0 || len(part.Files) > relabelVerificationPartPaths || len(part.Files) > len(keys)-next {
			return fmt.Errorf("invalid relabel source verification part")
		}
		for i, expected := range part.Files {
			if err := workSpend(ctx, "", 0, 1); err != nil {
				return err
			}
			key := keys[next+i]
			actual, err := relabelRawStamp(filepath.Join(cfg.BaseDir(), filepath.FromSlash(key)))
			if err != nil || (expected.Inode == 0) != (inputs[key] == "") || actual != expected {
				return fmt.Errorf("relabel raw input changed after verification: %s", key)
			}
		}
		next += len(part.Files)
	}
	if next != len(keys) {
		return fmt.Errorf("incomplete relabel source verification parts")
	}
	return nil
}
