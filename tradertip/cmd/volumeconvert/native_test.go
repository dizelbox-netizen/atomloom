package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCausalVolumeCLINativeExecutable(t *testing.T) {
	binary := os.Getenv("TRADERTIP_VOLUME_CONVERTER_BINARY")
	code := os.Getenv("TRADERTIP_VOLUME_CODE_ID")
	if binary == "" || !validSHA(code) {
		t.Skip("native converter acceptance requires an explicitly built same-source binary and source ID")
	}
	for _, scenario := range []string{"positive", "missing-metadata", "changed-input", "changed-metadata"} {
		t.Run(scenario, func(t *testing.T) {
			args, input, metadata := cliVolumeFixture(t)
			args[5] = code
			beforeInput, _ := os.ReadFile(input)
			beforeMeta, _ := os.ReadFile(metadata)
			switch scenario {
			case "missing-metadata":
				args = args[:12]
			case "changed-input":
				args[3] = strings.Repeat("b", 64)
			case "changed-metadata":
				args[13] = strings.Repeat("b", 64) + "=" + metadata
			}
			cmd := exec.Command(binary, args...)
			cmd.Env = []string{"PATH=/usr/bin:/bin"}
			var out, diagnostics bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diagnostics
			err := cmd.Run()
			if scenario == "positive" {
				var result conversionOutput
				if err != nil || json.Unmarshal(out.Bytes(), &result) != nil || result.DeclaredCodeID != code || len(result.Candles) != 2 || result.Candles[0].Volume != 50 || result.Candles[1].Volume != 70 || result.LiveAuthorized {
					t.Fatal("actual binary failed positive arithmetic/lineage", err, out.String(), diagnostics.String())
				}
			} else {
				failure, ok := err.(*exec.ExitError)
				if !ok || failure.ExitCode() != 1 || out.Len() != 0 || diagnostics.Len() == 0 {
					t.Fatal("actual binary emitted data for invalid identity/coverage", err, out.String(), diagnostics.String())
				}
			}
			afterInput, _ := os.ReadFile(input)
			afterMeta, _ := os.ReadFile(metadata)
			if !bytes.Equal(beforeInput, afterInput) || !bytes.Equal(beforeMeta, afterMeta) {
				t.Fatal("native converter changed inputs")
			}
		})
	}
}
