package std

import (
	"context"
	"encoding/json"
	"math/bits"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestLineDiffHandGoldenAndExactRegistration(t *testing.T) {
	var r al.Registry
	if err := registerLineDiff(&r); err != nil {
		t.Fatal(err)
	}
	snapshot := r.Snapshot()
	spec, ok := snapshot.Lookup("text.line_diff@1.0.0")
	if !ok || spec.Effect != al.Pure || spec.Output != al.Records ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"before": al.String, "after": al.String}) {
		t.Fatalf("unexpected registration %+v", spec)
	}
	in := al.Inputs{"before": "header\r\nold-a\nkeep\nold-z", "after": "header\r\nnew-a\nkeep\nold-z\n"}
	value, err := (al.Compiler{Atoms: snapshot}).Invoke(context.Background(), "text.line_diff@1.0.0", in, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	const gold = `[
	  {"kind":"equal","before_start":0,"before_end":1,"after_start":0,"after_end":1,"text":"header\r\n"},
	  {"kind":"add","before_start":1,"before_end":1,"after_start":1,"after_end":2,"text":"new-a\n"},
	  {"kind":"remove","before_start":1,"before_end":2,"after_start":2,"after_end":2,"text":"old-a\n"},
	  {"kind":"equal","before_start":2,"before_end":3,"after_start":2,"after_end":3,"text":"keep\n"},
	  {"kind":"remove","before_start":3,"before_end":4,"after_start":3,"after_end":3,"text":"old-z"},
	  {"kind":"add","before_start":4,"before_end":4,"after_start":3,"after_end":4,"text":"old-z\n"}
	]`
	want, err := al.Decode([]byte(gold))
	if err != nil || !reflect.DeepEqual(value, want) {
		raw, _ := json.Marshal(value)
		t.Fatalf("wrong hand golden: %s; condition %v", raw, err)
	}
}

func TestLineDiffLiteralNewlinesAndLexicalTie(t *testing.T) {
	for _, tc := range []struct {
		before, after, manifest string
	}{
		{"", "", ""},
		{"", "\n", "add:\n"},
		{"one\n", "one\n", "equal:one\n"},
		{"a\r b\n\r", "a\r b\n\r", "equal:a\r b\n\r"},
		{"α\r\n", "α\n", "add:α\nremove:α\r\n"},
		{"a\nb\n", "b\na\n", "remove:a\nequal:b\nadd:a\n"},
		{"b\na\n", "a\nb\n", "add:a\nequal:b\nremove:a\n"},
		{"one\ntwo\n", "", "remove:one\ntwo\n"},
		{"é", "e\u0301", "add:e\u0301remove:é"},
	} {
		v, err := lineDiff(al.Inputs{"before": tc.before, "after": tc.after})
		if err != nil {
			t.Fatal(err)
		}
		var trace strings.Builder
		for _, row := range v.([]any) {
			x := row.(al.Inputs)
			trace.WriteString(x["kind"].(string) + ":" + x["text"].(string))
		}
		if got := trace.String(); got != tc.manifest {
			t.Errorf("before=%q after=%q got %q want %q", tc.before, tc.after, got, tc.manifest)
		}
	}
}

func lineDiffBruteCommon(a, b []string) int {
	best := 0
	for mask := 1; mask < 1<<len(a); mask++ {
		length := bits.OnesCount(uint(mask))
		if length <= best {
			continue
		}
		k := 0
		for i, line := range a {
			if mask&(1<<i) == 0 {
				continue
			}
			for k < len(b) && b[k] != line {
				k++
			}
			if k == len(b) {
				length = 0
				break
			}
			k++
		}
		best = max(best, length)
	}
	return best
}

func TestLineDiffMinimalScriptAndReconstruction(t *testing.T) {
	docs := [][]string{{}}
	for width := 1; width <= 4; width++ {
		for mask := 0; mask < 1<<width; mask++ {
			rows := make([]string, width)
			for i := range rows {
				rows[i] = []string{"a\n", "β\r\n"}[(mask>>i)&1]
			}
			docs = append(docs, rows)
		}
	}
	for _, a := range docs {
		for _, b := range docs {
			before, after := strings.Join(a, ""), strings.Join(b, "")
			v, err := lineDiff(al.Inputs{"before": before, "after": after})
			if err != nil {
				t.Fatal(err)
			}
			var i, j int
			var matched int
			previous := ""
			for _, raw := range v.([]any) {
				row := raw.(al.Inputs)
				kind, value := row["kind"].(string), row["text"].(string)
				startI, endI := int(row["before_start"].(int64)), int(row["before_end"].(int64))
				startJ, endJ := int(row["after_start"].(int64)), int(row["after_end"].(int64))
				if previous == kind || i != startI || j != startJ || endI < i || endJ < j || endI > len(a) || endJ > len(b) {
					t.Fatalf("broken line coordinates or coalescing in %+v", row)
				}
				fromA, fromB := strings.Join(a[i:endI], ""), strings.Join(b[j:endJ], "")
				switch {
				case kind == "equal" && endI-i == endJ-j && endI > i && fromA == value && fromB == value:
					matched += endI - i
				case kind == "remove" && endJ == j && endI > i && fromA == value:
				case kind == "add" && endI == i && endJ > j && fromB == value:
				default:
					t.Fatalf("row %v does not reconstruct original lines", row)
				}
				i, j, previous = endI, endJ, kind
			}
			if i != len(a) || j != len(b) || matched != lineDiffBruteCommon(a, b) {
				t.Fatalf("script not minimal or did not reconstruct before=%q after=%q: %v", before, after, v)
			}
		}
	}
}

func TestLineDiffBoundsAndInvalidUTF8LeaveNoRows(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		code                al.Code
	}{
		{"invalid UTF-8", "", string([]byte{0xff}), al.Invalid},
		{"byte total", strings.Repeat("x", lineDiffMaxTextBytes/2), strings.Repeat("a", lineDiffMaxTextBytes/2+1), al.Limit},
		{"line cap", strings.Repeat("\n", lineDiffMaxLines+1), "", al.Limit},
		{"matrix cap", strings.Repeat("a\n", 1024), strings.Repeat("a\n", 1024), al.Limit},
		{"encoded output escapes", strings.Repeat("\x00", 200<<10), "", al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lineDiff(al.Inputs{"before": tc.before, "after": tc.after})
			if got != nil || !al.Is(err, tc.code) {
				t.Fatalf("expected %s without partial output, got %v error %v", tc.code, got != nil, err)
			}
		})
	}
	exact := strings.Repeat("a\n", 1023)
	got, err := lineDiff(al.Inputs{"before": exact, "after": exact})
	if err != nil || len(got.([]any)) != 1 || got.([]any)[0].(al.Inputs)["text"] != exact {
		t.Fatalf("exact matrix cap failed: %v", err)
	}
}
