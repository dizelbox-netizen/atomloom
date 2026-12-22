package kirovhouses

// Frozen reference parsers are compiled in tests only, for offline parity.
import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

var pricePattern = regexp.MustCompile(`^([0-9 ]+) ?₽$`)

var m2CardRules = al.Inputs{
	"meta_tag": "meta", "canonical_meta": "og:url", "title_meta": "og:title",
	"lat_meta": "place:location:latitude", "lon_meta": "place:location:longitude",
	"address_tag": "address", "address_class": "fullcard-address", "description_class": "fullcard-desc",
	"price_id": "fullPriceValueHolder", "photo_tag": "a", "photo_attr": "data-fancybox", "photo_attr_value": "gallery",
	"region": "Кировская область", "photo_cap": int64(8), "price_regex": pricePattern.String(),
	"house_words": []any{"дом", "дача", "коттедж", "таунхаус"},
}

func has(n *html.Node, k string) bool {
	for _, w := range strings.Fields(attr(n, "class")) {
		if w == k {
			return true
		}
	}
	return false
}
func houseTitle(s string) bool { return matchesHouseTitle(s, m2CatalogRules["house_words"].([]any)) }
func matchesHouseTitle(s string, words []any) bool {
	for _, v := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if wordAllowed(words, v) {
			return true
		}
	}
	return false
}
func parseSearch(b []byte) ([]string, string, error) { return parseSearchWithRules(b, m2CatalogRules) }
func parseSearchWithRules(b []byte, rules al.Inputs) ([]string, string, error) {
	allowedPath, e := regexp.Compile(rules["allowed_card_path"].(string))
	if e != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	tree, e := html.Parse(strings.NewReader(string(b)))
	if e != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	navTitle, block := false, false
	next := ""
	rows := []string{}
	walk(tree, func(n *html.Node) {
		if n.Data == rules["heading_tag"] && strings.Contains(txt(n), rules["heading_deal"].(string)) && strings.Contains(txt(n), rules["heading_region"].(string)) {
			navTitle = true
		}
		if n.Data == rules["next_tag"] && attr(n, "rel") == rules["next_rel"] {
			next = attr(n, "href")
		}
		if has(n, rules["block_class"].(string)) {
			block = true
			walk(n, func(a *html.Node) {
				p := attr(a, "href")
				if a.Data == rules["link_tag"] && has(a, rules["link_class"].(string)) && allowedPath.MatchString(p) && matchesHouseTitle(txt(a), rules["house_words"].([]any)) {
					rows = append(rows, p)
				}
			})
		}
	})
	if !navTitle || !block {
		return nil, "", al.Reject(al.Invalid)
	}
	return rows, next, nil
}

func parseCard(path string, b []byte) (al.Inputs, error) {
	return parseCardWithRules(path, b, m2CardRules)
}
func parseCardWithRules(path string, b []byte, rules al.Inputs) (al.Inputs, error) {
	id := cardPath.FindStringSubmatch(path)
	if len(id) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	tree, e := html.Parse(strings.NewReader(string(b)))
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	m := map[string]string{}
	var address, summary, price string
	photos := []any{}
	images := map[string]bool{}
	walk(tree, func(n *html.Node) {
		if n.Data == rules["meta_tag"] {
			m[attr(n, "property")] = attr(n, "content")
		}
		if n.Data == rules["address_tag"] && has(n, rules["address_class"].(string)) {
			address = txt(n)
		}
		if has(n, rules["description_class"].(string)) {
			summary = txt(n)
		}
		if attr(n, "id") == rules["price_id"] {
			price = txt(n)
		}
		if n.Data == rules["photo_tag"] && attr(n, rules["photo_attr"].(string)) == rules["photo_attr_value"] && int64(len(photos)) < rules["photo_cap"].(int64) {
			p := attr(n, "href")
			if !images[p] && strings.HasPrefix(p, "/storage/obj/"+id[1]+"/image-by-hash/") &&
				len(p) < 230 && !strings.ContainsAny(p, "?#%") && !strings.Contains(p, "..") {
				images[p] = true
				photos = append(photos, origin+p)
			}
		}
	})
	if m[rules["canonical_meta"].(string)] != origin+path || !matchesHouseTitle(m[rules["title_meta"].(string)], rules["house_words"].([]any)) || address == "" || !strings.Contains(address, rules["region"].(string)) {
		return nil, al.Reject(al.Invalid)
	}
	lat, a := strconv.ParseFloat(m[rules["lat_meta"].(string)], 64)
	lon, c := strconv.ParseFloat(m[rules["lon_meta"].(string)], 64)
	if a != nil || c != nil || math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return nil, al.Reject(al.Invalid)
	}
	regex, e := regexp.Compile(rules["price_regex"].(string))
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	pieces := regex.FindStringSubmatch(price)
	if len(pieces) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rub, e := strconv.ParseInt(strings.ReplaceAll(pieces[1], " ", ""), 10, 64)
	if e != nil || rub <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	lines := []rune(summary)
	if len(lines) > 500 {
		summary = string(lines[:500])
	}
	return al.Inputs{"id": "m2bomber:" + id[1], "url": origin + path, "source": "m2bomber",
		"title": m[rules["title_meta"].(string)], "address": address, "description": summary, "price_rub": rub,
		"lat_e6": int64(math.Round(lat * 1e6)), "lon_e6": int64(math.Round(lon * 1e6)), "photos": photos, "status": "observed"}, nil
}
