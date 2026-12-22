package kirovhouses

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

var sampleCard = `<html><head><meta property="og:url" content="https://ru.m2bomber.com` + bootstrapCard + `">
<meta property="og:title" content="Дом, синтетический пример"><meta property="place:location:latitude" content="58.720001"><meta property="place:location:longitude" content="49.500001"></head>
<body><address class="fullcard-address">Кировская область, вымышленный адрес</address><span id="fullPriceValueHolder">1 234 000 ₽</span><div class="fullcard-desc"><p>Вымышленное описание</p></div>
<a href="/storage/obj/` + strings.Split(bootstrapCard, "/")[2] + `/image-by-hash/fixture" data-fancybox="gallery">photo</a>
<a href="https://example.test/no" data-fancybox="gallery">wrong host</a></body></html>`
const sampleIndex = `<h1>Продажа домов - Юрьянский район</h1><div class="search-results-block">
<a class="item-card-long-title" href="` + bootstrapCard + `">Дом, синтетический пример</a>
<a class="item-card-long-title" href="/obj/9000000003/view/house-sell/fixture-district/fixture-land">Продается участок</a></div>`

func TestKirovFormulaRunsEndToEndWithoutExternalRequests(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "kirov.json")
	content := sampleCard
	calls := 0
	provider := func(ctx context.Context) (al.Inputs, error) {
		return collect(ctx, func(_ context.Context, path string) ([]byte, error) {
			calls++
			if path == district {
				return []byte(sampleIndex), nil
			}
			if path == bootstrapCard {
				return []byte(content), nil
			}
			t.Fatalf("unexpected fetch %s", path)
			return nil, nil
		}, func(context.Context) error { return nil })
	}
	out, e := refresh(ctx, file, nil, provider)
	if e != nil {
		t.Fatal(e)
	}
	if calls != 2 || len(out["listings"].([]any)) != 1 || len(out["changes"].([]any)) != 1 {
		t.Fatal(out, calls)
	}
	row := out["listings"].([]any)[0].(al.Inputs)
	if row["price_rub"] != int64(1234000) || len(row["photos"].([]any)) != 1 {
		t.Fatal(row)
	}
	content = strings.ReplaceAll(content, "1 234 000", "1 134 000")
	edited := "# Studio test\n" + strings.Join(slices.DeleteFunc(strings.Split(Formula(), "\n"), func(line string) bool {
		return strings.HasPrefix(line, "let groups ") || strings.HasPrefix(line, "output groups ")
	}), "\n")
	if contract, err := CheckFormula(edited); err != nil || contract.Hash == "" {
		t.Fatal(contract, err)
	}
	out, e = refreshSource(ctx, file, edited, nil, provider)
	if _, ok := out["groups"]; ok {
		t.Fatal("editor source was ignored")
	}
	if e != nil || len(out["changes"].([]any)) != 1 {
		t.Fatal(out, e)
	}
	next := out["changes"].([]any)[0].(al.Inputs)
	h := out["price_history"].(al.Inputs)["m2bomber:"+strings.Split(bootstrapCard, "/")[2]].([]any)
	if len(h) != 2 || h[0].(al.Inputs)["price_rub"] != int64(1234000) || h[1].(al.Inputs)["price_rub"] != int64(1134000) {
		t.Fatal(h)
	}
	if next["before"].(al.Inputs)["price_rub"] != int64(1234000) || next["after"].(al.Inputs)["price_rub"] != int64(1134000) {
		t.Fatal(next)
	}
	content = strings.ReplaceAll(content, "58.720001", "57.000000")
	out, e = refresh(ctx, file, nil, provider)
	if e != nil || len(out["listings"].([]any)) != 1 || len(out["changes"].([]any)) != 0 {
		t.Fatal(out, e)
	}
	if len(out["price_history"].(al.Inputs)["m2bomber:"+strings.Split(bootstrapCard, "/")[2]].([]any)) != 2 {
		t.Fatal("missing card changed price history")
	}
	before, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	bad := strings.Replace(Formula(), `key = "id"`, `key = "title"`, 1)
	beforeCalls := calls
	if _, err := refreshSource(ctx, file, bad, nil, provider); al.CodeOf(err) != al.Denied || calls != beforeCalls {
		t.Fatal("changed registry key reached the provider", err)
	}
	content = "<h1>Please verify you are human</h1>"
	if _, e = refresh(ctx, file, nil, provider); e == nil {
		t.Fatal("challenge page accepted")
	}
	if after, e := os.ReadFile(file); e != nil || !bytes.Equal(before, after) {
		t.Fatal(e)
	}
}

// Local research capture from the real provider, used only to verify the HTML
// parser. No raw page ships with the source tree, no HTTP is performed in tests.
func TestKirovExistingPublicPageMarkup(t *testing.T) {
	dir := os.Getenv("KIROV_PUBLIC_MARKUP")
	if dir == "" {
		t.Skip("no local documentation capture")
	}
	index, e := os.ReadFile(filepath.Join(dir, "district.html"))
	if e != nil {
		t.Fatal(e)
	}
	card, e := os.ReadFile(filepath.Join(dir, "card.html"))
	if e != nil {
		t.Fatal(e)
	}
	paths, next, e := parseSearch(index)
	if e != nil || len(paths) == 0 || next == "" {
		t.Fatal(len(paths), next, e)
	}
	row, e := parseCard(bootstrapCard, card)
	if e != nil || row == nil || row["price_rub"] != int64(4500000) || len(row["photos"].([]any)) == 0 {
		t.Fatal(row, e)
	}
	t.Logf("real captured markup: %d house links on first district page, one in-polygon card validated with price and %d photo links", len(paths), len(row["photos"].([]any)))
}

func TestKirovCoreCompositionRunsOnStockAtomsWithoutAProvider(t *testing.T) {
	source := strings.Join(slices.DeleteFunc(strings.Split(Formula(), "\n"), func(line string) bool {
		return strings.HasPrefix(line, "let groups ") || strings.HasPrefix(line, "output groups ")
	}), "\n")
	doc, e := textdsl.Parse([]byte(source))
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(std.Registry().Snapshot(), doc)
	if e != nil {
		t.Fatal(e)
	}
	polygon := []any{}
	for _, coord := range contour {
		polygon = append(polygon, al.Inputs{"lon_e6": coord[0], "lat_e6": coord[1]})
	}
	row := func(id string, x, price int64) al.Inputs {
		return al.Inputs{"id": id, "lon_e6": x, "lat_e6": int64(58730000), "price_rub": price}
	}
	old, newPrice, missing, outside := row("A", 49500000, 100), row("A", 49500000, 90), row("B", 49500000, 200), row("C", 49200000, 300)
	out, e := p.Execute(context.Background(), al.Inputs{"previous": []any{missing, old}, "candidates": []any{newPrice, outside}, "polygon": polygon}, al.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	result := out["listings"].([]any)
	changes := out["changes"].([]any)
	if len(result) != 2 || len(changes) != 1 || result[0].(al.Inputs)["price_rub"] != int64(90) ||
		result[1].(al.Inputs)["id"] != "B" || len(out["observed"].([]any)) != 1 {
		t.Fatal(out)
	}
}

func TestExplicitComparisonMatchesOriginalAlgorithm(t *testing.T) {
	// Use the exact comparison declarations served by the editor, not a test copy.
	_, comparison, ok := strings.Cut(Formula(), "let aligned =")
	if !ok {
		t.Fatal("missing explicit comparison")
	}
	comparison, _, ok = strings.Cut(comparison, "# Необязательное")
	if !ok {
		t.Fatal("missing comparison boundary")
	}
	source := "loom 1;\nformula compare;\ninput listings: records;\ninput unique_previous: records;\n" +
		"let aligned =" + comparison + "output changes = $steps.changes;\n"
	source = strings.ReplaceAll(strings.ReplaceAll(source, "$steps.listings", "$inputs.listings"), "$steps.unique_previous", "$inputs.unique_previous")
	doc, e := textdsl.Parse([]byte(source))
	if e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	plan, e := c.Compile(doc)
	if e != nil {
		t.Fatal(e)
	}
	row := func(id string, v int64) any {
		return al.Inputs{"id": id, "data": al.Inputs{"values": []any{v, nil, true}}}
	}
	for mask := 0; mask < 625; mask++ {
		n := mask
		before, after := []any{}, []any{}
		for _, id := range []string{"D", "C", "A", "B"} {
			state := n % 5
			n /= 5
			if state == 1 || state == 3 || state == 4 {
				before = append(before, row(id, 1))
			}
			if state == 2 || state == 3 {
				after = append(after, row(id, 1))
			}
			if state == 4 {
				after = append(after, row(id, 2))
			}
		}
		slices.Reverse(after) // source order and deletion order are intentionally different
		want, err := c.Invoke(context.Background(), "records.snapshot_diff@1.0.0", al.Inputs{"before": before, "after": after, "key": "id"}, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := plan.Execute(context.Background(), al.Inputs{"listings": after, "unique_previous": before}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got["changes"], want) {
			t.Fatal(mask, got, want, err)
		}
	}
}
