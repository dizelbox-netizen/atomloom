package kirovhouses

import al "github.com/dizelbox-netizen/atomloom"

var m2CatalogRules = al.Inputs{
	"heading_tag": "h1", "heading_deal": "Продажа домов", "heading_region": "Юрьянский район",
	"block_class": "search-results-block", "link_tag": "a", "link_class": "item-card-long-title",
	"next_tag": "link", "next_rel": "next", "allowed_card_path": cardPath.String(),
	"house_words": []any{"дом", "дача", "коттедж", "таунхаус"},
}
var mirCatalogRules = al.Inputs{
	"heading_tag": "h1", "heading_region": "Юрьянском районе", "card_tag": "article", "link_tag": "a",
	"next_param": "p", "allowed_card_path": mirCardPath.String(),
	"locality_words": []any{"мурыгино", "гирсово", "пагинка", "искра", "сосновый бор", "боярки", "мурыгинское"},
}
var mirCardRules = al.Inputs{
	"script_tag": "script", "script_type": "application/ld+json", "product_type": "Product",
	"title_prefixes": []any{"продажа дома", "продажа дачи", "продажа коттеджа"},
	"availability":   []any{"https://schema.org/InStock", "http://schema.org/InStock"},
	"currency":       "RUB", "region": "Кировская область", "photo_host": "media.mirkvartir.me", "photo_prefix": "/custom/", "photo_cap": int64(8),
	"fields": al.Inputs{
		"type": "@type", "title": "name", "description": "description", "photos": "image",
		"price": "offers.price", "currency": "offers.priceCurrency", "url": "offers.url", "availability": "offers.availability",
		"region": "offers.availableAtOrFrom.address.addressRegion", "street": "offers.availableAtOrFrom.address.streetAddress",
		"latitude": "offers.availableAtOrFrom.geo.latitude", "longitude": "offers.availableAtOrFrom.geo.longitude",
	},
}

func wordAllowed(tokens []any, value string) bool {
	for _, token := range tokens {
		if token == value {
			return true
		}
	}
	return false
}
