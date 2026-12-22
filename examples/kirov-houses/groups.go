package kirovhouses

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	al "github.com/dizelbox-netizen/atomloom"
)

var houseNumber = regexp.MustCompile(`^(?:(?:дом|д)\s*\.?\s*)?([0-9]{1,5}[а-яa-z]?(?:[/-][0-9]{1,4}[а-яa-z]?)?)$`)

// joinAddress returns a street and house key only when both are explicit.
func joinAddress(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "ё", "е")
	p := strings.Split(s, ",")
	if len(p) < 2 {
		return ""
	}
	number := houseNumber.FindStringSubmatch(strings.TrimSpace(p[len(p)-1]))
	if len(number) != 2 {
		return ""
	}
	street := strings.FieldsFunc(strings.TrimSpace(p[len(p)-2]), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r))
	})
	if len(street) == 0 {
		return ""
	}
	pre, post := street[0], street[len(street)-1]
	if pre == "ул" || pre == "улица" {
		street = street[1:]
	} else if post == "ул" || post == "улица" {
		street = street[:len(street)-1]
	}
	if len(street) == 0 {
		return ""
	}
	for _, w := range street {
		switch w {
		case "область", "район", "округ", "поселок", "деревня", "снт", "сдт":
			return ""
		}
	}
	return strings.Join(street, " ") + "#" + number[1]
}

func absolute(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func combineGroups(rows []any) []any {
	type hint struct {
		id, source string
		x, y       int64
	}
	index := map[string][]hint{}
	for _, r := range rows {
		row := r.(al.Inputs)
		id, _ := row["id"].(string)
		source, _ := row["source"].(string)
		address, _ := row["address"].(string)
		x, a := row["lon_e6"].(int64)
		y, b := row["lat_e6"].(int64)
		if id == "" || (source != "m2bomber" && source != "mirkvartir") || !a || !b || !insideKirov(x, y) {
			continue
		}
		k := joinAddress(address)
		if k == "" {
			continue
		}
		index[k] = append(index[k], hint{id, source, x, y})
	}
	out := []any{}
	for _, h := range index {
		// Only one possible card per source. Repeated street/number
		// combinations or multi-unit listings must remain independent.
		if len(h) != 2 || h[0].id == h[1].id || h[0].source == h[1].source ||
			absolute(h[0].x-h[1].x) > 80 || absolute(h[0].y-h[1].y) > 80 {
			continue
		}
		a, b := h[0].id, h[1].id
		if a > b {
			a, b = b, a
		}
		out = append(out, al.Inputs{"first": a, "second": b})
	}
	slices.SortFunc(out, func(a, b any) int {
		return strings.Compare(a.(al.Inputs)["first"].(string), b.(al.Inputs)["first"].(string))
	})
	return out
}
