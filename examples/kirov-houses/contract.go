package kirovhouses

import al "github.com/dizelbox-netizen/atomloom"

func polygonInput() []any {
	out := make([]any, 0, len(contour))
	for _, p := range contour {
		out = append(out, al.Inputs{"lon_e6": p[0], "lat_e6": p[1]})
	}
	return out
}

// DataShapes describes the normalized adapter profile, not inferred native types.
// It never reads a saved registry, calls a connector, or runs the formula.
func DataShapes() al.Inputs { return dataShapes(documentSpecs()) }

// WorkflowDataShapes returns the exact definitions approved for the supplied document.
func WorkflowDataShapes(source string) (al.Inputs, error) {
	_, specs, e := workflowParts(source)
	if e != nil {
		return nil, e
	}
	return dataShapes(specs), nil
}

func dataShapes(specs []sourceDoc) al.Inputs {
	return al.Inputs{
		"polygon":     polygonInput(),
		"acquisition": describeAcquisition(specs),
		"site_scopes": []any{
			al.Inputs{"title": "M2bomber · продажа домов в Юрьянском районе", "start_url": origin + district,
				"pagination": "Только link[rel=next] на следующую страницу по тому же пути, ?page=N; не более 4 страниц.",
				"card_cap":   int64(cardCap), "bootstrap_url": origin + bootstrapCard,
				"media_origin": origin, "media_path": "/storage/obj/<id>/image-by-hash/"},
			al.Inputs{"title": "МирКвартир · дома в Юрьянском районе", "start_url": mirOrigin + mirIndex,
				"pagination": "Ссылка на следующий URL того же каталога с ?p=N; не более 4 страниц.",
				"card_cap":   int64(mirCardCap), "media_origin": mirPhoto, "media_path": "/custom/"},
		},
		"input_notes": al.Inputs{
			"candidates": "Карточки обеих площадок до геофильтра. Четыре исполняемые подформулы источников приведены выше. Они приводят карточки к типу Listing.",
			"previous":   "Карточки Listing из последнего локального реестра. При первом запуске [].",
			"polygon":    "Границы в микроградусах. lon_e6 — долгота, lat_e6 — широта.",
			"timestamp":  "Время снимка в миллисекундах Unix; при ручном запуске подставляет Studio.",
		},
		"output_notes": al.Inputs{
			"listings":    "Listing[]; объединённый реестр, отсортированный по id.",
			"observed":    "Listing[]; карточки текущего запуска внутри указанного контура.",
			"document":    "Готовый документ реестра с наблюдениями, изменениями и историей.",
			"publication": "Подтверждение сохранения, а не просто окончания вычислений.",
			"changes":     "Change[]; запись до и после. null означает отсутствие соответствующей записи.",
			"groups":      "Pair[]; возможные совпадения. Поле отсутствует, если правило группировки убрано.",
		},
		"record_types": al.Inputs{
			"DocumentSteps": al.Inputs{"catalog_fetched": "int64", "catalog_parsed": "int64", "card_fetched": "int64", "card_parsed": "int64"},
			"Listing": al.Inputs{"id": "string — площадка:ID", "source": "m2bomber | mirkvartir", "url": "string — ссылка на объявление",
				"title": "string", "address": "string", "description": "string", "price_rub": "int64 — рубли",
				"lon_e6": "int64 — долгота", "lat_e6": "int64 — широта", "photos": "string[] — ссылки, не файлы", "status": "observed"},
			"Point":  al.Inputs{"lon_e6": "int64", "lat_e6": "int64"},
			"Change": al.Inputs{"id": "string", "before": "Listing | null", "after": "Listing | null"},
			"Pair":   al.Inputs{"first": "string — id карточки", "second": "string — id другой карточки"},
		},
		"host_notes": al.Inputs{
			"до формулы":    "Обход страниц описан оператором iterate, очередь карточек — map, запуск площадок — parallel. Оболочка ограничивает доступ и передаёт фактические метрики.",
			"после формулы": "Подготовка снимка и истории, затем state.replace_bound_json с фиксированным файлом, описаны в отдельных разделах .loom. Метрики источников подаёт оболочка.",
		},
		"saved_fields": al.Inputs{
			"listings": "Listing[]", "changes": "Change[]", "groups": "Pair[] — если включена группировка",
			"scope": "string — идентификатор контура", "saved_at": "int64 — Unix-время в миллисекундах",
			"observation":                  "{rows: Listing[], cards_checked: int64, card_errors: int64, coverage_limited: bool, sources: object}",
			"observation.sources.<source>": "{status: read, in_polygon: int64, cards_checked: int64, limited: bool, document_steps?: DocumentSteps} | {status: unavailable, code: string}",
			"price_history":                "{[listing_id]: [{at: int64 — мс Unix, price_rub: int64}]}",
		},
	}
}
