package studio

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
)

type operationInfo struct {
	summary, file string
	domain        bool
}

var studioOperationInfo = map[string]operationInfo{
	"records.align_left_by@1.0.0":       {"Для каждой строки первого списка подставляет совпавшую по ключу из второго, а если её нет, подставляет null. Строки не сравнивает.", "std/records_align.go · alignRecordsLeft", false},
	"records.where_fields_differ@1.0.0": {"Оставляет строку только если значения двух выбранных полей различаются. Не ищет пары по ключу.", "std/records_align.go · recordsWhereFieldsDiffer", false},
	"records.difference_by@1.0.0":       {"Оставляет строки, ключей которых нет во втором списке. Содержимое совпавших записей не сравнивает.", "std/std.go · difference", false},

	"geo.filter_polygon_e6@1.0.0":                {"Оставляет строки, чья точка внутри контура или на его границе. Не ищет адреса и не обращается к сайтам.", "std/property_houses.go · filterPolygonE6", false},
	"records.unique_by@1.0.0":                    {"Оставляет одну строку на ключ; параметр policy задаёт первую, последнюю или ошибку при повторе.", "std/std.go · unique", false},
	"records.concat@1.0.0":                       {"Приписывает второй список в конец первого. Ничего не сверяет и не удаляет.", "std/data.go · records.concat", false},
	"records.sort_by@1.0.0":                      {"Сортирует строки по одному полю. Строки с одинаковым ключом сохраняют прежний порядок.", "std/std.go · sortBy", false},
	"records.snapshot_diff@1.0.0":                {"Сопоставляет записи по ключу и выдаёт пары «до / после» для добавленных, изменённых и удалённых записей. Это один программный алгоритм, а не вложенная .loom-формула.", "std/snapshot_diff.go · snapshotDiff", false},
	"records.snapshot_field_changes@1.0.0":       {"Показывает старое и новое значение каждого выбранного поля у совпавших записей. Различает null и отсутствие поля; не решает, была ли запись продана или удалена.", "std/snapshot_field_changes.go · snapshotFieldChanges", false},
	"chart.svg_bar_int@1.0.0":                    {"Строит SVG-текст из точных целых чисел. Сохраняет порядок строк; подписи остаются текстом.", "std/chart_svg_bar.go · svgBarInt", false},
	"sql.sqlite_schema_projection@1.0.0":         {"Упорядочивает переданные метаданные столбцов и задаёт ключи для сравнения. К базе не подключается и SQL не выполняет.", "std/sqlite_schema_projection.go · sqliteSchemaProjection", false},
	"chart.bar_layout_int@1.0.0":                 {"Готовит координаты столбцов и точные десятичные подписи для диаграммы Studio.", "std/chart_svg_bar.go · svgBarLayoutInt", false},
	"epub.spine_members@1.0.0":                   {"Читает порядок глав из переданных XML-описаний EPUB. Не открывает файлы и не отображает XHTML.", "webdata/epub_spine.go · epubSpineMembers", false},
	"records.join_known_asof_keyed@1.0.0":        {"По ключу выбирает самое свежее наблюдение, уже доступное к моменту решения. Возраст отсчитывает от наблюдения, а не от публикации. Если подходящей записи нет, правая часть пары — null.", "std/records_known_asof.go · joinRecordsKnownAsOf", false},
	"records.audit_source_agreement@1.0.0":       {"Сравнивает известные значения одного поля у указанных источников. Различает null, отсутствие поля и отсутствие записи; совпадение не доказывает точность.", "std/records_source_agreement.go · auditSourceAgreement", false},
	"metrics.linear_fit_int@1.0.0":               {"Подбирает прямую методом наименьших квадратов. Возвращает наклон и свободный член точными дробями. Если все значения x одинаковы, результата нет.", "std/bivariate_int.go · bivariateIntFit", false},
	"metrics.counter_intervals_int@1.0.0":        {"Сопоставляет последовательные показания одного счётчика по поколению и допустимому интервалу. Различает первое наблюдение, сброс, пропуск и точный прирост (включая ноль). До 1024 записей и 128 рядов; не угадывает расход.", "std/metrics_counter_intervals.go · counterIntervals", false},
	"graph.required_path_nodes@1.0.0":            {"Показывает внутренние вершины, которые встречаются на каждом пути от начала до цели. До 128 вершин и 1024 рёбер; не учитывает длительности и не доказывает критичность в реальном исполнении.", "std/graph_required_path_nodes.go · graphRequiredPathNodes", false},
	"image.png_alpha_bounds@1.0.0":               {"Находит точный прямоугольник пикселей PNG с альфа-каналом не ниже заданного порога 1–65535. Если таких пикселей нет, found=false и нулевой прямоугольник.", "std/png_alpha_pad.go · pngAlphaBounds", false},
	"image.pad_png_transparent@1.0.0":            {"Добавляет прозрачные поля PNG в пикселях без изменения масштаба; сохраняет декодированные прямые RGBA16 значения, новый фон полностью прозрачен.", "std/png_alpha_pad.go · padPNGTransparent", false},
	"archive.zip_create_bytes@1.0.0":             {"Создаёт детерминированный ZIP из явно заданных файлов с каноническим Base64. Проверяет имена, размеры и коллизии; без записи на диск.", "std/archive_zip_create.go · createZIPEntries", false},
	"archive.zip_read_bytes@1.0.0":               {"Возвращает точные байты одного выбранного файла ZIP в Base64. Проверяет размер и CRC выбранного файла, в том числе нулевой CRC; не извлекает файлы на диск.", "std/archive_zip.go · zipReadMember", false},
	"time.decode_elapsed_duration@1.0.0":         {"Читает строго заданную длительность P…DT…H…M…S. Возвращает секунды int64 и наносекунды без округления; сутки всегда 86400 секунд, без календарных месяцев или лет.", "std/time_elapsed_duration.go · decodeElapsedDuration", false},
	"encoding.windows1251_decode@1.0.0":          {"Декодирует явные байты Windows-1251 из канонического Base64 в UTF-8. До 256 КиБ исходных байтов; неопределённый 0x98 отклоняется, без подстановки или угадывания кодировки.", "std/windows1251_decode.go · decodeWindows1251Text", false},
	"worksheet.encode_xlsx_typed@1.0.0":          {"Создаёт XLSX с явно заданными типами столбцов: строка, целое число, логическое значение. Числа до 15 десятичных цифр, null пропускается, текст не превращается в формулу.", "std/xlsx_typed.go · encodeXLSXTyped", false},
	"graph.shortest_path_hops@1.0.0":             {"Ищет путь с наименьшим числом рёбер; при равенстве выбирает первый полный список ID в лексикографическом порядке. До 4096 вершин и 16384 рёбер; длительности не являются весами.", "std/graph_shortest_path.go · graphShortestPathHops", false},
	"records.match_ordered_quantities_int@1.0.0": {"Сопоставляет количества по точному ключу, учитывая порядок входных строк. Возвращает совпадения с ID обеих сторон и ненулевые остатки; до 128 строк на сторону. Не резервирует товары.", "std/records_ordered_quantity_match.go · matchOrderedQuantities", false},
	"time.split_intervals_by_grid_int@1.0.0":     {"Делит переданные интервалы по сетке с заданными началом и шириной. Сохраняет исходный ID, границы и длительность каждого фрагмента. Перекрытия не объединяет; до 128 интервалов и 2048 фрагментов.", "std/time_interval_grid_split.go · splitIntervalsByGrid", false},
	"metrics.theil_sen_slope_int@1.0.0":          {"Возвращает точную медиану наклонов между всеми парами точек. Принимает от 2 до 128 точек с разными x. Не определяет, какое измерение ошибочно.", "std/bivariate_theil_sen.go · theilSenSlope", false},
	"image.jpeg_oriented_png@1.0.0":              {"Преобразует поддерживаемый JPEG в PNG без масштабирования, учитывая ориентацию EXIF. Не проверяет происхождение снимка.", "std/jpeg_oriented_png.go · jpegOrientedPNG", false},
	"kirov.group_addresses@1.0.0":                {"Предлагает пару только для однозначного совпадения улицы и номера дома с близкими координатами из разных каталогов. Не удаляет записи. Правило пока реализовано в Go, а не разложено в .loom.", "examples/kirov-houses/groups.go · combineGroups", true},
}

// formulaDetails derives argument expressions from the exact checked program.
// JSON literals remain opaque text, preserving int64 and nested values exactly.
func formulaDetails(canonical []byte, source string, graph graphView) (al.Inputs, error) {
	type argument struct {
		Ref   string          `json:"ref"`
		Value json.RawMessage `json:"value"`
	}
	var layout struct {
		Steps []struct {
			ID   string              `json:"id"`
			With map[string]argument `json:"with"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(canonical, &layout); err != nil {
		return nil, err
	}
	arguments := al.Inputs{}
	for _, step := range layout.Steps {
		ports := al.Inputs{}
		for _, binding := range graph.PortBindings[step.ID] {
			expr, ok := step.With[binding.Port]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			value := expr.Ref
			if value != "" {
				value = "$" + value
			} else {
				value = string(expr.Value)
			}
			if value == "" {
				return nil, al.Reject(al.Invalid)
			}
			ports[binding.Port] = al.Inputs{"kind": binding.Kind, "expression": value}
		}
		arguments[step.ID] = ports
	}
	profile, e := kirov.WorkflowDataShapes(source)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"source": source, "arguments": arguments, "data_profile": profile}, nil
}
