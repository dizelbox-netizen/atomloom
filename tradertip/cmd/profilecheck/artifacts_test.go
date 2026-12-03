package main

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestDefinitionCLIRejectsAmbiguousUnpinnedAndIncompleteModes(t *testing.T) {
	for _, args := range [][]string{
		{"--compose-definition"}, {"--compose-observation"},
		{"--compose-definition", "--compose-observation"},
		{"--definition", "x"}, {"--observation", "x"},
		{"--definition", "x", "--expected-definition-sha256", "a", "--observation", "y", "--expected-observation-sha256", "b"},
		{"--compose-definition", "--compose", "--configuration", "x"},
		{"--pipeline", "x"}, {"--strategy-definition", "x"}, {"--observed-at", "2026-01-05T10:00:00Z"},
		{"--definition", "x", "--expected-definition-sha256", "a", "--profile", "p", "--expected-profile-sha256", "b"},
		{"--observation", "x", "--expected-observation-sha256", "a", "--observed-at", "2026-01-05T10:00:00Z"},
		{"--compose-definition", "--profile", "p", "--expected-profile-sha256", "a", "--pipeline", "i", "--strategy-definition", "s", "--observed-at", "2026-01-05T10:00:00Z"},
	} {
		var out, errs bytes.Buffer
		if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("mixed inputs produced an artifact", args, err)
		}
	}
}

type shortArtifactWriter struct{}

func (shortArtifactWriter) Write(raw []byte) (int, error) { return len(raw) - 1, nil }

type failedArtifactWriter struct{}

func (failedArtifactWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestDefinitionCLIExactOutputDetectsShortAndFailedWrites(t *testing.T) {
	if !errors.Is(exactWrite(shortArtifactWriter{}, []byte("{}")), io.ErrShortWrite) {
		t.Fatal("short artifact output accepted")
	}
	if !errors.Is(exactWrite(failedArtifactWriter{}, []byte("{}")), io.ErrClosedPipe) {
		t.Fatal("write failure lost")
	}
}
