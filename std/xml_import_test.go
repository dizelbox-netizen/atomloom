package std_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestXMLImportRecordsExactAndStrict(t *testing.T) {
	compiler := al.Compiler{Atoms: std.Registry().Snapshot()}
	metadata := al.Inputs{"root": "items", "row": "item", "columns": []any{"id", "active", "label"},
		"schema": al.Inputs{"id": "int64", "active": "bool", "label": "string"}}
	call := func(operation, key string, value any) (any, error) {
		data := al.Inputs{}
		for k, v := range metadata {
			data[k] = v
		}
		data[key] = value
		return compiler.Invoke(t.Context(), operation+"@1.0.0", data, al.Limits{})
	}
	const first = "<item><id>-9223372036854775808</id><active>false</active><label> Север &amp; &lt;б&gt;&#xD;&#xA; </label></item>"
	const second = "<item><id>9223372036854775807</id><active>true</active><label></label></item>"
	hand := " <items>\n" + first + "\n" + second + "</items>\t"
	golden := []any{
		al.Inputs{"id": int64(math.MinInt64), "active": false, "label": " Север & <б>\r\n "},
		al.Inputs{"id": int64(math.MaxInt64), "active": true, "label": ""},
	}
	if actual, e := call("xml.import_records", "text", hand); e != nil || !reflect.DeepEqual(actual, golden) {
		t.Fatalf("wrong handwritten inverse: %#v %v", actual, e)
	}
	export, e := call("xml.export_records", "rows", golden)
	if e != nil {
		t.Fatal(e)
	}
	if actual, e := call("xml.import_records", "text", export); e != nil || !reflect.DeepEqual(actual, golden) {
		t.Fatalf("wrong roundtrip: %#v %v", actual, e)
	}
	if got, e := call("xml.import_records", "text", "<items/>"); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	for _, invalid := range []string{
		strings.Replace(hand, second, "<item><active>true</active><id>1</id><label/></item>", 1),
		strings.Replace(hand, second, "<item><id>-0</id><active>true</active><label/></item>", 1),
		strings.Replace(hand, second, "<item><id>1</id><active>True</active><label/></item>", 1),
		strings.Replace(hand, second, "<item><id>1</id><active>true</active></item>", 1),
		strings.Replace(hand, second, "<item><id>1</id><active>true</active><label><b>bold</b></label></item>", 1),
	} {
		if got, e := call("xml.import_records", "text", invalid); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("wrong malformed response: %#v %v", got, e)
		}
	}
	large := "<items>" + strings.Repeat(second, 1025) + "</items>"
	if got, e := call("xml.import_records", "text", large); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
}
