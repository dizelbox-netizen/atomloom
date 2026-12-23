//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	alignedlagcomparison "github.com/dizelbox-netizen/atomloom/examples/aligned-lag-comparison"
	batchlabelreview "github.com/dizelbox-netizen/atomloom/examples/batch-label-review"
	binaryscorediagnostics "github.com/dizelbox-netizen/atomloom/examples/binary-score-diagnostics"
	binarytargzip "github.com/dizelbox-netizen/atomloom/examples/binary-tar-gzip"
	binaryustar "github.com/dizelbox-netizen/atomloom/examples/binary-ustar"
	capacitypolicyversions "github.com/dizelbox-netizen/atomloom/examples/capacity-policy-versions"
	captiontimingaudit "github.com/dizelbox-netizen/atomloom/examples/caption-timing-audit"
	captiontimingsummary "github.com/dizelbox-netizen/atomloom/examples/caption-timing-summary"
	embargoedvariantevidence "github.com/dizelbox-netizen/atomloom/examples/embargoed-variant-evidence"
	flowcalibrationlab "github.com/dizelbox-netizen/atomloom/examples/flow-calibration-lab"
	gitstatusreview "github.com/dizelbox-netizen/atomloom/examples/git-status-review"
	graphscheduleaudit "github.com/dizelbox-netizen/atomloom/examples/graph-schedule-audit"
	graphslotplanning "github.com/dizelbox-netizen/atomloom/examples/graph-slot-planning"
	historicalarchiveimpact "github.com/dizelbox-netizen/atomloom/examples/historical-archive-impact"
	identifieraliaschains "github.com/dizelbox-netizen/atomloom/examples/identifier-alias-chains"
	incidenthandofflab "github.com/dizelbox-netizen/atomloom/examples/incident-handoff-lab"
	jpegorientationreport "github.com/dizelbox-netizen/atomloom/examples/jpeg-orientation-report"
	keyedintervalaudit "github.com/dizelbox-netizen/atomloom/examples/keyed-interval-audit"
	kirovcardreplay "github.com/dizelbox-netizen/atomloom/examples/kirov-card-replay"
	kirovsamelistingphotoreview "github.com/dizelbox-netizen/atomloom/examples/kirov-same-listing-photo-review"
	kirovsavedjpegbinding "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-jpeg-binding"
	labeledintervalcoalescing "github.com/dizelbox-netizen/atomloom/examples/labeled-interval-coalescing"
	linearrationalseries "github.com/dizelbox-netizen/atomloom/examples/linear-rational-series"
	localcsvreconciliation "github.com/dizelbox-netizen/atomloom/examples/local-csv-reconciliation"
	mergedhtmltable "github.com/dizelbox-netizen/atomloom/examples/merged-html-table"
	multisourcemarketregistryresearch "github.com/dizelbox-netizen/atomloom/examples/multi-source-market-registry-research"
	observationhistory "github.com/dizelbox-netizen/atomloom/examples/observation-history"
	pairedclassificationtransitions "github.com/dizelbox-netizen/atomloom/examples/paired-classification-transitions"
	pairedorderagreement "github.com/dizelbox-netizen/atomloom/examples/paired-order-agreement"
	pairedsigntest "github.com/dizelbox-netizen/atomloom/examples/paired-sign-test"
	reviewlabeldistance "github.com/dizelbox-netizen/atomloom/examples/review-label-distance"
	savedbinaryresponsecheck "github.com/dizelbox-netizen/atomloom/examples/saved-binary-response-check"
	savedcontentdisposition "github.com/dizelbox-netizen/atomloom/examples/saved-content-disposition"
	savedcontenttypejson "github.com/dizelbox-netizen/atomloom/examples/saved-content-type-json"
	savedhtmlattributes "github.com/dizelbox-netizen/atomloom/examples/saved-html-attributes"
	savedhttpvalidators "github.com/dizelbox-netizen/atomloom/examples/saved-http-validators"
	savedpaperbarledger "github.com/dizelbox-netizen/atomloom/examples/saved-paper-bar-ledger"
	savedsourceselectionlab "github.com/dizelbox-netizen/atomloom/examples/saved-source-selection-lab"
	typeddsvcellaudit "github.com/dizelbox-netizen/atomloom/examples/typed-dsv-cell-audit"
	typedtableheaderalignment "github.com/dizelbox-netizen/atomloom/examples/typed-table-header-alignment"

	beareleasevintages "github.com/dizelbox-netizen/atomloom/examples/bea-release-vintages"
	binarycpionewc "github.com/dizelbox-netizen/atomloom/examples/binary-cpio-newc"
	bipartitecandidateaudit "github.com/dizelbox-netizen/atomloom/examples/bipartite-candidate-audit"
	calendarsnapshotcompare "github.com/dizelbox-netizen/atomloom/examples/calendar-snapshot-compare"
	catalogtagoverlap "github.com/dizelbox-netizen/atomloom/examples/catalog-tag-overlap"
	cpionewcroundtrip "github.com/dizelbox-netizen/atomloom/examples/cpio-newc-roundtrip"
	cutoffsourceagreement "github.com/dizelbox-netizen/atomloom/examples/cutoff-source-agreement"
	dagpathsummary "github.com/dizelbox-netizen/atomloom/examples/dag-path-summary"
	decimalcapacitywire "github.com/dizelbox-netizen/atomloom/examples/decimal-capacity-wire"
	directdocxparagraphs "github.com/dizelbox-netizen/atomloom/examples/direct-docx-paragraphs"
	directodtparagraphs "github.com/dizelbox-netizen/atomloom/examples/direct-odt-paragraphs"
	docxodttextparity "github.com/dizelbox-netizen/atomloom/examples/docx-odt-text-parity"
	docxparagraphrevisions "github.com/dizelbox-netizen/atomloom/examples/docx-paragraph-revisions"
	docxtablereconciliation "github.com/dizelbox-netizen/atomloom/examples/docx-table-reconciliation"
	dualsavedpagination "github.com/dizelbox-netizen/atomloom/examples/dual-saved-pagination"
	epublocalspine "github.com/dizelbox-netizen/atomloom/examples/epub-local-spine"
	equipmentdriftsignal "github.com/dizelbox-netizen/atomloom/examples/equipment-drift-signal"
	equipmenthysteresis "github.com/dizelbox-netizen/atomloom/examples/equipment-hysteresis"
	eventtickreconciliation "github.com/dizelbox-netizen/atomloom/examples/event-tick-reconciliation"
	freshvaluebandruns "github.com/dizelbox-netizen/atomloom/examples/fresh-value-band-runs"
	fullinventoryreconcile "github.com/dizelbox-netizen/atomloom/examples/full-inventory-reconcile"
	jsonleafinventory "github.com/dizelbox-netizen/atomloom/examples/json-leaf-inventory"
	jsonpathprofile "github.com/dizelbox-netizen/atomloom/examples/json-path-profile"
	localchartlayout "github.com/dizelbox-netizen/atomloom/examples/local-chart-layout"
	localemlreport "github.com/dizelbox-netizen/atomloom/examples/local-eml-report"
	localpcm16excerpt "github.com/dizelbox-netizen/atomloom/examples/local-pcm16-excerpt"
	localsearchareas "github.com/dizelbox-netizen/atomloom/examples/local-search-areas"
	localsyslogsummary "github.com/dizelbox-netizen/atomloom/examples/local-syslog-summary"
	mailmultipartinventory "github.com/dizelbox-netizen/atomloom/examples/mail-multipart-inventory"
	maintenancecostassignment "github.com/dizelbox-netizen/atomloom/examples/maintenance-cost-assignment"
	maintenanceslotassignment "github.com/dizelbox-netizen/atomloom/examples/maintenance-slot-assignment"
	monopcm16summary "github.com/dizelbox-netizen/atomloom/examples/mono-pcm16-summary"
	normalizedsourcereconcile "github.com/dizelbox-netizen/atomloom/examples/normalized-source-reconcile"
	observationrevisionhistory "github.com/dizelbox-netizen/atomloom/examples/observation-revision-history"
	parcelbilling "github.com/dizelbox-netizen/atomloom/examples/parcel-billing"
	partitionisolation "github.com/dizelbox-netizen/atomloom/examples/partition-isolation"
	pcm16levelclip "github.com/dizelbox-netizen/atomloom/examples/pcm16-level-clip"
	plaindocxreport "github.com/dizelbox-netizen/atomloom/examples/plain-docx-report"
	pngpixelregression "github.com/dizelbox-netizen/atomloom/examples/png-pixel-regression"
	pointintimelab "github.com/dizelbox-netizen/atomloom/examples/point-in-time-lab"
	pointprovenanceaudit "github.com/dizelbox-netizen/atomloom/examples/point-provenance-audit"
	portablepathaudit "github.com/dizelbox-netizen/atomloom/examples/portable-path-audit"
	probabilitycalibrationreview "github.com/dizelbox-netizen/atomloom/examples/probability-calibration-review"
	prometheussnapshotdiff "github.com/dizelbox-netizen/atomloom/examples/prometheus-snapshot-diff"
	puretransform "github.com/dizelbox-netizen/atomloom/examples/pure-transform"
	reconcilethreecsv "github.com/dizelbox-netizen/atomloom/examples/reconcile-three-csv"
	recordcontractaudit "github.com/dizelbox-netizen/atomloom/examples/record-contract-audit"
	recurringmaintenanceassignment "github.com/dizelbox-netizen/atomloom/examples/recurring-maintenance-assignment"
	maintenancecalendarexport "github.com/dizelbox-netizen/atomloom/examples/recurring-maintenance-ics"
	recurringwallminutereview "github.com/dizelbox-netizen/atomloom/examples/recurring-wall-minute-review"
	robustcalibrationslope "github.com/dizelbox-netizen/atomloom/examples/robust-calibration-slope"
	rollingstationtotals "github.com/dizelbox-netizen/atomloom/examples/rolling-station-totals"
	savedgpxsegmentsummary "github.com/dizelbox-netizen/atomloom/examples/saved-gpx-segment-summary"
	gpxtransformsummary "github.com/dizelbox-netizen/atomloom/examples/saved-gpx-segment-summary-transform"
	savedjpegorientedpng "github.com/dizelbox-netizen/atomloom/examples/saved-jpeg-oriented-png"
	savedreleasedeadlines "github.com/dizelbox-netizen/atomloom/examples/saved-release-deadlines"
	savedrsscapturecompare "github.com/dizelbox-netizen/atomloom/examples/saved-rss-capture-compare"
	savedsequencereconciliation "github.com/dizelbox-netizen/atomloom/examples/saved-sequence-reconciliation"
	savedspanreview "github.com/dizelbox-netizen/atomloom/examples/saved-span-review"
	sessionbucketaudit "github.com/dizelbox-netizen/atomloom/examples/session-bucket-audit"
	snapshotfieldaudit "github.com/dizelbox-netizen/atomloom/examples/snapshot-field-audit"
	snapshotfieldsummary "github.com/dizelbox-netizen/atomloom/examples/snapshot-field-summary"
	sourceagreementaudit "github.com/dizelbox-netizen/atomloom/examples/source-agreement-audit"
	sqliteforeignkeyaudit "github.com/dizelbox-netizen/atomloom/examples/sqlite-foreign-key-audit"
	sqlitequeryplanreview "github.com/dizelbox-netizen/atomloom/examples/sqlite-query-plan-review"
	sqliteschemaaudit "github.com/dizelbox-netizen/atomloom/examples/sqlite-schema-audit"
	statetimelinecompare "github.com/dizelbox-netizen/atomloom/examples/state-timeline-compare"
	staticstockchangechart "github.com/dizelbox-netizen/atomloom/examples/static-stock-change-chart"
	stereopcm16balance "github.com/dizelbox-netizen/atomloom/examples/stereo-pcm16-balance"
	stockrollforwardaudit "github.com/dizelbox-netizen/atomloom/examples/stock-rollforward-audit"
	temporalsplitaudit "github.com/dizelbox-netizen/atomloom/examples/temporal-split-audit"
	textxlsxreport "github.com/dizelbox-netizen/atomloom/examples/text-xlsx-report"
	timeweightedquantiles "github.com/dizelbox-netizen/atomloom/examples/time-weighted-quantiles"
	typedxmlimport "github.com/dizelbox-netizen/atomloom/examples/typed-xml-import"
	wallminutepreview "github.com/dizelbox-netizen/atomloom/examples/wall-minute-preview"
	warehousecsvxlsx "github.com/dizelbox-netizen/atomloom/examples/warehouse-csv-xlsx"
	weightedtelemetrythresholds "github.com/dizelbox-netizen/atomloom/examples/weighted-telemetry-thresholds"
	xmlattributealignment "github.com/dizelbox-netizen/atomloom/examples/xml-attribute-alignment"
	xmlpathprofile "github.com/dizelbox-netizen/atomloom/examples/xml-path-profile"
	zipcontentreconciliation "github.com/dizelbox-netizen/atomloom/examples/zip-content-reconciliation"
)

const minimalManagedGallery = false

// One row authorizes both metadata and a compiled-in fixture for an ordinary
// pure example. This is not a filesystem, URL, or live integration registry.
var managedGallery = map[string]managedGalleryItem{
	"multi-source-market-registry-research": {
		managedGalleryMeta{
			Label:       "Свести и сравнить реестр нескольких источников",
			Kind:        "Лаборатория · учебные данные",
			Description: "Учебный реестр: идентификаторы, цены, появления и исчезновения, согласование источников и точная сверка изменений.",
			Help:        "Все записи и признаки удаления синтетические. Сравниваются два сохранённых снимка; без сайта, браузера, скачивания, фонового сбора или покупки. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		multisourcemarketregistryresearch.Fixture,
	},
	"incident-handoff-lab": {
		managedGalleryMeta{
			Label:       "Изучить возвраты заявок между командами",
			Kind:        "Лаборатория · учебные данные",
			Description: "Учебный журнал событий: порядок передач, возвраты A→B→A, покрытие и отдельный маршрут до первой пометки resolved.",
			Help:        "Вымышленная заявка, не журнал компании. Неоднозначный порядок исключается; отчёт не доказывает причину задержки и не меняет задачи. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		incidenthandofflab.Fixture,
	},
	"saved-source-selection-lab": {
		managedGalleryMeta{
			Label:       "Выбрать источник по сохранённым данным",
			Kind:        "Лаборатория · учебные данные",
			Description: "Учебный выбор источника: проверка сохранённых OpenAPI, HTTP-заголовков, JSON, схемы, свежести и задержки.",
			Help:        "Все входы синтетические. Формула сравнивает готовые снимки и может отказаться от выбора; не ищет сайты и не обращается к API. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		savedsourceselectionlab.Fixture,
	},
	"flow-calibration-grid": {
		managedGalleryMeta{
			Label:       "Калибровка потока: найти модель",
			Kind:        "Лаборатория · учебные данные",
			Description: "Учебные измерения: сравнение девяти моделей по калибровочной выборке, выбор только единственного Парето-кандидата.",
			Help:        "Затем явная проверка на независимом по ID учебном наборе. Результат — рекомендация для проверки человеком, не управление оборудованием. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		flowcalibrationlab.FlowCalibrationFixture,
	},
	"flow-calibration-shift": {
		managedGalleryMeta{
			Label:       "Калибровка потока: сдвиг измерений",
			Kind:        "Лаборатория · учебные данные",
			Description: "Тот же выбор в калибровке, но изменённые учебные контрольные точки.",
			Help:        "Единственный кандидат заморожен и не проходит проверку на новом наборе. Формула не подбирает замену по holdout. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		flowcalibrationlab.ShiftFixture,
	},
	"flow-calibration-tradeoff": {
		managedGalleryMeta{
			Label:       "Калибровка потока: компромисс",
			Kind:        "Лаборатория · учебные данные",
			Description: "Учебный эксперимент с несколькими несравнимыми по двум критериям моделями.",
			Help:        "Формула воздерживается от выбора; контрольный набор не оценивается. Вес критериев не придумывается. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		flowcalibrationlab.TradeoffFixture,
	},
	"saved-paper-bar-ledger": {
		managedGalleryMeta{
			Label:       "Учебный журнал сделок по свечам",
			Kind:        "Лаборатория · учебные данные",
			Description: "Пошаговый расчёт бумажных сделок по синтетическим OHLC-свечам и предыдущему сигналу.",
			Help:        "Все правила SCAN видны в редакторе, включая резерв средств, комиссии и запрет входа после разрыва. Не реальные сделки, не совет и не обещание доходности. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom_bundle",
		},
		savedpaperbarledger.Fixture,
	},
	"embargoed-variant-evidence": {
		managedGalleryMeta{
			Label:       "Сравнить варианты с временным эмбарго",
			Kind:        "Лаборатория · учебные данные",
			Description: "Учебные оценки трёх вариантов: проверка временных границ, допуск случаев и попарное сравнение.",
			Help:        "В карточке только validation. Для независимого контроля используйте отдельный файл holdout после заморозки выбора. Это не доказательство отсутствия утечки. Загрузка не запускает формулу; нажмите Inspect, затем Preview вручную.",
			Format:      "loom",
		},
		embargoedvariantevidence.Fixture,
	},
	"saved-rss-capture-compare": {
		managedGalleryMeta{
			Label:       "Сравнить два снимка RSS",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает две сохранённые копии RSS по точным GUID.",
			Help:        "Учебные RSS-копии хранятся локально. Preview показывает новые и изменённые записи и записи, которых нет в более поздней копии. Ссылки не открываются. Отсутствие в копии не означает удаление.",
			Format:      "loom",
		},
		savedrsscapturecompare.Fixture,
	},
	"saved-span-review": {
		managedGalleryMeta{
			Label:       "Посчитать покрытие дочерними шагами",
			Kind:        "Контроль данных · текст .loom",
			Description: "Считает длительность шага и время, покрытое наблюдаемыми дочерними шагами.",
			Help:        "Две локальные учебные выборки в одинаковых тактах. У родителя 10 тактов, наблюдаемые дочерние шаги покрывают 8, ещё 2 не покрыты. Это время по шкале событий, не загрузка процессора. Preview не собирает трассы.",
			Format:      "loom",
		},
		savedspanreview.Fixture,
	},
	"three-csv-merge": {
		managedGalleryMeta{
			Label:       "Сверить три версии CSV",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает исходный CSV и две изменённые версии, не меняя файлы.",
			Help:        "Задайте одну схему, точный порядок столбцов и общий ключ. Независимые правки попадут в предложенный результат. Если правки конфликтуют, формула покажет только ключи и поля: частичного слияния не будет.",
			Format:      "loom",
		},
		reconcilethreecsv.Fixture,
	},
	"saved-binary-response-check": {
		managedGalleryMeta{
			Label:       "Проверить хеш и длину бинарного ответа",
			Kind:        "Контроль данных · текст .loom",
			Description: "Считает SHA-256 сохранённых сырых байтов и отдельно сверяет хеш и длину.",
			Help:        "Вымышленные 6 байт в Base64, включая NUL и невалидный UTF-8. Preview считает длину и SHA-256 исходных байтов и сравнивает с заданными длиной и точной строкой sha-256=:...:. Замените data на AP+AAf8K: длина совпадёт, хеш — нет. Измените expected_bytes на 7: длина не совпадёт. Это проверка совпадения с заданными значениями, не подлинности или подписи. Формула не обращается к сайту и не открывает файл.",
			Format:      "loom",
		},
		savedbinaryresponsecheck.Fixture,
	},
	"saved-content-type-json": {
		managedGalleryMeta{
			Label:       "Проверить тип сохранённого JSON-ответа",
			Kind:        "Контроль данных · текст .loom",
			Description: "Разбирает Content-Type и читает сохранённый JSON только при совпадении с заданными условиями.",
			Help:        "Вымышленный ответ: values — значение Content-Type, body — текст JSON. Пример требует application/json и явный UTF-8; это политика формулы, не общее требование JSON. Preview покажет параметры, ID 0007 и точный MaxInt64. Измените ID на 0008 в body. Неверный тип, кодировка или повторный заголовок дают отказ без результата. Формула не обращается к сайту, не проверяет исходные байты и не перекодирует текст.",
			Format:      "loom",
		},
		savedcontenttypejson.Fixture,
	},
	"saved-content-disposition": {
		managedGalleryMeta{
			Label:       "Прочитать имя файла из заголовка HTTP",
			Kind:        "HTTP · текст .loom",
			Description: "Показывает объявленное имя файла из сохранённого Content-Disposition.",
			Help:        "Передайте ровно одно значение заголовка. В учебном примере имя «Склад + №7.csv» берётся из filename*. Это подпись из заголовка, а не безопасный путь: формула не открывает ссылки и не скачивает или сохраняет файлы.",
			Format:      "loom",
		},
		savedcontentdisposition.Fixture,
	},
	"saved-html-attributes": {
		managedGalleryMeta{
			Label:       "Взять нужные атрибуты из HTML",
			Kind:        "HTML · текст .loom",
			Description: "По селектору читает только выбранные атрибуты из сохранённого HTML.",
			Help:        "В учебном HTML можно менять selector и список attributes. Отсутствующий атрибут даёт null, а пустой — пустую строку. Текст элементов и остальные атрибуты в результат не попадают; ссылки остаются текстом, формула их не открывает.",
			Format:      "loom",
		},
		savedhtmlattributes.Fixture,
	},
	"saved-http-validators": {
		managedGalleryMeta{
			Label:       "Проверить совпадение сохранённых ETag",
			Kind:        "HTTP · текст .loom",
			Description: "Сравнивает сохранённый If-None-Match с явно заданным ETag.",
			Help:        "В учебном примере метки совпадают, хотя одна имеет префикс W/. Формула проверяет только это условие: она не делает запрос, не определяет свежесть и не выдаёт HTTP-статус.",
			Format:      "loom",
		},
		savedhttpvalidators.Fixture,
	},
	"saved-jpeg-oriented-png": {
		managedGalleryMeta{
			Label:       "Повернуть JPEG по ориентации EXIF",
			Kind:        "Изображения · текст .loom",
			Description: "Преобразует JPEG в PNG с ориентацией для просмотра, без изменения размера.",
			Help:        "Учебный JPEG хранится как Base64. После явного запуска формула выдаёт новый PNG без метаданных. Исходник не меняется; при повороте стороны могут поменяться местами.",
			Format:      "loom",
		},
		savedjpegorientedpng.Fixture,
	},
	"binary-tar-gzip": {
		managedGalleryMeta{
			Label:       "Собрать tar.gz и проверить выбранный файл",
			Kind:        "Архивы · текст .loom",
			Description: "Собирает USTAR, сжимает его в gzip и читает выбранный файл после обратного преобразования.",
			Help:        "Четыре шага работают с учебными байтами в Base64. Формула возвращает архив и содержимое выбранного файла; она ничего не скачивает, не сохраняет и не распаковывает на диск. Проверка формата и контрольной суммы не подтверждает подлинность файла.",
			Format:      "loom",
		},
		binarytargzip.Fixture,
	},
	"binary-ustar": {
		managedGalleryMeta{
			Label:       "Собрать USTAR и прочитать один файл",
			Kind:        "Архивы · текст .loom",
			Description: "Собирает USTAR из переданных байтов и возвращает выбранный файл из архива.",
			Help:        "В учебном примере три файла: двоичные данные, текст и пустой файл. Вход и результат содержат Base64. Формула ничего не записывает и не распаковывает на диск; проверка структуры архива не подтверждает подлинность содержимого.",
			Format:      "loom",
		},
		binaryustar.Fixture,
	},
	"binary-score-diagnostics": {
		managedGalleryMeta{
			Label:       "Проверить пороги и AUC по сохранённым оценкам",
			Kind:        "Анализ данных · текст .loom",
			Description: "Показывает ошибки на каждом наблюдаемом пороге и считает точный AUC с учётом равных оценок.",
			Help:        "В учебном примере три порога и AUC 7/8. Замените rows на свои сохранённые оценки и метки true/false. Формула не выбирает порог, не запускает модель и не подтверждает её качество на новых данных.",
			Format:      "loom",
		},
		binaryscorediagnostics.Fixture,
	},
	"aligned-lag-comparison": {
		managedGalleryMeta{
			Label:       "Сравнить два ряда измерений со сдвигом",
			Kind:        "Телеметрия · текст .loom",
			Description: "Для каждого заданного сдвига считает точные совпадения времени и сумму расхождений.",
			Help:        "Задайте left и right с возрастающими отметками at, затем список lags в тех же тактах. Сдвиг 2 в примере даёт три пары, а сдвиг 0 — одну. Без пар сумма равна null; суммы по разным наборам пар нельзя напрямую сравнивать. Формула не выбирает лучший сдвиг и не открывает внешние источники.",
			Format:      "loom",
		},
		alignedlagcomparison.Fixture,
	},
	"capacity-policy-versions": {
		managedGalleryMeta{
			Label:       "Проверить другую версию правила вместимости",
			Kind:        "Вместимость · пакет .loom",
			Description: "Сравнивает обычный лимит склада с лимитом при резервировании мест.",
			Help:        "В редакторе блоков откройте trial, выберите local.capacity@2.0.0 и нажмите «Применить версию». Следующий ручной запуск сравнит лимиты 100 и 80 для заявки на 83 места. Вызов baseline не меняется. Пример не бронирует места.",
			Format:      "loom_bundle",
		},
		capacitypolicyversions.Fixture,
	},
	"keyed-interval-audit": {
		managedGalleryMeta{
			Label:       "Проверить интервалы по ресурсам",
			Kind:        "Интервалы · текст .loom",
			Description: "Находит ошибки, пересечения и внутренние разрывы отдельно для каждого ресурса.",
			Help:        "Стыкующиеся полуоткрытые интервалы не пересекаются. Счётчик отмечает строки, а не пары пересечений. Номера строк и групп начинаются с 1. Учебный Preview не меняет расписание и не создаёт бронирований.",
			Format:      "loom",
		},
		keyedintervalaudit.Fixture,
	},
	"labeled-interval-coalescing": {
		managedGalleryMeta{
			Label:       "Объединить интервалы и сохранить их ID",
			Kind:        "Интервалы · текст .loom",
			Description: "Собирает пересекающиеся окна по группам и сохраняет ID исходных строк.",
			Help:        "В учебном примере одна формула показывает два результата: только пересечения и пересечения вместе со стыками. Положительный промежуток остаётся разрывом. Меняйте rows и смотрите members, чтобы понять, какие записи вошли в каждое окно. Формула не меняет расписание.",
			Format:      "loom",
		},
		labeledintervalcoalescing.Fixture,
	},
	"rolling-station-totals": {
		managedGalleryMeta{
			Label:       "Посчитать скользящую сумму по станциям",
			Kind:        "Контроль данных · текст .loom",
			Description: "Считает сумму последних наблюдений каждой станции в заданном порядке строк.",
			Help:        "Задайте rows и размер окна observations. В окне только наблюдения той же станции, включая текущую строку. Пока окно не заполнено, результат null; ноль остаётся нулём. Строковый ключ и число отличаются. Preview использует учебные данные, если вы их не заменили.",
			Format:      "loom",
		},
		rollingstationtotals.Fixture,
	},
	"graph-schedule-audit": {
		managedGalleryMeta{
			Label:       "Проверить предложенный график задач",
			Kind:        "Планирование · текст .loom",
			Description: "Проверяет допустимость учебного графика и сравнивает его с лексикографической эвристикой.",
			Help:        "Задайте задачи nodes, зависимости edges, число слотов slots и интервалы intervals в условных тактах. Preview проверит длительности, порядок задач, пересечения в одном слоте и суммарную нагрузку. В примере предложенный график допустим за 8 тактов, эвристический план — за 11. Это сравнение двух графиков, не доказательство оптимума. Задачи не запускаются.",
			Format:      "loom",
		},
		graphscheduleaudit.Fixture,
	},
	"graph-slot-planning": {
		managedGalleryMeta{
			Label:       "Составить график при ограниченном числе исполнителей",
			Kind:        "Планирование · текст .loom",
			Description: "Распределяет учебные задачи по слотам и показывает длительность графика и пик одновременной работы.",
			Help:        "Задайте задачи nodes, зависимости edges и число исполнителей slots. Длительности и границы интервалов указаны в условных тактах. Preview покажет график, общий срок makespan, пик peak и нижнюю оценку по критическому пути. Для готовых задач используется лексикографический порядок идентификаторов: это эвристика, не гарантия оптимума. Реальные исполнители не запускаются.",
			Format:      "loom",
		},
		graphslotplanning.Fixture,
	},
	"git-status-review": {
		managedGalleryMeta{
			Label:       "Разобрать сохранённый статус Git",
			Kind:        "Разработка · текст .loom",
			Description: "Разделяет подготовленные, неподготовленные, новые и конфликтующие записи в сохранённой выгрузке.",
			Help:        "Учебный вывод Git porcelain v1 -z передаётся как Base64. Preview разбирает уже полученные байты: Git не запускается и рабочий каталог не открывается. Строки содержат исходные имена файлов; перед передачей отчёта проверьте, нет ли в них чувствительных данных.",
			Format:      "loom",
		},
		gitstatusreview.Fixture,
	},
	"dual-saved-pagination": {
		managedGalleryMeta{
			Label:       "Сверить два сохранённых каталога",
			Kind:        "Источники · пакет .loom",
			Description: "Проверяет переходы между учебными страницами в двух независимых ветках, не открывая сайты.",
			Help:        "Открытие подставляет две вымышленные подборки страниц и объявлений, но ничего не запускает. Нажмите Preview: первая ветка остановится на повторном адресе, вторая — когда больше нет ссылки next. Формула использует только сохранённые страницы, не переходит по URL и не обновляет реестр.",
			Format:      "loom_bundle",
		},
		dualsavedpagination.Fixture,
	},
	"cutoff-source-agreement": {
		managedGalleryMeta{
			Label:       "Сверить источники на момент решения",
			Kind:        "Контроль данных · пакет .loom",
			Description: "Сравнивает показания двух источников с учётом времени их публикации.",
			Help:        "Пример использует вымышленные показания из двух источников. Открытие не запускает формулу. После нажатия Preview она покажет, согласны ли источники на момент каждого решения, где нет значения и где на этот момент нет подходящих записей. Сами показания в результат не попадают.",
			Format:      "loom_bundle",
		},
		cutoffsourceagreement.Fixture,
	},
	"kirov-same-listing-photo-review": {
		managedGalleryMeta{
			Label:       "Сравнить цену и фото в двух снимках",
			Kind:        "Реестр объявлений · пакет .loom",
			Description: "Сравнивает цену и фото одной карточки в двух сохранённых снимках.",
			Help:        "Локальный учебный пример: по одной карточке и одному JPEG в каждом снимке. Открытие не запускает формулу. Preview сравнивает цены, исходные JPEG и подготовленные PNG побайтно; изображения и HTML в результат не попадают. Сайты не открываются, новые данные не собираются.",
			Format:      "loom_bundle",
		},
		kirovsamelistingphotoreview.Fixture,
	},
	"kirov-saved-jpeg-binding": {
		managedGalleryMeta{
			Label:       "Привязать сохранённый JPEG к карточке",
			Kind:        "Реестр объявлений · пакет .loom",
			Description: "Связывает учебный JPEG только с выбранной карточкой, которая найдена в текущем захвате внутри полигона.",
			Help:        "Открытие подставляет две вымышленные карточки с одинаковым номером и учебный JPEG. Нажмите Preview: формула примет точный ID с источником и вернёт только его и уменьшенный PNG с двумя SHA-256. По одному номеру привязки нет. Сайты и прежний реестр не открываются, право на фотографию не проверяется.",
			Format:      "loom_bundle",
		},
		kirovsavedjpegbinding.Fixture,
	},
	"identifier-alias-chains": {
		managedGalleryMeta{
			Label:       "Проверить цепочки идентификаторов",
			Kind:        "Таблицы · текст .loom",
			Description: "Находит конечный идентификатор и считает переходы по заданным заменам.",
			Help:        "Нажмите Preview, чтобы проверить учебные данные. Например, строка 0007 за два перехода приводит к station-east, а число 7 идёт по другой цепочке. Формула не сопоставляет записи по сходству и не меняет реестр.",
			Format:      "loom",
		},
		identifieraliaschains.Fixture,
	},
	"jpeg-orientation-report": {
		managedGalleryMeta{
			Label:       "Проверить ориентацию JPEG",
			Kind:        "Изображения · текст .loom",
			Description: "Сравнивает сохранённые размеры JPEG с размерами, которые подразумевает ориентация EXIF.",
			Help:        "Учебный JPEG 7 × 3 с EXIF 6 предполагает отображение 3 × 7. Если тега нет, orientation равен null, а размеры отображения совпадают с сохранёнными. Preview выдаёт только число ориентации и размеры: снимок не открывается, не поворачивается и другие метаданные не возвращаются.",
			Format:      "loom",
		},
		jpegorientationreport.Fixture,
	},
	"caption-timing-summary": {
		managedGalleryMeta{
			Label:       "Сводка тайминга длинных субтитров",
			Kind:        "Медиа · текст .loom",
			Description: "Считает все пересечения и короткие внутренние паузы, но показывает только заданное число примеров пересечений.",
			Help:        "Подайте текст SRT, порог short_gap_ms и число примеров witness_limit (0–64). Preview покажет полное число пересечений и пауз. truncated относится только к примерам пересечений. Текст реплик не возвращается; пересечения могут быть намеренными.",
			Format:      "loom",
		},
		captiontimingsummary.Fixture,
	},
	"caption-timing-audit": {
		managedGalleryMeta{
			Label:       "Проверить тайминг субтитров",
			Kind:        "Медиа · пакет .loom",
			Description: "Показывает, какие реплики пересекаются по времени и где между ними есть короткие паузы.",
			Help:        "Укажите текст SRT (до 16 реплик) и short_gap_ms. Preview покажет интервалы в миллисекундах и номера реплик, без текста. Касание границ не считается пересечением; учитываются только внутренние паузы строго короче порога. Перекрытие может быть намеренным. Формула не изменяет субтитры и не сравнивает их с аудио.",
			Format:      "loom_bundle",
		},
		captiontimingaudit.Fixture,
	},
	"batch-label-review": {
		managedGalleryMeta{
			Label:       "Сравнить названия со списком вариантов",
			Kind:        "Текст · пакет .loom",
			Description: "Нормализует написание, считает правки и показывает варианты в пределах заданного порога.",
			Help:        "Задайте query, до 16 строк candidates с уникальными строковыми id и полем text, и порог max_edits. Preview отсортирует кандидатов по числу правок; равные оценки сохраняют исходный порядок. Это список для проверки человеком, а не автоматическое объединение записей.",
			Format:      "loom_bundle",
		},
		batchlabelreview.Fixture,
	},
	"review-label-distance": {
		managedGalleryMeta{
			Label:       "Сравнить опечатки в названиях",
			Kind:        "Текст · текст .loom",
			Description: "Считает, сколько вставок, удалений или замен нужно, чтобы из одного названия получить другое.",
			Help:        "Вставьте две учебные строки в supplied и candidate, затем нажмите Preview. Шаги явно сворачивают пробелы и приводят буквы к нижнему регистру. Результат distance — число правок; совпадение или малое расстояние не подтверждает, что записи относятся к одному объекту. Ничего не объединяется.",
			Format:      "loom",
		},
		reviewlabeldistance.Fixture,
	},
	"png-pixel-regression": {
		managedGalleryMeta{
			Label:       "Сравнить два PNG по пикселям",
			Kind:        "Изображения · текст .loom",
			Description: "Находит точное число изменившихся пикселей и минимальную прямоугольную область изменений.",
			Help:        "В комплекте два учебных PNG размером 5 × 4. Нажмите Preview: diff покажет число изменений (changed), размер и область box. Поле mask_base64 содержит маску PNG как текст; Studio не открывает и не скачивает её автоматически. Сравниваются точные каналы RGBA8, даже RGB полностью прозрачного пикселя; это не сравнение внешнего вида.",
			Format:      "loom",
		},
		pngpixelregression.Fixture,
	},
	"epub-local-spine": {
		managedGalleryMeta{
			Label:       "Показать порядок глав EPUB",
			Kind:        "Документы · текст .loom",
			Description: "Показывает порядок глав и исходный XHTML выбранной главы из того же архива.",
			Help:        "Учебная книга: укажите chapter_id (preview или appendix) и нажмите Preview. Поле spine сохраняет порядок глав; linear=false отмечает материал вне основного порядка чтения (в примере — приложение). XHTML виден только как текст в JSON. Для своего небольшого файла вставьте Base64 во вход archive_base64. Формула не распаковывает EPUB, не отображает страницы и не открывает ссылки.",
			Format:      "loom",
		},
		epublocalspine.Fixture,
	},
	"linear-rational-series": {
		managedGalleryMeta{
			Label:       "Оценить значения между измерениями",
			Kind:        "Телеметрия · текст .loom",
			Description: "Показывает наблюдения, линейные оценки и точный интеграл на выбранном отрезке.",
			Help:        "Задайте max_gap в тех же тактах, что и отметки измерений. Формула не заполняет длинные пропуски и не строит прогноз за пределами ряда. Дроби точные: в учебном примере интеграл равен −3/2.",
			Format:      "loom",
		},
		linearrationalseries.Fixture,
	},
	"local-chart-layout": {
		managedGalleryMeta{
			Label:       "Посмотреть диаграмму изменений из CSV",
			Kind:        "Диаграммы · текст .loom",
			Description: "Проверяет CSV и показывает отрицательные, нулевые и положительные изменения.",
			Help:        "Нажмите «Инспектировать формулу», затем «Построить диаграмму». Точные значения есть в таблице. Можно подставить свой CSV со столбцами category и change или изменить шаги. При открытии карточки ничего не запускается.",
			Format:      "loom",
		},
		localchartlayout.Fixture,
	},
	"static-stock-change-chart": {
		managedGalleryMeta{
			Label:       "Построить диаграмму изменений из CSV",
			Kind:        "Диаграммы · текст .loom",
			Description: "Проверяет столбцы CSV и строит точную диаграмму положительных и отрицательных значений.",
			Help:        "Учебный CSV со знаковыми целыми числами. Preview возвращает строку SVG и число строк; Studio не открывает, не рисует и не скачивает диаграмму. Шаги можно редактировать и запускать явно, без сети.",
			Format:      "loom",
		},
		staticstockchangechart.Fixture,
	},
	"historical-archive-impact": {
		managedGalleryMeta{
			Label:       "Проверить, что изменилось в историческом архиве",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает записи, которые два снимка архива дают для одних и тех же прошлых решений.",
			Help:        "Учебные данные. Для каждого решения видны исходная и обновлённая записи либо null, если подходящей записи нет. Изменение источника учитывается даже при прежнем значении. Формула использует даты публикации из входных данных и не подтверждает их подлинность.",
			Format:      "loom",
		},
		historicalarchiveimpact.Fixture,
	},
	"kirov-card-replay": {
		managedGalleryMeta{
			Label:       "Разобрать учебную карточку дома из HTML",
			Kind:        "Контроль данных · текст .loom",
			Description: "Проверяет локальный HTML и извлекает поля карточки без открытия ссылок.",
			Help:        "Это синтетическая карточка, не настоящее объявление. Через инспектор подставьте локальный HTML во вход html. URL во входе — только текст для проверки адреса самой карточки. Preview выделяет название, цену, адрес, координаты, описание и ссылки на фотографии. Studio не открывает эти ссылки и не меняет реестр.",
			Format:      "loom",
		},
		kirovcardreplay.Fixture,
	},
	"merged-html-table": {
		managedGalleryMeta{
			Label:       "Разобрать HTML-таблицу с объединёнными ячейками",
			Kind:        "Документы · текст .loom",
			Description: "Координаты и размеры исходных ячеек, заголовки и данные без открытия HTML как страницы.",
			Help:        "Вход — HTML как текст и номер таблицы с нуля. В matrix.cells каждая исходная ячейка показана один раз: строка и столбец с нуля, rowspan, colspan и тип th или td. matrix.owners показывает индекс исходной ячейки в каждой позиции. Формула не выводит HTML как страницу, не угадывает связи заголовков и ничего не загружает.",
			Format:      "loom",
		},
		mergedhtmltable.Fixture,
	},

	"gpx-transform-summary": {
		managedGalleryMeta{
			Label:       "Суммировать длины GPX по сегментам через TRANSFORM",
			Kind:        "Геоданные · текст .loom",
			Description: "Преобразует точки GPX в записи и считает метры только между соседними точками одного сегмента.",
			Help:        "Учебные сегменты дают 111195, 0 и 333 м; пустые сегменты пропущены. «Редактировать блоки формулы» показывает два шага TRANSFORM и вложенные обработчики. Затем вручную нажмите Preview. Это округлённые расстояния по координатам трека, без карт, геолокации, доступа к устройству или чтения файлов.",
			Format:      "loom_bundle",
		},
		gpxtransformsummary.Fixture,
	},
	"saved-gpx-segment-summary": {
		managedGalleryMeta{
			Label:       "Посчитать длину сегментов GPX",
			Kind:        "Геоданные · текст .loom",
			Description: "Показывает число точек и длину каждого непустого сегмента без соединения разрывов.",
			Help:        "Учебные координаты. Нажмите Preview: получите таблицу сегментов с длиной в метрах. Считаются только расстояния между соседними точками внутри сегмента, с округлением каждого расстояния; сегмент из одной точки даёт 0. До 128 точек, строгий GPX 1.1 во входе text. Карта, загрузка файлов и внешние сервисы не используются.",
			Format:      "loom_bundle",
		},
		savedgpxsegmentsummary.Fixture,
	},
	"observation-history": {
		managedGalleryMeta{
			Label:       "Проверить историю наблюдений",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сопоставляет объекты и отчёты по области и отмечает, на каких данных основан последний статус.",
			Help:        "Подставьте subjects и reports из двух JSON-файлов через инспектор. not_seen_complete: объект раньше наблюдали, но его нет в последнем полном отчёте. unknown_partial: в последнем неполном отчёте объект не найден. no_positive_baseline: до последнего полного отчёта объект ни разу не наблюдали. Полноту задают входы, Studio её не проверяет. Ни один статус не означает продажу или удаление.",
			Format:      "loom",
		},
		observationhistory.Fixture,
	},
	"local-csv-reconciliation": {
		managedGalleryMeta{
			Label:       "Сверить две локальные CSV-выгрузки",
			Kind:        "Контроль данных · текст .loom",
			Description: "Проверяет заголовки и типы двух CSV и сводит изменения без исходных значений.",
			Help:        "Подставьте два UTF-8 CSV через инспектор: before_csv и after_csv. Обе выгрузки должны иметь одинаковый заголовок, включая порядок столбцов. Схема задаёт типы явно: текст, целое int64 или true/false. Результат содержит только счётчики строк и выбранных полей, без исходных значений. Предпросмотр не записывает отчёт на диск; JSON можно скачать отдельно.",
			Format:      "loom",
		},
		localcsvreconciliation.Fixture,
	},
	"point-provenance-audit": {
		managedGalleryMeta{
			Label:       "Проверить порядок координат в GeoJSON и GPX",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сверяет две локальные выгрузки с контрольными точками. Обнаруживает перестановку широты и долготы.",
			Help:        "Нажмите Preview: в образце по одной точке внутри границы, расхождений нет. В geojson_text поменяйте местами числа в coordinates, сохранив GPX и контрольные строки. Следующий Preview покажет недостающую и лишнюю пару; счётчик GeoJSON станет 0. Это проверка осей по заданному контролю, не оценка точности местоположения или достоверности объявлений.",
			Format:      "loom",
		},
		pointprovenanceaudit.Fixture,
	},

	"pure-transform": {
		managedGalleryMeta{
			Label:       "Преобразовать каждую строку CSV без потери повторов",
			Kind:        "Обработка данных · текст .loom",
			Description: "Декодирует типизированный CSV, обрезает пробелы в описании и добавляет метку к каждой строке.",
			Help:        "Нажмите «Редактировать блоки формулы», откройте шаг ready и его подформулу, чтобы увидеть вход item:object и выход row:object во вложенной формуле. В учебном CSV четыре строки, две из них одинаковые: сохраняются обе, вместе с точным целым ID. Измените batch_label и вручную нажмите Preview. Загрузка примера не выполняет формулу и не меняет файлы.",
			Format:      "loom_bundle",
		},
		puretransform.Fixture,
	},
	"point-in-time-lab": {
		managedGalleryMeta{
			Label:       "Подготовить случаи Lab по данным на момент решения",
			Kind:        "Контроль данных · текст .loom",
			Description: "Собирает три учебных случая из доступных на момент решения показаний насоса.",
			Help:        "Нажмите Preview. Для решения в момент 12 виден показатель 8, а не поздние поправки 80 и 999. В feature_audit указано, когда опубликовано каждое показание. Эта карточка только готовит случаи для проверки: она не выбирает формулу, не запускает Lab и не открывает отложенную выборку.",
			Format:      "loom_bundle",
		},
		pointintimelab.Fixture,
	},
	"warehouse-csv-xlsx": {
		managedGalleryMeta{
			Label:       "CSV → отчёт XLSX",
			Kind:        "Таблицы · текст .loom",
			Description: "Проверяет строгий CSV склада и собирает лист Inventory с точными артикулами и количеством.",
			Help:        "Заголовок: sku,description,quantity,location. Количество проверяется как int64, артикулы сохраняются текстом с ведущими нулями. Локальный UTF-8 CSV до 128 КиБ подставляется без отправки; требуется ручной Preview. Готовый файл сохраняйте кнопкой «Скачать XLSX».",
			Format:      "loom_bundle",
		},
		warehousecsvxlsx.Fixture,
	},
	"wall-minute-preview": {
		managedGalleryMeta{
			Label:       "Проверить, существует ли заданная минута на местных часах",
			Kind:        "Календарь · текст .loom",
			Description: "По явной таблице смещений показывает ноль, одну или две соответствующие минуты UTC.",
			Help:        "В учебной таблице при 02:30 одна дата неоднозначна, а на другой такой минуты нет. Измените minute_of_day со 150 на 180 и вручную нажмите Preview. Неполное покрытие таблицы даёт ошибку, а не статус «минуты нет». Часовые зоны не определяются; расписания не меняются.",
			Format:      "loom",
		},
		wallminutepreview.Fixture,
	},
	"weighted-telemetry-thresholds": {
		managedGalleryMeta{
			Label:       "Сравнить взвешенные показатели по порогам",
			Kind:        "Контроль данных · текст .loom",
			Description: "Две группы измерений, три точные суммы весов и общий вес для каждого порога.",
			Help:        "Задайте две группы измерений и список порогов. Для каждого порога below, equal и above — точные суммы целочисленных весов ниже, на уровне и выше порога. total — сумма весов своей группы, не число записей. Порядок и повторения порогов сохраняются. Это не проценты и не интерпретация результатов.",
			Format:      "loom",
		},
		weightedtelemetrythresholds.Fixture,
	},
	"catalog-tag-overlap": {
		managedGalleryMeta{
			Label:       "Сравнить совпадение тегов каталога",
			Kind:        "Контроль данных · текст .loom",
			Description: "Ранжирует заданные записи по точной доле общих тегов среди уникальных тегов запроса и записи.",
			Help:        "Учебный каталог: повторные теги считаются один раз, различия регистра и пробелы сохраняются. Результат содержит точные shared/union, без округления; равные доли идут в порядке входных строк, без общих тегов строки пропускаются. Можно подставить свои локальные записи и теги. Формула не выбирает, ничего не скачивает и не объединяет.",
			Format:      "loom",
		},
		catalogtagoverlap.Fixture,
	},
	"calendar-snapshot-compare": {
		managedGalleryMeta{
			Label:       "Сверить две локальные выгрузки календаря",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сопоставляет события двух локальных файлов iCalendar по UID. Ничего не меняет.",
			Help:        "В инспекторе подставьте два локальных UTF-8 файла .ics отдельно в before_ics и after_ics. Preview сравнит записи по UID. Если события нет во второй выгрузке, это не подтверждает его отмену. Дата конца события на весь день исключается; повторения и локальные часовые пояса не поддерживаются. Календарь не изменяется.",
			Format:      "loom",
		},
		calendarsnapshotcompare.Fixture,
	},
	"text-xlsx-report": {
		managedGalleryMeta{
			Label:       "Собрать текстовый отчёт XLSX",
			Kind:        "Таблицы · текст .loom",
			Description: "Экспортирует записи в один лист XLSX: сохраняет ведущие нули, пробелы и текст, похожий на формулу.",
			Help:        "Укажите имя листа, порядок столбцов и строки. Значения ячеек — строки или null; пустая строка и отсутствующая ячейка различаются. Preview не открывает таблицу и ничего не сохраняет. Нажмите «Скачать XLSX», чтобы получить файл.",
			Format:      "loom",
		},
		textxlsxreport.Fixture,
	},
	"typed-dsv-cell-audit": {
		managedGalleryMeta{
			Label:       "Найти ошибки типов в таблице",
			Kind:        "Таблицы · текст .loom",
			Description: "Показывает число ячеек неверного типа и их координаты, не возвращая содержимое.",
			Help:        "В учебном примере три записи и три ошибки в двух записях. Нажмите Preview: при example_limit=2 видны только первые две ошибки. record и field считают записи и поля с единицы; line и byte_column указывают на начало поля в исходном тексте. Формула не исправляет таблицу.",
			Format:      "loom",
		},
		typeddsvcellaudit.Fixture,
	},
	"typed-xml-import": {
		managedGalleryMeta{
			Label:       "Импортировать типизированные записи из XML",
			Kind:        "Контроль данных · текст .loom",
			Description: "Читает XML по заданным именам, порядку полей и типам; проверяет повторный импорт.",
			Help:        "Подставьте локальный XML-файл в текстовый вход через инспектор. Этот пример ожидает корень items, строки item и поля id, active, label в таком порядке. Чтобы подготовить файл в примере экспорта XML, задайте те же имена и типы int64, bool и string. Формула читает записи, экспортирует их в XML и повторно читает для проверки. Экранированные переносы сохраняются. Studio не отображает XML как разметку и не читает внешние источники.",
			Format:      "loom",
		},
		typedxmlimport.Fixture,
	},
	"state-timeline-compare": {
		managedGalleryMeta{
			Label:       "Сравнить фактические и ожидаемые состояния",
			Kind:        "События · текст .loom",
			Description: "Показывает только интервалы, в которых состояние отличается от ожидаемого.",
			Help:        "Задайте общий интервал: начало включено, конец нет. Укажите начальные состояния и два списка событий. Формула строит интервалы и выдаёт только расхождения, с фактическим и ожидаемым состоянием. Пустой список означает совпадение. Точные целые границы смотрите в JSON.",
			Format:      "loom",
		},
		statetimelinecompare.Fixture,
	},
	"full-inventory-reconcile": {
		managedGalleryMeta{
			Label:       "Сверить складские остатки",
			Kind:        "Контроль данных · текст .loom",
			Description: "Показывает совпадения, отсутствующие и неожиданные позиции.",
			Help:        "Сравните учёт и инвентаризацию по двум полям. Отсутствующую запись формула показывает как null, а не нулевой остаток.",
			Format:      "loom",
		},
		fullinventoryreconcile.Fixture,
	},
	"cpio-newc-roundtrip": {
		managedGalleryMeta{
			Label:       "Собрать архив CPIO и проверить содержимое",
			Kind:        "Архивы · текст .loom",
			Description: "Собирает архив newc в памяти, перечисляет записи и читает выбранные двоичный и текстовый файлы.",
			Help:        "Нажмите Preview: учебный архив содержит каталог, пустой файл, пять двоичных байтов и текстовую записку. Архив выводится в Base64. Формула не сохраняет и не извлекает файлы на диск.",
			Format:      "loom",
		},
		cpionewcroundtrip.Fixture,
	},
	"bipartite-candidate-audit": {
		managedGalleryMeta{
			Label:       "Проверить кандидатов на сопоставление",
			Kind:        "Качество данных · текст .loom",
			Description: "Показывает конкурирующие связи между двумя списками и элементы без кандидатов.",
			Help:        "Проверяет только переданные связи. Взаимно единственный вариант не доказывает совпадение. Формула не выбирает пары и не объединяет записи.",
			Format:      "loom",
		},
		bipartitecandidateaudit.Fixture,
	},
	"binary-cpio-newc": {
		managedGalleryMeta{
			Label:       "Посмотреть файлы в архиве CPIO",
			Kind:        "Архивы · текст .loom",
			Description: "Показывает имена и размеры записей newc, читает выбранные текстовый и двоичный файлы в память.",
			Help:        "Нажмите Preview для учебного архива: четыре записи, пять двоичных байтов в Base64 и текстовая записка. Формула не извлекает файлы на диск. Имена и выбранное содержимое ваших файлов могут быть чувствительными.",
			Format:      "loom",
		},
		binarycpionewc.Fixture,
	},
	"portable-path-audit": {
		managedGalleryMeta{
			Label:       "Проверить имена файлов в двух списках",
			Kind:        "Файлы · текст .loom",
			Description: "Два сохранённых списка: повторы, разный регистр и файл на месте папки.",
			Help:        "Нажмите Preview, чтобы сравнить учебные отчёты. В результатах только номера строк. Формула не открывает файлы и не проверяет работу на конкретном диске.",
			Format:      "loom",
		},
		portablepathaudit.Fixture,
	},
	"record-contract-audit": {
		managedGalleryMeta{
			Label:       "Проверить поля и суммы записей",
			Kind:        "Таблицы · текст .loom",
			Description: "Отдельно проверяет, какие поля заполнены, и сходятся ли целочисленные границы и суммы.",
			Help:        "Нажмите Preview: в каждом из двух учебных отчётов четыре нарушения в двух записях. Видны только номера строк, номера правил и тип нарушения. Наличие ключа с null считается присутствием поля, но null не считается целым числом.",
			Format:      "loom",
		},
		recordcontractaudit.Fixture,
	},
	"event-tick-reconciliation": {
		managedGalleryMeta{
			Label:       "Сверить ожидаемые и наблюдаемые события",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сопоставляет отсортированные моменты событий по одному разу, с допусками раннего и позднего наблюдения.",
			Help:        "Вымышленные данные: Preview покажет 5 пар, 1 ожидаемое событие без пары и 2 лишних наблюдения; индексы начинаются с нуля, повторы различаются по индексам. Замените observed 145 на 146: получится 4 пары, 2 без пары и 3 лишних. Допуски включают границы. Выбирается самое раннее подходящее наблюдение, а не ближайшее. Это сверка данных, не доказательство выполнения. События не запускаются и расписания не меняются.",
			Format:      "loom",
		},
		eventtickreconciliation.Fixture,
	},
	"fresh-value-band-runs": {
		managedGalleryMeta{
			Label:       "Найти выходы за диапазон свежих измерений",
			Kind:        "Телеметрия · текст .loom",
			Description: "Разбивает время на участки выше, внутри и ниже заданного диапазона, отдельно от пропусков и устаревших измерений.",
			Help:        "Нажмите Preview: в учебном ряду два отдельных участка выше диапазона. Между ними измерение устарело, поэтому формула не объединяет эти участки. Границы задаёте вы; формула не делает выводов о безопасности.",
			Format:      "loom",
		},
		freshvaluebandruns.Fixture,
	},
	"time-weighted-quantiles": {
		managedGalleryMeta{
			Label:       "Посчитать процентили с учётом времени",
			Kind:        "Телеметрия · текст .loom",
			Description: "Считает процентили по времени действия свежих значений, а не по числу измерений.",
			Help:        "Нажмите Preview: в учебном ряду восемь свежих тактов, четыре устаревших и один без наблюдений. Медиана по свежим тактам равна 0. Пропуски и устаревшие данные в процентили не входят.",
			Format:      "loom",
		},
		timeweightedquantiles.Fixture,
	},
	"saved-release-deadlines": {
		managedGalleryMeta{
			Label:       "Сверить сроки публикаций",
			Kind:        "Аналитика · текст .loom",
			Description: "Сравнивает заданные окна публикации с первой доступной отметкой из сохранённых записей.",
			Help:        "Нажмите Preview: к отметке 9 для одной учебной публикации срок настал, но подтверждения среди переданных записей ещё нет. Видно и то, чего ждать рано. Формула не запускает расписание и не проверяет внешний источник.",
			Format:      "loom",
		},
		savedreleasedeadlines.Fixture,
	},
	"observation-revision-history": {
		managedGalleryMeta{
			Label:       "Посмотреть историю пересмотров измерений",
			Kind:        "Аналитика · текст .loom",
			Description: "Показывает, как менялись значения одного измерения к выбранной отметке времени.",
			Help:        "Нажмите Preview: к отметке 10 видно пять учебных записей, одна из них меняет значение. Публикация с отметкой 11 в результат не попадёт. Формула использует указанные вами отметки доступности и не проверяет их происхождение.",
			Format:      "loom",
		},
		observationrevisionhistory.Fixture,
	},
	"saved-sequence-reconciliation": {
		managedGalleryMeta{
			Label:       "Сверить две копии журнала событий",
			Kind:        "Журналы · текст .loom",
			Description: "Сравнивает записи с одинаковыми номерами и находит номера, которые есть только в одной копии.",
			Help:        "Нажмите Preview для учебных данных: одна запись совпала, три отличаются, по одной есть только слева и справа. Отчёт показывает три первых номера с расхождениями, не раскрывая содержимое. Отсутствие записи в копии не означает, что событие удалили.",
			Format:      "loom",
		},
		savedsequencereconciliation.Fixture,
	},
	"stock-rollforward-audit": {
		managedGalleryMeta{
			Label:       "Сверить остатки и движения",
			Kind:        "Таблицы · текст .loom",
			Description: "Сравнивает начальный остаток с учётом движений и остаток в следующем снимке.",
			Help:        "Нажмите Preview для учебного примера: для кода 0007 начальные 7 минус 4 дают конечные 3. Если остатка в одном из снимков нет, формула не подставляет ноль. Она проверяет только переданные записи и не меняет складские данные.",
			Format:      "loom",
		},
		stockrollforwardaudit.Fixture,
	},
	"dag-path-summary": {
		managedGalleryMeta{
			Label:       "Посчитать маршруты в графе",
			Kind:        "Графы · текст .loom",
			Description: "Считает разные пути между двумя узлами и показывает длину самого короткого и длинного пути в переходах.",
			Help:        "Нажмите Preview: в учебном графе три маршрута от capture до publish-preview. Самый короткий занимает один переход, самый длинный три. Имена узлов служат метками: формула не запускает шаги, не планирует их и не оценивает время или вероятность.",
			Format:      "loom",
		},
		dagpathsummary.Fixture,
	},
	"json-path-profile": {
		managedGalleryMeta{
			Label:       "Посмотреть пути и типы в JSON",
			Kind:        "Документы · текст .loom",
			Description: "Показывает, какие пути встречаются в сохранённом JSON и сколько значений каждого типа найдено.",
			Help:        "Нажмите Preview для учебного JSON: в результате восемь путей. Элементы одного массива считаются вместе, а ключ * остаётся обычным ключом. Значения не выводятся, но сами ключи могут содержать личные данные. Это не схема и не набор JSON Pointer.",
			Format:      "loom",
		},
		jsonpathprofile.Fixture,
	},
	"xml-path-profile": {
		managedGalleryMeta{
			Label:       "Посмотреть структуру XML",
			Kind:        "Документы · текст .loom",
			Description: "Показывает пути элементов и считает, в скольких есть дочерние элементы, атрибуты или текст.",
			Help:        "Нажмите Preview для учебного XML: в результате пять путей. Поле parent указывает на строку родительского пути. Текст и значения атрибутов не выводятся, но имена элементов и пространства имён видны и в ваших файлах могут быть чувствительными. Формула не открывает ссылки и не проверяет схему.",
			Format:      "loom",
		},
		xmlpathprofile.Fixture,
	},
	"xml-attribute-alignment": {
		managedGalleryMeta{
			Label:       "Извлечь статусы из XML",
			Kind:        "Документы · текст .loom",
			Description: "Два открытых атома читают ID и атрибуты с учётом пространства имён.",
			Help:        "Из локального XML извлекает идентификаторы и атрибуты. null означает отсутствие атрибута, пустая строка — что он указан без значения. Сеть не используется.",
			Format:      "loom",
		},
		xmlattributealignment.Fixture,
	},
	"normalized-source-reconcile": {
		managedGalleryMeta{
			Label:       "Сверить статусы из двух выгрузок",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сопоставляет строки из двух выгрузок с учётом названий столбцов и исходных статусов.",
			Help:        "Можно менять строки, столбцы и соответствия статусов. Исходные столбцы видны в before_provenance и after_provenance. «after: null» значит, что строку не наблюдали во второй выгрузке, а не что её продали, закрыли или удалили. Закрытие требует подтверждения во входах. Сайты и реестр не меняются.",
			Format:      "loom",
		},
		normalizedsourcereconcile.Fixture,
	},
	"mail-multipart-inventory": {
		managedGalleryMeta{
			Label:       "Проверить состав сохранённого письма",
			Kind:        "Контроль данных · текст .loom",
			Description: "Показывает типы частей MIME и размер переданного тела каждой части, не распаковывая вложения.",
			Help:        "Подставьте локальный .eml в строгом UTF-8 через Inspect. Preview показывает только тип, назначение и число байтов части в исходном представлении; вложения не декодируются. Исходный текст остаётся во входах; значения шагов могут содержать данные запуска. Шаблон не открывает почтовый ящик и ничего не отправляет.",
			Format:      "loom",
		},
		mailmultipartinventory.Fixture,
	},
	"bea-release-vintages": {
		managedGalleryMeta{
			Label:       "Проверить исторические оценки ВВП",
			Kind:        "Контроль данных · текст .loom",
			Description: "Архивные данные BEA: какие оценки роста реального ВВП США были доступны на выбранные даты.",
			Help:        "Данные BEA сохранены локально. Для 2025-Q2 оценки 3,0%, 3,3% и 3,8% опубликованы 30 июля, 28 августа и 25 сентября. Для Q3 на 27 ноября результата нет: первая оценка 4,3% вышла 23 декабря, затем 4,4% — 22 января 2026 года. Числа во входах — десятые доли процента годового темпа к предыдущему кварталу. Preview использует только сохранённые строки и не открывает сайты.",
			Format:      "loom",
		},
		beareleasevintages.Fixture,
	},
	"equipment-hysteresis": {
		managedGalleryMeta{
			Label:       "Подтвердить устойчивое изменение показаний",
			Kind:        "Контроль данных · текст .loom",
			Description: "Показывает подтверждённые входы и выходы по разным порогам, без реакции на одиночный всплеск.",
			Help:        "В учебном ряду всплеск при t=0 не даёт события. Два показания не ниже 10 подтверждают вход при t=6; значение 6 в промежутке между порогами сохраняет состояние. Два показания не выше 4 подтверждают выход при t=11. since — первое наблюдение пары, at — подтверждение. Это не диагноз или настройка оборудования; Preview не подключается к датчикам.",
			Format:      "loom",
		},
		equipmenthysteresis.Fixture,
	},
	"decimal-capacity-wire": {
		managedGalleryMeta{
			Label:       "Проверить перегрузку без округления чисел",
			Kind:        "Контракты · текст .loom",
			Description: "Считает превышение мощности точно даже для чисел, которые JavaScript не хранит как целые без потерь.",
			Help:        "На входе и выходе числа передаются строками JSON. Внутри формула проверяет запись, преобразует её в int64, считает превышение и снова формирует строки. В учебном примере нагрузка превышает предел ровно на 1. Запись с плюсом или ведущим нулём отклоняется.",
			Format:      "loom_bundle",
		},
		decimalcapacitywire.Fixture,
	},
	"direct-docx-paragraphs": {
		managedGalleryMeta{
			Label:       "Прочитать простые абзацы DOCX",
			Kind:        "Документы · текст .loom",
			Description: "Читает прямые абзацы документа, включая пустые, с точными табуляциями и переносами.",
			Help:        "Учебный DOCX и файлы простого профиля LibreOffice Writer. Inspect → «Подставить DOCX из файла»: файл остаётся в примере этой вкладки до ручного Preview. Только word/document.xml: таблицы и другие неподдерживаемые элементы отклоняются. Документ не открывается, макросы и ссылки не запускаются.",
			Format:      "loom",
		},
		directdocxparagraphs.Fixture,
	},
	"direct-odt-paragraphs": {
		managedGalleryMeta{
			Label:       "Прочитать простые абзацы ODT",
			Kind:        "Документы · текст .loom",
			Description: "Читает простые абзацы из локального ODT, включая пустые, с пробелами, табуляциями и переносами.",
			Help:        "Поддерживается ограниченный профиль простого документа LibreOffice Writer. Inspect → «Подставить ODT из файла»: файл остаётся в примере вкладки до ручного Preview. Читается только content.xml; ссылки и макросы не запускаются.",
			Format:      "loom",
		},
		directodtparagraphs.Fixture,
	},
	"docx-odt-text-parity": {
		managedGalleryMeta{
			Label:       "Проверить текст при переносе DOCX в ODT",
			Kind:        "Документы · текст .loom",
			Description: "Сравнивает прямые абзацы DOCX и ODT по порядку и показывает точный текст отличий.",
			Help:        "Подставьте два файла по отдельности во входы DOCX и ODT. Preview сравнивает абзацы, включая пробелы, табуляции и пустые строки. Равенство текста не означает совпадения оформления. Местные файлы до 192 КиБ каждый остаются в примере вкладки до Preview.",
			Format:      "loom",
		},
		docxodttextparity.Fixture,
	},
	"docx-table-reconciliation": {
		managedGalleryMeta{
			Label:       "Сравнить ячейки таблиц двух DOCX",
			Kind:        "Документы · текст .loom",
			Description: "Читает сохранённые простые таблицы Word и сравнивает текст ячеек по их позициям.",
			Help:        "Два вымышленных DOCX в Base64, не пути к файлам. Preview покажет четыре ячейки в каждом, ID 0007, пустой абзац и многострочную ячейку. Изменена одна позиция 0:1:0. Скопируйте before в after: различий не будет. Поддерживаются только простые прямоугольные таблицы без объединений; сравниваются позиции, а не смысл или перемещения. Формула не открывает документы на диске и не оценивает внешний вид.",
			Format:      "loom",
		},
		docxtablereconciliation.Fixture,
	},
	"docx-paragraph-revisions": {
		managedGalleryMeta{
			Label:       "Сравнить абзацы двух DOCX",
			Kind:        "Документы · текст .loom",
			Description: "Сравнивает последовательности прямых абзацев и показывает добавленные, удалённые и совпавшие фрагменты.",
			Help:        "Входы «До» и «После» подставляются отдельно из локальных DOCX. Пустой абзац не равен отсутствующему, перенос строки внутри абзаца сохраняется. Это сравнение текста, не оформления. Только ограниченный профиль прямых абзацев; макросы и ссылки не запускаются.",
			Format:      "loom_bundle",
		},
		docxparagraphrevisions.Fixture,
	},
	"equipment-drift-signal": {
		managedGalleryMeta{
			Label:       "Обнаружить накопленный дрейф показаний",
			Kind:        "Контроль данных · текст .loom",
			Description: "Находит первый сигнал, когда небольшие отклонения от целевого уровня накапливаются.",
			Help:        "В учебном примере цель 100, допуск 1, порог накопления 6. Для показаний 100, 102, 103, 104 накопление вверх равно 0, 1, 3, 6: сигнал на четвёртом измерении (t=9), хотя ни одно показание само не отклоняется на 6. Через Inspect можно подставить локальные записи с возрастающим at и целым value. Это сигнал, а не диагноз или калибровка; оборудование не подключается.",
			Format:      "loom",
		},
		equipmentdriftsignal.Fixture,
	},
	"local-eml-report": {
		managedGalleryMeta{
			Label:       "Собрать локальный текстовый отчёт EML",
			Kind:        "Документы · текст .loom",
			Description: "Формирует локальный EML из темы и обычного текста, затем проверяет тип и точность текста.",
			Help:        "Редактируйте тему и тело. Preview только готовит и проверяет файл. «Скачать EML» сохраняет его локально. Это заготовка отчёта без получателей и вложений; ничего не отправляется, почтовая программа не открывается.",
			Format:      "loom",
		},
		localemlreport.Fixture,
	},
	"local-search-areas": {
		managedGalleryMeta{
			Label:       "Проверить точки по нескольким зонам поиска",
			Kind:        "Геоданные · текст .loom",
			Description: "Показывает, в какие зоны попала каждая точка и из каких её исключил внутренний контур.",
			Help:        "Две учебные зоны пересекаются. Точка может попасть в обе; исключение для одной зоны не отменяет попадания в другую. Внешняя граница включается, граница исключения нет. На входе целые координаты E6; поиска объявлений и проверки покрытия нет.",
			Format:      "loom",
		},
		localsearchareas.Fixture,
	},
	"mono-pcm16-summary": {
		managedGalleryMeta{
			Label:       "Проверить отсчёты моно WAV",
			Kind:        "Аудио · текст .loom",
			Description: "Показывает точные характеристики сохранённого WAV PCM16: частоту, отсчёты, пик и длительность.",
			Help:        "Нажмите «Инспектировать формулу», затем Preview. Вход data — WAV в Base64; пример можно менять в JSON. Длительность в секундах дана точной дробью. Число отсчётов на −32768 и 32767 относится к значениям, а не доказывает клиппинг. Studio не воспроизводит звук.",
			Format:      "loom",
		},
		monopcm16summary.Fixture,
	},
	"local-wav-clip": {
		managedGalleryMeta{
			Label:       "Вырезать точный фрагмент WAV",
			Kind:        "Аудио · текст .loom",
			Description: "Показывает параметры локального PCM16 WAV и сохраняет выбранные кадры в новый файл без перекодирования.",
			Help:        "Учебный звук не воспроизводится. Выберите локальный PCM16 WAV до 192 КиБ или используйте пример. Задайте начало и конец в кадрах, с нуля; конечный кадр не входит. Подстановка остаётся во вкладке до ручного Preview. Источник не изменяется.",
			Format:      "loom",
		},
		localpcm16excerpt.Fixture,
	},
	"local-syslog-summary": {
		managedGalleryMeta{
			Label:       "Подсчитать записи локального журнала",
			Kind:        "Контроль данных · текст .loom",
			Description: "Считает записи в заданном окне UTC по приложению, категории facility и важности.",
			Help:        "Через инспектор можно подставить локальный UTF-8 файл. Обе границы окна UTC включаются. Итог не показывает хосты и сообщения, но они есть во входах и могут быть видны в значениях шагов. Это не анонимизация. По сети ничего не собирается.",
			Format:      "loom",
		},
		localsyslogsummary.Fixture,
	},
	"paired-classification-transitions": {
		managedGalleryMeta{
			Label:       "Сравнить решения двух классификаторов",
			Kind:        "Аналитика · текст .loom",
			Description: "Показывает, где на одних и тех же примерах права только одна версия, а где ошибаются обе.",
			Help:        "Задайте допустимые классы и сопоставьте оба ответа с вашей разметкой. Номера несовпадающих ответов начинаются с 0. Формула не проверяет разметку и не выбирает победителя.",
			Format:      "loom",
		},
		pairedclassificationtransitions.Fixture,
	},
	"paired-order-agreement": {
		managedGalleryMeta{
			Label:       "Сравнить два порядка оценок",
			Kind:        "Аналитика · текст .loom",
			Description: "Показывает, как часто два набора оценок упорядочивают одни и те же наблюдения одинаково.",
			Help:        "Нажмите Preview для учебного примера: из десяти пар одна совпадает по порядку, четыре расходятся, а в пяти есть равные оценки. Итог −3/5 рассчитан только по парам без равенства. Формула не проверяет значимость и не строит прогноз.",
			Format:      "loom",
		},
		pairedorderagreement.Fixture,
	},
	"parcel-invoice-audit": {
		managedGalleryMeta{
			Label:       "Сверить счёт за посылку",
			Kind:        "Контроль данных · текст .loom",
			Description: "Вычисляет объёмный и оплачиваемый вес, стоимость по заданному тарифу и разницу со счётом.",
			Help:        "Проверьте размеры (мм), фактическую массу (г), учебный тариф и выставленную сумму. Шаги явно показывают расчёт веса и денежной разницы в minor — минимальных единицах валюты. В учебном примере счёт выше расчёта на 90 центов. Условия не являются тарифом перевозчика; Preview никуда не отправляет данные и ничего не оплачивает.",
			Format:      "loom",
		},
		parcelbilling.InvoiceAuditFixture,
	},
	"partition-isolation": {
		managedGalleryMeta{
			Label:       "Проверить пересечения между выборками",
			Kind:        "Качество данных · текст .loom",
			Description: "Ищет группы связанных записей, попавших в разные заранее заданные выборки.",
			Help:        "Учитывает цепочки связей по явно заданным идентификаторам. Отчёт не меняет разбивку и не доказывает независимость выборок.",
			Format:      "loom",
		},
		partitionisolation.Fixture,
	},
	"pcm16-level-clip": {
		managedGalleryMeta{
			Label:       "Найти и вырезать первый громкий участок WAV",
			Kind:        "Аудио · текст .loom",
			Description: "Измеряет пик в каждом окне и вырезает первое окно с пиком строго выше заданного порога.",
			Help:        "Локальный PCM16 WAV до 192 КиБ. Размер окна указывается в кадрах, порог — в единицах амплитуды PCM16. Если ни одно окно не подходит, фрагмент не создаётся. Это не измерение воспринимаемой громкости. Подстановка не отправляет и не воспроизводит файл; нужен ручной Preview.",
			Format:      "loom_bundle",
		},
		pcm16levelclip.Fixture,
	},
	"plain-docx-report": {
		managedGalleryMeta{
			Label:       "Собрать текстовый отчёт DOCX",
			Kind:        "Документы · текст .loom",
			Description: "Создаёт DOCX из списка абзацев и проверяет их точность обратным чтением.",
			Help:        "Вводите абзацы по порядку. Пустая строка создаёт пустой абзац; LF и табуляция внутри текста сохраняются. Preview не открывает редактор документов. «Скачать DOCX» сохраняет только проверенный файл, без макросов, полей и гиперссылок.",
			Format:      "loom",
		},
		plaindocxreport.Fixture,
	},
	"probability-calibration-review": {
		managedGalleryMeta{
			Label:       "Сравнить оценки вероятностей",
			Kind:        "Анализ данных · текст .loom",
			Description: "Сравнивает ранжирование (AUC) и среднюю квадратичную ошибку вероятностей (Brier) по сохранённым исходам.",
			Help:        "Вымышленные данные: две пары прогнозов 20/80 и 40/60 при масштабе 100. Preview покажет AUC 1/1 у обоих, Brier 1/25 и 4/25. Замените candidate score 40 на 50: Brier станет 41/200, AUC останется 1/1. В интервалах видно число прогнозов и долю положительных исходов; пустые дают null. Это только сравнение внесённых данных, не обучение или выбор победителя, не прогноз доходности.",
			Format:      "loom",
		},
		probabilitycalibrationreview.Fixture,
	},
	"prometheus-snapshot-diff": {
		managedGalleryMeta{
			Label:       "Сверить два сохранённых снимка метрик",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает два локальных текста Prometheus по имени метрики и точному набору меток.",
			Help:        "Через Inspect подставьте UTF-8 файлы отдельно в before и after. Сравнение буквальное: 1.00 и 1e0 считаются различием, порядок меток не влияет, пустая метка отличается от отсутствующей. Время не сравнивается. Метки отображаются в результате, адреса и доступ к серверам не нужны. Это пример для небольших сохранённых снимков; Preview ничего не собирает.",
			Format:      "loom_bundle",
		},
		prometheussnapshotdiff.Fixture,
	},
	"maintenance-calendar-export": {
		managedGalleryMeta{
			Label:       "Скачать повторяющиеся даты работ в ICS",
			Kind:        "Контроль данных · текст .loom",
			Description: "Строит учебные даты по правилу повтора, исключает праздники и формирует локальный файл iCalendar.",
			Help:        "Preview считает даты на весь день и выдаёт точный текст ICS; скачать его можно отдельно. В примере получаются 6, 10 и 20 января, а 8 января исключено. Правило, исключения, название и метка времени заданы во входах. Файл не импортируется в календарь и никуда не отправляется.",
			Format:      "loom_bundle",
		},
		maintenancecalendarexport.Fixture,
	},
	"maintenance-cost-assignment": {
		managedGalleryMeta{
			Label:       "Распределить работы с минимальной стоимостью",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сначала находит максимальное число допустимых пар, затем среди них выбирает наименьшую суммарную стоимость.",
			Help:        "В учебном примере первая свободная дешёвая пара для компрессора приводит к стоимости 91. Формула находит те же две работы за 4 и показывает незанятые позиции. Стоимость — целые условные единицы из входных данных, а не рассчитанный тариф или приоритет. Preview ничего не бронирует.",
			Format:      "loom",
		},
		maintenancecostassignment.Fixture,
	},
	"maintenance-slot-assignment": {
		managedGalleryMeta{
			Label:       "Распределить работы по доступным окнам",
			Kind:        "Планирование · текст .loom",
			Description: "Подбирает максимум пар из разрешённых связей и показывает работы и окна без пары.",
			Help:        "jobs и slots — списки работ и окон, eligibility — разрешённые пары left/right. Preview распределяет компрессор на 10:00 и проверку панели на 09:00: иначе проверка останется без окна. Добавьте пару vent-filter → 11:00, чтобы увидеть три назначения. Смотрите assignment.pairs, unmatched_left и unmatched_right. Формула не учитывает веса, приоритеты и ничего не бронирует.",
			Format:      "loom",
		},
		maintenanceslotassignment.Fixture,
	},
	"zip-content-reconciliation": {
		managedGalleryMeta{
			Label:       "Сравнить содержимое двух ZIP",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сверяет SHA-256 содержимого логических файлов ZIP, даже если размеры и CRC32 совпадают.",
			Help:        "Два вымышленных ZIP в Base64, не пути к файлам. Preview покажет добавление, изменение changed.bin при одинаковом CRC32 и размере, и отсутствие removed.bin. Скопируйте значение before в after: изменений не будет. Сравниваются байты, выбранные центральным каталогом ZIP; не весь архив и не его подлинность. Локальные заголовки не сверяются; безопасная распаковка не гарантируется. Формула ничего не извлекает, не выполняет и не записывает.",
			Format:      "loom",
		},
		zipcontentreconciliation.Fixture,
	},
	"typed-table-header-alignment": {
		managedGalleryMeta{
			Label:       "Объединить таблицы с разными заголовками",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сверяет явные соответствия заголовков, проверяет типы и объединяет два CSV.",
			Help:        "Два CSV вымышленных поставщиков. Preview вернёт четыре строки, точные границы int64, строковые ID с ведущими нулями и единый CSV. Измените ID 0007 на 0008 в left_csv. Незнакомые, пропущенные или неоднозначные заголовки не допускают слияния. Формула не угадывает синонимы, не удаляет дубликаты и не записывает файлы.",
			Format:      "loom",
		},
		typedtableheaderalignment.Fixture,
	},
	"json-leaf-inventory": {
		managedGalleryMeta{
			Label:       "Извлечь все поля вложенного JSON",
			Kind:        "Контроль данных · текст .loom",
			Description: "Строит список конкретных JSON Pointer, типов и значений из незнакомого отчёта.",
			Help:        "Вымышленные данные двух источников. Preview вернёт 14 конечных значений, из них 6 строковых. Идентификатор 0007 остаётся строкой, максимальный int64 — точным числом. Измените цену 2890001 на 2890002 в report_text и запустите снова. Сохранены null, пустые массивы и объекты. Формула не загружает отчёт и не подтверждает его происхождение.",
			Format:      "loom",
		},
		jsonleafinventory.Fixture,
	},
	"temporal-split-audit": {
		managedGalleryMeta{
			Label:       "Проверить разделение исторических данных",
			Kind:        "Контроль данных · текст .loom",
			Description: "Проверяет пересечения периодов, общие ID и доступность данных на момент решения.",
			Help:        "Вымышленные данные: 61 шаг из атомов. Preview выявит два пересечения, один общий ID, позднюю доступность и две ошибки порядка периодов. Измените available=15 на 14 в третьей строке: ошибка доступности исчезнет, разбиение останется непригодным. Оценки доходности нет. Формула не доказывает происхождение данных и полноту окон.",
			Format:      "loom",
		},
		temporalsplitaudit.Fixture,
	},
	"paired-sign-test": {
		managedGalleryMeta{
			Label:       "Сравнить парные измерения по знакам",
			Kind:        "Анализ данных · текст .loom",
			Description: "Считает направления различий и точную двустороннюю вероятность при независимых равновероятных знаках.",
			Help:        "Двенадцать вымышленных пар: Preview рассчитает 8 увеличений, 2 уменьшения, 2 равных и вероятность 7/64. Измените right первой пары на left и запустите снова: получится 23/128. Равные пары не входят в расчёт. Независимость знаков не проверяется; результат не выбирает победителя и не прогнозирует доходность.",
			Format:      "loom",
		},
		pairedsigntest.Fixture,
	},
	"session-bucket-audit": {
		managedGalleryMeta{
			Label:       "Проверить полноту временных интервалов",
			Kind:        "Контроль данных · текст .loom",
			Description: "Различает смешанный, полный и пустой интервалы на заданной сетке наблюдений.",
			Help:        "Учебные данные: 30 минутных наблюдений, три интервала по 15 минут. Preview покажет 10, 15 и 0 совпадений с сессией; только второй интервал полный. Удалите одну строку второго интервала и перезапустите: он станет неполным. Входные времена — UTC в секундах; календарная и торговая даты проверяются отдельно. Формула не загружает котировки и не доказывает корректность календаря или доходность.",
			Format:      "loom",
		},
		sessionbucketaudit.Fixture,
	},
	"robust-calibration-slope": {
		managedGalleryMeta{
			Label:       "Сравнить два способа расчёта наклона",
			Kind:        "Анализ данных · текст .loom",
			Description: "Сравнивает медиану попарных наклонов с методом наименьших квадратов.",
			Help:        "Пять вымышленных измерений. Открытие не запускает формулу. После нажатия Preview медиана десяти попарных наклонов даст 2/1, а метод наименьших квадратов — 102/5. Оба результата — оценки, а не диагноз и не указание на ошибочный замер.",
			Format:      "loom",
		},
		robustcalibrationslope.Fixture,
	},
	"recurring-wall-minute-review": {
		managedGalleryMeta{
			Label:       "Проверить местное время повторяющихся событий",
			Kind:        "Календарь · текст .loom",
			Description: "Объясняет, почему учебная дата пропущена или какие моменты UTC подходят для одной местной минуты.",
			Help:        "При fold_policy=earlier выбирается первый вариант UTC; later выбирает второй, both сохраняет оба. При gap_policy=skip пропуск остаётся отдельной строкой отчёта. Меняйте политику и вручную нажимайте Preview. Используется только явная учебная таблица смещений; события и расписания не создаются. Неполное покрытие даёт ошибку, а не пропуск.",
			Format:      "loom_bundle",
		},
		recurringwallminutereview.Fixture,
	},
	"recurring-maintenance-assignment": {
		managedGalleryMeta{
			Label:       "Распределить работы по датам с учётом праздников",
			Kind:        "Контроль данных · текст .loom",
			Description: "Строит даты по правилу повтора, исключает указанные праздники и предлагает максимальное число назначений.",
			Help:        "Учебный календарь: фильтр подходит только на 6 января, сигнализация — на 6 или 7. Проверка счётчика подходит только на праздник 8 января и остаётся без даты; исключённая связь видна отдельно. Формула сначала проверяет все связи, даже праздничные, затем ищет назначения. Правила и входы редактируются. Preview не бронирует работу и не меняет календарь.",
			Format:      "loom",
		},
		recurringmaintenanceassignment.Fixture,
	},
	"source-agreement-audit": {
		managedGalleryMeta{
			Label:       "Сверить значения из нескольких источников",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает одно поле по заранее заданному общему ключу и показывает, какие значения и строки не были предоставлены.",
			Help:        "Задайте общий ключ заранее и перечислите источники. Preview отличает известное значение, явный null, отсутствующее поле и отсутствие записи. Согласие относится только к известным значениям. В учебном примере 9007199254740992 и 9007199254740993 не равны. Формула не сопоставляет объекты, не выбирает, какой источник верен, и не подтверждает продажу или полноту. К сайтам не обращается.",
			Format:      "loom",
		},
		sourceagreementaudit.Fixture,
	},
	"snapshot-field-audit": {
		managedGalleryMeta{
			Label:       "Найти, какие поля изменились в двух выгрузках",
			Kind:        "Контроль данных · текст .loom",
			Description: "Показывает изменения выбранных полей общих записей: ключ, вид изменения и точные значения до и после.",
			Help:        "Подставьте две выгрузки и при необходимости измените список fields во втором шаге. Явный null отличается от отсутствующего поля. Записи, которых нет в одной выгрузке, не попадают в этот отчёт: он не означает продажу или удаление. Preview сравнивает только внесённые данные, без сети и записи.",
			Format:      "loom",
		},
		snapshotfieldaudit.Fixture,
	},
	"snapshot-field-summary": {
		managedGalleryMeta{
			Label:       "Подсчитать изменения полей в двух выгрузках",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает записи по ключу и выводит счётчики без исходных значений.",
			Help:        "Выберите ключ и поля, затем подставьте массивы до и после. Добавленные и исчезнувшие строки считаются отдельно. Отсутствующее поле и явный null различаются. Итог содержит имена выбранных полей и счётчики, без исходных идентификаторов и значений.",
			Format:      "loom",
		},
		snapshotfieldsummary.Fixture,
	},
	"sqlite-foreign-key-audit": {
		managedGalleryMeta{
			Label:       "Сверить внешние ключи SQLite",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сравнивает сохранённые строки PRAGMA foreign_key_list с именами таблиц, без подключения к БД.",
			Help:        "Учебный снимок из SQLite в памяти: CASCADE исчез, RESTRICT появился. Сравнивайте один и тот же набор таблиц. Неполный снимок не доказывает удаление ключа. Preview не открывает БД, не выполняет SQL и не предлагает миграцию.",
			Format:      "loom",
		},
		sqliteforeignkeyaudit.Fixture,
	},
	"sqlite-query-plan-review": {
		managedGalleryMeta{
			Label:       "Сравнить сохранённые планы SQLite",
			Kind:        "Контроль данных · текст .loom",
			Description: "Показывает дерево строк EXPLAIN QUERY PLAN и различия буквальных меток, без выполнения SQL.",
			Help:        "Вымышленные данные из SQLite в памяти: baseline и candidate — сохранённые строки id, parent, notused, detail; parent=0 у корня. Preview покажет метки SCAN и USE TEMP B-TREE до изменения и SEARCH после. Замените detail в candidate на SCAN inventory: останется одно отличие в changed_labels. Это сравнение текста без учёта ID, а не оценка скорости. Формула не открывает БД, не выполняет SQL, не проверяет подлинность снимка.",
			Format:      "loom",
		},
		sqlitequeryplanreview.Fixture,
	},
	"sqlite-schema-audit": {
		managedGalleryMeta{
			Label:       "Сверить структуру SQLite по двум снимкам",
			Kind:        "Контроль данных · текст .loom",
			Description: "Сопоставляет сохранённые описания столбцов и показывает изменения с данными до и после.",
			Help:        "Подставьте два JSON-массива строк PRAGMA table_xinfo с именем таблицы, используя одинаковый набор таблиц. Формула не открывает БД. Флаги и SQL-выражения DEFAULT показаны как метаданные, без выполнения и без вывода о совместимости.",
			Format:      "loom",
		},
		sqliteschemaaudit.Fixture,
	},
	"stereo-pcm16-balance": {
		managedGalleryMeta{
			Label:       "Проверить баланс двух каналов WAV",
			Kind:        "Аудио · текст .loom",
			Description: "Показывает пики и суммы квадратов для каждого из двух каналов в порядке записи.",
			Help:        "В учебном WAV пять кадров. Укажите window_frames (например, 2, 3 или 1) и нажмите Preview. Начало окна включено, конец исключён. Сумма квадратов (L+R) показывает в том числе компенсацию противоположных отсчётов; это не децибелы. Только метаданные и числа: без воспроизведения, доступа к аудиоустройствам или выдачи аудиофайла.",
			Format:      "loom",
		},
		stereopcm16balance.Fixture,
	},
}
