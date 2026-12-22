package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestFeedRecords(t *testing.T) {
	r := new(al.Registry)
	if e := registerRecordFeeds(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(name string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), name+"@1.0.0", in, al.Limits{})
	}
	decode := func(payload string) (any, error) {
		return invoke("jsonfeed.decode", al.Inputs{"source": "news", "text": payload})
	}
	prefix := "{\"version\":\"https://jsonfeed.org/version/1.1\",\"items\":["
	a, e := decode(prefix + "{\"id\":\"1\",\"title\":\"Old\",\"content_html\":\"<img>\",\"date_published\":\"2026-01-01T12:30:00.25+02:00\"}]}")
	if e != nil {
		t.Fatal(e)
	}
	old := a.([]any)[0].(al.Inputs)
	if old["published"] != "2026-01-01T10:30:00.25Z" || old["text"] != "" {
		t.Fatal(old)
	}
	b, e := decode(prefix + "{\"id\":\"1\",\"title\":\"New\",\"content_text\":\"Hello\",\"url\":\"https://example.invalid/a\"},{\"id\":\"2\"}]}")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = invoke("feed.merge_identity", al.Inputs{"first": a, "second": b}); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	same, e := invoke("feed.merge_identity", al.Inputs{"first": a, "second": a})
	if e != nil || !reflect.DeepEqual(same, a) {
		t.Fatal(same, e)
	}
	diff, e := invoke("feed.changed_content", al.Inputs{"before": a, "after": b})
	if e != nil {
		t.Fatal(e)
	}
	d := diff.([]any)
	if len(d) != 1 || !reflect.DeepEqual(d[0].(al.Inputs)["fields"], []any{"published", "text", "title", "url"}) {
		t.Fatal(d)
	}
	if _, e = invoke("feed.changed_content", al.Inputs{"before": append(a.([]any), old), "after": b}); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	for _, raw := range []string{
		prefix + "{\"id\":\"1\",\"url\":\"/relative\"}]}",
		prefix + "{\"id\":\"1\",\"date_published\":\"2026-01-01\"}]}",
		prefix + "{\"id\":\"1\",\"id\":\"2\"}]}",
	} {
		if _, e := decode(raw); e == nil {
			t.Fatal("unexpectedly accepted", raw)
		}
	}
}

func TestFeedChangeOutputBudget(t *testing.T) {
	before, after := []any{}, []any{}
	for i := byte(0); i < 8; i++ {
		identity := string(rune(65 + i))
		before = append(before, al.Inputs{"source": "news", "id": identity, "title": "before", "published": "", "url": "", "text": strings.Repeat("a", 60000)})
		after = append(after, al.Inputs{"source": "news", "id": identity, "title": "after", "published": "", "url": "", "text": strings.Repeat("b", 60000)})
	}
	if _, e := feedRecordChanged(al.Inputs{"before": before, "after": after}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
