package std

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func cpioTestMember(name string, mode, nlink int, payload string) string {
	header := fmt.Sprintf("070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x", 0, mode, 0, 0, nlink, 0, len(payload), 0, 0, 0, 0, len(name)+1, 0)
	align := func(n int) string { return strings.Repeat("\x00", (4-n%4)%4) }
	begin := header + name + "\x00"
	return begin + align(len(begin)) + payload + align(len(payload))
}

func cpioTestWire(raw string) string { return base64.StdEncoding.EncodeToString([]byte(raw)) }

func TestCPIONewcReadText(t *testing.T) {
	const name = "archive.cpio_newc_read_text@1.0.0"
	r := new(al.Registry)
	if err := registerCPIONewc(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Output != al.String || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || !reflect.DeepEqual(spec.Inputs, al.Ports{"data": al.String, "path": al.String}) {
		t.Fatal("unexpected contract")
	}
	run := func(raw, path string) (any, error) {
		return c.Invoke(t.Context(), name, al.Inputs{"data": cpioTestWire(raw), "path": path}, al.Limits{})
	}
	tail := cpioTestMember(cpioTrailer, 0, 1, "")
	file := func(name, s string) string { return cpioTestMember(name, cpioModeRegular|0600, 1, s) }
	dir := cpioTestMember("batch", cpioModeDir|0755, 4, "")
	good := file("batch/x", "行\n\x00")
	if got, err := run(dir+good+file("batch/blob", "\xff\x80")+tail+"\x00\x00", "batch/x"); err != nil || got != "行\n\x00" {
		t.Fatalf("got %#v %v", got, err)
	}
	if got, err := run(file("empty", "")+tail, "empty"); err != nil || got != "" {
		t.Fatalf("got %#v %v", got, err)
	}
	refuse := func(raw, path string, code al.Code) {
		t.Helper()
		got, err := run(raw, path)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("expected atomic %s: %#v %v", code, got, err)
		}
	}
	for _, suffix := range []string{
		"", tail[:len(tail)-1], tail + "x", tail + tail,
		cpioTestMember(cpioTrailer, 0, 1, "x"),
		file("../private-marker", "") + tail,
		file("/private-marker", "") + tail,
		file("batch/../private-marker", "") + tail,
		file("batch/x/", "") + tail,
		file("bad\x00suffix", "") + tail,
		cpioTestMember("link", 0120777, 1, "private-marker") + tail,
		cpioTestMember("hard", cpioModeRegular|0600, 2, "") + tail,
		cpioTestMember("dir", cpioModeDir|0700, 1, "x") + tail,
		cpioTestMember("pipe", 0010600, 1, "") + tail,
		"070702" + tail[6:],
		tail[:102] + "00000001" + tail[110:],
		tail[:6] + "000000gg" + tail[14:],
		file("p", "z")[:len(file("p", "z"))-1] + "q" + tail,
		file("p", "")[:len(file("p", ""))-1] + "q" + tail,
	} {
		refuse(good+suffix, "batch/x", al.Invalid)
	}
	refuse(good+tail, "../private-marker", al.Invalid)
	refuse(dir+tail, "batch", al.Invalid)
	refuse(good+file("batch/x", "other")+tail, "batch/x", al.Conflict)
	refuse(good+tail, "not-present", al.Unavailable)
	refuse(good+tail, "TRAILER!!!", al.Invalid)
	refuse(file("bad", "\xff")+tail, "bad", al.Invalid)
	max := file("text", strings.Repeat("x", cpioMaxText))
	if got, err := run(max+tail, "text"); err != nil || len(got.(string)) != cpioMaxText {
		t.Fatal("max text", err)
	}
	refuse(file("text", strings.Repeat("x", cpioMaxText+1))+tail, "text", al.Limit)
	archive := good + tail
	if got, err := run(archive+strings.Repeat("\x00", cpioMaxArchive-len(archive)), "batch/x"); err != nil || got != "行\n\x00" {
		t.Fatal("max archive", err)
	}
	refuse(archive+strings.Repeat("\x00", cpioMaxArchive-len(archive)+1), "batch/x", al.Limit)
	var entries strings.Builder
	entries.WriteString(good)
	for i := 1; i < cpioMaxEntries; i++ {
		entries.WriteString(file(fmt.Sprintf("entry-%d", i), ""))
	}
	if _, err := run(entries.String()+tail, "batch/x"); err != nil {
		t.Fatal("max members", err)
	}
	refuse(entries.String()+file("entry-extra", "")+tail, "batch/x", al.Limit)
	refuse(good+file(strings.Repeat("a", zipMaxName+1), "")+tail, "batch/x", al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, e := cpioNewcReadText(ctx, cpioTestWire(good+tail), "batch/x"); out != nil || !al.Is(e, al.Canceled) {
		t.Fatal("expected cancellation", e)
	}
}
