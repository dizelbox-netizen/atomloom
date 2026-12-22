package std_test

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestTableDataIsEscaped(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	out, err := c.Invoke(context.Background(), "render.table_page@1.0.0",
		al.Inputs{"title": "<script>title</script>", "columns": []any{"text"},
			"rows": []any{al.Inputs{"text": "<img src=x onerror=alert(1)>"}}}, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	s := out.(string)
	if strings.Contains(s, "<script>") || strings.Contains(s, "<img ") || !strings.Contains(s, "&lt;img") {
		t.Fatal(s)
	}
}
