//go:build !atomloom_experimental_minimal_managed_gallery && !atomloom_experimental_no_legacy_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	kirovformula "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioGalleryUsesExactNativeFixtures(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 2)}
	page := httptest.NewRecorder()
	wb.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil))
	raw := page.Body.String()
	const open = `<script id="embedded-example-data" type="application/json">`
	_, payload, ok := strings.Cut(raw, open)
	body, _, closed := strings.Cut(payload, "</script>")
	var entries map[string]galleryExample
	if page.Code != 200 || !ok || !closed || strings.Contains(raw, galleryMarker) ||
		strings.Contains(page.Header().Get("Content-Security-Policy"), "unsafe-inline") ||
		json.Unmarshal([]byte(body), &entries) != nil || len(entries) != len(galleryExamples()) {
		t.Fatal("inert example envelope missing or invalid")
	}
	for _, tc := range []struct {
		id, label string
		bundle    bool
	}{
		{"xml-attribute-alignment", "Извлечь статусы из XML", false},
		{"full-inventory-reconcile", "Сверить складские остатки", false},
		{"capacity-grid", "Подобрать мощность без дефицита", true},
		{"source-coverage", "Проверить дубли по источникам", false},
		{"column-text-audit", "Проверить качество текста в столбцах", false},
		{"png-contact-sheet", "Собрать сетку из PNG", false},
		{"png-pixel-regression", "Сравнить два PNG по пикселям", false},
		{"png-preparation", "Повернуть, обрезать и вписать PNG", false},
		{"png-pixel-crop", "Обрезать PNG по координатам", false},
		{"raster-pixel-resize", "Уменьшить PNG и проверить размер", false},
		{"normalized-source-reconcile", "Сверить статусы из двух выгрузок", false},
		{"typed-column-aliases", "Сопоставить коды без преобразования типов", false},
		{"nested-record-projection", "Извлечь и проверить вложенные поля", false},
		{"explicit-decimal-import", "Прочитать десятичное число без округления", false},
		{"declared-api-field-diff", "Сравнить поля контракта API", false},
		{"grouped-export-fill", "Заполнить пропуски внутри групп", false},
		{"pure-scan", "Показать остаток после каждой операции", true},
		{"pure-fold", "Посчитать остаток по журналу операций", true},
		{"text-filter", "Отфильтровать записи по правилу", true},
		{"kirov-observation-reconcile", "Сверить наблюдения о домах внутри полигона", true},
		{"kirov-two-card-replay", "Сопоставить две учебные HTML-карточки домов", true},
		{"kirov-saved-card-batch", "Сверить пакет сохранённых карточек", true},
		{"kirov-card-replay", "Разобрать учебную карточку дома из HTML", false},
		{"zip-text-bundle", "Собрать ZIP из текстовых записей", false},
		{"if-branch-report", "Увидеть выполненную ветвь IF", false},
		{"calendar-utc-overlaps", "Найти пересечения событий в UTC", true},
		{"geojson-point-collection-filter", "Отобрать точки из двух файлов GeoJSON", false},
		{"geojson-polygon-filter", "Отобрать записи по полигону GeoJSON", false},
		{"ini-snapshot-summary", "Сравнить два локальных снимка INI", false},
		{"locked-mcp-studio", "Проверить превышение мощности", false},
		{"mail-multipart-inventory", "Проверить состав сохранённого письма", false},
		{"local-syslog-summary", "Подсчитать записи локального журнала", false},
		{"bea-release-vintages", "Проверить исторические оценки ВВП", false},
		{"catalog-tag-overlap", "Сравнить совпадение тегов каталога", false},
		{"prometheus-snapshot-diff", "Сверить два сохранённых снимка метрик", true},
		{"recurring-maintenance-assignment", "Распределить работы по датам с учётом праздников", false},
		{"maintenance-cost-assignment", "Распределить работы с минимальной стоимостью", false},
		{"maintenance-slot-assignment", "Распределить работы по доступным окнам", false},
		{"parcel-invoice-audit", "Сверить счёт за посылку", false},
		{"docx-paragraph-revisions", "Сравнить абзацы двух DOCX", true},
		{"direct-odt-paragraphs", "Прочитать простые абзацы ODT", false},
		{"local-chart-layout", "Посмотреть диаграмму изменений из CSV", false},
		{"static-stock-change-chart", "Построить диаграмму изменений из CSV", false},
		{"plain-docx-report", "Собрать текстовый отчёт DOCX", false},
		{"local-eml-report", "Собрать локальный текстовый отчёт EML", false},
		{"warehouse-csv-xlsx", "CSV → отчёт XLSX", true},
		{"text-xlsx-report", "Собрать текстовый отчёт XLSX", false},
		{"pcm16-level-clip", "Найти и вырезать первый громкий участок WAV", true},
		{"mono-pcm16-summary", "Проверить отсчёты моно WAV", false},
		{"local-wav-clip", "Вырезать точный фрагмент WAV", false},
		{"local-search-areas", "Проверить точки по нескольким зонам поиска", false},
		{"historical-archive-impact", "Проверить, что изменилось в историческом архиве", false},
		{"decimal-capacity-wire", "Проверить перегрузку без округления чисел", true},
		{"docx-odt-text-parity", "Проверить текст при переносе DOCX в ODT", false},
		{"direct-docx-paragraphs", "Прочитать простые абзацы DOCX", false},
		{"equipment-hysteresis", "Подтвердить устойчивое изменение показаний", false},
		{"equipment-drift-signal", "Обнаружить накопленный дрейф показаний", false},
		{"release-aware-monitoring", "Сверка версий на момент решения", false},
		{"weighted-telemetry-thresholds", "Сравнить взвешенные показатели по порогам", false},
		{"maintenance-calendar-export", "Скачать повторяющиеся даты работ в ICS", true},
		{"calendar-export", "Скачать локальный календарь в ICS", false},
		{"calendar-snapshot-compare", "Сверить две локальные выгрузки календаря", false},
		{"xlsx-csv-reconcile", "Сверить лист XLSX с учётным CSV", false},
		{"libreoffice-worksheet", "Выбрать лист по имени из XLSX LibreOffice", false},
		{"sparse-worksheet-pivot", "Собрать строки из разреженных ячеек листа", false},
		{"sparse-worksheet", "Прочитать ячейки одного листа из ZIP", false},
		{"typed-xml-import", "Импортировать типизированные записи из XML", false},
		{"typed-xml-export", "Экспортировать записи в XML", false},
		{"utf16-tsv-export", "Скачать TSV в UTF-16", false},
		{"utf16-tsv-import", "Импортировать TSV в UTF-16", false},
		{"observation-history", "Проверить историю наблюдений", false},
		{"local-csv-reconciliation", "Сверить две локальные CSV-выгрузки", false},
		{"snapshot-field-audit", "Найти, какие поля изменились в двух выгрузках", false},
		{"source-agreement-audit", "Сверить значения из нескольких источников", false},
		{"sqlite-schema-audit", "Сверить структуру SQLite по двум снимкам", false},
		{"snapshot-field-summary", "Подсчитать изменения полей в двух выгрузках", false},
		{"state-timeline-compare", "Сравнить фактические и ожидаемые состояния", false},
		{"event-sessions", "Сгруппировать события по паузам", false},
		{"invoice-total", "Посчитать счёт с доставкой", false},
		{"dsv-delimiter-audit", "Проверить разделители табличного файла", false},
		{"merged-html-table", "Разобрать HTML-таблицу с объединёнными ячейками", false},
		{"delimited-table-transfer", "Преобразовать TSV в таблицу с точкой с запятой", false},
	} {
		fixture, inBoot := entries[tc.id]
		_, managed := managedGallery[tc.id]
		label := strings.Contains(raw, tc.label)
		if isLazyGalleryID(tc.id) {
			action := "builtin_example"
			if managed {
				action = "gallery_item_v1"
				if inBoot {
					t.Fatalf("%s leaked managed metadata into the initial page", tc.id)
				}
			} else if !inBoot || !fixture.Lazy || fixture.Formula != "" || fixture.Inputs != "" {
				t.Fatal("detached legacy gallery body leaked into the initial page")
			}
			request, err := json.Marshal(al.Inputs{"action": action, "id": tc.id})
			if err != nil {
				t.Fatal(err)
			}
			call := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(request))
			call.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			wb.ServeHTTP(response, call)
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &fixture) != nil {
				t.Fatalf("%s was not served by the exact lazy route: %d", tc.id, response.Code)
			}
			if managed {
				var reply struct {
					Meta managedGalleryMeta `json:"meta"`
				}
				label = json.Unmarshal(response.Body.Bytes(), &reply) == nil && reply.Meta.Label == tc.label
			}
		}
		if !label || !isTextFormula(fixture.Formula) {
			t.Fatalf("%s was not made available as editable source", tc.id)
		}
		textPlan, bundle, textErr := wb.compilePreviewDocument(fixture.Formula)
		if textErr != nil || bundle != tc.bundle {
			t.Fatalf("%s compiled with unexpected format: %v", tc.id, textErr)
		}
		if tc.id == "event-sessions" {
			nodes := textPlan.Explain().Nodes
			atoms := map[string]string{}
			for _, node := range nodes {
				atoms[node.ID] = node.Atom.Key()
			}
			if len(nodes) != 2 || atoms["sessions"] != "time.session_windows@1.0.0" ||
				atoms["gaps"] != "time.event_gaps@1.0.0" {
				t.Fatalf("event preview did not bind both native atoms: %v", nodes)
			}
		}
		if tc.id == "nested-record-projection" {
			nodes := textPlan.Explain().Nodes
			atoms := map[string]string{}
			for _, node := range nodes {
				atoms[node.ID] = node.Atom.Key()
			}
			if len(nodes) != 2 || atoms["projected"] != "records.project_pointers@1.0.0" ||
				atoms["presence"] != "records.pointer_presence@1.0.0" {
				t.Fatalf("nested record workflow missing native stages: %v", nodes)
			}
		}
		if tc.id == "pure-fold" || tc.id == "pure-scan" {
			op, resultKind := "fold", al.Int
			if tc.id == "pure-scan" {
				op, resultKind = "scan", al.Array
			}
			sections, err := inspectVisualInventory(fixture.Formula, wb.snapshot, false)
			if err != nil || len(sections) != 2 || len(sections[0].Steps) != 1 || len(sections[1].Steps) != 2 {
				t.Fatalf("ordered control does not expose reducer definition: %v, %v", sections, err)
			}
			step := sections[0].Steps[0]
			defs := sections[1]
			if step.Control != op || step.Output != resultKind || len(step.Targets) != 1 ||
				step.Targets[0].Role != "main" || step.Targets[0].Operation != "local.add_row@1.0.0" ||
				step.Targets[0].Inputs["state"] != al.Int || defs.Outputs["total"] != al.Int ||
				defs.Steps[0].Targets[0].Operation != "object.get_int64@1.0.0" ||
				defs.Steps[1].Targets[0].Operation != "integer.add@1.0.0" {
				t.Fatal("incomplete ordered control dependency metadata", sections)
			}
		}
		if tc.id == "source-agreement-audit" {
			nodes := textPlan.Explain().Nodes
			if len(nodes) != 1 || nodes[0].Atom.Key() != "records.audit_source_agreement@1.0.0" ||
				textPlan.RequirePure() != nil || len(textPlan.Capabilities()) != 0 {
				t.Fatal("source agreement gallery must expose the native pure audit")
			}
		}
		if tc.id == "bea-release-vintages" {
			nodes := textPlan.Explain().Nodes
			if len(nodes) != 1 || nodes[0].Atom.Key() != "records.join_known_asof_keyed@1.0.0" ||
				textPlan.RequirePure() != nil || len(textPlan.Capabilities()) != 0 {
				t.Fatal("BEA gallery must expose the native pure point-in-time join")
			}
		}
		if tc.id == "kirov-two-card-replay" {
			assertPureTwoCardBundle(t, fixture, textPlan)
		}
		if tc.id == "recurring-maintenance-assignment" {
			nodes := textPlan.Explain().Nodes
			want := map[string]string{
				"candidates": "civil.recurrence_dates@1.0.0", "eligible": "civil.recurrence_dates@1.0.0",
				"candidate_dates": "records.collect_pointer_strings@1.0.0", "eligible_dates": "records.collect_pointer_strings@1.0.0",
				"preflight": "graph.bipartite_match@1.0.0", "kept": "records.join_semi@1.0.0",
				"blocked": "records.join_anti@1.0.0", "assignment": "graph.bipartite_match@1.0.0",
			}
			if len(nodes) != len(want) || textPlan.RequirePure() != nil || len(textPlan.Capabilities()) != 0 {
				t.Fatal("expected eight pure recurring assignment steps")
			}
			for _, node := range nodes {
				if want[node.ID] != node.Atom.Key() {
					t.Fatal("unexpected recurring assignment step", node.ID, node.Atom.Key())
				}
			}
		}
		if tc.id == "maintenance-cost-assignment" {
			nodes := textPlan.Explain().Nodes
			if len(nodes) != 1 || nodes[0].Atom.Key() != "graph.bipartite_match_min_cost@1.0.0" ||
				textPlan.RequirePure() != nil || len(textPlan.Capabilities()) != 0 {
				t.Fatal("weighted matching example must expose the exact pure native atom")
			}
		}
		if tc.id == "maintenance-slot-assignment" {
			dir := filepath.Join("..", "examples", tc.id)
			authored, sourceErr := os.ReadFile(filepath.Join(dir, "flow.loom"))
			sample, inputErr := os.ReadFile(filepath.Join(dir, "input.json"))
			if sourceErr != nil || inputErr != nil || fixture.Formula != string(authored) || fixture.Inputs != string(sample) {
				t.Fatal("served matching fixture differs from authored bytes", sourceErr, inputErr)
			}
			nodes := textPlan.Explain().Nodes
			if len(nodes) != 1 || nodes[0].Atom.Key() != "graph.bipartite_match@1.0.0" ||
				textPlan.RequirePure() != nil || len(textPlan.Capabilities()) != 0 ||
				!reflect.DeepEqual(textPlan.Inputs(), al.Ports{"jobs": al.Array, "slots": al.Array, "eligibility": al.Records}) ||
				!reflect.DeepEqual(textPlan.Outputs(), al.Ports{"assignment": al.Object}) {
				t.Fatal("matching card does not expose the exact pure graph contracts", nodes)
			}
		}
		if tc.id == "parcel-invoice-audit" {
			want := map[string]string{"volume": "parcel.volumetric_weight_g@1.0.0", "billable": "parcel.billable_weight_g@1.0.0",
				"due": "parcel.incremental_price@1.0.0", "delta": "money.subtract@1.0.0"}
			nodes := textPlan.Explain().Nodes
			if len(nodes) != len(want) || textPlan.RequirePure() != nil || len(textPlan.Capabilities()) != 0 {
				t.Fatal("expected four pure parcel audit steps")
			}
			for _, node := range nodes {
				if want[node.ID] != node.Atom.Key() {
					t.Fatal("unexpected parcel audit step", node.ID, node.Atom.Key())
				}
			}
		}
		var jsonSource []byte
		var e error
		if tc.id == "kirov-card-replay" {
			if err := textPlan.RequirePure(); err != nil || len(textPlan.Capabilities()) != 0 {
				t.Fatalf("detached card replay is not pure: %v", err)
			}
			jsonSource = textPlan.Canonical()
		} else if tc.id == "local-chart-layout" || tc.id == "png-pixel-regression" || tc.id == "sqlite-schema-audit" || tc.id == "snapshot-field-audit" || tc.id == "static-stock-change-chart" || tc.id == "plain-docx-report" || tc.id == "local-eml-report" || tc.id == "text-xlsx-report" || tc.id == "local-wav-clip" || tc.id == "local-search-areas" || tc.id == "historical-archive-impact" || tc.id == "direct-docx-paragraphs" || tc.id == "direct-odt-paragraphs" || tc.id == "docx-odt-text-parity" || tc.id == "recurring-maintenance-assignment" || tc.id == "bea-release-vintages" || tc.id == "typed-xml-import" || tc.id == "if-branch-report" || tc.id == "calendar-export" || tc.id == "weighted-telemetry-thresholds" || tc.id == "local-syslog-summary" || tc.id == "locked-mcp-studio" || tc.id == "calendar-snapshot-compare" || tc.id == lazyReconcileID || tc.id == "libreoffice-worksheet" || tc.id == "sparse-worksheet" || tc.id == "sparse-worksheet-pivot" {
			jsonSource = textPlan.Canonical()
		} else if bundle && tc.id != "text-filter" {
			jsonSource, e = textPlan.PortableJSON()
		} else if tc.id == "parcel-invoice-audit" {
			jsonSource, e = os.ReadFile(filepath.Join("..", "examples", "parcel-billing", "invoice-audit.loom.json"))
		} else {
			jsonSource, e = os.ReadFile(filepath.Join("..", "examples", tc.id, "flow.loom.json"))
		}
		if e != nil {
			t.Fatal(e)
		}
		jsonPlan, _, jsonErr := wb.compilePreviewDocument(string(jsonSource))
		if jsonErr != nil || textPlan.Hash() != jsonPlan.Hash() {
			t.Fatalf("%s plans do not agree: %v, %v", tc.id, textErr, jsonErr)
		}
		data, _ := json.Marshal(al.Inputs{"formula": fixture.Formula, "inputs": fixture.Inputs, "execute": true})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		run := httptest.NewRecorder()
		wb.ServeHTTP(run, req)
		var view struct {
			Outputs string `json:"outputs"`
		}
		if tc.id == "static-stock-change-chart" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil ||
				!reflect.DeepEqual(textPlan.Inputs(), al.Ports{"text": al.String}) ||
				!reflect.DeepEqual(textPlan.Outputs(), al.Ports{"svg": al.String, "rows": al.Int}) {
				t.Fatal("chart preview or typed report contract differs", run.Code)
			}
			v, err := al.Decode([]byte(view.Outputs))
			got, _ := v.(al.Inputs)
			svg, _ := got["svg"].(string)
			if err != nil || len(got) != 2 || got["rows"] != int64(4) ||
				!strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg"`) ||
				!strings.Contains(svg, "&lt;блок&gt; &amp; запас") ||
				!strings.Contains(svg, ">9223372036854775807<") || !strings.Contains(svg, ">-9223372036854775808<") {
				t.Fatal("chart is not the exact plain string report", err)
			}
			continue
		}
		if tc.id == "locked-mcp-studio" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("locked capacity preview failed: HTTP %d", run.Code)
			}
			assertStudioCapacityWorkspace(t, fixture, textPlan, view.Outputs)
			continue
		}
		if tc.id == "libreoffice-worksheet" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("LibreOffice worksheet did not run: HTTP %d", run.Code)
			}
			assertLibreOfficeWorksheet(t, view.Outputs)
			continue
		}
		if tc.id == "sparse-worksheet-pivot" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("sparse worksheet pivot did not run: %d %s", run.Code, run.Body.String())
			}
			assertSparseWorksheetPivot(t, view.Outputs)
			continue
		}
		if tc.id == "sparse-worksheet" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("sparse worksheet did not run: %d %s", run.Code, run.Body.String())
			}
			assertSparseWorksheet(t, view.Outputs)
			continue
		}
		if tc.id == "typed-xml-import" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("XML import did not run: %d %s", run.Code, run.Body.String())
			}
			want := []any{
				al.Inputs{"id": int64(-9223372036854775808), "active": false, "label": " Север & <б>\r\n "},
				al.Inputs{"id": int64(9223372036854775807), "active": true, "label": ""},
			}
			got, err := al.Decode([]byte(view.Outputs))
			if err != nil || !reflect.DeepEqual(got, al.Inputs{"imported": want, "reopened": want}) {
				t.Fatal("typed XML exact fixture round-trip differs", err, got)
			}
			continue
		}
		if tc.id == "zip-text-bundle" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("ZIP bundle did not run: %d %s", run.Code, run.Body.String())
			}
			assertZIPBundlePreview(t, view.Outputs)
			continue
		}
		if tc.id == "utf16-tsv-export" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("UTF-16 export did not run: %d %s", run.Code, run.Body.String())
			}
			assertTSVExportBytes(t, view.Outputs)
			continue
		}
		if tc.id == "png-pixel-regression" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("exact PNG comparison did not run: %d %s", run.Code, run.Body.String())
			}
			nodes := textPlan.Explain().Nodes
			if len(nodes) != 2 || nodes[0].Atom.Key() != "image.diff_png_rgba8@1.0.0" ||
				nodes[1].Atom.Key() != "image.diff_mask_png_rgba8@1.0.0" ||
				!reflect.DeepEqual(textPlan.Inputs(), al.Ports{"before": al.String, "after": al.String}) {
				t.Fatal("editable PNG comparison is not the two admitted native steps")
			}
			got, err := al.Decode([]byte(view.Outputs))
			want := al.Inputs{
				"diff": al.Inputs{"width": int64(5), "height": int64(4), "total": int64(20), "changed": int64(2),
					"box": al.Inputs{"x": int64(1), "y": int64(0), "width": int64(3), "height": int64(3)}},
				"mask_base64": "iVBORw0KGgoAAAANSUhEUgAAAAUAAAAECAAAAABjWKqcAAAAJUlEQVR4nAAYAOf/AgD/AAAAAAAAAAAAAgAAAP8AAAAAAAAAAwAeQgIDw5qkAgAAAABJRU5ErkJggg==",
			}
			result, ok := got.(al.Inputs)
			if err != nil || !ok || len(result) != 2 || !reflect.DeepEqual(result["diff"], want["diff"]) {
				t.Fatal("wrong synthetic PNG comparison metadata", err)
			}
			assertFixedPNGFixturePixels(t, result["mask_base64"], want["mask_base64"], 5, 4)
			continue
		}
		if tc.id == "png-pixel-crop" || tc.id == "png-preparation" || tc.id == "png-contact-sheet" {
			if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("PNG crop did not run: %d %s", run.Code, run.Body.String())
			}
			assertGalleryPNGPixels(t, tc.id, view.Outputs)
			continue
		}
		if tc.id == lazyKirovSavedBatchID {
			if run.Code != http.StatusOK || json.Unmarshal(run.Body.Bytes(), &view) != nil {
				t.Fatalf("%s did not run: %d", tc.id, run.Code)
			}
			value, err := al.Decode([]byte(view.Outputs))
			outputs, ok := value.(al.Inputs)
			if err != nil || !ok || outputs["coverage"] != "partial_saved_cards" {
				t.Fatalf("%s did not report bounded partial observations", tc.id)
			}
			for key, count := range map[string]int{"new": 1, "price_changes": 1, "unobserved": 1, "card_outcomes": 4, "next_snapshot": 4} {
				if rows, ok := outputs[key].([]any); !ok || len(rows) != count {
					t.Fatalf("%s unexpected %s count", tc.id, key)
				}
			}
			continue
		}
		expectedPath := filepath.Join("..", "examples", tc.id, "expected.json")
		if tc.id == "local-wav-clip" {
			expectedPath = filepath.Join("..", "examples", "local-pcm16-excerpt", "expected.json")
		}
		if tc.id == "maintenance-calendar-export" {
			expectedPath = filepath.Join("..", "examples", "recurring-maintenance-ics", "expected.json")
		}
		if tc.id == "parcel-invoice-audit" {
			expectedPath = filepath.Join("..", "examples", "parcel-billing", "invoice-audit.expected.json")
		}
		expected, e := os.ReadFile(expectedPath)
		if run.Code != 200 || e != nil || json.Unmarshal(run.Body.Bytes(), &view) != nil {
			t.Fatalf("%s did not run: %v %v %s", tc.id, run.Code, e, run.Body.String())
		}
		got, gotErr := al.Decode([]byte(view.Outputs))
		want, wantErr := al.Decode(expected)
		// This named saved fixture uses the standard PNG encoder. Different
		// Go versions can encode identical pixels with different IDAT bytes.
		if tc.id == "raster-pixel-resize" {
			result, resultOK := got.(al.Inputs)
			expectedResult, expectedOK := want.(al.Inputs)
			if gotErr != nil || wantErr != nil || !resultOK || !expectedOK || len(result) != 2 || len(expectedResult) != 2 ||
				!reflect.DeepEqual(result["dimensions"], expectedResult["dimensions"]) {
				t.Fatal("raster resize fixture metadata differs", gotErr, wantErr)
			}
			assertFixedPNGFixturePixels(t, result["thumbnail"], expectedResult["thumbnail"], 2, 1)
			continue
		}
		if gotErr != nil || wantErr != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %v (%v), want %v (%v)", tc.id, got, gotErr, want, wantErr)
		}
	}
	sql := entries["sqlite-prepare-batch"]
	if !strings.Contains(raw, "Подготовить запросы SQLite") || !isTextFormula(sql.Formula) {
		t.Fatal("SQLite planners not exposed in the general editor")
	}
	sqlPlan, sqlBundle, sqlErr := wb.compilePreviewDocument(sql.Formula)
	if sqlErr != nil || sqlBundle || sqlPlan.RequirePure() != nil {
		t.Fatalf("expected plain pure SQLite planning: %v", sqlErr)
	}
	sqlData, _ := json.Marshal(al.Inputs{"formula": sql.Formula, "inputs": sql.Inputs, "execute": true})
	sqlReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(sqlData))
	sqlReq.Header.Set("Content-Type", "application/json")
	sqlRun := httptest.NewRecorder()
	wb.ServeHTTP(sqlRun, sqlReq)
	var sqlView struct {
		Outputs string `json:"outputs"`
	}
	if sqlRun.Code != 200 || json.Unmarshal(sqlRun.Body.Bytes(), &sqlView) != nil {
		t.Fatalf("SQLite planning preview failed: %d %s", sqlRun.Code, sqlRun.Body.String())
	}
	sqlOut, err := al.Decode([]byte(sqlView.Outputs))
	if err != nil {
		t.Fatal(err)
	}
	expectedSQL, err := al.Decode([]byte(`{"insert":{"statement":"INSERT INTO \"order\" (\"id\", \"description\", \"ready\") VALUES (?, ?, ?), (?, ?, ?)","parameters":[10,"Тестовая запись",true,20,null,false],"rows":2},"query":{"statement":"SELECT \"id\", \"description\", \"ready\" FROM \"order\" WHERE \"description\" IS NULL ORDER BY \"id\" DESC LIMIT ? OFFSET ?","parameters":[2,0]}}`))
	if err != nil || !reflect.DeepEqual(sqlOut, expectedSQL) {
		t.Fatalf("unexpected SQLite plan: %v (%v)", sqlOut, err)
	}

	lab := entries["lab-frontier"]
	if !strings.Contains(raw, "Сравнить результаты проверок формул") || !isTextFormula(lab.Formula) {
		t.Fatal("Lab frontier not exposed in general editor")
	}
	labData, _ := json.Marshal(al.Inputs{"formula": lab.Formula, "inputs": lab.Inputs, "execute": true})
	labReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(labData))
	labReq.Header.Set("Content-Type", "application/json")
	labRun := httptest.NewRecorder()
	wb.ServeHTTP(labRun, labReq)
	var labView struct {
		Outputs string `json:"outputs"`
	}
	if labRun.Code != 200 || json.Unmarshal(labRun.Body.Bytes(), &labView) != nil {
		t.Fatalf("Lab preview failed: %d %s", labRun.Code, labRun.Body.String())
	}
	labOut, e := al.Decode([]byte(labView.Outputs))
	if e != nil {
		t.Fatal(e)
	}
	fields := labOut.(al.Inputs)
	frontier, omitted := fields["frontier"].([]any), fields["omitted"].([]any)
	if len(frontier) != 2 || len(omitted) != 1 || frontier[0].(al.Inputs)["label"] != "С кэшем" ||
		frontier[1].(al.Inputs)["label"] != "Константа" || omitted[0].(al.Inputs)["label"] != "Прерванный тест" {
		t.Fatal(fields)
	}
	pairBody, _ := json.Marshal(al.Inputs{"action": "builtin_example", "id": "address-pair-review"})
	pairReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(pairBody))
	pairReq.Header.Set("Content-Type", "application/json")
	pairResponse := httptest.NewRecorder()
	wb.ServeHTTP(pairResponse, pairReq)
	var pair galleryExample
	if pairResponse.Code != http.StatusOK || json.Unmarshal(pairResponse.Body.Bytes(), &pair) != nil {
		t.Fatal("editable address pairing example not served", pairResponse.Code)
	}
	if !strings.Contains(pair.Formula, "geo.cross_source_pairs_e6@1.0.0") || !strings.Contains(pair.Formula, "def address.key@1.0.0") || !strings.Contains(pair.Inputs, "listing_a") {
		t.Fatal("editable address pairing source changed")
	}
	textExample := entries["inventory-loss"]
	if !isTextFormula(textExample.Formula) {
		t.Fatal("catalog entry did not preserve text source")
	}
	data, _ := json.Marshal(al.Inputs{"formula": textExample.Formula, "inputs": textExample.Inputs, "execute": true})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	run := httptest.NewRecorder()
	wb.ServeHTTP(run, req)
	var view struct {
		Outputs string `json:"outputs"`
	}
	if run.Code != 200 || json.Unmarshal(run.Body.Bytes(), &view) != nil || !strings.Contains(view.Outputs, `"drop": 25`) && !strings.Contains(view.Outputs, `"drop":25`) {
		t.Fatal(run.Code, run.Body.String())
	}
	textPlanForGallery, err := parseEditorFormula(textExample.Formula)
	if err != nil {
		t.Fatal(err)
	}
	authored, err := os.ReadFile(filepath.Join("..", "examples", "inventory-loss-scan", "flow.loom.json"))
	if err != nil {
		t.Fatal(err)
	}
	jsonPlanForGallery, err := al.Parse(authored)
	if err != nil {
		t.Fatal(err)
	}
	viaText, err := al.Compile(r.Snapshot(), textPlanForGallery)
	if err != nil {
		t.Fatal(err)
	}
	viaJSON, err := al.Compile(r.Snapshot(), jsonPlanForGallery)
	if err != nil || viaJSON.Hash() != viaText.Hash() {
		t.Fatal("text and JSON plans diverged", err)
	}
	badSource := "# 📦\nloom 1;\nformula 7;\n"
	_, err = parseEditorFormula(badSource)
	if loc := sourceLocation(badSource, "", err, "formula"); loc["start"] != len("# 12\nloom 1;\nformula ") || loc["end"] != len("# 12\nloom 1;\nformula 7") {
		t.Fatal("expected UTF-16 selection on the malformed digit", loc, err)
	}
	live := entries["kirov-live"]
	bundlePlan, err := kirovformula.InspectFormula(live.Formula)
	textPlan, textErr := kirovformula.InspectFormula(kirovformula.Formula())
	if err != nil || textErr != nil || bundlePlan.Explain().Outputs["document"] != al.Object || bundlePlan.Explain().Outputs["publication"] != al.Object || live.Inputs != "{}" || live.Formula != kirovformula.WorkflowFormula() || live.Alternate != "" {
		t.Fatalf("Studio bundle did not expose the live transaction: %v, %v", err, textErr)
	}
	kGraph, err := compiledGraph(textPlan, textPlan.Canonical())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]stepView{}
	for _, step := range kGraph.Steps {
		seen[step.Operation] = step
	}
	if len(kGraph.Steps) != 11 || seen["records.align_left_by@1.0.0"].Implementation != "native" ||
		seen["kirov.group_addresses@1.0.0"].Implementation != "domain" ||
		!strings.Contains(seen["records.where_fields_differ@1.0.0"].Source, "recordsWhereFieldsDiffer") ||
		seen["geo.filter_polygon_e6@1.0.0"].Effect != al.Pure || len(kGraph.PortBindings["changes"]) != 2 ||
		!strings.Contains(raw, "Инспектировать формулу") {
		t.Fatal("inspector misclassified a compiled operation", kGraph)
	}
	full, err := formulaDetails(textPlan.Canonical(), live.Formula, kGraph)
	if err != nil || full["source"] != live.Formula {
		t.Fatal(full, err)
	}
	args := full["arguments"].(al.Inputs)
	aligned := args["aligned"].(al.Inputs)
	offset := args["removed_pairs"].(al.Inputs)
	profile := full["data_profile"].(al.Inputs)
	if len(args) != len(kGraph.Steps) || len(aligned) != 5 ||
		aligned["row_field"].(al.Inputs)["expression"] != `"after"` ||
		aligned["rows"].(al.Inputs)["expression"] != "$steps.listings" ||
		offset["lookup"].(al.Inputs)["expression"] != "[]" ||
		len(profile["polygon"].([]any)) != 4 ||
		len(profile["record_types"].(al.Inputs)["Listing"].(al.Inputs)) != 11 {
		t.Fatal("incomplete input/output specification")
	}
	house := entries["house-polygon-registry"]
	if house.Formula == "" || house.Inputs != "" {
		t.Fatal("house gallery must never provide invented inputs")
	}
	if _, err := (al.Compiler{Atoms: r.Snapshot()}).CompileJSON([]byte(house.Formula)); err != nil {
		t.Fatal(err)
	}
	kirov := entries["house-kirov-prepared"]
	if kirov.Formula != house.Formula || !strings.Contains(kirov.Inputs, "not_obtained") ||
		strings.Contains(kirov.Inputs, "captured_at") {
		t.Fatal("prepared view must not fabricate captures")
	}
	for _, id := range []string{"fixedwidth-audit", "weighted-capacity", "scheduled-capacity", "address-key-review", "new-open-items", "listings-html-workflow"} {
		t.Run(id, func(t *testing.T) {
			read := func(name string) []byte {
				t.Helper()
				b, err := os.ReadFile(filepath.Join("..", "examples", id, name))
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			item := entries[id]
			if item.Lazy {
				body, _ := json.Marshal(al.Inputs{"action": "builtin_example", "id": id})
				req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/authoring", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				wb.ServeHTTP(res, req)
				if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &item) != nil {
					t.Fatal("exact lazy fixture unavailable", res.Code)
				}
			}
			sourceName := "flow.loom.json"
			if id == "scheduled-capacity" {
				sourceName = "flow.loom"
			}
			if id == "address-key-review" {
				sourceName = "address-key.loom"
			}
			if item.Formula != string(read(sourceName)) || item.Inputs != string(read("input.json")) {
				t.Fatal("served source/input drifted from native fixture")
			}
			request, err := json.Marshal(al.Inputs{"formula": item.Formula, "inputs": item.Inputs, "execute": true})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(request))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			preview := httptest.NewRecorder()
			wb.ServeHTTP(preview, req)
			var got struct {
				Outputs string `json:"outputs"`
			}
			if preview.Code != 200 || json.Unmarshal(preview.Body.Bytes(), &got) != nil {
				t.Fatal(preview.Code, preview.Body.String())
			}
			output, outputErr := al.Decode([]byte(got.Outputs))
			expected, expectedErr := al.Decode(read("expected.json"))
			if outputErr != nil || expectedErr != nil || !reflect.DeepEqual(output, expected) {
				t.Fatalf("preview differs from native golden: %s", got.Outputs)
			}
		})
	}
}
