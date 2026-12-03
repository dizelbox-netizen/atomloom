package ai2

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tradertip/internal/rawdata"
)

func TestRawShareAdmissionAI2RejectsUnknownMalformedAndPartial(t *testing.T) {
	for _, kind := range []string{"control", "legacy", "fractional", "bad-open", "subminute", "partial", "duplicate", "malformed-prefix"} {
		t.Run(kind, func(t *testing.T) {
			raw := "2024-02-05T10:00:00+03:00\t100\t102\t99\t101\t10\t@raw:{\"schema\":\"" + rawdata.RawSharesSchema + "\",\"intervalMinutes\":1}\n"
			switch kind {
			case "legacy":
				raw = strings.Replace(raw, rawdata.RawSharesSchema, "raw_ohlcv_v1", 1)
			case "fractional":
				raw = strings.Replace(raw, "\t10\t", "\t10.5\t", 1)
			case "bad-open":
				raw = strings.Replace(raw, "\t100\t", "\tbroken\t", 1)
			case "subminute":
				raw = strings.Replace(raw, "10:00:00", "10:00:30", 1)
			case "partial":
				raw = strings.TrimSuffix(raw, "\n")
			case "duplicate":
				raw += raw
			case "malformed-prefix":
				raw = "bad\n" + raw
			}
			path := filepath.Join(t.TempDir(), "A.txt")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := ReadRawDay(path, "A")
			if kind == "control" {
				if err != nil || len(out) != 1 || out[0].Volume != 10 {
					t.Fatal(out, err)
				}
			} else if err == nil || out != nil {
				t.Fatal("AI2 silently admitted bad/unknown raw", out, err)
			}
			after, _ := os.ReadFile(path)
			if string(after) != raw {
				t.Fatal("reader changed source")
			}
		})
	}
}
