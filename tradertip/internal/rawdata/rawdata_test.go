package rawdata

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func rawControl() string {
	return "2024-02-05T10:00:00+03:00\t100\t102\t99\t101\t2e+06\t@raw:{\"schema\":\"" + RawSharesSchema + "\",\"intervalMinutes\":1}\n"
}

func TestRawShareAdmissionManualControlAndLegacyRefusal(t *testing.T) {
	for _, kind := range []string{"control", "legacy-raw", "missing", "lots-assertion", "schema-alias", "duplicate-schema", "fractional", "overflow-exact", "subminute", "bad-ohlc", "partial", "duplicate-time", "invalid-prefix"} {
		t.Run(kind, func(t *testing.T) {
			raw := rawControl()
			switch kind {
			case "legacy-raw":
				raw = strings.Replace(raw, RawSharesSchema, "raw_ohlcv_v1", 1)
			case "missing":
				raw = strings.Split(raw, "\t@raw:")[0] + "\n"
			case "lots-assertion":
				raw = strings.Replace(raw, `"intervalMinutes":1`, `"intervalMinutes":1,"volumeUnit":"lots"`, 1)
			case "schema-alias":
				raw = strings.Replace(raw, `"schema":`, `"Schema":`, 1)
			case "duplicate-schema":
				raw = strings.Replace(raw, `"schema":`, `"schema":"bad","schema":`, 1)
			case "fractional":
				raw = strings.Replace(raw, "2e+06", "10.5", 1)
			case "overflow-exact":
				raw = strings.Replace(raw, "2e+06", "9007199254740993", 1)
			case "subminute":
				raw = strings.Replace(raw, "10:00:00", "10:00:30", 1)
			case "bad-ohlc":
				raw = strings.Replace(raw, "\t102\t", "\t98\t", 1)
			case "partial":
				raw = strings.TrimSuffix(raw, "\n")
			case "duplicate-time":
				raw += raw
			case "invalid-prefix":
				raw = "broken\n" + raw
			}
			got, err := ReadDay(context.Background(), []byte(raw), "A", time.Time{}, 1)
			if kind != "control" {
				if err == nil || got != nil {
					t.Fatal("invalid raw admitted partial result", got, err)
				}
				return
			}
			if err != nil || len(got) != 1 || got[0].Open != 100 || got[0].Close != 101 || got[0].Volume != 2000000 || got[0].VolumeUnit != "" {
				t.Fatal("manual control differs", got, err)
			}
		})
	}
}

func TestRawShareAdmissionContextAndInterval(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadDay(ctx, []byte(rawControl()), "A", time.Time{}, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := SourceInterval(nil); err == nil {
		t.Fatal("missing row accepted")
	}
	raw := strings.Replace(rawControl(), `"intervalMinutes":1`, `"intervalMinutes":5`, 1)
	if out, err := ReadDay(context.Background(), []byte(raw), "A", time.Time{}, 1); err == nil || out != nil {
		t.Fatal("coarse candle treated as minute")
	}
	if out, err := ReadDay(context.Background(), []byte(raw), "A", time.Time{}, 5); err != nil || len(out) != 1 {
		t.Fatal("known coarse interval refused", err)
	}
}
