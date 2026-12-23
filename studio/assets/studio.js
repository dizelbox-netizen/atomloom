"use strict";

const SAMPLE_FORMULA = [
  "{",
  '  "schema": 1,',
  '  "name": "studio_text_demo",',
  '  "inputs": {"text": "string"},',
  '  "steps": [',
  '    {"id": "trimmed", "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.text"}}},',
  '    {"id": "count", "use": "text.rune_count@1.0.0", "with": {"text": {"ref": "steps.trimmed"}}}',
  "  ],",
  '  "outputs": {"trimmed": {"ref": "steps.trimmed"}, "count": {"ref": "steps.count"}}',
  "}",
].join("\n");

const SAMPLE_INPUTS = '{\n  "text": "  Привет 🧪  "\n}';
const BUILTIN_EXAMPLES = new Map([
  ["unicode", {
    formula: SAMPLE_FORMULA,
    inputs: SAMPLE_INPUTS,
    help: "Trim surrounding space and count Unicode code points in synthetic text.",
    status: "Demo loaded. Inspect or preview to begin.",
  }],
  ["int64", {
    formula: `{
  "schema": 1,
  "name": "studio_inventory_demo",
  "inputs": {"count": "int64"},
  "steps": [
    {"id":"incremented","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.count"},"right":{"value":1}}}
  ],
  "outputs": {"count":{"ref":"steps.incremented"}}
}`,
    inputs: '{\n  "count": 9223372036854775806\n}',
    help: "Add one to a synthetic count just below the int64 maximum. No rounding is applied.",
    status: "Exact int64 example loaded. Preview to see the incremented count.",
  }],
  ["money", {
    formula: `{
  "schema": 1,
  "name": "studio_allocation_demo",
  "inputs": {"amount": "money", "weights": "array"},
  "steps": [
    {"id":"shares","use":"money.allocate@1.0.0","with":{"amount":{"ref":"inputs.amount"},"weights":{"ref":"inputs.weights"}}}
  ],
  "outputs": {"shares":{"ref":"steps.shares"}}
}`,
    inputs: '{\n  "amount": {"currency":"RUB","minor":5},\n  "weights": [1,1,1]\n}',
    help: "Split five synthetic minor units between three equal weights and keep the total exact.",
    status: "Money allocation example loaded. Preview to see the three shares.",
  }],
]);
const FORMULA_LIMIT = 256 * 1024;
const INPUT_LIMIT = 512 * 1024;
const REQUEST_LIMIT = 1024 * 1024;
const PREVIEW_WAIT_MS = 8000;

const CURATED_EXAMPLE_NOTES = new Map([
  ["inventory-loss", {
    help: "Текстовая формула .loom: находит максимум снижения запаса и сравнивает локальные окна.",
    status: "Текст .loom открыт. Проверка и просмотр работают в этом же редакторе.",
  }],
  ["kirov-live", {
    help: "Рабочая формула: два открытых каталога, один местный реестр.",
    status: "Формула открыта в редакторе. Запуск не выполнялся.",
  }],
  ["house-kirov-prepared", {
    help: "Заполнены примерный регион и найденные публичные ориентиры. Авито не получен; объявления Циана не подтверждены.",
    status: "Контур и кандидаты подставлены. Запуск только вручную, запросов к сайтам нет.",
  }],

  ["house-polygon-registry", {
    help: "Строит реестр домов по пользовательскому полигону из двух предоставленных снимков. Источники не опрашивает.",
    status: "Формула открыта. Входов пока нет; ничего не запущено.",
  }],
  ["listings-html-workflow", {
    help: "Extract synthetic HTML cards, parse exact prices and update a preview registry. The partial snapshot leaves an unseen listing active. No website is contacted.",
    status: "HTML listings example loaded. Preview to see new listings and the retained registry.",
  }],
  ["new-open-items", {
    help: "Compare two synthetic task lists. A was already open, C is new, and B reopened. No real tasks are changed.",
    status: "Newly open items loaded. Preview to find the two newly open tasks.",
  }],
  ["fixedwidth-audit", {
    help: "Read fixed-width synthetic records and see exactly which lines have encoding or width problems.",
    status: "Fixed-width audit loaded. Preview for rows and diagnostics.",
  }],
  ["address-pair-review", {
    help: "На подготовленных карточках проверяет полигон, адрес и близость координат. Реестр не меняется.",
    status: "Пример совпадений загружен. В блоках виден каждый шаг проверки.",
  }],
  ["sqlite-prepare-batch", {
    help: "Редактируйте строки, фильтры и размер страницы. На выходе два SQL-запроса с отдельными параметрами; соединение с базой не открывается.",
    status: "Формула SQLite загружена. Предпросмотр только подготовит запросы.",
  }],
  ["dsv-delimiter-audit", {
    help: "Задайте заголовки в нужном порядке, типы столбцов и варианты разделителя. Проверяются кавычки, число и типы полей. В отчёте unique означает одно совпадение, ambiguous — несколько, none — ни одного. Даже единственный вариант не выбирается автоматически, и содержимое строк не возвращается.",
    status: "Пример проверки разделителя открыт. Входной текст, типы и варианты можно изменить. Для проверки нажмите Preview.",
  }],
  ["delimited-table-transfer", {
    help: "Первый атом читает TSV по схеме, второй выводит строки с точкой с запятой. На выходе и JSON-записи с типами, и готовый текст таблицы.",
    status: "Шаблон таблицы открыт. Preview выполнит только локальное преобразование.",
  }],
  ["column-text-audit", {
    help: "Укажите JSON-записи и список столбцов. Формула отдельно считает пропущенные поля, null, пустой текст и другие особенности; TSV здесь не используется, чтобы не потерять эти различия.",
    status: "Проверка текста загружена. Входы и формулу можно править независимо.",
  }],
  ["png-contact-sheet", {
    help: "Укажите массив tiles: PNG одинакового размера в Base64, до 16 плиток, и число столбцов columns. Плитки идут слева направо в порядке массива, без масштабирования; пустые клетки прозрачны. Выход RGBA16: исходные 8-битные значения умножаются на 257. Studio принимает входной JSON до 512 КиБ с учётом Base64. PNG можно скачать после Preview, но Studio не показывает картинку.",
    status: "Шаблон сетки PNG открыт. Измените массив плиток или число столбцов и нажмите Preview для локального расчёта.",
  }],
  ["png-preparation", {
    help: "Первый атом поворачивает PNG по часовой стрелке, второй обрезает его по координатам уже повёрнутого изображения, третий пропорционально вписывает результат в рамку. При изменении размера используется RGBA8: полный конвейер не гарантирует сохранения 16-битных каналов. Preview возвращает Base64 и позволяет скачать PNG, не отображая картинку.",
    status: "Шаблон подготовки PNG открыт. Измените угол, область или рамку и нажмите Preview для локального расчёта.",
  }],
  ["png-pixel-crop", {
    help: "Укажите x и y с нуля, ширину и высоту в пикселях исходного PNG. Прямоугольник должен целиком помещаться в изображении. Пиксели копируются без масштабирования или интерполяции; исходные метаданные не сохраняются. Preview возвращает PNG в Base64, его можно скачать, но Studio не показывает само изображение.",
    status: "Пример обрезки PNG открыт. Измените координаты и нажмите Preview для локального расчёта.",
  }],
  ["raster-pixel-resize", {
    help: "Задайте рамку и разрешение на увеличение в формуле. Один атом меняет размер PNG, второй проверяет ширину и высоту результата. Результат — PNG в Base64 и размеры в JSON, не картинка предпросмотра.",
    status: "Пример PNG загружен. После Preview можно скачать PNG или посмотреть размеры и Base64.",
  }],
  ["typed-column-aliases", {
    help: 'Меняйте таблицу псевдонимов aliases в Sample inputs JSON. Текст «1», число 1, явный null и отсутствующее поле не смешиваются. Исходный столбец сохраняется. При missing = "omit" новый столбец не добавляется для неизвестного или отсутствующего кода; "error" отклоняет такие строки. Точные числа видны в исходном JSON и при скачивании.',
    status: "Пример сопоставления кодов загружен. Формула и входы редактируются; для расчёта нажмите Preview.",
  }],
  ["nested-record-projection", {
    help: "Первый атом извлекает вложенные поля по JSON Pointer, второй считает найденные значения, явные null и отсутствующие пути. Меняйте карту columns в обоих шагах .loom и записи в Sample inputs JSON. При missing = \"omit\" пропуск не попадает в строку, а null сохраняется; \"error\" отклоняет пропуск. Точные числа доступны в исходном JSON и при скачивании.",
    status: "Пример вложенных полей загружен. Формулу и входы можно править; для расчёта нажмите Preview.",
  }],
  ["explicit-decimal-import", {
    help: "Укажите десятичную запятую, разделитель тысяч и scale в формуле. При scale = 2 результат — целое число сотых. В примере разделитель тысяч — узкий неразрывный пробел (U+202F); лишние дробные цифры отклоняются, округления нет.",
    status: "Пример импорта числа загружен. Введите число как текст и нажмите Preview.",
  }],
  ["declared-api-field-diff", {
    help: "Сравнивает два описания полей: какие добавились, исчезли или изменили тип либо обязательность. Это структурные изменения, не вывод о совместимости API. Тип null не означает «разрешить null для другого типа».",
    status: "Пример сравнения контрактов загружен. Измените before и after в Sample inputs JSON, затем нажмите Preview.",
  }],
  ["grouped-export-fill", {
    help: "Заполняет только отсутствующее поле label предыдущим значением из той же непрерывной группы site. Явный null сохраняется и сбрасывает подстановку. При смене группы подстановка начинается заново, даже если прежняя группа встретится снова.",
    status: "Пример заполнения групп загружен. Меняйте записи в Sample inputs JSON, затем нажмите Preview.",
  }],
  ["pure-scan", {
    help: "SCAN возвращает один массив: остаток после каждой строки в исходном порядке. Начальный остаток отдельно в массив не входит. Одинаковые строки учитываются отдельно; при пустом списке результат пустой. До 4096 строк и 512 КиБ снимков за шаг; это не поток. Точные целые доступны в JSON и при скачивании.",
    status: "Пример истории остатков открыт. Редактируйте строки и начальный остаток, затем нажмите Preview.",
  }],
  ["pure-fold", {
    help: "FOLD передаёт остаток от одной строки к следующей в исходном порядке. Одинаковые строки учитываются отдельно; пустой список возвращает initial. Раскройте подформулу local.add_row, чтобы увидеть чтение суммы и сложение. Точные целые доступны в JSON и при скачивании.",
    status: "Пример расчёта остатка открыт. Редактируйте строки и начальный остаток, затем нажмите Preview.",
  }],
  ["text-filter", {
    help: "FILTER проверяет каждую запись подформулой. В этом примере нули отбрасываются, а порядок, дубликаты и точные int64 сохраняются. Правило можно изменить в редакторе блоков.",
    status: "Пример фильтра загружен. Для проверки результата нажмите Preview.",
  }],
  ["kirov-observation-reconcile", {
    help: "Подставьте объект observations из разбора карточек, прежние записи previous и свой полигон polygon. Полигон использует целые миллионные доли градуса; цены — целые положительные рубли. Сверка по ID источника покажет новые наблюдения, изменения цены и прежние записи, которым нет пары среди переданных наблюдений внутри полигона. «Не наблюдалось» не означает «продано» или «удалено». Формула не проверяет охват и не записывает реестр.",
    status: "Открыта локальная сверка наблюдений. Для расчёта нажмите Preview.",
  }],
  ["kirov-saved-card-batch", {
    help: "Одна редактируемая .loom-формула, четыре учебные карточки для примера. После Inspect подставьте подготовленный локальный JSON cards: от 1 до 8 строк, каждая с id, source, каноническим url и HTML до 32 КиБ. Адреса не открываются. Входы previous и polygon — отдельные JSON со снимком и границей E6. Покрытие частичное: «не наблюдались» не означает продажу или удаление. Для запуска нажмите Preview; полный JSON можно скачать обычной кнопкой.",
    status: "Пакет и учебные входы открыты. Запуска не было.",
  }],
  ["kirov-two-card-replay", {
    help: "Подставьте два локальных HTML-файла во входы m2_html и mir_html. URL нужны только для проверки ссылок внутри файлов: они не открываются. Формула по очереди вызывает два парсера, которые можно открыть и редактировать в блоках. Результат разделён по источникам. Если у МирКвартир record = null, из этой карточки нет подтверждённой записи: это не значит «продано» или «удалено». Сеть и реестр не используются.",
    status: "Открыты учебные карточки, а не объявления. Preview обработает только переданные файлы.",
  }],
  ["zip-text-bundle", {
    help: "Введите массив entries из записей name и text, или подставьте его из JSON через инспектор. preview_path — имя одной записи внутри создаваемого ZIP, не путь на компьютере. Preview соберёт архив в памяти, покажет список записей и прочитает текст выбранной записи. Папки не сканируются, архивы не распаковываются. Для сохранения файла нажмите «Скачать ZIP».",
    status: "Шаблон ZIP открыт. Укажите записи, проверьте результат и скачайте архив по желанию.",
  }],
  ["if-branch-report", {
    help: "Поменяйте use_add с true на false и нажмите «Запустить и показать ветви IF». Оба действия дают 4: 2 + 2 или 2 × 2. Отчёт показывает, какая операция действительно сработала; обычный Preview выдаёт результат без отчёта.",
    status: "Учебный IF открыт. Запуск выполняется только по кнопке.",
  }],
  ["calendar-utc-overlaps", {
    help: "Подставьте два локальных UTF-8 файла .ics в left_ics и right_ics. Preview показывает пары событий, пересекающихся в UTC, и длительность в секундах. События, которые только соприкасаются концом и началом, не пересекаются. События на весь день исключаются из пар и считаются отдельно. Формула не проверяет доступность, не разворачивает повторы и не угадывает часовые пояса.",
    status: "Формула пересечений открыта. Проверьте две локальные выгрузки и нажмите Preview.",
  }],
  ["geojson-point-collection-filter", {
    help: "Подставьте два локальных UTF-8 файла: Polygon в polygon_text (до 32 КиБ) и FeatureCollection точек в points_text (до 64 КиБ). Требуется одно кольцо без отверстий, свойства точек — null или пустой объект. Preview включает точки на границе, сохраняет порядок и даёт скачать только отобранный GeoJSON. Никакие карты и сайты не открываются.",
    status: "Два учебных файла открыты. Подставьте свои и нажмите Preview.",
  }],
  ["geojson-polygon-filter", {
    help: "Подставьте локальный файл GeoJSON в polygon_text и JSON-массив записей в samples. При Preview проверяется GeoJSON до 32 КиБ: одно замкнутое кольцо без отверстий, долгота перед широтой, до шести знаков после запятой. Координаты записей lon_e6 и lat_e6 — целые миллионные доли градуса. Preview включает точки на границе в accepted и не выделяет их отдельно. Кнопка «Скачать полигон E6 (JSON)» сохраняет только границу для входа polygon локальной сверки, не записи. Сайты и карты не открываются.",
    status: "Шаблон полигона открыт. Проверьте два локальных входа и нажмите Preview.",
  }],
  ["ini-snapshot-summary", {
    help: "В инспекторе по отдельности подставьте локальные UTF-8 файлы «До» и «После». Обычный Preview показывает только четыре счётчика: добавлено, удалено, изменено и без изменений. Значения сравниваются буквально: пустая строка, false и числовой текст различаются. Сами входы и промежуточные значения могут содержать данные конфигурации; этот шаблон не анонимизирует их.",
    status: "Учебные снимки открыты. Формула запускается только по кнопке Preview.",
  }],
  ["locked-mcp-studio", {
    help: "Одна и та же формула в отдельном примере доступна инструменту MCP. Здесь открывается только её локальная редактируемая копия с учебными входами. Preview считает интервалы превышения; он не запускает MCP, не резервирует мощность и ничего не согласовывает.",
    status: "Формула и учебные входы открыты. Для запуска нажмите Preview.",
  }],
  ["release-aware-monitoring", {
    help: "Сопоставляет решения с версиями показаний, уже известными в тот момент. Решение t=10 видит 20; исправление опубликовано при t=12, поэтому решение t=15 уже видит 22. Поздняя публикация старого наблюдения не вытесняет более новое: при t=19 видно 41. Пустое совпадение показано как null. Все входы редактируются; запуск только по кнопке Preview.",
    status: "Учебные показания открыты. Запуска не было.",
  }],
  ["calendar-export", {
    help: "Задайте записи events и явный dtstamp в UTC. Preview формирует ICS и читает его обратно; JSON показывает восстановленные события. «Скачать ICS» сохраняет файл UTF-8 с исходными CRLF, не открывая календарь, не создавая событий и не рассылая приглашений.",
    status: "Шаблон экспорта календаря открыт. После успешного Preview можно скачать ICS.",
  }],
  ["xlsx-csv-reconcile", {
    help: "Подставьте локальный экспорт LibreOffice, укажите точное имя листа и диапазон строк данных включительно, без заголовка. CSV можно подставить отдельно через «Подставить XLSX или CSV из файла» или отредактировать во входе ledger_csv. В changes поле before — учётный CSV, after — лист XLSX; null означает «нет в предоставленном файле», а не продажу, удаление или списание. Пустая строка отличается от отсутствующего поля. Режим значений шагов может показать общие строки других листов.",
    status: "Формула сверки открыта. Проверьте диапазон, соответствие столбцов и CSV, затем нажмите Preview.",
  }],
  ["libreoffice-worksheet", {
    help: "Учебный экспорт LibreOffice: лист «Сверка» уже выбран. Укажите точное имя в sheet_name. Обычный Preview возвращает путь и ячейки выбранного листа. Режим значений шагов может показать метаданные и общие строки других листов. Это не универсальный импорт Excel и не запуск формул или макросов.",
    status: "Шаблон XLSX открыт. Проверьте имя листа и нажмите Preview для локальной проверки.",
  }],
  ["sparse-worksheet-pivot", {
    help: "Укажите точное имя XML-записи worksheet_member в локальном ZIP. В массиве columns задайте номер исходного столбца from (с единицы), имя поля name, тип kind и допустимость null (nullable). Выход cells сохраняет исходные ячейки, а rows собирает поля по номеру строки. Пустой текст остаётся пустым; отсутствующие ячейки не заполняются. Формула не ищет листы и не вычисляет формулы Excel.",
    status: "Шаблон сборки строк открыт. Проверьте имя записи и соответствие столбцов, затем нажмите Preview.",
  }],
  ["sparse-worksheet", {
    help: "Выберите локальный ZIP и укажите точное имя XML-записи листа во входе worksheet_member. Первый атом читает только эту запись, второй разбирает присутствующие ячейки с их адресами и типами. Формула не ищет листы, не открывает всю книгу Excel и не вычисляет формулы. Отсутствующие ячейки не добавляются.",
    status: "Шаблон листа открыт. Задайте имя записи в ZIP и нажмите Preview для локальной проверки.",
  }],
  ["typed-xml-export", {
    help: "Задайте имена корня и строки, порядок столбцов и точные типы: текст, int64, true/false. Массив rows можно подставить из JSON через инспектор. Формула экранирует текст и сохраняет точные целые числа. После Preview нажмите «Скачать XML» для файла UTF-8. Studio не отрисовывает XML как разметку и не открывает внешние ссылки.",
    status: "Шаблон XML открыт. Preview проверит вход и соберёт XML без сохранения файла.",
  }],
  ["utf16-tsv-export", {
    help: "Укажите записи, порядок столбцов и их типы. Выберите порядок байтов endian: little или big, и bom: emit (добавить маркер) или omit (без маркера). После Preview нажмите «Скачать TSV»: Studio передаст байты результата без перекодировки. Сам предпросмотр файл не записывает.",
    status: "Шаблон экспорта открыт. После Preview можно скачать TSV в выбранном UTF-16.",
  }],
  ["utf16-tsv-import", {
    help: "Выберите локальный TSV в UTF-16 через инспектор. Во входном JSON укажите endian: little или big, и bom: require (требуется маркер порядка байтов) или forbid (маркера быть не должно). Первый атом декодирует исходные байты, второй разбирает табуляцию и проверяет объявленные типы. Автоопределения кодировки нет. Точные числа смотрите в скачиваемом JSON.",
    status: "Шаблон UTF-16 TSV открыт. Выберите файл и нажмите Preview для локальной проверки.",
  }],
  ["event-sessions", {
    help: "Укажите отсчёты времени и максимальную паузу в тех же единицах. Пауза больше порога начинает новую сессию; на выходе сессии и разрывы.",
    status: "Пример событий загружен. В блоках можно изменить оба расчёта, а в JSON — список событий и порог.",
  }],
  ["invoice-total", {
    help: "Цена за штуку × количество + доставка. Входы можно заменить через типизированные поля, а блоки показывают обе операции. Только локальный расчёт.",
    status: "Пример счёта загружен. Нажмите Preview, чтобы увидеть стоимость товаров и итог.",
  }],
  ["source-coverage", {
    help: "На примере двух потоков показывает, сколько всего наблюдений и сколько разных ID пришло из каждого. Подставьте свои строки через JSON; сеть не используется.",
    status: "Формула покрытия загружена. Источники не открывались.",
  }],
  ["lab-frontier", {
    help: "Сравнивает уже измеренные варианты по точности и вызовам атомов. Незавершённые проверки видны отдельно; формулы-кандидаты не запускаются.",
    status: "Результаты Lab загружены. В блоках можно менять критерии сравнения.",
  }],
  ["capacity-grid", {
    help: "Меняйте диапазон мощности, спрос и ограничения. Формула проверит варианты параллельно и покажет, какие покрывают весь спрос.",
    status: "Подбор мощности загружен. Блоки показывают генерацию сетки, параллельный расчёт и отбор.",
  }],
  ["address-key-review", {
    help: "Превращает явно указанную улицу и номер дома в ключ совпадения. Сайты не открываются.",
    status: "Учебная формула адреса загружена. Откройте блоки или нажмите «Предпросмотр».",
  }],
  ["scheduled-capacity", {
    help: "Посмотрите, как ремонт и усиление смены меняют доступную мощность. Это учебный пример.",
    status: "График загружен. Предпросмотр покажет интервалы и общий дефицит.",
  }],
  ["weighted-capacity", {
    help: "View a synthetic demand timeline and find the interval that exceeds capacity.",
    status: "Capacity example loaded. Preview for the demand profile and violations.",
  }],
]);

const LAZY_GALLERY_FORMS = new Map([["kirov-two-card-replay","loom bundle 1;"],["kirov-saved-card-batch","loom bundle 1;"],["xlsx-csv-reconcile","loom 1;"],["calendar-utc-overlaps","loom bundle 1;"],["ini-snapshot-summary","loom 1;"],["geojson-polygon-filter","loom 1;"],["geojson-point-collection-filter","loom 1;"],["release-aware-monitoring","loom 1;"], ["address-key-review","loom bundle 1;"], ["address-pair-review","loom bundle 1;"], ["kirov-observation-reconcile","loom bundle 1;"], ["capacity-grid","loom bundle 1;"], ["scheduled-capacity","loom 1;"]]);

const MANAGED_GALLERY_CARDS = [];
const MANAGED_GALLERY_ROWS = new Map();
const MANAGED_GALLERY_LIMIT = 1024;
function pagedManagedGallery() {
  return typeof document !== "undefined" && Boolean(document.querySelector?.("[data-managed-gallery-v1]"));
}
function managedGalleryID(id) {
  return typeof id === "string" && id.length <= 64 && /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(id);
}
function galleryFields(value, keys) {
  return value !== null && typeof value === "object" && !Array.isArray(value) &&
    Object.keys(value).sort().join(",") === keys;
}
function galleryText(value, max) {
  return typeof value === "string" && value !== "" && value.trim() === value &&
    !/[\u0000\r\n]/.test(value) && new Blob([value]).size <= max;
}
function addManagedGalleryOption(id, label) {
  for (const select of [el("builtin-example"), el("compose-example")]) {
    if (!Array.from(select.options).some((option) => option.value === id)) addOption(select,id,label);
  }
}
async function readGalleryReply(response, max) {
  if (!response.ok || !response.body) throw new Error();
  const reader = response.body.getReader();
  const decoder = new TextDecoder("utf-8",{fatal:true});
  let n = 0, text = "";
  try {
    while (true) {
      const {value,done} = await reader.read();
      if (done) return JSON.parse(text + decoder.decode());
      n += value.byteLength;
      if (n > max) throw new Error();
      text += decoder.decode(value,{stream:true});
    }
  } finally {
    void reader.cancel().catch(() => {});
  }
}
const MANAGED_GALLERY_FORMS = new Map([["loom","loom 1;"],["loom_bundle","loom bundle 1;"]]);

function readManagedGalleryItem(key, item) {
  const exact = (value, keys) => value !== null && typeof value === "object" &&
    !Array.isArray(value) && Object.keys(value).sort().join(",") === keys;
  const bounded = (value, max) => typeof value === "string" && value !== "" &&
    value.trim() === value && !/[\u0000\r\n]/.test(value) && new Blob([value]).size <= max;
  if (typeof key !== "string" || key.length > 64 || !/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(key) ||
      !exact(item,"lazy,meta") || item.lazy !== true ||
      !exact(item.meta,"description,format,help,kind,label")) return null;
  const meta = item.meta;
  if (!MANAGED_GALLERY_FORMS.has(meta.format) || !bounded(meta.label,128) || !bounded(meta.kind,96) ||
      !bounded(meta.description,320) || !bounded(meta.help,768)) return null;
  return meta;
}

function loadCuratedExampleData() {
  let data;
  try {
    data = JSON.parse(document.getElementById("embedded-example-data").textContent);
  } catch {
    data = null;
  }
  for (const [key, notes] of CURATED_EXAMPLE_NOTES) {
    const item = data?.[key];
    const valid = typeof item?.formula === "string" && item.formula.length > 0 &&
      typeof item?.inputs === "string" && (item.inputs.length > 0 || key === "house-polygon-registry");
    if (LAZY_GALLERY_FORMS.has(key) && item?.lazy === true && Object.keys(item).length === 1) {
      BUILTIN_EXAMPLES.set(key,{...notes,lazy:true});
    } else if (valid) {
      // Parsing the outer envelope never parses the formula or sample input;
      // both strings remain byte-equivalent, including int64 literals.
      BUILTIN_EXAMPLES.set(key, {...notes, formula: item.formula, inputs: item.inputs, alternate: typeof item.alternate === "string" ? item.alternate : ""});
    } else {
      const option = Array.from(document.getElementById("builtin-example").options)
        .find((row) => row.value === key);
      if (option) option.disabled = true;
    }
  }
  if (pagedManagedGallery() || !data || typeof data !== "object" || Array.isArray(data)) return;
  const entries = Object.entries(data).filter(([key, item]) =>
    !CURATED_EXAMPLE_NOTES.has(key) && item && Object.hasOwn(item,"meta"));
  if (entries.length > 128) return;
  const picker = document.getElementById("builtin-example");
  for (const [key, item] of entries) {
    const meta = readManagedGalleryItem(key,item);
    if (!meta || BUILTIN_EXAMPLES.has(key) || Array.from(picker.options).some((option) => option.value === key)) continue;
    const option = document.createElement("option");
    option.value = key;
    option.textContent = meta.label;
    picker.append(option);
    BUILTIN_EXAMPLES.set(key,{lazy:true,managedFormat:meta.format,help:meta.help,
      status:"Формула и учебные входы открыты. Запуска не было."});
    MANAGED_GALLERY_CARDS.push([key,meta.kind,meta.label,meta.description]);
  }
}

loadCuratedExampleData();

const el = (id) => document.getElementById(id);
const form = el("editor-form");
const formula = el("formula");
const inputs = el("inputs");
const mixedIntEl = name => el("mixed-int64-" + name);
const mixedIntForm = mixedIntEl("form"), mixedIntPort = mixedIntEl("port"), mixedIntValue = mixedIntEl("value");
const mixedIntApply = mixedIntEl("apply"), mixedIntStatus = mixedIntEl("status");
let mixedIntReview = null;
const inspectedPinPanel = el("studio-inspected-pin"), inspectedPinField = el("studio-inspected-pin-value");
const inspectedPinStatus = el("studio-inspected-pin-status");
let inspectedPin = null, inspectedPinRouteEpoch = 0;

function clearInspectedPin() {
  retirePortableInspector();
  inspectedPin = null;
  clearPreparedWorkerJob();
  inspectedPinPanel.hidden = true;
  inspectedPinField.value = "";
  inspectedPinStatus.textContent = "";
}

function currentInspectedPin(candidate) {
  return !!candidate && candidate.source === formula.value && candidate.inputs === inputs.value &&
    candidate.stamp === revision && candidate.route === location.hash &&
    candidate.routeEpoch === inspectedPinRouteEpoch && !kirovMode;
}

function showInspectedPin(data, ticket, request, stamp) {
  const pin = data?.hash;
  if (controller !== request || request.signal.aborted || !ticket || !isReceiptPin(pin)) return;
  const next = {...ticket,pin,stamp};
  if (!currentInspectedPin(next)) return;
  inspectedPin = next;
  inspectedPinField.value = pin;
  inspectedPinStatus.textContent = "";
  inspectedPinPanel.hidden = false;
  syncPreparedWorkerJob();
}

el("studio-inspected-pin-copy").addEventListener("click", async () => {
  const candidate = inspectedPin;
  const stillCurrent = () => inspectedPin === candidate && currentInspectedPin(candidate) && !inspectedPinPanel.hidden;
  if (!stillCurrent()) return;
  try {
    await navigator.clipboard.writeText(candidate.pin);
    if (stillCurrent()) inspectedPinStatus.textContent = "SHA-256 скопирован.";
  } catch {
    if (!stillCurrent()) return;
    inspectedPinField.focus();
    inspectedPinField.select();
    inspectedPinStatus.textContent = "SHA-256 выделен. Скопируйте его обычной командой.";
  }
});

window.addEventListener("hashchange", () => {
  inspectedPinRouteEpoch++;
  clearInspectedPin();
});
const workerJobPanel = el("studio-worker-job");
const workerJobID = el("studio-worker-job-id"), workerJobAttempts = el("studio-worker-job-attempts");
const workerJobPrepare = el("studio-worker-job-prepare"), workerJobDownload = el("studio-worker-job-download");
const workerJobStatus = el("studio-worker-job-status"), workerJobIdentity = el("studio-worker-job-identity");
const WORKER_JOB_LIMIT = (512 << 10) + 4096;
let workerJobPending = null, workerJobReady = null;

function workerJobOptions() {
  const id = workerJobID.value, attempts = workerJobAttempts.value;
  return /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(id) && /^(?:[1-9]|1[0-6])(?![\s\S])/.test(attempts) ?
    {id,attempts:Number(attempts)} : null;
}
function syncPreparedWorkerJob() {
  workerJobPrepare.disabled = !!workerJobPending || !workerJobOptions() ||
    !currentInspectedPin(inspectedPin) || genericCarrySpecialScope();
}
function clearPreparedWorkerJob() {
  workerJobPending?.abort();
  workerJobPending = null;
  workerJobReady = null;
  workerJobIdentity.textContent = "";
  workerJobStatus.textContent = "";
  workerJobDownload.hidden = true;
  workerJobDownload.disabled = true;
  syncPreparedWorkerJob();
}
function workerJobCurrent(ticket) {
  const opts = workerJobOptions();
  return !!ticket && workerJobPanel.open && !inspectedPinPanel.hidden &&
    !genericCarrySpecialScope() && inspectedPin === ticket.review &&
    currentInspectedPin(ticket.review) && opts?.id === ticket.id && opts?.attempts === ticket.attempts;
}

function workerJobReply(data,ticket) {
  if (!galleryFields(data,"job,plan_sha256,task_sha256") || data.plan_sha256 !== ticket.review.pin ||
      !isReceiptPin(data.task_sha256) || typeof data.job !== "string" || !data.job.isWellFormed() ||
      new Blob([data.job]).size > WORKER_JOB_LIMIT || !data.job.startsWith("{") ||
      !data.job.endsWith("}\n") || /[\r\n]/.test(data.job.slice(0,-1))) throw new Error();
  const fields = new Set(["schema","id","max_attempts","formula","inputs"]);
  const parse = recordTableScanner(data.job);
  parse.members(5,(name,span) => {
    if (!fields.delete(name)) throw new Error();
    const token = data.job.slice(span.start,span.end);
    if ((name === "schema" && token !== "1") ||
        (name === "id" && (span.kind !== '"' || JSON.parse(token) !== ticket.id)) ||
        (name === "max_attempts" && token !== String(ticket.attempts)) ||
        ((name === "formula" || name === "inputs") && span.kind !== "{")) throw new Error();
  });
  parse.finish();
  if (fields.size) throw new Error();
  return data;
}

for (const control of [workerJobID,workerJobAttempts]) control.addEventListener("input",clearPreparedWorkerJob);
workerJobPanel.addEventListener("toggle",() => {
  if (!workerJobPanel.open) clearPreparedWorkerJob();
});
workerJobPrepare.addEventListener("click",async () => {
  const review = inspectedPin, opts = workerJobOptions();
  if (!opts || workerJobPending) return;
  const ticket = {review,...opts};
  if (!workerJobCurrent(ticket)) return;
  clearPreparedWorkerJob();
  const pending = new AbortController();
  workerJobPending = pending;
  syncPreparedWorkerJob();
  workerJobStatus.textContent = "Проверяем задание без запуска…";
  const current = () => workerJobPending === pending && !pending.signal.aborted && workerJobCurrent(ticket);
  const timer = window.setTimeout(() => pending.abort(),PREVIEW_WAIT_MS);
  try {
    const workspace = encodeWorkspace(review.source,review.inputs);
    const digest = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(workspace));
    if (!current()) return;
    const expected_workspace = Array.from(new Uint8Array(digest),byte => byte.toString(16).padStart(2,"0")).join("");
    const body = JSON.stringify({action:"prepare_workspace_job",workspace,expected_workspace,
      expected_plan:review.pin,id:opts.id,max_attempts:opts.attempts});
    if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
    const reply = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",signal:pending.signal,body});
    if (!current()) return;
    if (!reply.ok || reply.redirected || reply.url !== new URL("/api/authoring",location.href).href) throw new Error();
    const data = workerJobReply(await readGalleryReply(reply,REQUEST_LIMIT),ticket);
    if (!current()) return;
    workerJobReady = {...ticket,job:data.job};
    workerJobIdentity.textContent = "SHA-256 плана: " + data.plan_sha256 + "\nSHA-256 задания: " + data.task_sha256;
    workerJobDownload.hidden = false;
    workerJobDownload.disabled = false;
    workerJobStatus.textContent = "Задание подготовлено. Оно не поставлено в очередь и не запущено.";
  } catch {
    if (workerJobPending === pending && workerJobCurrent(ticket))
      workerJobStatus.textContent = "Не удалось подготовить задание. Проверьте входы и размер файла. При необходимости повторите инспекцию.";
  } finally {
    window.clearTimeout(timer);
    if (workerJobPending === pending) {
      workerJobPending = null;
      syncPreparedWorkerJob();
    }
  }
});
workerJobDownload.addEventListener("click",() => {
  if (!workerJobCurrent(workerJobReady) || workerJobPending || workerJobDownload.hidden || workerJobDownload.disabled) return;
  downloadBinaryPreview(workerJobReady.job,"application/octet-stream","atomloom-worker-job.json");
});

let checkpointPreflightRequest = null;
const checkpointEl = (tail) => el("checkpoint-preflight" + (tail ? "-" + tail : ""));
const status = el("status");
const download = el("download");
const selectCanonical = el("select-canonical");
const canonicalTextPanel = el("canonical-text-panel");
const canonicalText = el("canonical-text");
const canonicalCopyStatus = el("canonical-copy-status");
const selectPreview = el("select-preview");
let previewPNG = null, previewBinary = null, previewKirovSnapshot = null, previewPlainText = null;
const binaryGalleryDownloads = new Map([
  ["plain-docx-report",{button:"download-preview-docx",filename:"atomloom-plain-report.docx",type:"application/octet-stream",cap:512*1024,
    docxPort:"docx_base64",plan:"ffb12171b9d42d82eccd77c191542b887020d77be111c653cfad7ca7f2a463dc",ports:{docx_base64:["string","steps.artifact"],reviewed_paragraphs:["records","steps.reviewed"],count:["int64","steps.count"]}}],
  ["local-eml-report",{button:"download-preview-eml",filename:"atomloom-local-report.eml",type:"application/octet-stream",cap:100*1024,
    emlPort:"eml",plan:"63d3b8f5562d29588448937b50168d490210208268c92d1d7130732c03ab5c03",ports:{eml:["string","steps.artifact"],media:["object","steps.media"],body_roundtrip_exact:["bool","steps.matches"]}}],
  ["warehouse-csv-xlsx",{button:"download-preview-xlsx",filename:"atomloom-inventory.xlsx",type:"application/octet-stream",cap:512*1024,
    xlsxPort:"xlsx_base64",plan:"58e2548f5f89dd32766275ca5c820cc4754773e325f7660da92a9a766e2c9dc3",ports:{xlsx_base64:["string","steps.report"],exported_rows:["int64","steps.tally"]}}],
  ["text-xlsx-report",{button:"download-preview-xlsx",filename:"atomloom-text-report.xlsx",type:"application/octet-stream",cap:512*1024,
    xlsxPort:"xlsx_base64",plan:"4bb94868050f1174c9cd7aa79f85822a3883e6c3ea54d3197e3ecae10ee09979",ports:{xlsx_base64:["string","steps.spreadsheet"],exported_rows:["int64","steps.size"]}}],
  ["pcm16-level-clip",{button:"download-preview-wav",filename:"atomloom-loud-window.wav",type:"application/octet-stream",cap:192*1024,
    pcmPort:"clip_base64",ports:{levels:["records","steps.levels"],selected:["object","steps.chosen"],clip_base64:["string","steps.clip"]}}],
  ["local-wav-clip",{button:"download-preview-wav",filename:"atomloom-excerpt.wav",type:"application/octet-stream",cap:192*1024,
    pcmPort:"clip_base64",ports:{source:["object","steps.source"],clip_base64:["string","steps.clip"],excerpt:["object","steps.excerpt"]}}],
  ["geojson-point-collection-filter", {button:"download-preview-geojson-points",filename:"atomloom-selected-points.geojson",type:"application/geo+json;charset=utf-8",cap:64*1024,
    ports:{selected:["records","steps.matching"],collection:["string","steps.exported"]}}],
  ["geojson-polygon-filter", {button:"download-preview-polygon",filename:"atomloom-polygon-e6.json",type:"application/json;charset=utf-8",cap:8192,
    ports:{accepted:["records","steps.matches"],polygon:["array","steps.polygon"],canonical:["string","steps.canonical"]}}],
  ["calendar-export", {button:"download-preview-ics",filename:"atomloom-calendar.ics",type:"application/octet-stream",cap:256*1024,calendarPort:"text",
    ports:{text:["string","steps.export"],events:["records","steps.reopened"]}}],
  ["maintenance-calendar-export", {button:"download-preview-ics",filename:"atomloom-maintenance-calendar.ics",type:"application/octet-stream",cap:256*1024,calendarPort:"ics",
    ports:{ics:["string","steps.calendar"],count:["int64","steps.event_count"]}}],
  ["typed-xml-export", {button:"download-preview-xml",filename:"atomloom-records.xml",type:"application/octet-stream",cap:512*1024,
    ports:{xml:["string","steps.written"]}}],
  ["utf16-tsv-export", {button:"download-preview-tsv",filename:"atomloom-export.tsv",type:"application/octet-stream",cap:256*1024,
    ports:{data:["string","steps.encoded"]}}],
  ["zip-text-bundle", {button:"download-preview-zip",filename:"atomloom-text-bundle.zip",type:"application/zip",cap:1024*1024,
    ports:{data:["string","steps.created"],inventory:["records","steps.inventory"],preview:["string","steps.preview"]}}],
]);
const ORIENTED_JPEG_GALLERY = "saved-jpeg-oriented-png";
const pngGalleryDownloads = new Map([
  [ORIENTED_JPEG_GALLERY, {output:"png", filename:"atomloom-oriented.png"}],
  ["raster-pixel-resize", {output:"thumbnail", filename:"atomloom-thumbnail.png"}],
  ["png-contact-sheet", {output:"png", filename:"atomloom-contact-sheet.png"}],
  ["png-preparation", {output:"png", filename:"atomloom-prepared.png"}],
  ["png-pixel-crop", {output:"png", filename:"atomloom-crop.png"}],
]);
const downloadPreview = el("download-preview");
const runEvidenceDownload = el("download-run-evidence");
const runEvidenceStatus = el("run-evidence-status");
let runEvidenceCapture = null;
const downloadPlainText = el("download-preview-plain-text");
const previewCopyStatus = el("preview-copy-status");
const contractPanel = el("studio-contract");
const contractText = el("studio-contract-text");
const authoredInputPanel = el("studio-authored-input-schema");
const authoredInputText = el("studio-authored-input-text");
const undoVisual = el("undo-visual");
const sampleRenamePanel = el("studio-sample-rename");
const sampleRenameKey = el("studio-sample-rename-key");
const sampleRenameUndo = el("studio-sample-rename-undo");
const sampleRenameStatus = el("studio-sample-rename-status");
const sampleTextPanel = el("studio-sample-text-file"), sampleTextPort = el("studio-sample-text-port");
const sampleTextPicker = el("studio-sample-text-picker"), sampleTextApply = el("studio-sample-text-apply");
const sampleTextUndo = el("studio-sample-text-undo"), sampleTextStatus = el("studio-sample-text-status");
const GPX_FILE_ID = "saved-gpx-segment-summary";
const gpxFilePanel = el("studio-gpx-file"), gpxFilePicker = el("studio-gpx-picker");
const gpxFileStage = el("studio-gpx-stage"), gpxFileDiscard = el("studio-gpx-discard"), gpxFileStatus = el("studio-gpx-status");
let gpxFileContract = null, gpxFilePending = null, gpxFileOverlay = null;
function currentGPXFile() {
  return !kirovMode && !localDocumentStaged && location.hash === "#" + GPX_FILE_ID &&
    el("builtin-example").value === GPX_FILE_ID && gpxFileContract?.source === formula.value ? gpxFileContract : null;
}
function syncGPXFile() {
  const review = currentGPXFile();
  gpxFilePanel.hidden = !review;
  gpxFileStage.disabled = !review || !gpxFilePicker.files[0] || Boolean(gpxFilePending);
  gpxFileDiscard.disabled = !gpxFilePending && !gpxFileOverlay && !gpxFilePicker.files[0];
}
function clearGPXFile(message = "", clearPicker = true) {
  gpxFilePending = null;
  gpxFileOverlay = null;
  if (clearPicker) gpxFilePicker.value = "";
  gpxFileStatus.textContent = message;
  syncGPXFile();
}
gpxFilePicker.addEventListener("change", () => clearGPXFile("", false));
gpxFileDiscard.addEventListener("click", () => clearGPXFile("Подстановка GPX удалена."));
window.addEventListener("hashchange", () => {
  if (!currentGPXFile()) {
    gpxFileContract = null;
    clearGPXFile();
  }
});
gpxFileStage.addEventListener("click", async () => {
  const review = currentGPXFile(), file = gpxFilePicker.files[0], before = inputs.value, stamp = revision;
  if (!review || !file || gpxFilePending) return;
  clearGPXFile("", false);
  const cap = 256 * 1024;
  if (!file.size || file.size > cap) {
    gpxFileStatus.textContent = "Нужен непустой GPX не больше 256 КиБ. Файл не прочитан.";
    return;
  }
  const ticket = {};
  gpxFilePending = ticket;
  syncGPXFile();
  const active = () => gpxFilePending === ticket && review === currentGPXFile() &&
    stamp === revision && before === inputs.value && gpxFilePicker.files[0] === file;
  try {
    const text = await exactReplayUTF8(file,cap);
    if (!active()) return;
    const sample = JSON.stringify({text});
    if (new Blob([sample]).size > INPUT_LIMIT) throw new Error();
    gpxFileOverlay = {review,before,sample};
    gpxFilePicker.value = "";
    gpxFileStatus.textContent = "GPX подставлен в этой вкладке. Файл не отправлен. Нажмите Preview.";
  } catch {
    if (active()) gpxFileStatus.textContent = "Не удалось подставить строгий UTF-8 GPX в пределах лимита.";
  } finally {
    if (gpxFilePending === ticket) gpxFilePending = null;
    syncGPXFile();
  }
});
const epubStagePanel = el("studio-epub-stage"), epubPicker = el("studio-epub-picker");
const epubApply = el("studio-epub-apply"), epubDiscard = el("studio-epub-discard"), epubStatus = el("studio-epub-status");
let epubContract = null, epubPending = null, epubStaged = null;
function currentEPUB() {
  return !kirovMode && epubContract && epubContract.source === formula.value &&
    el("builtin-example").value === "epub-local-spine" ? epubContract : null;
}
function syncEPUBStage() {
  epubStagePanel.hidden = !currentEPUB();
  epubApply.disabled = !currentEPUB() || !epubPicker.files[0] || Boolean(epubPending);
  epubDiscard.disabled = !epubPending && !epubStaged && !epubPicker.files[0];
}
function clearEPUBStage(message = "", clearPicker = true) {
  epubPending = null;
  epubStaged = null;
  if (clearPicker) epubPicker.value = "";
  epubStatus.textContent = message;
  syncEPUBStage();
}
epubPicker.addEventListener("change", () => clearEPUBStage("", false));
epubDiscard.addEventListener("click", () => clearEPUBStage("Подстановка удалена."));
epubApply.addEventListener("click", async () => {
  const review = currentEPUB(), file = epubPicker.files[0], before = inputs.value, ticket = revision;
  if (!review || !file || epubPending) return;
  clearEPUBStage("", false);
  const bound = 192 * 1024;
  if (!file.size || file.size > bound || new Blob([before]).size > INPUT_LIMIT) {
    epubStatus.textContent = "Нужен непустой файл не больше 192 КиБ. Данные не изменены.";
    return;
  }
  // This profile has two required string ports, with literal unescaped keys.
  const skeleton = /^\s*\{\s*"(archive_base64|chapter_id)"\s*:\s*("(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*")\s*,\s*"(archive_base64|chapter_id)"\s*:\s*("(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*")\s*\}\s*$/.exec(before);
  if (!skeleton || skeleton[1] === skeleton[3]) {
    epubStatus.textContent = "Ожидаются два строковых входа: archive_base64 и chapter_id.";
    return;
  }
  const token = {};
  epubPending = token;
  syncEPUBStage();
  const active = () => epubPending === token && currentEPUB() === review &&
    revision === ticket && inputs.value === before && epubPicker.files[0] === file;
  try {
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (!active()) return;
    if (bytes.length !== file.size || bytes.length > bound) throw new Error();
    const chapter = JSON.parse(before).chapter_id;
    const sample = JSON.stringify({archive_base64: sampleFileBase64(bytes), chapter_id:chapter});
    if (new Blob([sample]).size > INPUT_LIMIT) throw new Error();
    epubStaged = {review,before,sample};
    epubPicker.value = "";
    epubStatus.textContent = "Подставлено в этой вкладке. Файл не отправлен. Нажмите Preview.";
  } catch {
    if (active()) epubStatus.textContent = "Не удалось подставить файл. Данные не изменены.";
  } finally {
    if (epubPending === token) epubPending = null;
    syncEPUBStage();
  }
});
const JPEG_GEOMETRY_ID = "jpeg-orientation-report";
const JPEG_GEOMETRY_PLAN = "8200cbba5340b3eb78e5488f309da0c63ea3b9dfb517d039becc3604001d8888";
const JPEG_GEOMETRY_CAP = 256*1024;
const jpegPanel = el("studio-jpeg-stage"), jpegFile = el("studio-jpeg-file");
const jpegApply = el("studio-jpeg-apply"), jpegDiscard = el("studio-jpeg-discard");
const jpegRun = el("studio-jpeg-run"), jpegStatus = el("studio-jpeg-status"), jpegResult = el("studio-jpeg-result");
let jpegReview = null, jpegRead = null, jpegStage = null, jpegRequest = null;

function currentJPEGGeometry() {
  return !kirovMode && !localDocumentStaged && location.hash === "#" + JPEG_GEOMETRY_ID &&
    el("builtin-example").value === JPEG_GEOMETRY_ID && jpegReview?.source === formula.value ? jpegReview : null;
}
function syncJPEGGeometry() {
  const review = currentJPEGGeometry();
  jpegPanel.hidden = !review;
  jpegApply.disabled = !review || !jpegFile.files[0] || Boolean(jpegRead || jpegRequest);
  jpegRun.disabled = !review || !jpegStage || Boolean(jpegRequest);
  jpegDiscard.disabled = !review || !(jpegRead || jpegStage || jpegRequest || jpegFile.files[0] || !jpegResult.hidden);
}
function clearJPEGGeometry(message = "", clearFile = true) {
  jpegRequest?.abort();
  jpegRequest = null;
  jpegRead = null;
  jpegStage = null;
  if (clearFile) jpegFile.value = "";
  jpegResult.hidden = true;
  jpegResult.textContent = "";
  jpegStatus.textContent = message;
  syncJPEGGeometry();
}
jpegFile.addEventListener("change", () => clearJPEGGeometry("",false));
jpegDiscard.addEventListener("click", () => clearJPEGGeometry("Подстановка и результат удалены."));
jpegPanel.addEventListener("toggle", () => { if (!jpegPanel.open) clearJPEGGeometry(); });
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#" + JPEG_GEOMETRY_ID) {
    jpegReview = null;
    clearJPEGGeometry();
  }
});
jpegApply.addEventListener("click", async () => {
  const review = currentJPEGGeometry(), file = jpegFile.files[0];
  if (!review || !file || !jpegPanel.open || jpegRead || jpegRequest) return;
  clearJPEGGeometry("", false);
  if (file.size < 2 || file.size > JPEG_GEOMETRY_CAP) {
    jpegStatus.textContent = "Нужен JPEG до 256 КиБ включительно. Файл не прочитан.";
    return;
  }
  const before = inputs.value, stamp = revision, ticket = {};
  const same = () => currentJPEGGeometry() === review && jpegPanel.open && revision === stamp && inputs.value === before;
  const active = () => jpegRead === ticket && same() && jpegFile.files[0] === file;
  jpegRead = ticket;
  syncJPEGGeometry();
  try {
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (!active()) return;
    if (bytes.length !== file.size || bytes[0] !== 255 || bytes[1] !== 216) throw new Error();
    const sample = JSON.stringify({jpeg_base64:sampleFileBase64(bytes)});
    const body = JSON.stringify({formula:review.source,inputs:sample,execute:true,jpeg_geometry_sample_plan:review.pin});
    if (new Blob([sample]).size > INPUT_LIMIT || new Blob([body]).size > REQUEST_LIMIT) throw new Error();
    jpegStage = {same,body,pin:review.pin};
    jpegFile.value = "";
    jpegStatus.textContent = "JPEG подставлен в этой вкладке. Файл ещё не отправлен.";
  } catch {
    if (active()) jpegStatus.textContent = "Не удалось подставить файл. Нужна сигнатура JPEG.";
  } finally {
    if (jpegRead === ticket) jpegRead = null;
    syncJPEGGeometry();
  }
});
function jpegGeometryOutput(data, pin) {
  if (!galleryFields(data,"geometry,hash") || data.hash !== pin ||
      !galleryFields(data.geometry,"display_height,display_width,orientation,stored_height,stored_width")) return null;
  const g = data.geometry;
  const dimension = (n) => Number.isSafeInteger(n) && n >= 1 && n <= 16384;
  if (![g.stored_width,g.stored_height,g.display_width,g.display_height].every(dimension) ||
      g.stored_width*g.stored_height > 32*1024*1024 ||
      !(g.orientation === null || (Number.isSafeInteger(g.orientation) && g.orientation >= 1 && g.orientation <= 8))) return null;
  const swapped = g.orientation !== null && g.orientation >= 5;
  if (g.display_width !== (swapped ? g.stored_height : g.stored_width) ||
      g.display_height !== (swapped ? g.stored_width : g.stored_height)) return null;
  return `Размеры в файле: ${g.stored_width} × ${g.stored_height}\nРазмеры с учётом тега: ${g.display_width} × ${g.display_height}\nОриентация: ${g.orientation ?? "тег отсутствует"}`;
}
jpegRun.addEventListener("click", async () => {
  const staged = jpegStage;
  if (!staged || !staged.same() || jpegRequest || controller !== null) return;
  const request = new AbortController(), {same,body,pin} = staged;
  jpegStage = null;
  jpegRequest = request;
  jpegResult.hidden = true;
  jpegResult.textContent = "";
  jpegStatus.textContent = "Проверяем геометрию JPEG…";
  syncJPEGGeometry();
  const active = () => jpegRequest === request && same();
  const timeout = setTimeout(() => {
    if (active()) clearJPEGGeometry("Нет ответа от локального Studio.");
  }, PREVIEW_WAIT_MS);
  try {
    const r = await fetch("/api/preview", {method:"POST", credentials:"same-origin", redirect:"error",
      referrerPolicy:"same-origin", headers:{"Content-Type":"application/json"}, body,signal:request.signal});
    if (!active()) return;
    const output = r.ok ? jpegGeometryOutput(await r.json(), pin) : null;
    if (!active()) return;
    if (!output) throw new Error();
    jpegResult.textContent = output;
    jpegResult.hidden = false;
    jpegStatus.textContent = "Геометрия проверена. Изображение не отображено.";
  } catch {
    if (active()) jpegStatus.textContent = "Не удалось проверить геометрию. Нужен поддерживаемый JPEG.";
  } finally {
    clearTimeout(timeout);
    if (jpegRequest === request) {
      jpegRequest = null;
      syncJPEGGeometry();
    }
  }
});

const SRT_TIMING_ID = "caption-timing-summary";
const SRT_TIMING_PLAN = "025540c591b386f4354dc1423f8b735b5ee705d69d148137f090be2a2c3aff1d";
const SRT_TIMING_CAP = 128*1024;
const srtPanel = el("studio-srt-stage"), srtFile = el("studio-srt-file"), srtGap = el("studio-srt-gap");
const srtLimit = el("studio-srt-limit"), srtApply = el("studio-srt-apply"), srtDiscard = el("studio-srt-discard");
const srtRun = el("studio-srt-run"), srtStatus = el("studio-srt-status"), srtResult = el("studio-srt-result");
let srtReview = null, srtRead = null, srtStage = null, srtRequest = null;

function currentSRTTiming() {
  return !kirovMode && !localDocumentStaged && location.hash === "#" + SRT_TIMING_ID &&
    el("builtin-example").value === SRT_TIMING_ID && srtReview?.source === formula.value ? srtReview : null;
}
function syncSRTTiming() {
  const review = currentSRTTiming();
  srtPanel.hidden = !review;
  srtApply.disabled = !review || !srtFile.files[0] || Boolean(srtRead || srtRequest);
  srtRun.disabled = !review || !srtStage || Boolean(srtRequest);
  srtDiscard.disabled = !review || !(srtRead || srtStage || srtRequest || srtFile.files[0] || !srtResult.hidden);
}
function clearSRTTiming(message = "", clearFile = true) {
  srtRequest?.abort();
  srtRequest = null;
  srtRead = null;
  srtStage = null;
  if (clearFile) srtFile.value = "";
  srtResult.hidden = true;
  srtResult.textContent = "";
  srtStatus.textContent = message;
  syncSRTTiming();
}
srtFile.addEventListener("change", () => clearSRTTiming("",false));
for (const field of [srtGap,srtLimit]) {
  field.addEventListener("input", () => clearSRTTiming(srtStage || srtRead || srtRequest ?
    "Параметры изменились. Подставьте файл заново." : "", !(srtRead || srtRequest || srtStage) ? false : true));
}
srtDiscard.addEventListener("click", () => clearSRTTiming("Подстановка и результат удалены."));
srtPanel.addEventListener("toggle", () => { if (!srtPanel.open) clearSRTTiming(); });
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#" + SRT_TIMING_ID) {
    srtReview = null;
    clearSRTTiming();
  }
});
function srtParameters() {
  const gap = srtGap.value, limit = srtLimit.value;
  if (!/^[1-9][0-9]{0,18}$/.test(gap) || !/^(0|[1-9][0-9]?)$/.test(limit) ||
      BigInt(gap) > 9223372036854775807n || BigInt(limit) > 64n) return null;
  return {gap,limit};
}
srtApply.addEventListener("click", async () => {
  const review = currentSRTTiming(), file = srtFile.files[0], params = srtParameters();
  if (!review || !file || !srtPanel.open || srtRead || srtRequest) return;
  clearSRTTiming("", false);
  if (!params) {
    srtStatus.textContent = "Укажите целое число мс от 1 до 9223372036854775807 и число примеров от 0 до 64.";
    return;
  }
  const before = inputs.value, stamp = revision, ticket = {};
  const same = () => currentSRTTiming() === review && srtPanel.open && revision === stamp && inputs.value === before &&
    srtGap.value === params.gap && srtLimit.value === params.limit;
  const active = () => srtRead === ticket && same() && srtFile.files[0] === file;
  srtRead = ticket;
  syncSRTTiming();
  try {
    const text = await exactReplayUTF8(file, SRT_TIMING_CAP);
    if (!active()) return;
    const sample = `{"srt":${JSON.stringify(text)},"short_gap_ms":${params.gap},"witness_limit":${params.limit}}`;
    const body = JSON.stringify({formula:review.source,inputs:sample,execute:true,srt_timing_sample_plan:review.pin});
    if (new Blob([sample]).size > INPUT_LIMIT || new Blob([body]).size > REQUEST_LIMIT) throw new Error();
    srtStage = {same,body,pin:review.pin};
    srtFile.value = "";
    srtStatus.textContent = "SRT подставлен в этой вкладке. Файл ещё не отправлен.";
  } catch {
    if (active()) srtStatus.textContent = "Нужен непустой файл UTF-8 до 128 КиБ в пределах лимитов JSON.";
  } finally {
    if (srtRead === ticket) srtRead = null;
    syncSRTTiming();
  }
});
function srtTimingOutput(data, pin) {
  if (!galleryFields(data,"hash,outputs") || data.hash !== pin || typeof data.outputs !== "string" ||
      data.outputs.length > 256*1024) return null;
  const o = JSON.parse(data.outputs), range = (n,min,max) => Number.isSafeInteger(n) && n >= min && n <= max;
  const time = (n) => range(n,0,Number.MAX_SAFE_INTEGER);
  if (!galleryFields(o,"cue_count,overlap_count,overlap_witnesses_ms,short_gap_count,short_gaps_ms,truncated") ||
      !range(o.cue_count,0,1024) || !range(o.overlap_count,0,o.cue_count*(o.cue_count-1)/2) ||
      !range(o.short_gap_count,0,Math.max(0,o.cue_count-1)) || typeof o.truncated !== "boolean" ||
      !Array.isArray(o.overlap_witnesses_ms) || !range(o.overlap_witnesses_ms.length,0,Math.min(64,o.overlap_count)) ||
      o.truncated !== (o.overlap_count > o.overlap_witnesses_ms.length) ||
      !Array.isArray(o.short_gaps_ms) || o.short_gaps_ms.length !== o.short_gap_count) return null;
  const id = (s) => typeof s === "string" && /^[1-9][0-9]{0,3}$/.test(s) && String(Number(s)) === s && Number(s) <= o.cue_count;
  for (const row of o.overlap_witnesses_ms) {
    if (!galleryFields(row,"end,left_id,right_id,start") || !id(row.left_id) || !id(row.right_id) || row.left_id === row.right_id ||
        !time(row.start) || !time(row.end) || row.end <= row.start) return null;
  }
  for (const row of o.short_gaps_ms) {
    if (!galleryFields(row,"duration,end,start") || !time(row.start) || !time(row.end) ||
        !time(row.duration) || row.duration <= 0 || row.end - row.start !== row.duration) return null;
  }
  return JSON.stringify(o,null,2) === data.outputs ? data.outputs : null;
}
srtRun.addEventListener("click", async () => {
  const staged = srtStage;
  if (!staged || !staged.same() || srtRequest || controller !== null) return;
  const request = new AbortController(), {same,body,pin} = staged;
  srtStage = null;
  srtRequest = request;
  srtResult.hidden = true;
  srtResult.textContent = "";
  srtStatus.textContent = "Проверяем тайминги SRT…";
  syncSRTTiming();
  const active = () => srtRequest === request && same();
  const timeout = setTimeout(() => {
    if (active()) clearSRTTiming("Нет ответа от локального Studio.");
  }, PREVIEW_WAIT_MS);
  try {
    const r = await fetch("/api/preview", {method:"POST", credentials:"same-origin", redirect:"error",
      referrerPolicy:"same-origin", headers:{"Content-Type":"application/json"}, body,signal:request.signal});
    if (!active()) return;
    const output = r.ok ? srtTimingOutput(await r.json(), pin) : null;
    if (!active()) return;
    if (!output) throw new Error();
    srtResult.textContent = output;
    srtResult.hidden = false;
    srtStatus.textContent = "Тайминги проверены. Текст субтитров не показан.";
  } catch {
    if (active()) srtStatus.textContent = "Не удалось проверить тайминги. Нужен поддерживаемый SRT.";
  } finally {
    clearTimeout(timeout);
    if (srtRequest === request) {
      srtRequest = null;
      syncSRTTiming();
    }
  }
});

const STEREO_WAV_ID = "stereo-pcm16-balance";
const STEREO_WAV_PLAN = "de9a915d56bd42b12631c97f5e703aa93b622648ac022d8f3a7d50de8a87640c";
const STEREO_WAV_CAP = 192*1024;
const stereoPanel = el("studio-stereo-stage"), stereoFile = el("studio-stereo-file");
const stereoApply = el("studio-stereo-apply"), stereoDiscard = el("studio-stereo-discard");
const stereoRun = el("studio-stereo-run"), stereoStatus = el("studio-stereo-status"), stereoResult = el("studio-stereo-result");
const stereoWidth = el("studio-stereo-width");
let stereoReview = null, stereoRead = null, stereoStage = null, stereoRequest = null;

function currentStereoWAV() {
  return !kirovMode && !localDocumentStaged && location.hash === "#" + STEREO_WAV_ID &&
    el("builtin-example").value === STEREO_WAV_ID && stereoReview?.source === formula.value ? stereoReview : null;
}
function syncStereoWAV() {
  const review = currentStereoWAV();
  stereoPanel.hidden = !review;
  stereoApply.disabled = !review || !stereoFile.files[0] || Boolean(stereoRead || stereoRequest);
  stereoRun.disabled = !review || !stereoStage || Boolean(stereoRequest);
  stereoDiscard.disabled = !review || !(stereoRead || stereoStage || stereoRequest || stereoFile.files[0] || !stereoResult.hidden);
}
function clearStereoWAV(message = "", clearFile = true) {
  stereoRequest?.abort();
  stereoRequest = null;
  stereoRead = null;
  stereoStage = null;
  if (clearFile) stereoFile.value = "";
  stereoResult.hidden = true;
  stereoResult.textContent = "";
  stereoStatus.textContent = message;
  syncStereoWAV();
}
stereoFile.addEventListener("change", () => clearStereoWAV("",false));
stereoWidth.addEventListener("input", () => clearStereoWAV("", !(stereoFile.files[0] && !stereoRead && !stereoStage && !stereoRequest)));
stereoDiscard.addEventListener("click", () => clearStereoWAV("Подстановка и результат удалены."));
stereoPanel.addEventListener("toggle", () => { if (!stereoPanel.open) clearStereoWAV(); });
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#" + STEREO_WAV_ID) {
    stereoReview = null;
    clearStereoWAV();
  }
});
stereoApply.addEventListener("click", async () => {
  const review = currentStereoWAV(), file = stereoFile.files[0];
  if (!review || !file || !stereoPanel.open || stereoRead || stereoRequest) return;
  clearStereoWAV("", false);
  const widthText = stereoWidth.value, width = Number(widthText);
  if (!/^[1-9][0-9]{0,5}$/.test(widthText) || width > 262133) {
    stereoStatus.textContent = "Размер окна должен быть целым числом от 1 до 262133 кадров.";
    return;
  }
  if (file.size < 44 || file.size > STEREO_WAV_CAP) {
    stereoStatus.textContent = "Нужен стерео WAV до 192 КиБ включительно. Файл не прочитан.";
    return;
  }
  const before = inputs.value, stamp = revision, ticket = {};
  const same = () => currentStereoWAV() === review && stereoPanel.open && revision === stamp && inputs.value === before && stereoWidth.value === widthText;
  const active = () => stereoRead === ticket && same() && stereoFile.files[0] === file;
  stereoRead = ticket;
  syncStereoWAV();
  try {
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (!active()) return;
    const header = new DataView(bytes.buffer);
    const label = (i,size) => String.fromCharCode(...bytes.subarray(i,i+size));
    const u16 = (i) => header.getUint16(i,true), u32 = (i) => header.getUint32(i,true);
    if (bytes.length !== file.size || label(0,4) !== "RIFF" || label(8,4) !== "WAVE" ||
        label(12,4) !== "fmt " || u32(16) !== 16 || u16(20) !== 1 || u16(22) !== 2 ||
        u16(34) !== 16 || label(36,4) !== "data" || u32(40) !== bytes.length-44 ||
        u32(4) !== bytes.length-8 || u32(40)%4 !== 0 || u16(32) !== 4 ||
        u32(24) < 8000 || u32(24) > 192000 || u32(28) !== u32(24)*4) throw new Error();
    const frames = u32(40)/4, rate = u32(24);
    if (Math.ceil(frames/width) > 512) {
      stereoStatus.textContent = "Больше 512 окон. Увеличьте размер окна; файл не отправлен.";
      return;
    }
    const sample = JSON.stringify({data:sampleFileBase64(bytes),window_frames:width});
    const body = JSON.stringify({formula:review.source,inputs:sample,execute:true});
    if (new Blob([sample]).size > INPUT_LIMIT || new Blob([body]).size > REQUEST_LIMIT) throw new Error();
    stereoStage = {same,body,pin:review.pin,frames,rate,width};
    stereoFile.value = "";
    stereoStatus.textContent = "стерео WAV подставлен в этой вкладке. Файл ещё не отправлен.";
  } catch {
    if (active()) stereoStatus.textContent = "Нужен двухканальный WAV PCM16 без дополнительных блоков.";
  } finally {
    if (stereoRead === ticket) stereoRead = null;
    syncStereoWAV();
  }
});
function stereoWAVOutput(data, staged) {
  const {pin,frames,rate,width} = staged;
  if (data?.hash !== pin || typeof data.outputs !== "string" || new Blob([data.outputs]).size > 512*1024 ||
      !galleryFields(data.graph?.outputs,"format,windows") ||
      data.graph.outputs.format !== "object" || data.graph.outputs.windows !== "records") return null;
  const o = JSON.parse(data.outputs), f = o?.format;
  if (!galleryFields(o,"format,windows") || !galleryFields(f,"bits_per_sample,channels,frames,rate_hz") ||
      f.bits_per_sample !== 16 || f.channels !== 2 || f.frames !== frames || f.rate_hz !== rate ||
      !Array.isArray(o.windows) || o.windows.length !== Math.ceil(frames/width) || o.windows.length > 512) return null;
  const int = (n, max) => Number.isSafeInteger(n) && n >= 0 && n <= max;
  for (const [i,row] of o.windows.entries()) {
    const start = i*width, end = Math.min(start+width,frames), count = end-start;
    if (!galleryFields(row,"channels,end_frame,start_frame,sum_signal_squares") || row.start_frame !== start || row.end_frame !== end ||
        !int(row.sum_signal_squares,count*4294967296) || !Array.isArray(row.channels) || row.channels.length !== 2 ||
        !row.channels.every(c => galleryFields(c,"negative_full_scale_count,peak_abs,positive_full_scale_count,sum_squares") &&
          int(c.peak_abs,32768) && int(c.sum_squares,count*1073741824) && int(c.negative_full_scale_count,count) &&
          int(c.positive_full_scale_count,count-c.negative_full_scale_count))) return null;
  }
  return JSON.stringify(o,null,2) === data.outputs ? data.outputs : null;
}
stereoRun.addEventListener("click", async () => {
  const staged = stereoStage;
  if (!staged || !staged.same() || stereoRequest || controller !== null) return;
  const request = new AbortController(), {same,body} = staged;
  stereoStage = null;
  stereoRequest = request;
  stereoResult.hidden = true;
  stereoResult.textContent = "";
  stereoStatus.textContent = "Проверяем стерео WAV без воспроизведения…";
  syncStereoWAV();
  const active = () => stereoRequest === request && same();
  const timeout = setTimeout(() => {
    if (active()) clearStereoWAV("Нет ответа от локального Studio.");
  }, PREVIEW_WAIT_MS);
  try {
    const r = await fetch("/api/preview", {method:"POST", credentials:"same-origin", redirect:"error",
      referrerPolicy:"same-origin", headers:{"Content-Type":"application/json"}, body,signal:request.signal});
    if (!active()) return;
    const output = r.ok ? stereoWAVOutput(await r.json(), staged) : null;
    if (!active()) return;
    if (!output) throw new Error();
    stereoResult.textContent = output;
    stereoResult.hidden = false;
    stereoStatus.textContent = "Статистика готова. Звук не воспроизводился.";
  } catch {
    if (active()) stereoStatus.textContent = "Не удалось проверить двухканальный WAV PCM16.";
  } finally {
    clearTimeout(timeout);
    if (stereoRequest === request) {
      stereoRequest = null;
      syncStereoWAV();
    }
  }
});

const MONO_WAV_ID = "mono-pcm16-summary";
const MONO_WAV_PLAN = "5e6e1cfd1adff8648a1dd26edf47bb872f16b4b798c2af9db2e7faffb39db994";
const wavMonoPanel = el("studio-wav-mono-stage"), wavMonoPicker = el("studio-wav-mono-file");
const wavMonoApply = el("studio-wav-mono-apply"), wavMonoDiscard = el("studio-wav-mono-discard");
const wavMonoRun = el("studio-wav-mono-run"), wavMonoStatus = el("studio-wav-mono-status"), wavMonoResult = el("studio-wav-mono-result");
let wavMonoContract = null, wavMonoPending = null, wavMonoOverlay = null;

function currentWAVMono() {
  return !kirovMode && !localDocumentStaged && location.hash === "#" + MONO_WAV_ID &&
    el("builtin-example").value === MONO_WAV_ID && wavMonoContract?.source === formula.value ? wavMonoContract : null;
}
function syncWAVMonoStage() {
  const review = currentWAVMono();
  wavMonoPanel.hidden = !review;
  wavMonoApply.disabled = !review || !wavMonoPicker.files[0] || Boolean(wavMonoPending);
  wavMonoRun.disabled = !review || wavMonoOverlay?.review !== review || wavMonoOverlay.before !== inputs.value;
  wavMonoDiscard.disabled = !review || (!wavMonoPending && !wavMonoOverlay && !wavMonoPicker.files[0] && wavMonoResult.hidden);
}
function clearWAVMonoStage(message = "", clearPicker = true) {
  wavMonoPending = null;
  wavMonoOverlay = null;
  if (clearPicker) wavMonoPicker.value = "";
  wavMonoResult.hidden = true;
  wavMonoResult.textContent = "";
  wavMonoStatus.textContent = message;
  syncWAVMonoStage();
}
wavMonoPicker.addEventListener("change", () => {
  if (previewSubmitter === wavMonoRun) cancelCurrent("Запрос WAV отменён.");
  else clearWAVMonoStage("",false);
});
wavMonoDiscard.addEventListener("click", () => clearWAVMonoStage("Подстановка WAV удалена."));
window.addEventListener("hashchange", () => {
  if (location.hash === "#" + MONO_WAV_ID) {
    syncWAVMonoStage();
    return;
  }
  wavMonoContract = null;
  srtReview = null;
  clearSRTTiming();
  if (previewSubmitter === wavMonoRun) cancelCurrent("Запрос WAV отменён.");
  else clearWAVMonoStage();
});
wavMonoApply.addEventListener("click", async () => {
  const review = currentWAVMono(), file = wavMonoPicker.files[0], before = inputs.value, stamp = revision;
  if (!review || !file || wavMonoPending) return;
  clearWAVMonoStage("",false);
  const cap = 192*1024;
  if (file.size < 12 || file.size > cap) {
    wavMonoStatus.textContent = "Нужен WAV до 192 КиБ включительно. Файл не прочитан.";
    return;
  }
  const ticket = {};
  wavMonoPending = ticket;
  syncWAVMonoStage();
  const active = () => wavMonoPending === ticket && currentWAVMono() === review &&
    revision === stamp && inputs.value === before && wavMonoPicker.files[0] === file;
  try {
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (!active()) return;
    if (bytes.length !== file.size || ![82,73,70,70].every((b,i)=>bytes[i]===b) ||
        ![87,65,86,69].every((b,i)=>bytes[i+8]===b)) throw new Error("Invalid signature");
    const sample = JSON.stringify({data:sampleFileBase64(bytes)});
    if (new Blob([sample]).size > INPUT_LIMIT) throw new Error("WAV too large");
    wavMonoOverlay = {review,before,sample};
    wavMonoPicker.value = "";
    wavMonoStatus.textContent = "WAV подставлен в этой вкладке. Файл ещё не отправлен.";
  } catch {
    if (active()) wavMonoStatus.textContent = "Не удалось подставить файл. Нужна сигнатура RIFF/WAVE.";
  } finally {
    if (wavMonoPending === ticket) wavMonoPending = null;
    syncWAVMonoStage();
  }
});

const PNG_PAIR_ID = "png-pixel-regression";
const PNG_PAIR_PLAN = "2b84486155d4a5ee2d86dadcb02c0e53bd5150ba3c1afc9f12a4d76cc4ee04dd";
const pngPairPanel = el("studio-png-pair"), pngPairBefore = el("studio-png-pair-before");
const pngPairAfter = el("studio-png-pair-after"), pngPairStatus = el("studio-png-pair-status");
const pngPairStage = el("studio-png-pair-stage"), pngPairDiscard = el("studio-png-pair-discard"), pngPairRun = el("studio-png-pair-run");
let pngPairContract = null, pngPairPending = null, pngPairStaged = null;
const pngPairMaskButton = el("download-preview-png-pair-mask");
let pngPairMask = null;

function clearPNGPairMask() {
  pngPairMask = null;
  pngPairMaskButton.hidden = true;
  pngPairMaskButton.disabled = true;
}

function pngPairMaskBytes(data, review) {
  try {
    if (!galleryFields(data,"canonical,graph,hash,outputs") || data.hash !== PNG_PAIR_PLAN ||
        data.hash !== review.pin || data.canonical !== review.canonical) return null;
    const g = data.graph, steps = g?.steps;
    if (!galleryFields(g?.output_refs,"diff,mask_base64") || !galleryFields(g.outputs,"diff,mask_base64") ||
        g.output_refs.diff !== "steps.diff" || g.output_refs.mask_base64 !== "steps.mask" ||
        g.outputs.diff !== "object" || g.outputs.mask_base64 !== "string" ||
        !Array.isArray(steps) || steps.length !== 2) return null;
    for (const [id,operation,output] of [
      ["diff","image.diff_png_rgba8@1.0.0","object"],
      ["mask","image.diff_mask_png_rgba8@1.0.0","string"],
    ]) {
      if (!steps.some((node) => node?.id === id && node.operation === operation && node.output === output &&
          node.implementation === "native" && node.effect === "pure" && !Object.hasOwn(node,"control"))) return null;
    }
    const cap = 512*1024;
    if (typeof data.outputs !== "string" || data.outputs.length > 4*Math.ceil(cap/3)+512) return null;
    const values = JSON.parse(data.outputs);
    if (!galleryFields(values,"diff,mask_base64") || !galleryFields(values.diff,"box,changed,height,total,width") ||
        JSON.stringify(values,null,2) !== data.outputs) return null; // closed stock encoding, including no duplicate members
    const {box,changed,height,total,width} = values.diff;
    const int = Number.isSafeInteger;
    if (![changed,height,total,width].every(int) || width < 1 || width > 2048 || height < 1 || height > 2048 ||
        total !== width*height || total > 1024*1024 || changed < 0 || changed > total) return null;
    if (changed === 0 ? box !== null : !galleryFields(box,"height,width,x,y") ||
        ![box.height,box.width,box.x,box.y].every(int) || box.width < 1 || box.height < 1 ||
        box.x < 0 || box.y < 0 || box.x > width-box.width || box.y > height-box.height ||
        changed > box.width*box.height) return null;
    const b64 = values.mask_base64;
    if (typeof b64 !== "string" || b64.length < 60 || b64.length > 4*Math.ceil(cap/3) ||
        !/^[A-Za-z0-9+/]+={0,2}$/.test(b64)) return null;
    const raw = atob(b64);
    if (raw.length > cap || btoa(raw) !== b64 || !raw.startsWith("\x89PNG\r\n\x1a\n")) return null;
    const bytes = Uint8Array.from(raw, (c) => c.charCodeAt(0));
    const view = new DataView(bytes.buffer);
    let offset = 8, header = false, hasIDAT = false;
    while (offset <= bytes.length-12) {
      const len = view.getUint32(offset);
      if (len > bytes.length-offset-12) return null;
      const type = raw.slice(offset+4,offset+8), start = offset+8, end = start+len;
      let crc = 0xffffffff;
      for (let i=offset+4; i<end; i++) {
        crc ^= bytes[i];
        for (let bit=0; bit<8; bit++) crc = (crc>>>1) ^ (crc & 1 ? 0xedb88320 : 0);
      }
      if (((crc ^ 0xffffffff) >>> 0) !== view.getUint32(end)) return null;
      if (!header) {
        if (type !== "IHDR" || len !== 13 || view.getUint32(start) !== width || view.getUint32(start+4) !== height ||
            bytes[start+8] !== 8 || bytes[start+9] !== 0 || bytes[start+10] !== 0 ||
            bytes[start+11] !== 0 || bytes[start+12] !== 0) return null;
        header = true;
      } else if (type === "IDAT") {
        if (!len) return null;
        hasIDAT = true;
      } else {
        return type === "IEND" && len === 0 && hasIDAT && end+4 === bytes.length ? bytes : null;
      }
      offset = end+4;
    }
  } catch {
    return null;
  }
  return null;
}

function armPNGPairMask(data, review, stamp) {
  const bytes = pngPairMaskBytes(data,review);
  if (bytes === null || stamp !== revision || review !== currentPNGPair() ||
      result.hidden || result.textContent !== data.outputs || el("hash").textContent !== data.hash) return;
  pngPairMask = {bytes,review,stamp,editorInputs:inputs.value,outputs:data.outputs};
  pngPairMaskButton.hidden = false;
  pngPairMaskButton.disabled = false;
}

pngPairMaskButton.addEventListener("click", () => {
  const state = pngPairMask;
  if (!state || pngPairMaskButton.hidden || pngPairMaskButton.disabled || controller !== null ||
      state.stamp !== revision || state.review !== currentPNGPair() || state.editorInputs !== inputs.value ||
      result.hidden || state.outputs !== result.textContent || state.review.pin !== el("hash").textContent) return;
  downloadBinaryPreview(state.bytes,"image/png","atomloom-pixel-difference-mask.png");
});

function currentPNGPair() {
  return !kirovMode && !localDocumentStaged && location.hash === "#" + PNG_PAIR_ID &&
    el("builtin-example").value === PNG_PAIR_ID && pngPairContract?.source === formula.value ? pngPairContract : null;
}
function syncPNGPair() {
  const review = currentPNGPair();
  const chosen = pngPairBefore.files[0] || pngPairAfter.files[0];
  pngPairPanel.hidden = !review;
  pngPairStage.disabled = !review || !pngPairBefore.files[0] || !pngPairAfter.files[0] || Boolean(pngPairPending);
  pngPairRun.disabled = !review || pngPairStaged?.review !== review || pngPairStaged.editorInputs !== inputs.value;
  pngPairDiscard.disabled = !review || (!pngPairPending && !pngPairStaged && !chosen);
}
function clearPNGPair(message = "", clearPickers = true) {
  clearPNGPairMask();
  pngPairPending = null;
  pngPairStaged = null;
  if (clearPickers) {
    pngPairBefore.value = "";
    pngPairAfter.value = "";
  }
  pngPairStatus.textContent = message;
  syncPNGPair();
}
for (const picker of [pngPairBefore,pngPairAfter]) picker.addEventListener("change", () => {
  if (previewSubmitter === pngPairRun) cancelCurrent("Запрос сравнения PNG отменён.");
  else clearPNGPair("",false);
});
pngPairDiscard.addEventListener("click", () => clearPNGPair("Подстановка PNG удалена."));
window.addEventListener("hashchange", () => {
  if (location.hash === "#" + PNG_PAIR_ID) {
    syncPNGPair();
    return;
  }
  pngPairContract = null;
  if (previewSubmitter === pngPairRun) cancelCurrent("Запрос сравнения PNG отменён.");
  else clearPNGPair();
});
pngPairStage.addEventListener("click", async () => {
  const review = currentPNGPair(), before = pngPairBefore.files[0], after = pngPairAfter.files[0];
  const editorInputs = inputs.value, stamp = revision;
  if (!review || !before || !after || pngPairPending) return;
  clearPNGPair("",false);
  const cap = 180*1024;
  if ([before,after].some(file => file.size < 8 || file.size > cap)) {
    pngPairStatus.textContent = "Нужны два PNG не больше 180 КиБ каждый. Файлы не прочитаны.";
    return;
  }
  const ticket = {};
  pngPairPending = ticket;
  syncPNGPair();
  const active = () => pngPairPending === ticket && review === currentPNGPair() && stamp === revision &&
    editorInputs === inputs.value && before === pngPairBefore.files[0] && after === pngPairAfter.files[0];
  try {
    const [a,b] = await Promise.all([before.arrayBuffer(),after.arrayBuffer()]);
    if (!active()) return;
    if (a.byteLength !== before.size || b.byteLength !== after.size) throw new Error("Invalid PNG pair lengths");
    const sample = JSON.stringify({before:samplePNGBase64(new Uint8Array(a)),after:samplePNGBase64(new Uint8Array(b))});
    if (new Blob([sample]).size >= INPUT_LIMIT) throw new Error("PNG pair too large");
    pngPairStaged = {review,editorInputs,sample};
    pngPairBefore.value = "";
    pngPairAfter.value = "";
    pngPairStatus.textContent = "Два PNG подставлены в этой вкладке. Файлы ещё не отправлены.";
  } catch {
    if (active()) pngPairStatus.textContent = "Не удалось подставить оба PNG. Проверьте сигнатуры файлов.";
  } finally {
    if (pngPairPending === ticket) pngPairPending = null;
    syncPNGPair();
  }
});
let sampleTextContract = null, sampleTextHistory = null, sampleTextRequest = null;
// Retain the no-send guard across source/sample edits; editing is not proof
// that staged bytes were removed. Reset only to a known untouched sample.
let localDocumentStaged = "";
const sampleTilesPicker = el("studio-sample-tiles-picker"), sampleTilesOrder = el("studio-sample-tiles-order");
let sampleTileFiles = [];
let sampleRenameOffer = null, sampleRenameHistory = null, sampleRenameRequest = null;
const importer = el("import-file");
const analysis = el("analysis");
const empty = el("empty");
const analysisPanel = el("analysis-panel");
const errorPanel = el("error-panel");
const errorJump = el("error-jump");
const result = el("result");
const resultPlaceholder = el("result-placeholder");
const houseRunSummary = el("studio-house-run-summary");
const cancelPreview = el("cancel-preview");
const previewRequestStatus = el("preview-request-status");

let controller = null;
let previewTimer = null;
let previewSubmitter = null;
let revision = 0;
let canonical = "";
let errorLocation = null;
let traceGraph = null;
let traceOutputCompletion = null;
let lastVisualEdit = null;
let localAppExport = null, localAppExportRequest = null;
const localAppPanel = el("studio-local-app"), localAppOutput = el("studio-local-app-output");
const localAppButton = el("studio-local-app-download"), localAppStatus = el("studio-local-app-status");
let chartLayoutContract = null;
const chartLayoutPanel = el("studio-chart-layout"), chartLayoutOutput = el("studio-chart-layout-output");
const chartLayoutButton = el("studio-chart-layout-run"), chartLayoutStatus = el("studio-chart-layout-status");
let stepDetailContract = null;
const stepDetailPanel = el("studio-step-detail"), stepDetailSelect = el("studio-step-detail-select");
const stepDetailButton = el("studio-step-detail-run"), stepDetailStatus = el("studio-step-detail-status");
let exampleChoiceTicket = 0;
let localReplayRequest = null, localReplayUndo = null;
let localStageContract = null, localStageRequest = null, localStageUndo = null, localStageGeneration = 0;

const SLOT_TIMELINE_ID = "graph-slot-planning";
const SLOT_TIMELINE_PLAN = "9c4400e9ed56aa27437fee4ca76939a5d1493505685db968468ef1ac7227373c";
const slotTimeline = el("studio-slot-timeline"), slotTable = el("studio-slot-table");
const slotRows = el("studio-slot-rows"), slotCanvas = el("studio-slot-canvas");
const slotStatus = el("studio-slot-status"), slotGuide = el("studio-slot-guide");
let slotTimelineEpoch = 0;
function clearSlotTimeline() {
  slotTimeline.hidden = true;
  slotTimeline.open = false;
  slotTable.hidden = true;
  slotGuide.hidden = true;
  slotCanvas.hidden = true;
  slotCanvas.height = 1;
  slotRows.replaceChildren();
  slotStatus.textContent = "";
}
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#" + SLOT_TIMELINE_ID) {
    slotTimelineEpoch++;
    clearSlotTimeline();
  }
});
function slotTimelineValues(raw) {
  if (typeof raw !== "string" || raw.length > 32*1024 || new Blob([raw]).size > 32*1024) return null;
  const integer = Symbol("exactInteger");
  const v = JSON.parse(raw, (_key,value,context) => {
    if (typeof value !== "number") return value;
    const exact = context?.source;
    // Without original token text, even a Number that looks like a safe
    // integer may have been rounded from an alternate JSON lexeme.
    if (typeof exact !== "string" || !/^(?:0|[1-9][0-9]{0,18})$/.test(exact)) throw new Error();
    const n = BigInt(exact);
    if (n > 9223372036854775807n) throw new Error();
    return {[integer]:n};
  });
  const n = (item) => item?.[integer];
  const id = (s) => typeof s === "string" && s.length > 0 && s.length <= 128 && new Blob([s]).size <= 128 &&
    !/[\p{Cc}\p{Bidi_Control}]/u.test(s);
  if (!galleryFields(v,"critical_path,schedule") || !galleryFields(v.schedule,"intervals,makespan,peak") ||
      !galleryFields(v.critical_path,"duration,nodes") || !Array.isArray(v.schedule.intervals) ||
      !Array.isArray(v.critical_path.nodes) || v.schedule.intervals.length > 24) return null;
  const makespan = n(v.schedule.makespan), peak = n(v.schedule.peak), lower = n(v.critical_path.duration);
  if (makespan === undefined || peak === undefined || lower === undefined || lower > makespan ||
      peak > BigInt(v.schedule.intervals.length) || v.critical_path.nodes.length > v.schedule.intervals.length) return null;
  const seen = new Set(), slotEnd = new Map(), rows = [];
  let lastStart = 0n, endMax = 0n;
  for (const row of v.schedule.intervals) {
    if (!galleryFields(row,"end,id,slot,start") || !id(row.id) || seen.has(row.id)) return null;
    const start = n(row.start), end = n(row.end), slot = n(row.slot);
    if (start === undefined || end === undefined || slot === undefined || slot < 1n || slot > 1024n ||
        start < lastStart || end <= start || end > makespan || start < (slotEnd.get(slot) ?? 0n)) return null;
    seen.add(row.id);
    slotEnd.set(slot,end);
    lastStart = start;
    if (end > endMax) endMax = end;
    rows.push({id:row.id,start,end,slot});
  }
  if (endMax !== makespan || (rows.length ? peak < 1n || lower < 1n || !v.critical_path.nodes.length : peak !== 0n) ||
      new Set(v.critical_path.nodes).size !== v.critical_path.nodes.length ||
      !v.critical_path.nodes.every(node => id(node) && seen.has(node))) return null;
  return {rows,makespan,peak,lower};
}
function renderSlotTimeline(data, epoch) {
  if (epoch !== slotTimelineEpoch || kirovMode || location.hash !== "#" + SLOT_TIMELINE_ID ||
      el("builtin-example").value !== SLOT_TIMELINE_ID || data.hash !== SLOT_TIMELINE_PLAN ||
      formula.value !== BUILTIN_EXAMPLES.get(SLOT_TIMELINE_ID)?.formula) return;
  let schedule;
  try { schedule = slotTimelineValues(data.outputs); } catch { /* standard output remains intact */ }
  slotTimeline.hidden = false;
  if (!schedule) {
    slotStatus.textContent = "График доступен для не более чем 24 интервалов с проверенными точными границами. Полный JSON остаётся ниже.";
    return;
  }
  const {rows,makespan,peak,lower} = schedule;
  slotStatus.textContent = rows.length ? `Длительность расписания: ${makespan}. Критический путь: ${lower}. Максимум одновременно занятых слотов: ${peak}.` :
    "Нет задач и запланированных интервалов.";
  for (const row of rows) {
    const tr = document.createElement("tr"), task = document.createElement("th");
    task.scope = "row";
    task.textContent = row.id;
    tr.append(task);
    for (const val of [row.slot,row.start,row.end]) {
      const td = document.createElement("td");
      td.textContent = val.toString();
      tr.append(td);
    }
    slotRows.append(tr);
  }
  slotTable.hidden = !rows.length;
  if (!rows.length) return;
  const width = slotCanvas.width, band = 16;
  slotCanvas.height = rows.length*band;
  const ctx = slotCanvas.getContext("2d");
  if (!ctx) return;
  ctx.fillStyle = "#fff";
  ctx.fillRect(0,0,width,slotCanvas.height);
  for (const [index,row] of rows.entries()) {
    const x = Number(row.start*BigInt(width)/makespan);
    const end = Number(row.end*BigInt(width)/makespan);
    ctx.fillStyle = "#ddE5ED";
    ctx.fillRect(0,index*band+2,width,11);
    ctx.fillStyle = "#2165a3";
    ctx.fillRect(x,index*band+2,Math.max(1,end-x),11);
  }
  slotCanvas.hidden = false;
  slotGuide.hidden = false;
}

// Explain only host exclusions proven by the compiled entry; the backend
// still checks purity, nested targets, pins and input/runtime budgets.
const previewModeNotice = el("studio-preview-mode-notice");
const previewValueAction = form.querySelector('button[value="preview-values"]');
const previewBranchAction = form.querySelector('button[value="preview-if"]');
let previewModeEpoch = 0;

function previewModeExclusions(data, source) {
  const steps = data?.graph?.steps;
  if (typeof data?.hash !== "string" || !/^[0-9a-f]{64}$/.test(data.hash) ||
      !Array.isArray(steps) || steps.length > 128 ||
      (data.bundle !== undefined && typeof data.bundle !== "boolean")) return null;
  const ids = new Set();
  for (const step of steps) {
    if (!step || typeof step.id !== "string" || !STARTER_ID.test(step.id) || ids.has(step.id) ||
        !["pure","read","write","external"].includes(step.effect) ||
        !["native","domain","formula","control"].includes(step.implementation) ||
        (step.implementation === "control" ? typeof step.control !== "string" || !/^[a-z_]+$/.test(step.control) :
          step.control !== undefined && step.control !== "")) return null;
    ids.add(step.id);
  }
  const all = (reason) => ({values:true,branches:true,detail:true,reason,detailReason:""});
  if (steps.length > 64) {
    return all("Шагов верхнего уровня: " + steps.length + ". Для этих режимов предел — 64.");
  }
  if (steps.some(step => step.effect !== "pure")) {
    return all("Эти режимы требуют чистой формулы без внешних действий.");
  }
  const bundle = data.bundle === true;
  const controls = steps.filter(step => step.implementation === "control");
  const authoredBundle = bundle && /^[ \t\r\n]*(?:#[^\n]*\n[ \t\r\n]*)*loom(?=[ \t\r\n])/.test(source);
  const nativeCount = steps.filter(step => ["native","domain"].includes(step.implementation)).length;
  const values = bundle || controls.length > 0;
  const branches = bundle || controls.some(step => step.control !== "if");
  const detail = controls.length > 0 || (bundle && !authoredBundle) || nativeCount === 0;
  if (!values && !branches && !detail) return null;
  const reason = bundle ? "Просмотр всех значений и ветвей IF доступен только для формулы без пакета." :
    controls.length ? "В главной формуле есть управляющие блоки." : "";
  const detailReason = controls.length ? "" :
    bundle && !authoredBundle ? "Для просмотра выбранного шага откройте исходный пакет .loom, а не переносимый JSON." :
    nativeCount === 0 ? "В главной формуле нет нативного шага для выбора." : "";
  return {values,branches,detail,reason,detailReason};
}

function clearPreviewModeNotice() {
  previewModeNotice.hidden = true;
  previewModeNotice.textContent = "";
  previewValueAction.disabled = false;
  previewBranchAction.disabled = false;
}

function invalidatePreviewModeNotice() {
  previewModeEpoch++;
  clearPreviewModeNotice();
}

function showPreviewModeNotice(data, ticket, stamp) {
  if (!ticket || stamp !== revision || ticket.epoch !== previewModeEpoch || ticket.route !== location.hash ||
      ticket.source !== formula.value || ticket.inputs !== inputs.value || kirovMode) return;
  const limits = previewModeExclusions(data,ticket.source);
  if (!limits) return;
  const names = [
    limits.values && "значения всех шагов",
    limits.branches && "ветви IF",
    limits.detail && "входы и результат выбранного шага",
  ].filter(Boolean);
  previewModeNotice.textContent = ["Недоступно: " + names.join(", ") + ".", limits.reason, limits.detailReason,
    "Обычный Preview показывает итоговые выходы чистой формулы."].filter(Boolean).join(" ");
  previewValueAction.disabled = limits.values;
  previewBranchAction.disabled = limits.branches;
  previewModeNotice.hidden = false;
}

window.addEventListener("hashchange",invalidatePreviewModeNotice);
importer.addEventListener("change",invalidatePreviewModeNotice);
el("studio-import-workspace").addEventListener("change",invalidatePreviewModeNotice);
el("builtin-example").addEventListener("change",invalidatePreviewModeNotice);


const selectedTable = el("studio-selected-table"), selectedTableOutput = el("studio-selected-table-output");
const selectedTableShow = el("studio-selected-table-show"), selectedTableStatus = el("studio-selected-table-status");
const selectedTableRegion = el("studio-selected-table-region");
let selectedTableTicket = null, selectedTableEpoch = 0;

function clearSelectedTable() {
  selectedTableTicket = null;
  selectedTable.hidden = true;
  selectedTable.open = false;
  selectedTableOutput.replaceChildren();
  clearSelectedTableRows();
}
function clearSelectedTableRows() {
  selectedTableRegion.hidden = true;
  selectedTableRegion.replaceChildren();
  selectedTableStatus.textContent = "";
  selectedTableShow.disabled = !selectedTableTicket?.ports.has(selectedTableOutput.value);
}
function invalidateSelectedTable() {
  selectedTableEpoch++;
  clearSelectedTable();
  clearSelectedXLSX();
}
window.addEventListener("hashchange",invalidateSelectedTable);
for (const picker of [importer,el("studio-import-workspace"),el("builtin-example")]) {
  picker.addEventListener("change",invalidateSelectedTable);
}
selectedTableOutput.addEventListener("change",clearSelectedTableRows);

function armSelectedTable(raw,t) {
  if (!t || revision !== t.revision || selectedTableEpoch !== t.epoch || formula.value !== t.source ||
      inputs.value !== t.sample || location.hash !== t.route || genericCarrySpecialScope() ||
      !exactVisualPin(raw.hash) || typeof raw.outputs !== "string" || !raw.outputs.isWellFormed() ||
      new Blob([raw.outputs]).size > REQUEST_LIMIT) return;
  const out = raw.graph?.outputs;
  if (!out || typeof out !== "object" || Array.isArray(out)) return;
  const ports = new Set(Object.keys(out).filter(key =>
    /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(key) && out[key] === "records").sort());
  if (!ports.size || ports.size > 128) return;
  const option = (label,value) => {
    const node = document.createElement("option"); node.textContent=label; node.value=value; return node;
  };
  selectedTableTicket = {...t,raw:raw.outputs,ports};
  selectedTableOutput.replaceChildren(option("Выберите выход",""), ...[...ports].map(k=>option(k,k)));
  selectedTable.hidden = false;
  clearSelectedTableRows();
}

const selectedXLSX = el("studio-selected-xlsx"), selectedXLSXOutput = el("studio-selected-xlsx-output");
const selectedXLSXDownload = el("studio-selected-xlsx-download"), selectedXLSXStatus = el("studio-selected-xlsx-status");
const SELECTED_XLSX_LIMIT = 512*1024;
let selectedXLSXTicket = null;

function clearSelectedXLSX() {
  selectedXLSXTicket = null;
  selectedXLSX.hidden = true;
  selectedXLSX.open = false;
  selectedXLSXOutput.replaceChildren();
  selectedXLSXDownload.disabled = true;
  selectedXLSXStatus.textContent = "";
}

function selectedXLSXCurrent(t) {
  return t && revision === t.revision && selectedTableEpoch === t.epoch &&
    formula.value === t.source && inputs.value === t.sample && location.hash === t.route &&
    !genericCarrySpecialScope() && BUILTIN_EXAMPLES.get(el("builtin-example").value)?.formula !== t.source;
}

function armSelectedXLSX(data,t) {
  if (!selectedXLSXCurrent(t) || (data.bundle !== undefined && data.bundle !== false) ||
      !exactVisualPin(data.hash) || typeof data.outputs !== "string" || !data.outputs.isWellFormed() ||
      new Blob([data.outputs]).size > REQUEST_LIMIT) return;
  const graph = data.graph;
  if (!isPortMap(graph?.outputs) || !isPortMap(graph.output_refs) ||
      !Array.isArray(graph.steps) || graph.steps.length > 2048) return;
  const id = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  const keys = Object.keys(graph.outputs);
  if (!keys.length || keys.length > 128) return;
  const steps = new Map();
  for (const node of graph.steps) {
    if (typeof node?.id !== "string" || !id.test(node.id) || steps.has(node.id) ||
        node.effect !== "pure" || node.implementation !== "native" || node.control) return;
    steps.set(node.id,node);
  }
  const ports = new Set(keys.filter(port => {
    if (!id.test(port) || graph.outputs[port] !== "string" || !Object.hasOwn(graph.output_refs,port)) return false;
    const ref = graph.output_refs[port];
    if (typeof ref !== "string" || !ref.startsWith("steps.")) return false;
    return steps.get(ref.slice(6))?.operation === "worksheet.encode_xlsx_typed@1.0.0";
  }).sort());
  if (!ports.size) return;
  selectedXLSXTicket = {...t,hash:data.hash,raw:data.outputs,ports,keys:new Set(keys)};
  selectedXLSXOutput.replaceChildren();
  addOption(selectedXLSXOutput,"","Выберите выход");
  for (const port of ports) addOption(selectedXLSXOutput,port,port);
  selectedXLSXOutput.value = "";
  selectedXLSX.hidden = false;
  selectedXLSXDownload.disabled = true;
}

function selectedXLSXBytes(raw,port,keys) {
  let token = null, seen = 0;
  const parser = recordTableScanner(raw);
  parser.members(128,(key,span) => {
    if (!keys.has(key)) throw new Error();
    seen++;
    if (key !== port) return;
    if (span.kind !== '"' || span.end - span.start > 4*Math.ceil(SELECTED_XLSX_LIMIT/3)+2) throw new Error();
    token = JSON.parse(raw.slice(span.start,span.end));
  });
  parser.finish();
  if (seen !== keys.size || !token || !/^[A-Za-z0-9+/]+={0,2}$/.test(token)) throw new Error();
  const decoded = atob(token);
  if (decoded.length > SELECTED_XLSX_LIMIT || !decoded.startsWith("PK\x03\x04") || btoa(decoded) !== token) throw new Error();
  return Uint8Array.from(decoded,character => character.charCodeAt(0));
}

selectedXLSXOutput.addEventListener("change",() => {
  selectedXLSXStatus.textContent = "";
  selectedXLSXDownload.disabled = !selectedXLSXTicket?.ports.has(selectedXLSXOutput.value);
});
selectedXLSXDownload.addEventListener("click",() => {
  const ticket = selectedXLSXTicket, port = selectedXLSXOutput.value;
  if (!selectedXLSXCurrent(ticket) || !ticket.ports.has(port) || selectedXLSX.hidden || !selectedXLSX.open ||
      result.hidden || controller !== null || el("hash").textContent !== ticket.hash) return;
  try {
    const bytes = selectedXLSXBytes(ticket.raw,port,ticket.keys);
    downloadBinaryPreview(bytes,"application/octet-stream","atomloom-output.xlsx");
    selectedXLSXStatus.textContent = "Файл передан браузеру. Новый запуск не выполнялся.";
  } catch {
    selectedXLSXStatus.textContent = "Не удалось скачать XLSX: проверьте размер и формат результата.";
  }
});

// Scan native JSON without ever materializing a numeric JS value. The
// scanner returns only offsets; unselected sibling values are not decoded.
function recordTableScanner(text) {
  let i=0;
  const ws=()=>{ while (i<text.length && /[ \t\n\r]/.test(text[i])) i++; };
  const accept=(c)=>{ws();if(text[i]!==c)return false;i++;return true;};
  const must=(c)=>{if(!accept(c))throw new Error();};
  const str=()=>{
    ws(); const start=i;
    if(text[i++]!=='"')throw new Error();
    for (;i<text.length;) {
      const c=text[i++];
      if(c==='"')return text.slice(start,i);
      if(c.charCodeAt(0)<32)throw new Error();
      if(c==="\\") {
        const esc=text[i++];
        if(esc==="u") {
          if(!/^[a-fA-F0-9]{4}$/.test(text.slice(i,i+4)))throw new Error();
          i+=4;
        } else if(!esc || !'"\\/bfnrt'.includes(esc))throw new Error();
      }
    }
    throw new Error();
  };
  const token=/(?:0|-?[1-9]\d{0,18}|true|false|null)/y;
  const value=(depth=0)=>{
    if(depth>48)throw new Error();
    ws();const start=i, c=text[i];
    if(c==='"')str();
    else if(c==="{" || c==="["){
      i++;const end=c==="{"?"}":"]";
      if(!accept(end)){
        do{
          if(c==="{"){str();must(":");}
          value(depth+1);
        }while(accept(","));
        must(end);
      }
    }else{
      token.lastIndex=i;
      if(!token.exec(text))throw new Error();
      i=token.lastIndex;
    }
    return {start,end:i,kind:c};
  };
  const members=(max,visit)=>{
    must("{");const seen=new Set();
    if(accept("}"))return;
    do{
      const key=JSON.parse(str());
      if(!key.isWellFormed()||seen.has(key)||seen.size===max)throw new Error();
      seen.add(key);must(":");visit(key,value());
    }while(accept(","));
    must("}");
  };
  return {accept,must,value,members,finish(){ws();if(i!==text.length)throw new Error();}};
}

function selectedRecordGrid(raw,port) {
  const encoder=new TextEncoder();
  const within=(text,max)=>encoder.encode(text).length<=max;
  let selected=null;
  let parser=recordTableScanner(raw);
  parser.members(128,(name,span)=>{if(name===port)selected=span;});parser.finish();
  if(!selected || selected.kind!=="[")throw new Error();
  const slice=raw.slice(selected.start,selected.end);
  if(!within(slice,64*1024))throw new Error();
  parser=recordTableScanner(slice);
  const rows=[],columns=new Set();
  parser.must("[");
  if(!parser.accept("]")){
    do{
      if(rows.length===20)throw new Error();
      const row=new Map();
      parser.members(12,(key,span)=>{
        if(!within(key,256))throw new Error();
        columns.add(key);if(columns.size>12)throw new Error();
        const raw=slice.slice(span.start,span.end);
        const kind=span.kind;
        let text;
        if(kind==="{")text="Объект";
        else if(kind==="[")text="Массив";
        else if(kind==='"'){
          const decoded=JSON.parse(raw);
          if(!decoded.isWellFormed()||!within(decoded,256))throw new Error();
          text=raw; // Quotes distinguish text "null" and empty text from null/absence.
        }else{
          if(/^[-0-9]/.test(raw)){
            const n=BigInt(raw);
            if(n < -9223372036854775808n || n > 9223372036854775807n)throw new Error();
          }
          text=raw;
        }
        row.set(key,text);
      });
      rows.push(row);
    }while(parser.accept(","));
    parser.must("]");
  }
  parser.finish();
  return {columns:[...columns].sort(), rows};
}

selectedTableShow.addEventListener("click",()=>{
  const t=selectedTableTicket, output=selectedTableOutput.value;
  if(!t||!t.ports.has(output)||selectedTable.hidden||!selectedTable.open||controller!==null||
      revision!==t.revision||selectedTableEpoch!==t.epoch||formula.value!==t.source||
      inputs.value!==t.sample||location.hash!==t.route||genericCarrySpecialScope())return;
  clearSelectedTableRows();
  try {
    const grid=selectedRecordGrid(t.raw,output);
    if(!grid.rows.length){selectedTableStatus.textContent="Нет строк.";return;}
    if(!grid.columns.length){selectedTableStatus.textContent="В строках нет полей. Доступен исходный JSON.";return;}
    const node=(tag,text)=>{const e=document.createElement(tag);if(text!==undefined)e.textContent=text;return e;};
    const table=node("table"), head=node("thead"), headers=node("tr"), body=node("tbody");
    for(const key of grid.columns){const th=node("th",key);th.scope="col";headers.append(th);}
    head.append(headers);
    for(const row of grid.rows){
      const tr=node("tr");
      for(const key of grid.columns)tr.append(node("td",row.has(key)?row.get(key):"Нет поля"));
      body.append(tr);
    }
    table.append(node("caption",output),head,body);
    selectedTableRegion.replaceChildren(table);
    selectedTableRegion.hidden=false;
  } catch {
    selectedTableStatus.textContent="Таблица не показана: неподдерживаемый формат или превышен лимит. Доступен исходный JSON.";
  }
});

const carryPanel = el("studio-carry"), carryOutput = el("studio-carry-output"), carryInput = el("studio-carry-input");
const carryButton = el("studio-carry-apply"), carryKind = el("studio-carry-kind"), carryStatus = el("studio-carry-status");
const carryKinds = new Set(["records","object","array"]);
let carryTicket = null, carryRequest = null, carryRouteEpoch = 0;

function clearGenericCarry() {
  carryRequest?.abort();
  carryRequest = carryTicket = null;
  carryPanel.hidden = true;
  carryPanel.open = false;
  carryButton.disabled = true;
  carryOutput.replaceChildren();
  carryInput.replaceChildren();
  carryKind.textContent = carryStatus.textContent = "";
}

function genericCarrySpecialScope() {
  return kirovMode || !!localDocumentStaged || /^(?:#(?:kirov(?:-|$)|houses(?:-|$)))/.test(location.hash) ||
    /^(?:kirov-|house-kirov-)/.test(el("builtin-example").value);
}

function genericCarryCurrent(t) {
  return !!t && carryTicket === t && revision === t.revision && carryRouteEpoch === t.epoch &&
    formula.value === t.source && inputs.value === t.sample && location.hash === t.route &&
    !genericCarrySpecialScope() && !carryPanel.hidden;
}

function updateGenericCarryChoice() {
  carryRequest?.abort();
  carryRequest = null;
  carryStatus.textContent = "";
  const kind = carryTicket?.out.get(carryOutput.value);
  for (const option of carryInput.options) {
    option.disabled = option.value !== "" && carryTicket?.in.get(option.value) !== kind;
  }
  if (carryInput.selectedOptions[0]?.disabled) carryInput.value = "";
  const matching = kind && carryTicket.in.get(carryInput.value) === kind;
  carryKind.textContent = matching ? "Тип: " + kind : "";
  carryButton.disabled = !matching;
}

function armGenericCarry(data,t) {
  if (!t || revision !== t.revision || carryRouteEpoch !== t.epoch || formula.value !== t.source ||
      inputs.value !== t.sample || location.hash !== t.route || genericCarrySpecialScope() ||
      !exactVisualPin(data.hash) || typeof data.outputs !== "string" || !data.outputs.isWellFormed() ||
      new Blob([data.outputs]).size > INPUT_LIMIT) return;
  const ports = (map) => {
    if (!map || typeof map !== "object" || Array.isArray(map)) return new Map();
    return new Map(Object.entries(map).filter(([key,kind]) =>
      /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(key) && carryKinds.has(kind)));
  };
  const out = ports(data.graph?.outputs), ins = ports(data.graph?.inputs);
  const inputKinds = new Set(ins.values());
  for (const [key,kind] of out) if (!inputKinds.has(kind)) out.delete(key);
  const outputKinds = new Set(out.values());
  for (const [key,kind] of ins) if (!outputKinds.has(kind)) ins.delete(key);
  if (!out.size || !ins.size) return;
  const option = (name,value) => {
    const e = document.createElement("option"); e.textContent = name; e.value = value; return e;
  };
  carryTicket = {...t,hash:data.hash,result:data.outputs,out,in:ins};
  carryPanel.hidden = false;
  carryOutput.replaceChildren(option("Выберите выход",""), ...[...out.keys()].sort().map(k => option(k,k)));
  carryInput.replaceChildren(option("Выберите вход",""), ...[...ins.keys()].sort().map(k => option(k,k)));
  updateGenericCarryChoice();
}

for (const picker of [carryOutput,carryInput]) picker.addEventListener("change",updateGenericCarryChoice);
const carryVisibility = new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null) && carryRequest) updateGenericCarryChoice();
});
carryVisibility.observe(carryPanel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
window.addEventListener("hashchange",() => { carryRouteEpoch++; clearGenericCarry(); });
for (const picker of [importer,el("studio-import-workspace"),el("builtin-example")]) {
  picker.addEventListener("change",() => { carryRouteEpoch++; clearGenericCarry(); });
}
carryButton.addEventListener("click", async () => {
  const t = carryTicket, output = carryOutput.value, input = carryInput.value;
  if (!genericCarryCurrent(t) || controller !== null || carryRequest || carryButton.disabled ||
      !carryPanel.open || !globalThis.crypto?.subtle || !t.out.get(output) || t.out.get(output) !== t.in.get(input)) return;
  const current = new AbortController();
  carryRequest = current;
  carryButton.disabled = true;
  carryStatus.textContent = "Проверяем выбранные выход и вход…";
  const active = () => genericCarryCurrent(t) && carryRequest === current && !current.signal.aborted &&
    carryPanel.open && carryOutput.value === output && carryInput.value === input && controller === null;
  const timer = window.setTimeout(() => current.abort(),PREVIEW_WAIT_MS);
  try {
    const encode = (s) => {
      if (!s.isWellFormed()) throw new Error();
      return new TextEncoder().encode(s);
    };
    const [sourcePin,inputPin,resultPin] = await Promise.all([t.source,t.sample,t.result].map(s => hubReviewDigest(encode(s))));
    if (!active()) return;
    const body = JSON.stringify({action:"carry_workspace_input",formula:t.source,expected_source:sourcePin,
      expected_plan:t.hash,inputs:t.sample,expected_inputs:inputPin,result:t.result,expected_result:resultPin,output,input});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      carryStatus.textContent = "Вход и результат вместе превышают лимит запроса.";
      return;
    }
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",body,signal:current.signal});
    if (!active()) return;
    if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
    const reply = await response.json();
    if (!active()) return;
    if (!galleryFields(reply,"hash,inputs") || reply.hash !== t.hash || typeof reply.inputs !== "string" ||
        reply.inputs === t.sample || !reply.inputs.isWellFormed() || new Blob([reply.inputs]).size > INPUT_LIMIT ||
        new Blob([JSON.stringify({formula:t.source,inputs:reply.inputs,execute:true})]).size > REQUEST_LIMIT) throw new Error();
    clearGenericCarry();
    inputs.value = reply.inputs;
    inputs.dispatchEvent(new Event("input",{bubbles:true}));
    status.textContent = "Вход " + input + " обновлён только в редакторе. Preview не запускался, файлы не сохранены.";
  } catch {
    if (active()) carryStatus.textContent = "Не удалось подставить значение. Вход не изменён.";
  } finally {
    window.clearTimeout(timer);
    if (carryRequest === current) {
      carryRequest = null;
      if (genericCarryCurrent(t) && carryPanel.open) carryButton.disabled = false;
      if (current.signal.aborted && genericCarryCurrent(t)) carryStatus.textContent = "Проверка остановлена. Вход не изменён.";
    }
  }
});

const NEXT_STATE_PLAN = "adef7594fb90a630010c39d91d1f31115d5b879394b260a4b69ca3d84633408e";
const nextStateButton = el("apply-next-state");
const nextStateStatus = el("next-state-status");
let nextStateTransfer = null;

function exactObjectMemberSpan(text, key, opening = "{") {
  // Parse only to validate grammar; never use its potentially rounded numbers.
  const root = JSON.parse(text);
  if (root === null || Array.isArray(root) || typeof root !== "object") throw new Error();
  let i = 0;
  const whitespace = () => { while (/[ \t\r\n]/.test(text[i] ?? "")) i++; };
  function stringEnd() {
    if (text[i++] !== '"') throw new Error();
    while (i < text.length) {
      const c = text[i++];
      if (c === '"') return;
      if (c === "\\") i++;
    }
    throw new Error();
  }
  const names = new Set();
  let match = null;
  whitespace();
  i++; // validated top-level opening brace
  while (true) {
    whitespace();
    if (text[i] === "}") break;
    const nameStart = i;
    stringEnd();
    const name = JSON.parse(text.slice(nameStart, i));
    if (names.has(name)) throw new Error();
    names.add(name);
    whitespace();
    i++; // validated colon
    whitespace();
    const start = i;
    let depth = 0;
    while (i < text.length) {
      const c = text[i];
      if ((c === "," || c === "}") && depth === 0) break;
      if (c === '"') {
        stringEnd();
        continue;
      }
      if (c === "{" || c === "[") depth++;
      if (c === "}" || c === "]") depth--;
      i++;
    }
    let end = i;
    while (end > start && /[ \t\r\n]/.test(text[end - 1])) end--;
    if (name === key) {
      if (opening !== null && text[start] !== opening) throw new Error();
      match = {start, end};
    }
    if (text[i] === "}") break;
    i++;
  }
  if (!match) throw new Error();
  return match;
}

function stageExactNextState(sample, raw) {
  const target = exactObjectMemberSpan(sample, "state");
  const next = exactObjectMemberSpan(raw, "next_state");
  const from = sample.slice(target.start,target.end), to = raw.slice(next.start,next.end);
  if (from === to) return null;
  return sample.slice(0,target.start) + to + sample.slice(target.end);
}

function clearNextStateTransfer() {
  nextStateTransfer = null;
  nextStateButton.hidden = true;
  nextStateStatus.textContent = "";
}

function armNextStateTransfer(data, ticket) {
  if (!ticket || ticket.revision !== revision || ticket.source !== formula.value || ticket.sample !== inputs.value ||
      ticket.route !== location.hash || kirovMode || localDocumentStaged || data.hash !== NEXT_STATE_PLAN ||
      data.graph?.inputs?.state !== "object" || data.graph?.outputs?.next_state !== "object" ||
      typeof data.outputs !== "string" || new Blob([data.outputs]).size > INPUT_LIMIT) return;
  try {
    const updated = stageExactNextState(ticket.sample,data.outputs);
    if (updated === null || new Blob([updated]).size > INPUT_LIMIT ||
        new Blob([JSON.stringify({formula:ticket.source,inputs:updated,execute:true})]).size > REQUEST_LIMIT) return;
    nextStateTransfer = {...ticket,updated};
    nextStateButton.hidden = false;
  } catch {
    // A malformed or ineligible sample never gains the transfer action.
  }
}

nextStateButton.addEventListener("click", () => {
  const t = nextStateTransfer;
  if (!t || controller !== null || t.revision !== revision || t.source !== formula.value || t.sample !== inputs.value ||
      t.route !== location.hash || kirovMode || localDocumentStaged || nextStateButton.hidden) return;
  clearNextStateTransfer();
  inputs.value = t.updated;
  inputs.dispatchEvent(new Event("input",{bubbles:true}));
  nextStateStatus.textContent = "Вход state обновлён только в этой вкладке. Для нового расчёта нажмите Preview.";
});
window.addEventListener("hashchange",clearNextStateTransfer);
importer.addEventListener("change",clearNextStateTransfer);
el("studio-import-workspace").addEventListener("change",clearNextStateTransfer);
el("builtin-example").addEventListener("change",clearNextStateTransfer);

const HISTORY_CAPTURE_SOURCE = "db57ff4af92452b93af62c255f87f7b36e43febcd88fa29b120cf2155761d6f4";
const HISTORY_CAPTURE_BYTES = 256*1024;
const historyCapturePanel = el("studio-history-capture");
const historyCaptureFile = el("studio-history-capture-file");
const historyCapturePrepare = el("studio-history-capture-prepare");
const historyCaptureApply = el("studio-history-capture-apply");
const historyCaptureStatus = el("studio-history-capture-status");
let historyCaptureTicket = null, historyCaptureReady = null, historyCaptureGeneration = 0;

function exactCaptureInteger(text) {
  if (!/^(?:0|[1-9][0-9]{0,18})$/.test(text)) throw new Error();
  const value = BigInt(text);
  if (value > 9223372036854775807n) throw new Error();
  return value;
}

function uniqueCaptureJSON(text, reviver, depthLimit = 6) {
  const value = JSON.parse(text, reviver);
  // JSON.parse establishes grammar; this scan only refuses duplicate keys
  // (including escaped spellings) and excessive depth before staging.
  const token = /"(?:[^"\\]|\\[\s\S])*"|[{}\[\]]/g;
  const scopes = [];
  for (const match of text.matchAll(token)) {
    const word = match[0];
    if (word === "{" || word === "[") {
      scopes.push(word === "{" ? new Set() : null);
      if (scopes.length > depthLimit) throw new Error();
    } else if (word === "}" || word === "]") {
      scopes.pop();
    } else if (scopes.at(-1)) {
      let i = match.index + word.length;
      while (/[ \t\r\n]/.test(text[i] ?? "")) i++;
      if (text[i] !== ":") continue;
      const key = JSON.parse(word), keys = scopes.at(-1);
      if (keys.has(key)) throw new Error();
      keys.add(key);
    }
  }
  return value;
}

const historyChanges = el("kirov-history-changes");
const historyChangesRows = el("kirov-history-changes-rows");
const historyChangesEmpty = el("kirov-history-changes-empty");
const historyChangesTable = el("kirov-history-changes-table");
const HISTORY_CHANGES_OUTPUTS = "card_outcomes,coverage,new,next_history,next_snapshot,next_state,price_changes,unobserved";
let historyChangesGeneration = 0;

function clearHistoryChanges() {
  historyChangesGeneration++;
  historyChanges.hidden = historyChangesTable.hidden = historyChangesEmpty.hidden = true;
  historyChangesRows.replaceChildren();
}

function historyChangeRows(raw,sample) {
  const within = text => typeof text === "string" && text.length <= INPUT_LIMIT && new Blob([text]).size <= INPUT_LIMIT;
  if (!within(raw) || !within(sample)) return null;
  try {
    const parse = text => uniqueCaptureJSON(text,(_key,value,context) => {
      if (typeof value !== "number") return value;
      const token = context?.source;
      if (typeof token !== "string" || !/^(?:0|-?[1-9][0-9]{0,18})$/.test(token)) throw new Error();
      const exact = BigInt(token);
      if (exact < -9223372036854775808n || exact > 9223372036854775807n) throw new Error();
      return exact;
    });
    const out = parse(raw), submitted = parse(sample);
    const positive = value => typeof value === "bigint" && value > 0n;
    const object = value => value !== null && typeof value === "object" && !Array.isArray(value);
    const exact = (a,b) => {
      if (a === b) return true;
      if (Array.isArray(a)) return Array.isArray(b) &&
        a.length === b.length && a.every((v,i) => exact(v,b[i]));
      return object(a) && object(b) && Object.keys(a).length === Object.keys(b).length &&
        Object.keys(a).every(key => Object.hasOwn(b,key) && exact(a[key],b[key]));
    };
    const patterns = new Map([["m2bomber",/^m2bomber:[0-9]{3,20}$/],
      ["mirkvartir",/^mirkvartir:[0-9]{7,20}$/]]);
    const requireID = row => {
      if (typeof row?.id !== "string" || patterns.get(row.source)?.exec(row.id)?.[0] !== row.id) throw new Error();
      return row.id;
    };
    const e6 = (n,limit) => typeof n === "bigint" && n >= -limit && n <= limit;
    const coordinate = row => e6(row.lon_e6,180000000n) && e6(row.lat_e6,90000000n);
    function observedRow(row, stock = false) {
      const required = ["id","lat_e6","lon_e6","price_rub","source"];
      const labels = ["address","description","title","url"];
      const allowed = new Set([...required,...labels,"photos","status"]);
      if (!object(row) || !required.every(key => Object.hasOwn(row,key)) ||
          !Object.keys(row).every(key => allowed.has(key)) || (stock && Object.keys(row).length !== allowed.size) ||
          (Object.hasOwn(row,"status") && row.status !== "observed") || !coordinate(row) || !positive(row.price_rub) ||
          !labels.every(key => !Object.hasOwn(row,key) || (typeof row[key] === "string" && row[key].length <= 4096)) ||
          (Object.hasOwn(row,"photos") && (!Array.isArray(row.photos) || row.photos.length > 8 ||
            !row.photos.every(url => typeof url === "string" && url.length <= 384)))) throw new Error();
      return requireID(row);
    }
    function snapshotMap(rows) {
      if (!Array.isArray(rows) || rows.length > 32) throw new Error();
      const byID = new Map();
      for (const row of rows) {
        const id = observedRow(row);
        if (byID.has(id)) throw new Error();
        byID.set(id,row);
      }
      return byID;
    }
    function stateMap(state) {
      if (!galleryFields(state,"captured_at,polygon,price_history,snapshot") ||
          typeof state.captured_at !== "bigint" || state.captured_at < 0n ||
          !Array.isArray(state.polygon) || state.polygon.length < 3 || state.polygon.length > 64 ||
          !state.polygon.every(point => galleryFields(point,"lat_e6,lon_e6") && coordinate(point)) ||
          !object(state.price_history)) throw new Error();
      const registry = snapshotMap(state.snapshot), ids = Object.keys(state.price_history);
      if (ids.length !== registry.size) throw new Error();
      for (const id of ids) {
        const points = state.price_history[id];
        if (!registry.has(id) || !Array.isArray(points) || points.length < 1 || points.length > 24) throw new Error();
        let time = 0n, price;
        for (const point of points) {
          if (!galleryFields(point,"at,price_rub") || !positive(point.at) || point.at <= time ||
              point.at > state.captured_at || !positive(point.price_rub)) throw new Error();
          time = point.at;
          price = point.price_rub;
        }
        if (price !== registry.get(id).price_rub) throw new Error();
      }
      return registry;
    }
    if (!galleryFields(out,HISTORY_CHANGES_OUTPUTS) || out.coverage !== "partial_saved_cards" ||
        !galleryFields(submitted,"captured_at,cards,state") || !positive(submitted.captured_at) ||
        !Array.isArray(out.card_outcomes) || out.card_outcomes.length < 1 || out.card_outcomes.length > 8 ||
        !Array.isArray(submitted.cards) || submitted.cards.length !== out.card_outcomes.length ||
        !Array.isArray(out.new) || !Array.isArray(out.price_changes) || !Array.isArray(out.unobserved) ||
        out.new.length + out.price_changes.length > out.card_outcomes.length ||
        out.new.length + out.price_changes.length + out.unobserved.length > 32) return null;
    const previous = stateMap(submitted.state), next = stateMap(out.next_state);
    if (submitted.captured_at <= submitted.state.captured_at || out.next_state.captured_at !== submitted.captured_at ||
        !exact(out.next_state.polygon,submitted.state.polygon) || !exact(out.next_snapshot,out.next_state.snapshot) ||
        !exact(out.next_history,out.next_state.price_history) || [...previous.keys()].some(id => !next.has(id))) return null;
    const outcomes = new Map();
    for (const [i,row] of out.card_outcomes.entries()) {
      const card = submitted.cards[i];
      if (!galleryFields(row,"id,source,state") || !["observed","no_positive_observation"].includes(row.state) ||
          !galleryFields(card,"html,id,source,url") || typeof card.html !== "string" || typeof card.url !== "string") return null;
      const id = requireID(row);
      if (outcomes.has(id) || requireID(card) !== id) return null;
      outcomes.set(id,row.state);
    }
    const rows = [], seen = new Set();
    const price = value => value.toString().replace(/\B(?=(\d{3})+(?!\d))/g,"\u00a0") + "\u00a0₽";
    function add(row,state,description) {
      const id = requireID(row), points = out.next_history[id], before = previous.get(id), after = next.get(id);
      if (seen.has(id) || !after || (state !== "retained" && outcomes.get(id) !== "observed")) throw new Error();
      let display;
      if (state === "changed") {
        if (before?.price_rub !== row.before_price_rub || after.price_rub !== row.after_price_rub ||
            !exact(points.slice(0,-1),submitted.state.price_history[id]?.slice(-23)) ||
            points.at(-1).at !== submitted.captured_at) throw new Error();
        display = price(row.before_price_rub)+" → "+price(row.after_price_rub);
      } else {
        if (observedRow(row,state === "new") !== id || !exact(row,after)) throw new Error();
        if (state === "new" ? before || points.length !== 1 || points[0].at !== submitted.captured_at :
            !before || !exact(row,before) || !exact(points,submitted.state.price_history[id])) throw new Error();
        display = price(row.price_rub);
      }
      seen.add(id);
      rows.push([row.source === "m2bomber" ? "M2Bomber" : "МирКвартир",id,description,display]);
    }
    for (const row of out.new) add(row,"new","Новое наблюдение");
    for (const row of out.price_changes) {
      if (!galleryFields(row,"after_price_rub,before_price_rub,id,source") ||
          !positive(row.before_price_rub) || !positive(row.after_price_rub) ||
          row.before_price_rub === row.after_price_rub) return null;
      add(row,"changed","Цена изменилась");
    }
    for (const row of out.unobserved) {
      const evidence = outcomes.get(requireID(row));
      // The pinned plan defines unobserved as prior (all within the polygon)
      // minus current positives within the same polygon.
      add(row,"retained", evidence === "observed" ? "Сохранено: текущее наблюдение вне полигона" :
        evidence === "no_positive_observation" ? "Сохранено: карточка не дала положительного наблюдения" :
        "Сохранено: карточка не передана");
    }
    for (const [id,row] of next) {
      if (seen.has(id)) continue;
      // The only unlisted rows are currently observed with unchanged price.
      if (outcomes.get(id) !== "observed" || previous.get(id)?.price_rub !== row.price_rub ||
          !exact(out.next_history[id],submitted.state.price_history[id])) return null;
    }
    return rows;
  } catch { return null; }
}

async function renderHistoryChanges(data,ticket,signal) {
  const current = () => ticket && !signal.aborted && ticket.revision === revision && ticket.source === formula.value &&
    ticket.sample === inputs.value && ticket.route === location.hash && !kirovMode && !localDocumentStaged;
  if (!current() || data.hash !== NEXT_STATE_PLAN ||
      !galleryFields(data.graph?.inputs,"captured_at,cards,state") ||
      data.graph.inputs.captured_at !== "int64" || data.graph.inputs.cards !== "records" ||
      data.graph.inputs.state !== "object" || !galleryFields(data.graph?.outputs,HISTORY_CHANGES_OUTPUTS) ||
      Object.entries({card_outcomes:"records",coverage:"string",new:"records",next_history:"object",next_snapshot:"records",
        next_state:"object",price_changes:"records",unobserved:"records"}).some(([key,type]) => data.graph.outputs[key] !== type) ||
      !crypto.subtle) return;
  const generation = historyChangesGeneration;
  try {
    const digest = await hubReviewDigest(new TextEncoder().encode(ticket.source));
    if (!current() || generation !== historyChangesGeneration || digest !== HISTORY_CAPTURE_SOURCE) return;
    const rows = historyChangeRows(data.outputs,ticket.sample);
    if (!rows) return;
    const fragment = document.createDocumentFragment();
    for (const values of rows) {
      const tr = document.createElement("tr");
      for (const value of values) {
        const td = document.createElement("td");
        td.textContent = value;
        tr.append(td);
      }
      fragment.append(tr);
    }
    historyChangesRows.replaceChildren(fragment);
    historyChangesTable.hidden = rows.length === 0;
    historyChangesEmpty.hidden = rows.length !== 0;
    historyChanges.hidden = false;
  } catch { /* Optional display; never alter the raw response or continuation. */ }
}

window.addEventListener("hashchange",clearHistoryChanges);
importer.addEventListener("change",clearHistoryChanges);
el("studio-import-workspace").addEventListener("change",clearHistoryChanges);
el("builtin-example").addEventListener("change",clearHistoryChanges);

function stageExactHistoryCapture(sample, raw, source) {
  if (new Blob([raw]).size > HISTORY_CAPTURE_BYTES || raw.includes("\0") ||
      new Blob([sample]).size > INPUT_LIMIT) throw new Error();
  const values = uniqueCaptureJSON(raw);
  if (!galleryFields(values,"captured_at,cards") || !Array.isArray(values.cards) ||
      values.cards.length < 1 || values.cards.length > 8 ||
      !values.cards.every(card => galleryFields(card,"html,id,source,url") &&
          Object.values(card).every(v => typeof v === "string" && v.length > 0 &&
            !v.includes("\0") && v.isWellFormed()))) throw new Error();
  const cards = exactObjectMemberSpan(raw,"cards","[");
  const clock = exactObjectMemberSpan(raw,"captured_at",null);
  const clockText = raw.slice(clock.start,clock.end);
  const previous = exactObjectMemberSpan(sample,"state");
  const priorText = sample.slice(previous.start,previous.end);
  const priorClock = exactObjectMemberSpan(priorText,"captured_at",null);
  if (exactCaptureInteger(clockText) <= exactCaptureInteger(priorText.slice(priorClock.start,priorClock.end))) throw new Error();
  const edits = [
    {...exactObjectMemberSpan(sample,"cards","["), value:raw.slice(cards.start,cards.end)},
    {...exactObjectMemberSpan(sample,"captured_at",null), value:clockText},
  ].sort((a,b) => b.start-a.start);
  const updated = edits.reduce((s,edit) => s.slice(0,edit.start)+edit.value+s.slice(edit.end),sample);
  if (new Blob([updated]).size > INPUT_LIMIT ||
      new Blob([JSON.stringify({formula:source,inputs:updated,execute:true,plain_text_export:true})]).size > REQUEST_LIMIT) throw new Error();
  return {updated,count:values.cards.length};
}

function clearPreparedHistoryCapture() {
  historyCaptureGeneration++;
  historyCaptureReady = null;
  historyCaptureApply.disabled = true;
  historyCapturePrepare.disabled = !historyCaptureTicket || !historyCapturePanel.open || !historyCaptureFile.files[0];
  historyCaptureStatus.textContent = "";
}

function resetHistoryCapture() {
  historyCaptureTicket = null;
  historyCapturePanel.hidden = true;
  historyCapturePanel.open = false;
  historyCaptureFile.value = "";
  clearPreparedHistoryCapture();
}

function currentHistoryCapture(t) {
  return t && t.revision === revision && t.source === formula.value && t.sample === inputs.value &&
    t.route === location.hash && !kirovMode && !localDocumentStaged;
}

async function armHistoryCapture(data, inspect, stamp) {
  if (!inspect || stamp !== revision || inspect.epoch !== previewModeEpoch ||
      inspect.route !== location.hash || inspect.source !== formula.value ||
      inspect.inputs !== inputs.value || kirovMode || localDocumentStaged) return;
  const source = formula.value;
  if (data.hash !== NEXT_STATE_PLAN || !galleryFields(data.graph?.inputs,"captured_at,cards,state") ||
      data.graph.inputs.captured_at !== "int64" || data.graph.inputs.cards !== "records" ||
      data.graph.inputs.state !== "object" || !crypto.subtle || !String.prototype.isWellFormed) return;
  const ticket = {revision,source,sample:inputs.value,route:location.hash};
  const generation = historyCaptureGeneration;
  try {
    const want = await hubReviewDigest(new TextEncoder().encode(source));
    if (want !== HISTORY_CAPTURE_SOURCE || generation !== historyCaptureGeneration ||
        inspect.epoch !== previewModeEpoch || !currentHistoryCapture(ticket)) return;
    historyCaptureTicket = ticket;
    historyCapturePanel.hidden = false;
  } catch {
    // No action on an unverified source or unavailable local digest.
  }
}

historyCapturePanel.addEventListener("toggle",() => {
  if (!historyCapturePanel.open) {
    historyCaptureFile.value = "";
    clearPreparedHistoryCapture();
  } else {
    historyCapturePrepare.disabled = !historyCaptureTicket || !historyCaptureFile.files[0];
  }
});
historyCaptureFile.addEventListener("change",clearPreparedHistoryCapture);
historyCapturePrepare.addEventListener("click",async () => {
  const ticket = historyCaptureTicket, file = historyCaptureFile.files[0];
  if (!file || !historyCapturePanel.open || !currentHistoryCapture(ticket) ||
      historyCapturePrepare.disabled || controller !== null) return;
  clearPreparedHistoryCapture();
  const generation = historyCaptureGeneration;
  const active = () => generation === historyCaptureGeneration && currentHistoryCapture(ticket) &&
    historyCaptureTicket === ticket && historyCapturePanel.open && historyCaptureFile.files[0] === file &&
    controller === null;
  historyCapturePrepare.disabled = true;
  historyCaptureStatus.textContent = "Читаю файл в этой вкладке…";
  try {
    if (!file.size || file.size > HISTORY_CAPTURE_BYTES) throw new Error();
    const bytes = await file.arrayBuffer();
    if (!active()) return;
    if (bytes.byteLength !== file.size) throw new Error();
    const raw = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(bytes);
    const prepared = stageExactHistoryCapture(ticket.sample,raw,ticket.source);
    historyCaptureReady = {ticket,file,generation,updated:prepared.updated};
    historyCaptureApply.disabled = false;
    historyCaptureStatus.textContent = "Карточек в файле: " + prepared.count +
      ". Структура проверена. Содержимое карточек проверит только Preview.";
  } catch {
    if (active()) historyCaptureStatus.textContent = "Снимок не принят. Проверьте JSON, размер файла и время. Входы не изменены.";
  } finally {
    if (active()) historyCapturePrepare.disabled = false;
  }
});
historyCaptureApply.addEventListener("click",() => {
  const ready = historyCaptureReady;
  if (!ready || ready.generation !== historyCaptureGeneration || !currentHistoryCapture(ready.ticket) ||
      historyCaptureTicket !== ready.ticket || historyCaptureFile.files[0] !== ready.file ||
      !historyCapturePanel.open || historyCaptureApply.disabled || controller !== null) return;
  inputs.value = ready.updated;
  inputs.dispatchEvent(new Event("input",{bubbles:true}));
  historyCapturePanel.hidden = false;
  historyCapturePanel.open = true;
  historyCaptureStatus.textContent = "Карточки и время подставлены. История не изменена. Для сверки нажмите Preview.";
});
window.addEventListener("hashchange",resetHistoryCapture);
importer.addEventListener("change",resetHistoryCapture);
el("studio-import-workspace").addEventListener("change",resetHistoryCapture);
el("builtin-example").addEventListener("change",resetHistoryCapture);

const LISTING_THUMBNAIL_PLAN = "a687d8895b750b5b6cb1c3adba1c1abd615a2bc895b61d5d97d2b4773b646aa6";
const listingThumbnail = el("studio-listing-thumbnail");
const listingThumbnailCanvas = el("studio-listing-thumbnail-canvas");
const listingThumbnailCaption = el("studio-listing-thumbnail-caption");
let listingThumbnailTicket = null;

function clearListingThumbnail() {
  listingThumbnailTicket = null;
  listingThumbnail.hidden = true;
  listingThumbnailCanvas.width = 1;
  listingThumbnailCanvas.height = 1;
  listingThumbnailCaption.textContent = "";
}
window.addEventListener("hashchange",clearListingThumbnail);
importer.addEventListener("change",clearListingThumbnail);
el("studio-import-workspace").addEventListener("change",clearListingThumbnail);
el("builtin-example").addEventListener("change",clearListingThumbnail);

function listingThumbnailBase64(text, limit) {
  if (typeof text !== "string" || !text.length || text.length > 4 * Math.ceil(limit / 3) ||
      !/^[A-Za-z0-9+/]+={0,2}$/.test(text)) throw new Error();
  const bytes = atob(text);
  if (bytes.length > limit || btoa(bytes) !== text) throw new Error();
  return Uint8Array.from(bytes, item => item.charCodeAt(0));
}

function listingThumbnailOutput(data, sample) {
  // Native decoding already validated the submitted JSON. Read only two
  // string ports; do not reserialize its other, potentially wide values.
  const input = JSON.parse(sample);
  const id = input?.listing_id;
  if (typeof id !== "string" || !/^(m2bomber:[0-9]{3,20}|mirkvartir:[0-9]{7,20})$/.test(id) ||
      typeof data.outputs !== "string" || data.outputs.length > 4 * Math.ceil(KIROV_PHOTO_CAP / 3) + 1024) throw new Error();
  const source = id.split(":")[0];
  const output = JSON.parse(data.outputs);
  const {attachment,verified_listing} = output;
  if (attachment?.id !== id || !Array.isArray(verified_listing) || verified_listing.length !== 1 ||
      verified_listing[0]?.id !== id || verified_listing[0]?.source !== source) throw new Error();
  const t = attachment.thumbnail;
  const bounded = (n,limit) => Number.isSafeInteger(n) && n >= 1 && n <= limit;
  if (!t || !bounded(t.width,64) || !bounded(t.height,64) ||
      !bounded(t.stored_width,2048) || !bounded(t.stored_height,2048) ||
      t.stored_width * t.stored_height > 1024 * 1024 ||
      !(t.exif_orientation === null || bounded(t.exif_orientation,8)) ||
      !isReceiptPin(t.png_sha256) || !isReceiptPin(t.source_sha256)) throw new Error();
  // Go emits sorted keys and two-space indentation. Rebuilding the closed
  // wire (all values are ASCII, small integers or null) also rejects duplicate
  // keys, extra members and alternate numeric/string lexemes.
  const thumbnail = {exif_orientation:t.exif_orientation,height:t.height,png:t.png,png_sha256:t.png_sha256,
    source_sha256:t.source_sha256,stored_height:t.stored_height,stored_width:t.stored_width,width:t.width};
  const closed = {attachment:{id,thumbnail},verified_listing:[{id,source}]};
  if (JSON.stringify(closed,null,2) !== data.outputs) throw new Error();
  const jpeg = listingThumbnailBase64(input.jpeg_data,256*1024);
  if (jpeg.length < 4 || jpeg[0] !== 255 || jpeg[1] !== 216) throw new Error();
  return {id,thumbnail,jpeg,bytes:listingThumbnailBase64(thumbnail.png,KIROV_PHOTO_CAP)};
}

const listingJPEGPanel = el("studio-listing-jpeg-stage");
const listingJPEGFile = el("studio-listing-jpeg-file"), listingJPEGApply = el("studio-listing-jpeg-apply");
const listingJPEGDiscard = el("studio-listing-jpeg-discard"), listingJPEGStatus = el("studio-listing-jpeg-status");
const listingJPEGPick = el("studio-listing-jpeg-pick");
let listingJPEGReview = null, listingJPEGRead = null, listingJPEGOverlay = null;

function listingThumbnailGraph(data) {
  return data.hash === LISTING_THUMBNAIL_PLAN &&
    Object.keys(data.graph.outputs).join(",") === "attachment,verified_listing" &&
    Object.keys(data.graph.output_refs).join(",") === "attachment,verified_listing" &&
    data.graph.outputs.attachment === "object" && data.graph.outputs.verified_listing === "records" &&
    data.graph.output_refs.attachment === "steps.attachment" &&
    data.graph.output_refs.verified_listing === "steps.verified_listing";
}

function currentListingJPEG() {
  return !kirovMode && !localDocumentStaged && listingJPEGReview?.source === formula.value &&
    listingJPEGReview.route === location.hash ? listingJPEGReview : null;
}
function syncListingJPEG() {
  const review = currentListingJPEG();
  listingJPEGPanel.hidden = !review;
  listingJPEGPick.disabled = !review;
  listingJPEGApply.disabled = !review || !listingJPEGFile.files[0] || Boolean(listingJPEGRead);
  listingJPEGDiscard.disabled = !review || (!listingJPEGOverlay && !listingJPEGRead && !listingJPEGFile.files[0]);
}
function clearListingJPEG(message = "", clearFile = true) {
  listingJPEGRead = null;
  listingJPEGOverlay = null;
  if (clearFile) listingJPEGFile.value = "";
  listingJPEGStatus.textContent = message;
  syncListingJPEG();
}
function resetListingJPEG() {
  listingJPEGReview = null;
  clearListingJPEG();
}
function armListingJPEG(data) {
  resetListingJPEG();
  if (kirovMode || localDocumentStaged || !listingThumbnailGraph(data) ||
      Object.keys(data.graph.inputs).join(",") !== "cards,jpeg_data,listing_id,polygon" ||
      data.graph.inputs.cards !== "records" || data.graph.inputs.jpeg_data !== "string" ||
      data.graph.inputs.listing_id !== "string" || data.graph.inputs.polygon !== "array") return;
  listingJPEGReview = {source:formula.value,route:location.hash};
  syncListingJPEG();
}
for (const target of [formula,importer,el("studio-import-workspace"),el("builtin-example")])
  target.addEventListener(target === formula ? "input" : "change",resetListingJPEG);
window.addEventListener("hashchange",resetListingJPEG);
listingJPEGPick.addEventListener("click",() => {
  if (!currentListingJPEG() || !listingJPEGPanel.open || controller !== null) return;
  clearListingThumbnail();
  clearListingJPEG();
  listingJPEGFile.click();
});
listingJPEGFile.addEventListener("change",() => {
  clearListingThumbnail();
  clearListingJPEG(listingJPEGFile.files[0] ? "Файл выбран, но ещё не прочитан." : "",false);
});
listingJPEGDiscard.addEventListener("click",() => clearListingJPEG("Подстановка удалена."));
listingJPEGPanel.addEventListener("toggle",() => {
  if (!listingJPEGPanel.open) clearListingJPEG();
});

function spliceListingJPEG(before, base64) {
  const span = exactObjectMemberSpan(before,"jpeg_data",'"');
  const input = JSON.parse(before);
  if (Object.keys(input).sort().join(",") !== "cards,jpeg_data,listing_id,polygon" ||
      !Array.isArray(input.cards) || !Array.isArray(input.polygon) ||
      typeof input.listing_id !== "string" || !/^(m2bomber:[0-9]{3,20}|mirkvartir:[0-9]{7,20})$/.test(input.listing_id)) throw new Error();
  return before.slice(0,span.start) + JSON.stringify(base64) + before.slice(span.end);
}

listingJPEGApply.addEventListener("click",async () => {
  const review = currentListingJPEG(), file = listingJPEGFile.files[0];
  if (!review || !listingJPEGPanel.open || !file || listingJPEGRead || controller !== null) return;
  const before = inputs.value, stamp = revision;
  clearListingThumbnail();
  clearListingJPEG("",false);
  if (file.size < 4 || file.size > JPEG_GEOMETRY_CAP || new Blob([before]).size > INPUT_LIMIT) {
    listingJPEGStatus.textContent = "Нужен JPEG до 256 КиБ и входной JSON допустимого размера. Файл не прочитан.";
    return;
  }
  try { spliceListingJPEG(before,""); }
  catch {
    listingJPEGStatus.textContent = "Проверьте поля входного JSON и ID карточки. Файл не прочитан.";
    return;
  }
  const pending = {};
  listingJPEGRead = pending;
  syncListingJPEG();
  const active = () => listingJPEGRead === pending && currentListingJPEG() === review &&
    listingJPEGPanel.open && inputs.value === before && revision === stamp &&
    listingJPEGFile.files[0] === file && controller === null;
  try {
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (!active()) return;
    if (bytes.length !== file.size || bytes[0] !== 255 || bytes[1] !== 216) throw new Error();
    const sample = spliceListingJPEG(before,sampleFileBase64(bytes));
    if (new Blob([sample]).size > INPUT_LIMIT ||
        new Blob([JSON.stringify({formula:review.source,inputs:sample,execute:true,plain_text_export:true})]).size > REQUEST_LIMIT) throw new Error();
    listingJPEGOverlay = {review,before,sample,revision:stamp};
    listingJPEGFile.value = "";
    listingJPEGStatus.textContent = "JPEG подставлен только на следующий Preview. Файл ещё не отправлен.";
  } catch {
    if (active()) listingJPEGStatus.textContent = "Не удалось подставить JPEG в допустимых пределах.";
  } finally {
    if (listingJPEGRead === pending) listingJPEGRead = null;
    syncListingJPEG();
  }
});

const samePhotoPanel = el("studio-same-photo-stage"), samePhotoStage = el("studio-same-photo-apply");
const samePhotoStatus = el("studio-same-photo-status"), samePhotoDiscard = el("studio-same-photo-discard");
const samePhotoFiles = ["before-html","before-jpeg","after-html","after-jpeg"].map(n => el("studio-same-photo-"+n));
let samePhotoReview = null, samePhotoPending = null, samePhotoOverlay = null, samePhotoUse = null;
const SAME_PHOTO_PLAN = "b82e744752af78a21cd3b40d1913a9c1cfa25440eb0ac30b6f09daaf72df0879";
const SAME_PHOTO_SOURCE = "7db1c41a9d3338736f534d26534b7941292def810fcb2f4248f8a684d4d14dc4";
function currentSamePhoto() {
  return !kirovMode && !localDocumentStaged && samePhotoReview?.source === formula.value &&
    samePhotoReview.route === location.hash ? samePhotoReview : null;
}
function syncSamePhoto() {
  const review = currentSamePhoto();
  samePhotoPanel.hidden = !review;
  samePhotoStage.disabled = !review || !!samePhotoPending || samePhotoFiles.some(f => !f.files[0]);
  samePhotoDiscard.disabled = !review || (!samePhotoPending && !samePhotoOverlay && !samePhotoUse && samePhotoFiles.every(f => !f.files[0]));
}
function clearSamePhoto(message = "", clearFiles = true) {
  samePhotoPending = samePhotoOverlay = samePhotoUse = null;
  if (clearFiles) samePhotoFiles.forEach(f => { f.value = ""; });
  samePhotoStatus.textContent = message;
  syncSamePhoto();
}
function resetSamePhoto() {
  samePhotoReview = null;
  clearSamePhoto();
}
function armSamePhoto(data) {
  resetSamePhoto();
  // Standard Inspect emits graph.inputs and optional contract_json, not data.contract.
  const kinds = data?.graph?.inputs;
  if (kirovMode || localDocumentStaged || data?.hash !== SAME_PHOTO_PLAN || !kinds ||
      Object.keys(kinds).sort().join(",") !== "after_cards,after_jpeg,before_cards,before_jpeg,listing_id,polygon" ||
      kinds.after_cards !== "records" || kinds.before_cards !== "records" || kinds.polygon !== "array" ||
      kinds.after_jpeg !== "string" || kinds.before_jpeg !== "string" || kinds.listing_id !== "string") return;
  samePhotoReview = {source:formula.value,route:location.hash};
  syncSamePhoto();
}
for (const field of [formula,importer,el("studio-import-workspace"),el("builtin-example")])
  field.addEventListener(field === formula ? "input" : "change",resetSamePhoto);
inputs.addEventListener("input",() => clearSamePhoto());
window.addEventListener("hashchange",resetSamePhoto);
samePhotoFiles.forEach(f => f.addEventListener("change",() => clearSamePhoto("Файлы ещё не прочитаны.",false)));
samePhotoDiscard.addEventListener("click",() => clearSamePhoto("Подстановка удалена."));
samePhotoPanel.addEventListener("toggle",() => { if (!samePhotoPanel.open) clearSamePhoto(); });

function samePhotoBindings(raw) {
  const root = JSON.parse(raw), id = root.listing_id;
  if (Object.keys(root).sort().join(",") !== "after_cards,after_jpeg,before_cards,before_jpeg,listing_id,polygon" ||
      typeof id !== "string" || !/^(m2bomber:[0-9]{3,20}|mirkvartir:[0-9]{7,20})$/.test(id) ||
      !Array.isArray(root.polygon)) throw new Error();
  const [source,digits] = id.split(":");
  return ["before","after"].flatMap(side => {
    const array = exactObjectMemberSpan(raw,side+"_cards","[");
    const jpeg = exactObjectMemberSpan(raw,side+"_jpeg",'"');
    const record = root[side+"_cards"];
    if (record.length !== 1 || !record[0] || Object.keys(record[0]).sort().join(",") !== "html,id,source,url" ||
        record[0].id !== id || record[0].source !== source || typeof record[0].url !== "string") throw new Error();
    const url = source === "m2bomber" ? /^https:\/\/ru\.m2bomber\.com\/obj\/([0-9]{3,20})\/view\/house-sell\/[a-z0-9-]+\/[a-z0-9-]+\/?$/ :
      /^https:\/\/dom\.mirkvartir\.ru\/([0-9]{7,20})\/$/;
    if (url.exec(record[0].url)?.[1] !== digits) throw new Error();
    // Use the exact object text so duplicate keys cannot be erased by JSON.parse.
    const inner = raw.slice(array.start+1,array.end-1);
    const html = exactObjectMemberSpan(inner,"html",'"');
    return [{start:array.start+1+html.start,end:array.start+1+html.end},jpeg];
  });
}
function samePhotoReplyCurrent(use) {
  return use !== null && samePhotoUse === use && currentSamePhoto() === use.review && samePhotoPanel.open;
}
function spliceSamePhoto(raw, spans, values) {
  return spans.map((span,i) => ({...span,value:values[i]})).sort((a,b) => b.start-a.start)
    .reduce((result,s) => result.slice(0,s.start)+JSON.stringify(s.value)+result.slice(s.end),raw);
}
samePhotoStage.addEventListener("click",async () => {
  const review = currentSamePhoto(), files = samePhotoFiles.map(f => f.files[0]);
  if (!review || !samePhotoPanel.open || samePhotoPending || controller !== null || files.some(f => !f)) return;
  const before = inputs.value, stamp = revision;
  clearSamePhoto("",false);
  const ticket = {};
  samePhotoPending = ticket;
  syncSamePhoto();
  const active = () => samePhotoPending === ticket && currentSamePhoto() === review && samePhotoPanel.open &&
    controller === null && before === inputs.value && stamp === revision && files.every((f,i) => f === samePhotoFiles[i].files[0]);
  try {
    if (new Blob([before]).size > INPUT_LIMIT || files.some((f,i) => f.size < (i%2 ? 4 : 1) ||
        f.size > (i%2 ? JPEG_GEOMETRY_CAP : 32768))) throw new Error();
    const spans = samePhotoBindings(before);
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256",new TextEncoder().encode(review.source)));
    if (!active()) return;
    if (Array.from(digest,b => b.toString(16).padStart(2,"0")).join("") !== SAME_PHOTO_SOURCE) throw new Error();
    const values = [];
    for (const [i,file] of files.entries()) {
      const bytes = new Uint8Array(await file.arrayBuffer());
      if (!active()) return;
      if (bytes.length !== file.size) throw new Error();
      if (i%2) {
        if (bytes[0] !== 255 || bytes[1] !== 216) throw new Error();
        values.push(sampleFileBase64(bytes));
      } else {
        const text = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(bytes);
        if (text.startsWith("\uFEFF") || text.includes("\u0000") || !text.trim()) throw new Error();
        values.push(text);
      }
    }
    const sample = spliceSamePhoto(before,spans,values);
    if (new Blob([sample]).size > INPUT_LIMIT ||
        new Blob([JSON.stringify({formula:review.source,inputs:sample,execute:true,plain_text_export:true})]).size > REQUEST_LIMIT) throw new Error();
    samePhotoOverlay = {review,before,sample,revision:stamp};
    samePhotoFiles.forEach(f => { f.value = ""; });
    samePhotoStatus.textContent = "Файлы подставлены только на один обычный Preview. Пока ничего не отправлено.";
  } catch {
    if (active()) samePhotoStatus.textContent = "Проверьте ID, URL, поля JSON и размеры четырёх файлов.";
  } finally {
    if (samePhotoPending === ticket) samePhotoPending = null;
    syncSamePhoto();
  }
});

async function armListingThumbnail(data, ticket) {
  if (!ticket || kirovMode || !listingThumbnailGraph(data)) return;
  clearListingThumbnail();
  const pending = {};
  listingThumbnailTicket = pending;
  const active = () => listingThumbnailTicket === pending && !result.hidden && !kirovMode &&
    revision === ticket.revision && formula.value === ticket.source && inputs.value === ticket.sample &&
    location.hash === ticket.route && el("hash").textContent === LISTING_THUMBNAIL_PLAN;
  try {
    if (!active()) return;
    const {id,thumbnail,jpeg,bytes} = listingThumbnailOutput(data,ticket.submittedSample ?? ticket.sample);
    const digest = await hubReviewDigest(jpeg);
    if (!active() || digest !== thumbnail.source_sha256) return;
    const view = await verifyKirovPNG(bytes);
    if (!active() || view.digest !== thumbnail.png_sha256 || view.width !== thumbnail.width ||
        view.height !== thumbnail.height) return;
    const bitmap = await createImageBitmap(new Blob([bytes],{type:"image/png"}));
    try {
      if (!active() || bitmap.width !== thumbnail.width || bitmap.height !== thumbnail.height) return;
      listingThumbnailCanvas.width = bitmap.width;
      listingThumbnailCanvas.height = bitmap.height;
      const paint = listingThumbnailCanvas.getContext("2d");
      if (!paint) throw new Error();
      paint.drawImage(bitmap,0,0);
      listingThumbnailCaption.textContent = "Миниатюра для выбранной записи " + id + " · " + bitmap.width + " × " + bitmap.height;
      listingThumbnail.hidden = false;
    } finally {
      bitmap.close();
    }
  } catch {
    if (active()) clearListingThumbnail();
  } finally {
    if (listingThumbnailTicket === pending) listingThumbnailTicket = null;
  }
}

const DUAL_CAPTURE_PLAN = "9340cf9b1351890ec55631de37f97a1077264e9468896deee7aa9c1659703bc5";
const dualCaptureSummary = el("studio-dual-capture-summary");
const dualCaptureRows = [el("studio-dual-capture-a"), el("studio-dual-capture-b")];
const dualCaptureReasons = new Map([
  ["end_of_capture","На последней странице нет ссылки на следующую."],
  ["repeated_cursor","Следующая страница уже встречалась в этом снимке."],
  ["missing_capture","Нужной страницы нет в переданных снимках."],
  ["limit","Достигнут предел в четыре страницы."],
]);

function clearDualCaptureSummary() {
  dualCaptureSummary.hidden = true;
  for (const row of dualCaptureRows) row.textContent = "";
}

function dualCaptureCounts(raw) {
  if (typeof raw !== "string" || raw.length > 96*1024) return null;
  // Validate from original integer tokens. The raw result stays untouched;
  // neither listing values nor cursor strings enter the summary.
  const cursor = key => typeof key === "string" && /^https:\/\/[a-z0-9][a-z0-9.-]{0,95}\/[A-Za-z0-9_/-]{1,128}$/.test(key);
  try {
    const value = JSON.parse(raw, (_key, parsed, context) => {
      if (typeof parsed !== "number") return parsed;
      const token = context?.source;
      if (typeof token !== "string" || !/^[1-9][0-9]{0,18}$/.test(token)) throw new Error();
      const exact = BigInt(token);
      if (exact > 9223372036854775807n) throw new Error();
      return exact;
    });
    if (!galleryFields(value,"source_a,source_b")) return null;
    const out = [];
    for (const source of [value.source_a,value.source_b]) {
      if (!galleryFields(source,"next_cursor,positives,reason,rounds,visited") ||
          !dualCaptureReasons.has(source.reason) ||
          !Array.isArray(source.visited) || source.visited.length > 4 ||
          !Array.isArray(source.positives) || source.positives.length > 64) return null;
      const pages = source.visited.length;
      const visited = new Set();
      for (const row of source.visited) {
        if (!galleryFields(row,"cursor") || !cursor(row.cursor) || visited.has(row.cursor)) return null;
        visited.add(row.cursor);
      }
      const ids = new Set();
      for (const row of source.positives) {
        if (!galleryFields(row,"cursor,id,price") || !visited.has(row.cursor) ||
            typeof row.id !== "string" || !/^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/.test(row.id) ||
            ids.has(row.id) || typeof row.price !== "bigint") return null;
        ids.add(row.id);
      }
      if (source.rounds !== BigInt(pages || 1)) return null;
      const next = source.next_cursor;
      if (source.reason === "end_of_capture") {
        if (!pages || next !== "") return null;
      } else {
        if (!cursor(next) || visited.has(next) !== (source.reason === "repeated_cursor")) return null;
        if ((source.reason === "limit" && pages !== 4) || (source.reason === "repeated_cursor" && !pages)) return null;
      }
      out.push({pages,positives:source.positives.length,reason:source.reason});
    }
    return out;
  } catch { return null; }
}

function renderDualCaptureSummary(data, ticket) {
  if (!ticket || ticket.revision !== revision || ticket.source !== formula.value ||
      ticket.sample !== inputs.value || ticket.route !== location.hash || kirovMode ||
      localDocumentStaged || data.hash !== DUAL_CAPTURE_PLAN ||
      !galleryFields(data.graph?.outputs,"source_a,source_b") ||
      data.graph.outputs.source_a !== "object" || data.graph.outputs.source_b !== "object") return;
  const counts = dualCaptureCounts(data.outputs);
  if (!counts) return;
  for (const [index,item] of counts.entries()) {
    const side = index === 0 ? "A" : "B";
    dualCaptureRows[index].textContent = "Источник " + side + ": страниц прочитано " + item.pages +
      ", объявлений найдено " + item.positives + ". " + dualCaptureReasons.get(item.reason);
  }
  dualCaptureSummary.hidden = false;
}

window.addEventListener("hashchange",clearDualCaptureSummary);
importer.addEventListener("change",clearDualCaptureSummary);
el("studio-import-workspace").addEventListener("change",clearDualCaptureSummary);
el("builtin-example").addEventListener("change",clearDualCaptureSummary);

function clearResult() {
  clearRunEvidence();
  clearGenericCarry();
  clearSelectedTable();
  clearSelectedXLSX();
  clearDualCaptureSummary();
  clearHistoryChanges();
  clearCheckpointPreflight();
  clearInspectedPin();
  clearListingThumbnail();
  clearMixedInt64();
  clearStockSVG();
  clearNextStateTransfer();
  clearPreviewModeNotice();
  clearSlotTimeline();
  clearPNGPairMask();
  canonical = "";
  download.disabled = true;
  selectCanonical.disabled = true;
  canonicalTextPanel.hidden = true;
  canonicalTextPanel.open = false;
  canonicalText.value = "";
  canonicalCopyStatus.textContent = "";
  selectPreview.hidden = true;
  contractPanel.hidden = true;
  contractPanel.open = false;
  contractText.value = "";
  authoredInputPanel.hidden = true;
  authoredInputPanel.open = false;
  authoredInputText.value = "";
  downloadPreview.hidden = true;
  downloadPlainText.hidden = true;
  downloadPlainText.disabled = true;
  downloadPlainText.removeAttribute("title");
  previewPlainText = null;
  previewPNG = null;
  previewBinary = null;
  previewKirovSnapshot = null;
  el("download-kirov-next-snapshot").hidden = true;
  el("download-kirov-next-snapshot").disabled = true;
  for (const {button} of binaryGalleryDownloads.values()) {
    el(button).hidden = true;
    el(button).disabled = true;
  }
  el("download-preview-png").hidden = true;
  el("download-preview-png").disabled = true;
  previewCopyStatus.textContent = "";
  analysis.hidden = true;
  empty.hidden = false;
  result.hidden = true;
  resultPlaceholder.hidden = false;
  houseRunSummary.hidden = true;
  houseRunSummary.textContent = "";
  clearKirovLocalSummary();
  result.textContent = "";
  el("studio-inspector").hidden = true;
  el("studio-inspector-inputs").replaceChildren();
  el("studio-inspector-steps").replaceChildren();
  clearRecordPreview();
  renderKirovCards(null);
  clearPreviewCompletion();
  clearPreviewStepValues();
  clearLocalAppExport();
  clearOutputDraft();
  clearChartLayout(true);
  clearStepDetail(true);
  clearPreviewIF();
  clearLivePreview();
  el("measure-result").hidden = true;
  el("measure-counters").replaceChildren();
  errorPanel.hidden = true;
  el("error").textContent = "";
  clearErrorLocation();
  el("hash").textContent = "";
  el("graph-inputs").replaceChildren();
  el("graph-steps").replaceChildren();
  el("graph-outputs").replaceChildren();
  traceGraph = null;
  traceOutputCompletion = null;
  el("output-trace").replaceChildren();
  el("output-trace-status").textContent = "";
}

function settlePreviewRequest() {
  controller = null;
  if (previewTimer !== null) window.clearTimeout(previewTimer);
  previewTimer = null;
  previewSubmitter = null;
  cancelPreview.disabled = true;
  analysisPanel.removeAttribute("aria-busy");
}

function cancelCurrent(note = "Previous request discarded because the workspace changed.") {
  retirePortableInspector();
  retireHistoricalLab();
  resetHistoryCapture();
  clearSamePhoto();
  clearListingJPEG();
  clearGPXFile();
  clearEPUBStage();
  clearPNGPair();
  clearWAVMonoStage();
  clearKirovPrivate();
  clearKirovSnapshotViewer(true);
  clearLabMaterialization();
  clearLabLiteralChain();
  clearSRTTiming();
  clearJPEGGeometry();
  clearStereoWAV();
  revision++;
  if (sampleRenameRequest) {
    sampleRenameRequest.abort();
    sampleRenameRequest = null;
    sampleRenameStatus.textContent = "Проверка ключа отменена.";
  }
  abortSampleTextRequest();
  if (sampleTextPicker.value) sampleTextPicker.value = "";
  if (sampleTilesPicker.value) sampleTilesPicker.value = "";
  sampleTileFiles = [];
  sampleTilesOrder.replaceChildren();
  queueMicrotask(() => { syncSampleRename(); syncSampleText(); syncKirovLocalReplay(); syncLabReplaySource(); });
  clearVisualBlocks();
  const wasPending = controller !== null;
  if (wasPending) controller.abort();
  settlePreviewRequest();
  syncKirovPrivate();
  if (wasPending) previewRequestStatus.textContent = note;
  clearListingRecipeReview();
  clearResult();
}

cancelPreview.addEventListener("click", () => {
  if (controller === null) return;
  const submitter = previewSubmitter;
  cancelCurrent("Request canceled. Editors were not changed.");
  if (submitter instanceof HTMLElement && submitter.isConnected) submitter.focus();
});

function syncSampleRename() {
  if (sampleRenameOffer && (kirovMode || formula.value !== sampleRenameOffer.source)) sampleRenameOffer = null;
  if (sampleRenameHistory && (kirovMode || formula.value !== sampleRenameHistory.offer.source ||
      inputs.value !== sampleRenameHistory.after)) sampleRenameHistory = null;
  sampleRenameKey.hidden = !sampleRenameOffer;
  sampleRenameKey.disabled = Boolean(sampleRenameRequest);
  sampleRenameUndo.hidden = !sampleRenameHistory;
  sampleRenamePanel.hidden = !sampleRenameOffer && !sampleRenameHistory;
  if (sampleRenamePanel.hidden) sampleRenameStatus.textContent = "";
}

sampleRenameKey.addEventListener("click", async () => {
  syncSampleRename();
  const offer = sampleRenameOffer;
  if (!offer || sampleRenameRequest) return;
  if (localDocumentStaged) {
    sampleRenameStatus.textContent = "Подставленный " + localDocumentStaged + " отправляется только кнопкой Preview.";
    return;
  }
  const before = inputs.value;
  const payload = JSON.stringify({action:"visual_rename_sample_key",formula:offer.source,expected_plan:offer.pin,
    old:offer.old,new:offer.next,sample:before});
  if (!before.trim() || new Blob([before]).size > INPUT_LIMIT || new Blob([payload]).size > REQUEST_LIMIT) {
    sampleRenameStatus.textContent = "Нужен непустой пример JSON допустимого размера.";
    return;
  }
  const request = new AbortController();
  const ticket = revision;
  sampleRenameRequest = request;
  sampleRenameKey.disabled = true;
  sampleRenameStatus.textContent = "Проверяем ключ и типы без запуска…";
  const timeout = window.setTimeout(() => request.abort(), 9000);
  try {
    const response = await fetch("/api/authoring", {method:"POST",headers:{"Content-Type":"application/json"},
      body:payload,credentials:"same-origin",redirect:"error",signal:request.signal});
    const data = await response.json();
    if (sampleRenameRequest !== request || revision !== ticket || formula.value !== offer.source ||
        inputs.value !== before || kirovMode) return;
    if (!response.ok) {
      sampleRenameStatus.textContent = data?.error?.code === "conflict" ?
        "План изменился или новый ключ уже есть. Входной JSON не изменён." :
        "Проверьте исходный ключ и типы входов. Входной JSON не изменён.";
      return;
    }
    if (data?.plan_hash !== offer.pin || typeof data.sample !== "string" ||
        data.sample === before || new Blob([data.sample]).size > INPUT_LIMIT) throw new Error();
    sampleRenameOffer = null;
    inputs.value = data.sample;
    sampleRenameHistory = {offer,before,after:data.sample};
    inputs.dispatchEvent(new Event("input", {bubbles:true}));
    syncSampleRename();
    sampleRenameStatus.textContent = "Ключ переименован. Значения и остальной текст не изменены.";
  } catch {
    if (sampleRenameRequest === request) sampleRenameStatus.textContent = "Не удалось проверить JSON. Входы не изменены.";
  } finally {
    window.clearTimeout(timeout);
    if (sampleRenameRequest === request) sampleRenameRequest = null;
    syncSampleRename();
  }
});

sampleRenameUndo.addEventListener("click", () => {
  syncSampleRename();
  const history = sampleRenameHistory;
  if (!history) return;
  sampleRenameHistory = null;
  sampleRenameOffer = history.offer;
  inputs.value = history.before;
  inputs.dispatchEvent(new Event("input", {bubbles:true}));
  syncSampleRename();
  sampleRenameStatus.textContent = "Входной JSON восстановлен. Формула не изменена.";
});

function abortSampleTextRequest() {
  if (!sampleTextRequest) return;
  sampleTextRequest.abort();
  sampleTextRequest = null;
  sampleTextStatus.textContent = "Подстановка отменена.";
}

function worksheetXLSXExample(key) {
  return key === "libreoffice-worksheet" || key === "xlsx-csv-reconcile";
}

function worksheetZIPExample(key) {
  return key === "sparse-worksheet" || key === "sparse-worksheet-pivot" || worksheetXLSXExample(key);
}

function sampleLedgerCSV(gallery, port) {
  return gallery === "xlsx-csv-reconcile" && port === "ledger_csv";
}

const SAMPLE_DOCUMENT_FORMATS = new Map([
  ["JPEG", {type:"JPEG",accept:".jpg,.jpeg,image/jpeg"}],
  ["CSV", {type:"CSV",accept:".csv,text/csv"}],
  ["WAV", {type:"WAV",accept:".wav,audio/wav,audio/wave"}],
  ["DOCX", {type:"DOCX",accept:".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document"}],
  ["ODT", {type:"ODT",accept:".odt,application/vnd.oasis.opendocument.text"}],
]);

const THREE_CSV_GALLERY = "three-csv-merge";
const THREE_CSV_PLAN = "4a69388c1f26e658151a37fb9e1a2f340f6df8b64c84c98122ccf9a9b126c99a";
const THREE_CSV_PORTS = Object.freeze(["base_csv","left_csv","right_csv"]);
const THREE_CSV_LABELS = Object.freeze({base_csv:"Исходный снимок",left_csv:"Первая версия",right_csv:"Вторая версия"});

const SAMPLE_DOCUMENTS = new Map([
  [ORIENTED_JPEG_GALLERY, {type:"JPEG",ports:["data"]}],
  ["warehouse-csv-xlsx", {type:"CSV",ports:["text"]}],
  ["pcm16-level-clip", {type:"WAV",ports:["data"],extraIntegers:["window_frames","threshold"]}],
  ["local-wav-clip", {type:"WAV",ports:["data"],extraIntegers:["start_frame","end_frame"]}],
  ["direct-docx-paragraphs", {type:"DOCX",ports:["docx_base64"]}],
  ["docx-paragraph-revisions", {type:"DOCX",ports:["before_docx_base64","after_docx_base64"]}],
  ["direct-odt-paragraphs", {type:"ODT",ports:["odt_base64"]}],
  ["docx-odt-text-parity", {ports:["docx_base64","odt_base64"],
    byPort:new Map([["docx_base64","DOCX"],["odt_base64","ODT"]])}],
]);

function sampleDocumentFormat(gallery, port) {
  const entry = SAMPLE_DOCUMENTS.get(gallery);
  return entry?.ports.includes(port) ? SAMPLE_DOCUMENT_FORMATS.get(entry.byPort?.get(port) ?? entry.type) : undefined;
}

function sampleDocumentPortName(gallery, port) {
  if (gallery === "docx-paragraph-revisions") return port === "before_docx_base64" ? "До" : port === "after_docx_base64" ? "После" : "";
  return gallery === "docx-odt-text-parity" ? sampleDocumentFormat(gallery,port)?.type ?? "" : "";
}

function sampleININame(contract, port) {
  if (!contract?.ini) return "";
  return port === "before_text" ? "До" : port === "after_text" ? "После" : "";
}

function sampleGeoJSONName(contract, port) {
  if (!contract?.geojsonPoints) return "";
  return port === "polygon_text" ? "Полигон" : port === "points_text" ? "Коллекция точек" : "";
}

function syncSampleText() {
  if (customStringOverlay && !currentCustomStringOverlay()) discardCustomStringOverlay();
  if (sampleTextContract && (kirovMode || formula.value !== sampleTextContract.source)) sampleTextContract = null;
  if (sampleTextHistory && (kirovMode || formula.value !== sampleTextHistory.source ||
      inputs.value !== sampleTextHistory.after)) sampleTextHistory = null;
  sampleTextPanel.hidden = !sampleTextContract && !sampleTextHistory;
  const custom = sampleTextContract?.custom && sampleTextContract.kinds[sampleTextPort.value] === "string";
  sampleTextApply.textContent = custom ? "Подставить на один Preview" : "Подставить текст файла во вход";
  const tiles = sampleTextContract?.gallery === "png-contact-sheet";
  el("studio-sample-tiles-picker-panel").hidden = !tiles;
  sampleTextPicker.hidden = tiles;
  el("studio-sample-file-label").hidden = tiles;
  el("studio-sample-port-label").hidden = tiles;
  sampleTextPort.hidden = tiles;
  const structured = sampleTextContract && !sampleTextContract.gallery &&
    sampleTextContract.kinds[sampleTextPort.value] !== "string";
  const ini = sampleININame(sampleTextContract,sampleTextPort.value);
  const geojson = sampleGeoJSONName(sampleTextContract,sampleTextPort.value);
  el("studio-sample-geojson-hint").hidden = !geojson;
  el("studio-sample-ini-hint").hidden = !ini;
  el("studio-sample-text-hint").hidden = Boolean(sampleTextContract?.gallery || structured || ini || geojson);
  el("studio-sample-json-hint").hidden = !structured;
  sampleTextApply.disabled = !sampleTextContract ||
    !(tiles ? sampleTileFiles.length : sampleTextPicker.files.length) || Boolean(sampleTextRequest);
  const utf16 = sampleTextContract?.gallery === "utf16-tsv-import";
  const threeCSV = sampleTextContract?.gallery === THREE_CSV_GALLERY;
  const csv = threeCSV || sampleLedgerCSV(sampleTextContract?.gallery, sampleTextPort.value);
  if (threeCSV && !THREE_CSV_PORTS.includes(sampleTextPort.value)) sampleTextApply.disabled = true;
  el("studio-sample-three-csv-hint").hidden = !threeCSV;
  const worksheet = !csv && worksheetZIPExample(sampleTextContract?.gallery);
  const xlsx = worksheet && worksheetXLSXExample(sampleTextContract?.gallery);
  const docxName = sampleTextContract?.gallery === "docx-paragraph-revisions" ? sampleDocumentPortName(sampleTextContract.gallery,sampleTextPort.value) : "";
  const parity = sampleTextContract?.gallery === "docx-odt-text-parity";
  const documentType = sampleDocumentFormat(sampleTextContract?.gallery,sampleTextPort.value);
  const docx = documentType?.type === "DOCX";
  const odt = documentType?.type === "ODT";
  el("studio-sample-warehouse-csv-hint").hidden = documentType?.type !== "CSV";
  el("studio-sample-wav-hint").hidden = documentType?.type !== "WAV";
  el("studio-sample-jpeg-hint").hidden = documentType?.type !== "JPEG";
  const png = Boolean(sampleTextContract?.gallery) && !utf16 && !worksheet && !csv && !documentType;
  el("studio-sample-docx-hint").hidden = !docx;
  el("studio-sample-odt-hint").hidden = !odt;
  el("studio-sample-csv-hint").hidden = !csv || threeCSV;
  el("studio-sample-worksheet-hint").hidden = !worksheet || xlsx;
  el("studio-sample-xlsx-hint").hidden = !xlsx;
  el("studio-sample-utf16-hint").hidden = !utf16;
  el("studio-sample-file-title").textContent = geojson ? "Подставить два файла GeoJSON" : ini ? "Подставить два снимка INI из файлов" : tiles ? "Подставить плитки PNG из файлов" : sampleTextContract?.gallery === "xlsx-csv-reconcile" ? "Подставить XLSX или CSV из файла" : parity ? "Подставить DOCX и ODT" : docxName ? "Подставить два файла DOCX" : documentType ? "Подставить " + documentType.type + " из файла" : xlsx ? "Подставить XLSX из файла" : worksheet ? "Подставить ZIP из файла" : utf16 ? "Подставить UTF-16 TSV из файла" : png ? "Подставить PNG из файла" : structured ? "Подставить JSON из файла" : "Подставить текст из файла";
  el("studio-sample-file-label").textContent = geojson ? "Файл GeoJSON: " + geojson : ini ? "Файл INI: " + ini : csv ? "Файл CSV (UTF-8)" : docxName ? "Файл DOCX: " + docxName : documentType ? "Файл " + documentType.type : xlsx ? "Файл XLSX" : worksheet ? "Файл ZIP" : utf16 ? "Файл UTF-16 TSV" : png ? "Файл PNG" : structured ? "Файл JSON" : "Файл UTF-8";
  el("studio-sample-png-hint").hidden = !png || tiles;
  sampleTextApply.textContent = geojson ? "Подставить GeoJSON: " + geojson : ini ? "Подставить снимок «" + ini + "»" : tiles ? "Подставить плитки во вход" : csv ? "Подставить CSV во вход" : docxName ? "Подставить DOCX: " + docxName : documentType ? "Подставить " + documentType.type + " во вход" : xlsx ? "Подставить XLSX во вход" : worksheet ? "Подставить ZIP во вход" : utf16 ? "Подставить UTF-16 TSV во вход" : png ? "Подставить PNG во вход" : structured ? "Подставить JSON во вход" : "Подставить текст файла во вход";
  sampleTextPicker.accept = geojson ? ".geojson,.json,application/geo+json,application/json" : ini ? ".ini,text/plain" : csv ? ".csv,text/csv" : documentType ? documentType.accept : xlsx ? ".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" : worksheet ? ".zip,application/zip" : png ? ".png,image/png" : structured ? ".json,application/json" : "";
  sampleTextUndo.hidden = !sampleTextHistory;
  if (sampleTextPanel.hidden) sampleTextStatus.textContent = "";
}

// The saved-card handoff never changes the source or sample editors.
const kirovPrivate = name => el("kirov-private-" + name);
const kirovPrivatePanel = kirovPrivate("panel"), kirovPrivateStatus = kirovPrivate("status");
const kirovPrivateApply = kirovPrivate("apply"), kirovPrivateRun = kirovPrivate("run");
const kirovPrivateDiscard = kirovPrivate("discard"), kirovPrivateDownload = kirovPrivate("download");
const kirovPrivateURLs = ["m2","mir"].map(name => kirovPrivate(name + "-url"));
const kirovPrivateHTML = ["m2","mir"].map(name => kirovPrivate(name + "-html"));
const kirovPrivatePrior = kirovPrivate("prior"), kirovPrivateInitial = kirovPrivate("initial");
const kirovPrivatePolygon = kirovPrivate("polygon");
// Optional offline handoff: this layer only associates explicit local PNGs with
// successful observations. The stock formula still owns the registry and prices.
const KIROV_PHOTO_CAP = 128*1024, KIROV_PHOTO_ARCHIVE_CAP = 2*1024*1024, KIROV_PHOTO_COUNT = 8;
const kirovPrivatePNGs = ["m2","mir"].map(name => kirovPrivate(name + "-png"));
const kirovPrivatePhotoDownloads = ["photo-state","photo-report"].map(kirovPrivate);

async function verifyKirovPNG(bytes) {
  if (bytes.length < 45 || bytes.length > KIROV_PHOTO_CAP ||
      ![137,80,78,71,13,10,26,10].every((b,i) => bytes[i] === b)) throw new Error();
  const view = new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength);
  const width = view.getUint32(16), height = view.getUint32(20);
  if (!width || !height || width > 1024 || height > 1024) throw new Error();
  let seenIDAT = false, seenEnd = false;
  for (let off = 8; off < bytes.length;) {
    if (bytes.length - off < 12) throw new Error();
    const length = view.getUint32(off);
    const type = String.fromCharCode(...bytes.subarray(off+4,off+8));
    if (length > bytes.length-off-12 || !/^[A-Za-z]{4}$/.test(type) ||
        (off === 8 ? type !== "IHDR" || length !== 13 : type === "IHDR") ||
        ["acTL","fcTL","fdAT"].includes(type)) throw new Error();
    off += 12+length;
    if (type === "IDAT") seenIDAT = true;
    if (type === "IEND") {
      if (length !== 0 || off !== bytes.length || !seenIDAT) throw new Error();
      seenEnd = true;
    }
  }
  if (!seenEnd) throw new Error();
  const bitmap = await createImageBitmap(new Blob([bytes],{type:"image/png"}));
  try {
    if (bitmap.width !== width || bitmap.height !== height) throw new Error();
  } finally { bitmap.close(); }
  const digest = Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),
    b => b.toString(16).padStart(2,"0")).join("");
  return {digest,width,height,size:bytes.length};
}

async function readKirovPNG(file) {
  if (!file) return null;
  if (!file.size || file.size > KIROV_PHOTO_CAP) throw new Error();
  const bytes = new Uint8Array(await file.arrayBuffer());
  if (bytes.length !== file.size) throw new Error();
  const image = await verifyKirovPNG(bytes);
  let raw = "";
  for (let off = 0; off < bytes.length; off += 8192) raw += String.fromCharCode(...bytes.subarray(off,off+8192));
  return {...image,base64:btoa(raw)};
}

const kirovPhotoStatuses = new Map([
  ["provided","PNG приложен в этой сверке"],
  ["missing_this_capture","Новый PNG не приложен; показан предыдущий"],
  ["not_observed","Карточка не наблюдалась; показан предыдущий PNG"]
]);

async function parseKirovPrior(text) {
  if (text.trimStart().startsWith("[")) {
    if (new Blob([text]).size > KIROV_PRIVATE_PRIOR_CAP) throw new Error();
    return {snapshot:text,photos:new Map(),images:new Map(),archive:false};
  }
  const obj = JSON.parse(text);
  if (!galleryFields(obj,"images,photos,profile,snapshot") || obj.profile !== "kirov-photo-snapshot-1" ||
      JSON.stringify(obj) !== text || typeof obj.snapshot !== "string" ||
      new Blob([obj.snapshot]).size > KIROV_PRIVATE_PRIOR_CAP || !Array.isArray(obj.photos) ||
      !Array.isArray(obj.images) || obj.photos.length > KIROV_PHOTO_COUNT || obj.images.length > KIROV_PHOTO_COUNT) throw new Error();
  const ids = new Set(decodeKirovSnapshot(obj.snapshot).map(row => row.id));
  const photos = new Map(), images = new Map(), used = new Set();
  for (const entry of obj.photos) {
    if (!Array.isArray(entry) || entry.length !== 3) throw new Error();
    const [id,hash,state] = entry;
    if (!ids.has(id) || photos.has(id) || !isReceiptPin(hash) || !kirovPhotoStatuses.has(state)) throw new Error();
    photos.set(id,{hash,state});
    used.add(hash);
  }
  for (const entry of obj.images) {
    if (!Array.isArray(entry) || entry.length !== 2) throw new Error();
    const [hash,base64] = entry;
    if (!used.has(hash) || images.has(hash) || typeof base64 !== "string" ||
        base64.length > 4*Math.ceil(KIROV_PHOTO_CAP/3) || !/^[A-Za-z0-9+/]+={0,2}$/.test(base64)) throw new Error();
    const raw = atob(base64);
    if (btoa(raw) !== base64) throw new Error();
    const image = await verifyKirovPNG(Uint8Array.from(raw,c => c.charCodeAt(0)));
    if (image.digest !== hash) throw new Error();
    images.set(hash,{...image,base64});
  }
  if (images.size !== used.size) throw new Error();
  return {snapshot:obj.snapshot,photos,images,archive:true};
}

function kirovPhotoExports(snapshot, scope, overlay, priceChanges) {
  const current = new Set(scope);
  const pngs = new Map(overlay.ids.map((id,i) => [id,overlay.pngs[i]]));
  const rows = decodeKirovSnapshot(snapshot,true);
  const images = new Map(), photos = [], added = new Set();
  let addedBytes = 0;
  const escape = s => s.replace(/[&<>"']/g,c => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"})[c]);
  const body = rows.map(row => {
    const observed = current.has(row.id);
    const previous = overlay.priorPhotos.photos.get(row.id);
    const png = observed ? pngs.get(row.id) : null;
    const hash = png?.digest ?? previous?.hash;
    let cell = observed ? "PNG не приложен" : "Карточка не наблюдалась";
    if (hash) {
      const state = png ? "provided" : observed ? "missing_this_capture" : "not_observed";
      const image = png ?? overlay.priorPhotos.images.get(hash);
      if (!image) throw new Error();
      if (png && !overlay.priorPhotos.images.has(hash) && !added.has(hash)) {
        added.add(hash);
        addedBytes += image.size;
      }
      if (photos.length === KIROV_PHOTO_COUNT) throw new Error();
      images.set(hash,image);
      photos.push([row.id,hash,state]);
      const width = Math.min(image.width,240), height = Math.max(1,Math.round(image.height*width/image.width));
      cell = '<img width="' + width + '" height="' + height +
        '" alt="Локальная фотография" src="data:image/png;base64,' + image.base64 +
        '"><p>' + kirovPhotoStatuses.get(state) + '</p>';
    }
    return '<tr data-id="' + escape(row.id) + '"><th scope="row">' + escape(row.title || row.id) +
      (row.title ? '<p><code>' + escape(row.id) + '</code></p>' : '') +
      (row.address ? '<p>' + escape(row.address) + '</p>' : '') +
      '</th><td>' + row.decimal + ' ₽</td><td>' + cell + '</td></tr>';
  }).join("");
  if (photos.length > KIROV_PHOTO_COUNT || images.size > KIROV_PHOTO_COUNT) throw new Error();
  const encoder = new TextEncoder();
  const state = encoder.encode(JSON.stringify({profile:"kirov-photo-snapshot-1",snapshot,photos,
    images:Array.from(images,([hash,image]) => [hash,image.base64])}));
  if (state.length > KIROV_PHOTO_ARCHIVE_CAP) throw new Error();
  const html = encoder.encode('<!doctype html><html lang="ru"><head><meta charset="utf-8">' +
    '<meta http-equiv="Content-Security-Policy" content="default-src \'none\'; img-src data:; base-uri \'none\'; form-action \'none\'">' +
    '<meta name="viewport" content="width=device-width,initial-scale=1"><title>Локальный снимок объявлений</title></head>' +
    '<body><h1>Локальный снимок объявлений</h1><p>Частичное покрытие: это сохранённые наблюдения, не сведения о продаже.</p>' +
    '<p>Изменений цены: <span id="price-changes">' + priceChanges + '</span>. Новых PNG: <span id="new-pngs">' + added.size +
    '</span> (<span id="new-png-bytes">' + addedBytes + '</span> байт относительно предыдущего файла).</p>' +
    '<table><thead><tr><th>Объявление</th><th>Цена</th><th>Локальное фото</th></tr></thead><tbody>' + body +
    '</tbody></table></body></html>');
  if (html.length > KIROV_PHOTO_ARCHIVE_CAP) throw new Error();
  return [state,html];
}

const kirovPrivateFields = [...kirovPrivateURLs,...kirovPrivateHTML,...kirovPrivatePNGs,kirovPrivatePrior,kirovPrivateInitial,kirovPrivatePolygon];
const KIROV_PRIVATE_HTML_CAP = 32*1024, KIROV_PRIVATE_POLYGON_CAP = 16*1024, KIROV_PRIVATE_PRIOR_CAP = 256*1024;
let kirovPrivateReview = null, kirovPrivateRead = null, kirovPrivateOverlay = null, kirovPrivateResult = null;

function currentKirovPrivate() {
  return !kirovMode && !localDocumentStaged && kirovPrivateReview?.source === formula.value &&
    reviewedKirovBatchSnapshot(kirovPrivateReview.pin) ? kirovPrivateReview : null;
}

function syncKirovPrivate() {
  const review = currentKirovPrivate();
  kirovPrivatePanel.hidden = !review;
  kirovPrivatePrior.disabled = kirovPrivateInitial.checked;
  kirovPrivateApply.disabled = !review || Boolean(kirovPrivateRead) || previewSubmitter === kirovPrivateRun ||
    kirovPrivateHTML.some(field => !field.files[0]) || kirovPrivateURLs.some(field => !field.value) ||
    !kirovPrivatePolygon.files[0] || (!kirovPrivatePrior.files[0] && !kirovPrivateInitial.checked);
  kirovPrivateRun.disabled = !review || kirovPrivateOverlay?.review !== review || kirovPrivateOverlay.editorInputs !== inputs.value;
  kirovPrivateDiscard.disabled = !review || (!kirovPrivateRead && !kirovPrivateOverlay && !kirovPrivateResult &&
    !kirovPrivateFields.some(field => field.type === "checkbox" ? field.checked : field.value) && previewSubmitter !== kirovPrivateRun);
}

function clearKirovPrivate(message = "", clearFields = true) {
  kirovPrivateRead = kirovPrivateOverlay = kirovPrivateResult = null;
  if (clearFields) for (const field of kirovPrivateFields) {
    if (field.type === "checkbox") field.checked = false;
    else field.value = "";
  }
  clearKirovLocalSummary("kirov-private");
  kirovPrivate("outcomes").replaceChildren();
  kirovPrivateDownload.hidden = true;
  kirovPrivateDownload.disabled = true;
  for (const button of kirovPrivatePhotoDownloads) button.hidden = button.disabled = true;
  kirovPrivateStatus.textContent = message;
  syncKirovPrivate();
}

for (const field of kirovPrivateURLs) field.addEventListener("keydown", event => {
  if (event.key === "Enter") event.preventDefault();
});
for (const field of kirovPrivateFields) field.addEventListener(field.type === "text" ? "input" : "change", () => {
  if (field === kirovPrivateInitial && field.checked) kirovPrivatePrior.value = "";
  if (previewSubmitter === kirovPrivateRun) cancelCurrent("Сверка сохранённых карточек отменена.");
  else clearKirovPrivate("",false);
});
new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null)) {
    if (previewSubmitter === kirovPrivateRun) cancelCurrent("Сверка сохранённых карточек отменена.");
    else clearKirovPrivate();
  }
}).observe(kirovPrivatePanel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
kirovPrivateDiscard.addEventListener("click", () => {
  if (previewSubmitter === kirovPrivateRun) cancelCurrent("Сверка сохранённых карточек отменена.");
  clearKirovPrivate("Локальные файлы и результат убраны из панели.");
});
window.addEventListener("hashchange", event => {
  if (new URL(event.newURL).hash === "#" + KIROV_BATCH_SNAPSHOT_ID) {
    syncKirovPrivate();
    return;
  }
  kirovPrivateReview = null;
  if (previewSubmitter === kirovPrivateRun) cancelCurrent("Сверка сохранённых карточек отменена.");
  else clearKirovPrivate();
});

function kirovPrivateCardIDs(urls) {
  const patterns = [
    /^https:\/\/ru\.m2bomber\.com\/obj\/([0-9]{3,20})\/view\/house-sell\/[a-z0-9-]+\/[a-z0-9-]+\/?$/,
    /^https:\/\/dom\.mirkvartir\.ru\/([0-9]{7,20})\/$/
  ];
  return urls.map((url,i) => {
    const match = url.length <= 256 ? patterns[i].exec(url) : null;
    if (!match || match[0] !== url) throw new Error();
    return ["m2bomber","mirkvartir"][i] + ":" + match[1];
  });
}

function kirovPrivateArray(text, min, max) {
  const rows = JSON.parse(text);
  if (!Array.isArray(rows) || rows.length < min || rows.length > max ||
      rows.some(row => !row || typeof row !== "object" || Array.isArray(row))) throw new Error();
  return rows;
}

kirovPrivateApply.addEventListener("click", async () => {
  const review = currentKirovPrivate(), editorInputs = inputs.value, stamp = revision;
  const urls = kirovPrivateURLs.map(field => field.value), files = kirovPrivateHTML.map(field => field.files[0]);
  const previous = kirovPrivatePrior.files[0], initial = kirovPrivateInitial.checked, polygon = kirovPrivatePolygon.files[0];
  const photoFiles = kirovPrivatePNGs.map(field => field.files[0]);
  if (!review || !kirovPrivatePanel.open || kirovPrivateRead || kirovPrivateApply.disabled || Boolean(previous) === initial) return;
  let ids;
  try {
    ids = kirovPrivateCardIDs(urls);
    if (files.some(file => !file?.size || file.size > KIROV_PRIVATE_HTML_CAP) ||
        !polygon?.size || polygon.size > KIROV_PRIVATE_POLYGON_CAP ||
        (previous && (!previous.size || previous.size > KIROV_PHOTO_ARCHIVE_CAP)) ||
        photoFiles.some(file => file && (!file.size || file.size > KIROV_PHOTO_CAP))) throw new Error();
  } catch {
    kirovPrivateStatus.textContent = "Проверьте канонические адреса и размеры выбранных файлов. Файлы не прочитаны.";
    return;
  }
  clearKirovPrivate("",false);
  const ticket = {};
  kirovPrivateRead = ticket;
  syncKirovPrivate();
  const active = () => kirovPrivateRead === ticket && kirovPrivatePanel.open && currentKirovPrivate() === review &&
    revision === stamp && inputs.value === editorInputs && kirovPrivateURLs.every((field,i) => field.value === urls[i]) &&
    kirovPrivateHTML.every((field,i) => field.files[0] === files[i]) && kirovPrivateInitial.checked === initial &&
    kirovPrivatePrior.files[0] === previous && kirovPrivatePolygon.files[0] === polygon &&
    kirovPrivatePNGs.every((field,i) => field.files[0] === photoFiles[i]);
  try {
    const [m2,mir,points,priorPhotos,pngs] = await Promise.all([
      ...files.map(file => exactReplayUTF8(file,KIROV_PRIVATE_HTML_CAP)),
      exactReplayUTF8(polygon,KIROV_PRIVATE_POLYGON_CAP),
      initial ? parseKirovPrior("[]") : exactReplayUTF8(previous,KIROV_PHOTO_ARCHIVE_CAP).then(parseKirovPrior),
      Promise.all(photoFiles.map(readKirovPNG))
    ]);
    if (!active()) return;
    const prior = priorPhotos.snapshot;
    const html = [m2,mir];
    if (html.some(text => !text.trim() || text.startsWith("\uFEFF") || text.includes("\u0000"))) throw new Error();
    const knownPrior = new Set(["id","source","price_rub","lat_e6","lon_e6","status","url","title","address","description","photos"]);
    if (kirovPrivateArray(prior,0,256).some(row => Object.keys(row).some(key => !knownPrior.has(key)) ||
        !["id","source","price_rub","lat_e6","lon_e6"].every(key => Object.hasOwn(row,key)))) throw new Error();
    const vertices = kirovPrivateArray(points,3,64);
    if (vertices.some(row => !galleryFields(row,"lat_e6,lon_e6") || !Number.isInteger(row.lat_e6) ||
        !Number.isInteger(row.lon_e6) || Math.abs(row.lat_e6) > 90000000 ||
        row.lon_e6 < -180000000 || row.lon_e6 > 180000000)) throw new Error();
    const cards = ["m2bomber","mirkvartir"].map((source,i) => ({id:ids[i],source,url:urls[i],html:html[i]}));
    // Array framing is validated above. Keep original numeric tokens for the native strict decoder.
    const sample = '{"cards":' + JSON.stringify(cards) + ',"previous":' + prior + ',"polygon":' + points + '}';
    const photoScope = priorPhotos.archive || pngs.some(Boolean);
    const body = JSON.stringify({formula:review.source,inputs:sample,execute:true,kirov_batch_sample_plan:review.pin,
      ...(photoScope && {kirov_batch_photo_scope:true})});
    if (new Blob([sample]).size > INPUT_LIMIT || new Blob([body]).size > REQUEST_LIMIT) throw new Error();
    clearKirovPrivate();
    kirovPrivateOverlay = {review,editorInputs,sample,ids,priorPhotos,pngs,photoScope};
    kirovPrivateStatus.textContent = "Файлы подставлены в этой вкладке. Ничего не отправлено.";
  } catch {
    if (active()) kirovPrivateStatus.textContent = "Не удалось подставить файлы. Проверьте UTF-8, JSON снимка, границу E6 и выбранные PNG.";
  } finally {
    if (kirovPrivateRead === ticket) kirovPrivateRead = null;
    syncKirovPrivate();
  }
});

function renderKirovPrivateResult(data,overlay,stamp) {
  const sources = ["m2bomber","mirkvartir"];
  const fields = "card_outcomes,hash,kirov_local_summary,next_snapshot" + (overlay.photoScope ? ",photo_scope_ids" : "");
  if (!galleryFields(data,fields) || data.hash !== overlay.review.pin ||
      data.kirov_local_summary?.profile !== "saved_card_batch" || !Array.isArray(data.card_outcomes) ||
      data.card_outcomes.length !== 2 || data.card_outcomes.some((row,i) =>
        !galleryFields(row,"id,source,state") || row.source !== sources[i] || row.id !== overlay.ids[i] ||
        !["observed","no_positive_observation"].includes(row.state))) return false;
  if (overlay.photoScope && (!Array.isArray(data.photo_scope_ids) || data.photo_scope_ids.length > 2 ||
      data.photo_scope_ids.some((id,i,ids) => !data.card_outcomes.some(row => row.id === id && row.state === "observed") ||
        (i > 0 && overlay.ids.indexOf(ids[i-1]) >= overlay.ids.indexOf(id))))) return false;
  const snapshot = data.next_snapshot;
  // Server-generated exact compact JSON. Never parse private record numbers in JS.
  if (typeof snapshot !== "string" || snapshot.length > KIROV_PRIVATE_PRIOR_CAP ||
      !snapshot.startsWith("[") || !snapshot.endsWith("]") || !snapshot.isWellFormed()) return false;
  const bytes = new TextEncoder().encode(snapshot);
  if (bytes.length > KIROV_PRIVATE_PRIOR_CAP || !renderKirovLocalSummary(data.kirov_local_summary,true)) return false;
  let photoExports = null;
  try { if (overlay.photoScope) photoExports = kirovPhotoExports(snapshot,data.photo_scope_ids,overlay,data.kirov_local_summary.price_changes.total); }
  catch { /* Ordinary snapshot remains available, never publish a partial photo archive. */ }
  const photosUnavailable = !photoExports && overlay.photoScope;
  for (const [i,row] of data.card_outcomes.entries()) {
    const label = document.createElement("li");
    label.textContent = ["M2Bomber","МирКвартир"][i] + ": " +
      (row.state === "observed" ? "карточка дала наблюдение" : "карточка не дала положительного наблюдения");
    kirovPrivate("outcomes").append(label);
  }
  kirovPrivateResult = {bytes,photoExports,review:overlay.review,revision:stamp,editorInputs:overlay.editorInputs};
  for (const button of kirovPrivatePhotoDownloads) button.hidden = button.disabled = !photoExports;
  kirovPrivateDownload.hidden = false;
  kirovPrivateDownload.disabled = false;
  kirovPrivateStatus.textContent = photosUnavailable ?
    "Сверка завершена. Снимок без PNG доступен; отчёт с фото не создан: проверьте формат и лимит восьми привязок." :
    "Локальная сверка завершена. Снимок ещё не сохранён.";
  return true;
}

kirovPrivateDownload.addEventListener("click", () => {
  const save = kirovPrivateResult;
  if (!save || kirovPrivateDownload.hidden || !kirovPrivatePanel.open || save.review !== currentKirovPrivate() ||
      save.revision !== revision || save.editorInputs !== inputs.value) return;
  downloadBinaryPreview(save.bytes,"application/octet-stream","atomloom-next-snapshot.json");
});

for (const [i,button] of kirovPrivatePhotoDownloads.entries()) button.addEventListener("click", () => {
  const save = kirovPrivateResult;
  if (!save?.photoExports || button.hidden || !kirovPrivatePanel.open || save.review !== currentKirovPrivate() ||
      save.revision !== revision || save.editorInputs !== inputs.value) return;
  const name = i === 0 ? "atomloom-snapshot-with-photos.json" : "atomloom-offline-listings.html";
  downloadBinaryPreview(save.photoExports[i],"application/octet-stream",name);
});

// Reader for the exact compact Go JSON that the private batch button saves.
// Numeric tokens are used only through their original JSON text, never Number.
function decodeKirovSnapshot(raw, includeLabels = false) {
  const nMax = 9223372036854775807n, nMin = -9223372036854775808n;
  const data = JSON.parse(raw,(_key,value,context) => {
    if (typeof value !== "number") return value;
    const source = context?.source;
    if (typeof source !== "string" || !/^(?:0|-?[1-9][0-9]{0,18})$/.test(source)) throw new Error();
    const n = BigInt(source);
    if (n < nMin || n > nMax) throw new Error();
    return n;
  });
  if (!Array.isArray(data) || data.length > 256) throw new Error();
  const encoder = new TextEncoder(), ids = new Set();
  const compactString = value => JSON.stringify(value).replace(/[<>&\u2028\u2029]/g,
    ch => "\\u" + ch.charCodeAt(0).toString(16).padStart(4,"0"));
  const canString = (s,cap) => typeof s === "string" && s.isWellFormed() &&
    !s.includes("\u0000") && encoder.encode(s).length <= cap;
  const required = ["id","source","price_rub","lat_e6","lon_e6"], serialized = [];
  const rows = data.map(row => {
    if (!row || typeof row !== "object" || Array.isArray(row) ||
        !required.every(key => Object.hasOwn(row,key)) ||
        !["m2bomber","mirkvartir"].includes(row.source) || typeof row.id !== "string" ||
        typeof row.price_rub !== "bigint" || row.price_rub <= 0n ||
        typeof row.lat_e6 !== "bigint" || row.lat_e6 < -90000000n || row.lat_e6 > 90000000n ||
        typeof row.lon_e6 !== "bigint" || row.lon_e6 < -180000000n || row.lon_e6 > 180000000n) throw new Error();
    const m2 = row.source === "m2bomber";
    const id = (m2 ? /^m2bomber:([0-9]{3,20})$/ : /^mirkvartir:([0-9]{7,20})$/).exec(row.id);
    if (id?.[0] !== row.id || ids.has(row.id)) throw new Error();
    ids.add(row.id);
    const fields = Object.keys(row).sort().map(key => {
      const v = row[key];
      if (key === "photos") {
        const prefix = m2 ? "https://ru.m2bomber.com/storage/obj/" : "https://media.mirkvartir.me/";
        if (!Array.isArray(v) || v.length > 8 || v.some(s => !canString(s,384) ||
            !s.startsWith(prefix) || s.length === prefix.length || /[\r\n]/.test(s))) throw new Error();
        return '"photos":[' + v.map(compactString).join(",") + ']';
      }
      if (key === "url") {
        if (!canString(v,256)) throw new Error();
        if (m2) {
          const prefix = "https://ru.m2bomber.com/obj/" + id[1] + "/view/house-sell/";
          const suffix = v.slice(prefix.length);
          if (!v.startsWith(prefix) || /^[a-z0-9-]+\/[a-z0-9-]+\/?$/.exec(suffix)?.[0] !== suffix) throw new Error();
        } else if (v !== "https://dom.mirkvartir.ru/" + id[1] + "/") throw new Error();
      } else if (["address","description","title"].includes(key)) {
        if (!canString(v,4096)) throw new Error();
      } else if (key === "status") {
        if (v !== "observed") throw new Error();
      } else if (!required.includes(key)) throw new Error();
      return compactString(key) + ":" + (typeof v === "bigint" ? v.toString() : compactString(v));
    });
    serialized.push("{" + fields.join(",") + "}");
    const summary = {source:row.source,id:row.id,decimal:row.price_rub.toString()};
    return includeLabels ? {...summary,title:row.title,address:row.address} : summary;
  });
  // The stock download has no final LF. This also rejects duplicates and noncanonical tokens.
  if ("[" + serialized.join(",") + "]" !== raw) throw new Error();
  return rows;
}

const kirovSnapshotViewer = el("kirov-snapshot-viewer"), kirovSnapshotFile = el("kirov-snapshot-file");
const kirovSnapshotOpen = el("kirov-snapshot-open"), kirovSnapshotStatus = el("kirov-snapshot-status");
const kirovSnapshotTable = el("kirov-snapshot-table"), kirovSnapshotRows = el("kirov-snapshot-rows");
let kirovSnapshotRead = null;

function kirovSnapshotAvailable() {
  return !kirovMode && reviewedKirovBatchSnapshot(KIROV_BATCH_SNAPSHOT_PLAN);
}
function syncKirovSnapshotViewer() {
  const available = kirovSnapshotAvailable();
  kirovSnapshotViewer.hidden = !available;
  kirovSnapshotOpen.disabled = !available || !kirovSnapshotFile.files[0] || Boolean(kirovSnapshotRead);
}
function clearKirovSnapshotViewer(forget = false) {
  kirovSnapshotRead = null;
  if (forget) kirovSnapshotFile.value = "";
  kirovSnapshotTable.hidden = true;
  kirovSnapshotRows.replaceChildren();
  kirovSnapshotStatus.textContent = "";
  kirovSnapshotViewer.removeAttribute("aria-busy");
  syncKirovSnapshotViewer();
}
kirovSnapshotFile.addEventListener("change", () => clearKirovSnapshotViewer());
new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null)) clearKirovSnapshotViewer(true);
}).observe(kirovSnapshotViewer,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
window.addEventListener("hashchange", event => {
  if (new URL(event.newURL).hash !== "#" + KIROV_BATCH_SNAPSHOT_ID) {
    clearKirovSnapshotViewer(true);
    kirovSnapshotViewer.open = false;
  }
  syncKirovSnapshotViewer();
});
kirovSnapshotOpen.addEventListener("click", async () => {
  const file = kirovSnapshotFile.files[0], stamp = revision, source = formula.value;
  if (!file || !kirovSnapshotAvailable() || !kirovSnapshotViewer.open || kirovSnapshotRead) return;
  clearKirovSnapshotViewer();
  const read = {};
  kirovSnapshotRead = read;
  kirovSnapshotViewer.setAttribute("aria-busy","true");
  syncKirovSnapshotViewer();
  const current = () => kirovSnapshotRead === read && kirovSnapshotAvailable() && kirovSnapshotViewer.open &&
    kirovSnapshotFile.files[0] === file && formula.value === source && revision === stamp;
  try {
    const raw = await exactReplayUTF8(file,KIROV_PRIVATE_PRIOR_CAP);
    if (!current()) return;
    const rows = decodeKirovSnapshot(raw);
    const table = document.createDocumentFragment();
    for (const value of rows) {
      const tr = document.createElement("tr");
      for (const text of [value.source === "m2bomber" ? "M2Bomber" : "МирКвартир", value.id,
        value.decimal.replace(/\B(?=(\d{3})+(?!\d))/g,"\u00a0") + "\u00a0₽"]) {
        const td = document.createElement("td");
        td.textContent = text;
        tr.append(td);
      }
      table.append(tr);
    }
    kirovSnapshotRows.append(table);
    kirovSnapshotStatus.textContent = "Записей в снимке: " + rows.length + ". Происхождение файла не проверено.";
    kirovSnapshotTable.hidden = rows.length === 0;
  } catch {
    if (current()) kirovSnapshotStatus.textContent = "Нужен точный JSON приватного снимка Studio до 256 КиБ (до 256 записей).";
  } finally {
    if (kirovSnapshotRead === read) {
      kirovSnapshotRead = null;
      kirovSnapshotViewer.removeAttribute("aria-busy");
      syncKirovSnapshotViewer();
    }
  }
});

function loadSampleTextPorts(graph, pin, inspectedCanonical) {
  const example = el("builtin-example").value;
  gpxFileContract = example === GPX_FILE_ID && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    /^[0-9a-f]{64}$/.test(pin) && Object.keys(graph.inputs).join(",") === "text" && graph.inputs.text === "string" &&
    Object.keys(graph.outputs).join(",") === "segments" && graph.outputs.segments === "records" ? {source:formula.value,pin} : null;
  syncGPXFile();
  epubContract = example === "epub-local-spine" && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    !kirovMode && /^[0-9a-f]{64}$/.test(pin) && Object.keys(graph.inputs).sort().join(",") === "archive_base64,chapter_id" &&
    graph.inputs.archive_base64 === "string" && graph.inputs.chapter_id === "string" ? {source:formula.value,pin} : null;
  pngPairContract = example === PNG_PAIR_ID && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    pin === PNG_PAIR_PLAN && typeof inspectedCanonical === "string" && inspectedCanonical !== "" &&
    Object.keys(graph.inputs).sort().join(",") === "after,before" &&
    graph.inputs.before === "string" && graph.inputs.after === "string" &&
    Object.keys(graph.outputs).sort().join(",") === "diff,mask_base64" &&
    graph.outputs.diff === "object" && graph.outputs.mask_base64 === "string" ?
    {source:formula.value,pin,canonical:inspectedCanonical} : null;
  stereoReview = example === STEREO_WAV_ID && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    pin === STEREO_WAV_PLAN && galleryFields(graph.inputs,"data,window_frames") && graph.inputs.data === "string" &&
    graph.inputs.window_frames === "int64" && galleryFields(graph.outputs,"format,windows") &&
    graph.outputs.format === "object" && graph.outputs.windows === "records" ? {source:formula.value,pin} : null;
  syncStereoWAV();
  jpegReview = example === JPEG_GEOMETRY_ID && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    pin === JPEG_GEOMETRY_PLAN && galleryFields(graph.inputs,"jpeg_base64") && graph.inputs.jpeg_base64 === "string" &&
    galleryFields(graph.outputs,"geometry") && graph.outputs.geometry === "object" ? {source:formula.value,pin} : null;
  syncJPEGGeometry();
  srtReview = example === SRT_TIMING_ID && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    pin === SRT_TIMING_PLAN && galleryFields(graph.inputs,"short_gap_ms,srt,witness_limit") &&
    graph.inputs.short_gap_ms === "int64" && graph.inputs.srt === "string" && graph.inputs.witness_limit === "int64" ?
    {source:formula.value,pin} : null;
  syncSRTTiming();
  kirovPrivateReview = reviewedKirovBatchSnapshot(pin) && galleryFields(graph.inputs,"cards,polygon,previous") &&
    graph.inputs.cards === "records" && graph.inputs.polygon === "array" && graph.inputs.previous === "records" &&
    graph.outputs.next_snapshot === "records" && graph.output_refs?.next_snapshot === "steps.next_snapshot" ?
    {source:formula.value,pin} : null;
  syncKirovPrivate();
  wavMonoContract = example === MONO_WAV_ID && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    pin === MONO_WAV_PLAN && Object.keys(graph.inputs).join(",") === "data" && graph.inputs.data === "string" &&
    Object.keys(graph.outputs).join(",") === "metrics" && graph.outputs.metrics === "object" ?
    {source:formula.value,pin} : null;
  syncEPUBStage();
  syncPNGPair();
  syncWAVMonoStage();
  const reviewedDocument = SAMPLE_DOCUMENTS.get(example);
  const extraIntegers = reviewedDocument?.extraIntegers ?? [];
  const documentType = reviewedDocument && Object.keys(graph.inputs).length === reviewedDocument.ports.length + extraIntegers.length &&
    reviewedDocument.ports.every(port => graph.inputs[port] === "string") &&
    extraIntegers.every(port => graph.inputs[port] === "int64") ? reviewedDocument : null;
  const fixedPort = documentType ? documentType.ports[0] : example === "png-contact-sheet" ? "tiles" : worksheetZIPExample(example) ? "archive_base64" : "data";
  const threeCSV = example === THREE_CSV_GALLERY && pin === THREE_CSV_PLAN &&
    BUILTIN_EXAMPLES.get(example)?.formula === formula.value && galleryFields(graph.inputs,"base_csv,columns,key,left_csv,right_csv,schema") &&
    THREE_CSV_PORTS.every(port=>graph.inputs[port] === "string") &&
    graph.inputs.columns === "array" && graph.inputs.key === "string" && graph.inputs.schema === "object";
  const gallery = threeCSV ? example : (documentType || pngGalleryDownloads.has(example) || example === "utf16-tsv-import" || worksheetZIPExample(example)) &&
    BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    graph.inputs[fixedPort] === (fixedPort === "tiles" ? "array" : "string") ? example : null;
  const ini = example === "ini-snapshot-summary" && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    graph.inputs.before_text === "string" && graph.inputs.after_text === "string";
  const geojsonPoints = example === "geojson-point-collection-filter" && BUILTIN_EXAMPLES.get(example)?.formula === formula.value &&
    graph.inputs.polygon_text === "string" && graph.inputs.points_text === "string";
  const ports = threeCSV ? THREE_CSV_PORTS : example === THREE_CSV_GALLERY ? [] : geojsonPoints ? ["polygon_text","points_text"] : ini ? ["before_text","after_text"] : gallery && documentType ? documentType.ports : gallery === "xlsx-csv-reconcile" && graph.inputs.ledger_csv === "string" ? [fixedPort,"ledger_csv"] : gallery ? [fixedPort] : Object.entries(graph.inputs).filter(([name,kind]) => STARTER_ID.test(name) && ["string","object","array","records"].includes(kind)).map(([name]) => name);
  sampleTextContract = !kirovMode && ports.length && /^[0-9a-f]{64}$/.test(pin) ?
    {source:formula.value,pin,ports,gallery,ini,geojsonPoints,custom:!example,kinds:graph.inputs} : null;
  sampleTextPort.replaceChildren();
  if (threeCSV) addOption(sampleTextPort,"","Выберите снимок");
  for (const port of ports) addOption(sampleTextPort,port,threeCSV ? THREE_CSV_LABELS[port] + " · " + port : geojsonPoints ? sampleGeoJSONName(sampleTextContract,port) + " · " + port : ini ? sampleININame(sampleTextContract,port) + " · " + port : sampleDocumentPortName(gallery,port) ? sampleDocumentPortName(gallery,port) + " · " + port : port + " · " + graph.inputs[port]);
  syncSampleText();
}

for (const field of [sampleTextPicker,sampleTextPort]) field.addEventListener("change", () => {
  abortSampleTextRequest();
  if (field === sampleTextPort) sampleTextPicker.value = "";
  sampleTextStatus.textContent = "";
  syncSampleText();
});

function renderSampleTileOrder(focusID, focusDelta) {
  sampleTilesOrder.replaceChildren();
  sampleTileFiles.forEach((entry,index) => {
    const row = document.createElement("li");
    row.append(document.createTextNode("Позиция " + (index+1) + ": файл " + entry.ordinal + " (из порядка выбора) "));
    for (const [delta,label] of [[-1,"Выше"],[1,"Ниже"]]) {
      const move = document.createElement("button");
      move.type = "button";
      move.textContent = label;
      move.setAttribute("aria-label",label + ": файл " + entry.ordinal);
      move.disabled = index + delta < 0 || index + delta >= sampleTileFiles.length;
      move.addEventListener("click", () => {
        abortSampleTextRequest();
        const next = sampleTileFiles.slice();
        [next[index],next[index+delta]] = [next[index+delta],next[index]];
        sampleTileFiles = next;
        sampleTextStatus.textContent = "";
        renderSampleTileOrder(entry.ordinal,delta);
        syncSampleText();
      });
      row.append(move);
      if (focusID === entry.ordinal && focusDelta === delta && !move.disabled) {
        queueMicrotask(() => move.focus());
      }
    }
    sampleTilesOrder.append(row);
  });
}
sampleTilesPicker.addEventListener("change", () => {
  abortSampleTextRequest();
  const files = sampleTilesPicker.files;
  sampleTileFiles = files.length <= 16 ? Array.from(files,(file,i)=>({file,ordinal:i+1})) : [];
  sampleTextStatus.textContent = files.length > 16 ? "Можно выбрать не больше 16 файлов." : "";
  renderSampleTileOrder();
  syncSampleText();
});

function samplePNGBase64(bytes) {
  const signature = [137,80,78,71,13,10,26,10];
  if (bytes.length > 256*1024 || !signature.every((byte,i) => bytes[i] === byte)) throw new Error();
  return sampleFileBase64(bytes);
}

function sampleFileBase64(bytes) {
  if (bytes.length > 256*1024) throw new Error();
  let binary = "";
  for (let i=0; i<bytes.length; i+=8192) binary += String.fromCharCode(...bytes.subarray(i,i+8192));
  return btoa(binary);
}

// Bounded stock six-field profile. Only the selected string token changes.
function stageInventorySample(before, value, port, threeCSV = false) {
  const shape = threeCSV ? new Map([["base_csv","string"],["left_csv","string"],["right_csv","string"],["key","string"],
    ["columns","strings"],["schema","object"]]) : new Map([["archive_base64","string"],["ledger_csv","string"],["sheet_name","string"],
    ["first_data_row","int"],["last_data_row","int"],["worksheet_columns","array"]]);
  if (!(threeCSV ? THREE_CSV_PORTS : ["archive_base64","ledger_csv"]).includes(port)) return null;
  const string = /"(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*"/y;
  const primitive = /(?:-?(?:0|[1-9][0-9]{0,18})|true|false|null)/y;
  let i = 0, range;
  const ws = () => { while (/[ \t\r\n]/.test(before[i] ?? "")) i++; };
  const take = c => { ws(); if (before[i] !== c) return false; i++; return true; };
  const read = re => { ws(); re.lastIndex=i; const hit=re.exec(before); if (!hit) return null; i=re.lastIndex; return hit[0]; };
  function stringsAndScalars() {
    if (!take("{")) return false;
    const keys = new Set();
    if (take("}")) return true;
    do {
      const key = read(string);
      if (!key || !take(":")) return false;
      const decoded = JSON.parse(key);
      if (keys.has(decoded) || keys.size >= 32 || !(read(string) ?? read(primitive))) return false;
      keys.add(decoded);
      if (take("}")) return true;
    } while (take(","));
    return false;
  }
  function columns(stringsOnly = false) {
    if (!take("[")) return false;
    if (take("]")) return true;
    for (let count=0; count<128; count++) {
      if (stringsOnly ? !read(string) : !stringsAndScalars()) return false;
      if (take("]")) return true;
      if (!take(",")) return false;
    }
    return false;
  }
  if (!take("{")) return null;
  for (let field=0; field<6; field++) {
    const key = read(string);
    if (!key || !take(":")) return null;
    const name = key.slice(1,-1), type = shape.get(name);
    if (!type) return null;
    shape.delete(name);
    ws();
    const start = i;
    if (type === "array" ? !columns() : type === "strings" ? !columns(true) : type === "object" ? !stringsAndScalars() : type === "string" ? !read(string) : !read(primitive) || !/^-?[0-9]+$/.test(before.slice(start,i))) return null;
    if (name === port) range = [start,i];
    if (!take(field === 5 ? "}" : ",")) return null;
  }
  ws();
  return range && i === before.length ? before.slice(0,range[0])+JSON.stringify(value)+before.slice(range[1]) : null;
}

function inventoryFileKind(contract, port, stock) {
  if (contract?.gallery !== "xlsx-csv-reconcile" || contract.source !== stock ||
      contract.pin !== "d217c163c0a57e9ec2248ca98d40ff6c140d5a0a098262a489f860ab3f1218ba") return "";
  return port === "archive_base64" ? "XLSX" : port === "ledger_csv" ? "CSV" : "";
}

function stageCustomStringSample(raw, port, value) {
  if (typeof port !== "string" || typeof value !== "string" || new Blob([value]).size > 256 * 1024) return null;
  const range = scanEditorJSONObject(raw,{port})?.range;
  if (!range) return null;
  const result = raw.slice(0,range[0]) + JSON.stringify(value) + raw.slice(range[1]);
  return new Blob([result]).size <= INPUT_LIMIT ? result : null;
}

// Scan object JSON without converting number tokens. Decoded keys are unique at each depth.
function scanEditorJSONObject(raw, {port, depthLimit = 32, signed = false, byteLimit = INPUT_LIMIT} = {}) {
  if (typeof raw !== "string" || new Blob([raw]).size > byteLimit) return null;
  const str = /"(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*"/y;
  const scalar = /(?:-?(?:0|[1-9][0-9]*)|true|false|null)/y;
  let i = 0, count = 0, range = null;
  const ws = () => { while (i < raw.length && /[ \t\r\n]/.test(raw[i])) i++; };
  const take = c => { ws(); if (raw[i] !== c) return false; i++; return true; };
  const read = re => { ws(); re.lastIndex = i; const hit = re.exec(raw); if (!hit) throw new Error(); i = re.lastIndex; return hit[0]; };
  function node(depth) {
    if (depth > depthLimit || ++count > 10000) throw new Error();
    ws();
    if (raw[i] === "{") return object(depth);
    if (take("[")) {
      if (take("]")) return;
      do { node(depth+1); if (take("]")) return; } while (take(","));
      throw new Error();
    }
    const token = read(raw[i] === '"' ? str : scalar);
    if (signed && /^[-0-9]/.test(token)) {
      const negative = token.startsWith("-");
      const digits = negative ? token.slice(1) : token;
      const limit = negative ? "9223372036854775808" : "9223372036854775807";
      if (digits.length > limit.length || (digits.length === limit.length && digits > limit)) throw new Error();
    }
  }
  function object(depth) {
    if (!take("{")) throw new Error();
    const keys = new Set();
    if (take("}")) return;
    do {
      const key = JSON.parse(read(str));
      if (keys.has(key) || !take(":")) throw new Error();
      keys.add(key);
      ws();
      const start = i;
      node(depth+1);
      if (depth === 0 && key === port && raw[start] === '"') range = [start,i];
      if (take("}")) return;
    } while (take(","));
    throw new Error();
  }
  try {
    object(0);
    ws();
    if (i !== raw.length) return null;
    return {range};
  } catch { return null; }
}

function stageDocumentSample(before, base64, port, ports, extraIntegers = []) {
  const opening = /^[ \t\r\n]*\{/.exec(before);
  if (!opening || !ports.includes(port) || ports.length < 1 || ports.length > 2) return null;
  const allowed = [...ports,...extraIntegers];
  const member = /[ \t\r\n]*"(docx_base64|before_docx_base64|after_docx_base64|odt_base64|data|start_frame|end_frame|window_frames|threshold|text)"[ \t\r\n]*:[ \t\r\n]*("(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*"|-?(?:0|[1-9][0-9]{0,18}))[ \t\r\n]*(,|\})/y;
  member.lastIndex = opening[0].length;
  const seen = new Set();
  let range;
  for (let position = 0; position < allowed.length; position++) {
    const part = member.exec(before);
    if (!part || !allowed.includes(part[1]) || seen.has(part[1]) ||
        part[2].startsWith('"') !== ports.includes(part[1]) ||
        part[3] !== (position + 1 === allowed.length ? "}" : ",")) return null;
    seen.add(part[1]);
    if (part[1] === port) {
      const end = member.lastIndex - 1 - /[ \t\r\n]*$/.exec(part[0].slice(0,-1))[0].length;
      range = [end - part[2].length,end];
    }
  }
  return range && /^[ \t\r\n]*$/.test(before.slice(member.lastIndex)) &&
    !/[\u2028\u2029]/.test(before.slice(member.lastIndex)) ?
    before.slice(0,range[0]) + JSON.stringify(base64) + before.slice(range[1]) : null;
}

function sampleOrientedJPEG(bytes, file) {
  return bytes.length === file.size && bytes.length >= 3 && bytes.length <= 256*1024 &&
    ["","image/jpeg","application/octet-stream"].includes(file.type) &&
    bytes[0] === 255 && bytes[1] === 216 && bytes[2] === 255;
}

let customStringOverlay = null;
function currentCustomStringOverlay() {
  const t = customStringOverlay;
  return t && sampleTextPanel.open && t.revision === revision && t.source === formula.value &&
    t.before === inputs.value && t.route === location.hash && t.epoch === orientedJPEGRouteEpoch &&
    t.port === sampleTextPort.value && t.file === sampleTextPicker.files[0] &&
    !el("builtin-example").value && !kirovMode && !localDocumentStaged ? t : null;
}
function discardCustomStringOverlay(message = "") {
  if (!customStringOverlay) return;
  customStringOverlay = null;
  el("studio-discard-string-overlay").hidden = true;
  sampleTextStatus.textContent = message;
}
function takeCustomStringOverlay(ticket) {
  if (!ticket || currentCustomStringOverlay() !== ticket) return false;
  discardCustomStringOverlay("Подстановка использована. Исходный JSON не изменился.");
  return true;
}
for (const el of [formula,inputs]) el.addEventListener("input", () => discardCustomStringOverlay());
for (const el of [sampleTextPort,sampleTextPicker]) el.addEventListener("change", () => discardCustomStringOverlay());
sampleTextPanel.addEventListener("toggle", () => {
  if (!sampleTextPanel.open) {
    if (sampleTextContract?.custom) abortSampleTextRequest();
    discardCustomStringOverlay();
  }
});
el("studio-discard-string-overlay").addEventListener("click", () => discardCustomStringOverlay("Подстановка удалена."));
let orientedJPEGRouteEpoch = 0;
window.addEventListener("hashchange",() => {
  orientedJPEGRouteEpoch++;
  discardCustomStringOverlay();
  if (sampleTextContract?.custom) {
    abortSampleTextRequest();
    sampleTextContract = null;
    sampleTextPicker.value = "";
    syncSampleText();
    return;
  }
  if (![ORIENTED_JPEG_GALLERY,"xlsx-csv-reconcile",THREE_CSV_GALLERY].includes(sampleTextContract?.gallery)) return;
  abortSampleTextRequest();
  sampleTextContract = null;
  sampleTextPicker.value = "";
  syncSampleText();
});

function sampleWAVMagic(bytes) {
  return bytes.length >= 12 && [82,73,70,70].every((value,i)=>bytes[i]===value) &&
    [87,65,86,69].every((value,i)=>bytes[i+8]===value);
}

sampleTextApply.addEventListener("click", async () => {
  syncSampleText();
  const contract = sampleTextContract, port = sampleTextPort.value, file = sampleTextPicker.files[0];
  const tiled = contract?.gallery === "png-contact-sheet", ordered = sampleTileFiles;
  const files = tiled ? ordered.map(entry => entry.file) : (file ? [file] : []);
  if (!contract || !files.length || sampleTextRequest || !contract.ports.includes(port)) return;
  const utf16 = contract.gallery === "utf16-tsv-import";
  const threeCSV = contract.gallery === THREE_CSV_GALLERY && contract.pin === THREE_CSV_PLAN &&
    contract.source === BUILTIN_EXAMPLES.get(THREE_CSV_GALLERY)?.formula && THREE_CSV_PORTS.includes(port);
  if (contract.gallery === THREE_CSV_GALLERY && !threeCSV) return;
  const csv = threeCSV || sampleLedgerCSV(contract.gallery, port);
  const worksheet = !csv && worksheetZIPExample(contract.gallery);
  const documentType = sampleDocumentFormat(contract.gallery,port);
  const wav = documentType?.type === "WAV";
  const jpeg = documentType?.type === "JPEG";
  const inventory = inventoryFileKind(contract,port,BUILTIN_EXAMPLES.get("xlsx-csv-reconcile")?.formula);
  if (contract.gallery === "xlsx-csv-reconcile" && !inventory) return;
  const route = location.hash, jpegEpoch = orientedJPEGRouteEpoch;
  const localCSV = documentType?.type === "CSV";
  if (localDocumentStaged && !documentType && !inventory && !threeCSV) {
    sampleTextStatus.textContent = "Подставленный " + localDocumentStaged + " отправляется только кнопкой Preview.";
    return;
  }
  const png = Boolean(contract.gallery) && !worksheet && !utf16 && !csv && !documentType;
  const structured = !contract.gallery && contract.kinds[port] !== "string";
  const customText = contract.custom && !el("builtin-example").value && !contract.gallery && contract.kinds[port] === "string";
  const before = inputs.value;
  const fileKiB = sampleGeoJSONName(contract,port) ? (port === "polygon_text" ? 32 : 64) : sampleININame(contract,port) || localCSV ? 128 : jpeg ? 256 : worksheet || documentType ? 192 : 256;
  const MAX_FILE = fileKiB * 1024;
  if (files.some(item => item.size > MAX_FILE) || new Blob([before]).size > INPUT_LIMIT) {
    sampleTextStatus.textContent = "Файл должен быть не больше " + fileKiB + " КиБ, входной JSON — не больше 512 КиБ.";
    return;
  }
  if (tiled && files.reduce((size,item)=>size+4*Math.ceil(item.size/3),0) > INPUT_LIMIT) {
    sampleTextStatus.textContent = "Плитки в Base64 превышают лимит входного JSON. Входы не изменены.";
    return;
  }
  const active = new AbortController();
  const ticket = revision;
  const stale = () => active.signal.aborted || sampleTextRequest !== active || revision !== ticket || formula.value !== contract.source ||
    inputs.value !== before || (tiled ? sampleTileFiles !== ordered : sampleTextPicker.files[0] !== file) ||
    sampleTextPort.value !== port || kirovMode ||
    (customText && (!sampleTextPanel.open || sampleTextContract !== contract || el("builtin-example").value !== "")) ||
    ((jpeg || inventory || threeCSV || customText) && (location.hash !== route || orientedJPEGRouteEpoch !== jpegEpoch));
  sampleTextRequest = active;
  syncSampleText();
  sampleTextStatus.textContent = "Проверяем вход без запуска…";
  const timeout = window.setTimeout(() => {
    if (sampleTextRequest !== active) return;
    const wasCurrent = !stale();
    active.abort();
    sampleTextRequest = null;
    if (wasCurrent) sampleTextStatus.textContent = "Подстановка заняла слишком много времени. Входы не изменены.";
    syncSampleText();
  }, 9000);
  try {
    let tileBytes, text;
    try {
      if (tiled) {
        tileBytes = [];
        for (const item of files) {
          tileBytes.push(samplePNGBase64(new Uint8Array(await item.arrayBuffer())));
          if (stale()) return;
        }
      } else if (localCSV || inventory === "CSV" || threeCSV || customText) {
        text = await exactReplayUTF8(file,MAX_FILE);
      } else {
        const bytes = new Uint8Array(await file.arrayBuffer());
        // ignoreBOM means keep U+FEFF as part of the selected text.
        if (wav && !sampleWAVMagic(bytes)) throw new Error();
        if (jpeg && !sampleOrientedJPEG(bytes,file)) throw new Error();
        if ((worksheet || documentType && !wav && !jpeg) && (bytes.length > MAX_FILE || ![80,75,3,4].every((byte,i)=>bytes[i]===byte))) throw new Error();
        text = utf16 || worksheet || documentType ? sampleFileBase64(bytes) : png ? samplePNGBase64(bytes) : new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(bytes);
      }
    } catch {
      if (!stale()) sampleTextStatus.textContent = localCSV || inventory === "CSV" || threeCSV ? "Не удалось прочитать точный UTF-8 CSV. Входы не изменены." : wav ? "Нет заголовка RIFF/WAVE. Входы не изменены." : jpeg ? "Не удалось прочитать JPEG. Входы не изменены." : worksheet || documentType ? "Нет сигнатуры непустого ZIP. Входы не изменены." : utf16 ? "Не удалось прочитать байты файла. Входы не изменены." : png ? "Нет сигнатуры PNG. Входы не изменены." : "Не удалось прочитать строгий UTF-8. Входы не изменены.";
      return;
    }
    if (stale()) return;
    if (customText) {
      const sample = stageCustomStringSample(before,port,text);
      if (sample === null) {
        sampleTextStatus.textContent = "Нужен существующий строковый ключ в корректном JSON без повторов. Входы не изменены.";
        return;
      }
      customStringOverlay = {sample,before,port,file,source:contract.source,revision:ticket,route,epoch:jpegEpoch};
      el("studio-discard-string-overlay").hidden = false;
      sampleTextStatus.textContent = "Текст для «" + port + "» готов на один Preview. Исходный JSON и экспорт рабочей области не изменятся.";
      return;
    }
    let sample;
    if (inventory || threeCSV) {
      sample = stageInventorySample(before,text,port,threeCSV);
      if (sample === null) {
        sampleTextStatus.textContent = "Проверьте шесть объявленных полей входного JSON. Входы не изменены.";
        return;
      }
    } else if (documentType) {
      sample = stageDocumentSample(before,text,port,contract.ports,wav ? SAMPLE_DOCUMENTS.get(contract.gallery).extraIntegers : []);
      if (sample === null) {
        sampleTextStatus.textContent = wav ? "Ожидаются только data и два объявленных целочисленных входа с точными типами." : "Ожидаются только показанные строковые ключи " + documentType.type + ", по одному разу. Входы не изменены.";
        return;
      }
    } else {
      const filePayload = tiled ? {action:"sample_load_tiles",tiles:tileBytes} :
        utf16 ? {action:"sample_load_utf16",text} : png ? {action:"sample_load_png",gallery:contract.gallery,text} : {action:structured ? "sample_load_json" : "sample_load_text",text};
      const body = JSON.stringify({...filePayload,formula:contract.source,expected_plan:contract.pin,sample:before,port});
      if (new Blob([body]).size > REQUEST_LIMIT) {
        sampleTextStatus.textContent = "Запрос слишком большой. Входы не изменены.";
        return;
      }
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},body,
        credentials:"same-origin",redirect:"error",signal:active.signal});
      const data = await response.json();
      if (stale()) return;
      if (!response.ok) {
        sampleTextStatus.textContent = data?.error?.code === "limit" ?
          "Результат превышает допустимый размер. Входы не изменены." :
          "Проверьте JSON и тип выбранного входа. Входы не изменены.";
        return;
      }
      if (typeof data?.sample !== "string" || data.plan_hash !== contract.pin ||
          new Blob([data.sample]).size > INPUT_LIMIT) throw new Error();
      sample = data.sample;
    }
    if (new Blob([sample]).size > INPUT_LIMIT) throw new Error();
    // The textarea normalizes raw CR/CRLF separators to LF; escaped JSON values are unchanged.
    inputs.value = sample;
    const after = inputs.value;
    if (after === before) {
      sampleTextStatus.textContent = "Данные уже совпадают. Входы не изменены.";
      return;
    }
    sampleTextHistory = {source:contract.source,before,after,previousDocument:localDocumentStaged};
    if (inventory || threeCSV) localDocumentStaged = inventory || "CSV";
    else if (documentType) localDocumentStaged = contract.gallery === "docx-odt-text-parity" ? "файл" : documentType.type;
    inputs.dispatchEvent(new Event("input",{bubbles:true}));
    sampleTextStatus.textContent = inventory || threeCSV || documentType ? (inventory || (threeCSV ? "CSV" : documentType.type)) + " подставлен в этой вкладке. Файл не отправлен. Формула не запускалась." : (tiled ? "Плитки подставлены в «" : csv ? "CSV подставлен в «" : worksheetXLSXExample(contract.gallery) ? "XLSX подставлен в «" : worksheet ? "ZIP подставлен в «" : utf16 ? "UTF-16 TSV подставлен в «" : png ? "PNG подставлен в «" : structured ? "JSON подставлен в «" : "Текст подставлен в «") + port + "». Формула не запускалась.";
  } catch {
    if (!stale()) sampleTextStatus.textContent = "Не удалось проверить текст файла. Входы не изменены.";
  } finally {
    window.clearTimeout(timeout);
    if (sampleTextRequest === active) sampleTextRequest = null;
    syncSampleText();
  }
});

sampleTextUndo.addEventListener("click", () => {
  syncSampleText();
  if (!sampleTextHistory) return;
  const value = sampleTextHistory.before;
  localDocumentStaged = sampleTextHistory.previousDocument;
  sampleTextHistory = null;
  inputs.value = value;
  inputs.dispatchEvent(new Event("input",{bubbles:true}));
  sampleTextStatus.textContent = "Исходный пример восстановлен. Формула не изменена.";
});

function discardVisualUndo() {
  lastVisualEdit = null;
  undoVisual.disabled = true;
}

function rememberVisualEdit(before) {
  const after = formula.value;
  if (before === after) return;
  discardVisualUndo();
  if (new Blob([before]).size > FORMULA_LIMIT) return;
  lastVisualEdit = {before, after};
  undoVisual.disabled = false;
}

undoVisual.addEventListener("click", () => {
  const change = lastVisualEdit;
  if (change === null) return;
  discardVisualUndo();
  if (formula.value !== change.after) return;
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  clearReceiptInspection();
  formula.value = change.before;
  status.textContent = "Visual edit undone. Inspect or preview to refresh the formula map.";
});

let kirovMode = false;
const kirovFormat = el("studio-kirov-format");
function refreshKirovFormat() {
  kirovFormat.hidden = !kirovMode || !BUILTIN_EXAMPLES.get("kirov-live")?.alternate;
  kirovFormat.textContent = formula.value.trimStart().startsWith("{") ? "Показать исходный .loom" : "Показать исходный JSON";
}
kirovFormat.addEventListener("click", () => {
  const original = BUILTIN_EXAMPLES.get("kirov-live");
  if (!kirovMode || !original?.alternate || controller !== null) return;
  const fromJSON = formula.value.trimStart().startsWith("{");
  const before = fromJSON ? original.alternate : original.formula;
  if (formula.value !== before && !window.confirm("Открыть исходную версию в другом формате? Текущие правки не перенесутся. Чтобы сохранить их, нажмите «Отмена» и сохраните черновик.")) return;
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  discardVisualUndo();
  clearReceiptInspection();
  formula.value = fromJSON ? original.formula : original.alternate;
  refreshKirovFormat();
  status.textContent = "Открыта исходная формула в формате " + (fromJSON ? ".loom" : "JSON") + ". Запросов к сайтам не было.";
});
function setKirovMode(on) {
  kirovMode = on;
  if (on) invalidatePreviewModeNotice();
  el("kirov-detach").hidden = !on;
  el("visual-loom-from-editor").hidden = false;
  refreshKirovFormat();
  el("studio-input-field").hidden = on;
  el("studio-kirov-help").hidden = !on;
  el("sample-builder").hidden = on;
  el("preview-trace-option").hidden = on;
  el("preview-trace-help").hidden = on;
  el("preview-live-help").hidden = on;
  el("preview-values-help").hidden = on;
  el("preview-if-help").hidden = on;
  el("measure-help").hidden = on;
  el("live-preview-heading").textContent = on ? "Ход запуска" : "Live preview progress";
  form.querySelector('button[value="check-formula"]').hidden = !on;
  for (const action of ["check-inputs","preview","preview-values","preview-if","preview-stream","measure"]) {
    form.querySelector('button[value="'+action+'"]').hidden = on;
  }
  for (const action of ["kirov-execute","kirov-saved"]) {
    form.querySelector('button[value="'+action+'"]').hidden = !on;
  }
  if (on) el("studio-house-input-help").hidden = true;
}

async function chooseExample(key, confirmation = true) {
  const ticket = ++exampleChoiceTicket;
  let example = BUILTIN_EXAMPLES.get(key);
  const paged = pagedManagedGallery() && managedGalleryID(key) && (!example || example.managedPaged);
  if (!example && !paged) return false;
  if (!example) example = {lazy:true,managedPaged:true};
  const replacing = formula.value !== example.formula || inputs.value !== example.inputs;
  if (confirmation && replacing && (formula.value !== "" || inputs.value !== "") &&
      !window.confirm("Заменить формулу и входные данные примером из библиотеки? Несохранённые правки будут потеряны.")) return false;
  if (example.lazy) {
    const before = {revision,source:formula.value,inputs:inputs.value,hash:location.hash,key:el("builtin-example").value};
    const stale = () => ticket !== exampleChoiceTicket || before.revision !== revision ||
      before.source !== formula.value || before.inputs !== inputs.value || before.hash !== location.hash ||
      before.key !== el("builtin-example").value;
    const prefix = example.managedFormat !== undefined ? MANAGED_GALLERY_FORMS.get(example.managedFormat) : LAZY_GALLERY_FORMS.get(key);
    if (!paged && !prefix) return false;
    const request = new AbortController();
    const timer = window.setTimeout(() => request.abort(), 9000);
    status.textContent = "Загружаем исходник примера без запуска…";
    try {
      const response = await fetch("/api/authoring",{
        method:"POST",headers:{"Content-Type":"application/json"},
        body:JSON.stringify({action:paged ? "gallery_item_v1" : "builtin_example",id:key}),
        credentials:"same-origin",redirect:"error",signal:request.signal
      });
      const data = paged ? await readGalleryReply(response,256*1024) : await response.json();
      if (stale()) return false;
      const meta = paged ? readManagedGalleryItem(key,{lazy:true,meta:data?.meta}) : null;
      const advertised = paged && MANAGED_GALLERY_ROWS.get(key);
      const sourcePrefix = paged ? MANAGED_GALLERY_FORMS.get(meta?.format) : prefix;
      if (!response.ok || !galleryFields(data,paged ? "formula,id,inputs,meta" : "formula,id,inputs") ||
          data.id !== key || !sourcePrefix || typeof data.formula !== "string" || !data.formula.startsWith(sourcePrefix) ||
          (advertised && ["label","kind","description","format"].some((k) => advertised[k] !== meta[k])) ||
          typeof data.inputs !== "string" || !data.inputs ||
          new Blob([data.formula]).size > 24*1024 || new Blob([data.inputs]).size > 12*1024) throw new Error();
      example = {...example,lazy:false,formula:data.formula,inputs:data.inputs};
      if (meta) {
        Object.assign(example,{managedPaged:true,managedFormat:meta.format,description:meta.description,help:meta.help,
          status:"Формула и учебные входы открыты. Запуска не было."});
        addManagedGalleryOption(key,meta.label);
      }
      BUILTIN_EXAMPLES.set(key,example);
    } catch {
      if (!stale()) status.textContent = "Не удалось загрузить пример. Черновик не изменён.";
      return false;
    } finally {
      window.clearTimeout(timer);
    }
  }
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  discardVisualUndo();
  clearReceiptInspection();
  setKirovMode(key === "kirov-live");
  formula.value = example.formula;
  refreshKirovFormat();
  inputs.value = example.inputs;
  localDocumentStaged = "";
  el("builtin-example").value = key;
  refreshExampleHelp();
  status.textContent = example.status;
  const house = key === "house-polygon-registry" || key === "house-kirov-prepared";
  el("studio-house-prepared-note").hidden = key !== "house-kirov-prepared";
  el("studio-house-input-help").hidden = !house;
  el("studio-house-use-prepared").hidden = key === "house-kirov-prepared" && !!inputs.value.trim();
  el("studio-house-input-file").value = "";
  const houseButton = form.querySelector('button[value="preview-stream"]');
  if (houseButton) houseButton.textContent = house ? "Запустить вручную · с журналом" : "Preview with live progress";
  if (house) el("inputs").placeholder = "Вставьте настоящий polygon, avito, cian и previous";
  else el("inputs").removeAttribute("placeholder");
  return true;
}

function refreshExampleHelp() {
  const key = el("builtin-example").value;
  el("builtin-example-help").textContent = BUILTIN_EXAMPLES.get(key)?.help ?? "";
  syncKirovLocalReplay();
  syncKirovSnapshotViewer();
}

function syncKirovLocalReplay() {
  const id = el("builtin-example").value;
  const eligible = !kirovMode && (id === "kirov-two-card-replay" || id === "kirov-observation-reconcile");
  el("open-kirov-local-replay").hidden = !eligible;
  el("open-kirov-local-replay").disabled = Boolean(localReplayRequest);
  if (localReplayUndo && (kirovMode || formula.value !== localReplayUndo.afterSource ||
      inputs.value !== localReplayUndo.afterInputs || id !== "")) localReplayUndo = null;
  el("undo-kirov-local-replay").hidden = !localReplayUndo;
  syncKirovLocalStage();
}

function setKirovLocalWorkspace(source, values, key) {
  clearKirovLocalStage();
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  discardVisualUndo();
  clearReceiptInspection();
  setKirovMode(false);
  formula.value = source;
  inputs.value = values;
  if (key) el("builtin-example").value = key;
  else el("builtin-example").selectedIndex = -1;
  refreshExampleHelp();
  el("studio-house-prepared-note").hidden = true;
  el("studio-house-input-help").hidden = true;
  el("studio-house-use-prepared").hidden = true;
  el("studio-house-input-file").value = "";
  inputs.removeAttribute("placeholder");
  form.querySelector('button[value="preview-stream"]').textContent = "Preview with live progress";
}

el("open-kirov-local-replay").addEventListener("click", async () => {
  const button = el("open-kirov-local-replay"), note = el("kirov-local-replay-status");
  syncKirovLocalReplay();
  if (button.hidden || localReplayRequest) return;
  if ((formula.value || inputs.value) &&
      !window.confirm("Заменить текущую формулу и входы учебной формулой? Пока новый черновик не изменён, можно вернуть прежний.")) return;
  const before = {source:formula.value,inputs:inputs.value,key:el("builtin-example").value,revision,hash:location.hash};
  const active = new AbortController();
  const stale = () => localReplayRequest !== active || before.revision !== revision ||
    before.source !== formula.value || before.inputs !== inputs.value ||
    before.key !== el("builtin-example").value || before.hash !== location.hash || kirovMode;
  localReplayRequest = active;
  syncKirovLocalReplay();
  note.textContent = "Проверяем единую формулу без запуска…";
  const timeout = window.setTimeout(() => active.abort(), 9000);
  try {
    const response = await fetch("/api/authoring",{
      method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({action:"kirov_replay_workspace"}),
      credentials:"same-origin",redirect:"error",signal:active.signal
    });
    const data = await response.json();
    if (stale()) {
      note.textContent = "Редактор изменился. Загруженная формула не применена.";
      return;
    }
    if (!response.ok || !data || Object.keys(data).sort().join(",") !== "formula,hash,inputs" ||
        typeof data.formula !== "string" || !data.formula.startsWith("loom bundle 1;") || typeof data.inputs !== "string" ||
        !/^[0-9a-f]{64}$/.test(data.hash) || new Blob([data.formula]).size > 32*1024 ||
        new Blob([data.inputs]).size > 16*1024) throw new Error();
    setKirovLocalWorkspace(data.formula,data.inputs,"");
    localReplayUndo = {before,afterSource:formula.value,afterInputs:inputs.value};
    localStageContract = {source:formula.value,hash:data.hash};
    note.textContent = "Единая формула и учебные входы открыты. Формула не запускалась.";
  } catch {
    if (!stale()) note.textContent = "Не удалось открыть локальную формулу. Черновик не изменён.";
  } finally {
    window.clearTimeout(timeout);
    if (localReplayRequest === active) localReplayRequest = null;
    syncKirovLocalReplay();
  }
});

el("undo-kirov-local-replay").addEventListener("click", () => {
  syncKirovLocalReplay();
  if (!localReplayUndo) return;
  const before = localReplayUndo.before;
  localReplayUndo = null;
  setKirovLocalWorkspace(before.source,before.inputs,before.key);
  el("kirov-local-replay-status").textContent = "Прежняя формула и входы восстановлены. Запуска не было.";
});

const localStageFieldIDs = ["m2-url","m2-html","mir-url","mir-html","previous","no-previous","polygon","polygon-text"];
function localStageField(suffix) { return el("kirov-stage-" + suffix); }

function clearKirovLocalStage() {
  localStageRequest?.abort();
  localStageRequest = null;
  localStageContract = null;
  localStageUndo = null;
  localStageGeneration++;
  for (const id of localStageFieldIDs) {
    if (id === "no-previous") localStageField(id).checked = false;
    else localStageField(id).value = "";
  }
  el("kirov-local-stage").open = false;
  localStageField("status").textContent = "";
}

function syncKirovLocalStage() {
  if (localStageContract && (kirovMode || formula.value !== localStageContract.source ||
      el("builtin-example").value !== "")) clearKirovLocalStage();
  if (localStageUndo && localStageUndo.after !== inputs.value) localStageUndo = null;
  el("kirov-local-stage").hidden = !localStageContract;
  localStageField("apply").disabled = Boolean(localStageRequest);
  localStageField("undo").hidden = !localStageUndo;
  localStageField("undo").disabled = Boolean(localStageRequest);
  localStageField("previous").disabled = localStageField("no-previous").checked;
}

for (const id of localStageFieldIDs) {
  const field = localStageField(id);
  field.addEventListener(field.type === "file" || field.type === "checkbox" ? "change" : "input", () => {
    localStageGeneration++;
    localStageRequest?.abort();
    if (id === "no-previous" && field.checked) localStageField("previous").value = "";
    localStageField("status").textContent = "";
    syncKirovLocalStage();
  });
}

function setKirovLocalStageSample(value) {
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  clearReceiptInspection();
  clearErrorLocation();
  inputs.value = value;
}

localStageField("apply").addEventListener("click", async () => {
  syncKirovLocalStage();
  if (!localStageContract || localStageRequest) return;
  const status = localStageField("status");
  const before = {contract:localStageContract,inputs:inputs.value,revision,route:location.hash,generation:localStageGeneration};
  const controller = new AbortController();
  const stale = () => localStageRequest !== controller || localStageContract !== before.contract ||
    before.contract.source !== formula.value || before.inputs !== inputs.value ||
    before.revision !== revision || before.route !== location.hash ||
    before.generation !== localStageGeneration || kirovMode || el("builtin-example").value !== "";
  localStageRequest = controller;
  syncKirovLocalStage();
  status.textContent = "Проверяем локальные входы без запуска…";
  const timeout = window.setTimeout(() => controller.abort(),9000);
  const byteSize = (value) => new Blob([value]).size;
  const fromFile = async (file) => {
    if (!file || !file.size || file.size > 256*1024) throw new Error();
    return new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(await file.arrayBuffer());
  };
  try {
    const m2URL = localStageField("m2-url").value, mirURL = localStageField("mir-url").value;
    const previous = localStageField("previous").files[0], noPrevious = localStageField("no-previous").checked;
    const polygon = localStageField("polygon").files[0], polygonText = localStageField("polygon-text").value;
    if (!m2URL || !mirURL || byteSize(m2URL) > 2048 || byteSize(mirURL) > 2048 ||
        Boolean(previous) === noPrevious || Boolean(polygon) === Boolean(polygonText.trim()) ||
        byteSize(polygonText) > 256*1024) throw new Error();
    const [m2HTML,mirHTML,previousJSON,polygonJSON] = await Promise.all([
      fromFile(localStageField("m2-html").files[0]),
      fromFile(localStageField("mir-html").files[0]),
      noPrevious ? "[]" : fromFile(previous),
      polygon ? fromFile(polygon) : polygonText
    ]);
    if (stale()) return;
    const body = JSON.stringify({action:"kirov_replay_stage",formula:before.contract.source,expected_plan:before.contract.hash,
      m2_url:m2URL,m2_html:m2HTML,mir_url:mirURL,mir_html:mirHTML,previous_json:previousJSON,polygon_json:polygonJSON});
    if (byteSize(body) > 1024*1024) throw new Error();
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},body,
      credentials:"same-origin",redirect:"error",signal:controller.signal});
    const data = await response.json();
    if (stale()) return;
    if (!response.ok || !data || Object.keys(data).sort().join(",") !== "hash,inputs" ||
        data.hash !== before.contract.hash || typeof data.inputs !== "string" || byteSize(data.inputs) > 512*1024) throw new Error();
    setKirovLocalStageSample(data.inputs);
    localStageUndo = {before:before.inputs,after:inputs.value};
    status.textContent = "Входы подставлены. Формула не запускалась. Для проверки результата нажмите Preview.";
  } catch {
    if (!stale()) status.textContent = "Данные не подставлены. Проверьте оба адреса и HTML, предыдущие наблюдения, один источник границы и размеры. Черновик не изменён.";
  } finally {
    window.clearTimeout(timeout);
    if (localStageRequest === controller) {
      if (stale() && localStageContract === before.contract && localStageGeneration === before.generation &&
          !kirovMode && el("builtin-example").value === "" && formula.value === before.contract.source &&
          status.textContent === "Проверяем локальные входы без запуска…") {
        status.textContent = "Редактор изменился. Проверенные входы не подставлены.";
      }
      localStageRequest = null;
    }
    syncKirovLocalStage();
  }
});

localStageField("undo").addEventListener("click", () => {
  syncKirovLocalStage();
  if (!localStageUndo || localStageRequest) return;
  const before = localStageUndo.before;
  localStageUndo = null;
  setKirovLocalStageSample(before);
  localStageField("status").textContent = "Прежние входы восстановлены. Формула не запускалась.";
  syncKirovLocalStage();
});

function clearErrorLocation() {
  errorLocation = null;
  errorJump.hidden = true;
  for (const editor of [formula, inputs]) {
    editor.removeAttribute("aria-invalid");
    editor.removeAttribute("aria-errormessage");
  }
}

function showError(message, location = null) {
  clearErrorLocation();
  status.textContent = "";
  el("error").textContent = message;
  errorPanel.hidden = false;
  if (location?.editor !== "formula" && location?.editor !== "inputs") return;
  const editor = location.editor === "formula" ? formula : inputs;
  const start = location.start;
  const end = location.end;
  const precise = Number.isSafeInteger(start) && Number.isSafeInteger(end) && start >= 0 && end > start && end <= editor.value.length;
  errorLocation = {editor, source: editor.value, precise, start, end};
  editor.setAttribute("aria-invalid", "true");
  editor.setAttribute("aria-errormessage", "error");
  const label = editor === formula ? "formula" : "sample inputs";
  errorJump.textContent = precise ? "Select problem in " + label : "Go to " + label;
  errorJump.hidden = false;
}

errorJump.addEventListener("click", () => {
  const target = errorLocation;
  if (!target || target.editor.value !== target.source) return;
  target.editor.focus();
  if (target.precise) target.editor.setSelectionRange(target.start, target.end);
});

function code(text) {
  const node = document.createElement("code");
  node.textContent = text;
  return node;
}

function outputSourceLabel(ref) {
  if (typeof ref !== "string") return "source unavailable";
  return ref === "" ? "literal" : "$" + ref;
}

function bindingReference(ref) {
  if (typeof ref !== "string") return null;
  const parsed = /^(inputs|steps)\.([A-Za-z][A-Za-z0-9_-]{0,63})$/.exec(ref);
  return parsed ? {scope: parsed[1], name: parsed[2]} : null;
}

function bindingJump(ref, label, jump) {
  const button = document.createElement("button");
  button.className = "graph-reference";
  button.type = "button";
  button.setAttribute("aria-label", label);
  button.append(code("$" + ref));
  button.addEventListener("click", jump);
  return button;
}

function fillPorts(target, ports, sources) {
  const rows = Object.entries(ports).map(([name, kind]) => {
    const row = document.createElement("li");
    row.dataset.traceName = name;
    if (target.id === "graph-inputs") row.tabIndex = -1;
    const type = document.createElement("span");
    type.className = "kind";
    type.textContent = kind;
    row.append(code(name), type);
    if (sources) {
      const ref = sources[name];
      const link = bindingReference(ref);
      row.append(" ← ", link ? bindingJump(ref, "Go to " + (link.scope === "inputs" ? "input " : "step ") + link.name,
        () => focusGraphRow(link.scope === "inputs" ? "graph-inputs" : "graph-steps", link.name)) : code(outputSourceLabel(ref)));
    }
    return row;
  });
  if (rows.length === 0) {
    const row = document.createElement("li");
    row.className = "hint";
    row.textContent = "None";
    rows.push(row);
  }
  target.replaceChildren(...rows);
}

function iterateContext(targets, bindings) {
  const main = Array.isArray(targets) && targets.find(item => item?.role === "main");
  if (!Number.isSafeInteger(main?.iteration_limit) || main.iteration_limit < 1 ||
      typeof main.operation !== "string") return null;
  const state = Array.isArray(bindings) && bindings.find(port => port?.port === "state" && port.kind === "object");
  const ref = state && bindingReference(state.ref);
  const section = document.createElement("div");
  section.className = "hint iterate-context";
  const explain = (...parts) => {
    const line = document.createElement("p");
    line.append(...parts);
    section.append(line);
  };
  explain("Максимум раундов: ", code(String(main.iteration_limit)), ". Один раунд: ", code(main.operation), ".");
  explain("Первый раунд получает ", code("state: object"), ": ",
    ref ? code("$" + state.ref) : state && !state.ref ? "фиксированное состояние" : "источник не показан", ".");
  explain("Возвращённое ", code("state"), " передаётся в следующий раунд. ",
    code("done: true"), " останавливает цикл раньше лимита.");
  explain("Результат цикла: ", code("state: object, done: bool, iterations: int"),
    ". Если лимит исчерпан, а done ложно, завершение по условию не подтверждено.");
  return section;
}

function fillControlTargets(row, control, targets, bindings) {
  if (typeof control !== "string" || !control) return;
  const details = document.createElement("details");
  details.className = "plan-targets";
  const summary = document.createElement("summary");
  summary.textContent = control === "fold" || control === "scan" ? "Обработчик строки · " + control.toUpperCase() : "Possible targets · " + control;
  details.append(summary);
  const iteration = control === "iterate" && iterateContext(targets, bindings);
  if (iteration) {
    summary.textContent = "Как работает цикл · ITERATE";
    details.append(iteration);
  }
  const hint = document.createElement("p");
  hint.className = "hint";
  if (!Array.isArray(targets) || targets.length === 0) {
    hint.textContent = "Target details were omitted to keep the preview within its size limit.";
    details.append(hint);
  } else {
    hint.textContent = "Exact versions resolved by the compiler. This list does not show which targets ran.";
    details.append(hint);
    const list = document.createElement("ul");
    for (const item of targets) {
      if (!item || typeof item.role !== "string" || typeof item.operation !== "string") continue;
      const entry = document.createElement("li");
      entry.append(document.createTextNode(item.role + ": "), code(item.operation));
      list.append(entry);
    }
    details.append(list);
  }
  row.append(details);
}

function appendAssertExplanation(row, graph, step, jump) {
  if (step?.control !== "assert") return;
  const disclosure = document.createElement("details");
  disclosure.className = "plan-targets";
  const summary = document.createElement("summary");
  summary.textContent = "Что проверяет ASSERT";
  disclosure.append(summary);
  row.append(disclosure);
  disclosure.addEventListener("toggle", () => {
    if (!disclosure.open || disclosure.children.length !== 1) return;
    const say = (text) => {
      const p = document.createElement("p");
      p.className = "hint";
      p.textContent = text;
      disclosure.append(p);
    };
    say("ASSERT сначала проверяет логическое условие. Если оно ложно, формула завершается ошибкой; если истинно, вызывается указанная операция. Ниже связи из скомпилированной схемы, а не журнал запуска.");
    const bindings = graph.port_bindings?.[step.id];
    const when = Array.isArray(bindings) && bindings.find(port => port.port === "when" && port.kind === "bool");
    const target = graph.control_targets?.[step.id]?.find(item => item.role === "main");
    const nodes = graph.steps;
    if (!when || typeof target?.operation !== "string" || !Array.isArray(nodes) || nodes.length > 128) {
      say("Подробности связей недоступны в этой схеме.");
      return;
    }
    const nameRef = (ref, label) => bindingReference(ref)
      ? jump(ref, label) ?? code("$" + ref)
      : document.createTextNode("литерал (значение не показано)");
    const ports = document.createElement("dl");
    const whenLine = document.createDocumentFragment();
    whenLine.append("bool · ", nameRef(when.ref, "Условие ASSERT"));
    inspectorRow(ports, "Условие", whenLine);
    inspectorRow(ports, "Операция при истинном условии", code(target.operation));
    for (const port of bindings) {
      if (port.port === "when") continue;
      const source = document.createDocumentFragment();
      source.append(port.kind + " · ", nameRef(port.ref, "Аргумент ASSERT " + port.port));
      inspectorRow(ports, "Аргумент операции: " + port.port, source);
    }
    disclosure.append(ports);

    // Compiled dependencies include data references and explicit order edges.
    // Never walk runtime values or attempt to infer predicate semantics.
    const byID = new Map(nodes.map(node => [node.id, node]));
    const direct = new Set(step.dependencies ?? []);
    const seen = new Set([step.id]);
    const pending = [...direct];
    let incomplete = !Array.isArray(step.dependencies);
    while (pending.length) {
      const id = pending.pop();
      if (seen.has(id)) continue;
      const node = byID.get(id);
      if (!node || !Array.isArray(node.dependencies)) {
        incomplete = true;
        break;
      }
      seen.add(id);
      for (const dep of node.dependencies) if (!seen.has(dep)) pending.push(dep);
    }
    if (incomplete) {
      say("Полный список зависимостей недоступен в этой схеме.");
      return;
    }
    function dependencyList(label, matches) {
      const list = document.createElement("div");
      const ids = nodes.map(node => node.id).filter(matches);
      const title = document.createElement("strong");
      title.textContent = label + " (" + ids.length + ")";
      list.append(title);
      const links = document.createElement("div");
      links.className = "graph-prerequisites-list";
      for (const id of ids) links.append(nameRef("steps." + id, label));
      if (!ids.length) links.textContent = "Нет";
      list.append(links);
      disclosure.append(list);
    }
    dependencyList("Прямые зависимости", id => direct.has(id));
    dependencyList("Косвенные зависимости", id => id !== step.id && seen.has(id) && !direct.has(id));
    say("Списки показывают связи данных и порядок, а не доказывают эквивалентность другого источника.");
  });
}

function focusGraphRow(list, name) {
  const target = Array.from(el(list).children).find((row) => row.dataset.traceName === name);
  if (target) target.focus();
}

function graphPrerequisites({label, scope, names, list}) {
  const group = document.createElement("div");
  group.className = "graph-prerequisites";
  const title = document.createElement("span");
  title.textContent = label;
  group.append(title);
  const buttons = document.createElement("div");
  buttons.className = "graph-prerequisites-list";
  for (const name of names) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "graph-reference";
    button.append(code(scope + "." + name));
    button.setAttribute("aria-label", "Go to " + (scope === "inputs" ? "input " : "step ") + name);
    button.addEventListener("click", () => focusGraphRow(list, name));
    buttons.append(button);
  }
  group.append(buttons);
  return group;
}

function fillPortBindings(row, bindings, inspectorJump = null) {
  if (!Array.isArray(bindings) || bindings.length === 0) return;
  const details = document.createElement("details");
  details.className = "plan-targets port-bindings";
  const summary = document.createElement("summary");
  summary.textContent = "Port bindings";
  details.append(summary);
  const list = document.createElement("ul");
  for (const binding of bindings) {
    const entry = document.createElement("li");
    const type = document.createElement("span");
    type.className = "kind";
    type.textContent = binding.kind;
    entry.append(code(binding.port), type);
    const ref = bindingReference(binding.ref);
    if (ref) {
      const {scope,name} = ref;
      const button = inspectorJump ? inspectorJump(binding.ref, "Источник порта " + binding.port) :
        bindingJump(binding.ref, binding.port + " source: Go to " + (scope === "inputs" ? "input " : "step ") + name,
          () => focusGraphRow(scope === "inputs" ? "graph-inputs" : "graph-steps", name));
      entry.append(" from ", button ?? code(outputSourceLabel(binding.ref)));
    } else {
      const fixed = document.createElement("span");
      fixed.className = "kind";
      fixed.textContent = "Fixed literal";
      entry.append(fixed);
    }
    list.append(entry);
  }
  details.append(list);
  row.append(details);
}

function fillSteps(target, steps, controlTargets, portBindings) {
  const rows = steps.map((step) => {
    const row = document.createElement("li");
    row.dataset.traceName = step.id;
    row.tabIndex = -1;
    const heading = document.createElement("div");
    heading.className = "step-heading";
    heading.append(code(step.id));
    if (typeof step.output === "string" && step.output !== "") {
      const type = document.createElement("span");
      type.className = "kind";
      type.textContent = step.output;
      heading.append(type);
    }
    const operation = document.createElement("div");
    operation.className = "operation";
    operation.append(code(step.operation));
    row.append(heading, operation);
    if (step.direct_inputs.length) {
      row.append(graphPrerequisites({label: "Reads formula inputs", scope: "inputs",
        names: step.direct_inputs, list: "graph-inputs"}));
    }
    if (step.dependencies.length) {
      row.append(graphPrerequisites({label: "Requires earlier steps", scope: "steps",
        names: step.dependencies, list: "graph-steps"}));
    } else {
      const none = document.createElement("p");
      none.className = "dependencies";
      none.textContent = "No earlier steps required.";
      row.append(none);
    }
    fillControlTargets(row, step.control, controlTargets?.[step.id], portBindings?.[step.id]);
    fillPortBindings(row, portBindings?.[step.id]);
    return row;
  });
  if (rows.length === 0) {
    const row = document.createElement("li");
    row.className = "hint";
    row.textContent = "No steps";
    rows.push(row);
  }
  target.replaceChildren(...rows);
}

function setupTrace(graph) {
  clearInspectorRunContext();
  traceGraph = graph;
  traceOutputCompletion = null;
  el("output-trace-status").textContent = "";
  const select = el("output-trace");
  select.replaceChildren();
  addOption(select, "", "All dependencies");
  for (const [name, kind] of Object.entries(graph.outputs)) {
    addOption(select, name, name + " (" + kind + ")");
  }
}

function markTrace(list, selected, badge) {
  for (const row of el(list).children) {
    const hit = selected.has(row.dataset.traceName);
    row.classList.toggle("trace-selected", hit);
    row.querySelector(".trace-badge")?.remove();
    if (hit) {
      const tag = document.createElement("span");
      tag.className = "trace-badge";
      tag.textContent = badge;
      row.append(tag);
    }
  }
}

// A completed graph step is one observation. Never derive child execution
// or the particular branch/value from the static declaration.
function selectedOutputCompletion(graph,selected,completion) {
  if (!completion || completion.graph !== graph || completion.revision !== revision ||
      !STARTER_ID.test(selected) || !Object.hasOwn(graph.outputs,selected)) return null;
  const ref = graph.output_refs?.[selected];
  const direct = bindingReference(ref);
  if (!direct || direct.scope !== "steps" || ref !== "steps." + direct.name) return null;
  const step = graph.steps.find(row => row.id === direct.name);
  if (!step || step.output !== graph.outputs[selected] || completion.kinds.get(step.id) !== step.output ||
      !STARTER_KINDS.includes(step.output)) return null;
  return step;
}

window.addEventListener("hashchange", () => {
  clearInspectorRunContext();
  traceOutputCompletion = null;
  el("output-trace-status").querySelector("[data-output-completion]")?.remove();
});

el("output-trace").addEventListener("change", (event) => {
  const selected = event.currentTarget.value;
  const neededInputs = new Set();
  const neededSteps = new Set();
  const graph = traceGraph;
  const summary = el("output-trace-status");
  summary.textContent = "";
  if (graph && selected && Object.hasOwn(graph.output_refs, selected)) {
    const ref = graph.output_refs[selected];
    if (ref.startsWith("inputs.")) neededInputs.add(ref.slice(7));
    if (ref.startsWith("steps.")) {
      const index = new Map(graph.steps.map((step) => [step.id, step]));
      const stack = [ref.slice(6)];
      while (stack.length) {
        const id = stack.pop();
        if (neededSteps.has(id)) continue;
        const step = index.get(id);
        if (!step) continue;
        neededSteps.add(id);
        for (const input of step.direct_inputs ?? []) neededInputs.add(input);
        for (const prerequisite of step.dependencies) stack.push(prerequisite);
      }
    }
    summary.textContent = ref === "" ? selected + " is a literal; it has no input or step dependencies."
      : selected + " uses " + ref + " · " + neededInputs.size + " input(s), " + neededSteps.size + " required step(s).";
    const completion = traceOutputCompletion;
    const producer = selectedOutputCompletion(graph,selected,completion);
    if (producer) {
      const evidence = document.createElement("span");
      evidence.dataset.outputCompletion = "";
      const link = bindingJump(ref,"Перейти к завершённому шагу " + producer.id,() => {
        if (traceGraph === graph && traceOutputCompletion === completion &&
            el("output-trace").value === selected && selectedOutputCompletion(graph,selected,completion)) {
          focusGraphRow("graph-steps",producer.id);
        }
      });
      const nested = producer.control || producer.implementation === "formula" || producer.implementation === "control";
      evidence.append(" · В этом запуске отмечено завершение шага ",link,
        nested ? ". Отметка относится только к внешнему шагу. Внутренние шаги и выбор ветви не подтверждены." : ".");
      summary.append(evidence);
    }
  }
  markTrace("graph-inputs", neededInputs, "In output trace");
  markTrace("graph-steps", neededSteps, "In output trace");
  markTrace("graph-outputs", new Set(selected ? [selected] : []), "Selected output");
});

function clearRecordPreview() {
  el("record-preview").hidden = true;
  el("record-preview-tables").replaceChildren();
}

function renderRecordTimeline(entry) {
  if (entry.timeline !== true || typeof BigInt !== "function") return null;
  const from = entry.columns.indexOf("start");
  const to = entry.columns.indexOf("end");
  if (from < 0 || to < 0) return null;
  const intervals = [];
  let low, high;
  for (const row of entry.rows) {
    const startText = row[from];
    const endText = row[to];
    if (!isSampleInt64(startText) || !isSampleInt64(endText)) return null;
    const start = BigInt(startText);
    const end = BigInt(endText);
    if (end <= start) return null;
    if (low === undefined || start < low) low = start;
    if (high === undefined || end > high) high = end;
    intervals.push({start, end, startText, endText});
  }
  const details = document.createElement("details");
  details.className = "record-timeline";
  const summary = document.createElement("summary");
  summary.textContent = "Timeline for " + entry.output;
  const guide = document.createElement("p");
  guide.className = "hint";
  guide.textContent = "Relative positions in original row order. Times and durations below are exact, in the same units as the input. Very short intervals may appear as markers.";
  const extent = document.createElement("p");
  extent.className = "hint";
  extent.append(document.createTextNode("Extent: "), code(low.toString()), document.createTextNode(" to "),
    code(high.toString()));
  const list = document.createElement("ol");
  const svgNS = "http://www.w3.org/2000/svg";
  const scale = BigInt("10000");
  const markerThreshold = BigInt("4");
  const span = high - low;
  for (const {start, end, startText, endText} of intervals) {
    const item = document.createElement("li");
    const text = document.createElement("p");
    text.append(document.createTextNode("Start "), code(startText), document.createTextNode(" · End "),
      code(endText), document.createTextNode(" · Duration "), code((end - start).toString()));
    const bar = document.createElementNS(svgNS, "svg");
    bar.setAttribute("viewBox", "0 0 10000 16");
    bar.setAttribute("preserveAspectRatio", "none");
    bar.setAttribute("aria-hidden", "true");
    bar.setAttribute("focusable", "false");
    const track = document.createElementNS(svgNS, "rect");
    track.setAttribute("class", "timeline-track");
    track.setAttribute("width", "10000");
    track.setAttribute("height", "16");
    bar.append(track);
    const x = (start - low) * scale / span;
    const endX = (end - low) * scale / span;
    const width = endX - x;
    if (width < markerThreshold) {
      const marker = document.createElementNS(svgNS, "line");
      marker.setAttribute("class", "timeline-marker");
      marker.setAttribute("x1", x.toString());
      marker.setAttribute("x2", x.toString());
      marker.setAttribute("y1", "2");
      marker.setAttribute("y2", "14");
      marker.setAttribute("vector-effect", "non-scaling-stroke");
      bar.append(marker);
    } else {
      const interval = document.createElementNS(svgNS, "rect");
      interval.setAttribute("class", "timeline-span");
      interval.setAttribute("x", x.toString());
      interval.setAttribute("y", "3");
      interval.setAttribute("width", width.toString());
      interval.setAttribute("height", "10");
      bar.append(interval);
    }
    item.append(text, bar);
    list.append(item);
  }
  details.append(summary, guide, extent, list);
  return details;
}

function declaredFieldTable(text) {
  try {
    const data = JSON.parse(text);
    const exact = (value, keys) => value !== null && typeof value === "object" &&
      !Array.isArray(value) && Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key));
    if (!exact(data, ["changes"]) || !Array.isArray(data.changes) ||
        data.changes.length < 1 || data.changes.length > 256) return null;
    const kinds = new Set(["array", "bool", "int64", "money", "null", "object", "records", "string"]);
    const labels = new Map([["added", "Добавлено"], ["removed", "Удалено"], ["changed", "Изменено"]]);
    const side = (value) => {
      if (value === null) return "Нет объявления";
      if (!exact(value, ["kind", "required"]) || !kinds.has(value.kind) || typeof value.required !== "boolean") throw new Error();
      return value.kind + (value.required ? " · обязательное" : " · необязательное");
    };
    const names = new Set();
    const rows = data.changes.map((row) => {
      if (!exact(row, ["field", "change", "before", "after"]) || typeof row.field !== "string" ||
          !row.field || new Blob([row.field]).size > 256 || names.has(row.field) || !labels.has(row.change) ||
          (row.before === null) !== (row.change === "added") ||
          (row.after === null) !== (row.change === "removed")) throw new Error();
      names.add(row.field);
      return [row.field, labels.get(row.change), side(row.before), side(row.after)];
    });
    let output = "Структурные изменения полей (не оценка совместимости)";
    if (rows.length > 20) output += " · первые 20 из " + rows.length;
    return [{output, columns: ["Поле", "Изменение", "До", "После"], rows: rows.slice(0, 20)}];
  } catch {
    return null;
  }
}

function renderRecordPreview(tables) {
  clearRecordPreview();
  if (!Array.isArray(tables)) return;
  const regions = [];
  for (const entry of tables.slice(0, 4)) {
    if (!entry || typeof entry.output !== "string" ||
        !Array.isArray(entry.columns) || entry.columns.length < 1 || entry.columns.length > 12 ||
        !entry.columns.every((text) => typeof text === "string") ||
        !Array.isArray(entry.rows) || entry.rows.length < 1 || entry.rows.length > 20 ||
        !entry.rows.every((row) => Array.isArray(row) && row.length === entry.columns.length &&
          row.every((text) => typeof text === "string"))) continue;
    const region = document.createElement("div");
    region.className = "record-table-region";
    region.tabIndex = 0;
    region.setAttribute("role", "region");
    region.setAttribute("aria-label", "Record output " + entry.output);
    const table = document.createElement("table");
    const caption = document.createElement("caption");
    caption.textContent = entry.output;
    const head = document.createElement("thead");
    const headers = document.createElement("tr");
    for (const column of entry.columns) {
      const th = document.createElement("th");
      th.scope = "col";
      th.textContent = column;
      headers.append(th);
    }
    head.append(headers);
    const body = document.createElement("tbody");
    for (const cells of entry.rows) {
      const row = document.createElement("tr");
      for (const text of cells) {
        const cell = document.createElement("td");
        cell.textContent = text;
        row.append(cell);
      }
      body.append(row);
    }
    table.append(caption, head, body);
    region.append(table);
    regions.push(region);
    const timeline = renderRecordTimeline(entry);
    if (timeline !== null) regions.push(timeline);
  }
  el("record-preview-tables").replaceChildren(...regions);
  el("record-preview").hidden = regions.length === 0;
}

function clearPreviewCompletion() {
  clearInspectorRunContext();
  traceOutputCompletion = null;
  const completion = el("preview-completion");
  completion.hidden = true;
  completion.open = false;
  el("preview-completion-status").textContent = "";
  el("preview-completion-steps").replaceChildren();
}

function clearPreviewIF() {
  const panel = el("preview-if-branches");
  panel.hidden = true;
  panel.open = false;
  el("preview-if-status").textContent = "";
  el("preview-if-list").replaceChildren();
}

function renderPreviewIF(data) {
  const panel = el("preview-if-branches"), status = el("preview-if-status");
  const rows = data.if_branches, branches = data.graph.steps.filter(step => step.control === "if");
  panel.hidden = false;
  panel.open = true;
  if (!Array.isArray(rows) || rows.length > 64 || rows.length !== branches.length ||
      !rows.every((row,i) => row && Object.keys(row).length === 3 && row.id === branches[i].id &&
        (row.arm === "then" || row.arm === "else") &&
        data.graph.control_targets?.[row.id]?.some(t => t.role === (row.arm === "then" ? "main" : "else") &&
          t.operation === row.operation))) {
    status.textContent = data.if_branches_status === "response_limit" ? "Отчёт о ветвях не поместился в ответ." :
      "Отчёт о выполненных ветвях недоступен.";
    return;
  }
  status.textContent = rows.length === 0 ? "В формуле нет IF." : "Только ветви, успешно выполненные в этом запуске.";
  for (const row of rows) {
    const item = document.createElement("li");
    item.append(code(row.id), " · ", code(row.arm.toUpperCase()), " · ", code(row.operation));
    el("preview-if-list").append(item);
  }
}

function cancelLocalAppExportRequest() {
  localAppExportRequest?.abort();
  localAppExportRequest = null;
  localAppStatus.textContent = "";
}

function clearLocalAppExport() {
  cancelLocalAppExportRequest();
  localAppExport = null;
  localAppPanel.hidden = true;
  localAppPanel.open = false;
  el("studio-local-app-bundle").hidden = true;
  localAppOutput.replaceChildren();
  localAppButton.disabled = true;
  el("studio-local-app-plan").textContent = "";
}

function inspectLocalAppExport(data) {
  const bundle = data.bundle === true;
  const source = formula.value;
  if (kirovMode || !isReceiptPin(data.hash) ||
      (bundle && !/^[ \t\r\n]*(?:#[^\n]*\n[ \t\r\n]*)*loom(?:[ \t\r\n]|#[^\n]*\n)+bundle(?=[ \t\r\n;#])/.test(source)) ||
      !data.graph.steps.every(step => step?.effect === "pure" && (bundle || step.implementation !== "formula"))) return;
  const outputs = Object.entries(data.graph.outputs).filter(([id])=>STARTER_ID.test(id));
  if (!outputs.length) return;
  localAppExport = {source,bundle,hash:data.hash,outputs:new Set(outputs.map(([id])=>id)),revision};
  localAppOutput.replaceChildren();
  addOption(localAppOutput,"","Выберите выход");
  for (const [id,kind] of outputs) addOption(localAppOutput,id,id+" · "+kind);
  el("studio-local-app-plan").textContent = data.hash;
  el("studio-local-app-bundle").hidden = !bundle;
  localAppPanel.hidden = false;
}

localAppOutput.addEventListener("change", () => {
  cancelLocalAppExportRequest();
  localAppButton.disabled = !localAppExport?.outputs.has(localAppOutput.value);
});

window.addEventListener("hashchange", () => {
  if (localAppExportRequest) {
    cancelLocalAppExportRequest();
    localAppButton.disabled = !localAppExport?.outputs.has(localAppOutput.value);
  }
});

localAppButton.addEventListener("click", async () => {
  const review = localAppExport, output = localAppOutput.value, route = location.hash;
  if (kirovMode || localAppExportRequest || !review?.outputs.has(output) ||
      review.revision !== revision || review.source !== formula.value) return;
  const body = JSON.stringify({action:review.bundle ? "export_local_bundle_app" : "export_local_app",
    formula:review.source,expected_plan:review.hash,output});
  if (new Blob([body]).size > REQUEST_LIMIT) {
    localAppStatus.textContent = "Исходник не помещается в запрос. Файл не скачан.";
    return;
  }
  const current = new AbortController();
  localAppExportRequest = current;
  localAppButton.disabled = true;
  localAppStatus.textContent = "Проверяем манифест без запуска…";
  const stale = () => current !== localAppExportRequest || review !== localAppExport ||
    revision !== review.revision || formula.value !== review.source || localAppOutput.value !== output ||
    location.hash !== route;
  const timeout = window.setTimeout(() => current.abort(),PREVIEW_WAIT_MS);
  try {
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      body,credentials:"same-origin",redirect:"error",signal:current.signal});
    if (stale()) return;
    if (!response.ok) {
      localAppStatus.textContent = "Не удалось сверить план и выход. Файл не скачан.";
      return;
    }
    const data = await response.json();
    if (stale() || current.signal.aborted) return;
    if (!data || Object.keys(data).sort().join(",") !== "hash,manifest,output" ||
        data.hash !== review.hash || data.output !== output || typeof data.manifest !== "string" ||
        new Blob([data.manifest]).size > REQUEST_LIMIT) throw new Error("Invalid local manifest");
    const manifest = JSON.parse(data.manifest);
    const entry = "local.workspace_entry@1.0.0", method = manifest?.routes?.[0];
    if (manifest?.schema !== 1 || !Array.isArray(manifest.routes) || manifest.routes.length !== 1 ||
        method?.method !== "POST" || method.path !== "/api/run" || method.use !== entry ||
        method.output !== output || method.format !== "json" ||
        !manifest.operations || Object.keys(manifest.operations).join(",") !== entry) throw new Error("Invalid local route");
    if (review.bundle) {
      const operation = manifest.operations[entry];
      const records = (value) => value !== null && typeof value === "object" && !Array.isArray(value);
      if (!galleryFields(manifest,"name,operations,routes,schema") || manifest.name !== "workspace-app" ||
          !galleryFields(method,"format,method,output,path,use") || !galleryFields(operation,"definitions,entry,schema") ||
          operation.schema !== 1 || !records(operation.entry) || !records(operation.definitions) ||
          !Object.keys(operation.definitions).length || !Object.values(operation.definitions).every(records)) {
        throw new Error("Invalid local bundle route");
      }
    }
    downloadBinaryPreview(data.manifest,"application/octet-stream","atomloom-local-api.json");
    localAppStatus.textContent = "Манифест передан браузеру. Сервер не запущен.";
  } catch {
    if (!stale()) localAppStatus.textContent = "Не удалось получить манифест. Файл не скачан.";
  } finally {
    window.clearTimeout(timeout);
    if (current === localAppExportRequest) {
      localAppExportRequest = null;
      localAppButton.disabled = !review.outputs.has(localAppOutput.value);
    }
  }
});

// A detached output draft is an authoring receipt, not an editor mutation.
const outputDraftEl = name => el("studio-output-draft-" + name);
const outputDraftPanel = outputDraftEl("panel"), outputDraftOutput = outputDraftEl("output");
const outputDraftName = outputDraftEl("name"), outputDraftBuild = outputDraftEl("build");
const outputDraftStatus = outputDraftEl("status"), outputDraftResult = outputDraftEl("result");
const outputDraftText = outputDraftEl("text"), outputDraftSave = outputDraftEl("download");
const outputDraftReplyFields = "draft_plan_sha256,formula,output,removed_inputs,removed_steps,retained_inputs,retained_steps,source_plan_sha256,source_sha256";
let outputDraftReview = null, outputDraftPending = null, outputDraftArtifact = null;

function currentOutputDraft(review) {
  return !kirovMode && review && review === outputDraftReview && review.source === formula.value &&
    review.revision === revision && review.route === location.hash;
}

function selectedOutputDraft(review) {
  return currentOutputDraft(review) && outputDraftPanel.open && review.outputs.has(outputDraftOutput.value) &&
    outputDraftName.value.length <= 64 && STARTER_ID.test(outputDraftName.value) &&
    !/[\r\n]/.test(outputDraftName.value);
}

function syncOutputDraft() {
  outputDraftBuild.disabled = !selectedOutputDraft(outputDraftReview) || Boolean(outputDraftPending);
}

function clearOutputDraftReceipt() {
  outputDraftPending?.abort();
  outputDraftPending = null;
  outputDraftArtifact = null;
  outputDraftResult.hidden = true;
  outputDraftSave.disabled = true;
  outputDraftText.textContent = "";
  outputDraftEl("counts").textContent = "";
  outputDraftEl("plan").textContent = "";
  outputDraftStatus.textContent = "";
  outputDraftPanel.removeAttribute("aria-busy");
  syncOutputDraft();
}

function clearOutputDraft() {
  outputDraftReview = null;
  outputDraftPanel.open = false;
  outputDraftPanel.hidden = true;
  outputDraftOutput.replaceChildren();
  outputDraftName.value = "";
  clearOutputDraftReceipt();
}

async function inspectOutputDraft(data) {
  const source = formula.value;
  if (kirovMode || data.bundle === true || !isReceiptPin(data.hash) ||
      !/^[ \t\r\n]*(?:#[^\n]*\n[ \t\r\n]*)*loom(?=[ \t\r\n#])/.test(source) ||
      !source.isWellFormed() || new Blob([source]).size > FORMULA_LIMIT ||
      !data.graph.steps.length || data.graph.steps.length > 128 ||
      !data.graph.steps.every(step => typeof step?.id === "string" && STARTER_ID.test(step.id) &&
        step.effect === "pure" && step.implementation !== "formula")) return;
  const stepRefs = new Set(data.graph.steps.map(step => "steps." + step.id));
  const outputs = new Map(Object.entries(data.graph.outputs).filter(([id]) =>
    STARTER_ID.test(id) && stepRefs.has(data.graph.output_refs[id])));
  if (!outputs.size) return;
  const review = {source,plan:data.hash,sourcePin:null,outputs,revision,route:location.hash,
    steps:data.graph.steps.length,inputs:Object.keys(data.graph.inputs).length};
  outputDraftReview = review;
  try {
    const digest = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(source));
    if (!currentOutputDraft(review)) return;
    review.sourcePin = Array.from(new Uint8Array(digest),b => b.toString(16).padStart(2,"0")).join("");
    outputDraftOutput.replaceChildren();
    addOption(outputDraftOutput,"","Выберите выход");
    for (const [id,kind] of outputs) addOption(outputDraftOutput,id,id + " · " + kind);
    outputDraftPanel.hidden = false;
    syncOutputDraft();
  } catch {
    if (currentOutputDraft(review)) clearOutputDraft();
  }
}

outputDraftOutput.addEventListener("change",clearOutputDraftReceipt);
outputDraftName.addEventListener("input",clearOutputDraftReceipt);
outputDraftName.addEventListener("keydown",event => {
  if (event.key === "Enter") event.preventDefault();
});
new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null)) clearOutputDraftReceipt();
  else syncOutputDraft();
}).observe(outputDraftPanel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
window.addEventListener("hashchange",clearOutputDraft);
importer.addEventListener("change",clearOutputDraft);
el("builtin-example").addEventListener("change",clearOutputDraft);

outputDraftBuild.addEventListener("click", async () => {
  const review = outputDraftReview, output = outputDraftOutput.value, name = outputDraftName.value;
  if (!selectedOutputDraft(review) || !review.sourcePin || outputDraftPending) return;
  clearOutputDraftReceipt();
  const body = JSON.stringify({action:"derive_output_draft",formula:review.source,
    expected_source:review.sourcePin,expected_plan:review.plan,output,name});
  if (new Blob([body]).size > REQUEST_LIMIT) {
    outputDraftStatus.textContent = "Исходник не помещается в запрос. Черновик не создан.";
    return;
  }
  const request = new AbortController();
  outputDraftPending = request;
  outputDraftPanel.setAttribute("aria-busy","true");
  outputDraftStatus.textContent = "Собираем черновик без запуска…";
  syncOutputDraft();
  const timeout = window.setTimeout(() => request.abort(),PREVIEW_WAIT_MS);
  const active = () => request === outputDraftPending && selectedOutputDraft(review) &&
    outputDraftOutput.value === output && outputDraftName.value === name;
  try {
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      body,credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:request.signal});
    if (!active() || request.signal.aborted) return;
    if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
    const raw = await response.text();
    if (!active() || request.signal.aborted) return;
    if (new Blob([raw]).size > REQUEST_LIMIT) throw new Error();
    const reply = JSON.parse(raw);
    if (!galleryFields(reply,outputDraftReplyFields) || reply.source_plan_sha256 !== review.plan ||
        reply.source_sha256 !== review.sourcePin || reply.output !== output || !isReceiptPin(reply.draft_plan_sha256) ||
        typeof reply.formula !== "string" || !reply.formula.startsWith("loom 1;\nformula " + name + ";\n") ||
        !reply.formula.isWellFormed() || new Blob([reply.formula]).size > FORMULA_LIMIT ||
        ![reply.retained_steps,reply.removed_steps,reply.retained_inputs,reply.removed_inputs].every(n =>
          Number.isSafeInteger(n) && n >= 0) || reply.retained_steps < 1 ||
        reply.retained_steps + reply.removed_steps !== review.steps ||
        reply.retained_inputs + reply.removed_inputs !== review.inputs) throw new Error();
    outputDraftText.textContent = reply.formula;
    outputDraftEl("counts").textContent = "Шаги: сохранено " + reply.retained_steps + ", исключено " + reply.removed_steps +
      ". Входы: сохранено " + reply.retained_inputs + ", исключено " + reply.removed_inputs + ".";
    outputDraftEl("plan").textContent = reply.draft_plan_sha256;
    outputDraftArtifact = {review,output,name,source:reply.formula};
    outputDraftResult.hidden = false;
    outputDraftSave.disabled = false;
    outputDraftStatus.textContent = "Черновик скомпилирован. Исходник не изменён, файл ещё не скачан.";
  } catch {
    if (active()) outputDraftStatus.textContent = "Не удалось проверить исходник, выход или новое имя. Черновик не создан.";
  } finally {
    window.clearTimeout(timeout);
    if (request === outputDraftPending) {
      outputDraftPending = null;
      outputDraftPanel.removeAttribute("aria-busy");
      syncOutputDraft();
    }
  }
});

outputDraftSave.addEventListener("click", () => {
  const draft = outputDraftArtifact;
  if (!draft || outputDraftResult.hidden || outputDraftSave.disabled || !selectedOutputDraft(draft.review) ||
      draft.output !== outputDraftOutput.value || draft.name !== outputDraftName.value) return;
  downloadBinaryPreview(draft.source,"application/octet-stream","atomloom-output-draft.loom");
});

function clearChartLayout(hidePicker = false) {
  chartLayoutStatus.textContent = "";
  el("studio-chart-layout-result").hidden = true;
  el("studio-chart-layout-title").textContent = "";
  el("studio-chart-layout-rows").replaceChildren();
  const canvas = el("studio-chart-layout-canvas");
  canvas.width = canvas.height = 1;
  if (!hidePicker) return;
  chartLayoutContract = null;
  chartLayoutPanel.hidden = true;
  chartLayoutOutput.replaceChildren();
  chartLayoutButton.disabled = true;
}

function showChartLayoutPicker(contract, selected = null) {
  if (kirovMode || localDocumentStaged || contract.source !== formula.value) return;
  chartLayoutContract = contract;
  chartLayoutOutput.replaceChildren();
  addOption(chartLayoutOutput,"","Выберите выход");
  for (const id of contract.outputs) addOption(chartLayoutOutput,id,id);
  chartLayoutOutput.value = selected ?? (contract.outputs.length === 1 ? contract.outputs[0] : "");
  chartLayoutButton.disabled = !chartLayoutOutput.value;
  chartLayoutPanel.hidden = false;
}

function inspectChartLayoutPicker(data) {
  if (data.bundle === true || !/^[0-9a-f]{64}$/.test(data.hash) ||
      !data.graph.steps.every(step => step?.effect === "pure" && step.implementation !== "formula")) return;
  const byId = new Map(data.graph.steps.map(step => [step.id,step]));
  const outputs = Object.entries(data.graph.outputs).filter(([id,kind]) => {
    if (kind !== "object" || !STARTER_ID.test(id)) return false;
    const from = bindingReference(data.graph.output_refs[id]);
    const step = from?.scope === "steps" ? byId.get(from.name) : null;
    return step?.operation === "chart.bar_layout_int@1.0.0" && step.implementation === "native" && !step.control;
  }).map(([id])=>id);
  if (outputs.length) showChartLayoutPicker({source:formula.value,hash:data.hash,outputs});
}

chartLayoutOutput.addEventListener("change", () => {
  const selected = chartLayoutOutput.value, contract = chartLayoutContract;
  if (!contract || contract.source !== formula.value) return;
  if (controller !== null) {
    cancelCurrent("Запрос отменён: выбран другой выход диаграммы.");
    showChartLayoutPicker(contract,selected);
  } else {
    clearChartLayout();
    chartLayoutButton.disabled = !contract.outputs.includes(selected);
  }
});

function renderChartLayout(data) {
  const keys = (item, expected) => item && typeof item === "object" && !Array.isArray(item) &&
    Object.keys(item).sort().join(",") === expected;
  const integer = (n, low, high) => Number.isSafeInteger(n) && n >= low && n <= high;
  const text = (s, codepoints, bytes) => typeof s === "string" && s.trim() !== "" &&
    s.length <= 2*codepoints && [...s].length <= codepoints && new Blob([s]).size <= bytes &&
    !/[\p{Cc}\p{Bidi_Control}]/u.test(s);
  const exactDecimal = (s, sign) => {
    if (typeof s !== "string" || !/^(0|[1-9][0-9]{0,18}|-[1-9][0-9]{0,18})$/.test(s)) return false;
    if (s === "0") return sign === "zero";
    const negative = s[0] === "-", magnitude = negative ? s.slice(1) : s;
    return sign === (negative ? "negative" : "positive") && (magnitude.length < 19 ||
      magnitude <= (negative ? "9223372036854775808" : "9223372036854775807"));
  };
  const chart = data?.chart_layout;
  if (!keys(data,"chart_layout") || !keys(chart,"axis_x,height,rows,title,width") ||
      !integer(chart.width,480,1600) || !integer(chart.height,120,2048) ||
      !integer(chart.axis_x,216,chart.width-160) || !text(chart.title,64,192) ||
      !Array.isArray(chart.rows) || chart.rows.length < 1 || chart.rows.length > 64) throw new Error("Invalid chart layout");
  const band = Math.floor((chart.height-70)/chart.rows.length);
  if (band < 18 || !chart.rows.every((row,i) =>
      keys(row,"decimal_value,label,sign,width,x,y") && text(row.label,24,96) &&
      exactDecimal(row.decimal_value,row.sign) &&
      integer(row.x,216,chart.width-160) && integer(row.width,0,chart.width-160-row.x) &&
      row.y === 40+i*band+Math.floor(band/2) && row.y+12 <= chart.height-24 &&
      (row.sign === "negative" ? row.x+row.width === chart.axis_x :
        row.x === chart.axis_x && (row.sign !== "zero" || row.width === 0)))) throw new Error("Invalid chart rows");

  const canvas = el("studio-chart-layout-canvas");
  canvas.width = chart.width;
  canvas.height = chart.height;
  const ctx = canvas.getContext("2d");
  // Canvas is supplementary; the exact, accessible table works even
  // if the browser does not support a drawing context.
  canvas.hidden = !ctx;
  if (ctx) {
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0,0,chart.width,chart.height);
    ctx.fillStyle = "#172334";
    ctx.font = "18px sans-serif";
    ctx.fillText(chart.title,12,28,chart.width-24);
    ctx.fillStyle = "#53657a";
    ctx.fillRect(chart.axis_x,46,1,chart.height-70);
    ctx.font = "13px sans-serif";
    for (const row of chart.rows) {
      ctx.fillStyle = row.sign === "negative" ? "#a7482b" : "#2165a3";
      ctx.fillRect(row.x,row.y,row.width,12);
      ctx.fillStyle = "#172334";
      ctx.fillText(row.label,12,row.y+10,194);
      ctx.fillText(row.decimal_value,chart.width-148,row.y+10,136);
    }
  }
  el("studio-chart-layout-title").textContent = chart.title;
  const body = el("studio-chart-layout-rows");
  for (const row of chart.rows) {
    const tr = document.createElement("tr"), th = document.createElement("th"), td = document.createElement("td");
    th.scope = "row";
    th.textContent = row.label;
    td.textContent = row.decimal_value;
    tr.append(th,td);
    body.append(tr);
  }
  el("studio-chart-layout-result").hidden = false;
  chartLayoutStatus.textContent = "Диаграмма построена по одному запуску формулы.";
}

const showRootStepJSON = stepJSONView(el("studio-step-detail-json-view"),
  el("studio-step-detail-args"),el("studio-step-detail-result"));

function clearStepDetail(hidePicker = false) {
  stepDetailStatus.textContent = "";
  el("studio-step-detail-values").hidden = true;
  showRootStepJSON();
  if (!hidePicker) return;
  stepDetailContract = null;
  stepDetailPanel.hidden = true;
  stepDetailSelect.replaceChildren();
  stepDetailButton.disabled = true;
}

function showStepDetailPicker(contract, selected = "") {
  if (kirovMode || localDocumentStaged || contract.source !== formula.value) return;
  stepDetailContract = contract;
  stepDetailSelect.replaceChildren();
  addOption(stepDetailSelect,"","Выберите шаг");
  for (const id of contract.ids) addOption(stepDetailSelect,id,id);
  stepDetailSelect.value = selected;
  stepDetailButton.disabled = !selected;
  stepDetailPanel.hidden = false;
}

async function inspectStepDetailPicker(data, source, inspectedRevision) {
  const bundle = data.bundle === true;
  const steps = data.graph.steps;
  const native = step => step.implementation === "native" || step.implementation === "domain";
  if ((data.bundle !== undefined && data.bundle !== false && !bundle) ||
      !/^[0-9a-f]{64}$/.test(data.hash) || !steps.length || steps.length > 64 ||
      !steps.every(step => typeof step?.id === "string" && STARTER_ID.test(step.id) && step.effect === "pure" &&
        !step.control && (native(step) || (bundle && step.implementation === "formula")))) return;
  if (new Set(steps.map(step => step.id)).size !== steps.length) return;
  const ids = steps.filter(native).map(step => step.id);
  if (!ids.length) return;
  let bundleHash = "";
  if (bundle) {
    // Inspect has already compiled the entry. Only the authored text profile
    // participates; a portable JSON bundle is not authorized in this mode.
    if (!/^[ \t\r\n]*(?:#[^\n]*\n[ \t\r\n]*)*loom(?=[ \t\r\n])/.test(source) || !globalThis.crypto?.subtle) return;
    try {
      const bytes = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(source));
      bundleHash = Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2,"0")).join("");
    } catch { return; }
  }
  if (inspectedRevision === revision) showStepDetailPicker({source,hash:data.hash,ids,bundleHash});
}

stepDetailSelect.addEventListener("change", () => {
  const selection = stepDetailSelect.value, contract = stepDetailContract;
  if (!contract || contract.source !== formula.value) return;
  if (controller !== null) {
    cancelCurrent("Запрос отменён: выбран другой шаг.");
    showStepDetailPicker(contract,selection);
  } else {
    clearStepDetail();
    stepDetailButton.disabled = !selection;
  }
});

function renderStepDetail(data, id) {
  const detail = data?.step_detail;
  if (!detail || Object.keys(data).length !== 1 || Object.keys(detail).length !== 3 ||
      detail.id !== id) throw new Error("Unexpected Studio step details");
  const describe = (field) => {
    if (!field || typeof field !== "object") return null;
    if (field.status === "shown" && typeof field.json === "string" && field.json.length > 0 &&
        Object.keys(field).length === 2 && new Blob([field.json]).size <= 4*1024) return field.json;
    if (Object.keys(field).length === 1) {
      if (field.status === "too_large") return "Значение не показано: оно превышает 4 КиБ.";
      if (field.status === "unavailable") return "Значение недоступно.";
    }
    return null;
  };
  const args = describe(detail.args), result = describe(detail.result);
  if (args === null || result === null) throw new Error("Unexpected Studio step value");
  showRootStepJSON(args,result);
  el("studio-step-detail-values").hidden = false;
  stepDetailStatus.textContent = "Формула выполнена один раз. Показан только шаг " + id + ".";
}

function clearPreviewStepValues() {
  const panel = el("preview-step-values");
  panel.hidden = true;
  panel.open = false;
  el("preview-step-values-status").textContent = "";
  el("preview-step-values-list").replaceChildren();
}

function renderPreviewStepValues(data) {
  const status = el("preview-step-values-status");
  const panel = el("preview-step-values");
  const rows = data.step_values;
  const messages = new Map([
    ["too_large", "Значение превышает лимит 4 КиБ и не показано."],
    ["budget_exhausted", "Значение не поместилось в общий лимит 32 КиБ."],
    ["unavailable", "Значение недоступно."],
  ]);
  panel.hidden = false;
  panel.open = true;
  if (!Array.isArray(rows) || rows.length > 64 || rows.length !== data.graph.steps.length ||
      !rows.every((item, i) => item && item.id === data.graph.steps[i].id &&
        (item.status === "shown" ? typeof item.json === "string" && item.json.length > 0 :
         messages.has(item.status) && item.json === undefined))) {
    status.textContent = data.step_values_status === "response_limit" ?
      "Значения не поместились в ответ. Ниже доступен обычный итог формулы." :
      "Значения шагов недоступны. Ниже доступен обычный итог формулы.";
    return;
  }
  status.textContent = rows.length === 0 ? "В формуле нет шагов." :
    "Это результаты отдельных шагов одного запуска, а не значения их входных аргументов.";
  for (const item of rows) {
    const row = document.createElement("li");
    const jump = document.createElement("button");
    jump.type = "button";
    jump.className = "graph-reference";
    jump.append(code(item.id));
    jump.setAttribute("aria-label", "Открыть контракт шага " + item.id);
    jump.addEventListener("click", () => {
      if (jump.isConnected && !panel.hidden) showFormulaInspector(data.graph, null, item.id);
    });
    const value = document.createElement(item.status === "shown" ? "pre" : "p");
    value.textContent = item.status === "shown" ? item.json : messages.get(item.status);
    row.append(jump, value);
    el("preview-step-values-list").append(row);
  }
}

function clearLivePreview() {
  el("live-preview").hidden = true;
  el("live-preview-status").textContent = "";
  el("live-preview-steps").replaceChildren();
  el("live-parallel-preview").hidden = true;
  el("live-parallel-status").textContent = "";
  el("live-parallel-groups").replaceChildren();
}

function setLivePreviewStatus(message) {
  el("live-preview").hidden = false;
  el("live-preview-status").textContent = message;
}

// A separate, bounded metadata reducer for a single native Preview.
// Only compiled names/ordinals and real monotonic times ever enter this model.
function newParallelBranchEvidence() {
  return {run:null, seq:0, lastNS:-1, groups:new Map(), invalid:false, terminal:null};
}

function parallelFields(value, names) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const keys = names.split(",");
  return Object.keys(value).length === keys.length && keys.every(key=>Object.hasOwn(value,key));
}

function parallelID(value) {
  return typeof value === "string" && /^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(value) &&
    !/[\r\n\u2028\u2029]/.test(value);
}

function acceptParallelBranchEvent(state, event) {
  const bad = () => { state.invalid = true; return false; };
  if (state.invalid) return false;
  if (state.terminal) return bad();
  if (event?.type === "parallel_trace_begin") {
    if (state.run !== null || !parallelFields(event,"type,run_id") ||
        typeof event.run_id !== "string" || !/^[0-9a-f]{32}$/.test(event.run_id) || event.run_id.length !== 32) return bad();
    state.run = event.run_id;
    return true;
  }
  if (state.run === null || event?.run_id !== state.run || !Number.isSafeInteger(event.seq) ||
      event.seq !== state.seq+1 || event.seq > 256 || !Number.isSafeInteger(event.group) || event.group < 1) return bad();
  if (event.type === "parallel_group") {
    const nested = event.parent_group !== undefined || event.parent_branch !== undefined;
    if (!parallelFields(event,nested?"type,run_id,seq,group,path,branches,parent_group,parent_branch":
        "type,run_id,seq,group,path,branches") ||
        event.group !== state.groups.size+1 || !Array.isArray(event.path) || event.path.length < 1 ||
        event.path.length > 32 || !event.path.every(parallelID) ||
        !Array.isArray(event.branches) || event.branches.length < 2 || event.branches.length > 129 ||
        !event.branches.every(parallelID) || !event.branches.includes("main") ||
        new Set(event.branches).size !== event.branches.length ||
        event.branches.some((name,i) => i>0 && name<=event.branches[i-1])) return bad();
    if (nested) {
      const parent = state.groups.get(event.parent_group);
      const branch = parent?.branches.get(event.parent_branch);
      if (!Number.isSafeInteger(event.parent_group) || event.parent_group>=event.group ||
          !parallelID(event.parent_branch) || !branch || branch.start===null || branch.end!==null ||
          event.path.length<=parent.path.length || !parent.path.every((id,i)=>id===event.path[i])) return bad();
    }
    state.groups.set(event.group,{path:event.path.slice(),parent:nested?[event.parent_group,event.parent_branch]:null,
      branches:new Map(event.branches.map(name=>[name,{start:null,end:null,ok:null}]))});
  } else if (event.type === "parallel_start" || event.type === "parallel_end") {
    const start = event.type === "parallel_start";
    if (!parallelFields(event,start?"type,run_id,seq,group,branch,ns":"type,run_id,seq,group,branch,ns,ok") ||
        !parallelID(event.branch) || !Number.isSafeInteger(event.ns) || event.ns<0 || event.ns<state.lastNS) return bad();
    const group = state.groups.get(event.group), branch = group?.branches.get(event.branch);
    if (!branch) return bad();
    if (group.parent) {
      const parentBranch = state.groups.get(group.parent[0])?.branches.get(group.parent[1]);
      if (!parentBranch || parentBranch.start===null || parentBranch.end!==null || event.ns<parentBranch.start) return bad();
    }
    if (start) {
      if (branch.start!==null || branch.end!==null) return bad();
      branch.start=event.ns;
    } else {
      if (branch.start===null || branch.end!==null || event.ns<branch.start || typeof event.ok!=="boolean") return bad();
      // A parent branch cannot end while a recorded child branch is open.
      for (const child of state.groups.values()) {
        if (child.parent?.[0]===event.group && child.parent[1]===event.branch &&
            [...child.branches.values()].some(b=>b.start!==null && b.end===null)) return bad();
      }
      branch.end=event.ns;branch.ok=event.ok;
    }
    state.lastNS=event.ns;
  } else return bad();
  state.seq=event.seq;
  return true;
}

// Half-open intervals: touching endpoints do not overlap. No negative or
// positive classification is published for an incomplete/canceled trace.
function parallelIntervalsOverlap(a,b) {
  return Math.max(a.start,b.start)<Math.min(a.end,b.end);
}

function finishParallelBranchEvidence(state, receipt, success, steps) {
  let complete = !state.invalid && state.run!==null && success &&
    parallelFields(receipt,"run_id,events,complete,truncated") && receipt.run_id===state.run &&
    Number.isSafeInteger(receipt.events) && receipt.events===state.seq &&
    receipt.complete===true && receipt.truncated===false && Array.isArray(steps);
  if (complete) {
    for (const group of state.groups.values()) {
      const roots = steps.filter(step=>step?.id===group.path[0]);
      const root = roots[0];
      if (roots.length!==1 || group.path.length===1 && root.control!=="parallel" ||
          group.path.length>1 && root.implementation!=="formula" && root.implementation!=="control" ||
          [...group.branches.values()].some(b=>b.start===null || b.end===null || b.ok!==true)) {
        complete=false; break;
      }
    }
  }
  state.terminal={complete, truncated:receipt?.truncated===true, success};
  return complete;
}

function renderParallelBranchEvidence(state) {
  const panel=el("live-parallel-preview"), status=el("live-parallel-status"), list=el("live-parallel-groups");
  panel.hidden=false;
  list.replaceChildren();
  if (state.invalid) {
    status.textContent="Не удалось сверить журнал ветвей. Пересечение неизвестно; обычный результат не изменён.";
    return;
  }
  const complete=state.terminal?.complete===true;
  if (!state.terminal) status.textContent="Выполняется этот запуск. Отметки начала и конца поступают из движка.";
  else if (!complete) status.textContent=state.terminal.truncated?
    "Журнал ветвей не поместился в лимит. Пересечение неизвестно." :
    "Журнал ветвей неполный или запуск не завершён успешно. Пересечение неизвестно.";
  else status.textContent=state.groups.size?
    "Журнал этого запуска полный. Сравниваем фактические интервалы ветвей." :
    "В этом запуске оператор parallel не выполнялся.";
  for (const [id,group] of state.groups) {
    const row=document.createElement("li"), branchList=document.createElement("ul");
    const title=group.path.join(" → ")+" · экземпляр "+id+(group.parent?
      " · внутри ветви "+group.parent[1]+" (#"+group.parent[0]+")":"");
    row.append(code(title));
    for(const [name,branch] of group.branches) {
      const item=document.createElement("li");
      const stateText=branch.end!==null ? (branch.ok?"Завершилась":"Остановилась с ошибкой") :
        branch.start!==null?"Выполняется или не получена отметка конца":"Начало не наблюдалось";
      item.append(code(name)," · "+stateText);
      if (branch.start!==null && branch.end!==null) item.append(" · "+((branch.end-branch.start)/1e6).toFixed(3)+" мс");
      branchList.append(item);
    }
    row.append(branchList);
    if (complete) {
      const branches=[...group.branches], witnesses=[];
      let overlap=0, total=0;
      for(let i=0;i<branches.length;i++)for(let j=i+1;j<branches.length;j++){
        total++;
        if(parallelIntervalsOverlap(branches[i][1],branches[j][1])){
          overlap++;
          if(witnesses.length<12)witnesses.push(branches[i][0]+" ↔ "+branches[j][0]);
        }
      }
      const evidence=document.createElement("p");
      evidence.textContent=overlap?
        "Фактически пересекались: "+overlap+" из "+total+" пар"+(witnesses.length?": "+witnesses.join(", "):"")+
          (overlap>witnesses.length?" (показаны первые "+witnesses.length+")":"")+".":"Фактического пересечения времени ветвей не было.";
      row.append(evidence);
    }
    list.append(row);
  }
}

async function readLivePreview(response, currentRevision, liveRegistry = false, parallelTrace = false) {
  if (!response.ok || !response.body ||
      response.headers.get("content-type")?.split(";")[0] !== "application/x-ndjson") {
    return {error: (await response.json())?.error ?? {code: "invalid_response"}};
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder("utf-8", {fatal: true});
  const steps = new Map();
  const branchEvidence = parallelTrace ? newParallelBranchEvidence() : null;
  const maxBytes = REQUEST_LIMIT + 32 * 1024 + 128 + (parallelTrace ? 32 * 1024 + 1024 : 0);
  let bytes = 0, pending = "", terminal = null, atEOF = false;
  function handleLine(line) {
    if (terminal !== null || line === "") throw new Error("Unexpected live preview event");
    const event = JSON.parse(line);
    if (branchEvidence && typeof event?.type === "string" && event.type.startsWith("parallel_")) {
      acceptParallelBranchEvent(branchEvidence,event);
      renderParallelBranchEvidence(branchEvidence);
    } else if (liveRegistry && event?.type === "accepted" && Object.keys(event).length === 1) {
      setLivePreviewStatus("Запрашиваю открытые каталоги…");
    } else if (liveRegistry && event?.type === "source" && ["m2bomber","mirkvartir"].includes(event.source)
        && Number.isSafeInteger(event.candidates) && event.candidates >= 0) {
      const row = document.createElement("li");
      const label = event.source === "m2bomber" ? "M2bomber" : "МирКвартир";
      row.textContent = label + ": " + (event.status === "read" ? event.candidates + " карточек до фильтра по контуру" : "каталог не прочитан");
      const steps = event.document_steps;
      if (event.status === "read" && steps && ["catalog_fetched","catalog_parsed","card_fetched","card_parsed"]
          .every(key => Number.isSafeInteger(steps[key]) && steps[key] >= 0)) {
        row.textContent += ". Страницы каталога: загружено " + steps.catalog_fetched + ", разобрано " + steps.catalog_parsed +
          "; страницы карточек: загружено " + steps.card_fetched + ", разобрано " + steps.card_parsed + ".";
      }
      el("live-preview-steps").append(row);
    } else if (event?.type === "completed" && Object.keys(event).length === 4 && event.state === "completed" &&
        typeof event.id === "string" && event.id.length > 0 && event.id.length <= 128 &&
        typeof event.output_kind === "string" && event.output_kind.length <= 32 &&
        steps.size < 128 && !steps.has(event.id)) {
      steps.set(event.id, event.output_kind);
      const row = document.createElement("li");
      row.append(code(event.id), " · " + event.output_kind + " · Завершён");
      el("live-preview-steps").append(row);
      setLivePreviewStatus(liveRegistry ? "Выполнено шагов: " + steps.size : "Предпросмотр выполняется. Завершено верхнеуровневых шагов: " + steps.size + ".");
    } else if (event?.type === "error" && typeof event.code === "string" &&
        typeof event.truncated === "boolean" && Object.keys(event).length === (branchEvidence && Object.hasOwn(event,"parallel_trace") ? 4 : 3)) {
      if (branchEvidence) finishParallelBranchEvidence(branchEvidence,event.parallel_trace,false,null);
      terminal = {error: {code: event.code}, truncated: event.truncated, ...(branchEvidence && {branchEvidence})};
    } else if (event?.type === "result" && event.result && typeof event.truncated === "boolean" &&
        Object.keys(event).length === (branchEvidence && Object.hasOwn(event,"parallel_trace") ? 4 : 3)) {
      const compiled = event.result.graph?.steps;
      if (!Array.isArray(compiled) || (!event.truncated && compiled.length !== steps.size) ||
          !Array.from(steps).every(([id, kind]) => compiled.some((step) => step?.id === id && step.output === kind))) {
        throw new Error("Unexpected live completion set");
      }
      if (branchEvidence) finishParallelBranchEvidence(branchEvidence,event.parallel_trace,true,compiled);
      terminal = {result: event.result, truncated: event.truncated, completed: [...steps], ...(branchEvidence && {branchEvidence})};
    } else throw new Error("Unexpected live preview event");
  }
  try {
    for (;;) {
      const {value, done} = await reader.read();
      if (currentRevision !== revision) return null;
      if (done) {
        pending += decoder.decode();
        if (pending !== "" || terminal === null) throw new Error("Incomplete live preview");
        atEOF = true;
        return terminal;
      }
      bytes += value.byteLength;
      if (bytes > maxBytes) throw new Error("Live preview exceeded its byte limit");
      pending += decoder.decode(value, {stream: true});
      let next = pending.indexOf("\n");
      while (next !== -1) {
        handleLine(pending.slice(0, next));
        pending = pending.slice(next + 1);
        next = pending.indexOf("\n");
      }
    }
  } finally {
    if (!atEOF) {
      void reader.cancel().catch(() => {});
      if (branchEvidence && currentRevision===revision) {
        finishParallelBranchEvidence(branchEvidence,null,false,null);
        renderParallelBranchEvidence(branchEvidence);
      }
    }
    reader.releaseLock();
  }
}

function currentInspectorRunTicket(ticket) {
  return !!ticket && ticket.route === location.hash && ticket.routeEpoch === inspectedPinRouteEpoch;
}

function currentInspectorRunStep(completion, graph, id, kind) {
  return !!completion && completion === traceOutputCompletion && completion.graph === graph &&
    graph === traceGraph && completion.revision === revision && currentInspectorRunTicket(completion.ticket) &&
    typeof id === "string" && typeof kind === "string" && completion.kinds.get(id) === kind &&
    graph.steps.some(step => step.id === id && step.output === kind);
}

function clearInspectorRunContext() {
  el("studio-inspector-steps").querySelector("[data-inspector-run-completion]")?.remove();
}

function appendInspectorRunContext(row, graph, step, inspection) {
  const run = inspection?.completedRun;
  if (inspection?.completedStep !== step.id || !currentInspectorRunStep(run, graph, step.id, step.output)) return;
  const note = document.createElement("p");
  note.dataset.inspectorRunCompletion = "";
  note.append("Этот запуск: получена отметка о завершении · ", code(step.output),
    ". Результат мог быть взят из кэша. Порты и связи в этой карточке взяты из схемы; аргументы запуска и выбор ветви не показаны.");
  row.append(note);
}

function openCompletedInspector(graph, completion, id, kind) {
  if (!currentInspectorRunStep(completion, graph, id, kind)) return;
  showFormulaInspector(graph, null, id, {completedRun:completion,completedStep:id});
}

function renderPreviewCompletion(trace, steps, openInspector = null) {
  const section = el("preview-completion");
  section.hidden = false;
  section.open = true;
  const hint = el("preview-completion-status");
  const byId = new Map(steps.map((step) => [step.id, step.output]));
  const valid = trace?.scope === "top_level" && Array.isArray(trace.steps) && trace.steps.length <= 128 &&
    trace.steps.length === steps.length && new Set(trace.steps.map((step) => step?.id)).size === steps.length &&
    trace.steps.every((step) => typeof step?.id === "string" && typeof step.output_kind === "string" &&
      step.state === "completed" && byId.get(step.id) === step.output_kind);
  if (!valid) {
    hint.textContent = "Completed-step details were unavailable. The preview result is unchanged.";
    return;
  }
  hint.textContent = trace.steps.length === 0 ? "В формуле нет шагов для выполнения." :
    "Отмечены завершённые шаги этого запуска. Входы, зависимости и блоки взяты из схемы формулы, а не из журнала ветвей.";
  const completed = trace.steps.map(step => [step.id,step.output_kind]);
  renderCompletedGraphLinks(el("preview-completion-steps"),completed,steps,openInspector);
  return completedDependencyEvidence(completed,steps) ? new Map(completed) : null;
}

// Completion order and direct dependencies are distinct observations.
function completedDependencyEvidence(completed, steps) {
  if (!Array.isArray(completed) || !Array.isArray(steps) || completed.length > 128 || steps.length > 128) return null;
  const idShape = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  const nodes = new Map();
  for (const step of steps) {
    if (!step || typeof step.id !== "string" || !idShape.test(step.id) ||
        typeof step.output !== "string" || nodes.has(step.id)) return null;
    nodes.set(step.id,step);
  }
  const earlier = new Map();
  for (const [i,event] of completed.entries()) {
    if (!Array.isArray(event) || event.length !== 2 || !nodes.has(event[0]) || nodes.get(event[0]).output !== event[1]) return null;
    if (!earlier.has(event[0])) earlier.set(event[0],i);
    else return null; // Existing wire consumers never accept duplicate completions.
  }
  const result = new Map();
  let budget = 4096;
  for (const [id,i] of earlier) {
    const deps = nodes.get(id).dependencies;
    if (!Array.isArray(deps) || !deps.length || deps.length > 128) continue;
    budget -= deps.length;
    if (budget < 0) return null;
    if (new Set(deps).size !== deps.length || deps.some(dep => dep === id || !nodes.has(dep))) continue;
    result.set(id,deps.map(dep => ({id:dep, observed:earlier.has(dep) && earlier.get(dep) < i})));
  }
  return result;
}

function renderCompletedGraphLinks(target, completed, steps, openInspector = null) {
  const graphSteps = Array.isArray(steps) ? steps.filter(step => step && typeof step.id === "string") : [];
  const byId = new Map(graphSteps.map(step => [step.id,step]));
  const evidence = completedDependencyEvidence(completed,steps);
  const rows = completed.map(([id,kind]) => {
    const row = document.createElement("li");
    const jump = document.createElement("button");
    jump.type = "button";
    jump.className = "graph-reference";
    jump.append(code(id));
    jump.setAttribute("aria-label", "Перейти к завершённому шагу " + id);
    jump.addEventListener("click", () => {
      if (!jump.isConnected) return;
      if (openInspector) openInspector(id,kind);
      else focusGraphRow("graph-steps", id);
    });
    const step = byId.get(id);
    row.append(jump, " · " + kind + " · Завершён");
    if (typeof step?.operation === "string") row.append(step.control ? " · Цель по схеме: " : " · Операция по схеме: ", code(step.operation));
    if (typeof step?.control === "string" && step.control) {
      row.append(" · Блок по схеме: ", code(step.control.toUpperCase()));
    }
    for (const [label, names] of [["Прямые входы по схеме",step?.direct_inputs],["Зависимости по схеме",step?.dependencies]]) {
      if (Array.isArray(names) && names.length && names.every(name => typeof name === "string")) {
        row.append(" · " + label + ": ", code(names.join(", ")));
      }
    }
    const linked = evidence?.get(id);
    if (linked?.length) {
      const details = document.createElement("details"), heading = document.createElement("summary");
      heading.textContent = "Связи в плане и отметки запуска";
      details.append(heading);
      const list = document.createElement("ul");
      for (const dep of linked) {
        const item = document.createElement("li");
        item.append(code(dep.id), dep.observed ? " · отметка о завершении получена раньше" :
          " · более ранняя отметка не получена");
        list.append(item);
      }
      details.append(list);
      row.append(details);
    }
    return row;
  });
  target.replaceChildren(...rows);
}

function houseRunMessage(summary) {
  if (!summary) return "";
  const counts = ["observed_sources", "listing_count", "event_count", "unverified_candidates"];
  const branch = (value) => value === "provided" ? "снимок передан" : "снимок не получен";
  const sources = ["avito", "cian"];
  if (!counts.every((key) => Number.isSafeInteger(summary[key]) && summary[key] >= 0) ||
      !sources.every((key) => ["provided", "not_obtained"].includes(summary.sources?.[key]))) return "";
  const heading = summary.observed_sources === 0 ? "Реестр не обновлён: нет снимков от площадок."
    : "Проверены предоставленные снимки: " + summary.observed_sources + " из 2.";
  const details = "Авито: " + branch(summary.sources.avito) + ". Циан: " + branch(summary.sources.cian) + ".";
  return heading + " " + details + " Запросы к сайтам не выполнялись. Записей в результате: " +
    summary.listing_count + ". Изменений: " + summary.event_count + ". Неподтверждённых кандидатов: " +
    summary.unverified_candidates + " (не добавлены в реестр).";
}

function kirovLink(value, photo) {
  if (typeof value !== "string" || value.length > 2048) return null;
  try {
    const u = new URL(value);
    if (u.search || u.hash || u.username || u.password) return null;
    if (u.origin === "https://ru.m2bomber.com" &&
        u.pathname.startsWith(photo ? "/storage/obj/" : "/obj/")) return u.href;
    if (photo ? u.origin === "https://media.mirkvartir.me" && u.pathname.startsWith("/custom/") :
        u.origin === "https://dom.mirkvartir.ru" && /^\/\d+\/$/.test(u.pathname)) return u.href;
  } catch { /* Invalid or relative URLs do not become links. */ }
  return null;
}

function renderKirovCards(raw) {
  const panel = el("studio-kirov-cards"), list = el("studio-kirov-card-list");
  const more = el("studio-kirov-card-more"), note = el("studio-kirov-cards-note");
  panel.hidden = true;
  list.replaceChildren();
  more.onclick = null;
  more.hidden = true;
  note.textContent = "";
  if (typeof raw !== "string" || !raw) return;
  const registry = JSON.parse(raw);
  if (!Array.isArray(registry?.listings) || !registry.listings.length) return;
  const rows = registry.listings;
  const observed = new Set((registry.observation?.rows ?? []).map(row => row.id));
  const byId = new Map(rows.map(row => [row.id,row]));
  const pairs = new Map((registry.groups ?? []).map(pair => [pair.first,pair.second]));
  for (const [first, second] of pairs) pairs.set(second, first);
  const prices = new Intl.NumberFormat("ru-RU");
  const formatPrice = value => Number.isSafeInteger(value) ? prices.format(value) + " ₽" : "Цена не указана";
  const name = source => source === "mirkvartir" ? "МирКвартир" : "M2bomber";
  let index = 0;
  function appendPage() {
    for (const row of rows.slice(index,index+20)) {
      const card = document.createElement("article");
      card.className = "studio-card";
      const title = document.createElement("h5"), detail = document.createElement("p");
      const status = document.createElement("p");
      title.textContent = row.title;
      detail.textContent = formatPrice(row.price_rub) + " · " + row.address + " · " + name(row.source);
      status.className = "hint";
      status.textContent = observed.has(row.id) ? "В последней выдаче" : "Ранее сохранено; сейчас не подтверждено";
      card.append(title,detail,status);
      if (row.description) {
        const description = document.createElement("p");
        description.textContent = row.description;
        card.append(description);
      }
      const link = kirovLink(row.url,false);
      if (link) {
        const open = document.createElement("a");
        open.href = link;
        open.target = "_blank";
        open.rel = "noopener noreferrer";
        open.textContent = "Открыть объявление";
        card.append(open);
      }
      const photo = kirovLink(row.photos?.[0],true);
      if (photo) {
        const details = document.createElement("details"), summary = document.createElement("summary");
        summary.textContent = "Показать фото";
        details.append(summary);
        details.addEventListener("toggle", () => {
          if (!details.open || details.querySelector("img")) return;
          const img = document.createElement("img");
          img.alt = "Фото: " + row.title;
          img.width = 240;
          img.referrerPolicy = "no-referrer";
          img.src = photo;
          details.append(img);
        });
        card.append(details);
      }
      const match = byId.get(pairs.get(row.id));
      if (match) {
        const other = document.createElement("p");
        other.textContent = "Совпадает адрес: " + name(match.source) + " · " + formatPrice(match.price_rub);
        card.append(other);
      }
      const history = registry.price_history?.[row.id];
      if (Array.isArray(history) && history.length > 1) {
        const details = document.createElement("details"), summary = document.createElement("summary");
        summary.textContent = "История цены";
        const points = document.createElement("ol");
        for (const point of history.slice(-24)) {
          const li = document.createElement("li");
          li.textContent = new Date(point.at).toLocaleDateString("ru-RU") + " · " + formatPrice(point.price_rub);
          points.append(li);
        }
        details.append(summary,points);
        card.append(details);
      }
      list.append(card);
    }
    index = Math.min(index+20,rows.length);
    note.textContent = "Показано " + index + " из " + rows.length + ". Полный реестр доступен в JSON ниже.";
    more.hidden = index >= rows.length;
  }
  more.onclick = appendPage;
  panel.hidden = false;
  appendPage();
}

function inspectorHeading(section,text) {
  const heading = document.createElement("h4");
  heading.textContent = text;
  section.append(heading);
}
function inspectorRow(list, left, right) {
  const dt = document.createElement("dt"), dd = document.createElement("dd");
  dt.append(code(left));
  dd.append(right);
  list.append(dt,dd);
  return dt;
}
function inspectorFields(container, heading, entries, anchors = null) {
  inspectorHeading(container,heading);
  const list = document.createElement("dl");
  for (const [key,value] of entries) {
    const label = inspectorRow(list,key,value);
    if (anchors) {
      label.tabIndex = -1;
      anchors.set(key,label);
    }
  }
  container.append(list);
}
function showAcquisitionProfile(profile) {
  const target = el("studio-inspector-acquisition");
  target.replaceChildren();
  if (!profile?.acquisition?.length) return;
  inspectorHeading(target,"1. Источники и исполняемые подформулы загрузки");
  const hint = document.createElement("p");
  hint.textContent = "Два источника идут параллельно. Studio сначала выполняет HTTP GET в разрешённой области сайта, затем разбирает HTML отдельными операциями. Просмотр здесь не открывает сайты.";
  target.append(hint);
  for (const info of profile.site_scopes ?? []) {
    inspectorFields(target,info.title,[
      ["URL каталога",info.start_url],["Переходы",info.pagination],
      ["Максимум карточек",String(info.card_cap)],
      ...(info.bootstrap_url ? [["Дополнительная ссылка", info.bootstrap_url]] : []),
      ["Откуда берутся ссылки на фото",info.media_origin + info.media_path],
    ]);
  }
  for (const item of profile.acquisition) {
    const block = document.createElement("details"), heading = document.createElement("summary");
    heading.textContent = (item.site === "m2bomber" ? "M2bomber" : "МирКвартир") + " · " +
      (item.phase === "catalog" ? "загрузить каталог и извлечь ссылки" : "загрузить карточку и извлечь поля");
    block.open = true;
    const io = document.createElement("p"), source = document.createElement("pre");
    io.textContent = item.phase === "catalog" ?
      "Вход: URL страницы (для «МирКвартир» ещё ожидаемый URL следующей). Выход: пути карточек и следующая страница." :
      "Вход: URL карточки. Выход: нормализованная карточка или null, если не подходит.";
    source.tabIndex = 0;
    source.textContent = item.source;
    block.append(heading,io);
    if (item.site === "m2bomber" && item.phase === "card") {
      io.textContent = "Вход: URL карточки. Выход: нормализованная запись; если проверка не пройдена, карточка отклоняется. Ниже полная исполняемая подформула.";
    }
    if (kirovMode && formula.value.includes("loom bundle 1;")) {
      block.append(visualButton("Редактировать в единой формуле", () => {
        location.hash="compose";
        void visualRequest("visual_describe", {section:"kirov."+item.site+"_"+item.phase+"@1.0.0"});
      }));
    }
    block.append(source);
    target.append(block);
  }
}

function focusInspectorAnchor(anchor, openStep) {
  if (!anchor?.isConnected) return false;
  if (openStep) anchor.parentElement.open = true;
  anchor.focus();
  return true;
}

// Invert only compiler-reported edges within this graph. An order dependency
// without a visible binding is not proof of an explicit `after`.
function inspectorUsageIndex(graph) {
  const index = new Map();
  const steps = graph.steps;
  const inputs = Object.keys(graph.inputs), outputs = Object.keys(graph.outputs);
  if (steps.length > 128 || inputs.length > 128 || outputs.length > 128) return null;
  for (const name of inputs) index.set("inputs." + name, []);
  for (const step of steps) {
    const ref = "steps." + step.id;
    if (index.has(ref)) return null;
    index.set(ref, []);
  }
  let remaining = 4096;
  let partial = !graph.port_bindings;
  for (const step of steps) {
    const bindings = graph.port_bindings?.[step.id];
    const dependencies = step.dependencies;
    if (!Array.isArray(bindings)) partial = true;
    if (!Array.isArray(dependencies)) partial = true;
    const ports = new Set();
    const linkedInputs = new Set();
    const linkedSteps = new Set();
    for (const binding of Array.isArray(bindings) ? bindings : []) {
      if (--remaining < 0) return null;
      if (!binding || typeof binding.port !== "string" || !STARTER_ID.test(binding.port) ||
          !STARTER_KINDS.includes(binding.kind) || ports.has(binding.port)) {
        partial = true;
        continue;
      }
      ports.add(binding.port);
      if (!Object.hasOwn(binding,"ref")) continue; // Only the presence of a literal is known.
      if (!bindingReference(binding.ref) || !index.has(binding.ref)) {
        partial = true;
        continue;
      }
      index.get(binding.ref).push({type:"port", step:step.id, port:binding.port, kind:binding.kind});
      (binding.ref.startsWith("steps.") ? linkedSteps : linkedInputs).add(binding.ref);
    }
    for (const id of new Set(Array.isArray(dependencies) ? dependencies : [])) {
      if (--remaining < 0) return null;
      const ref = "steps." + id;
      if (!index.has(ref)) { partial = true; continue; }
      if (!linkedSteps.has(ref)) index.get(ref).push({type:"dependency", step:step.id});
    }
    // Native graphView serializes a nil direct-input slice as explicit null.
    const direct = step.direct_inputs;
    if (direct !== null && (!Array.isArray(direct) || direct.some(id => !linkedInputs.has("inputs." + id)))) partial = true;
  }
  for (const name of outputs) {
    const ref = graph.output_refs?.[name];
    if (ref === "") continue; // Literal output; never inspect or expose its value.
    if (!bindingReference(ref) || !index.has(ref)) { partial = true; continue; }
    index.get(ref).push({type:"output", name, kind:graph.outputs[name]});
  }
  return {index,partial};
}

function inspectorUsage(model, ref, jump, current = () => true) {
  const details = document.createElement("details");
  details.className = "plan-targets inspector-use";
  const summary = document.createElement("summary");
  summary.textContent = "Где используется";
  details.append(summary);
  details.addEventListener("toggle", () => {
    if (!details.open || !current() || details.children.length !== 1) return;
    const note = document.createElement("p");
    note.className = "hint";
    const rows = model?.index.get(ref) ?? [];
    note.textContent = !model ? "Связи недоступны в этой схеме." :
      (rows.length ? "" : "В доступной схеме связи не показаны. ") +
      "Только связи этой схемы, без шагов внутри вызовов и ветвей." +
      (model.partial ? " Часть связей может быть недоступна." : "");
    details.append(note);
    if (!rows.length) return;
    const list = document.createElement("ul");
    for (const row of rows) {
      const li = document.createElement("li");
      if (row.type === "output") {
        li.append("Выход формулы: ",code(row.name + ": " + row.kind));
      } else {
        const target = "steps." + row.step;
        const label = "Перейти к шагу " + row.step;
        li.append(jump(target,label) ?? code("$" + target),
          row.type === "port" ? " → " + row.port + ": " + row.kind : " · зависимость, порт не указан");
      }
      list.append(li);
    }
    details.append(list);
  });
  return details;
}

// Only declared direct calls in the current compiled authored bundle.
function inspectedDirectCalls(data, source, rounds = new Map(), branches = new Map()) {
  const calls = new Map();
  if (data?.bundle !== true || typeof source !== "string" || !/^loom[ \t]+bundle[ \t]+1[ \t]*;/.test(source.trimStart()) ||
      !isReceiptPin(data.hash) || data.hash.length !== 64 || typeof data.portable !== "string" || data.portable.length > FORMULA_LIMIT ||
      !Array.isArray(data.graph?.steps) || data.graph.steps.length > 128) return calls;
  try {
    const portable = JSON.parse(data.portable);
    if (!galleryFields(portable,"definitions,entry,schema") || portable.schema !== 1 ||
        !portable.definitions || typeof portable.definitions !== "object" || Array.isArray(portable.definitions) ||
        Object.keys(portable.definitions).length > 24 ||
        !Array.isArray(portable.entry?.steps) || portable.entry.steps.length !== data.graph.steps.length) return calls;
    const entry = new Map(portable.entry.steps.map(step => [step.id,step]));
    if (entry.size !== portable.entry.steps.length ||
        new Set(data.graph.steps.map(step => step.id)).size !== data.graph.steps.length) return calls;
    for (const step of data.graph.steps) {
      const declared = entry.get(step.id);
      if (step.control === "parallel" && step.implementation === "control") {
        const local = inspectedParallelBranches(declared,data.graph.control_targets?.[step.id],portable.definitions);
        if (local.length) branches.set(step.id,local);
        continue;
      }
      if (step.control === "iterate" && step.implementation === "control") {
        const target = declared?.use;
        const control = declared?.control;
        const rows = data.graph.control_targets?.[step.id];
        const limit = control?.iterations;
        if (galleryFields(control,"iterations,op") && control.op === "iterate" &&
            Number.isInteger(limit) && limit >= 1 && limit <= 64 &&
            typeof target === "string" && Object.hasOwn(portable.definitions,target) &&
            portable.definitions[target] && typeof portable.definitions[target] === "object" &&
            !Array.isArray(portable.definitions[target]) &&
            Array.isArray(rows) && rows.length === 1 &&
            galleryFields(rows[0],"iteration_limit,operation,role") &&
            rows[0].role === "main" && rows[0].operation === target && rows[0].iteration_limit === limit) {
          rounds.set(step.id,target);
        }
        continue;
      }
      if (step.implementation !== "formula" || step.control || !declared || declared.control ||
          declared.use !== step.operation || typeof step.operation !== "string" ||
          !Object.hasOwn(portable.definitions,step.operation) ||
          !portable.definitions[step.operation] || typeof portable.definitions[step.operation] !== "object" ||
          Array.isArray(portable.definitions[step.operation])) continue;
      calls.set(step.id,step.operation);
    }
  } catch { calls.clear(); rounds.clear(); branches.clear(); }
  return calls;
}

function inspectedParallelBranches(declared, rows, definitions) {
  const control = declared?.control;
  if (!galleryFields(control,"cases,op,workers") || control.op !== "parallel" ||
      !Number.isInteger(control.workers) || control.workers < 1 || control.workers > 128 ||
      !control.cases || typeof control.cases !== "object" || Array.isArray(control.cases)) return [];
  const cases = Object.entries(control.cases);
  if (!cases.length || cases.length > 128 || !Array.isArray(rows) || rows.length !== cases.length+1 ||
      cases.some(([role]) => role === "main" || !/^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(role))) return [];
  const expected = new Map([["main",declared.use],...cases]);
  const seen = new Set();
  for (const row of rows) {
    if (!galleryFields(row,"operation,role") || typeof row.operation !== "string" || !row.operation ||
        !expected.has(row.role) || seen.has(row.role) || expected.get(row.role) !== row.operation) return [];
    seen.add(row.role);
  }
  const local = [];
  for (const role of ["main",...cases.map(([key])=>key).sort()]) {
    const operation = expected.get(role);
    if (!Object.hasOwn(definitions,operation)) continue;
    const def = definitions[operation];
    if (!def || typeof def !== "object" || Array.isArray(def)) return [];
    local.push({role,operation});
  }
  return local;
}

let portableInspectorFrame = null;
let portableInspectorTicket = 0;
let portableInspectorFetch = null;
let portableInspectorOwner = null;
function retirePortableInspector() {
  portableInspectorFrame = null;
  portableInspectorOwner = null;
  portableInspectorTicket++;
  portableInspectorFetch?.abort();
  portableInspectorFetch = null;
}
function currentPortableInspector(frame) {
  return frame === portableInspectorFrame && frame.owner === portableInspectorOwner &&
    (controller === frame.owner || controller === null) && !frame.owner.signal.aborted &&
    !el("studio-inspector").hidden && currentInspectedPin(frame.captured);
}

function portableInspectorRoot(data, captured, owner) {
  if (data.bundle !== true || !captured.source.trimStart().startsWith("{") ||
      !isReceiptPin(data.hash) || typeof data.portable !== "string" ||
      data.portable.length > FORMULA_LIMIT) return null;
  try {
    // This parses names/control metadata only. No numeric literal from this
    // copy is sent or rendered; the exact original textarea remains authoritative.
    const doc = JSON.parse(data.portable);
    if (!galleryFields(doc,"definitions,entry,schema") || doc.schema !== 1 ||
        !doc.definitions || typeof doc.definitions !== "object" || Array.isArray(doc.definitions)) return null;
    const children = [];
    for (const step of data.graph.steps) {
      const targets = step.control ? data.graph.control_targets?.[step.id] :
        step.implementation === "formula" ? [{role:"call",operation:step.operation}] : [];
      for (const target of targets ?? []) {
        if (Object.hasOwn(doc.definitions,target.operation)) {
          children.push({step:step.id,role:target.role,operation:target.operation});
        }
      }
    }
    const projections = inspectedProjectionRows(data.projected_outputs, data.graph, children);
    return {children,projections,path:[],parent:null,graph:data.graph,captured,entry:data.hash,owner};
  } catch { return null; }
}

function portableInspectorGraph(reply) {
  const g = reply?.graph;
  const record = v => v && typeof v === "object" && !Array.isArray(v);
  const closed = (v, req, opt = []) => record(v) &&
    req.every(k => Object.hasOwn(v,k)) && Object.keys(v).every(k => req.includes(k) || opt.includes(k));
  const id = v => typeof v === "string" && /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(v);
  const op = v => typeof v === "string" && v.length <= 256 && /^([A-Za-z][A-Za-z0-9_-]*\.)*[A-Za-z][A-Za-z0-9_-]*@(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$/.test(v);
  const kinds = new Set(["array","bool","int64","money","null","object","records","string"]);
  const unique = a => new Set(a).size === a.length;
  const ports = v => record(v) && Object.keys(v).length <= 128 &&
    Object.entries(v).every(([k,p]) => id(k) && kinds.has(p));
  if (!closed(g,["inputs","outputs","output_refs","steps"],["port_bindings","control_targets"]) ||
      !ports(g.inputs) || !ports(g.outputs) || !Array.isArray(g.steps) || g.steps.length > 128 ||
      !g.steps.every(s => closed(s,["id","operation","output","dependencies","direct_inputs","implementation","effect"],
        ["control","summary","source"]) && id(s.id) && op(s.operation) && kinds.has(s.output) && s.effect === "pure" &&
        ["native","domain","control","formula"].includes(s.implementation) &&
        (!Object.hasOwn(s,"control") || id(s.control)) &&
        ["summary","source"].every(k => !Object.hasOwn(s,k) || typeof s[k] === "string" && s[k].length <= 512)) ||
      !unique(g.steps.map(s => s.id))) return false;
  const steps = new Map(g.steps.map(s => [s.id,s]));
  const refs = r => {
    const a = bindingReference(r);
    return a && (a.scope === "inputs" ? Object.hasOwn(g.inputs,a.name) : steps.has(a.name));
  };
  const ids = (a, has) => Array.isArray(a) && a.length <= 128 && unique(a) && a.every(k => id(k) && has(k));
  const rows = (v, f, max = 128) => v === undefined || record(v) &&
    Object.entries(v).every(([k,a]) => steps.has(k) && Array.isArray(a) && a.length <= max && f(a));
  if (!g.steps.every(s => ids(s.dependencies,k => steps.has(k)) &&
      ids(s.direct_inputs,k => Object.hasOwn(g.inputs,k))) ||
      !record(g.output_refs) || Object.keys(g.output_refs).length !== Object.keys(g.outputs).length ||
      !Object.entries(g.output_refs).every(([k,v]) => Object.hasOwn(g.outputs,k) && (v === "" || refs(v))) ||
      !rows(g.port_bindings,a => a.every(b => closed(b,["port","kind"],["ref"]) && id(b.port) &&
        kinds.has(b.kind) && (!Object.hasOwn(b,"ref") || refs(b.ref))) && unique(a.map(b => b.port))) ||
      !rows(g.control_targets,a => a.every(t => closed(t,["role","operation"],["iteration_limit"]) &&
        id(t.role) && op(t.operation) && (!Object.hasOwn(t,"iteration_limit") ||
        Number.isInteger(t.iteration_limit) && t.iteration_limit >= 1 && t.iteration_limit <= 64)) &&
        unique(a.map(t => t.role)),129)) return false;
  return Array.isArray(reply.children) && reply.children.length <= 1024 &&
    reply.children.every(e => galleryFields(e,"operation,role,step") && op(e.operation) && id(e.role) &&
      id(e.step) && steps.has(e.step) &&
      (steps.get(e.step).implementation === "formula" && e.role === "call" && e.operation === steps.get(e.step).operation ||
        steps.get(e.step).implementation === "control" &&
        g.control_targets?.[e.step]?.some(t => t.role === e.role && t.operation === e.operation))) &&
    unique(reply.children.map(e => e.step + ":" + e.role));
}

function inspectedProjectionRows(rows, graph, children) {
  if (!Array.isArray(rows) || rows.length > 16) return [];
  const seen = new Set();
  const id = x => typeof x === "string" && /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(x);
  const kinds = new Set(["string","int64","records","object"]);
  for (const row of rows) {
    if (!galleryFields(row,"call,kind,operation,output,plan_sha256,step") ||
        !id(row.step) || !id(row.call) || !id(row.output) || !kinds.has(row.kind) ||
        !isReceiptPin(row.plan_sha256) || seen.has(row.step)) return [];
    const step = graph.steps.find(s => s.id === row.step);
    if (!step || step.operation !== "object.get_" + row.kind + "@1.0.0" || step.output !== row.kind ||
        !graph.port_bindings?.[row.step]?.some(b => b.port === "object" && b.ref === "steps." + row.call) ||
        !children.some(e => e.step === row.call && e.role === "call" && e.operation === row.operation)) return [];
    seen.add(row.step);
  }
  return rows;
}

function appendPortableInspectorLinks(holder, step, frame) {
  const links = frame.children.filter(e => e.step === step.id).map(edge => ({edge,projection:null}));
  for (const projection of frame.projections ?? []) {
    if (projection.step !== step.id) continue;
    const edge = frame.children.find(e => e.step === projection.call && e.role === "call" && e.operation === projection.operation);
    if (edge) links.push({edge,projection});
  }
  for (const {edge,projection} of links) {
    const label = projection ? "Объявленный выход: " + projection.output + " · " + projection.kind :
      "Открыть схему: " + edge.role + " → " + edge.operation;
    const button = visualButton(label, async () => {
      if (!button.isConnected || !currentPortableInspector(frame)) return;
      portableInspectorFetch?.abort();
      const request = new AbortController();
      portableInspectorFetch = request;
      const ticket = ++portableInspectorTicket;
      const valid = () => button.isConnected && currentPortableInspector(frame) &&
        ticket === portableInspectorTicket && !request.signal.aborted;
      const note = document.createElement("p");
      note.setAttribute("role","status");
      holder.append(note);
      note.textContent = "Открываем схему без запуска…";
      const path = [...frame.path,edge];
      try {
        const digest = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(frame.captured.source));
        if (!valid()) return;
        const pin = Array.from(new Uint8Array(digest),b => b.toString(16).padStart(2,"0")).join("");
        const response = await fetch("/api/authoring",{
          method:"POST",headers:{"Content-Type":"application/json"},
          body:JSON.stringify({action:"inspect_portable_bundle_section",formula:frame.captured.source,
            expected_source:pin,expected_entry:frame.entry,path}),
          credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:request.signal
        });
        if (!valid()) return;
        if (response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
        const reply = await readGalleryReply(response,128*1024);
        if (!valid()) return;
        if (!galleryFields(reply,"children,depth_limit_reached,entry_plan_sha256,graph,section,section_plan_sha256,source_sha256") ||
            reply.source_sha256 !== pin || reply.entry_plan_sha256 !== frame.entry ||
            reply.section !== edge.operation || !isReceiptPin(reply.section_plan_sha256) ||
            typeof reply.depth_limit_reached !== "boolean" || !portableInspectorGraph(reply)) throw new Error();
        if (projection && (reply.section_plan_sha256 !== projection.plan_sha256 ||
            !Object.hasOwn(reply.graph.outputs,projection.output) ||
            reply.graph.outputs[projection.output] !== projection.kind)) throw new Error();
        const next = {...frame,children:reply.children,projections:[],path,parent:frame,graph:reply.graph,
          depthLimit:reply.depth_limit_reached,focusOutput:projection?.output ?? null};
        showFormulaInspector(next.graph,null,null,{portableFrame:next});
      } catch {
        if (valid()) note.textContent = "Схема недоступна. Поддерживаются только чистые подформулы в пределах лимита.";
      } finally {
        if (portableInspectorFetch === request) portableInspectorFetch = null;
      }
    });
    holder.append(button);
  }
}

function showPortableInspectorLocation(holder, frame) {
  if (!frame.path.length) {
    const note = document.createElement("p");
    note.textContent = frame.children.length ? "Доступны схемы чистых подформул. Запуска не будет." :
      "В доступной схеме нет ссылок на подформулы. Метаданные могут быть ограничены.";
    holder.append(note);
    return;
  }
  const last = frame.path.at(-1);
  const where = document.createElement("p");
  where.append("Путь: ",code(frame.path.map(e => e.step + " / " + e.role).join(" → ")),
    " · В исходном редакторе: ",code("/definitions/" + last.operation.replaceAll("~","~0").replaceAll("/","~1")),
    ". Значения констант смотрите в исходном JSON, в шаге и порте по имени.");
  holder.append(where);
  if (frame.depthLimit) {
    const note = document.createElement("p");
    note.textContent = "Достигнут предел глубины схемы.";
    holder.append(note);
  }
  const back = visualButton("Назад в схеме", () => {
    if (!back.isConnected || !currentPortableInspector(frame)) return;
    showFormulaInspector(frame.parent.graph,null,last.step,{portableFrame:frame.parent});
  });
  holder.append(back);
}

function bindInspectedDirectCalls(data, ticket, request, stamp, sameOrigin) {
  if (!sameOrigin || controller !== request || request.signal.aborted || !ticket) return null;
  const captured = {...ticket,stamp};
  if (!currentInspectedPin(captured)) return null;
  const rounds = new Map();
  const branches = new Map();
  const calls = inspectedDirectCalls(data,captured.source,rounds,branches);
  return {...captured,hash:data.hash,calls,rounds,branches,parallelTargets:data.graph?.control_targets,
    portableFrame:portableInspectorRoot(data,captured,request)};
}

function appendInspectedDirectCall(holder, step, inspection) {
  const round = inspection?.rounds?.get(step.id);
  const direct = inspection?.calls?.get(step.id);
  const entries = inspection?.branches?.get(step.id) ?? (round ?
    [{role:"main",operation:round,label:"один раунд"}] : direct ? [{role:"call",operation:direct,label:"вызов"}] : []);
  for (const {role,operation:target,label = "ветвь " + role} of entries) {
    const title = step.control === "parallel" ? "Открыть объявленную ветвь " + role + " в редакторе блоков: " :
      round ? "Открыть подформулу одного раунда в редакторе блоков: " : "Открыть подформулу в редакторе блоков: ";
    const open = visualButton(title + target, () => {
      if (!open.isConnected || el("studio-inspector").hidden || !currentInspectedPin(inspection)) return;
      const epoch = visualTransformEpoch;
      const frame = {source:inspection.source, profile:false, section:"", hash:inspection.hash,
        step:step.id, role, label, target, control:step.control,
        parallelDetail:step.implementation === "control" && step.control === "parallel" &&
          eligibleParallelDetail(inspection.parallelTargets?.[step.id],role,target)};
      location.hash = "#compose";
      void visualRequest("visual_describe",{section:target},"",{
        from:visualData, profile:false, inspectorTarget:target, trail:[frame],
        current:() => revision === inspection.stamp && visualTransformEpoch === epoch,
      });
    });
    holder.append(open);
  }
}

function showFormulaInspector(graph, specification = null, focusStep = null, inspection = null) {
  const portableFrame = inspection?.portableFrame ?? null;
  retirePortableInspector();
  portableInspectorFrame = portableFrame;
  portableInspectorOwner = portableFrame?.owner ?? null;
  const panel = el("studio-inspector");
  const profile = specification?.data_profile;
  const labels = {native:"Операция библиотеки, реализована в Go", domain:"Предметное правило, реализовано в Go",
    formula:"Вложенная формула", control:"Управляющая конструкция"};
  const input = el("studio-inspector-inputs"), output = el("studio-inspector-outputs");
  const shapes = el("studio-inspector-data"), source = el("studio-inspector-source");
  input.replaceChildren(); output.replaceChildren(); shapes.replaceChildren();
  source.hidden = !specification?.source;
  source.open = false;
  el("studio-inspector-code").textContent = specification?.source ?? "";
  showAcquisitionProfile(profile);
  const inputAnchors = new Map();
  const stepAnchors = new Map();
  const knownSteps = new Set(graph.steps.map(({id}) => id));
  const usage = inspectorUsageIndex(graph);
  function inspectorJump(ref, from) {
    const link = bindingReference(ref);
    if (!link) return null;
    const {scope,name} = link;
    const input = scope === "inputs";
    if (!(input ? inputAnchors.has(name) : knownSteps.has(name))) return null;
    return bindingJump(ref, from + ": " + (input ? "к входу " : "к шагу ") + name, () => {
      focusInspectorAnchor((input ? inputAnchors : stepAnchors).get(name), !input);
    });
  }
  inspectorFields(input,profile?.acquisition?.length ? "2. Входы основной формулы" : "Входы формулы",Object.entries(graph.inputs).map(([name,kind]) => [
    name, kind + (profile?.input_notes?.[name] ? " · " + profile.input_notes[name] : "")
  ]), inputAnchors);
  for (const [name,anchor] of inputAnchors) {
    anchor.nextElementSibling.append(inspectorUsage(usage,"inputs." + name,inspectorJump));
  }
  if (Array.isArray(profile?.polygon)) {
    inspectorHeading(input,"Значения polygon по умолчанию");
    const polygon = document.createElement("pre");
    polygon.textContent = JSON.stringify(profile.polygon,null,2);
    input.append(polygon);
  }
  const rows = graph.steps.map(step => {
    const row = document.createElement("li"), details = document.createElement("details");
    const summary = document.createElement("summary");
    summary.append(code(step.id), " · ", code(step.operation));
    stepAnchors.set(step.id, summary);
    details.open = false;
    const kind = document.createElement("p");
    kind.textContent = (labels[step.implementation] ?? "Операция") +
      " · " + (step.effect === "pure" ? "без внешних действий" : step.effect ?? "эффект не указан");
    details.append(summary,kind);
    if (step.summary) {
      const purpose = document.createElement("p");
      purpose.textContent = step.summary;
      details.append(purpose);
    }
    const args = specification?.arguments?.[step.id];
    if (args) {
      const label = document.createElement("p");
      label.textContent = Object.keys(args).length ? "Входы оператора: имя, тип и передаваемое выражение" : "Входных параметров нет.";
      const bindings = document.createElement("dl");
      for (const [name, arg] of Object.entries(args)) {
        const content = document.createDocumentFragment();
        const ref = typeof arg.expression === "string" && arg.expression.startsWith("$") ? arg.expression.slice(1) : null;
        content.append(arg.kind + " = ", inspectorJump(ref, "Источник порта " + name) ?? arg.expression);
        inspectorRow(bindings,name,content);
      }
      details.append(label,bindings);
    } else {
      fillPortBindings(details,graph.port_bindings?.[step.id],inspectorJump);
    }
    fillControlTargets(details,step.control,graph.control_targets?.[step.id],graph.port_bindings?.[step.id]);
    if (portableFrame) appendPortableInspectorLinks(details,step,portableFrame);
    else appendInspectedDirectCall(details,step,inspection);
    appendAssertExplanation(details, graph, step, inspectorJump);
    appendInspectorRunContext(details,graph,step,inspection);
    const kindOut = document.createElement("p");
    kindOut.append("Выход: ",code("$steps." + step.id + ": " + step.output));
    details.append(kindOut,inspectorUsage(usage,"steps." + step.id,inspectorJump));
    if (step.source) {
      const location = document.createElement("p");
      location.append("Исходник: ",code(step.source));
      details.append(location);
    }
    row.append(details);
    return row;
  });
  const outputAnchors = new Map();
  inspectorFields(output,"Выходы формулы",Object.entries(graph.outputs).map(([name,kind]) => {
    const detail = document.createDocumentFragment();
    const ref = graph.output_refs[name];
    detail.append(kind + " ← ", inspectorJump(ref, "Источник выхода " + name) ?? outputSourceLabel(ref));
    if (profile?.output_notes?.[name]) detail.append(" · " + profile.output_notes[name]);
    return [name, detail];
  }), outputAnchors);
  if (profile) {
    for (const [type,fields] of Object.entries(profile.record_types)) {
      inspectorFields(shapes,"Поля типа " + type,Object.entries(fields));
    }
    inspectorFields(shapes,"Вне формулы: получение и сохранение",Object.entries(profile.host_notes));
    inspectorFields(shapes,"Поля сохранённого JSON после обработки оболочкой",Object.entries(profile.saved_fields)
      .filter(([key]) => key !== "groups" || Object.hasOwn(graph.outputs,"groups")));
  }
  el("studio-inspector-summary").textContent = (profile ?
    "Ниже исполняемые подформулы источников, затем формула сверки реестра с её аргументами и выходами. " : "") +
    "Инспекция ничего не запускает.";
  if (portableFrame) showPortableInspectorLocation(shapes,portableFrame);
  el("studio-inspector-steps").replaceChildren(...rows);
  panel.hidden = false;
  if (!focusInspectorAnchor(outputAnchors.get(portableFrame?.focusOutput), false) &&
      !focusInspectorAnchor(stepAnchors.get(focusStep), true)) panel.focus();
}

function previewPNGBytes(text, output) {
  try {
    const png = JSON.parse(text)?.[output];
    const cap = 512 * 1024;
    if (typeof png !== "string" || png.length < 60 || png.length > 4 * Math.ceil(cap / 3) ||
        !/^[A-Za-z0-9+/]+={0,2}$/.test(png)) return null;
    const raw = atob(png);
    if (raw.length > cap || btoa(raw) !== png || !raw.startsWith("\x89PNG\r\n\x1a\n\0\0\0\x0dIHDR") ||
        !raw.endsWith("\0\0\0\0IEND\xaeB\x60\x82")) return null;
    return Uint8Array.from(raw, (character) => character.charCodeAt(0));
  } catch {
    return null;
  }
}

function previewBuiltInBinary(data, example, descriptor, sample) {
  try {
    const output = JSON.parse(data.outputs);
    const portEntries = Object.entries(descriptor.ports);
    if (!output || Array.isArray(output) || Object.keys(output).length !== portEntries.length ||
        Object.keys(data.graph.outputs).length !== portEntries.length ||
        Object.keys(data.graph.output_refs).length !== portEntries.length ||
        !portEntries.every(([name,[type,ref]])=>Object.hasOwn(output,name) &&
          data.graph.outputs[name] === type && data.graph.output_refs[name] === ref &&
          (type === "records" || type === "array" ? Array.isArray(output[name]) :
            type === "int64" && example === "maintenance-calendar-export" && name === "count" ?
              Number.isInteger(output.count) && output.count >= 0 && output.count <= 512 :
              type === "int64" && descriptor.xlsxPort && name === "exported_rows" ?
              Number.isSafeInteger(output[name]) && output[name] >= 0 && output[name] <= 2048 :
            type === "int64" && descriptor.docxPort && name === "count" ?
              Number.isSafeInteger(output.count) && output.count >= 1 && output.count <= 2048 :
            type === "bool" && descriptor.emlPort && name === "body_roundtrip_exact" ? output[name] === true :
            type === "object" && descriptor.emlPort && name === "media" ? output[name] && !Array.isArray(output[name]) &&
              typeof output[name] === "object" && Object.keys(output[name]).join(",") === "media_type" && output[name].media_type === "text/plain" :
            type === "object" && descriptor.pcmPort ? output[name] && !Array.isArray(output[name]) &&
              typeof output[name] === "object" : typeof output[name] === "string"))) return null;
    if (example === "geojson-point-collection-filter") {
      const collection = output.collection;
      if (collection.length > descriptor.cap ||
          !collection.startsWith('{"type":"FeatureCollection","features":[') ||
          !collection.endsWith("]}")) return null;
      const bytes = new TextEncoder().encode(collection);
      return bytes.length <= descriptor.cap ? bytes : null;
    }
    if (example === "geojson-polygon-filter") {
      const polygon = output.polygon;
      if (polygon.length < 3 || polygon.length > 64 || !polygon.every(point =>
        point && !Array.isArray(point) && Object.keys(point).length === 2 &&
        Object.hasOwn(point,"lon_e6") && Object.hasOwn(point,"lat_e6") &&
        Number.isInteger(point.lon_e6) && Math.abs(point.lon_e6) <= 180000000 &&
        Number.isInteger(point.lat_e6) && Math.abs(point.lat_e6) <= 90000000)) return null;
      // Only these independently bounded E6 integers are encoded again.
      // Never export accepted records or coerce their possibly large integers.
      const bytes = new TextEncoder().encode(JSON.stringify(polygon,null,2) + "\n");
      return bytes.length <= descriptor.cap ? bytes : null;
    }
    if (descriptor.emlPort) {
      const text = output[descriptor.emlPort];
      if (text.length > descriptor.cap || !text.endsWith("\r\n")) return null;
      const lines = text.slice(0,-2).split("\r\n");
      if (lines.some(line => line.length > 76 || /[^\x20-\x7e]/.test(line))) return null;
      const headerEnd = lines.indexOf("");
      if (headerEnd < 4 || !/^Subject: =\?UTF-8\?B\?[A-Za-z0-9+/]+={0,2}\?=$/.test(lines[0]) ||
          !lines.slice(1,headerEnd-3).every(line=>/^ =\?UTF-8\?B\?[A-Za-z0-9+/]+={0,2}\?=$/.test(line)) ||
          lines[headerEnd-3] !== "MIME-Version: 1.0" || lines[headerEnd-2] !== "Content-Type: text/plain; charset=UTF-8" ||
          lines[headerEnd-1] !== "Content-Transfer-Encoding: base64") return null;
      const payload = lines.slice(headerEnd+1);
      if (!payload.every((line,i)=>line.length % 4 === 0 &&
          (i+1 === payload.length ? /^[A-Za-z0-9+/]+={0,2}$/.test(line) : line.length === 76 && /^[A-Za-z0-9+/]+$/.test(line)))) return null;
      return new TextEncoder().encode(text);
    }
    if (descriptor.calendarPort) {
      const text = output[descriptor.calendarPort];
      if (text.length > descriptor.cap ||
          !text.startsWith("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//AtomLoom//Local Calendar//EN\r\n") ||
          !text.endsWith("END:VCALENDAR\r\n") || /[\r\n]/.test(text.replaceAll("\r\n",""))) return null;
      if (example === "maintenance-calendar-export" &&
          text.split("\r\n").filter(line => line === "BEGIN:VEVENT").length !== output.count) return null;
      const bytes = new TextEncoder().encode(text);
      return bytes.length <= descriptor.cap ? bytes : null;
    }
    if (example === "typed-xml-export") {
      if (!output.xml || output.xml.length > descriptor.cap) return null;
      const bytes = new TextEncoder().encode(output.xml);
      return bytes.length <= descriptor.cap ? bytes : null;
    }
    if (descriptor.docxPort) {
      const paragraphs = JSON.parse(sample).paragraphs;
      if (!Array.isArray(paragraphs) || paragraphs.length !== output.count ||
          output.reviewed_paragraphs.length !== output.count || paragraphs.some((text,i) => {
            const row = output.reviewed_paragraphs[i];
            return typeof text !== "string" || !row || Array.isArray(row) || typeof row !== "object" ||
              Object.keys(row).sort().join(",") !== "index,text" || row.index !== i || row.text !== text;
          })) return null;
    }
    const base64 = output[descriptor.pcmPort ?? descriptor.xlsxPort ?? descriptor.docxPort ?? "data"];
    if (base64.length > 4 * Math.ceil(descriptor.cap / 3) || !/^[A-Za-z0-9+/]*={0,2}$/.test(base64)) return null;
    const raw = atob(base64);
    if (raw.length > descriptor.cap || btoa(raw) !== base64) return null;
    if (descriptor.pcmPort && (raw.length < 46 || !raw.startsWith("RIFF") || raw.slice(8,12) !== "WAVE")) return null;
    if (example === "utf16-tsv-export" && raw.length % 2) return null;
    if ((example === "zip-text-bundle" || descriptor.xlsxPort || descriptor.docxPort) && !raw.startsWith("PK\x03\x04")) return null;
    return Uint8Array.from(raw, character => character.charCodeAt(0));
  } catch {
    return null;
  }
}

function clearKirovLocalSummary(prefix = "kirov-local") {
  el(prefix + "-summary").hidden = true;
  el(prefix + "-summary-scope").textContent = "";
  el(prefix + "-summary-groups").replaceChildren();
}

function renderKirovLocalSummary(value, privateRun = false) {
  const prefix = privateRun ? "kirov-private" : "kirov-local";
  clearKirovLocalSummary(prefix);
  const keys = (object, expected) => object !== null && typeof object === "object" && !Array.isArray(object) &&
    Object.keys(object).sort().join(",") === expected;
  const price = (s) => typeof s === "string" && /^[1-9][0-9]{0,18}$/.test(s) &&
    (s.length < 19 || s <= "9223372036854775807");
  if (kirovMode || !keys(value,"coverage,new,price_changes,profile,schema,unobserved") ||
      value.schema !== 1 || value.coverage !== "partial_saved_cards" ||
      !["two_saved_cards","saved_card_batch"].includes(value.profile)) return;
  const names = new Map([["m2bomber","M2Bomber"],["mirkvartir","МирКвартир"]]);
  const sections = [
    ["new","Новые наблюдения",false],
    ["price_changes","Изменение цены",true],
    ["unobserved","Не наблюдались",false]
  ];
  for (const [key, , changed] of sections) {
    const group = value[key];
    if (!keys(group,"rows,total") || !Number.isSafeInteger(group.total) || group.total < 0 || group.total > 256 ||
        !Array.isArray(group.rows) || group.rows.length !== Math.min(group.total,10) ||
        !group.rows.every(row => keys(row,changed ? "after_price_rub,before_price_rub,source" : "price_rub,source") &&
          names.has(row.source) && (changed ? price(row.before_price_rub) && price(row.after_price_rub) &&
            row.before_price_rub !== row.after_price_rub : price(row.price_rub)))) return;
  }
  const parent = el(prefix + "-summary-groups");
  const rub = (s) => s.replace(/\B(?=(\d{3})+(?!\d))/g,"\u00a0") + "\u00a0₽";
  for (const [key,title,changed] of sections) {
    const group = value[key];
    const box = document.createElement("section");
    const heading = document.createElement("h5");
    heading.textContent = title + ": " + group.total;
    box.append(heading);
    const detail = document.createElement("p");
    detail.className = "hint";
    if (!group.total) {
      detail.textContent = "Нет записей.";
      box.append(detail);
    } else {
      if (group.rows.length < group.total) {
        detail.textContent = "Показано " + group.rows.length + " из " + group.total + (privateRun ? "." : ". Все записи доступны в JSON.");
        box.append(detail);
      }
      const list = document.createElement("ul");
      for (const row of group.rows) {
        const item = document.createElement("li");
        item.textContent = names.get(row.source) + ": " +
          (changed ? rub(row.before_price_rub) + " → " + rub(row.after_price_rub) : rub(row.price_rub));
        list.append(item);
      }
      box.append(list);
    }
    parent.append(box);
  }
  el(prefix + "-summary-scope").textContent = (value.profile === "saved_card_batch" ? "Пакет сохранённых карточек. " : "Две сохранённые карточки. ") +
    "Покрытие частичное. «Не наблюдались» не означает, что объект продан или удалён." +
    (privateRun ? "" : " Полный результат доступен в JSON.");
  el(prefix + "-summary").hidden = false;
  return true;
}

const KIROV_BATCH_SNAPSHOT_ID = "kirov-saved-card-batch";
const KIROV_BATCH_SNAPSHOT_PLAN = "6cd8275790a80d7013ceda0c56d7e63a7fc2bbe3ea1c6d67171a5ae3fe67dbd6";

function reviewedKirovBatchSnapshot(hash) {
  return hash === KIROV_BATCH_SNAPSHOT_PLAN && location.hash === "#" + KIROV_BATCH_SNAPSHOT_ID &&
    el("builtin-example").value === KIROV_BATCH_SNAPSHOT_ID &&
    formula.value === BUILTIN_EXAMPLES.get(KIROV_BATCH_SNAPSHOT_ID)?.formula;
}

function renderKirovSnapshot(data) {
  const span = data.next_snapshot_span;
  const batch = reviewedKirovBatchSnapshot(data.hash);
  const pair = localStageContract && formula.value === localStageContract.source && data.hash === localStageContract.hash;
  if (kirovMode || (!batch && !pair) || data.bundle !== true ||
      data.graph.outputs.next_snapshot !== "records" ||
      data.graph.output_refs.next_snapshot !== (batch ? "steps.next_snapshot" : "steps.snapshot_next") ||
      !Array.isArray(span) || span.length !== 2 || !span.every(Number.isSafeInteger) ||
      span[0] < 0 || span[1] - span[0] < 2 || span[1] - span[0] > 256*1024) return;
  const raw = new TextEncoder().encode(data.outputs);
  const [start,end] = span;
  if (end > raw.length || raw[start] !== 91 || raw[end-1] !== 93) return;
  previewKirovSnapshot = {bytes:raw.slice(start,end),batch,revision,hash:data.hash,source:formula.value,sample:inputs.value};
  el("download-kirov-next-snapshot").hidden = false;
  el("download-kirov-next-snapshot").disabled = false;
}

const stockSVGPlans = new Set([
  "1789cc613b70034fc3cc93df0255c221f166acec2f907bbcb672c85eacba1569",
  "a92a953483f0d30fe344337825e9aca775e96c9668d87083921d3fcb7be8f247",
]);
const stockSVGButton = el("download-preview-stock-svg");
let stockSVG = null;

function stockPointSVG(text) {
  if (text.length > 256*1024 || /[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/u.test(text)) return false;
  let i = 0;
  const exact = (s) => text.startsWith(s,i) && !!(i+=s.length);
  function match(re) {
    re.lastIndex = i;
    const out = re.exec(text);
    if (out) i = re.lastIndex;
    return out;
  }
  // Generated stock XML only. No parsing/mounting of arbitrary active markup:
  // entities are admitted in text only, and every attribute is literal or decimal.
  const chars = /(?:[^<&]|&(?:amp|lt|gt|#34|#39|#x9|#xA|#xD);)*/y;
  const escaped = () => { const hit = match(chars); return hit && !hit[0].includes("]]>"); };
  const root = match(/<svg xmlns="http:\/\/www\.w3\.org\/2000\/svg" width="([1-9]\d{2,3})" height="([1-9]\d{2,3})" viewBox="0 0 ([1-9]\d{2,3}) ([1-9]\d{2,3})" role="img"><title>/y);
  if (!root || root[1]!==root[3] || root[2]!==root[4]) return false;
  const w = Number(root[1]), h = Number(root[2]), right = w-32, bottom = h-62;
  if (w<560 || w>1600 || h<220 || h>1200 || !escaped() ||
      !exact("</title><desc>Observed points only; no values are inferred between observations.") ||
      !escaped() || !exact('</desc><rect width="100%" height="100%" fill="#ffffff"/><g font-family="sans-serif" fill="#172334">')) return false;
  for (const [x,y,font,available] of [[12,28,18,w-24],[150,51,13,right-150],[150,h-12,13,right-150]]) {
    if (!exact('<text x="'+x+'" y="'+y+'" font-size="'+font+'"')) return false;
    if (text.startsWith(' textLength=',i) && !exact(' textLength="'+available+'" lengthAdjust="spacingAndGlyphs"')) return false;
    if (!exact(">") || !escaped() || !exact("</text>")) return false;
  }
  if (!exact('<line x1="150" y1="68" x2="150" y2="'+bottom+'" stroke="#53657a"/><line x1="150" y1="'+bottom+'" x2="'+right+'" y2="'+bottom+'" stroke="#53657a"/>')) return false;
  const tick = /<text x="(0|[1-9]\d{0,3})" y="(0|[1-9]\d{0,3})" font-size="12" text-anchor="(start|middle|end)">((?:0|-?[1-9]\d{0,18}))<\/text>/y;
  function validInt(s) {
    const n = BigInt(s);
    return n >= -9223372036854775808n && n <= 9223372036854775807n;
  }
  let values = 0, times = 0, t;
  let priorValue = null, priorTime = null, firstAnchor = "";
  while ((t=match(tick)) !== null) {
    const x=Number(t[1]), y=Number(t[2]);
    if (!validInt(t[4])) return false;
    if (x===140 && y>=72 && y<=bottom+4 && t[3]==="end") {
      if (times || ++values>2 || (priorValue!==null && BigInt(t[4])<=priorValue)) return false;
      priorValue=BigInt(t[4]);
    } else {
      if (x<150 || x>right || y!==bottom+20 || ++times>2 ||
          (times===1 ? !((t[3]==="start" && x===150) || (t[3]==="middle" && x===150+Math.floor((right-150)/2))) :
           firstAnchor!=="start" || t[3]!=="end" || x!==right || BigInt(t[4])<=priorTime)) return false;
      if (times===1) firstAnchor=t[3];
      priorTime=BigInt(t[4]);
    }
  }
  if (!values || !times || (times===1 && firstAnchor!=="middle")) return false;
  let point, count=0, previousX=0;
  const circle = /<circle cx="([1-9]\d{0,3})" cy="([1-9]\d{0,3})" r="4" fill="#2165a3"><title>/y;
  while ((point=match(circle)) !== null) {
    const x=Number(point[1]), y=Number(point[2]);
    if (++count>64 || x<150 || x>right || x<previousX || y<68 || y>bottom ||
        !escaped() || !exact("</title></circle>")) return false;
    previousX=x;
  }
  return count>0 && (count===1)===(times===1) && exact("</g></svg>") && i===text.length;
}

function clearStockSVG() {
  stockSVG = null;
  stockSVGButton.hidden = true;
}

function armStockSVG(data, ticket) {
  if (!ticket || !stockSVGPlans.has(data.hash) || ticket.revision!==revision ||
      ticket.source!==formula.value || ticket.sample!==inputs.value || ticket.route!==location.hash ||
      kirovMode || localDocumentStaged || data.plain_text_output!=="svg" ||
      typeof data.outputs!=="string" || data.outputs.length > REQUEST_LIMIT) return;
  const bytes=plainTextPreviewBytes(data.outputs,data.graph.outputs,"svg");
  if (!bytes || !stockPointSVG(new TextDecoder("utf-8",{fatal:true}).decode(bytes))) return;
  stockSVG={...ticket,bytes,hash:data.hash};
  stockSVGButton.hidden=false;
}

stockSVGButton.addEventListener("click",() => {
  const s=stockSVG;
  if (!s || controller!==null || result.hidden || kirovMode || localDocumentStaged || s.revision!==revision ||
      s.source!==formula.value || s.sample!==inputs.value || s.route!==location.hash ||
      s.hash!==el("hash").textContent || stockSVGButton.hidden) return;
  downloadBinaryPreview(s.bytes,"application/octet-stream","atomloom-observed-price.svg");
});
window.addEventListener("hashchange",clearStockSVG);
importer.addEventListener("change",clearStockSVG);
el("studio-import-workspace").addEventListener("change",clearStockSVG);
el("builtin-example").addEventListener("change",clearStockSVG);

function plainTextPreviewBytes(raw, outputs, name) {
  if (typeof name !== "string" || !STARTER_ID.test(name) || outputs[name] !== "string" ||
      Object.values(outputs).filter(kind => kind === "string").length !== 1) return null;
  const names = Object.keys(outputs);
  try {
    const result = JSON.parse(raw);
    if (!result || Array.isArray(result) || typeof result !== "object" ||
        Object.keys(result).length !== names.length || !names.every(k => Object.hasOwn(result,k))) return null;
    const text = result[name];
    if (typeof text !== "string" || text.length > 256*1024 || text.includes("\u0000")) return null;
    // TextEncoder substitutes unmatched UTF-16 surrogates. Refuse, don't transform.
    for (let i = 0; i < text.length; i++) {
      const point = text.charCodeAt(i);
      if (point >= 0xd800 && point <= 0xdbff) {
        const low = text.charCodeAt(++i);
        if (!(low >= 0xdc00 && low <= 0xdfff)) return null;
      } else if (point >= 0xdc00 && point <= 0xdfff) return null;
    }
    const bytes = new TextEncoder().encode(text);
    return bytes.length <= 256*1024 ? bytes : null;
  } catch { return null; }
}

function render(data, mode, wantsCompletion = false, allowPlainText = false, slotPreviewEpoch, jpegPreviewEpoch, runContextTicket = null) {
  const execute = mode === "preview";
  if (typeof data.hash !== "string" || typeof data.canonical !== "string" ||
      !data.graph || typeof data.graph.inputs !== "object" ||
      !isPortMap(data.graph.outputs) || !isPortMap(data.graph.output_refs) || !Array.isArray(data.graph.steps) ||
      (execute && typeof data.outputs !== "string")) {
    throw new Error("Unexpected response from the Studio server.");
  }
  if (mode === "inspect") {
    if (typeof data.contract_json !== "string" || !data.contract_json) {
      throw new Error("Studio did not return the requested formula contract.");
    }
    contractText.value = data.contract_json;
    contractPanel.hidden = false;
    if (typeof data.authored_input_schema_json === "string" && data.authored_input_schema_json) {
      authoredInputText.value = data.authored_input_schema_json;
      authoredInputPanel.hidden = false;
    }
  }
  fillPorts(el("graph-inputs"), data.graph.inputs);
  loadSamplePorts(data.graph.inputs);
  if (mode === "inspect" && !kirovMode) {
    loadSampleTextPorts(data.graph,data.hash,data.canonical);
    armListingJPEG(data);
    armSamePhoto(data);
  }
  fillSteps(el("graph-steps"), data.graph.steps, data.graph.control_targets, data.graph.port_bindings);
  fillPorts(el("graph-outputs"), data.graph.outputs, data.graph.output_refs);
  setupTrace(data.graph);
  el("hash").textContent = data.hash;
  canonical = data.bundle === true ? (typeof data.portable === "string" ? data.portable : "") : data.canonical;
  download.disabled = canonical === "";
  selectCanonical.disabled = canonical === "";
  if (typeof data.outputs === "string") {
    result.textContent = data.outputs;
    if (execute && allowPlainText) renderSlotTimeline(data,slotPreviewEpoch);
    if (typeof data.kirov_count === "number") renderKirovCards(data.outputs);
    else {
      const fixedDiff = BUILTIN_EXAMPLES.get("declared-api-field-diff");
      const comparison = execute && el("builtin-example").value === "declared-api-field-diff" &&
        formula.value === fixedDiff?.formula ? declaredFieldTable(data.outputs) : null;
      renderRecordPreview(comparison ?? data.record_tables);
    }
    if (wantsCompletion) {
      let completion = null;
      const open = execute && allowPlainText && !kirovMode && currentInspectorRunTicket(runContextTicket) ?
        (id,kind) => openCompletedInspector(data.graph,completion,id,kind) : null;
      const kinds = renderPreviewCompletion(data.trace,data.graph.steps,open);
      if (open && kinds) {
        completion = {graph:data.graph,revision,ticket:runContextTicket,kinds};
        traceOutputCompletion = completion;
      }
    }
    result.hidden = false;
    selectPreview.hidden = false;
    downloadPreview.hidden = false;
    if (allowPlainText && execute && !kirovMode && /^[0-9a-f]{64}$/.test(data.hash)) {
      const bytes = plainTextPreviewBytes(data.outputs,data.graph.outputs,data.plain_text_output);
      if (bytes !== null) {
        previewPlainText = {bytes,revision,hash:data.hash,source:formula.value,sample:inputs.value};
        downloadPlainText.title = "Выход: " + data.plain_text_output;
        downloadPlainText.hidden = false;
        downloadPlainText.disabled = false;
      }
    }
    if (execute) {
      renderKirovLocalSummary(data.kirov_local_summary);
      renderKirovSnapshot(data);
    }
    const pngExample = el("builtin-example").value;
    const binaryDescriptor = binaryGalleryDownloads.get(pngExample);
    if (execute && binaryDescriptor && (!(binaryDescriptor.pcmPort || binaryDescriptor.xlsxPort || binaryDescriptor.emlPort || binaryDescriptor.docxPort) || allowPlainText) &&
        (!binaryDescriptor.plan || data.hash === binaryDescriptor.plan) && /^[0-9a-f]{64}$/.test(data.hash) &&
        formula.value === BUILTIN_EXAMPLES.get(pngExample)?.formula) {
      const bytes = previewBuiltInBinary(data,pngExample,binaryDescriptor,inputs.value);
      if (bytes !== null) {
        previewBinary = {example:pngExample,bytes,revision,hash:data.hash,source:formula.value,sample:inputs.value};
        el(binaryDescriptor.button).hidden = false;
        el(binaryDescriptor.button).disabled = false;
      }
    }
    const pngDescriptor = pngGalleryDownloads.get(pngExample);
    if (execute && pngDescriptor && formula.value === BUILTIN_EXAMPLES.get(pngExample)?.formula &&
        (pngExample !== ORIENTED_JPEG_GALLERY || jpegPreviewEpoch === orientedJPEGRouteEpoch)) {
      const bytes = previewPNGBytes(data.outputs,pngDescriptor.output);
      if (bytes !== null) {
        previewPNG = {bytes,filename:pngDescriptor.filename,example:pngExample,route:location.hash,revision,sample:inputs.value,jpegPreviewEpoch};
        el("download-preview-png").hidden = false;
        el("download-preview-png").disabled = false;
      }
    }
    resultPlaceholder.hidden = true;
  }
  empty.hidden = true;
  analysis.hidden = false;
  const houseMessage = execute ? houseRunMessage(data.house_run_summary) : "";
  if (houseMessage) {
    houseRunSummary.textContent = houseMessage;
    houseRunSummary.hidden = false;
  }
  status.textContent = houseMessage || (execute ? "Preview completed."
    : mode === "check-inputs" ? "Sample types checked. No steps ran." : "Formula inspected.");
}

const MEASURE_COUNTERS = [
  ["step_budget_used", "Logical step budget used"],
  ["native_calls", "Native calls"],
  ["cache_hits", "Cache hits"],
  ["output_byte_budget_used", "Charged output byte budget used"],
];

function renderMeasurement(data) {
  if (!data || data.schema !== 1 || Object.keys(data).length !== MEASURE_COUNTERS.length + 1 ||
      MEASURE_COUNTERS.some(([key]) => !Number.isSafeInteger(data[key]) || data[key] < 0)) {
    throw new Error("Unexpected measurement response");
  }
  const rows = [];
  for (const [key, label] of MEASURE_COUNTERS) {
    const term = document.createElement("dt");
    const value = document.createElement("dd");
    term.textContent = label;
    value.textContent = String(data[key]);
    rows.push(term, value);
  }
  el("measure-counters").replaceChildren(...rows);
  el("measure-result").hidden = false;
  status.textContent = "Measured one pure run. No result values shown.";
}

function describeError(error) {
  const input = error.input_issue;
  if (error.stage === "inputs" && input && typeof input.field === "string" &&
      /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(input.field) &&
      ["array", "bool", "int64", "money", "null", "object", "records", "string"].includes(input.expected_kind)) {
    if (input.issue === "missing") return 'Missing sample input "' + input.field + '" (expected ' + input.expected_kind + ").";
    if (input.issue === "wrong_type") return 'Sample input "' + input.field + '" must be ' + input.expected_kind + ".";
  }
  const pieces = [error.code];
  if (typeof error.stage === "string" && error.stage !== "") {
    pieces.push("Stage: " + error.stage);
  }
  if (typeof error.node === "string" && error.node !== "") {
    pieces.push("Node: " + error.node);
  }
  return pieces.join(" · ");
}

async function submitKirov(requested, submitter) {
  const live = requested === "kirov-execute";
  const saved = requested === "kirov-saved";
  cancelCurrent();
  const stamp = revision;
  const current = new AbortController();
  controller = current;
  previewSubmitter = submitter;
  cancelPreview.disabled = false;
  analysisPanel.setAttribute("aria-busy", "true");
  previewRequestStatus.textContent = live ? "Запускаю формулу…" : saved ? "Читаю местный реестр…" : "Проверяю формулу…";
  if (live) setLivePreviewStatus("Ожидаю ответа…");
  previewTimer = window.setTimeout(() => {
    if (revision === stamp) cancelCurrent("Studio не получила ответ. Проверь сохранённое перед повтором.");
  },live ? 41000 : PREVIEW_WAIT_MS);
  try {
    const response = await fetch("/api/kirov-houses", {
      method:"POST", credentials:"same-origin", redirect:"error",
      headers:{"Content-Type":"application/json"},
      body:JSON.stringify({op:live ? "execute" : saved ? "inspect-saved" : "inspect", formula:formula.value}),
      signal:current.signal,
    });
    if (revision !== stamp) return;
    if (!response.ok) {
      const error = await response.json();
      if (revision === stamp) showError(error.diagnostic ?? "Не удалось проверить формулу или прочитать реестр.", {editor:"formula"});
      return;
    }
    if (live) {
      const completed = await readLivePreview(response, stamp, true);
      if (!completed || revision !== stamp) return;
      if (completed.error) {
        const message = completed.error.code === "conflict" ? "Формула уже запущена в другой вкладке." :
          "Не удалось завершить обновление. Проверь сохранённый реестр перед повторной попыткой.";
        setLivePreviewStatus(message);
        showError(message);
        return;
      }
      render(completed.result,"preview");
      const message = "Реестр обновлён. Объявлений: " + completed.result.kirov_count + ".";
      status.textContent = message;
      setLivePreviewStatus(message);
    } else {
      const data = await response.json();
      if (revision !== stamp) return;
      render(data,"inspect");
      if (requested === "inspect") showFormulaInspector(data.graph,data.details);
      status.textContent = saved ?
        (data.kirov_count < 0 ? "Сохранённого реестра пока нет." : "Сохранённый реестр: " + data.kirov_count + " объявлений. Запросов к сайтам не было.") :
        "Формула проверена. Запросов к сайтам не было.";
    }
  } catch (error) {
    if (revision === stamp && error.name !== "AbortError") showError(live ?
      "Studio не получила итог запуска. Проверь сохранённый реестр перед повтором." : "Не удалось прочитать ответ Studio.");
  } finally {
    if (revision === stamp) {
      settlePreviewRequest();
      previewRequestStatus.textContent = "";
    }
  }
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const requested = event.submitter?.value;
  const sampleFormRevision = sampleFieldRevision;
  const runContextTicket = {route:location.hash,routeEpoch:inspectedPinRouteEpoch};
  const previewModeTicket = requested === "inspect" ? {
    source:formula.value, inputs:inputs.value, route:location.hash, epoch:previewModeEpoch, routeEpoch:inspectedPinRouteEpoch,
  } : null;
  if ((requested === "preview-values" && previewValueAction.disabled) ||
      (requested === "preview-if" && previewBranchAction.disabled)) return;
  if (kirovMode) {
    if (controller !== null) return;
    if (requested === "kirov-execute" || requested === "kirov-saved" || requested === "inspect" || requested === "check-formula" || !requested) {
      await submitKirov(requested,event.submitter);
    }
    return;
  }
  const streaming = requested === "preview-stream";
  const wantsPlainText = requested === "preview";
  const wantsStepValues = requested === "preview-values";
  const wantsStepDetail = requested === "preview-step-detail";
  const detailContract = wantsStepDetail ? stepDetailContract : null;
  const detailID = wantsStepDetail ? stepDetailSelect.value : "";
  if (wantsStepDetail && (!detailContract || detailContract.source !== formula.value ||
      !detailContract.ids.includes(detailID) || localDocumentStaged)) return;
  const wantsChart = requested === "preview-chart-layout";
  const chartContract = wantsChart ? chartLayoutContract : null;
  const chartOutput = wantsChart ? chartLayoutOutput.value : "";
  if (wantsChart && (!chartContract || chartContract.source !== formula.value ||
      !chartContract.outputs.includes(chartOutput) || localDocumentStaged)) return;
  const wantsPNGPair = requested === "preview-png-pair";
  const pngPairOverlay = wantsPNGPair ? pngPairStaged : null;
  if (wantsPNGPair && (!pngPairOverlay || pngPairOverlay.review !== currentPNGPair() ||
      pngPairOverlay.editorInputs !== inputs.value)) return;
  const wantsWAVMono = requested === "preview-wav-mono";
  const wavOverlay = wantsWAVMono ? wavMonoOverlay : null;
  if (wantsWAVMono && (!wavOverlay || wavOverlay.review !== currentWAVMono() || wavOverlay.before !== inputs.value)) return;
  const wantsKirovPrivate = requested === "preview-kirov-private";
  const privateOverlay = wantsKirovPrivate ? kirovPrivateOverlay : null;
  if (wantsKirovPrivate && (!privateOverlay || !kirovPrivatePanel.open || privateOverlay.review !== currentKirovPrivate() ||
      privateOverlay.editorInputs !== inputs.value || localDocumentStaged)) return;
  const wantsIF = requested === "preview-if";
  const mode = streaming || wantsStepValues || wantsIF || wantsStepDetail || wantsChart || wantsPNGPair || wantsWAVMono || wantsKirovPrivate ? "preview" :
    requested === "sample-fields" ? "check-inputs" :
    requested === "preview" || requested === "check-inputs" || requested === "measure" ? requested : "inspect";
  if (localDocumentStaged && mode !== "inspect" && requested !== "preview") {
    previewRequestStatus.textContent = "Подставленный " + localDocumentStaged + " отправляется только кнопкой Preview.";
    return;
  }
  const execute = mode === "preview";
  const measuring = mode === "measure";
  const gpxOverlay = requested === "preview" && gpxFileOverlay?.review === currentGPXFile() &&
    gpxFileOverlay.before === inputs.value ? gpxFileOverlay : null;
  const overlay = requested === "preview" && epubStaged?.review === currentEPUB() &&
    epubStaged.before === inputs.value ? epubStaged : null;
  const wantsCompletion = execute && !overlay && !gpxOverlay && !streaming && !wantsStepValues && !wantsIF && !wantsStepDetail && !wantsChart && !wantsPNGPair && !wantsWAVMono && !wantsKirovPrivate && el("preview-trace").checked;
  const candidateJPEG = listingJPEGOverlay;
  const stagedJPEG = requested === "preview" && !gpxOverlay && !overlay && !localDocumentStaged &&
    candidateJPEG?.review === currentListingJPEG() && candidateJPEG.revision === revision &&
    candidateJPEG.before === inputs.value && listingJPEGPanel.open ? candidateJPEG : null;
  const candidateSamePhoto = samePhotoOverlay;
  const stagedSamePhoto = requested === "preview" && !gpxOverlay && !overlay && !localDocumentStaged &&
    candidateSamePhoto?.review === currentSamePhoto() && candidateSamePhoto.revision === revision &&
    candidateSamePhoto.before === inputs.value && samePhotoPanel.open ? candidateSamePhoto : null;
  if (stagedSamePhoto && wantsCompletion) {
    samePhotoStatus.textContent = "Перед Preview с файлами выключите показ завершённых шагов.";
    return;
  }
  if (stagedJPEG && wantsCompletion) {
    listingJPEGStatus.textContent = "Перед Preview с подставленным JPEG выключите показ завершённых шагов.";
    return;
  }
  const customOverlay = requested === "preview" ? currentCustomStringOverlay() : null;
  if (customOverlay && (wantsCompletion || gpxOverlay || overlay || stagedJPEG || stagedSamePhoto ||
      wavOverlay || pngPairOverlay || privateOverlay)) {
    sampleTextStatus.textContent = "Подстановка ждёт обычный Preview без трассировки и других файлов.";
    return;
  }
  // Ordinary Preview asks for an optional text view; the raw outputs are unchanged.
  const ordinaryCarry = requested === "preview" && !streaming && !wantsCompletion &&
    !customOverlay && !gpxOverlay && !overlay && !stagedJPEG && !stagedSamePhoto && !privateOverlay && !wavOverlay && !pngPairOverlay && !genericCarrySpecialScope();
  const replacing = controller !== null;
  if (!replacing) previewRequestStatus.textContent = "";
  if (!customOverlay) cancelCurrent("Previous request discarded.");
  if (wantsStepDetail) showStepDetailPicker(detailContract,detailID);
  if (wantsChart) showChartLayoutPicker(chartContract,chartOutput);
  const sample = mode === "inspect" ? "" : privateOverlay?.sample ?? wavOverlay?.sample ?? pngPairOverlay?.sample ?? overlay?.sample ?? gpxOverlay?.sample ?? stagedJPEG?.sample ?? stagedSamePhoto?.sample ?? customOverlay?.sample ?? inputs.value;
  if (new Blob([formula.value]).size > FORMULA_LIMIT) {
    showError("Текст формулы превышает 256 КиБ.", {editor: "formula"});
    return;
  }
  if (new Blob([sample]).size > INPUT_LIMIT) {
    showError("Sample inputs JSON exceeds 512 KiB.", {editor: "inputs"});
    return;
  }
  if ((mode === "check-inputs" || measuring) && sample.trim() === "") {
    showError("Enter sample inputs JSON. Use {} if the formula needs no inputs.", {editor: "inputs"});
    return;
  }
  const body = JSON.stringify(measuring ? {formula: formula.value, inputs: sample}
    : {formula: formula.value, inputs: sample, execute, ...(streaming && {parallel_trace:"branches_v1"}), ...(wantsCompletion && {trace: "top_level"}), ...(wantsStepValues && {step_values: true}),
      ...(wantsStepDetail && {step_detail:{id:detailID,expected_plan:detailContract.hash,
        ...(detailContract.bundleHash && {expected_bundle:detailContract.bundleHash})}}), ...(wantsIF && {if_branches: true}),
      ...(wantsChart && {chart_layout:{output:chartOutput,expected_plan:chartContract.hash}}),
      ...(wantsPNGPair && {png_pair_sample_plan:pngPairOverlay.review.pin}),
      ...(wantsWAVMono && {wav_mono_sample_plan:wavOverlay.review.pin}),
      ...(wantsKirovPrivate && {kirov_batch_sample_plan:privateOverlay.review.pin}),
      ...(privateOverlay?.photoScope && {kirov_batch_photo_scope:true}),
      ...(gpxOverlay ? {gpx_sample_plan:gpxOverlay.review.pin,gpx_sample_bundle:"9c9cd8d336416eb502bbd018a3016795e6de8dc968391de38868f4e98b2f4731"} : overlay ? {epub_sample_plan:overlay.review.pin} : wantsPlainText && !customOverlay ? {plain_text_export:true} : {}), ...(mode === "inspect" && {contract: true}), ...(requested === "sample-fields" && {sample_fields: true})});
  if (new Blob([body]).size > REQUEST_LIMIT) {
    showError("The combined request exceeds 1 MiB. Shorten the sample or formula.");
    return;
  }
  if (customOverlay) {
    if (!takeCustomStringOverlay(customOverlay)) return;
    cancelCurrent("Previous request discarded.");
  }
  const requestRevision = revision;
  const jpegPreviewEpoch = requested === "preview" ? orientedJPEGRouteEpoch : null;
  const transferTicket = requested === "preview" && !wantsCompletion && !gpxOverlay && !overlay && !localDocumentStaged && !stagedJPEG && !stagedSamePhoto && !customOverlay ?
    {revision:requestRevision, source:formula.value, sample, route:location.hash} : null;
  const tableCapture = ordinaryCarry && wantsPlainText && sample === inputs.value ?
    {revision:requestRevision,epoch:selectedTableEpoch,source:formula.value,sample,route:location.hash} : null;
  const candidateCarry = ordinaryCarry && sample === inputs.value ?
    {revision:requestRevision,epoch:carryRouteEpoch,source:formula.value,sample,route:location.hash} : null;
  const runEvidenceTicket = requested === "preview" && wantsCompletion &&
    !genericCarrySpecialScope() && !customOverlay && !gpxOverlay && !overlay &&
    !stagedJPEG && !stagedSamePhoto && !privateOverlay && !wavOverlay && !pngPairOverlay &&
    sample === inputs.value ? {revision:requestRevision,source:formula.value,sample,
      route:location.hash,routeEpoch:inspectedPinRouteEpoch} : null;
  const listingThumbnailPreviewTicket = stagedJPEG ?
    {revision:requestRevision,source:formula.value,sample:inputs.value,submittedSample:sample,route:location.hash} : transferTicket;
  if (stagedJPEG) listingJPEGStatus.textContent = "JPEG используется только для этого запуска. Для следующего запуска подставьте его снова.";
  const photoUse = stagedSamePhoto ? {review:stagedSamePhoto.review} : null;
  if (photoUse) {
    samePhotoUse = photoUse; // Deliberately arm after cancelCurrent consumed the overlay.
    samePhotoStatus.textContent = "Подстановка использована. Для следующего Preview выберите файлы снова.";
    syncSamePhoto();
  }
  const slotPreviewEpoch = slotTimelineEpoch;
  const current = new AbortController();
  controller = current;
  previewSubmitter = event.submitter;
  cancelPreview.disabled = false;
  analysisPanel.setAttribute("aria-busy", "true");
  status.textContent = "";
  if (wantsStepDetail) stepDetailStatus.textContent = "Выполняется формула…";
  if (wantsChart) chartLayoutStatus.textContent = "Выполняется формула…";
  if (wantsWAVMono) wavMonoStatus.textContent = "Проверяем WAV без воспроизведения…";
  if (wantsKirovPrivate) {
    kirovPrivateStatus.textContent = "Сверяем два сохранённых файла локально…";
    syncKirovPrivate();
  }
  const operationStatus = execute ? "Running preview…"
    : mode === "check-inputs" ? "Checking sample types…" : measuring ? "Measuring one pure run…" : "Inspecting formula…";
  previewRequestStatus.textContent = replacing ? "Previous request replaced. " + operationStatus : operationStatus;
  if (streaming) setLivePreviewStatus("Waiting for the first completed step…");
  previewTimer = window.setTimeout(() => {
    if (requestRevision !== revision || controller !== current) return;
    const restoreFocus = document.activeElement === cancelPreview;
    const submitter = previewSubmitter;
    cancelCurrent("Timed out waiting for the local Studio response. Editors were not changed.");
    if (restoreFocus && submitter instanceof HTMLElement && submitter.isConnected) submitter.focus();
  }, PREVIEW_WAIT_MS);
  try {
    const response = await fetch(measuring ? "/api/measure" : streaming ? "/api/preview-stream" : "/api/preview", {
      method: "POST",
      headers: {"Content-Type": "application/json"},
      body,
      credentials: "same-origin",
      redirect: "error",
      ...((wantsWAVMono || wantsKirovPrivate) && {referrerPolicy:"same-origin"}),
      signal: current.signal,
    });
    if (requestRevision !== revision) return;
    if (streaming) {
      const live = await readLivePreview(response, requestRevision, false, true);
      if (requestRevision !== revision || live === null) return;
      if (live.branchEvidence) renderParallelBranchEvidence(live.branchEvidence);
      if (live.error) {
        setLivePreviewStatus("Предпросмотр завершился ошибкой. Результата нет; ниже только полученные отметки." +
          (live.truncated ? " Некоторые отметки не поместились в лимит." : ""));
        showError(describeError(live.error), live.location);
      } else {
        render(live.result, mode);
        const houseMessage = houseRunMessage(live.result.house_run_summary);
        renderCompletedGraphLinks(el("live-preview-steps"), live.completed, live.result.graph.steps);
        setLivePreviewStatus(houseMessage || (live.truncated ? "Предпросмотр завершён. Часть отметок не поместилась в лимит."
          : live.completed.length === 0 ? "Предпросмотр завершён. В формуле нет шагов для выполнения."
            : "Отмечены завершённые шаги этого запуска. Входы, зависимости и блоки взяты из схемы, а не из журнала ветвей."));
      }
      return;
    }
    const data = await response.json();
    if (requestRevision !== revision || (wantsPNGPair && pngPairOverlay.review !== currentPNGPair()) ||
        (gpxOverlay && gpxOverlay.review !== currentGPXFile())) return;
    if (wantsKirovPrivate) {
      if (!kirovPrivatePanel.open || privateOverlay.review !== currentKirovPrivate() ||
          privateOverlay.editorInputs !== inputs.value) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/preview",location.href).href ||
          !renderKirovPrivateResult(data,privateOverlay,requestRevision)) {
        kirovPrivateStatus.textContent = "Не удалось сверить файлы. Результат и снимок не получены.";
      }
      return;
    }
    if (wantsWAVMono) {
      if (wavOverlay.review !== currentWAVMono()) return;
      if (!response.ok) {
        wavMonoStatus.textContent = "Статистика не получена. Нужен поддерживаемый WAV PCM16 моно.";
        return;
      }
      if (data?.hash !== wavOverlay.review.pin || typeof data.outputs !== "string" ||
          !data.outputs || new Blob([data.outputs]).size > 4096) throw new Error("Unexpected WAV summary");
      wavMonoResult.textContent = data.outputs;
      wavMonoResult.hidden = false;
      wavMonoStatus.textContent = "Статистика готова. WAV не воспроизводился.";
      syncWAVMonoStage();
      return;
    }
    if (wantsChart) {
      if (chartLayoutContract !== chartContract || chartLayoutOutput.value !== chartOutput) return;
      if (!response.ok) {
        chartLayoutStatus.textContent = "Не удалось выполнить формулу. Диаграмма не построена.";
        return;
      }
      renderChartLayout(data);
      return;
    }
    if (wantsStepDetail) {
      if (stepDetailContract !== detailContract || stepDetailSelect.value !== detailID) return;
      if (!response.ok) {
        stepDetailStatus.textContent = "Не удалось выполнить формулу. Значения не показаны.";
        return;
      }
      renderStepDetail(data,detailID);
      return;
    }
    if (stagedSamePhoto) {
      if (!samePhotoReplyCurrent(photoUse)) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/preview",location.href).href ||
          data?.hash !== SAME_PHOTO_PLAN || data?.error) {
        samePhotoStatus.textContent = "Сверка не выполнена. Проверьте карточки и формат JPEG.";
        return;
      }
    }
    if (data?.error && typeof data.error.code === "string") {
      showError(describeError(data.error), data.location);
      return;
    }
    if (!response.ok || data === null || (wantsPNGPair && data.hash !== pngPairOverlay.review.pin) || (gpxOverlay && data.hash !== gpxOverlay.review.pin)) throw new Error("Unexpected Studio response");
    if (measuring) renderMeasurement(data);
    else {
      const ownedRunContext = controller === current && !current.signal.aborted &&
        !response.redirected && response.url === new URL("/api/preview",location.href).href ? runContextTicket : null;
      render(data, mode, wantsCompletion, wantsPlainText, slotPreviewEpoch, jpegPreviewEpoch, ownedRunContext);
      if (controller === current && !current.signal.aborted && !response.redirected &&
          response.url === new URL("/api/preview",location.href).href) {
        armRunEvidence(data,runEvidenceTicket);
        renderDualCaptureSummary(data,transferTicket);
        void renderHistoryChanges(data,transferTicket,current.signal);
        armNextStateTransfer(data,transferTicket);
        armGenericCarry(data,candidateCarry);
        armSelectedTable(data,tableCapture);
        armSelectedXLSX(data,tableCapture);
        armStockSVG(data,transferTicket);
        void armListingThumbnail(data,listingThumbnailPreviewTicket);
      }
      if (wantsPNGPair && controller === current && !current.signal.aborted &&
          pngPairOverlay.editorInputs === inputs.value && !response.redirected &&
          response.url === new URL("/api/preview",location.href).href) {
        armPNGPairMask(data,pngPairOverlay.review,requestRevision);
      }
      if (wantsStepValues) renderPreviewStepValues(data);
      if (wantsIF) renderPreviewIF(data);
      if (requested === "inspect") {
        const sameInspectorResponse = !response.redirected && response.url === new URL("/api/preview", location.href).href;
        const inspection = bindInspectedDirectCalls(data,previewModeTicket,current,requestRevision,sameInspectorResponse);
        showFormulaInspector(data.graph,null,null,inspection);
        if (sameInspectorResponse) {
          showInspectedPin(data,previewModeTicket,current,requestRevision);
          armMixedInt64(data,previewModeTicket,current,requestRevision);
          showPreviewModeNotice(data,previewModeTicket,requestRevision);
          void armHistoryCapture(data,previewModeTicket,requestRevision);
        }
        inspectLocalAppExport(data);
        void inspectOutputDraft(data);
        inspectChartLayoutPicker(data);
        await inspectStepDetailPicker(data,formula.value,requestRevision);
      }
      if (requested === "sample-fields") {
        if (sampleFormRevision === sampleFieldRevision) fillTypedSampleValues(data.sample_fields);
        else sampleBuilderStatus.textContent = "Fields changed while loading. Your edits were kept.";
      }
    }
  } catch (error) {
    if (photoUse) {
      if (requestRevision === revision && samePhotoReplyCurrent(photoUse) && error.name !== "AbortError")
        samePhotoStatus.textContent = "Не удалось получить локальную сверку.";
      return;
    }
    if (wantsKirovPrivate) {
      if (requestRevision === revision && error.name !== "AbortError")
        kirovPrivateStatus.textContent = "Не удалось получить локальную сверку. Результат и снимок не получены.";
      return;
    }
    if (requestRevision === revision && error.name !== "AbortError") {
      if (wantsWAVMono) {
        clearWAVMonoStage("Не удалось получить локальную статистику WAV.");
        return;
      }
      if (wantsChart) {
        clearChartLayout();
        chartLayoutStatus.textContent = "Локальный ответ не подходит для диаграммы.";
        return;
      }
      if (wantsStepDetail) {
        clearStepDetail();
        stepDetailStatus.textContent = "Не удалось прочитать локальный ответ. Значения не показаны.";
        return;
      }
      clearResult();
      showError(error instanceof TypeError
        ? "Could not reach the local Studio server."
        : "Could not read a valid Studio response.");
    }
  } finally {
    if (photoUse && samePhotoUse === photoUse) {
      samePhotoUse = null;
      syncSamePhoto();
    }
    if (requestRevision === revision) {
      settlePreviewRequest();
      if (wantsKirovPrivate) syncKirovPrivate();
      previewRequestStatus.textContent = "";
    }
  }
});

for (const editor of [formula, inputs]) {
  editor.addEventListener("input", () => {
    cancelAuthoring();
    cancelCurrent();
    clearReceiptInspection();
    if (editor === formula) {
      refreshKirovFormat();
      discardVisualUndo();
      resetSampleBuilder();
    }
    status.textContent = "Edited. Inspect or preview to refresh the formula map.";
  });
}

el("restore-demo").addEventListener("click", () => chooseExample("unicode"));
el("builtin-example").addEventListener("change", () => {
  gpxFileContract = null;
  clearGPXFile();
  clearEPUBStage();
  pngPairContract = null;
  wavMonoContract = null;
  kirovPrivateReview = null;
  clearKirovPrivate();
  srtReview = null;
  clearSRTTiming();
  jpegReview = null;
  clearJPEGGeometry();
  stereoReview = null;
  clearStereoWAV();
  if (previewSubmitter === pngPairRun || previewSubmitter === wavMonoRun || previewSubmitter === kirovPrivateRun) cancelCurrent("Запрос файла отменён.");
  else { clearPNGPair(); clearWAVMonoStage(); }
  refreshExampleHelp();
});
el("load-example").addEventListener("click", () => chooseExample(el("builtin-example").value));

importer.addEventListener("change", async () => {
  const file = importer.files[0];
  importer.value = "";
  if (!file) return;
  clearReceiptInspection();
  resetSampleBuilder();
  cancelAuthoring();
  cancelCurrent();
  if (file.size > FORMULA_LIMIT) {
    showError("The chosen formula exceeds 256 KiB.");
    return;
  }
  const importRevision = revision;
  try {
    const source = new TextDecoder("utf-8", {fatal: true}).decode(await file.arrayBuffer());
    if (importRevision !== revision) return;
    // Preserve source bytes represented as text; parsing here could round int64 values.
    cancelAuthoring();
    resetSampleBuilder();
    discardVisualUndo();
    clearReceiptInspection();
    setKirovMode(false);
    formula.value = source;
    status.textContent = "Formula imported. Inspect it before previewing.";
  } catch {
    if (importRevision === revision) showError("Could not read the chosen file as UTF-8.");
  }
});

const STUDIO_WORKSPACE_LIMIT = 4 * 1024 * 1024;
function encodeWorkspace(source, values) {
  if (typeof source !== "string" || !source.trim() || typeof values !== "string" ||
      new Blob([source]).size > FORMULA_LIMIT || new Blob([values]).size > INPUT_LIMIT) {
    throw new Error("Invalid workspace bounds");
  }
  const encoded = JSON.stringify({format:"atomloom.studio.workspace", version:1, formula:source, inputs:values});
  if (new Blob([encoded]).size > STUDIO_WORKSPACE_LIMIT) throw new Error("Workspace too large");
  return encoded;
}

function decodeWorkspace(raw) {
  if (new Blob([raw]).size > STUDIO_WORKSPACE_LIMIT) throw new Error("Workspace too large");
  const item = JSON.parse(raw);
  if (!item || Object.keys(item).sort().join(",") !== "format,formula,inputs,version" ||
      item.format !== "atomloom.studio.workspace" || item.version !== 1) throw new Error("Invalid workspace");
  encodeWorkspace(item.formula, item.inputs);
  return item;
}

const workspaceFile = el("studio-import-workspace");
const workspaceMessage = el("studio-workspace-message");
let workspaceImport = 0;
el("studio-export-workspace").addEventListener("click", () => {
  if (kirovMode) {
    workspaceMessage.textContent = "Профиль живого реестра не переносится. Экспортируйте отдельную формулу для локальной сверки.";
    return;
  }
  try {
    const body = encodeWorkspace(formula.value, inputs.value);
    const url = URL.createObjectURL(new Blob([body], {type:"application/json;charset=utf-8"}));
    const link = document.createElement("a");
    link.href = url;
    link.download = "atomloom-workspace.json";
    document.body.append(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    workspaceMessage.textContent = "Файл передан браузеру. Формула не запускалась.";
  } catch {
    workspaceMessage.textContent = "Проверьте исходник и размер входного JSON.";
  }
});
function replaceWorkspaceEditors(next, replacementPrompt = "Заменить текущую формулу и входы содержимым файла?") {
  const replacing = formula.value !== next.formula || inputs.value !== next.inputs;
  if (replacing && (formula.value.trim() || inputs.value.trim()) &&
      !window.confirm(replacementPrompt)) return false;
  setKirovMode(false);
  formula.value = next.formula;
  inputs.value = next.inputs;
  el("builtin-example").selectedIndex = -1;
  refreshExampleHelp();
  el("studio-house-prepared-note").hidden = true;
  el("studio-house-input-help").hidden = true;
  el("studio-house-use-prepared").hidden = true;
  el("studio-house-input-file").value = "";
  inputs.removeAttribute("placeholder");
  form.querySelector('button[value="preview-stream"]').textContent = "Preview with live progress";
  formula.dispatchEvent(new Event("input", {bubbles:true}));
  inputs.dispatchEvent(new Event("input", {bubbles:true}));
  return true;
}

workspaceFile.addEventListener("change", async () => {
  const file = workspaceFile.files[0];
  workspaceFile.value = "";
  if (!file) return;
  const ticket = ++workspaceImport;
  const before = revision;
  try {
    if (file.size > STUDIO_WORKSPACE_LIMIT) throw new Error("Workspace too large");
    const raw = new TextDecoder("utf-8", {fatal:true}).decode(await file.arrayBuffer());
    if (ticket !== workspaceImport || before !== revision) return;
    const next = decodeWorkspace(raw);
    if (replaceWorkspaceEditors(next)) workspaceMessage.textContent = "Формула и входы открыты. Запуска не было.";
  } catch {
    if (ticket === workspaceImport && before === revision) workspaceMessage.textContent = "Не удалось открыть файл формулы и входов.";
  }
});

// The paired picker admits two local files only on an explicit click.
const workspacePairPanel = el("studio-workspace-pair");
const workspacePairSource = el("studio-workspace-pair-source");
const workspacePairInputs = el("studio-workspace-pair-inputs");
const workspacePairOpen = el("studio-workspace-pair-open");
const workspacePairMessage = el("studio-workspace-pair-message");
let workspacePairGeneration = 0;
function resetWorkspacePair(clearFiles = false) {
  workspacePairGeneration++;
  workspacePairMessage.textContent = "";
  if (clearFiles) workspacePairSource.value = workspacePairInputs.value = "";
  workspacePairOpen.disabled = !workspacePairSource.files.length || !workspacePairInputs.files.length;
}

for (const picker of [workspacePairSource,workspacePairInputs]) {
  picker.addEventListener("change",() => resetWorkspacePair());
}
for (const editor of [formula,inputs]) {
  editor.addEventListener("input",() => resetWorkspacePair(true));
}
window.addEventListener("hashchange",() => resetWorkspacePair(true));
const workspacePairDisclosure = workspacePairPanel.parentElement;
workspacePairDisclosure.querySelector(":scope > summary").addEventListener("click",() => {
  if (workspacePairDisclosure.open) resetWorkspacePair(true);
});
workspacePairDisclosure.addEventListener("toggle",() => {
  if (!workspacePairDisclosure.open) resetWorkspacePair(true);
});
workspacePairOpen.addEventListener("click",async () => {
  const source = workspacePairSource.files[0], sample = workspacePairInputs.files[0];
  if (!source || !sample || !workspacePairDisclosure.open) return;
  const ticket = ++workspacePairGeneration, otherImport = workspaceImport, before = revision;
  const sourceBefore = formula.value, sampleBefore = inputs.value, route = location.hash;
  const current = () => ticket === workspacePairGeneration && otherImport === workspaceImport &&
    before === revision && sourceBefore === formula.value && sampleBefore === inputs.value &&
    route === location.hash && workspacePairDisclosure.open;
  workspacePairOpen.disabled = true;
  workspacePairMessage.textContent = "";
  const badSource = "Не удалось открыть файл формулы. Нужен непустой .loom или объект JSON в UTF-8 без BOM, до 256 КиБ.";
  const badSample = "Не удалось открыть файл входов. Нужен объект JSON в UTF-8 без BOM, до 512 КиБ, без повторяющихся ключей и с целыми числами int64.";
  try {
    if (!source.size || source.size > FORMULA_LIMIT || !sample.size || sample.size > INPUT_LIMIT) {
      workspacePairMessage.textContent = !source.size || source.size > FORMULA_LIMIT ? badSource : badSample;
      return;
    }
    const [sourceText,sampleText] = await Promise.all([
      exactReplayUTF8(source,FORMULA_LIMIT).catch(() => null),
      exactReplayUTF8(sample,INPUT_LIMIT).catch(() => null)
    ]);
    if (!current()) return;
    const sourceIsJSON = /\.json$/i.test(source.name) || /^[ \t\r\n]*[\[{]/.test(sourceText ?? "");
    if (!sourceText?.trim() || sourceText.startsWith("\uFEFF") || sourceText.includes("\0") ||
        (sourceIsJSON && !scanEditorJSONObject(sourceText,{depthLimit:48,signed:true}))) {
      workspacePairMessage.textContent = badSource;
      return;
    }
    if (!scanEditorJSONObject(sampleText,{depthLimit:48,signed:true})) {
      workspacePairMessage.textContent = badSample;
      return;
    }
    if (replaceWorkspaceEditors({formula:sourceText,inputs:sampleText})) {
      workspacePairMessage.textContent =
        `Открыты файлы: формула «${source.name}», входы «${sample.name}». Запуска не было.`;
    }
  } catch {
    if (current()) workspacePairMessage.textContent = "Не удалось открыть формулу и входы.";
  } finally {
    if (ticket === workspacePairGeneration) {
      workspacePairOpen.disabled = !workspacePairSource.files.length || !workspacePairInputs.files.length;
    }
  }
});

// Reopen an exact local preview archive without claiming it is genuine or rerunning it.
// Only its authored source is submitted for a separately requested, compile-only inspection.
const runEvidenceImportPanel = el("studio-evidence-import");
const runEvidenceImportFile = el("studio-evidence-file");
const runEvidenceVerify = el("studio-evidence-verify");
const runEvidenceCancel = el("studio-evidence-cancel");
const runEvidenceOpen = el("studio-evidence-open");
const runEvidenceImportMessage = el("studio-evidence-message");
const runEvidenceHistorical = el("studio-evidence-historical");
const runEvidenceHistoricalText = el("studio-evidence-historical-text");
const runEvidenceImportDisclosure = runEvidenceImportPanel.parentElement;
const RUN_EVIDENCE_FILE_LIMIT = 1024 * 1024;
let runEvidenceImportGeneration = 0, runEvidenceReview = null, runEvidenceImportRequest = null;
function clearRunEvidenceImport(clearFile = false) {
  runEvidenceImportGeneration++;
  runEvidenceImportRequest?.abort();
  runEvidenceImportRequest = null;
  runEvidenceReview = null;
  if (clearFile) runEvidenceImportFile.value = "";
  runEvidenceVerify.disabled = !runEvidenceImportFile.files.length;
  runEvidenceCancel.disabled = true;
  runEvidenceOpen.disabled = true;
  runEvidenceHistorical.hidden = true;
  runEvidenceHistorical.open = false;
  runEvidenceHistoricalText.textContent = "";
  runEvidenceImportMessage.textContent = "";
}
function exactRunEvidencePin(value) {
  return typeof value === "string" && value.length === 64 && /^[0-9a-f]+$/.test(value);
}
function decodeRunEvidenceArchive(raw) {
  if (typeof raw !== "string" || new TextEncoder().encode(raw).length > RUN_EVIDENCE_FILE_LIMIT) throw new Error();
  const archive = JSON.parse(raw);
  // Only the actual Studio v1 export encoding is accepted. Reject duplicate keys,
  // altered envelope whitespace, noncanonical scalars and unexpected fields.
  if (!archive || Array.isArray(archive) || JSON.stringify(archive) !== raw ||
      Object.keys(archive).sort().join(",") !== "inputs_json,inputs_sha256,outputs_json,outputs_sha256,plan_sha256,profile,schema,source,source_sha256,trace" ||
      archive.schema !== 1 || archive.profile !== "studio_preview_top_level_v1" ||
      !["source_sha256","inputs_sha256","outputs_sha256","plan_sha256"].every(k => exactRunEvidencePin(archive[k])) ||
      typeof archive.source !== "string" || !archive.source.trim() ||
      typeof String.prototype.isWellFormed !== "function" ||
      ![archive.source,archive.inputs_json,archive.outputs_json].every(s=>typeof s==="string" && s.isWellFormed())) throw new Error();
  const bytes = s => new TextEncoder().encode(s).length;
  if (bytes(archive.source) > FORMULA_LIMIT || bytes(archive.inputs_json) > INPUT_LIMIT ||
      bytes(archive.source)+bytes(archive.inputs_json)+bytes(archive.outputs_json) > 768*1024 ||
      !scanEditorJSONObject(archive.inputs_json,{depthLimit:48,signed:true}) ||
      !scanEditorJSONObject(archive.outputs_json,{depthLimit:48,signed:true,byteLimit:768*1024})) throw new Error();
  const trace = archive.trace;
  const idShape = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  const kinds = new Set(["array","bool","int64","money","null","object","records","string"]);
  if (!trace || Object.keys(trace).sort().join(",") !== "scope,steps" || trace.scope !== "top_level" ||
      !Array.isArray(trace.steps) || trace.steps.length > 128 ||
      new Set(trace.steps.map(row => row?.id)).size !== trace.steps.length ||
      !trace.steps.every(row => !!row && Object.keys(row).sort().join(",") === "id,output_kind,state" &&
          typeof row.id === "string" && idShape.test(row.id) && kinds.has(row.output_kind) && row.state === "completed")) throw new Error();
  return archive;
}
function runEvidenceReviewCurrent(ticket) {
  return !!ticket && runEvidenceImportGeneration === ticket.generation &&
    revision === ticket.revision && workspaceImport === ticket.workspaceImport &&
    location.hash === ticket.route && formula.value === ticket.editorSource &&
    inputs.value === ticket.editorInputs && runEvidenceImportDisclosure.open &&
    runEvidenceImportFile.files[0] === ticket.file;
}
function compatibleRunEvidencePlan(archive,reply) {
  if (reply?.hash !== archive.plan_sha256 || reply.outputs !== undefined || reply.trace !== undefined ||
      reply.trace_pure !== undefined || reply.error !== undefined || !Array.isArray(reply.graph?.steps) ||
      archive.trace.steps.length !== reply.graph.steps.length ||
      !completedDependencyEvidence(archive.trace.steps.map(row=>[row.id,row.output_kind]),reply.graph.steps)) return false;
  return true;
}
runEvidenceImportFile.addEventListener("change",()=>clearRunEvidenceImport());
runEvidenceCancel.addEventListener("click",()=>clearRunEvidenceImport());
for (const editor of [formula,inputs]) editor.addEventListener("input",()=>clearRunEvidenceImport(true));
for (const picker of [workspaceFile,importer,el("builtin-example")]) picker.addEventListener("change",()=>clearRunEvidenceImport(true));
window.addEventListener("hashchange",()=>clearRunEvidenceImport(true));
runEvidenceImportDisclosure.addEventListener("toggle",()=>{
  if (!runEvidenceImportDisclosure.open) clearRunEvidenceImport(true);
});
runEvidenceVerify.addEventListener("click",async()=>{
  const file = runEvidenceImportFile.files[0];
  if (!file || !runEvidenceImportDisclosure.open || runEvidenceVerify.disabled) return;
  clearRunEvidenceImport();
  const request = new AbortController();
  const ticket = {file,generation:runEvidenceImportGeneration,revision,workspaceImport,
    route:location.hash,editorSource:formula.value,editorInputs:inputs.value};
  const current = () => runEvidenceReviewCurrent(ticket) && runEvidenceImportRequest === request && !request.signal.aborted;
  runEvidenceImportRequest = request;
  runEvidenceVerify.disabled = true;
  runEvidenceCancel.disabled = false;
  runEvidenceImportMessage.textContent = "Сверяем локальный файл и компилируем только исходник…";
  const timer = window.setTimeout(()=>request.abort(),PREVIEW_WAIT_MS);
  try {
    const archive = decodeRunEvidenceArchive(await exactReplayUTF8(file,RUN_EVIDENCE_FILE_LIMIT));
    if (!current()) return;
    const digest = async raw => Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",
      new TextEncoder().encode(raw))),byte=>byte.toString(16).padStart(2,"0")).join("");
    const [source,inputsPin,outputsPin] = await Promise.all([
      digest(archive.source),digest(archive.inputs_json),digest(archive.outputs_json)]);
    if (!current()) return;
    if (source !== archive.source_sha256 || inputsPin !== archive.inputs_sha256 || outputsPin !== archive.outputs_sha256) throw new Error();
    const response = await fetch("/api/preview",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",redirect:"error",signal:request.signal,
      body:JSON.stringify({formula:archive.source,inputs:"",execute:false,contract:true})});
    if (!current()) return;
    if (!response.ok || response.redirected || response.url !== new URL("/api/preview",location.href).href) throw new Error();
    const reply = await response.json();
    if (!current()) return;
    if (!compatibleRunEvidencePlan(archive,reply)) throw new Error();
    runEvidenceReview = {ticket,archive};
    runEvidenceOpen.disabled = false;
    runEvidenceHistoricalText.textContent = archive.outputs_json;
    runEvidenceHistorical.hidden = false;
    runEvidenceImportMessage.textContent = "Хеши текста совпали с архивом; текущий план и состав шагов совпали. Это не доказательство прошлого запуска. Входы и старый результат не отправлялись. Можно открыть редактор отдельно.";
  } catch {
    if (current()) runEvidenceImportMessage.textContent = "Архив не принят: повреждённый файл, превышен лимит или текущий план не совпадает. Редактор не изменён.";
  } finally {
    window.clearTimeout(timer);
    if (runEvidenceImportRequest === request) {
      if (request.signal.aborted && runEvidenceReviewCurrent(ticket))
        runEvidenceImportMessage.textContent = "Проверка прервана. Редактор не изменён.";
      runEvidenceImportRequest = null;
      runEvidenceVerify.disabled = !runEvidenceImportFile.files.length;
      runEvidenceCancel.disabled = true;
    }
  }
});
runEvidenceOpen.addEventListener("click",()=>{
  const checked = runEvidenceReview;
  if (runEvidenceOpen.disabled || !checked || !runEvidenceReviewCurrent(checked.ticket)) {
    clearRunEvidenceImport();
    return;
  }
  if (replaceWorkspaceEditors({formula:checked.archive.source,inputs:checked.archive.inputs_json},
      "Заменить текущую формулу и входы из проверенного архива? Старый результат не станет новым результатом.")) {
    runEvidenceImportMessage.textContent = "Формула и входы открыты точно как в архиве. Для нового результата запустите Preview отдельно.";
  }
});

download.addEventListener("click", () => {
  if (canonical === "") return;
  const url = URL.createObjectURL(new Blob([canonical], {type: "application/json"}));
  const link = document.createElement("a");
  link.href = url;
  link.download = "atomloom-formula.json";
  document.body.append(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
});

const COPY_SELECTION_HINT = "Selected. Use Ctrl+C or Command+C to copy.";

selectCanonical.addEventListener("click", () => {
  if (canonical === "") return;
  canonicalText.value = canonical;
  canonicalTextPanel.hidden = false;
  canonicalTextPanel.open = true;
  canonicalText.focus();
  canonicalText.select();
  canonicalCopyStatus.textContent = COPY_SELECTION_HINT;
});

el("download-preview-png").addEventListener("click", () => {
  if (result.hidden || previewPNG === null || el("builtin-example").value !== previewPNG.example ||
      formula.value !== BUILTIN_EXAMPLES.get(previewPNG.example)?.formula ||
      (previewPNG.example === ORIENTED_JPEG_GALLERY && (previewPNG.route !== location.hash ||
        previewPNG.revision !== revision || previewPNG.sample !== inputs.value || previewPNG.jpegPreviewEpoch !== orientedJPEGRouteEpoch))) return;
  downloadBinaryPreview(previewPNG.bytes, "image/png", previewPNG.filename);
});

for (const [example, descriptor] of binaryGalleryDownloads) {
  el(descriptor.button).addEventListener("click", () => {
    if (result.hidden || previewBinary?.example !== example || el("builtin-example").value !== example ||
        previewBinary.revision !== revision || previewBinary.hash !== el("hash").textContent ||
        previewBinary.source !== formula.value || previewBinary.sample !== inputs.value) return;
    downloadBinaryPreview(previewBinary.bytes,descriptor.type,descriptor.filename);
  });
}

el("download-kirov-next-snapshot").addEventListener("click", () => {
  const saved = previewKirovSnapshot;
  if (!saved || result.hidden || kirovMode ||
      saved.revision !== revision || saved.hash !== el("hash").textContent ||
      saved.source !== formula.value || saved.sample !== inputs.value) return;
  if (saved.batch ? !reviewedKirovBatchSnapshot(saved.hash) :
      saved.hash !== localStageContract?.hash || saved.source !== localStageContract?.source) return;
  downloadBinaryPreview(saved.bytes,"application/json;charset=utf-8","atomloom-next-snapshot.json");
});

window.addEventListener("hashchange", () => {
  if (previewKirovSnapshot?.batch && !reviewedKirovBatchSnapshot(previewKirovSnapshot.hash)) {
    previewKirovSnapshot = null;
    el("download-kirov-next-snapshot").hidden = true;
    el("download-kirov-next-snapshot").disabled = true;
  }
});

downloadPlainText.addEventListener("click", () => {
  const saved = previewPlainText;
  if (!saved || result.hidden || kirovMode || saved.revision !== revision ||
      saved.hash !== el("hash").textContent || saved.source !== formula.value || saved.sample !== inputs.value) return;
  downloadBinaryPreview(saved.bytes,"application/octet-stream","atomloom-output.txt");
});

function downloadBinaryPreview(bytes, type, filename) {
  const url = URL.createObjectURL(new Blob([bytes],{type}));
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.append(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// The archive preserves exact JSON text; it is a local observation, not a signed receipt.
// All three text hashes are computed only when the operator explicitly downloads it.
function clearRunEvidence() {
  runEvidenceCapture = null;
  runEvidenceDownload.hidden = true;
  runEvidenceDownload.disabled = true;
  runEvidenceStatus.textContent = "";
}
function runEvidenceCurrent(ticket) {
  return !!ticket && ticket.revision === revision && currentInspectorRunTicket(ticket) &&
    formula.value === ticket.source && inputs.value === ticket.sample &&
    !genericCarrySpecialScope();
}
function armRunEvidence(data,ticket) {
  if (!runEvidenceCurrent(ticket) || !globalThis.crypto?.subtle ||
      !/^[0-9a-f]{64}$/.test(data?.hash) || typeof data.outputs !== "string" ||
      data.trace?.scope !== "top_level" || !Array.isArray(data.trace.steps) ||
      data.trace_pure !== true || !Array.isArray(data.graph?.steps) || data.trace.steps.length !== data.graph.steps.length ||
      data.trace.steps.length > 128 || !data.trace.steps.every(row => row?.state === "completed") ||
      !completedDependencyEvidence(data.trace.steps.map(row => [row.id,row.output_kind]),data.graph.steps)) return;
  const text = [ticket.source,ticket.sample,data.outputs];
  // Refuse ill-formed JS strings: their UTF-8 bytes cannot represent the original string.
  if (typeof String.prototype.isWellFormed !== "function" ||
      text.some(value => !value.isWellFormed()) ||
      text.reduce((size,value)=>size+new TextEncoder().encode(value).length,0) > 768*1024) return;
  runEvidenceCapture = {ticket,plan:data.hash,output:data.outputs,
    trace:data.trace.steps.map(row => ({id:row.id,output_kind:row.output_kind,state:"completed"}))};
  runEvidenceDownload.hidden = false;
  runEvidenceDownload.disabled = false;
  runEvidenceStatus.textContent = "Архив содержит текст формулы, все входные данные и результат. Сохраняйте его только там, где эти данные можно хранить.";
}
window.addEventListener("hashchange",clearRunEvidence);
runEvidenceDownload.addEventListener("click",async () => {
  const captured = runEvidenceCapture;
  const current = () => runEvidenceCapture === captured && runEvidenceCurrent(captured?.ticket) &&
    !result.hidden && result.textContent === captured.output &&
    el("hash").textContent === captured.plan;
  if (!captured || runEvidenceDownload.disabled || !current()) return;
  runEvidenceDownload.disabled = true;
  try {
    const digest = async text => Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",
      new TextEncoder().encode(text))),byte=>byte.toString(16).padStart(2,"0")).join("");
    const [source_sha256,inputs_sha256,outputs_sha256] = await Promise.all([
      digest(captured.ticket.source),digest(captured.ticket.sample),digest(captured.output)]);
    if (!current()) return;
    const archive = JSON.stringify({schema:1,profile:"studio_preview_top_level_v1",
      source:captured.ticket.source,source_sha256,inputs_json:captured.ticket.sample,inputs_sha256,
      outputs_json:captured.output,outputs_sha256,plan_sha256:captured.plan,
      trace:{scope:"top_level",steps:captured.trace}});
    if (new TextEncoder().encode(archive).length > 1024*1024) {
      runEvidenceStatus.textContent = "Архив превышает 1 МиБ. Скачайте результат JSON отдельно.";
      return;
    }
    if (!current()) return;
    downloadBinaryPreview(archive,"application/json;charset=utf-8","atomloom-preview-evidence.json");
    runEvidenceStatus.textContent = "Архив передан браузеру. Это локальная запись предпросмотра, не подписанная квитанция.";
  } catch {
    if (current()) runEvidenceStatus.textContent = "Не удалось подготовить архив предпросмотра.";
  } finally {
    if (current()) runEvidenceDownload.disabled = false;
  }
});

downloadPreview.addEventListener("click", () => {
  if (result.hidden || !result.textContent) return;
  // Keep the server's JSON verbatim: Number cannot round-trip every int64.
  const url = URL.createObjectURL(new Blob([result.textContent], {type: "application/json;charset=utf-8"}));
  const link = document.createElement("a");
  link.href = url;
  link.download = "atomloom-preview-result.json";
  document.body.append(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  previewCopyStatus.textContent = "Точный JSON результата передан браузеру для скачивания.";
});

selectPreview.addEventListener("click", () => {
  if (result.hidden || !result.textContent) return;
  const selection = document.getSelection();
  if (selection === null) return;
  result.focus();
  const range = document.createRange();
  range.selectNodeContents(result);
  selection.removeAllRanges();
  selection.addRange(range);
  previewCopyStatus.textContent = COPY_SELECTION_HINT;
});

const authorPanel = el("author-panel");
const authorStatus = el("author-status");
const authorError = el("author-error");
const authorForm = el("author-form");
const authorDetails = el("author-details");
const authorAtom = el("author-atom");
const authorBindings = el("author-bindings");
const authorDiscover = el("discover-atoms");
const authorStep = el("author-step");
const authorTimeout = el("author-timeout");
const authorOutput = el("author-output");
const authorSubmit = el("author-submit");
const outputMapDiscover = el("discover-output-sources");
const outputMapForm = el("output-map-form");
const outputMapDetails = el("output-map-details");
const outputMapName = el("output-map-name");
const outputMapSource = el("output-map-source");
const outputMapAdd = el("output-map-add");
const starterForm = el("starter-form");
const starterDetails = el("starter-details");
const starterRows = el("starter-rows");
const starterAdd = el("starter-add");
const starterSource = el("starter-source");

const STARTER_KINDS = ["string", "int64", "bool", "object", "array", "records", "money", "null"];
const STARTER_ID = /^[A-Za-z][A-Za-z0-9_-]{0,63}$/;
const STARTER_MAX_INPUTS = 16;
let starterCount = 0;
let starterInputs = [];

let authorRequest = null;
let authorModel = null;
let bindingControls = [];

function authorBusy(busy) {
  if (busy) authorPanel.setAttribute("aria-busy", "true");
  else authorPanel.removeAttribute("aria-busy");
  authorDiscover.disabled = busy;
  authorAtom.disabled = busy;
  authorDetails.disabled = busy;
  starterDetails.disabled = busy;
  outputMapDiscover.disabled = busy;
  outputMapDetails.disabled = busy;
}

function authorProblem(message = "") {
  authorError.textContent = message;
  authorError.hidden = message === "";
}

function cancelAuthoring(message = "") {
  if (authorRequest !== null) authorRequest.abort();
  authorRequest = null;
  authorModel = null;
  bindingControls = [];
  authorForm.reset();
  outputMapForm.reset();
  outputMapForm.hidden = true;
  outputMapSource.replaceChildren();
  authorForm.hidden = true;
  authorDetails.hidden = true;
  authorAtom.replaceChildren();
  authorBindings.replaceChildren();
  authorBusy(false);
  authorProblem();
  authorStatus.textContent = message;
}


let visualTicket = 0;
let visualTransformEpoch = 0;
let visualData = null;
let visualCallTrail = [];
const visualCallBack = el("visual-call-back");
function clearVisualCallTrail() {
  clearNestedDetail();
  visualCallTrail = [];
  el("visual-call-context").hidden = true;
  el("visual-call-trail").textContent = "";
}
function clearVisualBlocks() {
  clearVisualSectionFlow();
  clearNamedDefinitionContract();
  clearDefinitionDraft();
  clearVisualDefinitionImport();
  clearVisualInventory();
  clearVisualCallTrail();
  visualTicket++;
  visualData = null;
  el("visual-loom-workspace").hidden = true;
  el("visual-loom-rows").replaceChildren();
  el("visual-loom-status").textContent = "";
  el("visual-loom-input-status").textContent = "";
}
let inventoryRequest;
let openExactAtomCatalog;
const inventoryButton = el("visual-inventory-open");
const inventoryResult = el("visual-inventory-result");
const inventoryStatus = el("visual-inventory-status");

function clearVisualInventory() {
  inventoryRequest?.abort();
  inventoryRequest = null;
  inventoryButton.disabled = false;
  inventoryResult.hidden = true;
  inventoryResult.replaceChildren();
  inventoryStatus.textContent = "";
}

function renderVisualInventory(data) {
  if (data?.schema !== 1 || !Array.isArray(data.sections) || !data.sections.length ||
      data.sections.length > 25 || data.sections[0]?.key !== "") throw new Error();
  const blocks = new Map();
  const links = [];
  let stepCount = 0;
  const ports = (value) => Object.entries(value ?? {}).map(([name, kind]) => name + ": " + kind).join(", ") || "нет";
  const note = document.createElement("p");
  note.className = "hint";
  note.textContent = "Статическая схема: перечислены возможные ветки, не ход выполнения. Реализации операций Go не разворачиваются.";
  for (const def of data.sections) {
    if (typeof def.key !== "string" || blocks.has(def.key) || !Array.isArray(def.steps) || typeof def.reachable !== "boolean") throw new Error();
    stepCount += def.steps.length;
    if (stepCount > 1024) throw new Error();
    const block = document.createElement("section");
    block.className = "visual-block";
    const title = document.createElement("h4");
    title.tabIndex = -1;
    title.textContent = def.key || "Главная формула";
    if (!def.reachable) title.append(" · не вызывается из главной");
    blocks.set(def.key, {block, title});
    const signature = document.createElement("p");
    signature.textContent = "Входы: " + ports(def.inputs) + " · Выходы: " + ports(def.outputs);
    const ordered = document.createElement("ol");
    block.append(title, signature, ordered);
    for (const step of def.steps) {
      const item = document.createElement("li");
      item.append(code(step.id), step.control ? " · управление: " + step.control : "",
        " · входы: " + ports(step.inputs) + " → " + step.output);
      const targets = document.createElement("ul");
      item.append(targets);
      ordered.append(item);
      for (const target of step.targets) {
        const branch = document.createElement("li");
        const label = target.implementation === "formula" ? "Подформула" :
          target.implementation === "domain" ? "Предметная операция Go" : "Операция Go";
        branch.append(code(target.role), " · " + label + " · ", code(target.operation),
          " · " + ports(target.inputs) + " → " + target.output + " · эффект: " + target.effect);
        if (target.implementation === "formula") links.push({branch, key: target.operation});
        if (target.implementation === "native" && target.catalog === true) {
          branch.append(" ", visualButton("В каталоге: " + target.operation, () => openExactAtomCatalog(target.operation)));
        }
        targets.append(branch);
      }
    }
  }
  for (const {branch, key} of links) {
    if (!blocks.has(key)) throw new Error();
    branch.append(" ", visualButton("К подформуле " + key, () => {
      const heading = blocks.get(key).title;
      heading.focus({preventScroll:true});
      heading.scrollIntoView({block:"nearest"});
    }));
  }
  inventoryResult.replaceChildren(note, ...[...blocks.values()].map(({block}) => block));
  inventoryResult.hidden = false;
}

inventoryButton.addEventListener("click", async () => {
  clearVisualInventory();
  const source = formula.value;
  const profile = kirovMode;
  const request = new AbortController();
  inventoryRequest = request;
  const timeout = window.setTimeout(() => request.abort(), 9000);
  inventoryButton.disabled = true;
  inventoryStatus.textContent = "Проверяем состав формулы без запуска…";
  try {
    const response = await fetch("/api/authoring", {
      method:"POST", headers:{"Content-Type":"application/json"},
      body:JSON.stringify({action:"visual_inventory",formula:source,...(profile && {profile:"kirov-live"})}),
      credentials:"same-origin", redirect:"error", signal:request.signal,
    });
    const data = await response.json();
    if (inventoryRequest !== request || source !== formula.value || profile !== kirovMode) return;
    if (!response.ok) {
      inventoryStatus.textContent = "Не удалось построить полную схему .loom: " + describeError(data?.error ?? {});
      return;
    }
    renderVisualInventory(data);
    inventoryStatus.textContent = "Схема готова. Формула не запускалась.";
  } catch {
    if (inventoryRequest === request) inventoryStatus.textContent = "Не удалось открыть полную схему .loom.";
  } finally {
    window.clearTimeout(timeout);
    if (inventoryRequest === request) {
      inventoryRequest = null;
      inventoryButton.disabled = false;
    }
  }
});

function visualButton(label, click) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = label;
  button.addEventListener("click", click);
  return button;
}
async function visualRequest(action, fields = {}, newTypedInput = "", navigation = null, transformCurrent = null) {
  clearNestedDetail();
  const removingStep = action === "visual_remove_step";
  const removingNamedStep = removingStep && Object.hasOwn(fields,"expected_bundle");
  const insertingNamedAtom = action === "visual_insert_named_atom" || action === "visual_insert_local_call";
  const insertingFlatAtom = action === "visual_edit" && typeof transformCurrent === "function" && visualData?.compact_flat === true;
  const rewiringNamedOutput = action === "visual_rewire_output" && Object.hasOwn(fields,"expected_bundle");
  if (!navigation && !removingNamedStep && !insertingNamedAtom && !rewiringNamedOutput) clearVisualCallTrail();
  const duplicatingStep = action === "visual_duplicate_step";
  const rewiringTransform = action === "visual_rewire_transform_items";
  const editingIterateLimit = action === "visual_set_iterate_limit";
  const transformEpoch = visualTransformEpoch;
  const transformStale = () => (rewiringTransform || editingIterateLimit || removingNamedStep || insertingNamedAtom || insertingFlatAtom || rewiringNamedOutput) && (visualTransformEpoch !== transformEpoch ||
    location.hash !== "#compose" || !transformCurrent?.());
  const navigationStale = () => navigation && (location.hash !== "#compose" ||
    navigation.profile !== kirovMode || visualData !== navigation.from || (navigation.current && !navigation.current()));
  const stepIDs = removingStep ? visualData.graph.steps.map(step => step.id) : [];
  const source = formula.value;
  const detach = action.startsWith("visual_detach_");
  const convert = action === "visual_convert";
  const section = convert ? "" : fields.section ?? visualData?.section;
  if (!detach && !convert && section) fields = {...fields,section};
  if (!detach && !convert && kirovMode) fields = {...fields,profile:"kirov-live"};
  clearNamedDefinitionContract();
  clearDefinitionDraft();
  clearVisualSectionFlow();
  const ticket = ++visualTicket;
  const note = el("visual-loom-status");
  note.textContent = "Проверяем исходник без запуска…";
  try {
    const request = body => fetch("/api/authoring", {
      method:"POST", headers:{"Content-Type":"application/json"},
      body:JSON.stringify(body),
      credentials:"same-origin", redirect:"error", ...(rewiringTransform && {referrerPolicy:"same-origin"})
    });
    const body = detach ? {action} : {action,formula:source,...fields};
    const describeCurrent = () => ticket === visualTicket && source === formula.value && !navigationStale();
    const guardedDescribe = !kirovMode && location.hash === "#compose";
    const received = action === "visual_describe" ?
      await visualDescribeResponse(body,request,
        () => describeCurrent() && (!guardedDescribe || (location.hash === "#compose" && visualTransformEpoch === transformEpoch)),
        guardedDescribe) :
      await (async () => { const response = await request(body); return {response,data:await response.json()}; })();
    if (!received) return;
    const {response,data} = received;
    if (ticket !== visualTicket || source !== formula.value || transformStale() || navigationStale()) return;
    if ((removingNamedStep || insertingNamedAtom || insertingFlatAtom || rewiringNamedOutput || navigation?.expectedHash) &&
        (response.redirected || response.url !== new URL("/api/authoring",location.href).href)) throw new Error();
    if (!response.ok) {
      note.textContent = (data.error ? describeError(data.error) : "Не удалось проверить правку.") +
        (removingStep ? " Шаг не удалён; исходник не изменён." :
          duplicatingStep ? " Копия не создана; исходник не изменён." :
          rewiringTransform ? " Источник строк TRANSFORM не изменён." :
          editingIterateLimit ? " Лимит ITERATE и исходник не изменены." :
          " Исходник не изменён. При удалении сначала измените ссылки на этот блок.");
      return;
    }
    if (action === "visual_describe") {
      if (navigation) {
        if (data?.section !== (section ?? "") || typeof data.hash !== "string" ||
            !/^[0-9a-f]{64}$/.test(data.hash) ||
            (navigation.back && data.hash !== navigation.back.hash) ||
            (navigation.expectedHash && data.hash !== navigation.expectedHash) ||
            (navigation.expectedDefinitionProof &&
              (!galleryFields(data.definition_draft,"entry_plan_sha256,source_sha256") ||
                data.definition_draft.entry_plan_sha256 !== navigation.expectedDefinitionProof.entry_plan_sha256 ||
                data.definition_draft.source_sha256 !== navigation.expectedDefinitionProof.source_sha256 ||
                !Array.isArray(data.sections) || data.sections.length > 25 || !data.sections.includes(section))) ||
            (navigation.inspectorTarget && (!Array.isArray(data.sections) || data.sections.length > 24 ||
              !data.sections.includes(navigation.inspectorTarget)))) throw new Error("Unexpected compiled section");
        visualCallTrail = navigation.trail;
      }
      renderVisualBlocks(data);
      if (navigation) focusVisualCall(navigation.back);
      note.textContent = "Открыта исполняемая формула. Запуска не было.";
      return;
    }
    if (typeof data.formula !== "string" || ((removingStep || duplicatingStep || rewiringTransform || editingIterateLimit) &&
        (Object.keys(data).length !== 2 || !/^[0-9a-f]{64}$/.test(data.hash) || data.formula === source)) ||
        ((removingNamedStep || insertingNamedAtom || insertingFlatAtom || rewiringNamedOutput) && (Object.keys(data).length !== 2 ||
          data.formula === source || !exactVisualPin(data.hash) || new Blob([data.formula]).size > FORMULA_LIMIT))) throw new Error();
    if (insertingFlatAtom) {
      const proposal = data.formula, nextHash = data.hash;
      const check = () => ticket === visualTicket && !transformStale() && source === formula.value;
      const confirmation = await visualDescribeResponse({action:"visual_describe",formula:proposal},request,check,true);
      if (!confirmation || !check()) return;
      const {response:described,data:confirmed} = confirmation;
      if (!described.ok || described.redirected || described.url !== new URL("/api/authoring",location.href).href ||
          confirmed?.section !== "" || confirmed.hash !== nextHash || confirmed.rename_steps !== true ||
          !Array.isArray(confirmed.sections) || confirmed.sections.length !== 0) throw new Error();
      cancelCurrent();
      resetSampleBuilder();
      clearReceiptInspection();
      formula.value = proposal;
      rememberVisualEdit(source);
      clearVisualCallTrail();
      renderVisualBlocks(confirmed);
      status.textContent = "Исполняемый исходник обновлён. Формула не запускалась.";
      note.textContent = "Шаг добавлен. Он ещё не подключён к выходу; запуска не было.";
      return;
    }
    if (rewiringNamedOutput) {
      // Keep the proposal detached until the selected section is confirmed.
      const proposal = data.formula, nextHash = data.hash;
      const check = () => ticket === visualTicket && !transformStale() && source === formula.value;
      const confirmation = await visualDescribeResponse({action:"visual_describe",formula:proposal,section},request,check,!kirovMode);
      if (!confirmation || !check()) return;
      const {response:described,data:confirmed} = confirmation;
      if (!described.ok || described.redirected ||
          described.url !== new URL("/api/authoring",location.href).href) throw new Error();
      if (confirmed?.section !== section || confirmed.hash !== nextHash ||
          !Array.isArray(confirmed.sections) || confirmed.sections.length > 24 ||
          !confirmed.sections.includes(section)) throw new Error();
      cancelCurrent();
      resetSampleBuilder();
      clearReceiptInspection();
      formula.value = proposal;
      rememberVisualEdit(source);
      clearVisualCallTrail();
      renderVisualBlocks(confirmed);
      status.textContent = "Исполняемый исходник обновлён. Формула не запускалась.";
      note.textContent = "Источник выхода изменён. Имя, тип и входной JSON прежние; запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "output" && node.dataset.name === fields.output);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
      return;
    }
    cancelCurrent();
    resetSampleBuilder();
    clearReceiptInspection();
    formula.value = data.formula;
    if (detach) {
      cancelAuthoring();
      discardVisualUndo();
      setKirovMode(false);
      inputs.value = "";
      status.textContent = action === "visual_detach_m2_card" ? "Открыта отдельная формула карточки. Входы: URL и HTML; сайт не открывается." : "Открыта отдельная формула сверки. Она не читает сайты и не записывает реестр.";
    } else {
      if (convert) cancelAuthoring();
      rememberVisualEdit(source);
      status.textContent = convert ?
        "JSON преобразован в .loom. План не изменился; запуска не было." :
        "Исполняемый исходник обновлён. Формула не запускалась.";
    }
    if (detach) location.hash = "compose";
    const editedSource = data.formula;
    const editedRevision = revision;
    const currentRemovalRefresh = () => visualTransformEpoch === transformEpoch && revision === editedRevision;
    const removalRefresh = removingNamedStep || insertingNamedAtom ? {from:visualData,profile:false,trail:[],expectedHash:data.hash,
      inspectorTarget:section,current:currentRemovalRefresh} : null;
    const refreshed = visualRequest("visual_describe",section ? {section} : {},"",removalRefresh);
    const refreshTicket = visualTicket;
    await refreshed;
    if (removingStep && refreshTicket === visualTicket && formula.value === editedSource &&
        visualData?.hash === data.hash && (!removingNamedStep ||
          (location.hash === "#compose" && currentRemovalRefresh() && visualData.section === section))) {
      note.textContent = "Шаг удалён. Входной JSON не изменён. Запуска не было. Поведение формулы может измениться.";
      const deleted = stepIDs.indexOf(fields.id);
      const next = stepIDs[deleted + 1] ?? stepIDs[deleted - 1];
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "step" && node.dataset.name === next);
      if (row) row.querySelector("summary").focus();
      else el("visual-loom-open").focus();
    }
    if (insertingNamedAtom && refreshTicket === visualTicket && formula.value === editedSource &&
        location.hash === "#compose" && currentRemovalRefresh() && visualData?.hash === data.hash && visualData.section === section) {
      note.textContent = "Шаг добавлен. Он ещё не подключён к выходу; запуска не было.";
      const inserted = [...el("visual-loom-rows").children].find(row => row.dataset.role === "step" && row.dataset.name === fields.id);
      inserted?.querySelector("summary")?.focus();
    }
    if (duplicatingStep && refreshTicket === visualTicket && formula.value === editedSource &&
        visualData?.hash === data.hash && (visualData.section ?? "") === (section ?? "")) {
      note.textContent = "Копия добавлена. Существующие связи и входной JSON не изменены. Запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "step" && node.dataset.name === fields.new);
      if (row) { row.open = true; row.querySelector("summary").focus(); }
    }
    if (newTypedInput && formula.value === editedSource && !el("visual-loom-typed-input").hidden) {
      el("visual-loom-input-status").textContent = "Вход " + newTypedInput +
        " добавлен. Входной JSON не изменён.";
    }
    if (visualData && action === "visual_rename_input" && formula.value === editedSource) {
      note.textContent = "Вход переименован. Входной JSON не изменён.";
      if (typeof data.hash === "string" && /^[0-9a-f]{64}$/.test(data.hash)) {
        sampleRenameOffer = {source:editedSource,pin:data.hash,old:fields.old,next:fields.new};
        syncSampleRename();
        sampleRenameStatus.textContent = "Можно отдельно заменить ключ " + fields.old + " на " + fields.new + ".";
      }
      const item = [...el("visual-loom-rows").children].find(row => row.dataset.role === "input" && row.dataset.name === fields.new);
      if (item) { item.open = true; item.querySelector("summary").focus({preventScroll:true}); }
    }
    if (visualData && action === "visual_rename_step" && formula.value === editedSource) {
      note.textContent = "Шаг переименован. Ссылки на него обновлены; входной JSON не изменён, запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "step" && node.dataset.name === fields.new);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
    }
    if (rewiringTransform && refreshTicket === visualTicket && formula.value === editedSource &&
        visualData?.hash === data.hash && !visualData.section && visualTransformEpoch === transformEpoch &&
        location.hash === "#compose") {
      note.textContent = "Источник строк TRANSFORM изменён. Входной JSON не изменён; запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "step" && node.dataset.name === fields.step);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
    }
    if (editingIterateLimit && refreshTicket === visualTicket && formula.value === editedSource &&
        visualData?.hash === data.hash && (visualData.section ?? "") === (section ?? "") &&
        visualTransformEpoch === transformEpoch && location.hash === "#compose") {
      note.textContent = "Лимит ITERATE изменён. Входной JSON не изменён; запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "step" && node.dataset.name === fields.step);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
    }
    if (visualData && action === "visual_rewire_argument" && formula.value === editedSource) {
      note.textContent = "Источник входа шага изменён. Другие параметры и входной JSON не изменены; запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "step" && node.dataset.name === fields.step);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
    }
    if (visualData && action === "visual_rewire_output" && formula.value === editedSource) {
      note.textContent = "Источник выхода изменён. Имя, тип и входной JSON прежние; запуска не было.";
      const row = [...el("visual-loom-rows").children].find(node => node.dataset.role === "output" && node.dataset.name === fields.output);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
    }
    if (visualData && action === "visual_edit" && fields.mode === "replace") {
      const row = [...el("visual-loom-rows").children].find(
        node => node.dataset.role === fields.role && node.dataset.name === fields.name);
      if (row) { row.open = true; row.querySelector("summary").focus({preventScroll:true}); }
    }
  } catch {
    if (ticket === visualTicket && source === formula.value && !transformStale() && !navigationStale()) note.textContent = "Локальный редактор не ответил. Исходник не изменён.";
  }
}
// Locate only the operation token in an already compiled let. Keeping
// the original statement bytes preserves literals, comments and dependencies.
function substituteLetKey(row, replacement) {
  const source = row.syntax;
  let i = 0;
  function skip() {
    while (i < source.length) {
      const ch = source[i];
      if (ch === "#") {
        while (i < source.length && source[i] !== "\n") i++;
      } else if (ch === " " || ch === "\t" || ch === "\n" || ch === "\r") {
        i++;
      } else break;
    }
  }
  function take(word) {
    skip();
    if (!source.startsWith(word,i)) return false;
    i += word.length;
    return true;
  }
  if (!take("let") || !take(row.name) || !take("=")) return null;
  skip();
  const start = i;
  if (!take(row.operation)) return null;
  const end = i;
  if (!take("(")) return null;
  return source.slice(0,start) + replacement + source.slice(end);
}
function simpleBlockEditor(data, row) {
  const group = document.createElement("div");
  const op = document.createElement("select");
  op.setAttribute("aria-label", "Атом шага " + row.name);
  const compatible = document.createElement("input");
  compatible.type = "checkbox";
  const current = data.atoms.find(a => a.key === row.operation);
  const same = (a) => a.substitute === true && current?.substitute === true &&
    a.output === current.output && Object.keys(a.inputs).length === Object.keys(current.inputs).length &&
    Object.entries(current.inputs).every(([name, kind]) => Object.hasOwn(a.inputs,name) && a.inputs[name] === kind);
  if (!data.compact_named && current?.substitute === true) {
    const label = document.createElement("label");
    label.append(compatible, " Только атомы с теми же входами и выходом");
    const hint = document.createElement("p");
    hint.className = "hint";
    hint.textContent = "Совпадение имён и типов не означает одинакового поведения. Этот режим меняет только версию или имя атома, не его аргументы.";
    group.append(label,hint);
  }
  function fillOps(value) {
    op.replaceChildren();
    for (const atom of data.compact_named ? data.atoms.filter(a=>a.key===row.operation) : data.atoms) {
      if (!compatible.checked || same(atom)) addOption(op, atom.key, atom.key + " → " + atom.output);
    }
    op.value = [...op.options].some(option => option.value === value) ? value : row.operation;
  }
  fillOps(row.operation);
  group.append(op);
  const ports = document.createElement("div");
  group.append(ports);
  let args = [];
  function refresh() {
    ports.replaceChildren();
    const atom = data.atoms.find(a => a.key === op.value);
    args = [];
    if (!atom) return;
    for (const [name, kind] of Object.entries(atom.inputs)) {
      const label = document.createElement("label");
      label.className = "visual-port";
      label.textContent = name + " · " + kind;
      const arg = document.createElement("input");
      arg.type = "text";
      arg.spellcheck = false;
      arg.value = (compatible.checked || op.value === row.operation ? row.args?.[name] : undefined) ?? "";
      arg.readOnly = compatible.checked;
      arg.placeholder = "JSON или $inputs.… / $steps.…";
      const choices = document.createElement("select");
      choices.setAttribute("aria-label", "Подставить ссылку в " + name);
      choices.disabled = compatible.checked;
      addOption(choices, "", "Подставить ссылку");
      for (const [key, type] of Object.entries(data.graph.inputs)) {
        if (kind === type) addOption(choices, "$inputs."+key, "$inputs."+key);
      }
      for (const step of data.graph.steps) {
        if (step.id !== row.name && kind === step.output) addOption(choices, "$steps."+step.id, "$steps."+step.id);
      }
      choices.addEventListener("change", () => { if (choices.value) arg.value = choices.value; choices.value = ""; });
      label.append(arg);
      ports.append(label, choices);
      args.push([name,arg]);
    }
  }
  op.addEventListener("change", refresh);
  compatible.addEventListener("change", () => {
    fillOps(op.value);
    refresh();
  });
  refresh();
  group.append(visualButton("Применить параметры", () => {
    if (compatible.checked) {
      const pick = data.atoms.find(a => a.key === op.value);
      const statement = pick && same(pick) ? substituteLetKey(row, pick.key) : null;
      if (statement === null) {
        el("visual-loom-status").textContent = "Не удалось безопасно заменить только атом. Используйте точное выражение .loom.";
        return;
      }
      if (statement === row.syntax) {
        el("visual-loom-status").textContent = "Атом не изменён.";
        return;
      }
      void visualRequest("visual_edit", {mode:"replace", role:"step", name:row.name, statement});
      return;
    }
    const after = Array.isArray(row.after) && row.after.length ? " after "+row.after.join(", ") : "";
    const statement = "let "+row.name+" = "+op.value+"("+args.map(([name,field])=>name+" = "+field.value.trim()).join(", ")+")"+after+";";
    if (args.some(([,field])=>!field.value.trim())) {
      el("visual-loom-status").textContent = "Укажите значение или ссылку для каждого входа.";
      return;
    }
    void visualRequest("visual_edit", {mode:"replace", role:"step", name:row.name, statement});
  }));
  return group;
}
function visualNameEdit(data, row) {
  const isStep = row.role === "step";
  const form = document.createElement("form");
  form.className = "visual-block";
  const label = document.createElement("label"), field = document.createElement("input");
  label.append((isStep ? "Новое имя шага " : "Новое имя входа ") + row.name, field);
  field.type = "text";
  field.maxLength = 64;
  field.autocomplete = "off";
  field.spellcheck = false;
  const button = document.createElement("button");
  button.type = "submit";
  button.textContent = isStep ? "Переименовать шаг" : "Переименовать вход";
  const note = document.createElement("p");
  note.className = "hint";
  note.setAttribute("role","status");
  form.append(label,button,note);
  field.addEventListener("input", () => { note.textContent = ""; });
  form.addEventListener("submit", event => {
    event.preventDefault();
    if (visualData !== data || kirovMode || data.sections?.length) return;
    const name = field.value;
    const conflict = isStep ? data.graph.steps.some(step => step.id === name) : Object.hasOwn(data.graph.inputs,name);
    if (!STARTER_ID.test(name) || name === row.name || conflict) {
      note.textContent = !STARTER_ID.test(name) ? "Введите новое имя латиницей." :
        isStep ? "Шаг с таким именем уже есть." : "Вход с таким именем уже есть.";
      field.focus();
      return;
    }
    note.textContent = "";
    if (isStep) {
      if (data.rename_steps !== true || !/^[0-9a-f]{64}$/.test(data.hash)) return;
      void visualRequest("visual_rename_step",{expected_plan:data.hash,old:row.name,new:name});
    } else void visualRequest("visual_rename_input",{old:row.name,new:name});
  });
  return form;
}

function exactVisualPin(value) {
  return typeof value === "string" && value.length === 64 && /^[0-9a-f]{64}$/.test(value);
}

function visualStepRemoval(data, row, source, named) {
  const plan = data.hash, section = data.section, bundlePin = data.remove_bundle_sha256;
  const offered = Array.isArray(data.remove_steps) && data.remove_steps.includes(row.name) &&
    exactVisualPin(plan) && (!named || (Array.isArray(data.sections) && data.sections.includes(section) &&
      exactVisualPin(bundlePin)));
  if (!offered) {
    const hint = document.createElement("p");
    hint.className = "hint";
    hint.textContent = "Удалить можно только неиспользуемый шаг. В формуле должен остаться хотя бы один шаг.";
    return hint;
  }
  const epoch = visualTransformEpoch, stamp = revision;
  const current = () => visualData === data && formula.value === source && !kirovMode &&
    (!named || (location.hash === "#compose" && visualTransformEpoch === epoch && revision === stamp &&
      el("visual-loom-section").value === section));
  const button = visualButton("Удалить неиспользуемый шаг", () => {
    if (!button.isConnected || !current()) return;
    const scoped = named ? {section,expected_bundle:bundlePin} : {};
    void visualRequest("visual_remove_step",{expected_plan:plan,id:row.name,...scoped},"",null,named ? current : null);
  });
  button.setAttribute("aria-label", "Удалить неиспользуемый шаг " + row.name);
  return button;
}

function visualNamedAtomInsertion(data, source, local = false) {
  const section = data.section, plan = data.hash, bundle = data.insert_bundle_sha256;
  const flat = data.compact_flat === true && section === "" && Array.isArray(data.sections) &&
    data.sections.length === 0 && data.rename_steps === true;
  if (kirovMode || !exactVisualPin(plan) || (flat ? local :
      (typeof section !== "string" || !section || !Array.isArray(data.sections) ||
       !data.sections.includes(section) || !exactVisualPin(bundle)))) return null;
  const epoch = visualTransformEpoch, stamp = revision;
  const current = () => visualData === data && formula.value === source && !kirovMode &&
    location.hash === "#compose" && revision === stamp && visualTransformEpoch === epoch &&
    el("visual-loom-section").value === section;
  const idOK = value => typeof value === "string" && /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(value);
  const exactKinds = new Set(["array","bool","int64","money","null","object","records","string"]);
  const carriers = flat ? [
    ...Object.entries(data.graph?.inputs ?? {}).map(([name,kind])=>({ref:"inputs."+name,kind})),
    ...(Array.isArray(data.graph?.steps) ? data.graph.steps.map(step=>({ref:"steps."+step?.id,kind:step?.output})) : [])
  ] : data.insert_carriers;
  if (!Array.isArray(carriers) || carriers.length > 256) return null;
  const localReceipt = data.insert_local_calls;
  if (local && (!galleryFields(localReceipt,"entry_plan_sha256,targets") ||
      !exactVisualPin(localReceipt.entry_plan_sha256) || !Array.isArray(localReceipt.targets) ||
      !localReceipt.targets.length || localReceipt.targets.length > 24)) return null;
  const refs = [], seen = new Set();
  for (const carrier of carriers) {
    if (!carrier || !galleryFields(carrier,"kind,ref") || typeof carrier.ref !== "string" ||
        !exactKinds.has(carrier.kind) || seen.has(carrier.ref)) return null;
    const [scope,name,...tail] = carrier.ref.split(".");
    if (tail.length || !idOK(name) || !["inputs","steps"].includes(scope)) return null;
    seen.add(carrier.ref);
    refs.push([carrier.ref,carrier.kind]);
  }
  if (!Array.isArray(data.graph?.steps) || data.graph.steps.length > 128) return null;
  const known = new Set();
  for (const step of data.graph.steps) {
    if (!step || typeof step !== "object" || Array.isArray(step) || !idOK(step.id) ||
        !exactKinds.has(step.output) || known.has(step.id)) return null;
    known.add(step.id);
  }
  const atoms = [], keys = new Set();
  for (const atom of (local ? localReceipt.targets : [])) {
    if (local && (!galleryFields(atom,"inputs,key,plan_sha256") || !definitionImportKey(atom.key) ||
        atom.key === section || !data.sections.includes(atom.key) || !exactVisualPin(atom.plan_sha256) ||
        !isPortMap(atom.inputs) || Object.entries(atom.inputs).length > 16)) return null;
    if (!atom || typeof atom !== "object" || Array.isArray(atom) || typeof atom.key !== "string" ||
        !atom.key || atom.key.length > 256 || keys.has(atom.key) ||
        (Object.hasOwn(atom,"substitute") && typeof atom.substitute !== "boolean")) return null;
    keys.add(atom.key);
    if (!local && atom.substitute !== true) continue;
    if (/\s/.test(atom.key) || !hubReviewKey(atom.key) || (!local && !exactKinds.has(atom.output)) || !atom.inputs || typeof atom.inputs !== "object" ||
        Array.isArray(atom.inputs) || Object.keys(atom.inputs).length > 128) return null;
    const ports = Object.entries(atom.inputs);
    if (!ports.every(([name,kind])=>idOK(name) && exactKinds.has(kind))) return null;
    if (ports.every(([,kind])=>refs.some(([,type])=>type===kind))) atoms.push(atom);
  }
  if (local && !atoms.length) return null;
  const panel = document.createElement("details"), summary = document.createElement("summary");
  summary.textContent = local ? "Добавить вызов подформулы" : flat ? "Добавить атом" : "Добавить атом в подформулу";
  const form = document.createElement("form"), atomPicker = document.createElement("select");
  const atomLabel = document.createElement("label"), id = document.createElement("input");
  const idLabel = document.createElement("label"), ports = document.createElement("div");
  const submit = document.createElement("button");
  atomPicker.required = true;
  addOption(atomPicker,"",local ? "Выберите подформулу и версию" : "Выберите атом и версию");
  for (const atom of atoms) addOption(atomPicker,atom.key,atom.key+" → "+(local ? "object" : atom.output));
  atomLabel.append(local ? "Подформула" : "Атом",atomPicker);
  id.required = true;
  id.maxLength = 64;
  id.autocomplete = "off";
  idLabel.append("Имя нового шага",id);
  submit.type = "submit";
  submit.textContent = local ? "Добавить вызов" : "Добавить атом";
  submit.disabled = true;
  form.append(atomLabel,idLabel,ports,submit);
  panel.append(summary,form);
  let selected = null, picks = [], pending = false;
  let localClosed = false;
  const applicable = () => current() && panel.open && el("compose-tools").open && !localClosed;
  const ready = () => !pending && selected && applicable() && idOK(id.value) && !known.has(id.value) &&
    picks.every(pick=>pick.allowed.has(pick.select.value));
  const update = () => { submit.disabled = !ready(); };
  panel.addEventListener("toggle",() => {
    if (!panel.open && pending) localClosed = true;
    else if (panel.open && !pending) localClosed = false;
    update();
  });
  const choose = atom => {
    selected = atom;
    picks = [];
    ports.replaceChildren();
    for (const [name,kind] of Object.entries(selected?.inputs ?? {})) {
      const select = document.createElement("select"), label = document.createElement("label");
      select.required = true;
      addOption(select,"","Выберите источник");
      const allowed = new Set(refs.filter(([,type])=>type===kind).map(([ref])=>ref));
      for (const ref of allowed) addOption(select,ref,"$"+ref);
      select.addEventListener("change",update);
      label.append(name+" · "+kind,select);
      picks.push({name,allowed,select});
      ports.append(label);
    }
    update();
  };
  if (local) atomPicker.addEventListener("change",() => choose(atoms.find(atom=>atom.key===atomPicker.value) ?? null));
  else {
    const search = document.createElement("form"), query = document.createElement("input");
    const go = document.createElement("button"), next = document.createElement("button"), status = document.createElement("p");
    query.maxLength = 128;
    query.setAttribute("aria-label",flat ? "Поиск атома для формулы" : "Поиск атома для подформулы");
    go.type = "submit"; go.textContent = "Искать атом";
    next.type = "button"; next.textContent = "Следующая страница"; next.disabled = true;
    status.setAttribute("role","status");
    search.append(query,go,next,status);
    panel.append(search);
    let rows = new Map(), text = "", following = "", searching = null, detailing = null;
    const abort = () => { searching?.abort(); detailing?.abort(); searching = detailing = null; };
    const reset = () => {
      choose(null); rows = new Map(); atomPicker.replaceChildren();
      addOption(atomPicker,"","Выберите атом и версию"); atomPicker.value = "";
    };
    const descriptor = atom => {
      if (!atom || atom.effect !== "pure" || (atom.capabilities !== undefined &&
          (!Array.isArray(atom.capabilities) || atom.capabilities.length !== 0)) ||
          typeof atom.name !== "string" || typeof atom.version !== "string" || !exactKinds.has(atom.output) ||
          !atom.inputs || typeof atom.inputs !== "object" || Array.isArray(atom.inputs)) return null;
      const key = atom.name+"@"+atom.version, entries = Object.entries(atom.inputs);
      if (key.length > 256 || !hubReviewKey(key) || entries.length > 128 ||
          !entries.every(([name,kind])=>idOK(name)&&exactKinds.has(kind))) return null;
      return {key, inputs:atom.inputs, output:atom.output};
    };
    const compatible = atom => Object.values(atom.inputs).every(kind=>refs.some(([,type])=>type===kind));
    const metadata = async (body,req) => {
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        body:JSON.stringify(body),credentials:"same-origin",redirect:"error",signal:req.signal});
      const reply = await response.json();
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      return reply;
    };
    const load = async after => {
      if (!applicable() || pending) return;
      abort(); reset(); following = ""; next.disabled = true;
      const req = new AbortController(), requestTicket = visualTicket; searching = req;
      const timer = window.setTimeout(()=>req.abort(),9000);
      status.textContent = "Ищем в локальном каталоге…";
      try {
        const {page} = await metadata({action:"atom_search",query:{text,limit:24,...(after?{after}:{})}},req);
        if (searching!==req || !applicable() || visualTicket!==requestTicket || req.signal.aborted) return;
        if (!page || !Array.isArray(page.atoms) || page.atoms.length>24 || !Number.isSafeInteger(page.total) ||
            page.total<page.atoms.length) throw new Error();
        let last=after;
        const available=[];
        for (const item of page.atoms) {
          const key=item?.name+"@"+item?.version;
          if (typeof item?.name!=="string" || typeof item?.version!=="string" || !hubReviewKey(key) || key<=last) throw new Error();
          last=key;
          const atom=descriptor(item);
          if (atom && compatible(atom)) available.push(atom);
        }
        if (page.next!==undefined && (!page.atoms.length || page.next!==last)) throw new Error();
        following=page.next ?? ""; next.disabled=!following;
        for (const atom of available) { rows.set(atom.key,atom); addOption(atomPicker,atom.key,atom.key+" → "+atom.output); }
        status.textContent=available.length ? "Выберите точную версию." : "На этой странице нет подходящих входов.";
      } catch {
        if (searching===req && applicable()) status.textContent="Каталог не ответил или вернул неподдерживаемые данные.";
      } finally {
        window.clearTimeout(timer); if (searching===req) searching=null;
      }
    };
    search.addEventListener("submit",event=>{
      event.preventDefault(); if (!applicable() || pending) return;
      text=query.value.trim(); if (new TextEncoder().encode(text).length>128) {abort();reset();following="";next.disabled=true;status.textContent="Запрос слишком длинный.";return;}
      void load("");
    });
    next.addEventListener("click",()=>{if (following) void load(following);});
    atomPicker.addEventListener("change",async ()=>{
      detailing?.abort(); detailing=null; choose(null);
      const pick=rows.get(atomPicker.value);
      if (!pick || !applicable() || pending) return;
      const req=new AbortController(), requestTicket=visualTicket; detailing=req;
      const timer=window.setTimeout(()=>req.abort(),9000);
      try {
        const atom=descriptor((await metadata({action:"atom_detail",operation:pick.key},req)).atom);
        if (detailing!==req || !applicable() || visualTicket!==requestTicket || req.signal.aborted || atomPicker.value!==pick.key) return;
        if (!atom || atom.key!==pick.key || atom.output!==pick.output || !compatible(atom) ||
            Object.keys(atom.inputs).length!==Object.keys(pick.inputs).length ||
            !Object.entries(pick.inputs).every(([k,v])=>Object.hasOwn(atom.inputs,k)&&atom.inputs[k]===v)) throw new Error();
        choose(atom);
      } catch {
        if (detailing===req && applicable()) status.textContent="Не удалось подтвердить точную версию и её входы.";
      } finally {
        window.clearTimeout(timer); if (detailing===req) detailing=null;
      }
    });
    panel.addEventListener("toggle",()=>{
      if (!panel.open) {abort();reset();following="";next.disabled=true;}
    });
  }
  id.addEventListener("input",update);
  form.addEventListener("submit",event => {
    event.preventDefault();
    if (!form.isConnected || !ready() || atomPicker.value !== selected.key) return;
    const bindings = Object.fromEntries(picks.map(pick=>[pick.name,pick.select.value]));
    pending = true;
    update();
    const pins = local ? {expected_entry_plan:localReceipt.entry_plan_sha256,expected_target_plan:selected.plan_sha256} : {};
    // For flat forms preserve the existing server-verified append contract.
    // Only validated reference names and verified exact descriptor ports enter the statement.
    const action = flat ? "visual_edit" : local ? "visual_insert_local_call" : "visual_insert_named_atom";
    const fields = flat ? {mode:"append",role:"step",name:"",statement:
      "let "+id.value+" = "+selected.key+"("+Object.entries(bindings).map(([port,ref])=>port+" = $"+ref).join(", ")+");"} :
      {section,expected_bundle:bundle,expected_plan:plan,id:id.value,operation:selected.key,bindings,...pins};
    void visualRequest(action,fields,"",null,applicable).finally(() => {
      pending = false;
      if (panel.open) localClosed = false;
      update();
    });
  });
  return panel;
}

function visualDuplicateStep(data, row, source, bundlePin) {
  const known = new Set(data.graph.steps.map(step => step.id));
  let name = "";
  for (let index = 1; index <= known.size + 1; index++) {
    const suffix = index === 1 ? "_copy" : "_copy" + index;
    const suggestion = row.name.slice(0,64 - suffix.length) + suffix;
    if (!known.has(suggestion)) { name = suggestion; break; }
  }
  const form = document.createElement("form"), label = document.createElement("label");
  form.className = "visual-block";
  const field = document.createElement("input");
  field.type = "text";
  field.maxLength = 64;
  field.autocomplete = "off";
  field.spellcheck = false;
  field.value = name;
  label.append("Имя копии шага " + row.name, field);
  const button = document.createElement("button");
  button.type = "submit";
  button.textContent = "Дублировать шаг";
  const note = document.createElement("p");
  note.className = "hint";
  note.setAttribute("role","status");
  form.append(label,button,note);
  field.addEventListener("input", () => { note.textContent = ""; });
  form.addEventListener("submit", event => {
    event.preventDefault();
    if (visualData !== data || formula.value !== source || kirovMode ||
        (bundlePin && el("visual-loom-section").value !== data.section)) return;
    if (!STARTER_ID.test(field.value) || known.has(field.value)) {
      note.textContent = STARTER_ID.test(field.value) ?
        "Шаг с таким именем уже есть." : "Введите имя копии латиницей.";
      field.focus();
      return;
    }
    note.textContent = "";
    const section = bundlePin ? {section:data.section,expected_bundle:bundlePin} : {};
    void visualRequest("visual_duplicate_step",{expected_plan:data.hash,id:row.name,new:field.value,...section});
  });
  return form;
}

function visualScanEditor(data, row) {
  const form = document.createElement("form");
  form.className = "visual-block";
  const source = formula.value, contract = row.scan;
  const items = document.createElement("select"), mode = document.createElement("select"),
    state = document.createElement("select"), literal = document.createElement("input");
  function named(text,field) {
    const label = document.createElement("label");
    label.append(text,field);
    return label;
  }
  addOption(mode,"input","Из входа формулы");
  addOption(mode,"literal","Указать целое число");
  for (const [key, kind] of Object.entries(data.graph.inputs)) {
    if (kind === "records") addOption(items,key,key);
    if (kind === "int64") addOption(state,key,key);
  }
  const stateLabel = named("Вход начального состояния",state);
  const literalLabel = named("Начальное состояние (int64)",literal);
  literal.type = "text";
  literal.maxLength = 20;
  literal.spellcheck = false;
  literal.autocomplete = "off";
  items.value = contract.items;
  state.value = contract.state_input ?? state.options[0]?.value ?? "";
  literal.value = contract.state_literal ?? "";
  mode.value = contract.state_input ? "input" : "literal";
  if (!state.options.length) mode.options[0].disabled = true;
  function modeChanged() {
    stateLabel.hidden = state.disabled = mode.value !== "input";
    literalLabel.hidden = literal.disabled = mode.value !== "literal";
  }
  mode.addEventListener("change",modeChanged);
  modeChanged();
  const title = document.createElement("strong");
  title.textContent = "Настроить входы SCAN";
  const hint = document.createElement("p");
  hint.className = "hint";
  hint.textContent = "Применение перепишет только это объявление. Обработчик и зависимости останутся прежними; запуска не будет.";
  const button = document.createElement("button");
  button.type = "submit";
  button.textContent = "Применить входы SCAN";
  const message = document.createElement("p");
  message.className = "hint";
  message.setAttribute("role","status");
  form.append(title,hint,named("Строки SCAN",items),named("Источник начального состояния",mode),
    stateLabel,literalLabel,button,message);
  form.addEventListener("input", () => { message.textContent = ""; });
  form.addEventListener("submit",async event => {
    event.preventDefault();
    if (visualData !== data || formula.value !== source || kirovMode || button.disabled) return;
    const valid = STARTER_ID.test(items.value) && data.graph.inputs[items.value] === "records" &&
      (mode.value === "input" ? STARTER_ID.test(state.value) && data.graph.inputs[state.value] === "int64" :
        mode.value === "literal" && isSampleInt64(literal.value));
    if (!valid) {
      message.textContent = "Выберите вход нужного типа или укажите точное целое int64.";
      (mode.value === "literal" ? literal : state).focus();
      return;
    }
    const init = mode.value === "input" ? "$inputs."+state.value : literal.value;
    const previous = contract.state_input ? "$inputs."+contract.state_input : contract.state_literal;
    if (contract.items === items.value && previous === init) {
      message.textContent = "Входы не изменились.";
      return;
    }
    const after = row.after?.length ? " after "+row.after.join(", ") : "";
    const statement = "scan "+row.name+" then "+contract.target+"(items = $inputs."+items.value+
      ", state = "+init+")"+after+";";
    button.disabled = true;
    try {
      await visualRequest("visual_edit",{mode:"replace",role:"step",name:row.name,statement});
    } finally {
      if (button.isConnected) button.disabled = false;
    }
  });
  return form;
}

// Keep the legacy full descriptor by default. Only authored bundles can opt
// into the smaller projection; the server independently parses the bundle.
async function visualDescribeResponse(body, request, current, allowCompact) {
  let response = await request(body), data = await response.json();
  if (!current()) return null;
  if (allowCompact && response.status === 422 && data?.error?.code === "limit") {
    const header = /^[ \t\r\n]*(?:#[^\n]*\n[ \t\r\n]*)*loom(?:[ \t\r\n]|#[^\n]*\n)+(bundle(?=[ \t\r\n;#])|1(?=[ \t\r\n;#]))/.exec(body.formula);
    const flag = header?.[1] === "bundle" ? "compact_named" : header?.[1] === "1" && !body.section ? "compact_flat" : null;
    if (flag) {
      response = await request({...body,[flag]:true});
      data = await response.json();
      if (!current()) return null;
      if (response.ok && (response.redirected || response.url !== new URL("/api/authoring",location.href).href ||
          data?.[flag] !== true || data.section !== (body.section ?? ""))) throw new Error();
    }
  }
  return {response,data};
}

function visualArgumentRewire(data, row) {
  const atom = data.atoms.find(a => a.key === row.operation && a.substitute === true);
  if (!atom || !/^[0-9a-f]{64}$/.test(data.hash) || data.graph.steps.some(step => step.control)) return null;
  // A producer that depends on the edited step, even indirectly or only via
  // "after", cannot become its source. The compiler still checks the edit.
  const downstream = new Set([row.name]);
  for (const step of data.graph.steps) {
    if (step.dependencies?.some(id => downstream.has(id))) downstream.add(step.id);
  }
  const candidates = [];
  for (const [port,kind] of Object.entries(atom.inputs)) {
    const current = row.args?.[port];
    if (typeof current !== "string" || !bindingReference(current.slice(1)) || current[0] !== "$") continue;
    const refs = [
      ...Object.entries(data.graph.inputs).filter(([,type])=>type===kind).map(([id])=>"$inputs."+id),
      ...data.graph.steps.filter(step=>step.output===kind&&!downstream.has(step.id)).map(step=>"$steps."+step.id),
    ];
    if (!refs.includes(current) || refs.length < 2) continue;
    candidates.push({port,kind,current,refs});
  }
  if (candidates.length === 0) return null;
  const group = document.createElement("details");
  const heading = document.createElement("summary");
  heading.textContent = "Переподключить вход шага";
  group.append(heading);
  for (const {port,kind,current,refs} of candidates) {
    const select = document.createElement("select");
    const label = document.createElement("label");
    label.append("Источник порта " + port + " (" + kind + ")",select);
    for (const ref of refs) addOption(select,ref,ref);
    select.value = current;
    const apply = visualButton("Применить источник порта " + port, () => {
      if (visualData !== data || select.value === current || !refs.includes(select.value)) return;
      const pinnedBundle = data.rewire_bundle_sha256 && data.section ?
        {section:data.section,expected_bundle:data.rewire_bundle_sha256} : {};
      void visualRequest("visual_rewire_argument",{expected_plan:data.hash,step:row.name,port,ref:select.value,...pinnedBundle});
    });
    apply.disabled = true;
    select.addEventListener("change",()=>{apply.disabled = select.value === current;});
    const section = document.createElement("div");
    section.append(label,apply);
    group.append(section);
  }
  return group;
}

function visualIterateLimitEditor(data,row,source) {
  const digest = data.iterate_source_sha256;
  const main = data.graph.control_targets?.[row.name]?.find(item => item.role === "main");
  const count = main?.iteration_limit;
  if (kirovMode || !data.sections?.includes(data.section) || !isReceiptPin(data.hash) ||
      !isReceiptPin(digest) || !Number.isSafeInteger(count) || count < 1 || count > 64) return null;
  const group = document.createElement("div"), label = document.createElement("label");
  const input = document.createElement("input");
  input.type = "text";
  input.inputMode = "numeric";
  input.maxLength = 2;
  input.value = String(count);
  group.dataset.iterateLimit = "";
  label.append("Максимум раундов ITERATE (1–64) ", input);
  const valid = () => /^(?:[1-9]|[1-5][0-9]|6[0-4])$/.test(input.value) && Number(input.value) !== count;
  const apply = visualButton("Применить лимит ITERATE", () => {
    const value = input.value;
    const current = () => visualData === data && formula.value === source && !kirovMode &&
      el("visual-loom-section").value === data.section && input.value === value && valid();
    if (location.hash !== "#compose" || !current()) return;
    void visualRequest("visual_set_iterate_limit",{expected_source:digest,expected_plan:data.hash,
      step:row.name,limit:Number(value)},"",null,current);
  });
  apply.disabled = true;
  input.addEventListener("input", () => { apply.disabled = !valid(); });
  group.append(label,apply);
  return group;
}

function visualTransformItemsEditor(data,row,source) {
  const offer = row.transform_items;
  const digest = data.transform_source_sha256;
  if (kirovMode || data.section !== "" || !data.sections?.length || !isReceiptPin(data.hash) ||
      !isReceiptPin(digest) || !galleryFields(offer,"current,refs") || !bindingReference(offer.current) ||
      !Array.isArray(offer.refs) || !offer.refs.length || offer.refs.length > 256 ||
      !offer.refs.every(ref => bindingReference(ref) && ref !== offer.current) ||
      new Set(offer.refs).size !== offer.refs.length) return null;
  const group = document.createElement("div"), label = document.createElement("label"), picker = document.createElement("select");
  group.dataset.transformItems = "";
  label.append("Источник строк TRANSFORM (records)",picker);
  addOption(picker,offer.current,"$"+offer.current);
  for (const ref of offer.refs) addOption(picker,ref,"$"+ref);
  const apply = visualButton("Применить источник строк TRANSFORM", () => {
    const ref = picker.value;
    const current = () => visualData === data && formula.value === source && !kirovMode &&
      el("visual-loom-section").value === "" && picker.value === ref;
    if (location.hash !== "#compose" || !current() || !offer.refs.includes(ref)) return;
    void visualRequest("visual_rewire_transform_items",{expected_source:digest,expected_plan:data.hash,step:row.name,ref},"",null,current);
  });
  apply.disabled = true;
  picker.addEventListener("change", () => { apply.disabled = !offer.refs.includes(picker.value); });
  group.append(label,apply);
  return group;
}

function visualOutputRewire(data, row, source) {
  const named = Boolean(data.sections?.length);
  const section = data.section, pin = data.rewire_output_bundle_sha256, plan = data.hash;
  if (!exactVisualPin(plan) || (named && (typeof section !== "string" || !section ||
      !data.sections.includes(section) || !exactVisualPin(pin)))) return null;
  const stamp = revision, epoch = visualTransformEpoch;
  const current = () => visualData === data && formula.value === source && !kirovMode &&
    location.hash === "#compose" && revision === stamp && visualTransformEpoch === epoch &&
    el("visual-loom-section").value === section;
  const kind = data.graph.outputs[row.name];
  if (named && typeof kind !== "string") return null;
  const refs = [
    ...Object.entries(data.graph.inputs).filter(([,t])=>t===kind).map(([name])=>"$inputs."+name),
    ...data.graph.steps.filter(step=>step.output===kind).map(step=>"$steps."+step.id),
  ];
  if (refs.length < 2 || !refs.includes(row.output_ref) ||
      (named && (new Set(refs).size !== refs.length ||
        refs.some(ref=>!/^\$(?:inputs|steps)\.[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(ref))))) return null;
  const group = document.createElement("div");
  const label = document.createElement("label");
  const select = document.createElement("select");
  label.append("Источник выхода " + row.name + " (" + kind + ")", select);
  for (const ref of refs) addOption(select,ref,ref);
  select.value = row.output_ref;
  const button = visualButton("Применить источник выхода", () => {
    if (visualData !== data || select.value === row.output_ref || !refs.includes(select.value)) return;
    if (named && (!button.isConnected || !current())) return;
    const scoped = named ? {section,expected_bundle:pin} : {};
    void visualRequest("visual_rewire_output",{expected_plan:plan,output:row.name,ref:select.value,...scoped},
      "",null,named ? current : null);
  });
  button.disabled = true;
  select.addEventListener("change", () => { button.disabled = select.value === row.output_ref; });
  group.append(label,button);
  return group;
}

function focusVisualCall(back) {
  const rows = [...el("visual-loom-rows").children];
  const row = back ? rows.find(node => node.dataset.role === "step" && node.dataset.name === back.step) :
    rows.find(node => node.dataset.role === "input") ?? rows.find(node => node.dataset.role === "step");
  if (row && back) row.open = true;
  const call = back && row ? [...row.querySelectorAll("button[data-call-role]")].find(button =>
    button.dataset.callRole === back.role && button.dataset.callTarget === back.target) : null;
  const target = call ?? row?.querySelector("summary") ?? el("visual-loom-section");
  target.focus({preventScroll:true});
  target.scrollIntoView({block:"nearest"});
}

function visualCallRole(control, role) {
  if (!role) return "";
  if (role === "call") return "вызов";
  if (control === "if" && role === "main") return "тогда";
  if (control === "if" && role === "else") return "иначе";
  if (control === "iterate" && role === "main") return "один раунд";
  return role;
}

function renderVisualCallTrail(data) {
  const context = el("visual-call-context");
  context.hidden = !visualCallTrail.length;
  const text = el("visual-call-trail");
  if (!visualCallTrail.length) { text.textContent = ""; return; }
  text.textContent = visualCallTrail.map(frame =>
    (frame.section || "Главная формула") + " · " + frame.step + (frame.label ? " · " + frame.label : "")
  ).concat(data.section).join(" → ");
}

visualCallBack.addEventListener("click", () => {
  const back = visualCallTrail.at(-1), from = visualData;
  if (!back || !from || location.hash !== "#compose" || back.source !== formula.value ||
      back.profile !== kirovMode || from.section !== back.target) return;
  const epoch = visualTransformEpoch;
  void visualRequest("visual_describe",{section:back.section},"",{
    from, profile:back.profile, back, trail:visualCallTrail.slice(0,-1),
    current:() => visualTransformEpoch === epoch && visualCallTrail.at(-1) === back,
  });
});
window.addEventListener("hashchange", () => {
  if (location.hash !== "#compose") clearVisualCallTrail();
});

window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#compose") {
    visualTransformEpoch++;
    clearVisualCallTrail();
  }
});

let nestedDetailRun = null;
let nestedDetailEpoch = 0;

function clearNestedDetail() {
  nestedDetailEpoch++;
  const run = nestedDetailRun;
  nestedDetailRun = null;
  run?.controller.abort();
  run?.clear();
}

async function readNestedDetail(response) {
  const stream = response.body.getReader();
  const decoder = new TextDecoder("utf-8",{fatal:true});
  let size = 0, raw = "";
  try {
    for (;;) {
      const {done,value} = await stream.read();
      if (done) return raw + decoder.decode();
      size += value.byteLength;
      if (size > 64*1024) throw new Error();
      raw += decoder.decode(value,{stream:true});
    }
  } catch (error) {
    void stream.cancel().catch(()=>{});
    throw error;
  } finally {
    stream.releaseLock();
  }
}

function eligibleParallelDetail(rows,role,target) {
  const roleID = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  if (!Array.isArray(rows) || rows.length < 2 || rows.length > 8 || typeof role !== "string" ||
      !roleID.test(role) || role === "call" || typeof target !== "string" || !target) return false;
  const known = new Map();
  for (const row of rows) {
    if (!galleryFields(row,"operation,role") || typeof row.role !== "string" || !roleID.test(row.role) ||
        typeof row.operation !== "string" || !row.operation || known.has(row.role)) return false;
    known.set(row.role,row.operation);
  }
  return known.has("main") && known.get(role) === target;
}

function readableStepJSON(raw) {
  if (new Blob([raw]).size > 4096 || !/^[ \t\r\n]*[\[{]/.test(raw)) return null;
  try { JSON.parse(raw); } catch { return null; } // Grammar only; keep original tokens.
  let pretty = "", depth = 0, quoted = false, escaped = false, previous = "";
  const line = () => "\n" + "  ".repeat(depth);
  for (const c of raw) {
    if (quoted) {
      pretty += c;
      if (escaped) escaped = false;
      else if (c === "\\") escaped = true;
      else if (c === '"') quoted = false;
      continue;
    }
    if (" \t\r\n".includes(c)) continue;
    const closing = c === "}" || c === "]";
    const opening = previous === "{" || previous === "[";
    if (closing) {
      depth--;
      if (!opening) pretty += line();
    } else if (opening) pretty += line();
    if (c === "{" || c === "[") {
      if (++depth > 16) return null;
    } else if (c === '"') quoted = true;
    pretty += c;
    if (c === ",") pretty += line();
    else if (c === ":") pretty += " ";
    previous = c;
    if (pretty.length > 16384) return null;
  }
  return new Blob([pretty]).size <= 16384 && pretty !== raw ? pretty : null;
}

function stepJSONView(button, args, result) {
  let raw = ["",""], readable = [null,null], formatted = false;
  function paint() {
    args.textContent = formatted ? readable[0] ?? raw[0] : raw[0];
    result.textContent = formatted ? readable[1] ?? raw[1] : raw[1];
    button.textContent = formatted ? "Исходный JSON" : "Читаемый JSON";
    button.hidden = !readable.some(x => x !== null);
  }
  button.addEventListener("click",() => {
    if (button.hidden) return;
    formatted = !formatted;
    paint();
  });
  return (a = "", b = "") => {
    raw = [a,b];
    readable = raw.map(readableStepJSON);
    formatted = false;
    paint();
  };
}

function nestedDetailPayload(raw, target) {
  const record = uniqueCaptureJSON(raw);
  if (!galleryFields(record,"nested_step_detail")) throw new Error();
  const step = record.nested_step_detail;
  const withRole = Object.hasOwn(target,"role");
  if (!galleryFields(step,withRole ? "args,call_id,id,result,role,section" : "args,call_id,id,result,section") ||
      (withRole && step.role !== target.role) || step.call_id !== target.call_id ||
      step.section !== target.section || step.id !== target.id) throw new Error();
  const values = [step.args,step.result].map(field => {
    if (galleryFields(field,"json,status") && field.status === "shown" && typeof field.json === "string" &&
        field.json.length && new Blob([field.json]).size <= 4096) {
      JSON.parse(field.json); // Validate only; display untouched exact decimals.
      return field.json;
    }
    if (galleryFields(field,"status") && field.status === "too_large") return "Значение превышает 4 КиБ.";
    if (galleryFields(field,"status") && field.status === "unavailable") return "Значение недоступно.";
    throw new Error();
  });
  return values;
}

function visualNestedDetail(data,row,source,graphStep) {
  const frame = visualCallTrail[0];
  const section = data.section;
  const parallel = frame?.control === "parallel" && frame.parallelDetail === true &&
    typeof frame.role === "string" && frame.role !== "call" && /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(frame.role);
  if (visualCallTrail.length !== 1 || !frame || frame.section !== "" ||
      (!parallel && (frame.role !== "call" || frame.control)) ||
      frame.profile || kirovMode || frame.source !== source || frame.target !== section ||
      typeof section !== "string" || !section || !Array.isArray(data.sections) || !data.sections.includes(section) ||
      !exactVisualPin(frame.hash) || !exactVisualPin(data.hash) || !source.isWellFormed() ||
      !/^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(frame.step) ||
      !/^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(row.name) ||
      row.role !== "step" || graphStep?.id !== row.name || graphStep.effect !== "pure" ||
      graphStep.implementation !== "native" || graphStep.control ||
      !Array.isArray(data.graph.steps) || !data.graph.steps.length || data.graph.steps.length > 64 ||
      !data.graph.steps.every(step => step?.implementation === "native" && step.effect === "pure" && !step.control) ||
      new Set(data.graph.steps.map(step => step.id)).size !== data.graph.steps.length) return null;
  const stamp = revision, ticket = visualTicket, routeEpoch = visualTransformEpoch;
  const group = document.createElement("div");
  const where = parallel ? "ветви «" + frame.role + "» в PARALLEL «" + frame.step + "»" : "вызова «" + frame.step + "»";
  const note = document.createElement("p");
  note.textContent = "Один запуск главной формулы с текущим примером. Показаны только значения выбранного шага " + where + ".";
  const status = document.createElement("p");
  status.setAttribute("role","status");
  const values = document.createElement("div");
  values.hidden = true;
  const attach = (title) => {
    const label = document.createElement("p"), value = document.createElement("pre");
    label.textContent = title;
    values.append(label,value);
    return value;
  };
  const args = attach("Аргументы"), result = attach("Результат");
  const view = document.createElement("button");
  view.type = "button";
  view.hidden = true;
  values.append(view);
  const showJSON = stepJSONView(view,args,result);
  const clear = () => {
    showJSON();
    status.textContent = "";
    values.hidden = true;
    button.disabled = false;
  };
  const button = visualButton("Запустить и посмотреть шаг подформулы",async () => {
    const active = () => button.isConnected && location.hash === "#compose" && visualData === data &&
      revision === stamp && visualTicket === ticket && visualTransformEpoch === routeEpoch &&
      formula.value === source && !controller &&
      !localDocumentStaged && !kirovMode && visualCallTrail.length === 1 && visualCallTrail[0] === frame &&
      el("visual-loom-section").value === section;
    if (!active() || button.disabled || !globalThis.crypto?.subtle) return;
    const sample = inputs.value;
    if (!sample.isWellFormed() || new Blob([sample]).size > INPUT_LIMIT || new Blob([source]).size > FORMULA_LIMIT) {
      status.textContent = "Текст формулы или примера не подходит для запуска.";
      return;
    }
    clearNestedDetail();
    const run = {controller:new AbortController(),clear}, epoch = nestedDetailEpoch;
    nestedDetailRun = run;
    const current = () => active() && nestedDetailRun === run && nestedDetailEpoch === epoch &&
      inputs.value === sample && !run.controller.signal.aborted;
    button.disabled = true;
    status.textContent = "Выполняем главную формулу…";
    const timer = window.setTimeout(() => {
      if (!current()) return;
      clearNestedDetail();
      status.textContent = "Не дождались ответа Studio. Значения не показаны.";
    },PREVIEW_WAIT_MS);
    try {
      const bytes = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(source));
      if (!current()) return;
      const expected_bundle = [...new Uint8Array(bytes)].map(b=>b.toString(16).padStart(2,"0")).join("");
      const target = {call_id:frame.step,section,id:row.name,expected_bundle,expected_plan:frame.hash,...(parallel && {role:frame.role})};
      const body = JSON.stringify({formula:source,inputs:sample,execute:true,nested_step_detail:target});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/preview",{method:"POST",headers:{"Content-Type":"application/json"},
        body,credentials:"same-origin",redirect:"error",signal:run.controller.signal});
      if (!current()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/preview",location.href).href) throw new Error();
      const raw = await readNestedDetail(response);
      if (!current()) return;
      const shown = nestedDetailPayload(raw,target);
      showJSON(...shown);
      values.hidden = false;
      status.textContent = "Показан шаг «" + row.name + "» " + where + ".";
    } catch {
      if (current()) status.textContent = "Не удалось показать значения выбранного шага. Другие значения не показаны.";
    } finally {
      window.clearTimeout(timer);
      if (nestedDetailRun === run && !current()) clearNestedDetail();
      else if (nestedDetailRun === run) button.disabled = false;
    }
  });
  group.append(note,button,status,values);
  return group;
}

let clearDefinitionDraft = () => {};

function visualDefinitionDraft(data, source) {
  const proof = data.definition_draft, key = data.section;
  if (kirovMode || !key || !data.sections?.includes(key) || !isReceiptPin(data.hash) ||
      !proof || !galleryFields(proof,"entry_plan_sha256,source_sha256") ||
      !isReceiptPin(proof.source_sha256) || !isReceiptPin(proof.entry_plan_sha256)) return null;
  const section = document.createElement("section");
  section.className = "visual-block";
  const open = visualButton("Подготовить отдельную формулу", () => void request());
  const note = document.createElement("p");
  note.className = "hint";
  note.textContent = "Черновик сохранит нужные подформулы и их литералы. Исходная формула и входы не изменятся.";
  const status = document.createElement("p");
  status.setAttribute("role","status");
  const text = document.createElement("textarea");
  text.readOnly = true;
  text.rows = 8;
  text.hidden = true;
  text.setAttribute("aria-label","Текст отдельной формулы Loom");
  const get = visualButton("Скачать черновик .loom", () => {
    if (!current() || !value) return;
    const url = URL.createObjectURL(new Blob([value],{type:"text/plain;charset=utf-8"}));
    const link = document.createElement("a");
    link.href = url;
    link.download = "definition-draft.loom";
    link.click();
    setTimeout(() => URL.revokeObjectURL(url),0);
  });
  get.hidden = true;
  let pending, value = "";
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  const current = () => section.isConnected && !section.hidden && location.hash === "#compose" &&
    el("compose-tools").open && el("visual-loom-section").value === key &&
    source === formula.value && visualData === data && revision === stamp && visualTicket === ticket &&
    visualTransformEpoch === epoch && !kirovMode;
  function clear() {
    pending?.abort();
    pending = null;
    value = text.value = "";
    text.hidden = get.hidden = true;
    open.disabled = false;
    status.textContent = "";
  }
  clearDefinitionDraft = () => { clear(); section.hidden = true; };
  async function request() {
    if (!current() || pending) return;
    clear();
    const controller = new AbortController();
    pending = controller;
    open.disabled = true;
    status.textContent = "Проверяем и отделяем подформулу без запуска…";
    const active = () => pending === controller && current();
    try {
      const response = await fetch("/api/authoring", {
        method:"POST", headers:{"Content-Type":"application/json"}, credentials:"same-origin", redirect:"error",
        signal:controller.signal, body:JSON.stringify({
          action:"derive_definition_draft",formula:source,expected_source:proof.source_sha256,
          expected_entry:proof.entry_plan_sha256,operation:key,expected_definition:data.hash,
        }),
      });
      if (!active()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const raw = await response.text();
      if (!active()) return;
      if (new Blob([raw]).size > (1 << 20)) throw new Error();
      const draft = JSON.parse(raw);
      if (!draft || !galleryFields(draft,"definition_plan_sha256,entry_plan_sha256,formula,operation,source_sha256") ||
          draft.operation !== key || draft.source_sha256 !== proof.source_sha256 ||
          draft.entry_plan_sha256 !== proof.entry_plan_sha256 || draft.definition_plan_sha256 !== data.hash ||
          typeof draft.formula !== "string" || !/^loom (?:1|bundle 1);/.test(draft.formula) ||
          new Blob([draft.formula]).size > FORMULA_LIMIT) throw new Error();
      value = text.value = draft.formula;
      text.hidden = get.hidden = false;
      status.textContent = "Черновик готов. Ничего не запускалось и не сохранялось.";
    } catch {
      if (active()) status.textContent = "Не удалось подготовить черновик. Исходная формула не изменена.";
    } finally {
      if (pending === controller) {
        pending = null;
        open.disabled = false;
      }
    }
  }
  section.append(open,note,status,text,get);
  return section;
}

let clearVisualDefinitionImport = () => {};

function definitionImportKey(value) {
  return typeof value === "string" && value.length <= 158 &&
    /^(?:[A-Za-z][A-Za-z0-9_-]{0,63})(?:\.[A-Za-z][A-Za-z0-9_-]{0,63})*@(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?![\s\S])/.test(value) &&
    value.split("@")[0].length <= 128;
}

function reviewedDefinitionSections(text, report, pin) {
  if (!galleryFields(report,"definition_plan_sha256,inputs,outputs,sections,source_sha256") ||
      report.source_sha256 !== pin || !isReceiptPin(report.definition_plan_sha256) ||
      !isPortMap(report.inputs) || !isPortMap(report.outputs) ||
      !Array.isArray(report.sections) || report.sections.length < 2 || report.sections.length > 25) throw new Error();
  const bytes = new TextEncoder().encode(text);
  const decoder = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true});
  const keys = new Set();
  let prev = 0;
  const sections = report.sections.map(span => {
    if (!galleryFields(span,"end,key,start") || (span.key !== "" && !definitionImportKey(span.key)) ||
        keys.has(span.key) || !Number.isSafeInteger(span.start) || !Number.isSafeInteger(span.end) ||
        span.start <= prev || span.end <= span.start || span.end >= bytes.length ||
        bytes[span.start-1] !== 123 || bytes[span.end] !== 125) throw new Error();
    const body = decoder.decode(bytes.subarray(span.start,span.end));
    if (!body || body.includes("\r")) throw new Error();
    prev = span.end;
    keys.add(span.key);
    return {key:span.key,body};
  });
  if (!keys.has("")) throw new Error();
  return sections;
}

function visualDefinitionImport(data, source) {
  if (kirovMode || data.section !== "" || !data.sections?.includes("") || !isReceiptPin(data.hash) ||
      !/^[ \t\n]*(?:#[^\n]*\n[ \t\n]*)*loom(?:[ \t\n]|#[^\n]*\n)+bundle(?=[ \t\n;#])/.test(source)) return null;
  const panel = document.createElement("details");
  panel.className = "visual-block";
  panel.id = "visual-definition-import";
  const summary = document.createElement("summary");
  summary.textContent = "Добавить подформулу из файла";
  const note = document.createElement("p");
  note.className = "hint";
  note.textContent = "Отдельная .loom или пакет с её подформулами, UTF‑8 с переносами LF. При проверке локальная Studio получит только исходники, без входных данных. Новая версия не заменяет существующие вызовы.";
  const file = document.createElement("input"), key = document.createElement("input");
  file.type = "file";
  file.accept = ".loom";
  file.id = "visual-definition-import-file";
  key.id = "visual-definition-import-key";
  key.type = "text";
  key.maxLength = 158;
  key.autocomplete = "off";
  key.spellcheck = false;
  key.placeholder = "local.capacity@2.0.0";
  const fileLabel = document.createElement("label"), keyLabel = document.createElement("label");
  fileLabel.htmlFor = file.id; fileLabel.textContent = "Файл подформулы";
  keyLabel.htmlFor = key.id; keyLabel.textContent = "Новое имя и точная версия";
  const state = document.createElement("p"), details = document.createElement("pre");
  state.id = "visual-definition-import-status";
  state.setAttribute("role","status");
  details.id = "visual-definition-import-review";
  details.hidden = true;
  details.tabIndex = 0;
  const reviewButton = visualButton("Проверить файл без запуска", () => void review());
  const prepareButton = visualButton("Подготовить добавление", () => void prepare());
  const applyButton = visualButton("Добавить в редактор", apply);
  reviewButton.id = "visual-definition-import-check";
  prepareButton.id = "visual-definition-import-prepare";
  applyButton.id = "visual-definition-import-apply";
  let pending = null, reviewed = null, prepared = null, generation = 0;
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  const current = () => panel.isConnected && !panel.hidden && panel.open && !kirovMode &&
    location.hash === "#compose" && el("compose-tools").open && el("visual-loom-section").value === "" &&
    visualData === data && formula.value === source && revision === stamp &&
    ticket === visualTicket && epoch === visualTransformEpoch;
  const validKey = () => definitionImportKey(key.value) && !data.sections.includes(key.value) &&
    !reviewed?.sections?.some(item=>item.key === key.value);
  function sync() {
    reviewButton.disabled = !!pending || !file.files.length || !current();
    prepareButton.disabled = !!pending || !reviewed || !validKey() || !current();
    applyButton.disabled = !prepared || !current();
  }
  function clear() {
    generation++;
    pending?.abort();
    pending = reviewed = prepared = null;
    details.textContent = state.textContent = "";
    details.hidden = true;
    sync();
  }
  clearVisualDefinitionImport = () => { clear(); panel.hidden = true; };
  file.addEventListener("change",clear);
  key.addEventListener("input",() => {
    generation++;
    pending?.abort();
    pending = prepared = null;
    state.textContent = "";
    if (reviewed) details.textContent = reviewed.label;
    sync();
  });
  summary.addEventListener("click",() => { if (panel.open) clear(); });
  panel.addEventListener("toggle",() => { if (panel.open) sync(); else clear(); });
  function active(p,g) {
    return p === pending && !p.signal.aborted && generation === g && current();
  }
  async function digest(text) {
    const raw = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(text));
    return Array.from(new Uint8Array(raw),byte=>byte.toString(16).padStart(2,"0")).join("");
  }
  async function post(path,body,p) {
    if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
    const res = await fetch(path,{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",signal:p.signal,body});
    if (!res.ok || res.redirected || res.url !== new URL(path,location.href).href) throw new Error();
    return readGalleryReply(res,REQUEST_LIMIT);
  }
  async function review() {
    const picked = file.files[0];
    if (!picked || !current() || pending) return;
    clear();
    const p = new AbortController(), g = generation;
    pending = p;
    const timer = window.setTimeout(()=>p.abort(),PREVIEW_WAIT_MS);
    sync();
    try {
      const text = await exactReplayUTF8(picked,FORMULA_LIMIT);
      if (!active(p,g)) return;
      const nested = /^[ \t\n]*(?:#[^\n]*\n[ \t\n]*)*loom(?:[ \t\n]|#[^\n]*\n)+bundle(?=[ \t\n;#])/.test(text);
      if (text.includes("\r") || (!nested && !/^[ \t\n]*(?:#[^\n]*\n[ \t\n]*)*loom(?:[ \t\n]|#[^\n]*\n)+1(?=[ \t\n;#])/.test(text))) throw new Error();
      const pin = await digest(text);
      if (!active(p,g)) return;
      let graph, plan, sections = null;
      if (nested) {
        const report = await post("/api/authoring",JSON.stringify({action:"inspect_definition_import_bundle",definition:text}),p);
        if (!active(p,g)) return;
        sections = reviewedDefinitionSections(text,report,pin);
        graph = report;
        plan = report.definition_plan_sha256;
      } else {
        const report = await post("/api/preview",JSON.stringify({formula:text,inputs:"",execute:false,contract:true}),p);
        if (!active(p,g)) return;
        graph = report?.graph;
        if (!isReceiptPin(report?.hash) || report.bundle === true || !isPortMap(graph?.inputs) ||
            !isPortMap(graph?.outputs) || !Array.isArray(graph.steps) ||
            !graph.steps.every(step=>step?.effect === "pure" && step.implementation !== "formula")) throw new Error();
        plan = report.hash;
      }
      const ports = values => Object.entries(values).map(([id,kind])=>id+" · "+kind).join(", ") || "нет";
      const label = "SHA-256 файла: "+pin+"\nSHA-256 плана: "+plan+
        "\nВходы: "+ports(graph.inputs)+"\nВыходы: "+ports(graph.outputs)+
        (sections ? "\nБудут добавлены подформулы: "+sections.filter(s=>s.key).map(s=>s.key).join(", ") : "")+
        "\n\n"+text;
      reviewed = {text,pin,plan,label,sections};
      details.textContent = label;
      details.hidden = false;
      state.textContent = "Проверьте код и типы. После этого можно подготовить добавление.";
    } catch {
      if (pending === p && generation === g && current()) state.textContent = "Файл не прошёл проверку. Нужен .loom в UTF‑8 с переносами LF и без лишних подформул в пакете.";
    } finally {
      window.clearTimeout(timer);
      if (pending === p) { pending = null; sync(); }
    }
  }
  async function prepare() {
    const draft = reviewed, operation = key.value;
    if (!draft || !validKey() || !current() || pending) return;
    prepared = null;
    details.textContent = draft.label;
    const p = new AbortController(), g = generation;
    pending = p;
    const timer = window.setTimeout(()=>p.abort(),PREVIEW_WAIT_MS);
    sync();
    try {
      const bundlePin = await digest(source);
      if (!active(p,g)) return;
      const append = (key,body) => "\ndef "+key+" {\n"+body+"\n}\n";
      const suffix = draft.sections ? draft.sections.map(item=>append(item.key || operation,item.body)).join("") :
        append(operation,draft.text);
      const expected = source + suffix;
      if (new Blob([expected]).size > FORMULA_LIMIT) throw new Error();
      const body = JSON.stringify({action:draft.sections ? "prepare_definition_import_bundle" : "prepare_definition_import",
        bundle:source,definition:draft.text,
        expected_bundle:bundlePin,expected_entry:data.hash,expected_source:draft.pin,
        expected_definition:draft.plan,operation});
      const reply = await post("/api/authoring",body,p);
      if (!active(p,g)) return;
      if (!galleryFields(reply,"bundle_sha256,definition_plan_sha256,entry_plan_sha256,formula,operation,source_sha256") ||
          reply.bundle_sha256 !== bundlePin || reply.entry_plan_sha256 !== data.hash ||
          reply.source_sha256 !== draft.pin || reply.definition_plan_sha256 !== draft.plan ||
          reply.operation !== operation || reply.formula !== expected) throw new Error();
      prepared = {formula:expected,operation};
      details.textContent = "Будет добавлено в конец пакета:\n"+expected.slice(source.length);
      state.textContent = "Добавление подготовлено. Главная формула и её вызовы не изменены.";
    } catch {
      if (pending === p && generation === g && current()) state.textContent = "Не удалось подготовить добавление. Проверьте имя, версию и исходник.";
    } finally {
      window.clearTimeout(timer);
      if (pending === p) { pending = null; sync(); }
    }
  }
  function apply() {
    if (!prepared || !current() || !validKey() || key.value !== prepared.operation) return;
    const next = prepared.formula;
    cancelAuthoring();
    cancelCurrent();
    resetSampleBuilder();
    clearReceiptInspection();
    formula.value = next;
    rememberVisualEdit(source);
    status.textContent = "Подформула добавлена. Формула не запускалась, входы не изменились.";
  }
  panel.append(summary,note,fileLabel,file,keyLabel,key,reviewButton,prepareButton,state,details,applyButton);
  sync();
  return panel;
}

window.addEventListener("hashchange", event => {
  if (new URL(event.newURL).hash !== "#compose") {
    clearNamedDefinitionContract();
    clearVisualSectionFlow();
    clearDefinitionDraft();
    clearVisualDefinitionImport();
  }
});
el("compose-tools").addEventListener("toggle", () => {
  if (!el("compose-tools").open) {
    clearNamedDefinitionContract(false);
    clearDefinitionDraft();
    clearVisualDefinitionImport();
  }
});

let clearNamedDefinitionContract = () => {};

function visualNamedDefinitionContract(data,source) {
  const key = data.section, proof = data.definition_draft;
  if (kirovMode || !definitionImportKey(key) || !data.sections?.includes(key) ||
      !isReceiptPin(data.hash) || !galleryFields(proof,"entry_plan_sha256,source_sha256") ||
      !isReceiptPin(proof.source_sha256) || !isReceiptPin(proof.entry_plan_sha256)) return null;
  // Project only native compiled port kinds. Never serialize the graph, source,
  // step values or the enclosing describe response.
  function ports(raw) {
    if (raw === null) return Object.create(null);
    if (!isPortMap(raw)) return null;
    const entries = Object.entries(raw);
    if (entries.length > 256 || entries.some(([name,kind]) =>
      !/^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(name) || !STARTER_KINDS.includes(kind))) return null;
    return Object.fromEntries(entries.sort(([a],[b])=>a<b?-1:a>b?1:0));
  }
  const inputPorts = ports(data.graph?.inputs), outputPorts = ports(data.graph?.outputs);
  if (!inputPorts || !outputPorts) return null;
  const report = {format:"atomloom.named-port-contract",version:1,operation:key,
    bundle_sha256:proof.source_sha256,entry_plan_sha256:proof.entry_plan_sha256,
    definition_plan_sha256:data.hash,inputs:inputPorts,outputs:outputPorts};
  const details = document.createElement("details");
  details.className = "visual-block";
  const summary = document.createElement("summary");
  summary.textContent = "Контракт подформулы: входы и выходы";
  const note = document.createElement("p");
  note.className = "hint";
  note.textContent = "Только имена портов и типы. JSON не содержит формулу или значения входов.";
  const list = document.createElement("dl");
  for (const [label,portMap] of [["Входы",inputPorts],["Выходы",outputPorts]]) {
    const title = document.createElement("dt");
    title.textContent = label;
    const rows = document.createElement("dd");
    rows.textContent = Object.entries(portMap).map(([name,kind])=>name+" · "+kind).join(", ") || "Нет";
    list.append(title,rows);
  }
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  const current = () => details.isConnected && !details.hidden && details.open && el("compose-tools").open &&
    location.hash === "#compose" && el("visual-loom-section").value === key && visualData === data &&
    revision === stamp && visualTicket === ticket && visualTransformEpoch === epoch && formula.value === source && !kirovMode;
  const download = visualButton("Скачать контракт JSON", () => {
    if (!current()) return;
    downloadBinaryPreview(JSON.stringify(report,null,2)+"\n","application/json;charset=utf-8","atomloom-named-port-contract.json");
  });
  clearNamedDefinitionContract = (hide = true) => { details.open = false; if (hide) details.hidden = true; };
  details.append(summary,note,list,download);
  return details;
}

function visualLocalCallSwitch(data,row,source,owner,graphStep) {
  const section = data.section;
  const named = section !== "";
  if (kirovMode || typeof section !== "string" ||
      (named && (!definitionImportKey(section) || !data.sections?.includes(section) ||
                 !isReceiptPin(data.switch_local_entry_plan_sha256))) || row.role !== "step" || graphStep?.control ||
      graphStep?.effect !== "pure" || graphStep.implementation !== "formula" || graphStep.operation !== row.operation ||
      !isReceiptPin(data.hash) || !isReceiptPin(data.switch_local_bundle_sha256) ||
      !definitionImportKey(row.operation) || !data.sections?.includes(row.operation) ||
      !Array.isArray(row.local_versions) || !row.local_versions.length || row.local_versions.length > 23 ||
      new Set(row.local_versions).size !== row.local_versions.length ||
      !row.local_versions.every(key=>definitionImportKey(key) && key !== row.operation && key !== section &&
         key.split("@")[0] === row.operation.split("@")[0] && data.sections.includes(key)) ||
      typeof row.syntax !== "string" || !row.syntax) return null;
  const span = source.indexOf(row.syntax);
  if (span < 0 || source.indexOf(row.syntax,span+1) >= 0) return null;
  const panel = document.createElement("div");
  const label = document.createElement("label"), choice = document.createElement("select");
  label.append("Версия этого вызова",choice);
  addOption(choice,"","Выберите другую версию");
  for (const key of row.local_versions) addOption(choice,key,key);
  const note = document.createElement("p");
  note.className = "hint";
  note.textContent = "Типы совпадают, но результат может измениться. Переключится только этот вызов.";
  const result = document.createElement("p");
  result.setAttribute("role","status");
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  let pending = null;
  const current = () => panel.isConnected && el("compose-tools").open && owner.open &&
    location.hash === "#compose" && visualData === data && formula.value === source &&
    el("visual-loom-section").value === section && revision === stamp && visualTicket === ticket &&
    visualTransformEpoch === epoch && !kirovMode;
  const button = visualButton("Применить версию", () => void update());
  button.disabled = true;
  function clearChoice() {
    pending?.abort();
    pending = null;
    button.disabled = !row.local_versions.includes(choice.value);
    result.textContent = "";
  }
  choice.addEventListener("change",clearChoice);
  owner.addEventListener("toggle", () => { if (!owner.open) clearChoice(); });
  function onlyOneOperation(updated, operation) {
    // The server owns the parser span and type checks. In addition, reject
    // responses that change anything outside one old key inside this row.
    let different = span;
    while (different < source.length && source[different] === updated[different]) different++;
    const left = source.lastIndexOf(row.operation,different);
    const right = left + row.operation.length;
    return left >= span && different < right && right <= span + row.syntax.length &&
      updated === source.slice(0,left)+operation+source.slice(right);
  }
  async function update() {
    const operation = choice.value;
    if (!current() || pending || !row.local_versions.includes(operation)) return;
    const controller = new AbortController();
    pending = controller;
    button.disabled = true;
    result.textContent = "Проверяем новую версию без запуска…";
    const timeout = window.setTimeout(()=>controller.abort(),PREVIEW_WAIT_MS);
    const still = () => current() && pending === controller && choice.value === operation;
    try {
      const request = {action:"visual_switch_local_call",formula:source,expected_bundle:data.switch_local_bundle_sha256,
        expected_plan:data.hash,step:row.name,expected_operation:row.operation,operation};
      if (named) {
        request.section = section;
        request.expected_entry_plan = data.switch_local_entry_plan_sha256;
      }
      const body = JSON.stringify(request);
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",redirect:"error",signal:controller.signal,body});
      if (!still()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const reply = await readGalleryReply(response,REQUEST_LIMIT);
      if (!still() || controller.signal.aborted) return;
      if (!galleryFields(reply,"formula,hash") || !isReceiptPin(reply.hash) || reply.hash === data.hash ||
          typeof reply.formula !== "string" || new Blob([reply.formula]).size > FORMULA_LIMIT ||
          !onlyOneOperation(reply.formula,operation)) throw new Error();
      cancelAuthoring();
      cancelCurrent();
      resetSampleBuilder();
      clearReceiptInspection();
      formula.value = reply.formula;
      rememberVisualEdit(source);
      status.textContent = "Версия вызова изменена. Формула не запускалась, входы не изменились.";
    } catch {
      if (still()) result.textContent = "Не удалось переключить версию. Исходная формула не изменена.";
    } finally {
      window.clearTimeout(timeout);
      if (pending === controller) {
        pending = null;
        button.disabled = !row.local_versions.includes(choice.value);
      }
    }
  }
  panel.append(label,note,button,result);
  return panel;
}

let clearVisualSectionFlow = () => {};

function visualSectionFlow(data,source,rows) {
  const section = data.section, graph = data.graph;
  if (kirovMode || !isReceiptPin(data.hash) || typeof section !== "string" ||
      (section && (!definitionImportKey(section) || !data.sections?.includes(section))) ||
      !isPortMap(graph?.inputs) || !isPortMap(graph?.outputs) || !Array.isArray(graph.steps) ||
      !Array.isArray(data.statements) || data.statements.length > 384) return () => null;
  const model = inspectorUsageIndex(graph);
  if (!model) return () => null;
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  let retired = false;
  const panels = [];
  clearVisualSectionFlow = () => {
    retired = true;
    for (const panel of panels) panel.remove();
    panels.length = 0;
  };
  const current = () => !retired && rows.isConnected && visualData === data && revision === stamp &&
    visualTicket === ticket && visualTransformEpoch === epoch && formula.value === source &&
    el("visual-loom-section").value === section && el("compose-tools").open && location.hash === "#compose" && !kirovMode;
  const jump = (ref,label) => {
    const binding = bindingReference(ref);
    if (!binding || !model.index.has(ref)) return null;
    const role = binding.scope === "inputs" ? "input" : "step";
    if (!data.statements.some(row => row.role === role && row.name === binding.name)) return null;
    return bindingJump(ref,label,() => {
      if (!current()) return;
      const target = [...rows.children].find(row => row.dataset.role === role && row.dataset.name === binding.name);
      focusInspectorAnchor(target?.querySelector("summary"),true);
    });
  };
  const renderFlow = row => {
    let panel;
    if (row.role === "input" || row.role === "step") {
      const ref = (row.role === "input" ? "inputs." : "steps.") + row.name;
      if (!model.index.has(ref)) return null;
      panel = inspectorUsage(model,ref,jump,current);
    } else if (row.role === "output" && Object.hasOwn(graph.outputs,row.name)) {
      panel = document.createElement("p");
      panel.className = "hint";
      const ref = graph.output_refs?.[row.name];
      if (ref === "") {
        panel.textContent = "Источник выхода: значение задано в формуле. Здесь оно не показывается.";
      } else {
        const link = jump(ref,"Перейти к источнику выхода " + row.name + ": " + ref);
        if (link) panel.append("Источник выхода: ",link);
        else panel.textContent = "Прямой источник в этом разделе не показан.";
      }
    }
    if (panel) panels.push(panel);
    return panel ?? null;
  };
  const stepByID = new Map(graph.steps.map(step => [step.id,step]));
  renderFlow.origins = row => {
    if (row.role !== "step" || !stepByID.has(row.name)) return null;
    const details = document.createElement("details");
    details.className = "plan-targets";
    const heading = document.createElement("summary");
    heading.textContent = "Откуда шаг получает данные";
    details.append(heading);
    details.addEventListener("toggle", () => {
      if (!details.open || !details.isConnected || !current() || details.children.length !== 1) return;
      const raw = graph.port_bindings?.[row.name], step = stepByID.get(row.name);
      const dependencies = step.dependencies;
      const bindings = Array.isArray(raw) && raw.length <= 128 ? raw : [];
      const counts = new Map(), linked = new Set(), seen = new Set();
      let partial = !Array.isArray(raw) || raw.length > 128 ||
        !Array.isArray(dependencies) || dependencies.length > 128;
      for (const entry of bindings) {
        if (typeof entry?.port === "string") counts.set(entry.port,(counts.get(entry.port) ?? 0)+1);
      }
      const display = [];
      for (const entry of bindings) {
        if (!entry || typeof entry.port !== "string" || !STARTER_ID.test(entry.port) ||
            !STARTER_KINDS.includes(entry.kind) || counts.get(entry.port) !== 1) {
          partial = true;
          continue;
        }
        const ref = Object.hasOwn(entry,"ref") ? bindingReference(entry.ref) : null;
        if (ref?.scope === "steps" && model.index.has(entry.ref)) linked.add(ref.name);
        display.push({port:entry.port,kind:entry.kind,ref:ref ? entry.ref : null,fixed:!Object.hasOwn(entry,"ref")});
        if (Object.hasOwn(entry,"ref") && (!ref || !model.index.has(entry.ref))) partial = true;
      }
      for (const id of Array.isArray(dependencies) && dependencies.length <= 128 ? dependencies : []) {
        if (typeof id !== "string" || !STARTER_ID.test(id) || id === row.name || !model.index.has("steps."+id)) {
          partial = true;
          continue;
        }
        if (!seen.has(id) && !linked.has(id)) display.push({dependency:id});
        seen.add(id);
      }
      const note = document.createElement("p");
      note.className = "hint";
      note.textContent = "Связи из схемы этого раздела, не результат запуска." +
        (!display.length ? " Источники не показаны." : "") +
        (partial ? " Часть связей может быть недоступна." : "") +
        (display.length > 24 ? " Показаны первые 24 из "+display.length+"." : "");
      details.append(note);
      if (!display.length) return;
      const list = document.createElement("ul");
      for (const item of display.slice(0,24)) {
        const li = document.createElement("li");
        if (item.dependency) {
          const ref = "steps."+item.dependency;
          li.append("Зависимость без указанного порта: ",jump(ref,"Перейти к шагу "+item.dependency) ?? code("$"+ref));
        } else {
          const link = item.ref ? jump(item.ref,"Перейти к источнику порта "+item.port) : null;
          li.append(code(item.port+": "+item.kind), " ← ", link ??
            (item.fixed ? "Значение задано в формуле" : "Источник в этом разделе не показан"));
        }
        list.append(li);
      }
      details.append(list);
    });
    panels.push(details);
    return details;
  };
  renderFlow.overview = () => {
    if (!data.sections?.length) return null;
    const panel = document.createElement("details");
    panel.className = "plan-targets";
    const heading = document.createElement("summary");
    heading.textContent = "Карта раздела: входы, шаги и выходы";
    panel.append(heading);
    panel.addEventListener("toggle", () => {
      if (!panel.open || !panel.isConnected || !current() || panel.children.length !== 1) return;
      const note = document.createElement("p");
      note.className = "hint";
      note.textContent = "Схема выбранного раздела. Порядок в списке не означает порядок выполнения. Подформулы открываются через соответствующий шаг.";
      panel.append(note);
      const focusRow = (role,name,label) => {
        const b = document.createElement("button");
        b.type = "button";
        b.textContent = label;
        b.addEventListener("click", () => {
          if (!current()) return;
          const target = [...rows.children].find(row => row.dataset.role === role && row.dataset.name === name);
          focusInspectorAnchor(target?.querySelector("summary"),true);
        });
        return b;
      };
      const group = (label, entries, render) => {
        const title = document.createElement("h4");
        title.textContent = label+" · "+entries.length;
        panel.append(title);
        if (!entries.length) return;
        const list = document.createElement("ul");
        for (const entry of entries) {
          const li = document.createElement("li");
          render(li,entry);
          list.append(li);
        }
        panel.append(list);
      };
      group("Входы",Object.entries(graph.inputs),(li,[name,kind]) =>
        li.append(focusRow("input",name,name+": "+kind)));
      group("Шаги по схеме",graph.steps,(li,step) => {
        li.append(focusRow("step",step.id,step.id+": "+step.output));
        if (typeof step.control === "string" && STARTER_ID.test(step.control)) {
          li.append(" · ",code(step.control.toUpperCase()));
          const targets = graph.control_targets?.[step.id];
          if (Array.isArray(targets) && targets.length <= 129) {
            for (const target of targets.slice(0,8)) {
              if (typeof target?.role === "string" && STARTER_ID.test(target.role) && definitionImportKey(target.operation))
                li.append(" · ",code(target.role+": "+target.operation));
            }
            if (targets.length > 8) li.append(" · ещё ветвей: "+(targets.length-8));
          }
        } else if (definitionImportKey(step.operation)) {
          li.append(" · ",code(step.operation));
        }
        const deps = Array.isArray(step.dependencies) && step.dependencies.length <= 128 ?
          [...new Set(step.dependencies)].filter(id => typeof id === "string" && stepByID.has(id) && id !== step.id) : [];
        if (deps.length) {
          li.append(" · зависит от: ");
          deps.slice(0,8).forEach((dep,i) => {
            if (i) li.append(", ");
            li.append(jump("steps."+dep,"Перейти к зависимости "+dep) ?? code(dep));
          });
          if (deps.length > 8) li.append(" · ещё: "+(deps.length-8));
        }
      });
      group("Выходы",Object.entries(graph.outputs),(li,[name,kind]) => {
        li.append(focusRow("output",name,name+": "+kind));
        const ref = graph.output_refs?.[name];
        const link = ref ? jump(ref,"Перейти к источнику выхода "+name) : null;
        if (link) li.append(" ← ",link);
        else if (ref === "") li.append(" · значение задано в формуле");
      });
    });
    panels.push(panel);
    return panel;
  };
  renderFlow.callDAG = () => {
    const panel = visualCompiledCallDAG(data,source,current);
    if (panel) panels.push(panel);
    return panel;
  };
  return renderFlow;
}

function visualCompiledCallDAG(data,source,current) {
  const dag = data.call_dag, graph = data.graph;
  if (!galleryFields(dag,"entry_plan_sha256,root,schema,sections,source_sha256") || dag.schema !== 1 ||
      !isReceiptPin(dag.source_sha256) || !isReceiptPin(dag.entry_plan_sha256) ||
      dag.root !== data.section || !source.isWellFormed() || !Array.isArray(data.sections) ||
      !Array.isArray(dag.sections) || dag.sections.length < 2 || dag.sections.length > 25 ||
      JSON.stringify(dag).length > (16 << 10)) return null;
  if (dag.root ? (data.definition_draft?.entry_plan_sha256 !== dag.entry_plan_sha256 ||
      data.definition_draft?.source_sha256 !== dag.source_sha256) : dag.entry_plan_sha256 !== data.hash) return null;
  const portsOK = p => isPortMap(p) && Object.keys(p).length <= 128 &&
    Object.entries(p).every(([k,v]) => STARTER_ID.test(k) && STARTER_KINDS.includes(v));
  const samePorts = (a,b) => Object.keys(a).length === Object.keys(b).length &&
    Object.entries(a).every(([k,v]) => Object.hasOwn(b,k) && b[k] === v);
  const sameSequence = (a,b) => Array.isArray(b) && a.length === b.length && a.every((v,i) => v === b[i]);
  const sections = new Map(), visiting = new Set(), heights = new Map();
  let steps = 0, edges = 0;
  for (const item of dag.sections) {
    if (!galleryFields(item,"hash,inputs,key,outputs,steps") ||
        (item.key !== "" && !definitionImportKey(item.key)) || !data.sections.includes(item.key) ||
        sections.has(item.key) || !isReceiptPin(item.hash) || !portsOK(item.inputs) || !portsOK(item.outputs) ||
        !Array.isArray(item.steps) || item.steps.length > 128 || (steps += item.steps.length) > 128) return null;
    sections.set(item.key,item);
    const prior = new Set();
    for (const step of item.steps) {
      if (!galleryFields(step,"control,dependencies,id,operation,output,targets") ||
          typeof step.id !== "string" || !STARTER_ID.test(step.id) || prior.has(step.id) ||
          typeof step.control !== "string" || step.control && !STARTER_ID.test(step.control) ||
          !definitionImportKey(step.operation) || !STARTER_KINDS.includes(step.output) ||
          !Array.isArray(step.dependencies) || step.dependencies.length > 128 ||
          new Set(step.dependencies).size !== step.dependencies.length ||
          !step.dependencies.every(dep => prior.has(dep)) ||
          !Array.isArray(step.targets) || !step.targets.length || step.targets.length > 129 ||
          (edges += step.targets.length) > 256 || (!step.control && step.targets.length !== 1)) return null;
      prior.add(step.id);
      const roles = new Set();
      for (const [i,target] of step.targets.entries()) {
        if (!galleryFields(target,"operation,plan_sha256,role") || !definitionImportKey(target.operation) ||
            typeof target.role !== "string" || !STARTER_ID.test(target.role) || roles.has(target.role) ||
            (!i && (target.operation !== step.operation || target.role !== (step.control ? "main" : "call"))) ||
            (target.plan_sha256 !== "" && !isReceiptPin(target.plan_sha256))) return null;
        roles.add(target.role);
      }
    }
  }
  const root = sections.get(dag.root);
  if (!root || dag.sections[0] !== root || root.hash !== data.hash ||
      !samePorts(root.inputs,graph.inputs) || !samePorts(root.outputs,graph.outputs) ||
      root.steps.length !== graph.steps.length || !root.steps.every((step,i) => {
        const live = graph.steps[i];
        if (step.id !== live.id || step.operation !== live.operation || step.output !== live.output ||
            step.control !== (live.control ?? "") || !sameSequence(step.dependencies,live.dependencies)) return false;
        if (!step.control) return Boolean(step.targets[0].plan_sha256) === (live.implementation === "formula");
        const targets = graph.control_targets?.[step.id];
        return Array.isArray(targets) && targets.length === step.targets.length &&
          step.targets.every((t,j) => t.role === targets[j]?.role && t.operation === targets[j]?.operation);
      })) return null;
  function visit(item, depth) {
    if (depth > 8 || visiting.has(item.key)) return -1;
    if (heights.has(item.key)) return heights.get(item.key)+depth <= 8 ? heights.get(item.key) : -1;
    visiting.add(item.key);
    let maxHeight = 0;
    for (const step of item.steps) for (const target of step.targets) {
      const child = sections.get(target.operation);
      if (!target.plan_sha256) {
        if (child || data.sections.includes(target.operation)) return -1;
        continue;
      }
      if (!child || child.hash !== target.plan_sha256) return -1;
      const h = visit(child,depth+1);
      if (h < 0) return -1;
      maxHeight = Math.max(maxHeight,h+1);
    }
    visiting.delete(item.key);
    heights.set(item.key,maxHeight);
    return maxHeight;
  }
  if (visit(root,0) < 0 || heights.size !== sections.size) return null;
  const panel = document.createElement("details");
  panel.className = "plan-targets";
  const heading = document.createElement("summary");
  heading.textContent = "Схема вызовов и атомов";
  panel.append(heading);
  const active = () => current() && panel.isConnected && panel.open;
  let attempt = 0;
  panel.addEventListener("toggle", async () => {
    const version = ++attempt;
    if (!active() || panel.children.length !== 1) return;
    try {
      const bytes = new TextEncoder().encode(source);
      if (bytes.length > FORMULA_LIMIT || await hubReviewDigest(bytes) !== dag.source_sha256 ||
          version !== attempt || !active() || panel.children.length !== 1) return;
    } catch { return; }
    const note = document.createElement("p");
    note.className = "hint";
    note.textContent = "Схема компиляции, не трасса запуска. Каждая подформула показана один раз; ссылки ведут к ней в этой схеме.";
    panel.append(note);
    const cards = new Map();
    for (const item of dag.sections) {
      const card = document.createElement("details"), title = document.createElement("summary");
      title.textContent = item.key || "Главная формула";
      card.append(title);
      cards.set(item.key,{card,title});
      panel.append(card);
    }
    for (const item of dag.sections) {
      const {card} = cards.get(item.key);
      if (item.key && item.key !== dag.root) {
        const openEditor = visualButton("Открыть эту подформулу в редакторе", async () => {
          if (!active() || !card.open || !openEditor.isConnected) return;
          const picker = el("visual-loom-section"), tools = el("compose-tools");
          if (picker.value !== dag.root || ![...picker.options].some(option => option.value === item.key)) return;
          const stamp = revision, epoch = visualTransformEpoch, watch = new AbortController();
          tools.addEventListener("toggle",event => {
            if (event.newState === "closed" || !tools.open) watch.abort();
          },{signal:watch.signal});
          // visualRequest deliberately retires the tree on entry. Keep this
          // receipt bound to the original editor, not the now-detached button.
          const stillCurrent = () => !watch.signal.aborted && revision === stamp && visualTransformEpoch === epoch &&
            visualData === data && formula.value === source && tools.open && picker.value === dag.root && !kirovMode;
          try {
            await visualRequest("visual_describe",{section:item.key},"",{
              from:data,profile:false,trail:[],expectedHash:item.hash,current:stillCurrent,
              expectedDefinitionProof:{source_sha256:dag.source_sha256,entry_plan_sha256:dag.entry_plan_sha256}
            });
          } finally { watch.abort(); }
        });
        card.append(openEditor);
      }
      for (const [label, ports] of [["Входы",item.inputs],["Выходы",item.outputs]]) {
        const line = document.createElement("p");
        line.textContent = label+": "+(Object.entries(ports).map(([k,v])=>k+": "+v).join(", ") || "нет");
        card.append(line);
      }
      const list = document.createElement("ol");
      for (const step of item.steps) {
        const li = document.createElement("li");
        li.append(code(step.id+": "+step.output), " · ",code(step.control ? step.control.toUpperCase() : step.operation));
        if (step.dependencies.length) li.append(" · зависит от: "+step.dependencies.join(", "));
        for (const edge of step.targets) {
          if (!step.control && !edge.plan_sha256) continue;
          const label = edge.role+": "+edge.operation;
          if (!edge.plan_sha256) { li.append(" · ",code(label)); continue; }
          const link = visualButton(label,() => {
            if (!active() || !link.isConnected || !card.open) return;
            const target = cards.get(edge.operation);
            if (target?.title.isConnected) focusInspectorAnchor(target.title,true);
          });
          li.append(" · ",link);
        }
        list.append(li);
      }
      card.append(list);
    }
    cards.get(dag.root).card.open = true;
  });
  return panel;
}

function visualControlPortContracts(data,row,graphStep,source) {
  const control = graphStep?.control;
  const offered = data.control_port_contracts?.[row.name], targets = data.graph.control_targets?.[row.name];
  if (kirovMode || row.role !== "step" || !["if","parallel"].includes(control) ||
      graphStep.effect !== "pure" || !isReceiptPin(data.hash) || typeof data.section !== "string" ||
      !Array.isArray(offered) || !Array.isArray(targets) || offered.length < 2 || offered.length > 8 ||
      offered.length !== targets.length || offered[0]?.role !== "main" ||
      (control === "if" && (offered.length !== 2 || offered[1]?.role !== "else"))) return null;
  const validPorts = value => isPortMap(value) && Object.entries(value).length <= 16 &&
    Object.entries(value).every(([name,kind])=>STARTER_ID.test(name) && STARTER_KINDS.includes(kind));
  const names = new Set();
  for (const [index,item] of offered.entries()) {
    const target = targets[index];
    if (!galleryFields(item,"inputs,operation,outputs,plan_sha256,role") ||
        typeof item.role !== "string" || !STARTER_ID.test(item.role) || names.has(item.role) || target?.role !== item.role ||
        target?.operation !== item.operation || !definitionImportKey(item.operation) ||
        !data.sections?.includes(item.operation) || !row.sections?.includes(item.operation) ||
        !isReceiptPin(item.plan_sha256) || !validPorts(item.inputs) || !validPorts(item.outputs)) return null;
    names.add(item.role);
  }
  const panel = document.createElement("details");
  panel.className = "plan-targets";
  const heading = document.createElement("summary");
  heading.textContent = "Контракты ветвей · " + control.toUpperCase();
  panel.append(heading);
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  panel.addEventListener("toggle", () => {
    if (!panel.open || !panel.isConnected || panel.children.length !== 1 || location.hash !== "#compose" ||
        !el("compose-tools").open || el("visual-loom-section").value !== data.section ||
        visualData !== data || formula.value !== source || revision !== stamp || visualTicket !== ticket ||
        visualTransformEpoch !== epoch || kirovMode) return;
    const hint = document.createElement("p");
    hint.className = "hint";
    hint.textContent = "Возможные ветви по схеме. Показаны типы, а не значения или результаты запуска.";
    const list = document.createElement("ul");
    function types(portMap) {
      return Object.entries(portMap).map(([name,kind])=>name + " · " + kind).join(", ") || "нет";
    }
    for (const branch of offered) {
      const li = document.createElement("li");
      li.append(code(visualCallRole(control,branch.role) + ": " + branch.operation),
        " | Входы: " + types(branch.inputs) + " | Выходы: " + types(branch.outputs));
      list.append(li);
    }
    panel.append(hint,list);
  });
  return panel;
}

function visualUnusedDefinitionRemoval(data,source,input = "") {
  const key = data.section, proof = data.definition_draft;
  const rawSpan = input ? (Object.hasOwn(data.unused_input_spans ?? {},input) ? data.unused_input_spans[input] : null) : null;
  const span = input ? (Array.isArray(rawSpan) && rawSpan.length === 2 ? {start:rawSpan[0],end:rawSpan[1]} : null) :
    data.unused_definition_span;
  if (kirovMode || !definitionImportKey(key) || !data.sections?.includes(key) || !isReceiptPin(data.hash) ||
      !galleryFields(proof,"entry_plan_sha256,source_sha256") ||
      !isReceiptPin(proof.source_sha256) || !isReceiptPin(proof.entry_plan_sha256) ||
      !galleryFields(span,"end,start") || !Number.isSafeInteger(span.start) || !Number.isSafeInteger(span.end) ||
      span.start < 1 || span.end <= span.start || !source.isWellFormed()) return null;
  const bytes = new TextEncoder().encode(source);
  if (span.end > bytes.length || bytes.length > FORMULA_LIMIT || bytes[span.end-1] !== (input ? 59 : 125) ||
      (input && (!STARTER_ID.test(input) || !isPortMap(data.graph?.inputs) || !Object.hasOwn(data.graph.inputs,input)))) return null;
  let proposal;
  try {
    const decoder = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true});
    const removed = decoder.decode(bytes.subarray(span.start,span.end));
    if (!(input ? /^input(?=[ \t\r\n#])/ : /^def(?=[ \t\r\n#])/).test(removed)) return null;
    proposal = decoder.decode(bytes.subarray(0,span.start)) + decoder.decode(bytes.subarray(span.end));
  } catch { return null; }
  const panel = document.createElement("details");
  panel.className = "visual-block";
  const heading = document.createElement("summary");
  heading.textContent = input ? "Удалить неиспользуемый вход" : "Удалить неиспользуемую подформулу";
  const hint = document.createElement("p");
  hint.className = "hint";
  hint.textContent = input ?
    "У подформулы нет вызовов, этот вход нигде не используется. Правку можно отменить." :
    "Нет ссылок из других подформул и главной формулы. Будет удалена только декларация " + key + ". Правку можно отменить.";
  const note = document.createElement("p");
  note.setAttribute("role","status");
  const tools = el("compose-tools");
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  let pending = null;
  const current = () => panel.isConnected && panel.open && tools.open && location.hash === "#compose" &&
    el("visual-loom-section").value === key && visualData === data && formula.value === source &&
    revision === stamp && visualTicket === ticket && visualTransformEpoch === epoch && !kirovMode;
  const button = visualButton(input ? "Удалить вход" : "Удалить декларацию",async () => {
    if (!current() || pending) return;
    const abort = new AbortController();
    pending = abort;
    button.disabled = true;
    const active = () => current() && pending === abort && !abort.signal.aborted;
    const close = event => {
      if (event.newState === "closed" || !event.currentTarget.open) abort.abort();
    };
    tools.addEventListener("toggle",close,{signal:abort.signal});
    panel.addEventListener("toggle",close,{signal:abort.signal});
    const timer = window.setTimeout(()=>abort.abort(),PREVIEW_WAIT_MS);
    note.textContent = "Проверяем ссылки и планы без запуска…";
    try {
      const body = JSON.stringify({action:input ? "visual_remove_unused_input" : "visual_remove_unused_definition",formula:source,section:key,
        expected_bundle:proof.source_sha256,expected_entry_plan:proof.entry_plan_sha256,expected_definition_plan:data.hash,
        ...(input ? {input} : {})});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",redirect:"error",signal:abort.signal,body});
      if (!active()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const reply = await readGalleryReply(response,4096);
      if (!active()) return;
      if (!galleryFields(reply,input ? "end,entry_plan_sha256,hash,start" : "end,entry_plan_sha256,start") ||
          reply.entry_plan_sha256 !== proof.entry_plan_sha256 || (input && (!isReceiptPin(reply.hash) || reply.hash === data.hash)) ||
          reply.start !== span.start || reply.end !== span.end) throw new Error();
      cancelAuthoring();
      cancelCurrent();
      resetSampleBuilder();
      clearReceiptInspection();
      clearVisualBlocks();
      formula.value = proposal;
      rememberVisualEdit(source);
      status.textContent = input ? "Неиспользуемый порт удалён. Входной JSON не изменился; запуска не было." :
        "Удалена одна декларация. Входы не изменились, запуска не было.";
      el("visual-loom-open").focus();
    } catch {
      if (active()) note.textContent = (input ? "Не удалось удалить вход. " : "Не удалось удалить декларацию. ") + "Исходник не изменён.";
    } finally {
      window.clearTimeout(timer);
      abort.abort();
      if (pending === abort) {
        pending = null;
        button.disabled = false;
      }
    }
  });
  panel.append(heading,hint,button,note);
  return panel;
}

function visualCreateDefinitionPanel(data,source) {
  const bundle = data.create_definition_bundle_sha256;
  if (kirovMode || data.section !== "" || !data.sections?.includes("") ||
      !isReceiptPin(bundle) || !isReceiptPin(data.hash)) return null;
  const panel = document.createElement("details"), summary = document.createElement("summary");
  panel.className = "visual-block";
  summary.textContent = "Создать подформулу";
  const help = document.createElement("p");
  help.className = "hint";
  help.textContent = "Начальная подформула возвращает выбранный вход без изменений. Вызовы не добавляются.";
  const fields = document.createElement("div");
  function field(label,tag,length) {
    const wrapper = document.createElement("label"), input = document.createElement(tag);
    if (tag === "input") { input.maxLength = length; input.autocomplete = "off"; input.spellcheck = false; }
    wrapper.append(label,input);
    fields.append(wrapper);
    return input;
  }
  const key = field("Имя и версия операции", "input", 158);
  const input = field("Имя входа", "input", 64);
  const kind = field("Тип входа и выхода", "select");
  addOption(kind,"","Выберите тип");
  for (const value of STARTER_KINDS) addOption(kind,value,value);
  const output = field("Имя выхода", "input", 64);
  const note = document.createElement("p");
  note.setAttribute("role","status");
  const preparedSource = document.createElement("pre");
  preparedSource.hidden = true;
  const tools = el("compose-tools");
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  let pending = null, prepared = null;
  const current = () => panel.isConnected && panel.open && tools.open && location.hash === "#compose" &&
    el("visual-loom-section").value === "" && visualData === data && source === formula.value &&
    revision === stamp && visualTicket === ticket && visualTransformEpoch === epoch && !kirovMode;
  const name = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  const selection = () => {
    if (!definitionImportKey(key.value) || data.sections.includes(key.value) || !name.test(input.value) ||
        !name.test(output.value) || !STARTER_KINDS.includes(kind.value)) return null;
    return {operation:key.value,input:input.value,kind:kind.value,output:output.value};
  };
  const prepare = visualButton("Подготовить подформулу",async () => {
    const picked = selection();
    if (!current() || !picked || pending || !globalThis.crypto?.subtle) return;
    invalidate();
    const controller = new AbortController();
    pending = controller;
    const timer = window.setTimeout(()=>controller.abort(),PREVIEW_WAIT_MS);
    const active = () => current() && pending === controller && !controller.signal.aborted;
    const closed = event => {
      if (event.newState === "closed" || !event.currentTarget.open) invalidate();
    };
    tools.addEventListener("toggle",closed,{signal:controller.signal});
    sync();
    note.textContent = "Проверяем новую декларацию без запуска…";
    try {
      const draft = `  loom 1;\n  formula identity_definition;\n  input ${picked.input}:${picked.kind};\n  output ${picked.output}=$inputs.${picked.input};`;
      const suffix = "\ndef "+picked.operation+" {\n"+draft+"\n}\n";
      const next = source + suffix;
      if (new Blob([next]).size > FORMULA_LIMIT) throw new Error();
      const raw = new Uint8Array(await crypto.subtle.digest("SHA-256",new TextEncoder().encode(draft)));
      if (!active()) return;
      const draftPin = Array.from(raw,b=>b.toString(16).padStart(2,"0")).join("");
      const body = JSON.stringify({action:"visual_create_definition",bundle:source,
        expected_bundle:bundle,expected_entry:data.hash,...picked});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",redirect:"error",signal:controller.signal,body});
      if (!active()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const reply = await readGalleryReply(response,REQUEST_LIMIT);
      if (!active()) return;
      if (!galleryFields(reply,"bundle_sha256,definition_plan_sha256,entry_plan_sha256,formula,operation,source_sha256") ||
          reply.operation !== picked.operation || reply.bundle_sha256 !== bundle || reply.entry_plan_sha256 !== data.hash ||
          reply.source_sha256 !== draftPin || !isReceiptPin(reply.definition_plan_sha256) || reply.formula !== next) throw new Error();
      prepared = {picked,next};
      preparedSource.textContent = suffix;
      preparedSource.hidden = false;
      note.textContent = "Новая декларация проверена. Она ещё не добавлена.";
    } catch {
      if (active()) note.textContent = "Не удалось подготовить подформулу. Исходник не изменён.";
    } finally {
      window.clearTimeout(timer);
      controller.abort();
      if (pending === controller) { pending = null; sync(); }
    }
  });
  const apply = visualButton("Добавить подформулу", () => {
    if (!current() || !prepared || JSON.stringify(selection()) !== JSON.stringify(prepared.picked)) return;
    const next = prepared.next;
    invalidate();
    cancelAuthoring();
    cancelCurrent();
    resetSampleBuilder();
    clearReceiptInspection();
    clearVisualBlocks();
    formula.value = next;
    rememberVisualEdit(source);
    status.textContent = "Подформула добавлена. Старые вызовы и входы не изменились; запуска не было.";
    el("visual-loom-open").focus();
  });
  function sync() {
    prepare.disabled = Boolean(pending) || !current() || !selection();
    apply.disabled = !prepared || !current();
  }
  function invalidate() {
    pending?.abort();
    pending = prepared = null;
    preparedSource.textContent = "";
    preparedSource.hidden = true;
    note.textContent = "";
    sync();
  }
  for (const field of [key,input,kind,output]) {
    field.addEventListener("input",invalidate);
    field.addEventListener("change",invalidate);
  }
  panel.addEventListener("toggle",() => { if (!panel.open) invalidate(); else sync(); });
  panel.append(summary,help,fields,prepare,preparedSource,apply,note);
  sync();
  return panel;
}

function visualUnusedOutputAppend(data,source,addInput = false) {
  const section = data.section, proof = data.definition_draft;
  const at = addInput ? data.unused_input_append_offset : data.unused_output_append_offset;
  const bundlePin = addInput ? proof?.source_sha256 : data.insert_bundle_sha256;
  const existing = addInput ? (data.graph?.inputs ?? {}) : data.graph?.outputs;
  if (kirovMode || !definitionImportKey(section) || !data.sections?.includes(section) ||
      !isReceiptPin(data.hash) || !isReceiptPin(bundlePin) || !galleryFields(proof,"entry_plan_sha256,source_sha256") ||
      proof.source_sha256 !== bundlePin || !isReceiptPin(proof.entry_plan_sha256) ||
      !Number.isSafeInteger(at) || at < 1 || !source.isWellFormed() || !isPortMap(existing) ||
      (!addInput && (!Array.isArray(data.insert_carriers) || !data.insert_carriers.length || data.insert_carriers.length > 256))) return null;
  const bytes = new TextEncoder().encode(source);
  if (at >= bytes.length || bytes.length > FORMULA_LIMIT) return null;
  let before, after, trailing;
  try {
    const decoder = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true});
    before = decoder.decode(bytes.subarray(0,at));
    after = decoder.decode(bytes.subarray(at));
    const newline = before.lastIndexOf("\n");
    if (newline < 0 || !(addInput ? /^(?:let|output)(?=[ \t\r\n#])/ : /^output(?=[ \t\r\n#])/).test(after)) return null;
    const indentation = before.slice(newline+1);
    if (!/^[ \t]*(?![\s\S])/.test(indentation)) return null;
    trailing = (before[newline-1] === "\r" ? "\r\n" : "\n") + indentation;
  } catch { return null; }
  const refs = new Map();
  for (const row of (addInput ? [] : data.insert_carriers)) {
    if (!galleryFields(row,"kind,ref") || !STARTER_KINDS.includes(row.kind) || !bindingReference(row.ref) ||
        refs.has(row.ref)) return null;
    refs.set(row.ref,row.kind);
  }
  const panel = document.createElement("details"), title = document.createElement("summary");
  panel.className = "visual-block";
  title.textContent = addInput ? "Добавить вход подформулы" : "Добавить выход подформулы";
  const hint = document.createElement("p");
  hint.className = "hint";
  hint.textContent = addInput ?
    "У подформулы нет вызовов. Новый вход обязателен, но его значение и связи не задаются." :
    "У подформулы нет вызовов. Новый выход берёт значение из выбранного входа или шага и сохраняет его тип.";
  const outputLabel = document.createElement("label"), output = document.createElement("input");
  output.maxLength = 64;
  output.autocomplete = "off";
  outputLabel.append(addInput ? "Имя нового входа" : "Имя нового выхода",output);
  const refLabel = document.createElement("label"), ref = document.createElement("select");
  addOption(ref,"",addInput ? "Выберите тип" : "Выберите источник и его тип");
  if (addInput) for (const kind of STARTER_KINDS) addOption(ref,kind,kind);
  else for (const [path,kind] of refs) addOption(ref,path,"$"+path+" · "+kind);
  refLabel.append(addInput ? "Тип входа" : "Источник выхода",ref);
  const note = document.createElement("p");
  note.setAttribute("role","status");
  const tools = el("compose-tools"), stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch;
  let pending = null;
  const current = () => panel.isConnected && panel.open && tools.open && location.hash === "#compose" &&
    el("visual-loom-section").value === section && visualData === data && revision === stamp && visualTicket === ticket &&
    visualTransformEpoch === epoch && formula.value === source && !kirovMode;
  const valid = () => /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(output.value) &&
    !Object.hasOwn(existing,output.value) && (addInput ? STARTER_KINDS.includes(ref.value) : refs.has(ref.value));
  const button = visualButton(addInput ? "Добавить вход" : "Добавить выход",async () => {
    if (!current() || !valid() || pending) return;
    const name = output.value, path = ref.value, kind = addInput ? path : refs.get(path);
    const declaration = addInput ? "input "+name+":"+kind+";" : "output "+name+" = $"+path+";";
    const expected = before+declaration+trailing+after;
    if (new Blob([expected]).size > FORMULA_LIMIT) return;
    const controller = new AbortController();
    pending = controller;
    sync();
    const active = () => current() && pending === controller && !controller.signal.aborted &&
      output.value === name && ref.value === path;
    const close = event => { if (event.newState === "closed" || !event.currentTarget.open) controller.abort(); };
    tools.addEventListener("toggle",close,{signal:controller.signal});
    panel.addEventListener("toggle",close,{signal:controller.signal});
    const timeout = window.setTimeout(()=>controller.abort(),PREVIEW_WAIT_MS);
    note.textContent = addInput ? "Проверяем новый вход без запуска…" : "Проверяем новый выход без запуска…";
    try {
      const body = JSON.stringify({action:addInput ? "visual_add_unused_input" : "visual_add_unused_output",formula:source,section,
        expected_bundle:bundlePin,expected_entry_plan:proof.entry_plan_sha256,expected_definition_plan:data.hash,
        ...(addInput ? {input:name,kind} : {output:name,reference:path,kind})});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",redirect:"error",signal:controller.signal,body});
      if (!active()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const reply = await readGalleryReply(response,REQUEST_LIMIT);
      if (!active()) return;
      if (!galleryFields(reply,"formula,hash") || !isReceiptPin(reply.hash) || reply.hash === data.hash ||
          reply.formula !== expected) throw new Error();
      cancelAuthoring();
      cancelCurrent();
      resetSampleBuilder();
      clearReceiptInspection();
      clearVisualBlocks();
      formula.value = expected;
      rememberVisualEdit(source);
      status.textContent = (addInput ? "Вход добавлен. " : "Выход добавлен. ") + "Остальные порты и входной JSON прежние; запуска не было.";
      el("visual-loom-open").focus();
    } catch {
      if (active()) note.textContent = (addInput ? "Не удалось добавить вход. " : "Не удалось добавить выход. ") + "Исходник не изменён.";
    } finally {
      window.clearTimeout(timeout);
      controller.abort();
      if (pending === controller) { pending = null; sync(); }
    }
  });
  function sync() { button.disabled = !current() || !valid() || Boolean(pending); }
  function changed() { pending?.abort(); note.textContent = ""; sync(); }
  output.addEventListener("input",changed);
  ref.addEventListener("change",changed);
  panel.addEventListener("toggle",sync);
  panel.append(title,hint,outputLabel,refLabel,button,note);
  sync();
  return panel;
}

function visualUncalledInputRename(data,row,source,removeOutput = false,renameOutput = false,namedStep = false) {
  const section = data.section, old = row.name, proof = data.definition_draft, declaration = data.unused_definition_span;
  const id = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  const outputEdit = removeOutput || renameOutput;
  const spanMap = namedStep ? data.named_step_rename : data.called_input_rename;
  const expectedSites = !outputEdit && Object.hasOwn(spanMap ?? {},old) ? spanMap[old] : null;
  const scopedSplice = namedStep || Array.isArray(expectedSites) && expectedSites.length >= 2 && expectedSites.length <= 256;
  const called = !namedStep && scopedSplice;
  const outputSpans = renameOutput ? data.uncalled_output_name_spans : data.uncalled_output_spans;
  const outputSpan = outputEdit && Object.hasOwn(outputSpans ?? {},old) ? outputSpans[old] : null;
  const ports = outputEdit ? data.graph?.outputs : data.graph?.inputs;
  if (kirovMode || row.role !== (namedStep ? "step" : outputEdit ? "output" : "input") || !id.test(old) || !definitionImportKey(section) ||
      !data.sections?.includes(section) || !isReceiptPin(data.hash) ||
      !galleryFields(proof,"entry_plan_sha256,source_sha256") || !isReceiptPin(proof.entry_plan_sha256) ||
      !isReceiptPin(proof.source_sha256) || (!scopedSplice && (!galleryFields(declaration,"end,start") ||
      !Number.isSafeInteger(declaration.start) || !Number.isSafeInteger(declaration.end))) ||
      (namedStep ? !Array.isArray(expectedSites) || !expectedSites.length || expectedSites.length > 256 ||
        !Array.isArray(data.statements) || !data.statements.some(item => item.role === "step" && item.name === old) :
        !isPortMap(ports) || !Object.hasOwn(ports,old)) || !source.isWellFormed() ||
      (outputEdit && ((removeOutput && Object.keys(ports).length < 2) || !Array.isArray(outputSpan) || outputSpan.length !== 2 ||
        !Number.isSafeInteger(outputSpan[0]) || !Number.isSafeInteger(outputSpan[1]) ||
        outputSpan[0] < declaration.start || outputSpan[1] > declaration.end || outputSpan[1] <= outputSpan[0]))) return null;
  const bytes = new TextEncoder().encode(source);
  if ((!scopedSplice && (declaration.start < 1 || declaration.end <= declaration.start || declaration.end > bytes.length)) ||
      bytes.length > FORMULA_LIMIT) return null;
  let removal, nameBefore, nameAfter;
  if (outputEdit) {
    const [start,end] = outputSpan;
    try {
      const decoder = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true});
      const token = decoder.decode(bytes.subarray(start,end));
      if (renameOutput) {
        if (token !== old || end !== start+old.length) return null;
        nameBefore = decoder.decode(bytes.subarray(0,start));
        nameAfter = decoder.decode(bytes.subarray(end));
      } else {
        if (bytes[end-1] !== 59 || token !== row.syntax) return null;
        removal = decoder.decode(bytes.subarray(0,start)) + decoder.decode(bytes.subarray(end));
      }
    } catch { return null; }
  }
  const panel = document.createElement("details"), heading = document.createElement("summary");
  panel.className = "plan-targets";
  heading.textContent = namedStep ? "Переименовать шаг подформулы" : removeOutput ? "Удалить выход подформулы" : renameOutput ? "Переименовать выход подформулы" : called ? "Переименовать вход и исправить вызовы" : "Переименовать вход подформулы";
  const label = document.createElement("label"), name = document.createElement("input");
  name.maxLength = 64;
  name.autocomplete = "off";
  label.append(namedStep ? "Новое имя шага" : renameOutput ? "Новое имя выхода" : "Новое имя входа",name);
  const note = document.createElement("p");
  note.setAttribute("role","status");
  note.textContent = namedStep ? "Изменятся имя шага и ссылки на него только в этой подформуле." : removeOutput ? "Вызовов нет. Удалится только объявление выхода "+old+"; остальные порты сохранятся." :
    renameOutput ? "Вызовов нет. Изменится только имя выхода; источник и тип останутся прежними." :
    called ? "Изменятся имя входа, его ссылки и именованные аргументы вызовов. Входной JSON не меняется." :
    "Меняются только объявление входа и ссылки на него в этой подформуле. Входной JSON не меняется.";
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch, tools = el("compose-tools");
  let pending = null, prepared = null, stagedClose = null;
  const current = () => panel.isConnected && panel.open && tools.open && location.hash === "#compose" &&
    el("visual-loom-section").value === section && visualData === data && revision === stamp && visualTicket === ticket &&
    visualTransformEpoch === epoch && formula.value === source && !kirovMode;
  const valid = () => removeOutput || (id.test(name.value) && (namedStep ? !data.statements.some(item => item.role === "step" && item.name === name.value) : !Object.hasOwn(ports,name.value)));
  const prepare = visualButton(removeOutput ? "Проверить удаление" : "Проверить переименование",async () => {
    if (!current() || !valid() || pending) return;
    const next = removeOutput ? "" : name.value, controller = new AbortController();
    pending = controller;
    prepared = null;
    stagedClose?.abort();
    stagedClose = null;
    sync();
    const active = () => current() && pending === controller && (removeOutput || name.value === next) && !controller.signal.aborted;
    const timeout = window.setTimeout(()=>controller.abort(),PREVIEW_WAIT_MS);
    const close = event => {
      if (event.newState === "closed" || !event.currentTarget.open) clear();
    };
    tools.addEventListener("toggle",close,{signal:controller.signal});
    panel.addEventListener("toggle",close,{signal:controller.signal});
    note.textContent = "Проверяем ссылки и контракт без запуска…";
    try {
      const body = JSON.stringify({action:namedStep ? "visual_rename_named_step" : removeOutput ? "visual_remove_uncalled_output" :
        renameOutput ? "visual_rename_uncalled_output" : called ? "visual_rename_called_input" : "visual_rename_uncalled_input",
        formula:source,section,expected_bundle:proof.source_sha256,expected_entry_plan:proof.entry_plan_sha256,
        expected_definition_plan:data.hash,...(removeOutput ? {output:old} : renameOutput ? {output:old,new:next} : namedStep ? {step:old,new:next} : {input:old,new:next})});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",redirect:"error",signal:controller.signal,body});
      if (!active()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const reply = await readGalleryReply(response,8192);
      if (!active()) return;
      if (outputEdit) {
        if (!galleryFields(reply,"end,entry_plan_sha256,hash,start") || reply.entry_plan_sha256 !== proof.entry_plan_sha256 ||
            !isReceiptPin(reply.hash) || reply.hash === data.hash || reply.start !== outputSpan[0] || reply.end !== outputSpan[1]) throw new Error();
        const proposal = renameOutput ? nameBefore+next+nameAfter : removal;
        if (new Blob([proposal]).size > FORMULA_LIMIT) throw new Error();
        prepared = {next,proposal};
        note.textContent = removeOutput ? "Проверка завершена. Выход ещё не удалён." :
          "Проверка завершена. Имя выхода ещё не изменено.";
        return;
      }
      if (!galleryFields(reply,called ? "caller_count,entry_plan_sha256,hash,spans" : "entry_plan_sha256,hash,spans") ||
          (called ? !isReceiptPin(reply.entry_plan_sha256) || !Number.isSafeInteger(reply.caller_count) ||
            reply.caller_count < 1 || reply.caller_count >= expectedSites.length :
            namedStep ? !isReceiptPin(reply.entry_plan_sha256) : reply.entry_plan_sha256 !== proof.entry_plan_sha256) ||
          !isReceiptPin(reply.hash) || reply.hash === data.hash || !Array.isArray(reply.spans) ||
          reply.spans.length < 1 || reply.spans.length > 256) throw new Error();
      const decoder = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true});
      const chunks = [];
      let cursor = 0;
      if (scopedSplice && reply.spans.length !== expectedSites.length) throw new Error();
      for (const [index,span] of reply.spans.entries()) {
        if (!Array.isArray(span) || span.length !== 2) throw new Error();
        const [start,end] = span;
        if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) || start < cursor ||
            (scopedSplice ? !Array.isArray(expectedSites[index]) || expectedSites[index].length !== 2 ||
              start !== expectedSites[index][0] || end !== expectedSites[index][1] :
              start < declaration.start || end > declaration.end) ||
            end > bytes.length || end !== start+old.length || decoder.decode(bytes.subarray(start,end)) !== old) throw new Error();
        chunks.push(decoder.decode(bytes.subarray(cursor,start)),next);
        cursor = end;
      }
      chunks.push(decoder.decode(bytes.subarray(cursor)));
      const proposal = chunks.join("");
      if (proposal === source || new Blob([proposal]).size > FORMULA_LIMIT) throw new Error();
      if (namedStep) {
        stagedClose = new AbortController();
        tools.addEventListener("toggle",close,{signal:stagedClose.signal});
      }
      prepared = {next,proposal};
      note.textContent = called ? "Изменится списков аргументов: "+reply.caller_count+". Правка ещё не применена." :
        "Проверка завершена. Ссылок, которые изменятся: "+(reply.spans.length-1)+". Правка ещё не применена.";
    } catch {
      if (active()) note.textContent = (removeOutput ? "Не удалось проверить удаление. " : "Не удалось проверить переименование. ") + "Исходник не изменён.";
    } finally {
      window.clearTimeout(timeout);
      controller.abort();
      if (pending === controller) { pending = null; sync(); }
    }
  });
  const apply = visualButton(removeOutput ? "Удалить выход" : "Применить новое имя",() => {
    if (!prepared || !current() || (!removeOutput && name.value !== prepared.next)) return;
    const proposal = prepared.proposal;
    clear();
    cancelAuthoring();
    cancelCurrent();
    resetSampleBuilder();
    clearReceiptInspection();
    clearVisualBlocks();
    formula.value = proposal;
    rememberVisualEdit(source);
    status.textContent = (namedStep ? "Имя шага и ссылки обновлены. " : removeOutput ? "Выход удалён. " : renameOutput ? "Имя выхода обновлено. " : "Имя входа и ссылки обновлены. ") + "Входной JSON не изменён; запуска не было.";
    el("visual-loom-open").focus();
  });
  function sync() {
    prepare.disabled = !current() || !valid() || Boolean(pending);
    apply.disabled = !prepared || !current();
  }
  function clear() {
    pending?.abort();
    stagedClose?.abort();
    stagedClose = pending = prepared = null;
    note.textContent = "";
    sync();
  }
  name.addEventListener("input",clear);
  panel.addEventListener("toggle",() => { if (panel.open) sync(); else clear(); });
  panel.append(heading,...(removeOutput ? [] : [label]),prepare,apply,note);
  sync();
  return panel;
}

function visualNamedScalarPort(data,row,source) {
  const section = data.section, proof = data.definition_draft;
  const offered = Object.hasOwn(data.named_scalar_ports ?? {},row.name) ? data.named_scalar_ports[row.name] : null;
  const atom = data.atoms?.find(a => a.key === row.operation);
  if (kirovMode || row.role !== "step" || !STARTER_ID.test(row.name) || !definitionImportKey(section) ||
      !data.sections?.includes(section) || !isReceiptPin(data.hash) || !atom || !isPortMap(atom.inputs) ||
      !galleryFields(proof,"entry_plan_sha256,source_sha256") || !isReceiptPin(proof.entry_plan_sha256) ||
      !isReceiptPin(proof.source_sha256) || !offered || typeof offered !== "object" || Array.isArray(offered) ||
      !source.isWellFormed()) return null;
  const bytes = new TextEncoder().encode(source), decoder = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true});
  const choices = new Map(), maxLiteral = 8192;
  if (bytes.length > FORMULA_LIMIT || Object.keys(offered).length > 128) return null;
  function valid(kind,text) {
    if (!text || text !== text.trim() || !text.isWellFormed() || new TextEncoder().encode(text).length > maxLiteral) return false;
    if (kind === "int64") return isSampleInt64(text);
    if (kind === "bool") return text === "true" || text === "false";
    try { const string = JSON.parse(text); return typeof string === "string" && string.isWellFormed(); }
    catch { return false; }
  }
  try {
    for (const [port,item] of Object.entries(offered)) {
      if (!STARTER_ID.test(port) || !galleryFields(item,"kind,span") || !["string","bool","int64"].includes(item.kind) ||
          !Object.hasOwn(atom.inputs,port) || atom.inputs[port] !== item.kind ||
          !Array.isArray(item.span) || item.span.length !== 2) return null;
      const [start,end] = item.span;
      if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) || start < 1 || end <= start || end > bytes.length) return null;
      const old = decoder.decode(bytes.subarray(start,end));
      if (!valid(item.kind,old)) return null;
      choices.set(port,{...item,old});
    }
  } catch { return null; }
  if (!choices.size) return null;
  const panel = document.createElement("details"), heading = document.createElement("summary");
  panel.className = "plan-targets";
  heading.textContent = "Изменить фиксированный аргумент";
  const port = document.createElement("select"), field = document.createElement("textarea");
  const portLabel = document.createElement("label"), valueLabel = document.createElement("label");
  const note = document.createElement("p");
  note.className = "hint";
  note.setAttribute("role","status");
  field.rows = 2;
  field.maxLength = maxLiteral;
  field.spellcheck = false;
  portLabel.append("Аргумент шага",port);
  valueLabel.append("Точное значение JSON (строка в кавычках)",field);
  addOption(port,"","Выберите аргумент");
  for (const [name,item] of choices) addOption(port,name,name+": "+item.kind);
  const stamp = revision, ticket = visualTicket, epoch = visualTransformEpoch, tools = el("compose-tools");
  let pending = null, prepared = null, watch = null;
  const current = () => panel.isConnected && panel.open && tools.open && location.hash === "#compose" &&
    revision === stamp && visualTicket === ticket && visualTransformEpoch === epoch && visualData === data &&
    formula.value === source && el("visual-loom-section").value === section && !kirovMode;
  function ready() {
    const target = choices.get(port.value);
    return target && field.value !== target.old && valid(target.kind,field.value);
  }
  const prepare = visualButton("Проверить значение",async () => {
    if (!current() || pending || !ready()) return;
    clear();
    const name = port.value, literal = field.value, item = choices.get(name), controller = new AbortController();
    pending = controller;
    watch = new AbortController();
    tools.addEventListener("toggle",event => {
      if (event.newState === "closed" || !tools.open) clear();
    },{signal:watch.signal});
    sync();
    const active = () => current() && pending === controller && !controller.signal.aborted &&
      port.value === name && field.value === literal;
    const timeout = window.setTimeout(()=>controller.abort(),PREVIEW_WAIT_MS);
    note.textContent = "Проверяем значение и типы без запуска…";
    try {
      const body = JSON.stringify({action:"visual_edit_named_scalar",formula:source,section,step:row.name,port:name,literal,
        expected_bundle:proof.source_sha256,expected_entry_plan:proof.entry_plan_sha256,expected_definition_plan:data.hash});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new Error();
      const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",redirect:"error",signal:controller.signal,body});
      if (!active()) return;
      if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
      const reply = await readGalleryReply(response,1024);
      if (!active()) return;
      const [start,end] = item.span;
      if (!galleryFields(reply,"entry_plan_sha256,hash,span") || !isReceiptPin(reply.entry_plan_sha256) ||
          !isReceiptPin(reply.hash) || reply.hash === data.hash || !Array.isArray(reply.span) ||
          reply.span.length !== 2 || reply.span[0] !== start || reply.span[1] !== end) throw new Error();
      const proposal = decoder.decode(bytes.subarray(0,start))+literal+decoder.decode(bytes.subarray(end));
      if (proposal === source || new Blob([proposal]).size > FORMULA_LIMIT) throw new Error();
      prepared = {name,literal,proposal};
      note.textContent = "Значение проверено. Исходник ещё не изменён.";
    } catch {
      if (active()) note.textContent = "Не удалось проверить значение. Исходник не изменён.";
    } finally {
      window.clearTimeout(timeout);
      controller.abort();
      if (pending === controller) { pending = null; sync(); }
    }
  });
  const apply = visualButton("Применить значение",() => {
    if (!current() || !prepared || prepared.name !== port.value || prepared.literal !== field.value) return;
    const proposal = prepared.proposal;
    clear();
    cancelAuthoring();
    cancelCurrent();
    resetSampleBuilder();
    clearReceiptInspection();
    clearVisualBlocks();
    formula.value = proposal;
    rememberVisualEdit(source);
    status.textContent = "Изменён один аргумент шага. Входной JSON не изменён; запуска не было.";
    el("visual-loom-open").focus();
  });
  function sync() {
    field.disabled = !choices.has(port.value);
    prepare.disabled = !current() || !ready() || Boolean(pending);
    apply.disabled = !current() || !prepared;
  }
  function clear() {
    pending?.abort();
    watch?.abort();
    pending = watch = prepared = null;
    note.textContent = "";
    sync();
  }
  port.addEventListener("change",() => { field.value = choices.get(port.value)?.old ?? ""; clear(); });
  field.addEventListener("input",clear);
  panel.addEventListener("toggle",() => { if (panel.open) sync(); else clear(); });
  panel.append(heading,portLabel,valueLabel,prepare,apply,note);
  sync();
  return panel;
}

function renderVisualBlocks(data) {
  clearVisualSectionFlow();
  clearNamedDefinitionContract();
  clearDefinitionDraft();
  clearVisualDefinitionImport();
  clearNestedDetail();
  visualData = data;
  const describedSource = formula.value;
  const duplicateBundlePin = typeof data.section === "string" && data.section !== "" &&
    data.sections?.includes(data.section) && typeof data.duplicate_bundle_sha256 === "string" &&
    /^[0-9a-f]{64}$/.test(data.duplicate_bundle_sha256) ?
    data.duplicate_bundle_sha256 : "";
  const guardedRemoval = !kirovMode && !data.sections?.length && Object.hasOwn(data, "remove_steps");
  const navigator = el("visual-loom-section");
  navigator.replaceChildren();
  el("visual-loom-section-select").hidden = !data.sections?.length;
  const sectionLabels = {
    "kirov.m2bomber_catalog@1.0.0":"M2bomber: каталог",
    "kirov.m2bomber_card@1.0.0":"M2bomber: карточка",
    "kirov.m2bomber_page@1.0.0":"M2bomber: шаг к следующей странице",
    "kirov.m2bomber_pagination@1.0.0":"M2bomber: цикл страниц",
    "kirov.mirkvartir_page@1.0.0":"МирКвартир: шаг к следующей странице",
    "kirov.mirkvartir_pagination@1.0.0":"МирКвартир: цикл страниц",
    "kirov.m2bomber_queue@1.0.0":"M2bomber: очередь карточек",
    "kirov.m2bomber_queue_item@1.0.0":"M2bomber: обработка карточки в очереди",
    "kirov.mirkvartir_queue@1.0.0":"МирКвартир: очередь карточек",
    "kirov.mirkvartir_queue_item@1.0.0":"МирКвартир: обработка карточки в очереди",
    "kirov.parallel_sources@1.0.0":"Параллельный запуск источников",
    "kirov.m2bomber_branch@1.0.0":"M2bomber: соединение этапов",
    "kirov.m2bomber_attempt@1.0.0":"M2bomber: обработка недоступности",
    "kirov.mirkvartir_branch@1.0.0":"МирКвартир: соединение этапов",
    "kirov.mirkvartir_attempt@1.0.0":"МирКвартир: обработка недоступности",
    "kirov.read_registry@1.0.0":"Чтение предыдущего реестра",
    "kirov.reconcile_registry@1.0.0":"Сверка карточек по контуру",
    "kirov.prepare_registry@1.0.0":"Снимок реестра и история цен",
    "kirov.publish_registry@1.0.0":"Сохранение реестра",
    "kirov.mirkvartir_catalog@1.0.0":"МирКвартир: каталог",
    "kirov.mirkvartir_card@1.0.0":"МирКвартир: карточка"
  };
  for (const key of data.sections ?? []) addOption(navigator,key,key ? sectionLabels[key] ?? key : "Главная формула: полный запуск");
  navigator.value = data.section ?? "";
  renderVisualCallTrail(data);
  const names = {input:"Вход", step:"Шаг", output:"Выход"};
  const rows = el("visual-loom-rows");
  rows.replaceChildren();
  const rawTitle = el("visual-loom-add").querySelector("summary");
  rawTitle.textContent = data.section ? "Добавить блок текстом (расширенный режим)" : "Добавить блок";
  el("visual-loom-catalog").hidden = Boolean(data.section || data.compact_named || data.compact_flat);
  el("visual-loom-catalog").previousElementSibling.hidden = Boolean(data.section || data.compact_named || data.compact_flat);
  const sectionFlow = visualSectionFlow(data,describedSource,rows);
  const sectionOverview = sectionFlow.overview?.();
  if (sectionOverview) rows.append(sectionOverview);
  const callDAG = sectionFlow.callDAG?.();
  if (callDAG) rows.append(callDAG);
  const ports = visualNamedDefinitionContract(data,describedSource);
  if (ports) rows.append(ports);
  const detached = visualDefinitionDraft(data,describedSource);
  if (detached) rows.append(detached);
  const removeDefinition = visualUnusedDefinitionRemoval(data,describedSource);
  if (removeDefinition) rows.append(removeDefinition);
  const addOutput = visualUnusedOutputAppend(data,describedSource);
  if (addOutput) rows.append(addOutput);
  const addInput = visualUnusedOutputAppend(data,describedSource,true);
  if (addInput) rows.append(addInput);
  const createDefinition = visualCreateDefinitionPanel(data,describedSource);
  if (createDefinition) rows.append(createDefinition);
  const imported = visualDefinitionImport(data,describedSource);
  if (imported) rows.append(imported);
  const addition = visualNamedAtomInsertion(data,describedSource);
  if (addition) rows.append(addition);
  const localAddition = visualNamedAtomInsertion(data,describedSource,true);
  if (localAddition) rows.append(localAddition);
  for (const row of data.statements) {
    const details = document.createElement("details");
    details.className = "visual-block";
    details.dataset.role = row.role;
    details.dataset.name = row.name;
    const summary = document.createElement("summary");
    const graphStep = data.graph.steps.find(step => step.id === row.name);
    const type = row.role === "input" ? data.graph.inputs[row.name] : row.role === "output" ? data.graph.outputs[row.name] : graphStep?.output;
    summary.append(names[row.role]+" · ",code(row.name),type ? " → "+type : "");
    if (graphStep?.control === "filter") summary.append(" · Фильтр");
    if (graphStep?.control === "fold") summary.append(" · Накопление по строкам");
    if (graphStep?.control === "scan") summary.append(" · История состояния");
    details.append(summary);
    const branchPorts = visualControlPortContracts(data,row,graphStep,describedSource);
    if (branchPorts) details.append(branchPorts);
    if (row.role === "output") {
      const removeOutput = visualUncalledInputRename(data,row,describedSource,true);
      if (removeOutput) details.append(removeOutput);
      const renameOutput = visualUncalledInputRename(data,row,describedSource,false,true);
      if (renameOutput) details.append(renameOutput);
    }
    if (row.role === "input") {
      const removeInput = visualUnusedDefinitionRemoval(data,describedSource,row.name);
      if (removeInput) details.append(removeInput);
      const renameInput = visualUncalledInputRename(data,row,describedSource);
      if (renameInput) details.append(renameInput);
    }
    if (row.role === "step" && Object.hasOwn(data.named_step_rename ?? {},row.name)) {
      const renameStep = visualUncalledInputRename(data,row,describedSource,false,false,true);
      if (renameStep) details.append(renameStep);
    }
    if (row.role === "step" && Object.hasOwn(data.named_scalar_ports ?? {},row.name)) {
      const scalar = visualNamedScalarPort(data,row,describedSource);
      if (scalar) details.append(scalar);
    }
    const flow = sectionFlow(row);
    if (flow) details.append(flow);
    const origins = sectionFlow.origins?.(row);
    if (origins) details.append(origins);
    const versionSwitch = visualLocalCallSwitch(data,row,describedSource,details,graphStep);
    if (versionSwitch) details.append(versionSwitch);
    if (!kirovMode && !data.sections?.length && (row.role === "input" || (row.role === "step" && data.rename_steps === true))) {
      details.append(visualNameEdit(data,row));
    }
    if (!kirovMode && (duplicateBundlePin || !data.sections?.length && data.duplicate_steps === true) &&
        row.role === "step" && row.operation && /^[0-9a-f]{64}$/.test(data.hash)) {
      details.append(visualDuplicateStep(data,row,describedSource,duplicateBundlePin));
    }
    const bundleRewire = typeof data.section === "string" && data.section !== "" &&
      /^[0-9a-f]{64}$/.test(data.rewire_bundle_sha256);
    if (row.operation && !kirovMode && (bundleRewire || data.rename_steps === true && !data.sections?.length)) {
      const editor = visualArgumentRewire(data,row);
      if (editor) details.append(editor);
    }
    if (row.role === "output" && row.output_ref && !kirovMode) {
      const editor = visualOutputRewire(data,row,describedSource);
      if (editor) details.append(editor);
    }
    const nestedDetail = visualNestedDetail(data,row,describedSource,graphStep);
    if (nestedDetail) details.append(nestedDetail);
    if (graphStep?.control === "assert") {
      appendAssertExplanation(details, data.graph, graphStep, (ref, label) => {
        const binding = bindingReference(ref);
        if (!binding) return null;
        const role = binding.scope === "inputs" ? "input" : "step";
        if (!data.statements.some(item => item.role === role && item.name === binding.name)) return null;
        return bindingJump(ref, label + ": " + (role === "input" ? "к входу " : "к шагу ") + binding.name, () => {
          if (visualData !== data) return;
          const target = [...rows.children].find(node => node.dataset.role === role && node.dataset.name === binding.name);
          focusInspectorAnchor(target?.querySelector("summary"), true);
        });
      });
    }
    if (graphStep?.control === "filter") {
      const predicate = data.graph.control_targets?.[row.name]?.find((target) => target.role === "main");
      if (predicate) {
        const context = document.createElement("p");
        context.className = "hint";
        context.append("Проверка строки: ", code(predicate.operation),
          " · item: object → bool. Фильтр получает items: records и сохраняет строки, для которых проверка вернула true.");
        details.append(context);
      }
    }
    if (graphStep?.control === "fold" || graphStep?.control === "scan") {
      const reducer = data.graph.control_targets?.[row.name]?.find(target => target.role === "main");
      if (reducer) {
        const context = document.createElement("p");
        context.className = "hint";
        const stateKind = data.graph.port_bindings?.[row.name]?.find(b => b.port === "state")?.kind;
        context.append("Обработчик строки: ", code(reducer.operation), " · получает item: object и state" +
          (stateKind ? ": " + stateKind : "") +
          (graphStep.control === "scan" ? ". Возвращает массив состояний после каждой строки." :
            ". Возвращает конечное состояние после обхода строк."));
        details.append(context);
      }
    }
    if (graphStep?.control === "iterate") {
      const iteration = iterateContext(data.graph.control_targets?.[row.name], data.graph.port_bindings?.[row.name]);
      if (iteration) details.append(iteration);
    }
    if (graphStep?.control === "iterate") {
      const limit = visualIterateLimitEditor(data,row,describedSource);
      if (limit) details.append(limit);
    }
    if (row.scan && !kirovMode) details.append(visualScanEditor(data,row));
    if (graphStep?.control === "transform" && row.transform_items) {
      const transform = visualTransformItemsEditor(data,row,describedSource);
      if (transform) details.append(transform);
    }
    if (row.operation) details.addEventListener("toggle", () => {
      if (details.open && !details.querySelector("[data-typed-ports]")) {
        const ports = simpleBlockEditor(data,row);
        ports.dataset.typedPorts = "";
        summary.after(ports);
      }
    });
    const definitions = new Set((row.sections ?? []).filter(key => data.sections?.includes(key)));
    const compiledCalls = graphStep?.control ? data.graph.control_targets?.[row.name] ?? [] :
      graphStep?.implementation === "formula" ? [{role:"call",operation:graphStep.operation}] : [];
    const calls = compiledCalls.filter(call => definitions.has(call.operation));
    // Keep the established definition-only jump when older metadata omits
    // compiled branch roles; never infer a branch from declaration order.
    for (const key of definitions) {
      if (!calls.some(call => call.operation === key)) calls.push({role:"",operation:key});
    }
    for (const {role,operation} of calls) {
      const target = sectionLabels[operation] ?? operation;
      const label = visualCallRole(graphStep?.control,role);
      const jump = visualButton("Открыть подформулу: " + target + (label && role !== "call" ? " · " + label : ""), () => {
        if (visualData !== data || formula.value !== describedSource || location.hash !== "#compose" ||
            navigator.value !== (data.section ?? "") || !/^[0-9a-f]{64}$/.test(data.hash)) return;
        const caller = {source:describedSource,profile:kirovMode,section:data.section ?? "",hash:data.hash,
          step:row.name,role,label,target:operation,control:graphStep?.control,
          parallelDetail:graphStep?.implementation === "control" && graphStep.control === "parallel" &&
            eligibleParallelDetail(compiledCalls,role,operation)};
        // A bounded trail is local navigation, not a call stack or run trace.
        const trail = visualCallTrail.concat(caller).slice(-24);
        const epoch = visualTransformEpoch;
        void visualRequest("visual_describe",{section:operation},"",{from:data,profile:kirovMode,trail,
          current:() => visualTransformEpoch === epoch});
      });
      jump.dataset.callRole = role;
      jump.dataset.callTarget = operation;
      details.append(jump);
    }
    const declaration = document.createElement("details");
    if (!row.operation) declaration.open = true;
    const declarationTitle = document.createElement("summary");
    declarationTitle.textContent = "Точное выражение .loom";
    const field = document.createElement("textarea");
    field.setAttribute("aria-label", "Выражение " + row.name);
    field.rows = Math.max(2,Math.min(14,row.syntax.split("\n").length+1));
    field.spellcheck = false;
    field.value = row.syntax;
    declaration.append(declarationTitle,field,visualButton("Применить выражение", () => {
      void visualRequest("visual_edit",{mode:"replace",role:row.role,name:row.name,statement:field.value});
    }));
    details.append(declaration);
    const namedRemoval = !kirovMode && typeof data.section === "string" && data.section !== "";
    if (row.role === "step" && (guardedRemoval || namedRemoval)) {
      details.append(visualStepRemoval(data,row,describedSource,namedRemoval));
    } else details.append(visualButton("Удалить блок", () => {
      void visualRequest("visual_edit",{mode:"remove",role:row.role,name:row.name,statement:""});
    }));
    rows.append(details);
  }
  const catalog = el("visual-loom-catalog");
  catalog.replaceChildren();
  addOption(catalog,"","Выбрать точную версию");
  for (const atom of data.atoms) addOption(catalog,atom.key,atom.key+" → "+atom.output);
  el("visual-loom-typed-input").hidden = kirovMode || Boolean(data.sections?.length);
  el("visual-loom-workspace").hidden = false;
}
el("visual-loom-open").addEventListener("click", () => {
  if (!kirovMode && formula.value.trimStart().startsWith("{")) {
    void visualRequest("visual_convert");
    return;
  }
  void visualRequest("visual_describe");
});
el("kirov-detach").addEventListener("click", () => void visualRequest("visual_detach_kirov"));
el("visual-loom-from-editor").addEventListener("click", () => {
  location.hash = "compose";
  el("visual-loom-open").click();
});
el("visual-loom-section").addEventListener("change", event => void visualRequest("visual_describe",{section:event.target.value}));
const visualTypedInput = el("visual-loom-typed-input");
const visualInputName = el("visual-loom-input-name"), visualInputKind = el("visual-loom-input-kind");
const visualInputStatus = el("visual-loom-input-status");
for (const kind of STARTER_KINDS) addOption(visualInputKind,kind,kind);
visualTypedInput.addEventListener("input", () => { visualInputStatus.textContent = ""; });
visualTypedInput.addEventListener("submit", event => {
  event.preventDefault();
  if (!visualData || visualTypedInput.hidden || kirovMode || visualData.sections?.length) return;
  const name = visualInputName.value, kind = visualInputKind.value;
  if (!STARTER_ID.test(name)) {
    visualInputStatus.textContent = "Имя должно начинаться с латинской буквы; дальше допустимы буквы, цифры, _ и -.";
    visualInputName.focus();
    return;
  }
  if (Object.hasOwn(visualData.graph.inputs,name)) {
    visualInputStatus.textContent = "Вход с таким именем уже есть.";
    visualInputName.focus();
    return;
  }
  if (!STARTER_KINDS.includes(kind)) {
    visualInputStatus.textContent = "Выберите тип входа.";
    visualInputKind.focus();
    return;
  }
  visualInputStatus.textContent = "";
  void visualRequest("visual_edit",{mode:"append",role:"input",name:"",statement:"input "+name+": "+kind+";"},name);
});
el("visual-loom-role").addEventListener("change", () => {
  const role = el("visual-loom-role").value;
  if (role === "input") el("visual-loom-statement").value = "input new_input: string;";
  if (role === "output") el("visual-loom-statement").value = "output new_output = ";
  if (role === "step") el("visual-loom-statement").value = "";
});
el("visual-loom-catalog").addEventListener("change", (event) => {
  if (visualData?.section) return;
  const atom = visualData?.atoms.find(a => a.key === event.target.value);
  if (!atom) return;
  const defaults = {string:'""',int64:"0",bool:"false",object:"{}",array:"[]",records:"[]",null:"null"};
  const arg = (kind) => Object.entries(visualData.graph.inputs).find(([,v])=>v===kind)?.[0];
  const args = Object.entries(atom.inputs).map(([name,kind]) => {
    const input = arg(kind);
    return name + " = " + (input ? "$inputs."+input : defaults[kind] ?? "null");
  });
  const existing = new Set(visualData.statements.filter(row=>row.role==="step").map(row=>row.name));
  let step = "new_step";
  for (let i=2; existing.has(step); i++) step = "new_step_"+i;
  el("visual-loom-role").value = "step";
  el("visual-loom-statement").value = "let "+step+" = "+atom.key+"("+args.join(", ")+");";
});
el("visual-loom-insert").addEventListener("click", () => {
  if (!visualData) return;
  void visualRequest("visual_edit",{mode:"append",role:el("visual-loom-role").value,name:"",statement:el("visual-loom-statement").value});
});


function addOption(select, value, label) {
  const option = document.createElement("option");
  option.value = value;
  option.textContent = label;
  select.append(option);
}

const AUTHOR_LITERAL_LIMIT = 8 * 1024;
const authorLiteralKinds = new Set(["string", "int64", "bool", "null"]);

function authorLiteralControl(id, port, kind) {
  const holder = document.createElement("div");
  holder.className = "author-literal";
  if (kind === "null") {
    const note = document.createElement("p");
    note.className = "hint";
    note.append(document.createTextNode("Fixed value: "), code("null"));
    holder.append(note);
    return {holder, field: null};
  }
  const field = document.createElement(kind === "string" ? "textarea" : kind === "bool" ? "select" : "input");
  field.id = id;
  field.spellcheck = false;
  const label = document.createElement("label");
  label.htmlFor = id;
  label.textContent = "Literal " + port;
  switch (kind) {
    case "string":
      field.rows = 2;
      field.maxLength = AUTHOR_LITERAL_LIMIT;
      break;
    case "bool":
      addOption(field, "false", "false");
      addOption(field, "true", "true");
      break;
    default:
      field.type = "text";
      field.required = true;
      field.maxLength = 20;
      field.autocomplete = "off";
      break;
  }
  holder.append(label, field);
  if (kind === "int64") {
    const help = document.createElement("p");
    help.id = id + "-help";
    help.className = "hint";
    help.textContent = "Use an exact decimal int64 without a plus sign, leading zeros, or negative zero.";
    field.setAttribute("aria-describedby", help.id);
    holder.append(help);
  }
  return {holder, field};
}

function fillAuthorBindings() {
  const atom = authorModel?.atoms.find(({key}) => key === authorAtom.value);
  authorDetails.hidden = !atom;
  authorBindings.replaceChildren();
  bindingControls = [];
  authorTimeout.value = "";
  authorProblem();
  authorStatus.textContent = "";
  if (!atom) return;
  el("author-operation-label").textContent = "Step settings · returns " + atom.output;
  let unavailable = false;
  for (const [port, kind] of Object.entries(atom.inputs).sort(([a], [b]) => a.localeCompare(b))) {
    const row = document.createElement("div");
    row.className = "author-field";
    const source = document.createElement("div");
    const label = document.createElement("label");
    const select = document.createElement("select");
    select.id = "author-binding-" + bindingControls.length;
    select.required = true;
    label.htmlFor = select.id;
    label.textContent = "Bind " + port;
    addOption(select, "", "Select a " + kind + " source");
    const choices = Object.entries(authorModel.sources).filter(([, type]) => type === kind);
    for (const [ref] of choices) addOption(select, ref, ref + " (" + kind + ")");
    source.append(label, select);
    let mode = null;
    let field = null;
    if (authorLiteralKinds.has(kind)) {
      const modeLabel = document.createElement("label");
      mode = document.createElement("select");
      mode.id = select.id + "-mode";
      modeLabel.htmlFor = mode.id;
      modeLabel.textContent = "Binding mode for " + port;
      addOption(mode, "reference", "Reference");
      addOption(mode, "literal", "Fixed literal (" + kind + ")");
      const fixed = authorLiteralControl(select.id + "-literal", port, kind);
      field = fixed.field;
      const update = () => {
        const literal = mode.value === "literal";
        source.hidden = literal;
        select.disabled = literal;
        fixed.holder.hidden = !literal;
        if (field) field.disabled = !literal;
      };
      mode.addEventListener("change", update);
      row.append(modeLabel, mode, source, fixed.holder);
      update();
    } else {
      row.append(source);
      if (!choices.length) unavailable = true;
    }
    if (!choices.length && mode !== null) {
      const help = document.createElement("p");
      help.className = "hint";
      help.textContent = "No matching reference. You can choose a fixed literal.";
      source.append(help);
    }
    authorBindings.append(row);
    bindingControls.push({port, kind, select, mode, field});
  }
  authorSubmit.disabled = unavailable;
  if (unavailable) authorStatus.textContent = "At least one port requires a matching source in this formula.";
}

authorAtom.addEventListener("change", fillAuthorBindings);

function isPortMap(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value)
    && Object.values(value).every((kind) => typeof kind === "string");
}

async function authoring(action, fields = {}) {
  const source = formula.value;
  if (action !== "starter" && new Blob([source]).size > FORMULA_LIMIT) {
    authorProblem("Formula JSON exceeds 256 KiB.");
    return;
  }
  const body = JSON.stringify(action === "starter" ? {action, ...fields} : {action, formula: source, ...fields});
  if (new Blob([body]).size > REQUEST_LIMIT) {
    authorProblem("The authoring request exceeds 1 MiB.");
    return;
  }
  const previous = authorRequest;
  if (previous !== null) previous.abort();
  const current = new AbortController();
  authorRequest = current;
  authorBusy(true);
  authorProblem();
  authorStatus.textContent = action === "describe" ? "Discovering typed operations…"
    : action === "starter" ? "Checking the new formula…" : action === "map_output" ? "Checking the output mapping…" : "Checking the new step…";
  const matches = () => authorRequest === current && formula.value === source;
  try {
    const response = await fetch("/api/authoring", {
      method: "POST", headers: {"Content-Type": "application/json"}, body,
      credentials: "same-origin", redirect: "error", signal: current.signal,
    });
    const data = await response.json();
    if (!matches()) return;
    if (data?.error && typeof data.error.code === "string") {
      authorStatus.textContent = "";
      authorProblem(describeError(data.error));
      return;
    }
    if (!response.ok || data === null) throw new Error();
    if (action === "describe") {
      if (!Array.isArray(data.atoms) || !isPortMap(data.sources) ||
          !isPortMap(data.output_sources) || !isPortMap(data.outputs) ||
          !data.atoms.every((item) => item && typeof item.key === "string" &&
            typeof item.output === "string" && isPortMap(item.inputs))) throw new Error();
      authorModel = {source, atoms: data.atoms, sources: data.sources, outputSources: data.output_sources, outputs: data.outputs};
      addOption(authorAtom, "", "Select an exact version");
      for (const atom of authorModel.atoms) addOption(authorAtom, atom.key, atom.key + " → " + atom.output);
      authorForm.hidden = false;
      addOption(outputMapSource, "", "Select an input or terminal step");
      const choices = Object.entries(authorModel.outputSources).sort(([a], [b]) => a.localeCompare(b));
      for (const [ref, kind] of choices) addOption(outputMapSource, ref, ref + " (" + kind + ")");
      outputMapForm.hidden = false;
      outputMapAdd.disabled = choices.length === 0;
      authorStatus.textContent = "Choose an atom or map a new output.";
    } else {
      if (typeof data.formula !== "string" || data.formula === "" ||
          new Blob([data.formula]).size > FORMULA_LIMIT) throw new Error();
      cancelCurrent();
      resetSampleBuilder();
      clearReceiptInspection();
      setKirovMode(false);
      formula.value = data.formula;
      rememberVisualEdit(source);
      if (action === "starter") {
        loadSamplePorts(fields.inputs);
        el("starter-panel").open = false;
        resetStarter();
        cancelAuthoring("Formula created. Discover atoms to add a typed step.");
      } else if (action === "map_output") {
        cancelAuthoring("Output mapped. Discover output sources to add another mapping.");
      } else {
        cancelAuthoring("Step added. Discover atoms again to add another step.");
      }
      status.textContent = "Formula updated. Inspect or preview to refresh the formula map.";
    }
  } catch (error) {
    if (matches() && error.name !== "AbortError") {
      authorStatus.textContent = "";
      authorProblem("Could not read an authoring response from the local Studio server.");
    }
  } finally {
    if (authorRequest === current) {
      authorRequest = null;
      authorBusy(false);
    }
  }
}

authorDiscover.addEventListener("click", () => {
  cancelAuthoring();
  void authoring("describe");
});

outputMapDiscover.addEventListener("click", () => {
  cancelAuthoring();
  void authoring("describe");
});

outputMapForm.addEventListener("submit", (event) => {
  event.preventDefault();
  if (authorRequest !== null || authorModel?.source !== formula.value) return;
  const output = outputMapName.value;
  const source = outputMapSource.value;
  if (!STARTER_ID.test(output) || !Object.hasOwn(authorModel.outputSources, source)) {
    authorProblem("Enter a valid output name and choose a typed source.");
    return;
  }
  if (Object.hasOwn(authorModel.outputs, output)) {
    authorProblem("That output already exists. Choose a new name; nothing was overwritten.");
    return;
  }
  void authoring("map_output", {output, source});
});

authorForm.addEventListener("submit", (event) => {
  event.preventDefault();
  if (authorRequest !== null || authorModel?.source !== formula.value || !authorAtom.value || authorSubmit.disabled) return;
  const entries = [];
  for (const {port, kind, select, mode, field} of bindingControls) {
    if (mode?.value !== "literal") {
      if (select.value === "") return;
      entries.push([port, select.value]);
      continue;
    }
    let value;
    if (kind === "null") {
      value = "null";
    } else if (kind === "string") {
      value = JSON.stringify(field.value);
    } else {
      value = field.value;
      if ((kind === "int64" && !isSampleInt64(value)) ||
          (kind === "bool" && value !== "true" && value !== "false")) {
        authorProblem("Enter a valid " + kind + " literal for " + port + ". The formula was not changed.");
        field.focus();
        return;
      }
    }
    if (new Blob([value]).size > AUTHOR_LITERAL_LIMIT) {
      authorProblem("The literal for " + port + " exceeds 8 KiB of JSON. The formula was not changed.");
      field?.focus();
      return;
    }
    entries.push([port, {literal: value}]);
  }
  const bindings = Object.fromEntries(entries);
  const fields = {operation: authorAtom.value, step: authorStep.value, output: authorOutput.value, bindings};
  const timeout = authorTimeout.value;
  if (timeout !== "") {
    if (!/^[1-9][0-9]{0,4}$/.test(timeout) || timeout.trim() !== timeout ||
        (timeout.length === 5 && timeout > "30000")) {
      authorProblem("Enter a step timeout from 1 to 30000 milliseconds as a decimal integer without leading zeros.");
      authorTimeout.focus();
      return;
    }
    fields.timeout_ms = timeout;
  }
  void authoring("append", fields);
});

function refreshStarterRows() {
  const current = starterSource.value;
  starterSource.replaceChildren();
  addOption(starterSource, "", "Choose an input");
  for (const [index, row] of starterInputs.entries()) {
    const port = row.name.value;
    row.nameLabel.textContent = "Input " + (index + 1) + " name";
    row.kindLabel.textContent = "Input " + (index + 1) + " type";
    row.remove.setAttribute("aria-label", "Remove input " + (index + 1));
    row.remove.disabled = starterInputs.length === 1;
    if (STARTER_ID.test(port)) addOption(starterSource, row.id, port + " (" + row.kind.value + ")");
  }
  starterSource.value = current;
  if (!starterSource.value) starterSource.value = "";
  starterAdd.disabled = starterInputs.length >= STARTER_MAX_INPUTS;
}

function addStarterRow(focus = false) {
  if (starterInputs.length >= STARTER_MAX_INPUTS) return;
  const id = "starter-input-" + (++starterCount);
  const wrapper = document.createElement("div");
  wrapper.className = "starter-row";
  const nameField = document.createElement("div");
  nameField.className = "author-field";
  const nameLabel = document.createElement("label");
  nameLabel.htmlFor = id;
  const name = document.createElement("input");
  name.id = id;
  name.type = "text";
  name.required = true;
  name.maxLength = 64;
  name.autocomplete = "off";
  name.spellcheck = false;
  nameField.append(nameLabel, name);
  const kindField = document.createElement("div");
  kindField.className = "author-field";
  const kindLabel = document.createElement("label");
  kindLabel.htmlFor = id + "-kind";
  const kind = document.createElement("select");
  kind.id = kindLabel.htmlFor;
  for (const item of STARTER_KINDS) addOption(kind, item, item);
  kindField.append(kindLabel, kind);
  const remove = document.createElement("button");
  remove.type = "button";
  remove.textContent = "Remove";
  const row = {id, name, kind, nameLabel, kindLabel, remove};
  wrapper.append(nameField, kindField, remove);
  starterRows.append(wrapper);
  starterInputs.push(row);
  name.addEventListener("input", refreshStarterRows);
  kind.addEventListener("change", refreshStarterRows);
  remove.addEventListener("click", () => {
    if (starterInputs.length <= 1) return;
    starterInputs = starterInputs.filter((item) => item !== row);
    wrapper.remove();
    refreshStarterRows();
    starterAdd.focus();
  });
  refreshStarterRows();
  if (focus) name.focus();
}

function resetStarter() {
  starterForm.reset();
  starterRows.replaceChildren();
  starterInputs = [];
  addStarterRow();
}

starterAdd.addEventListener("click", () => addStarterRow(true));
starterForm.addEventListener("submit", (event) => {
  event.preventDefault();
  if (authorRequest !== null) return;
  const name = el("starter-name").value;
  const output = el("starter-output").value;
  const first = starterInputs.find((row) => row.id === starterSource.value);
  const ports = starterInputs.map((row) => [row.name.value, row.kind.value]);
  if (!STARTER_ID.test(name) || !STARTER_ID.test(output) || !first ||
      ports.some(([port]) => !STARTER_ID.test(port))) {
    authorProblem("Names must start with a letter and use at most 64 letters, digits, underscores, or hyphens.");
    return;
  }
  if (new Set(ports.map(([port]) => port)).size !== ports.length) {
    authorProblem("Input names must be unique.");
    return;
  }
  if (formula.value !== "" &&
      !window.confirm("Replace the current formula JSON with this new formula? The current formula will not be saved.")) {
    return;
  }
  void authoring("starter", {name, inputs: Object.fromEntries(ports), output, source: "inputs." + first.name.value});
});

const revisionLabButton = el("run-revision-lab");
revisionLabButton.addEventListener("click", async () => {
  const report = el("revision-lab-result");
  const status = el("revision-lab-status");
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), 8000);
  revisionLabButton.disabled = true;
  report.hidden = true;
  report.replaceChildren();
  status.textContent = "Lab проверяет обе формулы…";
  try {
    const result = await fetch("/api/lab-demo", {
      method: "POST", headers: {"Content-Type": "application/json"},
      body: JSON.stringify({example: "latest-record-revisions"}),
      credentials: "same-origin", redirect: "error", signal: controller.signal,
    });
    const reply = await result.json();
    const summary = reply?.report?.comparison;
    const counts = [summary?.cases, summary?.incumbent?.correct, summary?.candidate?.correct,
      summary?.improvements, summary?.regressions, reply?.report?.incumbent_counters?.native_calls,
      reply?.report?.candidate_counters?.native_calls];
    if (!result.ok || reply?.schema !== 1 || summary?.status !== "draft_comparison" ||
        counts.some((n) => !Number.isSafeInteger(n) || n < 0)) throw new Error();
    const [cases, arrival, latest, improved, regressed, arrivalCalls, latestCalls] = counts;
    for (const text of [
      "Последняя полученная строка: " + arrival + " из " + cases + " · вызовов атомов: " + arrivalCalls,
      "Самая свежая версия: " + latest + " из " + cases + " · вызовов атомов: " + latestCalls,
      "Исправлено: " + improved + " · новых ошибок: " + regressed,
    ]) {
      const row = document.createElement("li");
      row.textContent = text;
      report.append(row);
    }
    report.hidden = false;
    status.textContent = "Тесты завершены. Ни одна формула не применена к реестру.";
  } catch {
    status.textContent = "Не удалось получить результат Lab. Рабочий реестр не менялся.";
  } finally {
    window.clearTimeout(timeout);
    revisionLabButton.disabled = false;
  }
});

const schedulePreviewForm = el("schedule-preview-form");
const schedulePreviewStatus = el("schedule-preview-status");
const schedulePreviewResult = el("schedule-preview-result");
let schedulePreviewRequest = null;
const checkpointForm = checkpointEl("form");
const checkpointCaps = {steps:100000,bytes:1048576,retries:32,timeout_ms:30000,workers:128};
let checkpointHandoff = null;

function checkpointSourceName(source) {
  const head = source.replace(/^(?:[ \t\r\n]|#[^\n]*\n)*/,"");
  if (head.startsWith("{")) return "atomloom-checked-flow.json";
  if (/^loom(?:[ \t\r\n]|#[^\n]*\n)/.test(head)) return "atomloom-checked-flow.loom";
  return null;
}

function clearCheckpointHandoff() {
  checkpointHandoff = null;
  checkpointEl("handoff").hidden = true;
  checkpointEl("handoff-guide").open = false;
  checkpointEl("handoff-plan").textContent = "";
  checkpointEl("handoff-limits").textContent = "";
  checkpointEl("handoff-source").disabled = true;
  checkpointEl("handoff-inputs").disabled = true;
}

function checkpointHandoffCurrent(ready) {
  return !!ready && checkpointHandoff === ready && !checkpointPreflightRequest &&
    !checkpointEl("handoff").hidden && checkpointEl().open && location.hash === "#compose" &&
    !kirovMode && !localDocumentStaged && ready.source === formula.value && ready.raw === inputs.value &&
    ready.pin === checkpointEl("pin").value &&
    Object.entries(ready.limits).every(([key,value]) => checkpointEl(key).value === String(value));
}

function showCheckpointHandoff(source,raw,pin,limits) {
  const filename = checkpointSourceName(source);
  if (!filename) return;
  checkpointHandoff = {source,raw,pin,limits,filename};
  checkpointEl("handoff-plan").textContent = "SHA-256 проверенного плана: " + pin;
  checkpointEl("handoff-limits").textContent = "Лимиты: шаги " + limits.steps +
    ", байты " + limits.bytes + ", повторы " + limits.retries +
    ", тайм-аут " + limits.timeout_ms + " мс, ветви " + limits.workers + ".";
  checkpointEl("handoff-source").disabled = false;
  checkpointEl("handoff-inputs").disabled = false;
  checkpointEl("handoff").hidden = false;
}

checkpointEl("handoff-source").addEventListener("click",() => {
  const ready = checkpointHandoff;
  if (checkpointHandoffCurrent(ready)) downloadBinaryPreview(ready.source,"application/octet-stream",ready.filename);
});
checkpointEl("handoff-inputs").addEventListener("click",() => {
  const ready = checkpointHandoff;
  if (checkpointHandoffCurrent(ready)) downloadBinaryPreview(ready.raw,"application/octet-stream","atomloom-checked-input.json");
});

function clearCheckpointPreflight(message = "") {
  clearCheckpointHandoff();
  checkpointPreflightRequest?.abort();
  checkpointPreflightRequest = null;
  checkpointEl("check").disabled = false;
  checkpointEl("status").textContent = message;
}
for (const key of ["pin",...Object.keys(checkpointCaps)]) {
  checkpointEl(key).addEventListener("input", () => clearCheckpointPreflight());
}
checkpointEl().addEventListener("toggle", () => {
  if (!checkpointEl().open) clearCheckpointPreflight();
});
window.addEventListener("hashchange", () => clearCheckpointPreflight());
checkpointForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (checkpointPreflightRequest || location.hash !== "#compose" || !checkpointEl().open) return;
  clearCheckpointPreflight();
  const raw = inputs.value, source = formula.value, pin = checkpointEl("pin").value;
  const status = checkpointEl("status");
  if (kirovMode || localDocumentStaged || !isReceiptPin(pin) || !raw ||
      !source.isWellFormed() || !raw.isWellFormed() || new Blob([raw]).size > 256*1024) {
    status.textContent = "Нужны чистая формула, обычный учебный JSON до 256 КиБ и SHA-256 проверенного плана.";
    return;
  }
  const fields = Object.entries(checkpointCaps).map(([name,cap]) => [name,checkpointEl(name).value,cap]);
  if (fields.some(([,value,cap]) => !/^[1-9][0-9]{0,6}$/.test(value) || Number(value) > cap)) {
    status.textContent = "Проверьте пределы каждого лимита.";
    return;
  }
  const limits = Object.fromEntries(fields.map(([name,value])=>[name,Number(value)]));
  const body = JSON.stringify({action:"check_pure_checkpoint_start",formula:source,inputs:raw,expected_plan:pin,limits});
  if (new Blob([body]).size > REQUEST_LIMIT) {
    status.textContent = "Формула и учебный JSON превышают размер запроса.";
    return;
  }
  const request = new AbortController();
  checkpointPreflightRequest = request;
  checkpointEl("check").disabled = true;
  status.textContent = "Проверяем запуск в памяти…";
  const active = () => checkpointPreflightRequest === request && !request.signal.aborted && checkpointEl().open &&
    location.hash === "#compose" && !kirovMode && !localDocumentStaged && source === formula.value &&
    raw === inputs.value && pin === checkpointEl("pin").value &&
    fields.every(([name,value]) => checkpointEl(name).value === value);
  const timer = setTimeout(() => {
    if (checkpointPreflightRequest === request) clearCheckpointPreflight("Проверка не завершилась вовремя.");
  }, PREVIEW_WAIT_MS);
  try {
    const reply = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",body,signal:request.signal});
    if (!active()) return;
    if (!reply.ok) {
      status.textContent = "Не удалось подтвердить запуск в памяти. Проверьте план, типы, чистоту формулы и лимиты.";
      return;
    }
    const data = await reply.json();
    if (!active()) return;
    if (!galleryFields(data,"limits,plan_sha256,total_steps") || data.plan_sha256 !== pin ||
        !Number.isSafeInteger(data.total_steps) || data.total_steps < 0 || data.total_steps > 128 ||
        !galleryFields(data.limits,Object.keys(limits).sort().join(",")) ||
        !fields.every(([key])=>data.limits[key]===limits[key])) throw new Error();
    status.textContent = "Проверка в памяти пройдена. Шагов верхнего уровня: " + data.total_steps +
      ". Формула не запущена; завершение в этих лимитах и сохранение при сбое не проверялись.";
    showCheckpointHandoff(source,raw,pin,limits);
  } catch {
    if (active()) status.textContent = "Не удалось подтвердить результат локальной проверки.";
  } finally {
    clearTimeout(timer);
    if (checkpointPreflightRequest === request) {
      checkpointPreflightRequest = null;
      checkpointEl("check").disabled = false;
    }
  }
});

function clearSchedulePreview() {
  schedulePreviewRequest?.abort();
  schedulePreviewRequest = null;
  schedulePreviewResult.hidden = true;
  schedulePreviewResult.textContent = "";
  schedulePreviewStatus.textContent = "";
}
schedulePreviewForm.addEventListener("input", clearSchedulePreview);
schedulePreviewForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  clearSchedulePreview();
  const fields = ["next_due", "as_of", "period", "max_slots", "policy"];
  const input = Object.fromEntries(fields.map((name) => [name, el("schedule-" + name).value]));
  if (!fields.slice(0, 4).every((name) => isSampleInt64(input[name]))) {
    schedulePreviewStatus.textContent = "Введите точные десятичные целые числа int64.";
    return;
  }
  const active = new AbortController();
  schedulePreviewRequest = active;
  const timeout = window.setTimeout(() => active.abort(), 5000);
  try {
    const reply = await fetch("/api/schedule-preview", {
      method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(input),
      credentials: "same-origin", redirect: "error", signal: active.signal,
    });
    const report = await reply.json();
    if (schedulePreviewRequest !== active) return;
    if (!reply.ok) {
      schedulePreviewStatus.textContent = "Не удалось рассчитать: " + describeError(report?.error ?? {});
      return;
    }
    if (!Array.isArray(report?.due) || report.due.length > 4096 ||
        ![...report.due, report.skipped, report.next_due, report.remaining]
          .every((value) => typeof value === "string" && isSampleInt64(value))) throw new Error();
    schedulePreviewResult.textContent = [
      "Слоты к обработке: " + (report.due.join(", ") || "нет"),
      "Пропущено: " + report.skipped, "Следующий слот: " + report.next_due, "Осталось: " + report.remaining,
    ].join("\n");
    schedulePreviewResult.hidden = false;
    schedulePreviewStatus.textContent = "Расчёт готов. Ничего не запущено.";
  } catch {
    if (schedulePreviewRequest === active) schedulePreviewStatus.textContent = "Не удалось получить расчёт.";
  } finally {
    window.clearTimeout(timeout);
    if (schedulePreviewRequest === active) schedulePreviewRequest = null;
  }
});

function appAdmissionReceiptMetadata(raw) {
  if (typeof raw !== "string" || !raw.length || raw.length > 4096) throw new Error();
  const row = JSON.parse(raw);
  const statusLabels = new Map([
    ["both_admitted","Приняли обе версии"],["baseline_only","Приняла только базовая версия"],
    ["candidate_only","Приняла только сравниваемая версия"],["neither_admitted","Обе версии отклонили"]
  ]);
  const pins = ["baseline_lock_sha256","candidate_lock_sha256","baseline_plan_sha256","candidate_plan_sha256","suite_sha256"];
  if (!galleryFields(row,"baseline_lock_sha256,baseline_only,baseline_plan_sha256,both_admitted,candidate_lock_sha256,candidate_only,candidate_plan_sha256,cases,method,neither_admitted,outcomes,path,schema,status,suite_sha256") ||
      row.schema !== 1 || row.status !== "compared_admission" || row.method !== "POST" ||
      typeof row.path !== "string" || row.path.length > 200 ||
      !/^\/(?:[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*)?(?![\s\S])/.test(row.path) ||
      !pins.every(key => isReceiptPin(row[key])) || !Number.isSafeInteger(row.cases) ||
      row.cases < 1 || row.cases > 32 || !Array.isArray(row.outcomes) || row.outcomes.length !== row.cases) throw new Error();
  const counts = new Map([...statusLabels.keys()].map(key=>[key,0]));
  const outcomes = row.outcomes.map((item,i) => {
    if (!galleryFields(item,"index,status") || item.index !== i+1 || !counts.has(item.status)) throw new Error();
    counts.set(item.status,counts.get(item.status)+1);
    return {index:item.index,status:item.status};
  });
  for (const [key,count] of counts) if (row[key] !== count) throw new Error();
  // Canonical Go struct order plus final LF reject alternate lexemes,
  // duplicate fields and non-stock wrappers. No route or pins are returned.
  const canonical = {schema:row.schema,status:row.status,method:row.method,path:row.path,
    ...Object.fromEntries(pins.map(key=>[key,row[key]])),cases:row.cases,...Object.fromEntries(counts),outcomes};
  if (JSON.stringify(canonical)+"\n" !== raw) throw new Error();
  return {
    totals:[...counts].map(([key,count])=>[statusLabels.get(key),String(count)]),
    outcomes:outcomes.map(item=>statusLabels.get(item.status))
  };
}

(() => {
  const node = suffix => el("app-admission-"+suffix);
  const panel = node("viewer"), form = node("form"), file = node("file"), pin = node("pin");
  const status = node("status"), result = node("result"), totals = node("totals"), outcomes = node("outcomes");
  const tools = el("compose-tools");
  let pending = null;
  function clear() {
    pending = null;
    result.hidden = true;
    totals.replaceChildren();
    outcomes.replaceChildren();
    status.textContent = "Отчёт ещё не открыт.";
    form.removeAttribute("aria-busy");
  }
  file.addEventListener("change",clear);
  pin.addEventListener("input",clear);
  for (const disclosure of [panel,tools]) {
    disclosure.addEventListener("toggle",event => { if (event.newState === "closed" || !disclosure.open) clear(); });
  }
  window.addEventListener("hashchange",event => {
    if (new URL(event.newURL).hash !== "#compose") {
      clear();
      form.reset();
    }
  });
  form.addEventListener("submit",async event => {
    event.preventDefault();
    if (pending || location.hash !== "#compose" || !panel.open || !tools.open) return;
    clear();
    const selected = file.files[0], expected = pin.value;
    if (!selected || !selected.size || selected.size > 4096 || !isReceiptPin(expected)) {
      status.textContent = "Выберите JSON до 4 КиБ и введите независимый SHA-256.";
      return;
    }
    const ticket = {};
    pending = ticket;
    form.setAttribute("aria-busy","true");
    status.textContent = "Читаем отчёт в этой вкладке…";
    const current = () => pending === ticket && location.hash === "#compose" && panel.open && tools.open &&
      file.files[0] === selected && pin.value === expected;
    try {
      const raw = await exactReplayUTF8(selected,4096);
      if (!current()) return;
      const digest = await hubReviewDigest(new TextEncoder().encode(raw));
      if (!current()) return;
      if (digest !== expected) {
        status.textContent = "SHA-256 не совпал. Отчёт не открыт.";
        return;
      }
      const report = appAdmissionReceiptMetadata(raw);
      for (const [label,count] of report.totals) {
        const dt = document.createElement("dt"), dd = document.createElement("dd");
        dt.textContent = label;
        dd.textContent = count;
        totals.append(dt,dd);
      }
      for (const label of report.outcomes) {
        const li = document.createElement("li");
        li.textContent = label;
        outcomes.append(li);
      }
      result.hidden = false;
      status.textContent = "Показаны исходы только для проверок из файла. Studio не проверяла происхождение отчёта и не запускала API.";
    } catch {
      if (current()) status.textContent = "Отчёт не открыт. Нужен исходный JSON команды compare-app-request-admission.";
    } finally {
      if (pending === ticket) {
        pending = null;
        form.removeAttribute("aria-busy");
      }
    }
  });
})();

function workerJobReceiptMetadata(raw) {
  const data = JSON.parse(raw);
  if (!data || typeof data !== "object") throw new Error();
  const {status,attempt,max_attempts,code,timing,deadline} = data;
  const timed = status === "running" || status === "retrying";
  if (!["queued","running","retrying","succeeded","rejected","canceled"].includes(status) ||
      !Number.isSafeInteger(attempt) || !Number.isSafeInteger(max_attempts) ||
      attempt < 0 || max_attempts < 1 || max_attempts > 16 || attempt > max_attempts ||
      (status === "queued" && attempt !== 0) ||
      ((timed || status === "succeeded") && attempt === 0) ||
      (status === "retrying" && attempt === max_attempts)) throw new Error();
  const closed = {status,attempt,max_attempts};
  if (status === "retrying" || status === "rejected") {
    const codes = status === "retrying" ? ["temporary","source_unavailable"] :
      ["invalid_input","invalid_version","policy_denied","limit","canceled","source_unavailable",
        "unknown_outcome","temporary","owner_required","conflict","failed"];
    if (!codes.includes(code)) throw new Error();
    closed.code = code;
  }
  if (timed) {
    if (timing !== undefined) {
      if (!(status === "running" ? ["lease_active","lease_expired"] : ["retry_waiting","retry_due"]).includes(timing))
        throw new Error();
      closed.timing = timing;
    }
    const t = typeof deadline === "string" &&
      /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d{0,8}[1-9])?Z$/.exec(deadline);
    if (!t || t[0] !== deadline || deadline === "0001-01-01T00:00:00Z") throw new Error();
    const [year,month,day,hour,minute,second] = t.slice(1).map(Number);
    const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
    const days = [31,leap ? 29 : 28,31,30,31,30,31,31,30,31,30,31];
    if (year < 1 || month < 1 || month > 12 || day < 1 || day > days[month-1] ||
        hour > 23 || minute > 59 || second > 59) throw new Error();
    closed.deadline = deadline;
  }
  // Exact compact stock field order and final LF reject duplicates and extras.
  if (JSON.stringify(closed) + "\n" !== raw) throw new Error();
  return closed;
}

(() => {
  const node = name => el("worker-receipt-" + name);
  const panel = node("viewer"), form = node("form"), fileInput = node("file"), pinInput = node("pin");
  const statusNode = node("status"), values = node("values");
  let reading;
  function clear() {
    reading = null;
    values.hidden = true;
    values.replaceChildren();
    statusNode.textContent = "Отчёт ещё не открыт.";
    form.removeAttribute("aria-busy");
  }
  fileInput.addEventListener("change",clear);
  pinInput.addEventListener("input",clear);
  panel.addEventListener("toggle", () => { if (!panel.open) clear(); });
  window.addEventListener("hashchange", event => {
    if (new URL(event.newURL).hash !== "#compose") {
      clear();
      form.reset();
    }
  });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (location.hash !== "#compose" || !panel.open || reading) return;
    clear();
    const file = fileInput.files[0], pin = pinInput.value;
    if (!file || !file.size || file.size > 4096 || (pin && !isReceiptPin(pin))) {
      statusNode.textContent = "Выберите отчёт до 4 КиБ. Если указан SHA-256, он должен быть полным.";
      return;
    }
    const ticket = {};
    reading = ticket;
    form.setAttribute("aria-busy","true");
    statusNode.textContent = "Читаем отчёт в этой вкладке…";
    const current = () => reading === ticket && location.hash === "#compose" && panel.open &&
      fileInput.files[0] === file && pinInput.value === pin;
    try {
      const raw = await exactReplayUTF8(file,4096);
      if (!current()) return;
      if (pin) {
        const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(raw)));
        if (!current()) return;
        if (Array.from(digest,n=>n.toString(16).padStart(2,"0")).join("") !== pin) {
          statusNode.textContent = "SHA-256 не совпал. Отчёт не открыт.";
          return;
        }
      }
      const row = workerJobReceiptMetadata(raw);
      const states = {queued:"В очереди",running:"Отмечено как выполняющееся",retrying:"Ожидает повтора",
        succeeded:"Завершено успешно",rejected:"Отклонено",canceled:"Отменено"};
      const timing = {lease_active:"Срок захвата не истёк",lease_expired:"Срок захвата истёк",
        retry_waiting:"Срок повтора ещё не наступил",retry_due:"Срок повтора наступил"};
      const facts = [["Записанное состояние",states[row.status]],["Попыток начато",String(row.attempt)],
        ["Максимум попыток",String(row.max_attempts)]];
      if (row.deadline) facts.push(["Срок по отчёту (UTC)",row.deadline]);
      if (row.timing) facts.push(["На момент расчёта команды",timing[row.timing]]);
      if (row.code) facts.push(["Код из отчёта",row.code]);
      for (const [name,value] of facts) {
        const dt = document.createElement("dt"), dd = document.createElement("dd");
        dt.textContent = name;
        dd.textContent = value;
        values.append(dt,dd);
      }
      values.hidden = false;
      statusNode.textContent = pin ?
        "SHA-256 совпал. Происхождение и свежесть отчёта не проверены." :
        "Отчёт открыт. Происхождение и свежесть не проверены.";
    } catch {
      if (current()) statusNode.textContent = "Отчёт не открыт. Нужен исходный JSON команды queue-job-status.";
    } finally {
      if (reading === ticket) {
        reading = null;
        form.removeAttribute("aria-busy");
      }
    }
  });
})();

const watchView = (name) => el("watch-report-" + name);
const watchReportPanel = watchView("viewer"), watchReportForm = watchView("form");
const watchReportFile = watchView("file"), watchReportPin = watchView("pin"), watchReportOpen = watchView("open");
const watchReportStatus = watchView("status"), watchReportResult = watchView("result"), watchReportValues = watchView("values");
let watchReportRead = null;

function watchReportMetadata(raw) {
  // Match the compact CLI schema in its exact field order. Do not parse
  // numbers through Number; no duplicates, extra fields, or arbitrary prose.
  const int = "(0|[1-9][0-9]{0,18})";
  const names = ["as_of","ticks","succeeded","failed","last_slot","next_due","eligible_slot","coalesced","last_outcome"];
  const pattern = names.map((key) => ',"' + key + '":' +
    (key === "eligible_slot" ? "(null|0|[1-9][0-9]{0,18})" :
      key === "last_outcome" ? '"(succeeded|failed)"' : int)).join("");
  const exact = raw.replace(/^[\t\r\n ]+|[\t\r\n ]+$/g,"");
  const match = new RegExp('^\\{"schema":1' + pattern + '\\}$').exec(exact);
  if (match?.[0] !== exact) throw new Error();
  const [asOf,ticks,good,failed,last,due,eligible,coalesced,outcome] = match.slice(1).map((value,i) =>
    i === 8 ? value : value === "null" ? null : BigInt(value));
  const int64 = 9223372036854775807n, maxUTC = 253402300799n;
  const period = due-last;
  if ([asOf,ticks,good,failed,last,due,eligible,coalesced].some(n => n !== null && n > int64) ||
      asOf > maxUTC || last > maxUTC || ticks < 1n || ticks !== good+failed ||
      period < 1n || period > 2592000n || (outcome === "failed" ? failed : good) < 1n) throw new Error();
  if (due > asOf) {
    if (eligible !== null || coalesced !== 0n) throw new Error();
  } else {
    const missed = (asOf-due)/period;
    if (eligible !== due+missed*period || coalesced !== missed) throw new Error();
  }
  return {asOf,ticks,good,failed,last,due,eligible,coalesced,outcome};
}
function clearWatchReport() {
  watchReportRead = null;
  watchReportOpen.disabled = false;
  watchReportForm.removeAttribute("aria-busy");
  watchReportValues.replaceChildren();
  watchReportResult.hidden = true;
  watchReportStatus.textContent = "";
}
watchReportFile.addEventListener("change",clearWatchReport);
watchReportPin.addEventListener("input",clearWatchReport);
watchReportPanel.addEventListener("toggle", () => { if (!watchReportPanel.open) clearWatchReport(); });
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#compose") {
    clearWatchReport();
    watchReportForm.reset();
  }
});
watchReportForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (location.hash !== "#compose" || !watchReportPanel.open || watchReportRead) return;
  clearWatchReport();
  const file = watchReportFile.files[0], pin = watchReportPin.value;
  if (!file || !file.size || file.size > 4096 || (pin && !isReceiptPin(pin))) {
    watchReportStatus.textContent = "Нужен непустой отчёт до 4 КиБ и, если указан, полный SHA-256.";
    return;
  }
  const generation = {};
  watchReportRead = generation;
  watchReportOpen.disabled = true;
  watchReportForm.setAttribute("aria-busy","true");
  watchReportStatus.textContent = "Открываем локальный отчёт…";
  const current = () => watchReportRead === generation && location.hash === "#compose" && watchReportPanel.open &&
    watchReportFile.files[0] === file && watchReportPin.value === pin;
  try {
    const raw = await exactReplayUTF8(file,4096);
    if (!current()) return;
    if (pin) {
      const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256",new TextEncoder().encode(raw)));
      if (!current()) return;
      if (Array.from(bytes, b => b.toString(16).padStart(2,"0")).join("") !== pin) {
        watchReportStatus.textContent = "SHA-256 не совпал. Отчёт не открыт.";
        return;
      }
    }
    const data = watchReportMetadata(raw);
    const facts = [
      ["Момент расчёта (Unix-секунды UTC)",data.asOf.toString()],
      ["Следующий необработанный слот",data.due.toString()],
      ["Срок наступил?",data.eligible === null ? "К указанному моменту срок не наступил." :
        "Слот " + data.eligible.toString() + " уже наступил. Это не подтверждение запуска."],
      ["Более ранних просроченных слотов, которые пропустила бы политика",data.coalesced.toString()],
      ["Последний записанный слот",data.last.toString()],
      ["Итог последнего записанного слота",data.outcome === "failed" ? "Сбой. Для этого слота результата нет." :
        "Успех. Сам отчёт не подтверждает, что формула объявляет выход результата."],
      ["Всего записанных попыток",data.ticks.toString()],
      ["Из них успешных",data.good.toString()],
      ["Из них со сбоем (за всё время)",data.failed.toString()],
    ];
    if (data.asOf < data.last) facts.push(["Отсчёт до последней записи","Это не состояние на дату в прошлом: показана последняя запись из отчёта."]);
    for (const [label,value] of facts) {
      const dt = document.createElement("dt"), dd = document.createElement("dd");
      dt.textContent = label;
      dd.textContent = value;
      watchReportValues.append(dt,dd);
    }
    watchReportResult.hidden = false;
    watchReportStatus.textContent = pin ? "SHA-256 совпал: байты совпадают, происхождение и свежесть не проверены." :
      "Происхождение и свежесть отчёта не проверены.";
  } catch {
    if (current()) watchReportStatus.textContent = "Не удалось открыть отчёт. Нужен исходный JSON команды watch --inspect-report.";
  } finally {
    if (watchReportRead === generation) {
      watchReportRead = null;
      watchReportOpen.disabled = false;
      watchReportForm.removeAttribute("aria-busy");
    }
  }
});

const labReplayForm = el("lab-replay-form");
const labReplayStatus = el("lab-replay-status");
const labReplayEvidence = el("lab-replay-evidence");
const labReplayRun = el("lab-replay-run");
const labReplayContract = el("lab-replay-contract");
const labReplayCases = el("lab-replay-cases");
const labReplayPlan = el("lab-replay-plan");
const labReplayPin = el("lab-replay-pin");
const labReplayStockLoad = el("lab-replay-stock-load");
const labReplayStockRun = el("lab-replay-stock-run");
const labReplayStockReady = el("lab-replay-stock-ready");
let labReplayActive = null, labReplayVisibleSource = null;
let labReplayStockLoading = null, labReplayStock = null;

function clearLabReplay(message) {
  labReplayActive?.controller.abort();
  labReplayActive = null;
  labReplayVisibleSource = null;
  labReplayRun.disabled = false;
  labReplayStockRun.disabled = false;
  labReplayEvidence.replaceChildren();
  labReplayEvidence.hidden = true;
  labReplayStatus.textContent = message;
}

function syncLabReplaySource() {
  const stockSource = labReplayStock?.formula ?? labReplayStockLoading?.source;
  if (stockSource !== undefined && (formula.value !== stockSource || kirovMode)) {
    clearLabReplayStock("Формула изменилась. Учебный набор больше не выбран.");
    return;
  }
  const prior = labReplayActive?.source ?? labReplayVisibleSource;
  if (prior !== null && (formula.value !== prior || kirovMode)) {
    clearLabReplay("Формула изменилась. Запустите набор заново.");
  }
}

for (const field of [labReplayContract,labReplayCases,labReplayPlan,labReplayPin]) {
  field.addEventListener("input", () => clearLabReplay("Поля изменились. Запустите набор заново."));
  field.addEventListener("change", () => clearLabReplay("Поля изменились. Запустите набор заново."));
}

function clearLabReplayStock(message) {
  labReplayStockLoading?.controller.abort();
  labReplayStockLoading = null;
  labReplayStock = null;
  labReplayStockReady.hidden = true;
  labReplayStockLoad.disabled = false;
  el("lab-replay-stock-plan").textContent = "";
  el("lab-replay-stock-pin").textContent = "";
  clearLabReplay(message);
}

labReplayStockLoad.addEventListener("click", async () => {
  if (labReplayStockLoading || labReplayActive || kirovMode) return;
  const source = formula.value;
  if (source.trim() && (!labReplayStock || labReplayStock.formula !== source) &&
      !window.confirm("Заменить формулу в редакторе учебной? Пример входов и поля ручной проверки останутся без изменений.")) return;
  clearLabReplayStock("");
  const controller = new AbortController(), active = {controller,source};
  labReplayStockLoading = active;
  labReplayStockLoad.disabled = true;
  labReplayStatus.textContent = "Открываем встроенный учебный набор без запуска…";
  const timeout = window.setTimeout(() => controller.abort(),8000);
  try {
    const response = await fetch("/api/authoring",{method:"POST",
      headers:{"Content-Type":"application/json"},body:JSON.stringify({action:"lab_replay_stock"}),
      credentials:"same-origin",redirect:"error",signal:controller.signal});
    const data = await response.json();
    if (labReplayStockLoading !== active || formula.value !== source || kirovMode) return;
    if (!response.ok || !data || Object.keys(data).sort().join(",") !== "cases,contract,expected_cases,expected_plan,formula,schema" ||
        data.schema !== 1 || !/^[0-9a-f]{64}$/.test(data.expected_plan ?? "") || !/^[0-9a-f]{64}$/.test(data.expected_cases ?? "") ||
        ![data.formula,data.cases,data.contract].every(x => typeof x === "string" && x.length) ||
        new Blob([data.formula,data.cases,data.contract]).size > 4096) throw new Error();
    labReplayStockLoading = null;
    formula.value = data.formula;
    formula.dispatchEvent(new Event("input",{bubbles:true}));
    if (formula.value !== data.formula) throw new Error();
    labReplayStock = data;
    el("lab-replay-stock-plan").textContent = data.expected_plan;
    el("lab-replay-stock-pin").textContent = data.expected_cases;
    labReplayStockReady.hidden = false;
    labReplayStatus.textContent = "Учебный набор подставлен. Запуска ещё не было.";
  } catch {
    if (labReplayStockLoading === active) labReplayStatus.textContent = "Не удалось открыть точный учебный набор.";
  } finally {
    window.clearTimeout(timeout);
    if (labReplayStockLoading === active) labReplayStockLoading = null;
    if (!labReplayStockLoading) labReplayStockLoad.disabled = false;
  }
});

async function exactReplayUTF8(file, cap) {
  if (!file || !file.size || file.size > cap) throw new Error();
  const bytes = new Uint8Array(await file.arrayBuffer());
  if (bytes.length !== file.size) throw new Error();
  // Keep BOM, CRLF and every Unicode byte as supplied; do not parse the file.
  const text = new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(bytes);
  const encoded = new TextEncoder().encode(text);
  if (encoded.length !== bytes.length || encoded.some((byte,index) => byte !== bytes[index])) throw new Error();
  return text;
}

function hubReviewKey(s) {
  if (typeof s !== "string" || s.length > 158) return false;
  const [name,version,more] = s.split("@");
  return more === undefined && name.length <= 128 && name.split(".").every(part => STARTER_ID.test(part)) &&
    typeof version === "string" && /^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$/.test(version);
}

const HUB_DIFF_FLAGS = ["target_id_changed","target_manifest_changed","target_requires_changed"];
const HUB_DIFF_REASONS = {
  added:"Добавлено", removed:"Удалено",
  inputs_changed:"Изменились входы", outputs_changed:"Изменились выходы", plan_changed:"Изменился план",
  manifest_changed:"Изменились байты манифеста", requires_changed:"Изменились прямые зависимости"
};

function hubCompareReceipt(text,data) {
  const check = ok => { if (!ok) throw new Error(); };
  const flags = Object.fromEntries(HUB_DIFF_FLAGS.map(key => [key,data[key]]));
  check(data.schema === 1 && isReceiptPin(data.baseline_sha256) && isReceiptPin(data.candidate_sha256) &&
    Object.values(flags).every(v => typeof v === "boolean"));
  const rows = (list,limit,allowed) => {
    check(Array.isArray(list) && list.length <= limit);
    return list.map((row,i) => {
      check(row && hubReviewKey(row.key) && (!i || list[i-1].key < row.key) &&
        Array.isArray(row.reasons) && row.reasons.length > 0 && row.reasons.length <= allowed.length);
      check((row.reasons.length === 1 && ["added","removed"].includes(row.reasons[0])) ||
        row.reasons.every((reason,j) => allowed.includes(reason) &&
          (!j || allowed.indexOf(row.reasons[j-1]) < allowed.indexOf(reason))));
      return {key:row.key,reasons:row.reasons};
    });
  };
  const result = {schema:1,baseline_sha256:data.baseline_sha256,candidate_sha256:data.candidate_sha256,...flags,
    operations:rows(data.operations,512,["inputs_changed","outputs_changed","plan_changed"]),
    dependencies:rows(data.dependencies,62,["manifest_changed","requires_changed"])};
  // The CLI writes one compact JSON object followed by LF.
  check(JSON.stringify(result) + "\n" === text);
  return result;
}

const HUB_CASE_OUTCOMES = {correct:"Совпал с ожиданием",wrong:"Не совпал с ожиданием",rejected:"Операция отклонила вход"};

function hubOperationRegressionReceipt(text,data) {
  const check = ok => { if (!ok) throw new Error(); };
  check(data?.schema === 1 && hubReviewKey(data.operation) && isReceiptPin(data.baseline_plan_sha256) &&
    isReceiptPin(data.candidate_plan_sha256) && isReceiptPin(data.cases_sha256) &&
    Array.isArray(data.cases) && data.cases.length >= 1 && data.cases.length <= 64);
  let regressions = 0, improvements = 0;
  const cases = data.cases.map((row,i) => {
    check(row && row.case_index === i && typeof row.baseline === "string" && typeof row.candidate === "string" &&
      Object.hasOwn(HUB_CASE_OUTCOMES,row.baseline) && Object.hasOwn(HUB_CASE_OUTCOMES,row.candidate));
    if (row.baseline === "correct" && row.candidate !== "correct") regressions++;
    if (row.baseline !== "correct" && row.candidate === "correct") improvements++;
    return {case_index:i,baseline:row.baseline,candidate:row.candidate};
  });
  const closed = {schema:1,operation:data.operation,baseline_plan_sha256:data.baseline_plan_sha256,
    candidate_plan_sha256:data.candidate_plan_sha256,cases_sha256:data.cases_sha256,regressions,improvements,cases};
  check(JSON.stringify(closed) + "\n" === text);
  return closed;
}

// Decode only the exact compact CLI wire format (apart from outer JSON
// whitespace). Rebuilding closed, ordered records before comparing also
// rejects duplicate keys, alternate lexemes and unknown members.
function hubReviewReceipt(text) {
  const raw = text.replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "");
  const data = JSON.parse(raw);
  const check = (ok) => { if (!ok) throw new Error(); };
  check(data && data.schema === 1 && Array.isArray(data.dependencies) && data.dependencies.length <= 31 &&
    Array.isArray(data.operations) && data.operations.length > 0 && data.operations.length <= 256);
  const t = data.target, byID = new Map(), digests = new Set();
  function pack(id,sha,requires) {
    check(hubReviewKey(id) && isReceiptPin(sha) && !byID.has(id) && !digests.has(sha) && Array.isArray(requires) &&
      requires.length <= 31 && requires.every((v,i) => byID.has(v) && (!i || requires[i-1] < v)));
    byID.set(id,requires);
    digests.add(sha);
  }
  const dependencies = data.dependencies.map(row => {
    check(row);
    pack(row.pack,row.manifest_sha256,row.requires);
    return {pack:row.pack,manifest_sha256:row.manifest_sha256,requires:row.requires};
  });
  check(t);
  pack(t.id,t.sha256,t.requires);
  const target = {id:t.id,sha256:t.sha256,requires:t.requires};
  const visited = new Set(), stack = [target.id];
  while (stack.length) {
    const id = stack.pop();
    if (visited.has(id)) continue;
    visited.add(id);
    stack.push(...byID.get(id));
  }
  check(visited.size === byID.size);
  // Match the native producer's lexically smallest ready pack at each step.
  // Closed reachability makes the target the final pack.
  const readyOrder = [...byID.keys()].sort(), emitted = new Set();
  for (const id of [...dependencies.map(row => row.pack),target.id]) {
    const next = readyOrder.find(key => !emitted.has(key) &&
      byID.get(key).every(dep => emitted.has(dep)));
    check(id === next);
    emitted.add(id);
  }
  const namespace = target.id.split("@")[0]+".";
  function ports(p) {
    check(p && typeof p === "object" && !Array.isArray(p));
    const names = Object.keys(p).sort();
    check(names.length <= 128 && names.every(name => STARTER_ID.test(name) && STARTER_KINDS.includes(p[name])));
    return Object.fromEntries(names.map(name => [name,p[name]]));
  }
  const operations = data.operations.map((row,i) => {
    check(row && hubReviewKey(row.key) && row.key.startsWith(namespace) && isReceiptPin(row.plan_sha256) &&
      (!i || data.operations[i-1]?.key < row.key));
    return {key:row.key,plan_sha256:row.plan_sha256,inputs:ports(row.inputs),outputs:ports(row.outputs)};
  });
  check(JSON.stringify({schema:1,target,dependencies,operations}) === raw);
  return {target,dependencies,operations};
}

const hubReviewEl = (name) => el("hub-review-" + name);
const hubReviewPanel = hubReviewEl("viewer"), hubReviewForm = hubReviewEl("form");
const hubReviewFile = hubReviewEl("file"), hubReviewPin = hubReviewEl("pin"), hubReviewPack = hubReviewEl("pack");
const hubReviewOpen = hubReviewEl("open"), hubReviewStatus = hubReviewEl("status"), hubReviewResult = hubReviewEl("result");
const hubReviewTarget = hubReviewEl("target"), hubReviewDeps = hubReviewEl("deps");
const hubReviewOperation = hubReviewEl("operation"), hubReviewPorts = hubReviewEl("ports");
const hubCompareResult = hubReviewEl("comparison"), hubCompareFacts = hubReviewEl("compare-facts");
const hubCompareSelectors = [
  ["operations",hubReviewEl("compare-op"),hubReviewEl("compare-op-reasons")],
  ["dependencies",hubReviewEl("compare-dep"),hubReviewEl("compare-dep-reasons")]
];
let hubCompareData = null;
for (const [kind,select,result] of hubCompareSelectors) select.addEventListener("change", () => {
  result.replaceChildren();
  const row = hubCompareData?.[kind].find(item => item.key === select.value);
  if (!row || location.hash !== "#catalog" || !hubReviewPanel.open) return;
  for (const reason of row.reasons) {
    const item = document.createElement("li");
    item.textContent = HUB_DIFF_REASONS[reason];
    result.append(item);
  }
});

function showHubComparison(data) {
  const label = ["Изменился ключ цели","Изменились байты манифеста цели","Изменились прямые зависимости цели"];
  hubReviewFact(hubCompareFacts,"SHA-256 исходного отчёта",data.baseline_sha256);
  hubReviewFact(hubCompareFacts,"SHA-256 нового отчёта",data.candidate_sha256);
  HUB_DIFF_FLAGS.forEach((flag,i) => hubReviewFact(hubCompareFacts,label[i],data[flag] ? "Да" : "Нет"));
  for (const [kind,select] of hubCompareSelectors) {
    const rows = data[kind];
    const stamp = kind === "operations" ? "Операций с изменениями" : "Зависимостей с изменениями";
    hubReviewFact(hubCompareFacts,stamp,String(rows.length));
    select.disabled = !rows.length;
    addOption(select,"",rows.length ? "Выберите ключ" : "Изменений не отмечено");
    for (const row of rows) addOption(select,row.key,row.key);
  }
  hubCompareData = data;
  hubCompareResult.hidden = false;
}

const hubRegressionResult = hubReviewEl("regression"), hubRegressionFacts = hubReviewEl("regression-facts");
const hubRegressionCase = hubReviewEl("regression-case"), hubRegressionOutcomes = hubReviewEl("regression-outcomes");
let hubRegressionData = null;

function showHubRegressionOutcome() {
  hubRegressionOutcomes.replaceChildren();
  if (location.hash !== "#catalog" || !hubReviewPanel.open || hubRegressionResult.hidden) return;
  const row = hubRegressionData?.cases.find(item => String(item.case_index) === hubRegressionCase.value);
  if (!row) return;
  hubReviewFact(hubRegressionOutcomes,"Исходная версия",HUB_CASE_OUTCOMES[row.baseline]);
  hubReviewFact(hubRegressionOutcomes,"Новая версия",HUB_CASE_OUTCOMES[row.candidate]);
}
hubRegressionCase.addEventListener("change",showHubRegressionOutcome);

function showHubOperationRegression(data) {
  hubReviewFact(hubRegressionFacts,"Операция",data.operation);
  hubReviewFact(hubRegressionFacts,"Случаев",String(data.cases.length));
  hubReviewFact(hubRegressionFacts,"Перестали проходить",String(data.regressions));
  hubReviewFact(hubRegressionFacts,"Стали проходить",String(data.improvements));
  hubReviewFact(hubRegressionFacts,"SHA-256 исходного плана",data.baseline_plan_sha256);
  hubReviewFact(hubRegressionFacts,"SHA-256 нового плана",data.candidate_plan_sha256);
  hubReviewFact(hubRegressionFacts,"SHA-256 набора случаев",data.cases_sha256);
  for (const row of data.cases) addOption(hubRegressionCase,String(row.case_index),String(row.case_index));
  hubRegressionData = data;
  hubRegressionCase.value = "0";
  hubRegressionResult.hidden = false;
  showHubRegressionOutcome();
}

let hubReviewRead = null, hubReviewData = null;

function clearHubReview() {
  hubReviewRead = null;
  hubReviewData = null;
  hubReviewOpen.disabled = false;
  hubReviewForm.removeAttribute("aria-busy");
  hubReviewResult.hidden = true;
  hubCompareData = null;
  hubCompareResult.hidden = true;
  hubCompareFacts.replaceChildren();
  hubRegressionData = null;
  hubRegressionResult.hidden = true;
  for (const region of [hubRegressionFacts,hubRegressionCase,hubRegressionOutcomes]) region.replaceChildren();
  for (const [,select,result] of hubCompareSelectors) {
    select.replaceChildren();
    result.replaceChildren();
  }
  hubReviewStatus.textContent = "";
  for (const region of [hubReviewTarget,hubReviewDeps,hubReviewOperation,hubReviewPorts]) region.replaceChildren();
}
for (const c of [hubReviewFile,hubReviewPin,hubReviewPack]) c.addEventListener(c.type === "file" ? "change" : "input",clearHubReview);
hubReviewPanel.addEventListener("toggle", () => { if (!hubReviewPanel.open) clearHubReview(); });
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#catalog") {
    clearHubReview();
    hubReviewForm.reset();
  }
});
function hubReviewFact(container,label,value) {
  const name = document.createElement("dt"), data = document.createElement("dd");
  name.textContent = label;
  data.className = "hint";
  data.textContent = value;
  container.append(name,data);
}
hubReviewOperation.addEventListener("change", () => {
  hubReviewPorts.replaceChildren();
  const op = hubReviewData?.operations.find(row => row.key === hubReviewOperation.value);
  if (!op || location.hash !== "#catalog" || !hubReviewPanel.open) return;
  hubReviewFact(hubReviewPorts,"SHA-256 плана",op.plan_sha256);
  for (const [label,ports] of [["Входы",op.inputs],["Выходы",op.outputs]]) {
    const name = document.createElement("dt"), data = document.createElement("dd"), list = document.createElement("ul");
    list.className = "port-list";
    name.textContent = label;
    for (const [key,kind] of Object.entries(ports)) {
      const row = document.createElement("li");
      row.textContent = key + " → " + kind;
      list.append(row);
    }
    if (!list.childElementCount) data.textContent = "Нет";
    else data.append(list);
    hubReviewPorts.append(name,data);
  }
});
async function hubReviewDigest(bytes) {
  const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
  return Array.from(hash,b => b.toString(16).padStart(2,"0")).join("");
}

hubReviewForm.addEventListener("submit", async event => {
  event.preventDefault();
  if (location.hash !== "#catalog" || !hubReviewPanel.open || hubReviewRead) return;
  clearHubReview();
  const reportFile = hubReviewFile.files[0], packFile = hubReviewPack.files[0], pin = hubReviewPin.value;
  if (!reportFile?.size || reportFile.size > 512*1024 || (pin && !isReceiptPin(pin)) ||
      (packFile && (!packFile.size || packFile.size > 1024*1024))) {
    hubReviewStatus.textContent = "Нужен отчёт до 512 КиБ; целевой пакет, если выбран, до 1 МиБ.";
    return;
  }
  const read = {};
  hubReviewRead = read;
  hubReviewOpen.disabled = true;
  hubReviewForm.setAttribute("aria-busy","true");
  hubReviewStatus.textContent = "Читаем выбранный отчёт…";
  const current = () => hubReviewRead === read && location.hash === "#catalog" && hubReviewPanel.open &&
    hubReviewFile.files[0] === reportFile && hubReviewPack.files[0] === packFile && hubReviewPin.value === pin;
  try {
    const text = await exactReplayUTF8(reportFile,512*1024);
    if (!current()) return;
    if (pin) {
      const exact = await hubReviewDigest(new TextEncoder().encode(text));
      if (!current()) return;
      if (exact !== pin) {
        hubReviewStatus.textContent = "SHA-256 отчёта не совпал. Отчёт не открыт.";
        return;
      }
    }
    const envelope = JSON.parse(text);
    if (envelope && Object.hasOwn(envelope,"baseline_plan_sha256")) {
      if (packFile) {
        hubReviewStatus.textContent = "Для отчёта о проверке операции уберите файл целевого пакета. Файл пакета не прочитан.";
        return;
      }
      showHubOperationRegression(hubOperationRegressionReceipt(text,envelope));
      hubReviewStatus.textContent = pin ? "SHA-256 отчёта совпал с указанным. Происхождение не проверено." :
        "Отчёт о проверке операции открыт. Происхождение не проверено.";
      return;
    }
    if (envelope && Object.hasOwn(envelope,"baseline_sha256")) {
      const comparison = hubCompareReceipt(text,envelope);
      if (packFile) {
        hubReviewStatus.textContent = "Для отчёта сравнения уберите файл целевого пакета. Файл пакета не прочитан.";
        return;
      }
      showHubComparison(comparison);
      hubReviewStatus.textContent = pin ? "SHA-256 отчёта сравнения совпал с указанным. Происхождение не проверено." :
        "Отчёт сравнения открыт. Происхождение не проверено.";
      return;
    }
    const data = hubReviewReceipt(text);
    let match = null;
    if (packFile) {
      const bytes = await packFile.arrayBuffer();
      if (!current()) return;
      if (bytes.byteLength !== packFile.size) throw new Error();
      match = await hubReviewDigest(bytes) === data.target.sha256;
      if (!current()) return;
    }
    hubReviewFact(hubReviewTarget,"Целевой пакет",data.target.id);
    hubReviewFact(hubReviewTarget,"SHA-256 целевого пакета в отчёте",data.target.sha256);
    hubReviewFact(hubReviewTarget,"Прямые зависимости цели",data.target.requires.join(", ") || "Нет");
    if (match !== null) hubReviewFact(hubReviewTarget,"Сверка файла пакета",match ? "Байты совпадают с SHA-256 в отчёте." :
      "Байты не совпадают с SHA-256 в отчёте.");
    for (const dep of data.dependencies) {
      const item = document.createElement("li"), facts = document.createElement("dl");
      facts.className = "fingerprint";
      hubReviewFact(facts,"Пакет",dep.pack);
      hubReviewFact(facts,"SHA-256 в отчёте",dep.manifest_sha256);
      hubReviewFact(facts,"Требует",dep.requires.join(", ") || "Нет");
      item.append(facts);
      hubReviewDeps.append(item);
    }
    if (!data.dependencies.length) {
      const item = document.createElement("li");
      item.textContent = "Нет зависимостей.";
      hubReviewDeps.append(item);
    }
    addOption(hubReviewOperation,"","Выберите операцию");
    for (const op of data.operations) addOption(hubReviewOperation,op.key,op.key);
    hubReviewData = data;
    hubReviewResult.hidden = false;
    hubReviewStatus.textContent = pin ? "SHA-256 отчёта совпал с указанным. Происхождение не проверено." :
      "Отчёт открыт. Происхождение не проверено.";
  } catch {
    if (current()) hubReviewStatus.textContent = "Не удалось открыть отчёт Hub v1 или сверить выбранный файл.";
  } finally {
    if (hubReviewRead === read) {
      hubReviewRead = null;
      hubReviewOpen.disabled = false;
      hubReviewForm.removeAttribute("aria-busy");
    }
  }
});

function scoredHoldoutGroupsReceipt(text) {
  const report = JSON.parse(text);
  if (!report || report.schema !== 1 || !["passed","not_passed"].includes(report.status) ||
      !["plan_sha256","scorer_plan_sha256","artifact_sha256","holdout_sha256"].every(k => isReceiptPin(report[k]))) throw new Error();
  const {cases,groups,failing_groups,pooled_passed} = report;
  const int = (n,low,high) => Number.isSafeInteger(n) && n >= low && n <= high;
  if (!int(cases,4,64) || !int(groups,2,Math.floor(cases / 2)) || !int(failing_groups,0,groups) ||
      typeof pooled_passed !== "boolean" || (report.status === "passed") !== (pooled_passed && failing_groups === 0) ||
      (!pooled_passed && failing_groups === 0) || (pooled_passed && failing_groups === groups)) throw new Error();
  const checked = {schema:1,status:report.status,plan_sha256:report.plan_sha256,scorer_plan_sha256:report.scorer_plan_sha256,
    artifact_sha256:report.artifact_sha256,holdout_sha256:report.holdout_sha256,cases,groups,failing_groups,pooled_passed};
  // Match the native compact wire in field order, including its final LF.
  // This also refuses duplicate keys, extras and alternate JSON lexemes.
  if (JSON.stringify(checked) + "\n" !== text) throw new Error();
  return {status:checked.status,cases,groups,failing_groups,pooled_passed};
}

function appendScoredHoldoutGroups(receipt,append) {
  append("h4",receipt.status === "passed" ? "Проверка по группам пройдена" : "Проверка по группам не пройдена");
  append("p",receipt.pooled_passed ? "Средний балл по всем случаям: порог пройден." :
    "Средний балл по всем случаям: порог не пройден.");
  append("p",`Групп ниже порога: ${receipt.failing_groups} из ${receipt.groups}. Случаев: ${receipt.cases}.`);
  if (receipt.pooled_passed && receipt.failing_groups > 0) {
    append("p","Общий средний балл прошёл порог, но не все группы его прошли. Итог проверки отрицательный.").className = "studio-warning";
  }
  append("p","Это результаты только для случаев в отчёте. Studio не пересчитывает их и не подтверждает происхождение файла или пригодность формулы.").className = "hint";
}

function pairedConfirmationReceipt(text) {
  const report = JSON.parse(text);
  const fail = () => { throw new Error(); };
  const int = (v,lo,hi) => Number.isSafeInteger(v) && v >= lo && v <= hi;
  if (!report || report.schema !== 1 || report.status !== "paired_confirmation" ||
      !int(report.units,5,32) || !int(report.family_size,1,8) ||
      !Array.isArray(report.candidates) || report.candidates.length !== report.family_size ||
      !["contract_sha256","cases_sha256","incumbent_source_sha256","incumbent_plan_sha256"].every(k=>isReceiptPin(report[k]))) fail();
  const {units,family_size} = report;
  const sourcePins = new Set([report.incumbent_source_sha256]);
  const planPins = new Set([report.incumbent_plan_sha256]);
  const candidates = report.candidates.map((row,i) => {
    if (!row || row.candidate_index !== i || !isReceiptPin(row.source_sha256) || !isReceiptPin(row.plan_sha256) ||
        sourcePins.has(row.source_sha256) || planPins.has(row.plan_sha256)) fail();
    sourcePins.add(row.source_sha256);
    planPins.add(row.plan_sha256);
    const {wins,losses,ties} = row;
    if (![wins,losses,ties].every(v=>int(v,0,units)) || wins + losses + ties !== units) fail();
    const n = wins + losses;
    let term = 1, tail_numerator = 0;
    for (let k=0;k<=n;k++) {
      if (k >= wins) tail_numerator += term;
      if (k < n) term = term * (n-k) / (k+1);
    }
    const tail_denominator = 2 ** n;
    const adjusted_numerator = Math.min(tail_numerator * family_size,tail_denominator);
    const adjusted_denominator = tail_denominator;
    const passes_alpha = 20 * adjusted_numerator <= adjusted_denominator;
    const evidence = !n ? "no_discordance" : passes_alpha ? "passes_fixed_alpha" : "not_established";
    return {candidate_index:i,source_sha256:row.source_sha256,plan_sha256:row.plan_sha256,
      wins,losses,ties,tail_numerator,tail_denominator,adjusted_numerator,adjusted_denominator,passes_alpha,evidence};
  });
  const frozen = Object.hasOwn(report,"frozen_sha256");
  if (frozen && !isReceiptPin(report.frozen_sha256)) fail();
  // Both native wire profiles are closed, including the optional terminal
  // frozen fingerprint and the final LF. Do not strip a field before checking.
  const checked = {schema:1,status:"paired_confirmation",units,family_size,
    contract_sha256:report.contract_sha256,cases_sha256:report.cases_sha256,
    incumbent_source_sha256:report.incumbent_source_sha256,incumbent_plan_sha256:report.incumbent_plan_sha256,candidates};
  if (frozen) checked.frozen_sha256 = report.frozen_sha256;
  if (JSON.stringify(checked) + "\n" !== text) fail();
  return {units,family_size,frozen_sha256:checked.frozen_sha256,candidates:candidates.map(({wins,losses,ties,tail_numerator,tail_denominator,
    adjusted_numerator,adjusted_denominator,evidence})=>({wins,losses,ties,tail_numerator,tail_denominator,
    adjusted_numerator,adjusted_denominator,evidence}))};
}

function appendPairedConfirmation(receipt,append,revealFrozen) {
  append("h4","Парное сравнение с исходной формулой");
  if (receipt.frozen_sha256) {
    if (revealFrozen) {
      append("p","SHA-256 зафиксированного списка: " + receipt.frozen_sha256).className = "status";
      append("p","Отпечаток списка в отчёте совпал с указанным. Сам файл списка не открыт. Когда составили список и кто его утвердил, Studio не проверяет.").className = "hint";
    } else {
      append("p","Отпечаток списка скрыт. Для сверки нужны оба независимых SHA-256.").className = "hint";
    }
  }
  append("p",`Случаев: ${receipt.units}. Заранее заявленных кандидатов: ${receipt.family_size}.`);
  append("p","Выигрыш: верен только кандидат. Проигрыш: верна только исходная формула. Ничья: обе верны или обе неверны.");
  append("p","При поправке учитываются все заявленные кандидаты, даже без различий. Поэтому даже пять выигрышей без проигрышей могут не пройти порог 1/20.");
  const list = append("ol","");
  const labels = {no_discordance:"Различий в правильности нет",not_established:"Преимущество по этому порогу не подтверждено",
    passes_fixed_alpha:"Порог пройден в этом наборе"};
  for (const row of receipt.candidates) {
    const item = append("li","",list);
    append("strong",labels[row.evidence],item);
    append("p",`Выигрышей: ${row.wins}; проигрышей: ${row.losses}; ничьих: ${row.ties}.`,item);
    append("p",`Доля по знаковому тесту: ${row.tail_numerator}/${row.tail_denominator}. После поправки: ${row.adjusted_numerator}/${row.adjusted_denominator}.`,item);
  }
  append("p","Порядок кандидатов исходный, не рейтинг. Studio не запускает тесты заново и не подтверждает происхождение файла, независимость случаев или готовность формулы к применению.").className = "hint";
}

function validationBehaviorReceipt(text) {
  const raw = text.replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "");
  const report = JSON.parse(raw);
  const int = (n, lo, hi) => Number.isSafeInteger(n) && n >= lo && n <= hi;
  const check = (valid) => { if (!valid) throw new Error(); };
  check(report && report.status === "validation_behavior" && int(report.cases, 1, 24) &&
    Array.isArray(report.candidates) && int(report.candidates.length, 2, 8) &&
    Array.isArray(report.classes) && report.classes.length <= report.candidates.length &&
    Array.isArray(report.witnesses) && report.witnesses.length <= 28);
  const cases = report.cases, plans = new Set();
  const candidates = report.candidates.map((row) => {
    check(row && isReceiptPin(row.plan_hash) &&
      !plans.has(row.plan_hash) && int(row.static_steps, 0, Number.MAX_SAFE_INTEGER) &&
      int(row.correct, 0, cases) && int(row.wrong, 0, cases) && int(row.failed, 0, cases) &&
      row.correct + row.wrong + row.failed === cases);
    plans.add(row.plan_hash);
    const closed = {status:row.status, plan_hash:row.plan_hash, static_steps:row.static_steps,
      correct:row.correct, wrong:row.wrong, failed:row.failed};
    if (row.failed) {
      check(row.status === "incomplete" && int(row.first_failed_case, 0, cases - row.failed));
      closed.first_failed_case = row.first_failed_case;
    } else {
      check(row.status === "draft" && int(row.class, 0, report.classes.length - 1));
      closed.class = row.class;
    }
    return closed;
  });
  const members = new Set();
  let first = -1;
  const classes = report.classes.map((group, index) => {
    check(group && Array.isArray(group.members) && int(group.members.length, 1, candidates.length) &&
      int(group.members[0], first + 1, candidates.length - 1));
    first = group.members[0];
    let last = -1;
    for (const candidate of group.members) {
      check(int(candidate, last + 1, candidates.length - 1) && !members.has(candidate) &&
        candidates[candidate].class === index);
      members.add(candidate);
      last = candidate;
    }
    return {members:group.members};
  });
  check(candidates.every((row, index) => row.failed || members.has(index)));
  const witnesses = [];
  for (let left = 0; left < classes.length; left++) {
    for (let right = left + 1; right < classes.length; right++) {
      const item = report.witnesses[witnesses.length];
      check(item && item.left_class === left && item.right_class === right && int(item.case_index, 0, cases - 1));
      witnesses.push({left_class:left, right_class:right, case_index:item.case_index});
    }
  }
  check(witnesses.length === report.witnesses.length &&
    JSON.stringify({status:"validation_behavior", cases, candidates, classes, witnesses}) === raw);
  return {cases, candidates, classes, witnesses};
}

function blindRelationReceipt(text) {
  const raw = text.replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "");
  const report = JSON.parse(raw);
  const check = (ok) => { if (!ok) throw new Error(); };
  const int = (n, lo, hi) => Number.isSafeInteger(n) && n >= lo && n <= hi;
  check(report && report.schema === 1 && report.status === "blind_relations" &&
    int(report.pairs,1,12) && typeof report.comparable === "boolean" &&
    Array.isArray(report.candidates) && int(report.candidates.length,2,4));
  const {pairs,comparable} = report;
  let anyIncomplete = false;
  const candidates = report.candidates.map((row,index) => {
    check(row && row.candidate === index+1 && Array.isArray(row.results) && row.results.length === pairs);
    const tally = {pass:0,mismatch:0,incomplete:0};
    const results = row.results.map((item,j) => {
      check(item && item.pair === j+1 && typeof item.status === "string" && Object.hasOwn(tally,item.status));
      tally[item.status]++;
      return {pair:j+1,status:item.status};
    });
    check(row.passed === tally.pass && row.mismatch === tally.mismatch && row.incomplete === tally.incomplete);
    if (tally.incomplete > 0) anyIncomplete = true;
    const closed = {candidate:index+1,passed:tally.pass,mismatch:tally.mismatch,incomplete:tally.incomplete,results};
    if (comparable) {
      check(int(row.native_calls,0,pairs*2*128));
      closed.native_calls = row.native_calls;
    }
    return closed;
  });
  check(comparable === !anyIncomplete &&
    JSON.stringify({schema:1,status:"blind_relations",pairs,comparable,candidates}) === raw);
  return {pairs,comparable,candidates};
}

function appendBlindRelationReceipt(report, append) {
  append("h4", "Проверка парных условий");
  append("p", `Пар: ${report.pairs}. «Выполнено» означает только совпадение с условием этой пары, а не правильность ответа. Отчёт не выбирает победителя.`);
  append("p", report.comparable ?
    "Вызовы — число фактических вызовов нативных атомов за полный набор, а не время или оценка качества." :
    "Есть незавершённые пары. Сопоставимые числа вызовов не показаны ни для одного кандидата.");
  const list = append("ol", "");
  const description = {pass:"Выполнено",mismatch:"Расхождение",incomplete:"Не завершено"};
  for (const row of report.candidates) {
    const item = append("li", `Выполнено: ${row.passed}; расхождений: ${row.mismatch}; не завершено: ${row.incomplete}.` +
      (report.comparable ? ` Вызовов: ${row.native_calls}.` : ""), list);
    const pairs = append("ul","",item);
    for (const pair of row.results) append("li", `Пара №${pair.pair}: ${description[pair.status]}.`, pairs);
  }
}

function reducedValidationWitnessReceipt(text) {
  const report = JSON.parse(text);
  if (!report || report.schema !== 1 || report.status !== "one_row_minimal") throw new Error();
  const {contract_sha256,case_sha256,plan_sha256,input_rows,pairs,retained_ordinals} = report;
  const pin = v => typeof v === "string" && v.length === 64 && isReceiptPin(v);
  const integer = (v,lo,hi) => Number.isSafeInteger(v) && v >= lo && v <= hi;
  if (!pin(contract_sha256) || !pin(case_sha256) || !Array.isArray(plan_sha256) || plan_sha256.length !== 2 ||
      !plan_sha256.every(pin) || plan_sha256[0] === plan_sha256[1] || !integer(input_rows,0,64) ||
      !Array.isArray(retained_ordinals) || retained_ordinals.length > input_rows ||
      !retained_ordinals.every((n,i)=>integer(n,0,input_rows-1) && (!i || n > retained_ordinals[i-1]))) throw new Error();
  const kept = retained_ordinals.length;
  let upper = 1 + kept;
  for (let n=kept+1; n<=input_rows; n++) upper += n;
  if (!integer(pairs,1+input_rows,Math.min(128,upper)) ||
      JSON.stringify({schema:1,status:"one_row_minimal",contract_sha256,case_sha256,plan_sha256,
        input_rows,pairs,retained_ordinals}) + "\n" !== text) throw new Error();
  return {input_rows,pairs,retained_ordinals};
}

function appendReducedValidationWitness(report, append) {
  append("h4","Сокращённый пример расхождения");
  append("p","Строк на входе: " + report.input_rows + ".");
  append("p","Пар сравнительных запусков: " + report.pairs + ". В каждой паре сравнивались два запуска.");
  const rows = report.retained_ordinals.map(n=>n+1);
  append("p","Оставшиеся строки исходного входа (нумерация с 1): " + (rows.length ? rows.join(", ") : "нет") + ".");
  append("p","В этом примере нельзя убрать ещё одну строку и сохранить расхождение. Это не доказывает, что пример самый короткий или что одна из формул верна.");
}

function draftSplitReceipt(text) {
  const report = JSON.parse(text);
  if (report?.status !== "draft_split_comparison") throw new Error();
  const int = (v, min, max) => Number.isSafeInteger(v) && v >= min && v <= max;
  function suite(raw) {
    const n = raw?.cases;
    if (raw?.status !== "draft_comparison" || !int(n,1,64)) throw new Error();
    const count = n => int(n,0,raw.cases);
    function side(row) {
      if (row?.status !== "draft" || !isReceiptPin(row.plan_hash) || !int(row.static_steps,0,256) ||
          ![row.correct,row.wrong,row.failed].every(count) || row.correct+row.wrong+row.failed !== n) throw new Error();
      return {status:row.status,plan_hash:row.plan_hash,static_steps:row.static_steps,
        correct:row.correct,wrong:row.wrong,failed:row.failed};
    }
    const a = side(raw.incumbent), b = side(raw.candidate);
    const {output_disagreements:o,execution_disagreements:e,regressions:r,improvements:i} = raw;
    if (![o,e,r,i].every(count) ||
        o > n-Math.max(a.failed,b.failed) || e < Math.abs(a.failed-b.failed) ||
        e > a.failed+b.failed || o+e > n || r > Math.min(a.correct,n-b.correct) ||
        i > Math.min(b.correct,n-a.correct) || a.correct-r+i !== b.correct || r+i > o+e) throw new Error();
    return {status:raw.status,cases:n,incumbent:a,candidate:b,output_disagreements:o,
      execution_disagreements:e,regressions:r,improvements:i};
  }
  const regression = suite(report.regression), fresh = suite(report.fresh);
  if (regression.cases+fresh.cases > 64 || !["incumbent","candidate"].every(k =>
    regression[k].plan_hash === fresh[k].plan_hash && regression[k].static_steps === fresh[k].static_steps)) throw new Error();
  // Match the native compact CLI receipt and its final LF; refuse
  // extras, duplicate members and alternate JSON lexemes.
  if (JSON.stringify({status:report.status,regression,fresh})+"\n" !== text) throw new Error();
  const visible = ({cases,incumbent,candidate,regressions,improvements,output_disagreements,execution_disagreements}) => {
    const counts = ({correct,wrong,failed}) => ({correct,wrong,failed});
    return {cases,incumbent:counts(incumbent),candidate:counts(candidate),regressions,improvements,
      output_disagreements,execution_disagreements};
  };
  return [visible(regression),visible(fresh)];
}

function appendDraftSplitReceipt(suites,append) {
  const labels = ["Регрессионные тесты","Отдельный набор тестов"];
  const counts = side => `${side.correct} верно · ${side.wrong} неверно · ${side.failed} сбоев выполнения`;
  for (const [index,suite] of suites.entries()) {
    append("h4",labels[index]);
    append("p",`Тестов: ${suite.cases}. Базовая версия: ${counts(suite.incumbent)}. Сравниваемая версия: ${counts(suite.candidate)}.`);
    append("p",`Улучшений: ${suite.improvements} · регрессий: ${suite.regressions}. Различий в результатах: ${suite.output_disagreements} · различий в выполнении: ${suite.execution_disagreements}.`);
  }
  append("p","Сводка из файла: Studio не запускала формулы и не проверяла происхождение отчёта. Результаты относятся только к этим наборам; победитель не выбран.").className = "hint";
}

function intLiteralGridReceipt(text) {
  // Validate exact numeric tokens before any conversion. Only the small
  // bounded counters become Numbers; axis settings stay exact decimal strings.
  const integer = /^(?:0|-?[1-9][0-9]{0,18})(?![\s\S])/;
  const report = uniqueCaptureJSON(text,(_key,value,context) => {
    if (typeof value !== "number") return value;
    if (!integer.test(context?.source ?? "")) throw new Error();
    const n = BigInt(context.source);
    if (n < -9223372036854775808n || n > 9223372036854775807n) throw new Error();
    return n;
  });
  const label = /^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/;
  const count = (value,min,max) => {
    if (typeof value !== "bigint" || value < BigInt(min) || value > BigInt(max)) throw new Error();
    return Number(value);
  };
  if (!galleryFields(report,"axes,baseline,budget,cases,incumbent_plan,runs,schema,status,trials") ||
      report.schema !== 1n || report.status !== "int_literal_grid_audit" || !isReceiptPin(report.incumbent_plan) ||
      !Array.isArray(report.axes) || report.axes.length !== 2 ||
      !galleryFields(report.budget,"max_runs,max_steps_per_run") || !galleryFields(report.baseline,"correct,failed")) throw new Error();
  const cases = count(report.cases,1,16), runs = count(report.runs,1,256);
  const maxRuns = count(report.budget.max_runs,1,256);
  count(report.budget.max_steps_per_run,1,128);
  const axes = report.axes.map(axis => {
    if (!galleryFields(axis,"port,step,values") || typeof axis.step !== "string" || typeof axis.port !== "string" ||
        !label.test(axis.step) || !label.test(axis.port) || !Array.isArray(axis.values) ||
        axis.values.length < 2 || axis.values.length > 4 || !axis.values.every((v,i) =>
          typeof v === "bigint" && (i === 0 || v > axis.values[i-1]))) throw new Error();
    return {step:axis.step,port:axis.port,values:axis.values};
  });
  const [a,b] = axes, combinations = a.values.length*b.values.length;
  if ((a.step === b.step && a.port === b.port) ||
      runs !== (combinations+1)*cases || runs > maxRuns ||
      !Array.isArray(report.trials) || report.trials.length !== combinations) throw new Error();
  const score = row => {
    const correct = count(row.correct,0,cases), failed = count(row.failed,0,cases);
    if (correct+failed > cases) throw new Error();
    return {correct,failed,wrong:cases-correct-failed};
  };
  const baseline = score(report.baseline);
  const trials = report.trials.map((row,index) => {
    if (!galleryFields(row,"correct,failed,improvements,plan_hash,regressions,values") || !isReceiptPin(row.plan_hash) ||
        !Array.isArray(row.values) || row.values.length !== 2 ||
        row.values[0] !== a.values[Math.floor(index/b.values.length)] ||
        row.values[1] !== b.values[index%b.values.length]) throw new Error();
    const trial = score(row);
    const r = count(row.regressions,0,Math.min(baseline.correct,cases-trial.correct));
    const i = count(row.improvements,0,Math.min(trial.correct,cases-baseline.correct));
    if (baseline.correct-r+i !== trial.correct) throw new Error();
    return {...trial,regressions:r,improvements:i,values:row.values.map(v=>v.toString())};
  });
  return {cases,runs,axes:axes.map(axis=>axis.step+"."+axis.port),baseline,trials};
}

function appendIntLiteralGridReceipt(report,append) {
  const score = ({correct,wrong,failed}) => `${correct} верно · ${wrong} неверно · ${failed} сбоев выполнения`;
  append("h4","Аудит двух настроек");
  append("p",`Калибровочных тестов: ${report.cases}. Всего запусков в отчёте: ${report.runs}.`);
  append("p","Базовая версия: " + score(report.baseline) + ".");
  const rows = append("ol","");
  for (const trial of report.trials) {
    append("li",`${report.axes[0]} = ${trial.values[0]}, ${report.axes[1]} = ${trial.values[1]}: ${score(trial)}. Улучшений: ${trial.improvements}, регрессий: ${trial.regressions}.`,rows);
  }
  append("p","Сводка из файла: Studio не запускала формулы и не проверяла происхождение отчёта. Это калибровка, а не независимая проверка. Победитель не выбран.").className = "hint";
}

const labBehaviorViewer = el("lab-behavior-viewer"), labBehaviorForm = el("lab-behavior-form");
const labBehaviorFile = el("lab-behavior-file"), labBehaviorPin = el("lab-behavior-pin");
const labBehaviorFrozenPin = el("lab-behavior-frozen-pin");
const labBehaviorStatus = el("lab-behavior-status"), labBehaviorResult = el("lab-behavior-result");
let labBehaviorRead = null;
function clearLabBehavior() {
  labBehaviorRead = null;
  labBehaviorStatus.textContent = "Отчёт ещё не открыт.";
  labBehaviorResult.hidden = true;
  labBehaviorResult.replaceChildren();
  labBehaviorForm.removeAttribute("aria-busy");
}
labBehaviorFile.addEventListener("change", clearLabBehavior);
labBehaviorPin.addEventListener("input", clearLabBehavior);
labBehaviorFrozenPin.addEventListener("input", clearLabBehavior);
labBehaviorViewer.addEventListener("toggle", () => { if (!labBehaviorViewer.open) clearLabBehavior(); });
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#compose") clearLabBehavior();
});
labBehaviorForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  clearLabBehavior();
  const file = labBehaviorFile.files[0], pin = labBehaviorPin.value, frozenPin = labBehaviorFrozenPin.value;
  if (location.hash !== "#compose" || !labBehaviorViewer.open || !file ||
      (pin && !isReceiptPin(pin)) || (frozenPin && !isReceiptPin(frozenPin))) return;
  const active = {};
  labBehaviorRead = active;
  const current = () => labBehaviorRead === active && location.hash === "#compose" && labBehaviorViewer.open &&
    labBehaviorFile.files[0] === file && labBehaviorPin.value === pin && labBehaviorFrozenPin.value === frozenPin;
  labBehaviorForm.setAttribute("aria-busy", "true");
  labBehaviorStatus.textContent = "Открываем локальный отчёт…";
  try {
    const text = await exactReplayUTF8(file, 8 * 1024);
    if (!current()) return;
    if (pin) {
      const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
      if (!current()) return;
      if (Array.from(hash, (byte) => byte.toString(16).padStart(2, "0")).join("") !== pin) {
        labBehaviorStatus.textContent = "SHA-256 не совпал. Отчёт не открыт.";
        return;
      }
    }
    const type = JSON.parse(text)?.status;
    const relation = type === "blind_relations" ? blindRelationReceipt(text) : null;
    const groups = type === "passed" || type === "not_passed" ? scoredHoldoutGroupsReceipt(text) : null;
    const paired = type === "paired_confirmation" ? pairedConfirmationReceipt(text) : null;
    const split = type === "draft_split_comparison" ? draftSplitReceipt(text) : null;
    if (["one_row_minimal","int_literal_grid_audit"].includes(type) && (!pin || pin.length !== 64)) {
      labBehaviorStatus.textContent = "Для этого отчёта нужен отдельно проверенный SHA-256 файла.";
      return;
    }
    const grid = type === "int_literal_grid_audit" && !frozenPin ? intLiteralGridReceipt(text) : null;
    const witness = type === "one_row_minimal" && !frozenPin ? reducedValidationWitnessReceipt(text) : null;
    if (frozenPin && paired?.frozen_sha256 !== frozenPin) {
      labBehaviorStatus.textContent = "SHA-256 списка не совпал с отчётом или не указан в нём. Отчёт не открыт.";
      return;
    }
    const behavior = relation || groups || paired || witness || split || grid ? null : validationBehaviorReceipt(text);
    const append = (tag, message, parent = labBehaviorResult) => {
      const node = document.createElement(tag);
      node.textContent = message;
      parent.append(node);
      return node;
    };
    labBehaviorStatus.textContent = pin ? "SHA-256 совпал с указанным: байты совпадают, происхождение не проверено." :
      "Источник отчёта не проверен.";
    if (relation) {
      appendBlindRelationReceipt(relation,append);
      labBehaviorResult.hidden = false;
      return;
    }
    if (groups) {
      appendScoredHoldoutGroups(groups,append);
      labBehaviorResult.hidden = false;
      return;
    }
    if (paired) {
      appendPairedConfirmation(paired,append,Boolean(pin && frozenPin));
      labBehaviorResult.hidden = false;
      return;
    }
    if (witness) {
      appendReducedValidationWitness(witness,append);
      labBehaviorResult.hidden = false;
      return;
    }
    if (grid) {
      appendIntLiteralGridReceipt(grid,append);
      labBehaviorResult.hidden = false;
      return;
    }
    if (split) {
      appendDraftSplitReceipt(split,append);
      labBehaviorResult.hidden = false;
      return;
    }
    const {cases,candidates,classes,witnesses} = behavior;
    append("p", `Тестов: ${cases}. Групп: ${classes.length}. Совпадение на этих тестах не доказывает эквивалентность и не означает правильный результат.`);
    append("h4", "Кандидаты по порядку");
    const roster = append("ol", "");
    for (const row of candidates) {
      const group = row.failed ? `не завершил набор; первый сбой — тест №${row.first_failed_case + 1}` :
        `группа №${row.class + 1}`;
      append("li", `${group}. Верно: ${row.correct}; неверно: ${row.wrong}; сбоев: ${row.failed}.`, roster);
    }
    append("h4", "Тесты, на которых группы различились");
    if (!witnesses.length) append("p", "Нет зафиксированных различий между группами.");
    else {
      const list = append("ul", "");
      for (const row of witnesses) append("li",
        `Группы №${row.left_class + 1} и №${row.right_class + 1}: тест №${row.case_index + 1}.`, list);
    }
    labBehaviorResult.hidden = false;
  } catch {
    if (current()) labBehaviorStatus.textContent = "Не удалось открыть отчёт. Нужен исходный компактный JSON команды, до 8 КиБ.";
  } finally {
    if (labBehaviorRead === active) {
      labBehaviorRead = null;
      labBehaviorForm.removeAttribute("aria-busy");
    }
  }
});

const exportPair = (id) => el("studio-api-pair" + (id ? "-" + id : ""));
const exportPairPanel = exportPair(), exportPairForm = exportPair("form"), exportPairName = exportPair("name");
const exportPairBuild = exportPair("build"), exportPairCancel = exportPair("cancel"), exportPairButton = exportPair("download");
const exportPairStatus = exportPair("status"), exportPairContracts = exportPair("contracts");
const exportPairMethods = ["a","b"].map(side => Object.fromEntries(["file","sha","plan","method","output"]
  .map(key => [key,exportPair(side+"-"+key)])));
let exportPairRequest = null, exportPairReady = null;

function clearExportPair(message = "") {
  exportPairRequest?.abort();
  exportPairRequest = null;
  exportPairReady = null;
  exportPairBuild.disabled = false;
  exportPairCancel.disabled = true;
  exportPairButton.hidden = true;
  exportPairButton.disabled = true;
  exportPairForm.removeAttribute("aria-busy");
  exportPairContracts.hidden = true;
  exportPairContracts.replaceChildren();
  exportPairStatus.textContent = message;
}
for (const field of [exportPairName,...exportPairMethods.flatMap(row => Object.values(row))]) {
  field.addEventListener(field.type === "file" ? "change" : "input", () => clearExportPair());
}
exportPairPanel.addEventListener("toggle", () => { if (!exportPairPanel.open) clearExportPair(); });
exportPairCancel.addEventListener("click", () => clearExportPair("Сборка отменена."));
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#compose") {
    clearExportPair();
    exportPairForm.reset();
  }
});

async function exportPairFormula(file, expected) {
  const raw = await exactReplayUTF8(file,STUDIO_WORKSPACE_LIMIT);
  const digest = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(raw));
  if (Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2,"0")).join("") !== expected) throw new Error();
  const item = decodeWorkspace(raw);
  // Only the official compact Studio serializer: duplicate keys, reordering,
  // extra fields, alternative escapes and whitespace are deliberately refused.
  if (encodeWorkspace(item.formula,item.inputs) !== raw || /[\uD800-\uDFFF]/u.test(item.formula)) throw new Error();
  return item.formula;
}

function exportPairManifest(data, name, selected) {
  if (!galleryFields(data,"contracts,manifest") || typeof data.manifest !== "string" ||
      data.manifest.length > REQUEST_LIMIT || new Blob([data.manifest]).size > REQUEST_LIMIT) throw new Error();
  const app = JSON.parse(data.manifest), methods = [...selected].sort((a,b) => a.method < b.method ? -1 : 1);
  if (!galleryFields(app,"name,operations,routes,schema") || app.schema !== 1 || app.name !== name ||
      !Array.isArray(app.routes) || app.routes.length !== 2) throw new Error();
  const keys = methods.map(row => "local.workspace_"+row.method+"@1.0.0");
  if (!galleryFields(app.operations,[...keys].sort().join(","))) throw new Error();
  for (const [i,route] of app.routes.entries()) {
    const op = app.operations[keys[i]];
    if (!galleryFields(route,"format,method,output,path,use") || route.method !== "POST" || route.format !== "json" ||
        route.path !== "/api/v1/"+methods[i].method || route.use !== keys[i] || route.output !== methods[i].output ||
        !op || typeof op !== "object" || Array.isArray(op) || op.schema !== 1 ||
        !Object.hasOwn(op.outputs ?? {},route.output) || Object.hasOwn(op,"definitions")) throw new Error();
  }
  if (!Array.isArray(data.contracts) || data.contracts.length !== methods.length) throw new Error();
  for (const [i,c] of data.contracts.entries()) {
    const row = methods[i], op = app.operations[keys[i]];
    if (!galleryFields(c,"inputs,method,output,output_kind,path,plan_sha256") ||
        c.method !== "POST" || c.path !== app.routes[i].path || c.plan_sha256 !== row.plan ||
        c.output !== row.output || !STARTER_KINDS.includes(c.output_kind) ||
        !c.inputs || typeof c.inputs !== "object" || Array.isArray(c.inputs)) throw new Error();
    const names = Object.keys(c.inputs);
    if (names.length > 128 || !galleryFields(op.inputs,names.sort().join(",")) ||
        names.some(n => !STARTER_ID.test(n) || !STARTER_KINDS.includes(c.inputs[n]) ||
          !Object.hasOwn(op.inputs,n) || op.inputs[n] !== c.inputs[n])) throw new Error();
  }
  return data;
}

function renderExportPairContracts(contracts) {
  const add = (parent,tag,label) => {
    const item = document.createElement(tag);
    item.textContent = label;
    parent.append(item);
    return item;
  };
  const fragment = document.createDocumentFragment();
  add(fragment,"h4","Контракты двух методов");
  add(fragment,"p","Тело запроса — JSON-объект. Ответ — само значение выбранного выхода, без обёртки.");
  for (const c of contracts) {
    add(fragment,"h5",c.method + " " + c.path);
    const names = Object.keys(c.inputs).sort();
    add(fragment,"p",names.length ? "Обязательные поля запроса:" : "Запрос: пустой объект {}.");
    if (names.length) {
      const list = add(fragment,"ul","");
      for (const name of names) add(list,"li",name + ": " + c.inputs[name]);
    }
    add(fragment,"p","Выход «" + c.output + "»: " + c.output_kind);
  }
  exportPairContracts.replaceChildren(fragment);
  exportPairContracts.hidden = false;
}

exportPairForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (location.hash !== "#compose" || !exportPairPanel.open || exportPairRequest) return;
  clearExportPair();
  const name = exportPairName.value;
  const picked = exportPairMethods.map(row => ({
    file:row.file.files[0],sha:row.sha.value,plan:row.plan.value,method:row.method.value,output:row.output.value,
  }));
  const validName = (s) => /^[a-z][a-z0-9_]{0,31}$/.test(s);
  if (!validName(name) || picked[0].method === picked[1].method || picked.some(row =>
      !validName(row.method) || !STARTER_ID.test(row.output) || !isReceiptPin(row.sha) || !isReceiptPin(row.plan) ||
      !row.file?.size || row.file.size > STUDIO_WORKSPACE_LIMIT)) {
    exportPairStatus.textContent = "Нужны две рабочие области, точные SHA-256, разные имена методов и их выходы.";
    return;
  }
  const request = new AbortController();
  exportPairRequest = request;
  exportPairBuild.disabled = true;
  exportPairCancel.disabled = false;
  exportPairForm.setAttribute("aria-busy","true");
  exportPairStatus.textContent = "Сверяем точные байты выбранных файлов…";
  const same = () => location.hash === "#compose" && exportPairPanel.open && exportPairName.value === name &&
    picked.every((row,i) => row.file === exportPairMethods[i].file.files[0] &&
      ["sha","plan","method","output"].every(key => row[key] === exportPairMethods[i][key].value));
  const active = () => exportPairRequest === request && !request.signal.aborted && same();
  const timer = setTimeout(() => {
    if (exportPairRequest === request) clearExportPair("Сборка заняла слишком много времени. Файл не готов.");
  },PREVIEW_WAIT_MS);
  try {
    let formulas;
    try { formulas = await Promise.all(picked.map(row => exportPairFormula(row.file,row.sha))); }
    catch {
      if (active()) exportPairStatus.textContent = "SHA-256 не совпал или файлы не являются исходным экспортом Studio. Ничего не отправлено.";
      return;
    }
    if (!active()) return;
    const methods = picked.map((row,i) => ({name:row.method,formula:formulas[i],expected_plan:row.plan,output:row.output}));
    const body = JSON.stringify({action:"export_local_app_pair",name,methods,include_contract:true});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      exportPairStatus.textContent = "Общий запрос больше 1 МиБ. Формулы не отправлены.";
      return;
    }
    exportPairStatus.textContent = "Проверяем планы и выходы без запуска…";
    const reply = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",body,signal:request.signal});
    if (!active()) return;
    if (!reply.ok) {
      exportPairStatus.textContent = "Не удалось сверить формулы, планы или выбранные выходы. Манифест не готов.";
      return;
    }
    const data = await reply.json();
    if (!active()) return;
    const {manifest,contracts} = exportPairManifest(data,name,picked);
    renderExportPairContracts(contracts);
    exportPairReady = {same,manifest};
    exportPairButton.disabled = false;
    exportPairButton.hidden = false;
    exportPairStatus.textContent = "Манифест готов. Скачайте его отдельно. Сервер не запущен.";
  } catch {
    if (active()) exportPairStatus.textContent = "Ответ локального Studio не распознан. Манифест не готов.";
  } finally {
    clearTimeout(timer);
    if (exportPairRequest === request) {
      exportPairRequest = null;
      exportPairBuild.disabled = false;
      exportPairCancel.disabled = true;
      exportPairForm.removeAttribute("aria-busy");
    }
  }
});
exportPairButton.addEventListener("click", () => {
  const ready = exportPairReady;
  if (!ready?.same()) return;
  downloadBinaryPreview(ready.manifest,"application/octet-stream","atomloom-local-api-pair.json");
});

// Saved service status is an inert, local projection. The exact independent
// byte pins do not authenticate the report author, recompile a package, or
// reconstruct the private task/store identities from their hashes.
function serviceStatusJSON(raw) {
  return uniqueCaptureJSON(raw, (key,value,context) => {
    if (!key.isWellFormed()) throw new Error();
    if (typeof value === "number") {
      if (!/^(?:0|-?[1-9][0-9]{0,18})$/.test(context?.source ?? "")) throw new Error();
      const n = BigInt(context.source);
      if (n < -9223372036854775808n || n > 9223372036854775807n) throw new Error();
      return n;
    }
    if (typeof value === "string" && !value.isWellFormed()) throw new Error();
    return value;
  },64);
}
function serviceStatusPackage(raw) {
  const p=serviceStatusJSON(raw);
  const object=v=>v!==null&&typeof v==="object"&&!Array.isArray(v);
  const small=(v,max)=>typeof v==="bigint"&&v>=1n&&v<=max;
  if(!galleryFields(p,"config,format,initial,schedule,settings,version,worker") ||
      p.format!=="atomloom.watch-worker-service"||p.version!==1n||!object(p.initial)||!object(p.config)||
      !galleryFields(p.settings,"every_seconds,max_slots,node,worker_attempts")||
      !small(p.settings.every_seconds,2592000n)||!small(p.settings.max_slots,32n)||
      !small(p.settings.worker_attempts,16n)||!["local-a","local-b"].includes(p.settings.node))throw new Error();
  for(const r of [p.schedule,p.worker]){
    if(!galleryFields(r,"formula,plan_sha256,workspace_sha256")||!object(r.formula)||
        !isReceiptPin(r.plan_sha256)||!isReceiptPin(r.workspace_sha256))throw new Error();
  }
  return {plan:p.worker.plan_sha256, ...p.settings};
}
function serviceStatusReport(raw, packageSHA, settings) {
  const r=serviceStatusJSON(raw), uint=(v,max)=>typeof v==="bigint"&&v>=0n&&v<=max;
  const codes=["invalid_input","invalid_version","policy_denied","limit","canceled","source_unavailable",
    "unknown_outcome","temporary","owner_required","conflict","failed"];
  const code=v=>codes.includes(v);
  const countKeys=["ticks","schedule_succeeded","schedule_failed","admitted","worker_succeeded","worker_rejected","worker_canceled","worker_pending"];
  if(!galleryFields(r,"admitted,jobs,last_schedule_error,last_slot,max_slots,next_due,observation,package_sha256,schedule_failed,schedule_succeeded,schema,store_revision,target_settled,ticks,worker_canceled,worker_output_ports,worker_pending,worker_rejected,worker_succeeded")||
      r.schema!==1n||r.observation!=="committed_store_snapshot"||r.package_sha256!==packageSHA||
      typeof r.store_revision!=="string"||!/^[1-9][0-9]{0,19}(?![\s\S])/.test(r.store_revision)||BigInt(r.store_revision)>18446744073709551615n||
      r.max_slots!==settings.max_slots||!countKeys.every(k=>uint(r[k],r.max_slots))||
      r.schedule_succeeded+r.schedule_failed!==r.ticks||r.schedule_succeeded!==r.admitted||
      r.worker_succeeded+r.worker_rejected+r.worker_canceled+r.worker_pending!==r.admitted||
      r.target_settled!==(r.ticks===r.max_slots&&r.worker_pending===0n)||
      !Array.isArray(r.jobs)||BigInt(r.jobs.length)!==r.admitted||
      !r.worker_output_ports||typeof r.worker_output_ports!=="object"||Array.isArray(r.worker_output_ports)||
      Object.keys(r.worker_output_ports).length>128||
      Object.entries(r.worker_output_ports).some(([k,v])=>!(/^[A-Za-z][A-Za-z0-9_-]{0,63}(?![\s\S])/.test(k))||!STARTER_KINDS.includes(v)))throw new Error();
  if(r.ticks===0n){
    if(r.last_slot!==null||r.next_due!==null||r.last_schedule_error!==null)throw new Error();
  }else if(!uint(r.last_slot,253402300799n)||!uint(r.next_due,253404892799n)||
      r.next_due-r.last_slot!==settings.every_seconds||
      !(r.last_schedule_error===null||(r.schedule_failed>0n&&code(r.last_schedule_error))))throw new Error();
  const deadline=v=>{
    const t=typeof v==="string"&&/^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d{0,8}[1-9])?Z$/.exec(v);
    if(!t||t[0]!==v||v==="0001-01-01T00:00:00Z")return false;
    const [y,m,d,h,min,sec]=t.slice(1).map(Number),leap=y%4===0&&(y%100!==0||y%400===0);
    return y>=1&&m>=1&&m<=12&&d>=1&&d<=[31,leap?29:28,31,30,31,30,31,31,30,31,30,31][m-1]&&h<=23&&min<=59&&sec<=59;
  };
  const alignedGap=(oldTick,oldSlot,newTick,newSlot)=>newSlot-oldSlot>=(newTick-oldTick)*settings.every_seconds&&
    (newSlot-oldSlot)%settings.every_seconds===0n;
  const seen=new Set(), counts={succeeded:0n,rejected:0n,canceled:0n,pending:0n};
  let tick=0n,slot=-1n;
  for(const [i,j] of r.jobs.entries()){
    if(!galleryFields(j,"attempt,code,deadline,deadline_kind,job,max_attempts,ordinal,plan_sha256,result_receipt,slot,status,task_sha256,tick")||
      j.ordinal!==BigInt(i+1)||!uint(j.tick,r.ticks)||j.tick<=tick||!uint(j.slot,r.last_slot)||j.slot<=slot||(i>0&&!alignedGap(tick,slot,j.tick,j.slot))||
      typeof j.job!=="string"||!/^s[0-9a-f]{63}(?![\s\S])/.test(j.job)||seen.has(j.job)||
      j.plan_sha256!==settings.plan||!isReceiptPin(j.task_sha256)||
      j.max_attempts!==settings.worker_attempts||!uint(j.attempt,j.max_attempts)||
      !["queued","running","retrying","succeeded","rejected","canceled"].includes(j.status))throw new Error();
    const pending=["queued","running","retrying"].includes(j.status),
      kind=j.status==="running"?"lease_until":j.status==="retrying"?"retry_due":"none";
    if(j.deadline_kind!==kind||(kind==="none"?j.deadline!==null:!deadline(j.deadline))||
      (j.status==="queued"&&j.attempt!==0n)||
      (["running","retrying","succeeded"].includes(j.status)&&j.attempt===0n)||
      (j.status==="retrying"&&(j.attempt===j.max_attempts||!["temporary","source_unavailable"].includes(j.code)))||
      (j.status==="rejected"&&!code(j.code))||
      (!["retrying","rejected"].includes(j.status)&&j.code!==null)||
      (pending&&(i!==r.jobs.length-1||j.tick!==r.ticks)))throw new Error();
    if(j.status==="succeeded"){
      if(!galleryFields(j.result_receipt,"bytes,sha256")||!uint(j.result_receipt.bytes,524288n)||
          j.result_receipt.bytes<2n||!isReceiptPin(j.result_receipt.sha256))throw new Error();
    }else if(j.result_receipt!==null)throw new Error();
    counts[pending?"pending":j.status]++;seen.add(j.job);tick=j.tick;slot=j.slot;
  }
  for(const [key,n] of Object.entries(counts))if(r["worker_"+key]!==n)throw new Error();
  if(r.ticks>0n&&(r.last_schedule_error===null?(tick!==r.ticks||slot!==r.last_slot):(tick===r.ticks||slot===r.last_slot||(r.jobs.length>0&&!alignedGap(tick,slot,r.ticks,r.last_slot)))))throw new Error();
  return r;
}

(() => {
  const node=name=>el("service-status-"+name),panel=node("viewer"),form=node("form"),
    files=[node("package"),node("receipt")],pins=[node("package-pin"),node("receipt-pin")],
    status=node("status"),result=node("result"),tools=el("compose-tools");
  let pending=null;
  function clear() {
    pending=null;result.hidden=true;result.textContent="";
    status.textContent="Снимок ещё не открыт.";form.removeAttribute("aria-busy");
  }
  for(const x of files)x.addEventListener("change",clear);
  for(const x of pins)x.addEventListener("input",clear);
  node("clear").addEventListener("click",()=>{clear();form.reset();});
  for(const x of [panel,tools])x.addEventListener("toggle",event=>{if(event.newState==="closed"||!x.open)clear();});
  window.addEventListener("hashchange",()=>{clear();form.reset();});
  form.addEventListener("submit",async event=>{
    event.preventDefault();
    if(pending||location.hash!=="#compose"||!panel.open||!tools.open)return;
    clear();
    const selected=files.map(x=>x.files[0]),expected=pins.map(x=>x.value),caps=[786432,65536];
    if(selected.some((f,i)=>!f?.size||f.size>caps[i]||!isReceiptPin(expected[i]))){
      status.textContent="Нужны два файла и два независимых SHA-256.";return;
    }
    const ticket={};pending=ticket;form.setAttribute("aria-busy","true");
    status.textContent="Сверяем файлы только в этой вкладке…";
    const current=()=>pending===ticket&&location.hash==="#compose"&&panel.open&&tools.open&&
      selected.every((f,i)=>f===files[i].files[0]&&expected[i]===pins[i].value);
    try {
      const pkg=await exactReplayUTF8(selected[0],caps[0]);
      if(!current())return;
      if(await servicePackSHA(pkg)!==expected[0])throw new Error();
      if(!current())return;
      const settings=serviceStatusPackage(pkg);
      const raw=await exactReplayUTF8(selected[1],caps[1]);
      if(!current())return;
      if(await servicePackSHA(raw)!==expected[1])throw new Error();
      if(!current())return;
      const r=serviceStatusReport(raw,expected[0],settings);
      const lines=[
        "Сохранённый снимок. Не текущее состояние процесса.",
        "SHA-256 пакета: "+r.package_sha256,
        "SHA-256 файла снимка: "+expected[1],
        "Ревизия хранилища: "+r.store_revision,
        "Попытки расписания: "+r.ticks+" / "+r.max_slots+"; успехи: "+r.schedule_succeeded+"; ошибки: "+r.schedule_failed,
        "Последний слот (Unix s): "+(r.last_slot??"нет")+"; следующий записанный срок (Unix s): "+(r.next_due??"нет"),
        "Последняя ошибка расписания: "+(r.last_schedule_error??"нет"),
        "Worker: принято "+r.admitted+"; успехи "+r.worker_succeeded+"; отклонено "+r.worker_rejected+"; отменено "+r.worker_canceled+"; ожидается "+r.worker_pending,
        "Цель исчерпана и ожидающих нет: "+(r.target_settled?"да":"нет")+" (не означает успех всех задач)",
        "Типы выходов Worker: "+Object.entries(r.worker_output_ports).map(([k,v])=>k+": "+v).join(", ")
      ];
      for(const j of r.jobs)lines.push("", "#"+j.ordinal+" · tick "+j.tick+" · slot "+j.slot,
        "Job: "+j.job,"Plan SHA-256: "+j.plan_sha256,"Task SHA-256: "+j.task_sha256,
        "Записанный статус: "+j.status+" · попытка "+j.attempt+"/"+j.max_attempts+" · код "+(j.code??"нет"),
        "Записанный срок: "+j.deadline_kind+" · "+(j.deadline??"нет"),
        "Квитанция результата: "+(j.result_receipt?j.result_receipt.bytes+" байт · "+j.result_receipt.sha256:"нет"));
      result.textContent=lines.join("\n");result.hidden=false;
      status.textContent="SHA-256 совпали. Возраст и происхождение снимка неизвестны. Studio не читала хранилище, не проверяла планы и не запускала службу.";
    } catch {
      if(current())status.textContent="Снимок не открыт: формат, привязка или SHA-256 не совпали.";
    } finally {
      if(pending===ticket){pending=null;form.removeAttribute("aria-busy");}
    }
  });
})();

const servicePack = id => el("studio-worker-service" + (id ? "-" + id : ""));
const servicePackPanel=servicePack(),servicePackForm=servicePack("form"), servicePackBuild=servicePack("build");
const servicePackControls=["initial","config","every","slots","attempts","node"].map(servicePack);
const servicePackRoles=["schedule","worker"].map(role=>Object.fromEntries(["file","sha","plan"].map(key=>[key,servicePack(role+"-"+key)])));
let servicePackPending=null,servicePackReady=null;
function clearServicePack(message="") {
  servicePackPending?.abort();
  servicePackPending=null;servicePackReady=null;
  servicePackBuild.disabled=false;servicePack("cancel").disabled=true;
  servicePack("ready").hidden=true;servicePack("download").disabled=true;
  servicePack("contracts").textContent="";servicePack("commands").value="";
  servicePackForm.removeAttribute("aria-busy");servicePack("status").textContent=message;
}
for (const field of [...servicePackControls,...servicePackRoles.flatMap(r=>Object.values(r)),el("formula"),el("inputs")]) {
  field.addEventListener(field.type==="file"?"change":"input",()=>clearServicePack());
}
servicePack("cancel").addEventListener("click",()=>clearServicePack("Подготовка отменена."));
for (const panel of [servicePackPanel,el("compose-tools")]) panel.addEventListener("toggle",()=>{if(!panel.open)clearServicePack();});
window.addEventListener("hashchange",()=>clearServicePack());
async function servicePackSHA(raw) {
  const digest=await crypto.subtle.digest("SHA-256",new TextEncoder().encode(raw));
  return Array.from(new Uint8Array(digest),b=>b.toString(16).padStart(2,"0")).join("");
}
function servicePackBase64(raw) {
  const bytes=new TextEncoder().encode(raw);
  let binary="";
  for(let i=0;i<bytes.length;i+=32768)binary+=String.fromCharCode(...bytes.subarray(i,i+32768));
  return btoa(binary);
}
function servicePackContract(c,r) {
  if(!galleryFields(c,"inputs,outputs,plan_sha256,workspace_sha256") || c.plan_sha256!==r.plan || c.workspace_sha256!==r.sha)throw new Error();
  for(const v of [c.inputs,c.outputs]){
    if(!v || typeof v!=="object" || Array.isArray(v)||Object.keys(v).length>128 ||
        Object.entries(v).some(([k,t])=>!STARTER_ID.test(k)||!STARTER_KINDS.includes(t)))throw new Error();
  }
  return c;
}
function servicePackSettings(v) {
  const [initial,config,every,slots,attempts,node]=v;
  const positive=(s,max)=>/^[1-9][0-9]{0,6}$/.test(s)&&Number(s)<=max;
  if(!initial.isWellFormed()||!config.isWellFormed()||!initial || !config ||
    new Blob([initial]).size>131072 || new Blob([config]).size>131072 ||
    !positive(every,2592000)||!positive(slots,32)||!positive(attempts,16)||!["local-a","local-b"].includes(node))return null;
  // Only bounded small counters are numbers; raw JSON remains text.
  return {every_seconds:Number(every),max_slots:Number(slots),worker_attempts:Number(attempts),node};
}
servicePackForm.addEventListener("submit",async event=>{
  event.preventDefault();
  if(location.hash!=="#compose"||!servicePackPanel.open||!el("compose-tools").open||servicePackPending)return;
  clearServicePack();
  const rows=servicePackRoles.map(r=>({file:r.file.files[0],sha:r.sha.value,plan:r.plan.value}));
  const values=servicePackControls.map(x=>x.value),settings=servicePackSettings(values);
  const editorSource=el("formula").value,editorInputs=el("inputs").value;
  if(!settings||rows.some(r=>!r.file?.size||r.file.size>393216||!isReceiptPin(r.sha)||!isReceiptPin(r.plan))){
    servicePack("status").textContent="Нужны два файла, точные SHA-256, JSON объекты и допустимые настройки.";return;
  }
  const request=new AbortController();
  servicePackPending=request;servicePackBuild.disabled=true;servicePack("cancel").disabled=false;servicePackForm.setAttribute("aria-busy","true");
  const same=()=>location.hash==="#compose"&&servicePackPanel.open&&el("compose-tools").open&&
    rows.every((r,i)=>r.file===servicePackRoles[i].file.files[0]&&r.sha===servicePackRoles[i].sha.value&&r.plan===servicePackRoles[i].plan.value)&&
    values.every((v,i)=>v===servicePackControls[i].value)&&el("formula").value===editorSource&&el("inputs").value===editorInputs;
  const active=()=>servicePackPending===request&&!request.signal.aborted&&same();
  const timer=setTimeout(()=>{if(servicePackPending===request)clearServicePack("Время проверки истекло. Пакет не готов.");},PREVIEW_WAIT_MS);
  try{
    servicePack("status").textContent="Сверяем точные байты рабочих областей…";
    const reviewed=[];
    for(const r of rows){
      const raw=await exactReplayUTF8(r.file,393216);
      if(await servicePackSHA(raw)!==r.sha)throw new Error();
      if(!active())return;
      reviewed.push({workspace_base64:servicePackBase64(raw),expected_workspace:r.sha,expected_plan:r.plan});
    }
    const body=JSON.stringify({action:"prepare_worker_service",schedule:reviewed[0],worker:reviewed[1],initial_base64:servicePackBase64(values[0]),config_base64:servicePackBase64(values[1]),settings});
    if(new Blob([body]).size>REQUEST_LIMIT)throw new Error();
    servicePack("status").textContent="Компилируем оба плана без выполнения…";
    const reply=await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",signal:request.signal,body});
    if(!active())return;
    if(!reply.ok||reply.redirected||reply.url!==new URL("/api/authoring",location.href).href)throw new Error();
    const data=await readGalleryReply(reply,REQUEST_LIMIT);
    if(!active())return;
    if(!galleryFields(data,"package,report")||typeof data.package!=="string"||!data.package.isWellFormed()||
      new Blob([data.package]).size>786432||!data.package.startsWith("{")||!data.package.endsWith("}\n")||
      /[\r\n]/.test(data.package.slice(0,-1)))throw new Error();
    const report=data.report;
    if(!galleryFields(report,"package_sha256,schedule,settings,worker")||!isReceiptPin(report.package_sha256)||
      !galleryFields(report.settings,"every_seconds,max_slots,node,worker_attempts")||
      Object.keys(settings).some(k=>report.settings[k]!==settings[k]))throw new Error();
    const sc=servicePackContract(report.schedule,rows[0]),wc=servicePackContract(report.worker,rows[1]);
    if(await servicePackSHA(data.package)!==report.package_sha256)throw new Error();
    if(!active())return;
    const describe=(label,c)=>label+"\nSHA-256 плана: "+c.plan_sha256+"\nВходы: "+Object.entries(c.inputs).map(([k,v])=>k+": "+v).join(", ")+"\nВыходы: "+Object.entries(c.outputs).map(([k,v])=>k+": "+v).join(", ");
    servicePack("contracts").textContent=describe("Расписание",sc)+"\n\n"+describe("Worker",wc)+"\n\nSHA-256 пакета: "+report.package_sha256+
      "\nИнтервал: "+settings.every_seconds+" с; абсолютная цель: "+settings.max_slots+"; попытки Worker: "+settings.worker_attempts+"; узел: "+settings.node;
    // Only fixed filenames/placeholders and validated lowercase hex, never a selected path.
    const pin=report.package_sha256;
    servicePack("commands").value="atomloom watch-worker-service-check atomloom-worker-service.json --expect-package "+pin+"\n\n"+
      "atomloom watch-worker-service-package atomloom-worker-service.json --expect-package "+pin+" --state-dir ./private-service";
    servicePackReady={same,raw:data.package};
    servicePack("ready").hidden=false;servicePack("download").disabled=false;
    servicePack("status").textContent="Пакет проверен. Формулы не запущены, состояние не создано.";
  }catch{
    if(active())servicePack("status").textContent="Проверка не пройдена. Пакет не готов. Ни одна формула не запускалась.";
  }finally{
    clearTimeout(timer);
    if(servicePackPending===request){servicePackPending=null;servicePackBuild.disabled=false;servicePack("cancel").disabled=true;servicePackForm.removeAttribute("aria-busy");}
  }
});
servicePack("download").addEventListener("click",()=>{
  const r=servicePackReady;
  if(!r?.same()||servicePackPending||servicePack("download").disabled)return;
  downloadBinaryPreview(r.raw,"application/json;charset=utf-8","atomloom-worker-service.json");
});


// Render only the exact AppHost response_object shape, without changing
// raw schema display or interpreting other JSON Schema dialects. Never
// format a signed boundary through Number, even in a browser without
// source-token support: in that browser the raw schema remains available.
function lockedObjectFields(raw) {
  return lockedObjectProjection(raw,false);
}

function lockedObjectProjection(raw, request) {
  let schema;
  try {
    schema = JSON.parse(raw, (_key,value,context) => {
      if (typeof value !== "number") return value;
      const token = context?.source;
      if (typeof token !== "string" || !/^(?:0|-?[1-9][0-9]{0,18})$/.test(token)) throw new Error();
      return BigInt(token);
    });
  } catch { return null; }
  const minimum = -9223372036854775808n, maximum = 9223372036854775807n;
  const isObject = v => v !== null && typeof v === "object" && !Array.isArray(v);
  function closedNames(v, cap = 16) {
    if (!isObject(v) || !galleryFields(v,"additionalProperties,properties,required,type") ||
        v.type !== "object" || v.additionalProperties !== false ||
        !isObject(v.properties) || !Array.isArray(v.required) || !v.required.length || v.required.length > cap) return null;
    const names = Object.keys(v.properties).sort();
    if (names.length !== v.required.length || names.some((key,i) =>
        !/^[A-Za-z_][A-Za-z0-9_]{0,63}$/.test(key) || key !== v.required[i])) return null;
    return names;
  }
  function scalar(v, allowNull) {
    if (!isObject(v)) return null;
    const nullable = Array.isArray(v.type);
    if (nullable && (!allowNull || v.type.length !== 2 || v.type[1] !== "null")) return null;
    const type = nullable ? v.type[0] : v.type;
    if (type === "integer") {
      if (!galleryFields(v,"maximum,minimum,type") || v.minimum !== minimum || v.maximum !== maximum) return null;
      return {kind:"int64",nullable,minimum:v.minimum.toString(),maximum:v.maximum.toString()};
    }
    if ((type === "boolean" || type === "string") && galleryFields(v,"type")) {
      return {kind:type === "boolean" ? "bool" : "string",nullable};
    }
    return null;
  }
  function project(schema) {
    const names = closedNames(schema);
    if (!names) return null;
    const fields = [];
    let countArrays = 0;
    for (const name of names) {
      const value = schema.properties[name];
      if (isObject(value) && value.type === "array") {
        const columns = closedNames(value.items);
        if (++countArrays > 4 || !galleryFields(value,"items,maxItems,type") || !columns ||
            typeof value.maxItems !== "bigint" || value.maxItems < 1n || value.maxItems > 256n) return null;
        const typed = [];
        for (const column of columns) {
          const shape = scalar(value.items.properties[column],false);
          if (!shape) return null;
          typed.push({name:column,...shape});
        }
        fields.push({name,kind:"records",cap:value.maxItems.toString(),columns:typed});
      } else {
        const shape = scalar(value,true);
        if (!shape) return null;
        fields.push({name,...shape});
      }
    }
    return fields;
  }
  if (!request) return project(schema);
  // This panel sees only the compact JSON emitted by the locked inspector.
  // Comparing its bounded canonical form also rejects duplicate members.
  function canonical(value, depth = 0) {
    if (depth > 8) throw new Error();
    if (typeof value === "bigint") return value.toString();
    if (Array.isArray(value)) return "[" + value.map(v => canonical(v,depth+1)).join(",") + "]";
    if (isObject(value)) return "{" + Object.keys(value).sort().map(k =>
      JSON.stringify(k) + ":" + canonical(value[k],depth+1)).join(",") + "}";
    return JSON.stringify(value);
  }
  try {
    if (!isObject(schema) || !galleryFields(schema,"$schema,additionalProperties,properties,required,type") ||
        schema.$schema !== "https://json-schema.org/draft/2020-12/schema" || canonical(schema) !== raw) return null;
    const { $schema: _dialect, ...wrapper } = schema;
    const names = closedNames(wrapper,128);
    if (!names) return null;
    let match = null;
    for (const name of names) {
      const child = wrapper.properties[name];
      if (!isObject(child) || typeof child.type !== "string") return null;
      if (child.type !== "object" || galleryFields(child,"type")) {
        const plain = ["null","array","object"].includes(child.type) && galleryFields(child,"type");
        const openRecords = child.type === "array" && galleryFields(child,"items,type") &&
          isObject(child.items) && galleryFields(child.items,"type") && child.items.type === "object";
        const guardedRecords = child.type === "array" && project({
          additionalProperties:false, properties:{[name]:child}, required:[name], type:"object",
        });
        if (!scalar(child,false) && !plain && !openRecords && !guardedRecords) return null;
        continue;
      }
      const fields = project(child);
      if (!fields || match) return null;
      match = {name,fields};
    }
    return match;
  } catch { return null; }
}

function renderLockedObjectFields(raw, request = false) {
  const projected = request ? lockedObjectProjection(raw,true) : lockedObjectFields(raw);
  if (!projected) return;
  const fields = request ? projected.fields : projected;
  const root = request ? "studio-locked-api-request-object" : "studio-locked-api-object";
  if (request) el(root+"-port").textContent = projected.name;
  const required = (field) => field.nullable ? " · обязательно, допускается null" : " · обязательно, null запрещён";
  const scalarRow = (field) => {
    const row = document.createElement("li");
    row.append(code(field.name)," · " + field.kind + required(field));
    if (field.kind === "int64") row.append(" · " + field.minimum + " … " + field.maximum);
    return row;
  };
  const list = el(root+"-fields");
  for (const field of fields) {
    if (field.kind !== "records") {
      list.append(scalarRow(field));
      continue;
    }
    const row = document.createElement("li"), cols = document.createElement("ul");
    row.append(code(field.name)," · записи: до " + field.cap + required(field) + ". Поля каждой строки:");
    for (const column of field.columns) cols.append(scalarRow(column));
    row.append(cols);
    list.append(row);
  }
  el(root).hidden = false;
}

const lockedAPIDisclosure = el("studio-locked-api"), lockedAPIForm = el("studio-locked-api-form");
const lockedAPIOuter = el("compose-tools");
const lockedAPIManifest = el("studio-locked-api-manifest"), lockedAPILock = el("studio-locked-api-lock");
const lockedAPISHA = el("studio-locked-api-sha"), lockedAPIMethod = el("studio-locked-api-method"), lockedAPIPath = el("studio-locked-api-path");
const lockedAPIStatus = el("studio-locked-api-status"), lockedAPIButton = el("studio-locked-api-open");
const lockedAPISamplePanel = el("studio-locked-api-sample-panel"), lockedAPISampleForm = el("studio-locked-api-sample-form");
const lockedAPISample = el("studio-locked-api-sample"), lockedAPISampleButton = el("studio-locked-api-sample-check");
const lockedAPISampleStatus = el("studio-locked-api-sample-status");
let lockedAPIRequest = null, lockedAPISampleTicket = null, lockedAPISampleRequest = null;

function clearLockedAPISample(reset = false) {
  lockedAPISampleRequest?.abort();
  lockedAPISampleRequest = null;
  lockedAPISampleStatus.textContent = "";
  lockedAPISampleForm.removeAttribute("aria-busy");
  if (reset) {
    lockedAPISampleTicket = null;
    lockedAPISampleForm.reset();
    lockedAPISamplePanel.hidden = true;
  }
  lockedAPISampleButton.disabled = !lockedAPISampleTicket || !lockedAPISample.files[0];
}
for (const name of ["input","change"]) lockedAPISample.addEventListener(name, () => clearLockedAPISample());

lockedAPISampleForm.addEventListener("submit", async event => {
  event.preventDefault();
  const ticket = lockedAPISampleTicket, sample = lockedAPISample.files[0];
  if (!ticket?.current() || lockedAPIRequest || lockedAPISampleRequest || !sample) return;
  clearLockedAPISample();
  const cap = 256 * 1024;
  if (!sample.size || sample.size > cap) {
    lockedAPISampleStatus.textContent = "Нужен непустой JSON-файл размером до 256 КиБ.";
    return;
  }
  const request = new AbortController();
  lockedAPISampleRequest = request;
  lockedAPISampleButton.disabled = true;
  lockedAPISampleForm.setAttribute("aria-busy","true");
  lockedAPISampleStatus.textContent = "Проверяем вход без запуска…";
  const selected = () => lockedAPISampleRequest === request && lockedAPISampleTicket === ticket &&
    lockedAPISample.files[0] === sample && ticket.current();
  const current = () => selected() && !request.signal.aborted;
  const fail = "Вход не принят или проверка не завершилась. Метод не запускался.";
  const timeout = setTimeout(() => {
    if (!selected()) return;
    clearLockedAPISample();
    lockedAPISampleStatus.textContent = fail;
  },PREVIEW_WAIT_MS);
  try {
    let manifest, lock, raw;
    try {
      [manifest,lock,raw] = await Promise.all([
        exactReplayUTF8(ticket.manifestFile,cap), exactReplayUTF8(ticket.lockFile,cap), exactReplayUTF8(sample,cap),
      ]);
    } catch {
      if (current()) lockedAPISampleStatus.textContent = "Нужны точные файлы в UTF-8. Запрос не отправлен.";
      return;
    }
    if (!current()) return;
    const body = JSON.stringify({action:"check_locked_app_request",manifest,lock,lock_sha256:ticket.pin,
      method:"POST",path:ticket.path,expect_plan:ticket.plan,sample_json:raw});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      lockedAPISampleStatus.textContent = "Общий запрос больше 1 МиБ. Файлы не отправлены.";
      return;
    }
    const reply = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",body,signal:request.signal});
    if (!current()) return;
    if (!reply.ok || reply.redirected || reply.url !== new URL("/api/authoring",location.href).href) throw new Error();
    const data = await reply.json();
    if (!current()) return;
    if (!data || typeof data !== "object" || Array.isArray(data) ||
        !galleryFields(data,"method,path,plan_sha256,status") || data.status !== "admitted" ||
        data.method !== "POST" || data.path !== ticket.path || data.plan_sha256 !== ticket.plan) throw new Error();
    lockedAPISampleStatus.textContent = "Вход принят. Метод не запускался.";
  } catch {
    if (current()) lockedAPISampleStatus.textContent = fail;
  } finally {
    clearTimeout(timeout);
    if (lockedAPISampleRequest === request) {
      lockedAPISampleRequest = null;
      lockedAPISampleButton.disabled = !lockedAPISampleTicket || !lockedAPISample.files[0];
      lockedAPISampleForm.removeAttribute("aria-busy");
    }
  }
});

function clearLockedAPI() {
  clearLockedAPISample(true);
  lockedAPIRequest?.abort();
  lockedAPIRequest = null;
  lockedAPIButton.disabled = false;
  lockedAPIStatus.textContent = "";
  el("studio-locked-api-result").hidden = true;
  el("studio-locked-api-object").hidden = true;
  el("studio-locked-api-object-fields").replaceChildren();
  el("studio-locked-api-request-object").hidden = true;
  el("studio-locked-api-request-object-port").textContent = "";
  el("studio-locked-api-request-object-fields").replaceChildren();
  for (const id of ["route","meta","input","output"]) el("studio-locked-api-"+id).textContent = "";
}
for (const control of [lockedAPIManifest,lockedAPILock,lockedAPISHA,lockedAPIMethod,lockedAPIPath]) {
  control.addEventListener("input",clearLockedAPI);
  control.addEventListener("change",clearLockedAPI);
}
const lockedAPIVisibility = new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null)) clearLockedAPI();
});
for (const panel of [lockedAPIDisclosure,lockedAPIOuter]) {
  lockedAPIVisibility.observe(panel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
}
window.addEventListener("hashchange", event => {
  if (new URL(event.newURL).hash !== "#compose") {
    clearLockedAPI();
    lockedAPIForm.reset();
  }
});

lockedAPIForm.addEventListener("submit", async event => {
  event.preventDefault();
  if (lockedAPIRequest || location.hash !== "#compose" || !lockedAPIDisclosure.open || !lockedAPIOuter.open) return;
  clearLockedAPI();
  const manifestFile = lockedAPIManifest.files[0], lockFile = lockedAPILock.files[0];
  const pin = lockedAPISHA.value, method = lockedAPIMethod.value, path = lockedAPIPath.value;
  if (!manifestFile || !lockFile || !/^[0-9a-f]{64}$/.test(pin) ||
      !["GET","POST"].includes(method) || path.length > 200 ||
      !/^\/(?:[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*)?$/.test(path)) {
    lockedAPIStatus.textContent = "Укажите два файла, точный SHA-256 и допустимый метод с путём.";
    return;
  }
  const cap = 256*1024;
  if ([manifestFile,lockFile].some(file => !file.size || file.size > cap)) {
    lockedAPIStatus.textContent = "Каждый файл должен быть непустым и не больше 256 КиБ.";
    return;
  }
  const current = new AbortController();
  lockedAPIRequest = current;
  lockedAPIButton.disabled = true;
  lockedAPIStatus.textContent = "Сверяем файлы и контракт без запуска…";
  const stale = () => current !== lockedAPIRequest || location.hash !== "#compose" || !lockedAPIDisclosure.open || !lockedAPIOuter.open ||
    lockedAPIManifest.files[0] !== manifestFile || lockedAPILock.files[0] !== lockFile ||
    lockedAPISHA.value !== pin || lockedAPIMethod.value !== method || lockedAPIPath.value !== path;
  const timeout = window.setTimeout(() => current.abort(),PREVIEW_WAIT_MS);
  try {
    let manifest, lock;
    try {
      [manifest,lock] = await Promise.all([exactReplayUTF8(manifestFile,cap),exactReplayUTF8(lockFile,cap)]);
    } catch {
      if (!stale()) lockedAPIStatus.textContent = "Нужны два точных файла в UTF-8. Запрос не отправлен.";
      return;
    }
    if (stale()) return;
    if (current.signal.aborted) throw new Error("Canceled");
    const body = JSON.stringify({action:"inspect_locked_app_route",manifest,lock,lock_sha256:pin,method,path});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      lockedAPIStatus.textContent = "Общий запрос больше 1 МиБ. Файлы не отправлены.";
      return;
    }
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",body,signal:current.signal});
    if (stale()) return;
    if (!response.ok) {
      lockedAPIStatus.textContent = "Не удалось сверить файлы, SHA-256 или выбранный метод. Контракт не показан.";
      return;
    }
    const data = await response.json();
    if (stale() || current.signal.aborted) return;
    if (response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
    const boundedString = (value, cap) => typeof value === "string" && value.length > 0 &&
      value.length <= cap && new Blob([value]).size <= cap;
    if (!galleryFields(data,"contract_version,input_schema_json,method,name,output_name,output_schema_json,path,plan_sha256,request_encoding,response_media_type") ||
        data.contract_version !== 1 || data.method !== method || data.path !== path ||
        !boundedString(data.name,512) || !boundedString(data.output_name,64) ||
        typeof data.plan_sha256 !== "string" || !/^[0-9a-f]{64}$/.test(data.plan_sha256) ||
        data.request_encoding !== (method === "GET" ? "query" : "json_body") ||
        !["application/json","text/plain","text/html"].includes(data.response_media_type) ||
        !boundedString(data.input_schema_json,cap) || !boundedString(data.output_schema_json,cap)) throw new Error("Invalid route contract");
    el("studio-locked-api-route").textContent = data.name + " · " + method + " " + path;
    el("studio-locked-api-meta").textContent = "Выход: " + data.output_name + " · " + data.response_media_type +
      " · Формат запроса: " + data.request_encoding + " · SHA-256 плана: " + data.plan_sha256;
    el("studio-locked-api-input").textContent = data.input_schema_json;
    el("studio-locked-api-output").textContent = data.output_schema_json;
    if (method === "POST") renderLockedObjectFields(data.input_schema_json,true);
    renderLockedObjectFields(data.output_schema_json);
    el("studio-locked-api-result").hidden = false;
    if (method === "POST" && data.response_media_type === "application/json") {
      lockedAPISampleTicket = {manifestFile,lockFile,pin,path,plan:data.plan_sha256,
        current:() => location.hash === "#compose" && lockedAPIDisclosure.open && lockedAPIOuter.open &&
          lockedAPIManifest.files[0] === manifestFile && lockedAPILock.files[0] === lockFile &&
          lockedAPISHA.value === pin && lockedAPIMethod.value === method && lockedAPIPath.value === path};
      lockedAPISamplePanel.hidden = false;
    }
    lockedAPIStatus.textContent = "Контракт открыт. Метод не запускался.";
  } catch {
    if (!stale()) lockedAPIStatus.textContent = "Локальный ответ недоступен. Контракт не показан.";
  } finally {
    window.clearTimeout(timeout);
    if (current === lockedAPIRequest) {
      lockedAPIRequest = null;
      lockedAPIButton.disabled = false;
    }
  }
});

const lockedCompare = (id) => el("studio-locked-compare" + (id ? "-" + id : ""));
const lockedComparePanel = lockedCompare(), lockedCompareForm = lockedCompare("form");
const lockedCompareOpen = lockedCompare("open"), lockedCompareCancel = lockedCompare("cancel");
const lockedCompareStatus = lockedCompare("status"), lockedCompareResult = lockedCompare("result");
const lockedCompareMethod = lockedCompare("method"), lockedComparePath = lockedCompare("path");
const lockedComparePairs = ["a","b"].map(id => ({
  manifest:lockedCompare(id+"-manifest"), lock:lockedCompare(id+"-lock"), pin:lockedCompare(id+"-pin"),
}));
let lockedCompareRequest = null;
function clearLockedCompare(message = "") {
  lockedCompareRequest?.abort();
  lockedCompareRequest = null;
  lockedCompareOpen.disabled = false;
  lockedCompareCancel.disabled = true;
  lockedCompareForm.removeAttribute("aria-busy");
  lockedCompareResult.replaceChildren();
  lockedCompareResult.hidden = true;
  lockedCompareStatus.textContent = message;
}
for (const field of [...lockedComparePairs.flatMap(p => Object.values(p)),lockedCompareMethod,lockedComparePath]) {
  field.addEventListener(field.type === "file" || field === lockedCompareMethod ? "change" : "input", () => clearLockedCompare());
}
lockedCompareCancel.addEventListener("click", () => clearLockedCompare("Сравнение отменено."));
lockedComparePanel.addEventListener("toggle", () => {
  if (!lockedComparePanel.open) clearLockedCompare();
});
window.addEventListener("hashchange", (event) => {
  if (new URL(event.newURL).hash !== "#compose") {
    clearLockedCompare();
    lockedCompareForm.reset();
  }
});

function lockedCompareContract(data, method, path, cap) {
  const bounded = (v) => typeof v === "string" && v.length > 0 && v.length <= cap && new Blob([v]).size <= cap;
  if (!galleryFields(data,"contract_version,input_schema_json,method,name,output_name,output_schema_json,path,plan_sha256,request_encoding,response_media_type") ||
      data.contract_version !== 1 || data.method !== method || data.path !== path ||
      typeof data.name !== "string" || !data.name.length || new Blob([data.name]).size > 512 ||
      typeof data.output_name !== "string" || !STARTER_ID.test(data.output_name) || data.output_name.length > 64 ||
      !isReceiptPin(data.plan_sha256) || data.request_encoding !== (method === "GET" ? "query" : "json_body") ||
      !["application/json","text/plain","text/html"].includes(data.response_media_type) ||
      !bounded(data.input_schema_json) || !bounded(data.output_schema_json)) throw new Error();
  // The stock endpoint returns canonical JSON schema strings. Do not parse
  // their integers in JavaScript or display source, keys, literals or bounds.
  return data;
}
lockedCompareForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (location.hash !== "#compose" || !lockedComparePanel.open || lockedCompareRequest) return;
  clearLockedCompare();
  const method = lockedCompareMethod.value, path = lockedComparePath.value, cap = 256*1024;
  const pairs = lockedComparePairs.map(pair => ({
    manifest:pair.manifest.files[0], lock:pair.lock.files[0], pin:pair.pin.value,
  }));
  if (!["GET","POST"].includes(method) || path.length > 200 ||
      !/^\/(?:[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*)?$/.test(path) ||
      pairs.some(p => !isReceiptPin(p.pin) || [p.manifest,p.lock].some(f => !f?.size || f.size > cap))) {
    lockedCompareStatus.textContent = "Для обеих пар нужны непустые файлы до 256 КиБ, SHA-256 lock и общий допустимый метод с путём.";
    return;
  }
  const current = new AbortController();
  lockedCompareRequest = current;
  lockedCompareOpen.disabled = true;
  lockedCompareCancel.disabled = false;
  lockedCompareForm.setAttribute("aria-busy","true");
  lockedCompareStatus.textContent = "Читаем выбранные файлы…";
  const active = () => lockedCompareRequest === current && !current.signal.aborted && location.hash === "#compose" &&
    lockedComparePanel.open && lockedCompareMethod.value === method && lockedComparePath.value === path &&
    pairs.every((p,i) => p.manifest === lockedComparePairs[i].manifest.files[0] &&
      p.lock === lockedComparePairs[i].lock.files[0] && p.pin === lockedComparePairs[i].pin.value);
  const timer = setTimeout(() => {
    if (lockedCompareRequest === current) clearLockedCompare("Истекло время сравнения. Результат не показан.");
  },2*PREVIEW_WAIT_MS);
  try {
    let bodies;
    try {
      bodies = await Promise.all(pairs.map(async pair => {
        const [manifest,lock] = await Promise.all([exactReplayUTF8(pair.manifest,cap),exactReplayUTF8(pair.lock,cap)]);
        return JSON.stringify({action:"inspect_locked_app_route",manifest,lock,lock_sha256:pair.pin,method,path});
      }));
    } catch {
      if (active()) lockedCompareStatus.textContent = "Нужны точные файлы UTF-8. Запросы не отправлены.";
      return;
    }
    if (!active()) return;
    if (bodies.some(body => new Blob([body]).size > REQUEST_LIMIT)) {
      lockedCompareStatus.textContent = "Одна из пар больше 1 МиБ в запросе. Файлы не отправлены.";
      return;
    }
    const results = [];
    for (const [index,body] of bodies.entries()) {
      if (!active()) return;
      const side = index === 0 ? "A" : "B";
      lockedCompareStatus.textContent = "Сверяем вариант " + side + " без запуска…";
      const r = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
        credentials:"same-origin",referrerPolicy:"same-origin",redirect:"error",body,signal:current.signal});
      if (!active()) return;
      if (!r.ok) {
        lockedCompareStatus.textContent = "Не удалось сверить файлы, SHA-256 или маршрут варианта " + side + ". Сравнение не показано.";
        return;
      }
      const data = await r.json();
      if (!active()) return;
      results.push(lockedCompareContract(data,method,path,cap));
    }
    if (!active()) return;
    const [left,right] = results;
    for (const [label,key] of [
      ["Схема входа","input_schema_json"],["Схема ответа","output_schema_json"],
      ["Формат запроса","request_encoding"],["Тип ответа","response_media_type"],
      ["Скомпилированный план (SHA-256)","plan_sha256"],["Имя выбранного выхода","output_name"],
    ]) {
      const name = document.createElement("dt"), result = document.createElement("dd");
      name.textContent = label;
      result.textContent = left[key] === right[key] ? "Совпадает" : "Различается";
      lockedCompareResult.append(name,result);
    }
    lockedCompareResult.hidden = false;
    lockedCompareStatus.textContent = "Оба контракта проверены без запуска. Совпадение не гарантирует совместимость или одинаковое поведение.";
  } catch {
    if (active()) lockedCompareStatus.textContent = "Не удалось прочитать локальные ответы. Сравнение не показано.";
  } finally {
    clearTimeout(timer);
    if (lockedCompareRequest === current) {
      lockedCompareRequest = null;
      lockedCompareOpen.disabled = false;
      lockedCompareCancel.disabled = true;
      lockedCompareForm.removeAttribute("aria-busy");
    }
  }
});

function replayEvidence(data, expectedPlan, expectedCases) {
  const shape = (value, keys) => value && typeof value === "object" && !Array.isArray(value) &&
    Object.keys(value).sort().join(",") === keys;
  if (!shape(data,"report")) throw new Error();
  const r = data.report;
  if (!shape(r,"cases,cases_sha256,correct,plan_hash,rejected,schema,wrong") ||
      r.schema !== 1 || r.plan_hash !== expectedPlan || r.cases_sha256 !== expectedCases ||
      !Array.isArray(r.cases) || r.cases.length < 1 || r.cases.length > 64) throw new Error();
  const totals = {correct:0,wrong:0,rejected:0};
  const list = document.createElement("ol");
  for (const [i,row] of r.cases.entries()) {
    if (row?.case_index !== i || !Object.hasOwn(totals,row.outcome)) throw new Error();
    let description;
    if (row.outcome === "correct") {
      if (!shape(row,"case_index,outcome")) throw new Error();
      description = "Совпало";
    } else if (row.outcome === "wrong") {
      if (!shape(row,"case_index,outcome,wrong_outputs") || !Array.isArray(row.wrong_outputs) ||
          row.wrong_outputs.length < 1 || row.wrong_outputs.length > 128 ||
          row.wrong_outputs.some((p,j,names) => typeof p !== "string" || !/^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(p) ||
            (j > 0 && p <= names[j-1]))) throw new Error();
      description = "Отличаются выходы: " + row.wrong_outputs.join(", ");
    } else {
      if (!shape(row,"case_index,error_code,outcome") || !["invalid_input","conflict"].includes(row.error_code)) throw new Error();
      description = "Отклонён: " + row.error_code;
    }
    totals[row.outcome]++;
    const item = document.createElement("li");
    item.textContent = description;
    list.append(item);
  }
  if (!Object.keys(totals).every(k => totals[k] === r[k])) throw new Error();
  const counts = document.createElement("p");
  counts.textContent = "Совпало: " + r.correct + " · Отличается: " + r.wrong + " · Отклонено: " + r.rejected;
  return [counts,list];
}

async function runLabReplay(stock = null) {
  if (labReplayActive || labReplayStockLoading || (stock && (stock !== labReplayStock || stock.formula !== formula.value))) return;
  clearLabReplay("");
  const source = formula.value, contractFile = labReplayContract.files[0], casesFile = labReplayCases.files[0];
  const expectedPlan = stock?.expected_plan ?? labReplayPlan.value, expectedCases = stock?.expected_cases ?? labReplayPin.value;
  if (kirovMode || !source.trim() || new Blob([source]).size > FORMULA_LIMIT ||
      !/^[0-9a-f]{64}$/.test(expectedPlan) || !/^[0-9a-f]{64}$/.test(expectedCases)) {
    labReplayStatus.textContent = "Нужна формула из обычного редактора и два независимых SHA-256.";
    return;
  }
  const controller = new AbortController(), active = {controller,source};
  const current = () => labReplayActive === active && formula.value === source && !kirovMode &&
    (stock ? stock === labReplayStock : labReplayContract.files[0] === contractFile && labReplayCases.files[0] === casesFile &&
    labReplayPlan.value === expectedPlan && labReplayPin.value === expectedCases);
  labReplayActive = active;
  labReplayRun.disabled = true;
  labReplayStockRun.disabled = true;
  labReplayStatus.textContent = "Проверяем файлы и запускаем только чистую формулу…";
  const timeout = window.setTimeout(() => controller.abort(),8000);
  try {
    let contract,cases;
    try {
      [contract,cases] = stock ? [stock.contract,stock.cases] : await Promise.all([exactReplayUTF8(contractFile,64*1024),exactReplayUTF8(casesFile,256*1024)]);
    } catch {
      if (current()) labReplayStatus.textContent = "Выберите два непустых файла UTF-8 допустимого размера. Запрос не отправлен.";
      return;
    }
    if (!current() || controller.signal.aborted) return;
    const body = JSON.stringify({action:"lab_replay_formula",formula:source,contract,cases,
      expected_plan:expectedPlan,expected_cases:expectedCases});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      labReplayStatus.textContent = "Формула, контракт и точный файл тестов превышают общий лимит запроса в 1 МиБ.";
      return;
    }
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      body,credentials:"same-origin",redirect:"error",signal:controller.signal});
    const data = await response.json();
    if (!current() || controller.signal.aborted) return;
    if (!response.ok) {
      labReplayStatus.textContent = response.status === 409 ?
        "SHA-256 плана или точных байтов тестов не совпал." : "Lab отклонил запрос. Отчёт не сформирован.";
      return;
    }
    labReplayEvidence.replaceChildren(...replayEvidence(data,expectedPlan,expectedCases));
    labReplayVisibleSource = source;
    labReplayEvidence.hidden = false;
    labReplayStatus.textContent = "Проверка завершена. Формула в редакторе не изменена.";
  } catch {
    if (current()) labReplayStatus.textContent = controller.signal.aborted ?
      "Проверка отменена или истёк лимит времени." : "Не удалось получить проверенный отчёт.";
  } finally {
    window.clearTimeout(timeout);
    if (labReplayActive === active) {
      if (current() && controller.signal.aborted) labReplayStatus.textContent = "Проверка отменена или истёк лимит времени.";
      else if (!current()) labReplayStatus.textContent = "Данные изменились. Запустите набор заново.";
      labReplayActive = null;
      labReplayRun.disabled = false;
      labReplayStockRun.disabled = false;
    }
  }
}
labReplayForm.addEventListener("submit", (event) => { event.preventDefault(); runLabReplay(); });
labReplayStockRun.addEventListener("click", () => { if (labReplayStock) runLabReplay(labReplayStock); });

// Compile-only typed Lab candidate browser; does not submit Preview.
const literalChainEl = name => el("lab-literal-chain-" + name);
const literalChainPanel = literalChainEl("panel"), literalChainTools = el("compose-tools");
const literalChainForm = literalChainEl("form"), literalChainGoal = literalChainEl("goal"),
      literalChainPin = literalChainEl("pin"), literalChainChoice = literalChainEl("choice");
const literalChainExample = "{\n  \"schema\": 1,\n  \"input\": \"object\",\n  \"output\": \"int64\",\n  \"allow\": [\n    \"object.get_string@1.0.0\",\n    \"object.get_int64@1.0.0\",\n    \"integer.parse_decimal@1.0.0\"\n  ],\n  \"literals\": [\n    {\n      \"kind\": \"string\",\n      \"value\": \"reading\"\n    },\n    {\n      \"kind\": \"string\",\n      \"value\": \"other\"\n    }\n  ],\n  \"max_depth\": 2,\n  \"max_states\": 64,\n  \"max_candidates\": 8\n}\n";
const literalChainProfile = literalChainEl("profile");
const literalExpressionExample = "{\n  \"schema\": 1,\n  \"inputs\": {\n    \"record\": \"object\",\n    \"baseline\": \"string\"\n  },\n  \"output\": \"int64\",\n  \"allow\": [\n    \"object.get_string@1.0.0\",\n    \"time.delta@1.0.0\"\n  ],\n  \"literals\": [\n    {\n      \"kind\": \"string\",\n      \"value\": \"observed_at\"\n    },\n    {\n      \"kind\": \"string\",\n      \"value\": \"reported_at\"\n    }\n  ],\n  \"max_calls\": 2,\n  \"max_states\": 4096,\n  \"max_candidates\": 8\n}\n";
let literalChainRequest = null, literalChainReady = null, literalChainTicket = 0;
function clearLabLiteralChain(message = "") {
  clearLabLiteralExperiment(true);
  literalChainTicket++;
  literalChainRequest?.abort();
  literalChainRequest = null;
  literalChainReady = null;
  literalChainForm.removeAttribute("aria-busy");
  literalChainEl("run").disabled = false;
  literalChainEl("hash").disabled = false;
  literalChainEl("cancel").disabled = true;
  literalChainEl("result").hidden = true;
  literalChainEl("detail").hidden = true;
  literalChainEl("open").disabled = true;
  literalChainChoice.replaceChildren();
  literalChainEl("source").value = "";
  for (const key of ["formula-pin","plan","ops","count","catalog","types"]) literalChainEl(key).textContent = "";
  literalChainEl("status").textContent = message;
}
const literalChainOpen = () => literalChainPanel.open && literalChainTools.open && location.hash === "#compose";
function literalChainGoalAllowed(raw) {
  return typeof raw === "string" && raw.trim() !== "" && raw.isWellFormed() && new Blob([raw]).size <= (literalChainProfile.value==="grid"?32:16)*1024;
}
function literalChainCapture() {
  return {ticket:literalChainTicket, profile:literalChainProfile.value, goal:literalChainGoal.value, pin:literalChainPin.value, revision,
          formula:formula.value, inputs:inputs.value};
}
function literalChainCurrent(view) {
  return literalChainOpen() && view.ticket === literalChainTicket && view.profile === literalChainProfile.value && view.goal === literalChainGoal.value &&
      view.pin === literalChainPin.value && view.revision === revision && view.formula === formula.value && view.inputs === inputs.value;
}
for (const field of [literalChainGoal,literalChainPin]) field.addEventListener("input",()=>clearLabLiteralChain());
literalChainProfile.addEventListener("change",()=>{
  clearLabLiteralChain("Профиль изменён. Отредактируйте цель или подставьте пример, затем закрепите новый SHA-256.");
  literalChainPin.value="";
  syncGridProfile();
});

literalChainEl("cancel").addEventListener("click",()=>clearLabLiteralChain("Варианты очищены."));
literalChainEl("example").addEventListener("click",()=>{
  if (!literalChainOpen()) return;
  clearLabLiteralChain();
  literalChainGoal.value = literalChainProfile.value === "expression" ? literalExpressionExample : literalChainExample;
  literalChainPin.value = "";
  literalChainEl("status").textContent = "Учебная цель подставлена. Вычислите SHA-256 или введите проверенный хеш.";
});
literalChainEl("hash").addEventListener("click",async ()=>{
  if (!literalChainOpen()) return;
  clearLabLiteralChain();
  const view = literalChainCapture();
  if (!literalChainGoalAllowed(view.goal)) {
    literalChainEl("status").textContent = "Нужен корректный текст цели до 16 КиБ.";
    return;
  }
  literalChainEl("hash").disabled = true;
  literalChainEl("cancel").disabled = false;
  try {
    const pin = await servicePackSHA(view.goal);
    if (!literalChainCurrent(view)) return;
    literalChainPin.value = pin;
    literalChainEl("status").textContent = "SHA-256 текущего текста вычислен. Генерации ещё не было.";
  } catch {
    if (literalChainCurrent(view)) literalChainEl("status").textContent = "Не удалось вычислить SHA-256.";
  } finally {
    if (view.ticket === literalChainTicket) {
      literalChainEl("hash").disabled = false;
      literalChainEl("cancel").disabled = true;
    }
  }
});
const literalChainDisclosure = new MutationObserver(changes=>{
  if (changes.some(change => change.oldValue !== null)) clearLabLiteralChain();
});
for (const panel of [literalChainPanel,literalChainTools])
  literalChainDisclosure.observe(panel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
window.addEventListener("hashchange",()=>clearLabLiteralChain());
for (const field of [formula,inputs,importer,el("builtin-example")])
  for (const event of ["input","change"]) field.addEventListener(event,()=>clearLabLiteralChain());

const literalChainOperation = name => typeof name === "string" && name.length <= 256 &&
    /^[a-zA-Z][a-zA-Z0-9_-]{0,63}(?:\.[a-zA-Z][a-zA-Z0-9_-]{0,63})*@(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$/.test(name);
// The native report is trusted for plan compilation; read only declared
// string kinds from the exact goal/candidate. Never serialize their literals.
function literalChainTypedContract(view, report) {
  const goal = JSON.parse(view.goal);
  if (!goal || goal.schema !== 1 || !STARTER_KINDS.includes(goal.output)) throw new Error();
  const expression = view.profile === "expression";
  const expected = expression ? goal.inputs : {value:goal.input};
  if (!expected || typeof expected !== "object" || Array.isArray(expected) ||
      Object.keys(expected).length !== (expression?2:1) ||
      Object.entries(expected).some(([name,kind])=>!STARTER_ID.test(name)||!STARTER_KINDS.includes(kind))) throw new Error();
  const names=Object.keys(expected).sort();
  for(const c of report.candidates){
    const compiled=JSON.parse(c.formula_json).inputs;
    if(!compiled||typeof compiled!=="object"||Array.isArray(compiled)||
        Object.keys(compiled).sort().join(",")!==names.join(",")||names.some(name=>compiled[name]!==expected[name]))throw new Error();
  }
  return (report.candidates.length?"Типы скомпилированных вариантов: ":"Типы цели (вариантов нет): ")+
      names.map(name=>name+": "+expected[name]).join(", ")+" → result: "+goal.output;
}
async function decodeLiteralChainReply(data, expectedGoal, profile) {
  if (!galleryFields(data,"goal_sha256,report,schema") || data.schema !== 1 || data.goal_sha256 !== expectedGoal) throw new Error();
  const report=data.report;
  if (!galleryFields(report,"candidates,catalog_sha256,schema,search_states") || report.schema !== 1 ||
      !isReceiptPin(report.catalog_sha256) || !Number.isSafeInteger(report.search_states) ||
      report.search_states < (profile==="expression"?0:1) || report.search_states > 4096 || !Array.isArray(report.candidates) ||
      report.candidates.length > 8 || report.candidates.length > report.search_states-(profile==="expression"?0:1)) throw new Error();
  const plans = new Set();
  for (const [i,c] of report.candidates.entries()) {
    if (!galleryFields(c,"formula_json,formula_sha256,id,operations,plan_sha256") || c.id !== "candidate"+(i+1) ||
        !isReceiptPin(c.formula_sha256) || !isReceiptPin(c.plan_sha256) || plans.has(c.plan_sha256) ||
        !Array.isArray(c.operations) || c.operations.length < 1 || c.operations.length > 3 ||
        !c.operations.every(literalChainOperation) || typeof c.formula_json !== "string" ||
        !c.formula_json.isWellFormed() || !c.formula_json || new Blob([c.formula_json]).size > 64*1024 ||
        await servicePackSHA(c.formula_json) !== c.formula_sha256) throw new Error();
    plans.add(c.plan_sha256);
    // Do not reserialize formula_json: its literal int64 may exceed JS's safe range.
  }
  return report;
}
function renderLiteralChainChoice() {
  literalChainEl("detail").hidden = true;
  literalChainEl("open").disabled = true;
  literalChainEl("source").value = "";
  for (const key of ["formula-pin","plan","ops"]) literalChainEl(key).textContent = "";
  if (!literalChainReady || !literalChainCurrent(literalChainReady.view)) return;
  const c=literalChainReady.report.candidates.find(c=>c.id===literalChainChoice.value);
  if (!c) return;
  literalChainEl("source").value = c.formula_json;
  literalChainEl("formula-pin").textContent = c.formula_sha256;
  literalChainEl("plan").textContent = c.plan_sha256;
  literalChainEl("ops").textContent = c.operations.join(" → ");
  literalChainEl("detail").hidden = false;
  literalChainEl("open").disabled = false;
}
literalChainChoice.addEventListener("change",renderLiteralChainChoice);
literalChainEl("open").addEventListener("click",()=>{
  if (!literalChainReady || !literalChainCurrent(literalChainReady.view)) return;
  const c = literalChainReady.report.candidates.find(c=>c.id===literalChainChoice.value);
  if (!c) return;
  if (replaceWorkspaceEditors({formula:c.formula_json,inputs:"{}"},"Заменить текущую формулу вариантом Lab и очистить пример входов?")) {
    clearLabLiteralChain("Формула открыта в редакторе. Запуска не было.");
    workspaceMessage.textContent = "Кандидат Lab открыт. Заполните входы, затем инспектируйте формулу. Запуска не было.";
  }
});
literalChainForm.addEventListener("submit",async event=>{
  event.preventDefault();
  if (literalChainRequest || !literalChainOpen()) return;
  if(literalChainProfile.value==="grid"){await runStudioGrid();return;}
  clearLabLiteralChain();
  const view=literalChainCapture();
  if (!["chain","expression"].includes(view.profile) || !literalChainGoalAllowed(view.goal) || !isReceiptPin(view.pin)) {
    literalChainEl("status").textContent = "Нужны текст цели до 16 КиБ и точный SHA-256.";
    return;
  }
  const controller = new AbortController();
  literalChainRequest = controller;
  const active = () => literalChainRequest === controller && literalChainCurrent(view);
  literalChainForm.setAttribute("aria-busy","true");
  literalChainEl("run").disabled = literalChainEl("hash").disabled = true;
  literalChainEl("cancel").disabled = false;
  const timeout=window.setTimeout(()=>{if(active()) clearLabLiteralChain("Генерация отменена по времени.");},20000);
  try {
    if (await servicePackSHA(view.goal) !== view.pin) {
      if (active()) literalChainEl("status").textContent = "SHA-256 цели не совпал. Запрос не отправлен.";
      return;
    }
    if (!active()) return;
    const body=JSON.stringify({action:view.profile==="expression"?"lab_literal_expression_candidates":"lab_literal_chain_candidates",goal_base64:servicePackBase64(view.goal),expected_goal:view.pin});
    literalChainEl("status").textContent = "Компилируем варианты без исполнения…";
    const reply=await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},body,
      credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:controller.signal});
    if (!active()) return;
    if (!reply.ok || reply.redirected || reply.url !== new URL("/api/authoring",location.href).href) {
      literalChainEl("status").textContent = reply.status === 409 ? "SHA-256 цели не совпал. Вариантов нет." :
        "Цель или пределы отклонены. Частичных вариантов нет.";
      return;
    }
    const report=await decodeLiteralChainReply(await readGalleryReply(reply,64*1024),view.pin,view.profile);
    const typedContract=literalChainTypedContract(view,report);
    if (!active()) return;
    literalChainReady={view,report};
    beginLabLiteralExperiment(literalChainReady);
    literalChainEl("count").textContent = "Вариантов: "+report.candidates.length+". Состояний поиска: "+report.search_states+
        ". Не проверены, оценок и выбора победителя нет.";
    literalChainEl("catalog").textContent = report.catalog_sha256;
    literalChainEl("types").textContent = typedContract;
    const option=document.createElement("option");
    option.value="";option.textContent="— выбрать вариант —";
    literalChainChoice.replaceChildren(option);
    for (const c of report.candidates) {
      const item=document.createElement("option");
      item.value=c.id;item.textContent=c.id+" · "+c.operations.join(" → ");
      literalChainChoice.append(item);
    }
    literalChainChoice.value="";
    literalChainChoice.disabled = report.candidates.length===0;
    literalChainEl("result").hidden = false;
    literalChainEl("status").textContent = report.candidates.length ? "Варианты скомпилированы. Ни один не выполнялся." :
        "В пределах заданных типов и операций вариантов нет.";
  } catch {
    if (active()) literalChainEl("status").textContent = "Не удалось получить полный проверенный список вариантов.";
  } finally {
    window.clearTimeout(timeout);
    if (literalChainRequest === controller) {
      literalChainRequest=null;
      literalChainForm.removeAttribute("aria-busy");
      literalChainEl("run").disabled=literalChainEl("hash").disabled=false;
      literalChainEl("cancel").disabled=!literalChainReady;
    }
  }
});

// Third profile: a pinned authored integer grid, no execution.
const gridEl=name=>el("lab-grid-"+name);
let gridInventory=null,gridTicket=0,gridPending=null;
const gridFields=["base-pin","plan","contract","contract-pin"];
function gridCurrent(v){
  return v && v.ticket===gridTicket && literalChainOpen() && literalChainProfile.value==="grid" &&
    v.base===formula.value && v.revision===revision && gridFields.every(k=>v[k]===gridEl(k).value);
}
function clearGridInventory(){
  gridTicket++;const pending=gridPending;gridPending?.abort();gridPending=null;gridInventory=null;
  if(pending&&!literalChainRequest&&!literalChainReady)literalChainEl("cancel").disabled=true;
  for(const k of ["slot-a","slot-b"]){gridEl(k).replaceChildren();gridEl(k).disabled=true;}
  gridEl("status").textContent="";
}
literalChainEl("cancel").addEventListener("click",()=>{if(literalChainProfile.value==="grid")clearGridInventory();});
function syncGridProfile(){
  clearGridInventory();
  const grid=literalChainProfile.value==="grid";
  gridEl("fields").hidden=!grid;literalChainEl("example").hidden=grid;
}
for(const k of gridFields)gridEl(k).addEventListener("input",()=>{clearGridInventory();clearLabLiteralChain();literalChainPin.value="";});
for(const k of ["slot-a","slot-b","values-a","values-b"])for(const ev of ["change","input"])gridEl(k).addEventListener(ev,()=>{clearLabLiteralChain();literalChainPin.value="";});
for(const field of [formula,inputs,importer,el("builtin-example")])for(const ev of ["input","change"])field.addEventListener(ev,()=>clearGridInventory());
window.addEventListener("hashchange",()=>clearGridInventory());
const gridDisclosure=new MutationObserver(changes=>{if(changes.some(x=>x.oldValue!==null))clearGridInventory();});
for(const x of [literalChainPanel,literalChainTools])gridDisclosure.observe(x,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
function gridView(){return {ticket:gridTicket,base:formula.value,revision,...Object.fromEntries(gridFields.map(k=>[k,gridEl(k).value]))};}
function gridText(raw,cap){return typeof raw==="string"&&raw.trim()!==""&&raw.isWellFormed()&&new Blob([raw]).size<=cap;}
function exactGridInt(s){
  if(typeof s!=="string"||! /^-?(0|[1-9][0-9]{0,18})$/.test(s)||s==="-0")throw new Error();
  const n=BigInt(s);if(n<-(1n<<63n)||n>(1n<<63n)-1n)throw new Error();return s;
}
gridEl("capture").addEventListener("click",async()=>{
  clearGridInventory();clearLabLiteralChain();const v=gridView(),p=inspectedPin;
  if(!gridCurrent(v)||!currentInspectedPin(p)||!gridText(v.base,FORMULA_LIMIT)||!v.base.trimStart().startsWith("{")){gridEl("status").textContent="Нужен текущий инспектированный JSON.";return;}
  const hash=await servicePackSHA(v.base).catch(()=>null);
  if(!hash||!gridCurrent(v)||!currentInspectedPin(p))return;
  gridEl("base-pin").value=hash;gridEl("plan").value=p.pin;
});
gridEl("base-hash").addEventListener("click",async()=>{
  clearGridInventory();clearLabLiteralChain();const v=gridView();
  if(!gridCurrent(v)||!gridText(v.base,FORMULA_LIMIT)||!v.base.trimStart().startsWith("{"))return;
  const hash=await servicePackSHA(v.base).catch(()=>null);
  if(hash&&gridCurrent(v)){gridEl("base-pin").value=hash;gridEl("status").textContent="SHA-256 текста закреплён. План проверяется отдельно.";}
});
gridEl("contract-hash").addEventListener("click",async()=>{
  clearGridInventory();clearLabLiteralChain();const v=gridView();
  if(!gridCurrent(v)||!gridText(v.contract,32*1024))return;
  const hash=await servicePackSHA(v.contract).catch(()=>null);
  if(hash&&gridCurrent(v))gridEl("contract-pin").value=hash;
});
async function gridPost(body,controller){
  const raw=JSON.stringify(body);if(new Blob([raw]).size>REQUEST_LIMIT)throw new Error();
  const r=await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},body:raw,credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:controller.signal});
  if(!r.ok||r.redirected||r.url!==new URL("/api/authoring",location.href).href)throw new Error();
  return await readGalleryReply(r,64*1024);
}
gridEl("inventory").addEventListener("click",async()=>{
  clearGridInventory();clearLabLiteralChain();const v=gridView();
  if(!gridCurrent(v)||!gridText(v.base,FORMULA_LIMIT)||!gridText(v.contract,32*1024)||
    !["base-pin","plan","contract-pin"].every(k=>isReceiptPin(v[k]))){gridEl("status").textContent="Нужны JSON, контракт и три SHA-256.";return;}
  const controller=new AbortController();gridPending=controller;literalChainEl("cancel").disabled=false;
  const timer=window.setTimeout(()=>controller.abort(),12000);
  try{
    if(await servicePackSHA(v.base)!==v["base-pin"]||await servicePackSHA(v.contract)!==v["contract-pin"]||!gridCurrent(v)||controller.signal.aborted)throw new Error();
    const r=await gridPost({action:"lab_int_grid_slots",base_base64:servicePackBase64(v.base),expected_base:v["base-pin"],expected_plan:v.plan,
      contract_base64:servicePackBase64(v.contract),expected_contract:v["contract-pin"]},controller);
    if(!gridCurrent(v)||gridPending!==controller||controller.signal.aborted)return;
    if(!galleryFields(r,"base_sha256,contract_sha256,incumbent_plan,schema,slots")||r.schema!==1||r.base_sha256!==v["base-pin"]||r.contract_sha256!==v["contract-pin"]||r.incumbent_plan!==v.plan||!Array.isArray(r.slots)||r.slots.length>128)throw new Error();
    const seen=new Set();
    for(const x of r.slots){
      if(!galleryFields(x,"operation,port,step,value")||!STARTER_ID.test(x.step)||!STARTER_ID.test(x.port)||!literalChainOperation(x.operation)||seen.has(x.step+"."+x.port))throw new Error();
      exactGridInt(x.value);seen.add(x.step+"."+x.port);
    }
    gridInventory={view:v,slots:r.slots};
    for(const k of ["slot-a","slot-b"]){
      const pick=gridEl(k);let blank=document.createElement("option");blank.value="";blank.textContent="Выберите литерал";pick.replaceChildren(blank);
      for(const [i,x] of r.slots.entries()){const o=document.createElement("option");o.value=String(i);o.textContent=x.step+"."+x.port+" = "+x.value+" · "+x.operation;pick.append(o);}
      pick.value="";pick.disabled=r.slots.length<2;
    }
    gridEl("status").textContent="Проверено литералов: "+r.slots.length+". Выберите два разных.";
  }catch{if(gridCurrent(v))gridEl("status").textContent="Инвентарь отклонён или отменён.";}
  finally{window.clearTimeout(timer);if(gridPending===controller){gridPending=null;literalChainEl("cancel").disabled=!literalChainRequest&&!literalChainReady;}}
});
function gridRequest(){
  if(!gridInventory||!gridCurrent(gridInventory.view))throw new Error();
  const v=gridInventory.view;
  const axes=["a","b"].map(k=>{
    const index=gridEl("slot-"+k).value;
    if(!/^(0|[1-9][0-9]*)$/.test(index)||!gridInventory.slots[Number(index)])throw new Error();
    const slot=gridInventory.slots[Number(index)],values=gridEl("values-"+k).value.split(",").map(x=>exactGridInt(x.trim()));
    if(values.length<2||values.length>4||new Set(values).size!==values.length)throw new Error();
    values.sort((a,b)=>BigInt(a)<BigInt(b)?-1:BigInt(a)>BigInt(b)?1:0);
    return {step:slot.step,port:slot.port,values};
  });
  axes.sort((a,b)=>a.step<b.step?-1:a.step>b.step?1:a.port<b.port?-1:a.port>b.port?1:0);
  const n=axes[0].values.length*axes[1].values.length;
  if(n>8||axes[0].step===axes[1].step&&axes[0].port===axes[1].port)throw new Error();
  const raw='{"schema":1,"incumbent_plan":'+JSON.stringify(v.plan)+',"contract":'+v.contract+',"axes":['+
    axes.map(a=>'{"step":'+JSON.stringify(a.step)+',"port":'+JSON.stringify(a.port)+',"values":['+a.values.join(",")+']}').join(",")+'],"max_candidates":'+n+'}';
  return {raw,axes,n,base:v.base,bpin:v["base-pin"],plan:v.plan};
}
gridEl("request").addEventListener("click",()=>{
  clearLabLiteralChain();
  try{literalChainGoal.value=gridRequest().raw;literalChainPin.value="";gridEl("status").textContent="Запрос собран. Закрепите SHA-256 ниже.";}
  catch{gridEl("status").textContent="Выберите два разных литерала и 2–4 уникальных значения, всего не более 8.";}
});
async function runStudioGrid(){
  clearLabLiteralChain();const view=literalChainCapture();let g;
  try{g=gridRequest();if(g.raw!==view.goal||!isReceiptPin(view.pin))throw new Error();}
  catch{literalChainEl("status").textContent="Соберите и закрепите точный запрос из выбранных параметров.";return;}
  const controller=new AbortController();literalChainRequest=controller;
  const owned=()=>literalChainRequest===controller&&literalChainCurrent(view)&&gridInventory&&gridCurrent(gridInventory.view);
  const active=()=>owned()&&!controller.signal.aborted;
  literalChainEl("run").disabled=true;literalChainEl("cancel").disabled=false;
  const timer=window.setTimeout(()=>controller.abort(),12000);
  try{
    if(await servicePackSHA(g.raw)!==view.pin||!active())throw new Error();
    const r=await gridPost({action:"lab_int_grid_candidates",base_base64:servicePackBase64(g.base),expected_base:g.bpin,request_base64:servicePackBase64(g.raw),expected_request:view.pin},controller);
    if(!active())throw new Error();
    if(!galleryFields(r,"axes,base_sha256,candidates,incumbent_plan,request_sha256,schema,status")||r.schema!==1||
      r.status!=="int_literal_grid_candidates"||r.base_sha256!==g.bpin||r.request_sha256!==view.pin||r.incumbent_plan!==g.plan||
      JSON.stringify(r.axes.map(a=>({step:a.step,port:a.port,values:a.values})))!==JSON.stringify(g.axes)||!Array.isArray(r.candidates)||r.candidates.length!==g.n)throw new Error();
    let i=0;const plans=new Set();
    for(const a of g.axes[0].values)for(const b of g.axes[1].values){
      const c=r.candidates[i++];
      if(!galleryFields(c,"formula_json,formula_sha256,id,plan_sha256,values")||c.id!=="candidate"+i||
        !Array.isArray(c.values)||c.values.length!==2||c.values[0]!==a||c.values[1]!==b||!isReceiptPin(c.formula_sha256)||
        !isReceiptPin(c.plan_sha256)||plans.has(c.plan_sha256)||!gridText(c.formula_json,FORMULA_LIMIT)||await servicePackSHA(c.formula_json)!==c.formula_sha256)throw new Error();
      plans.add(c.plan_sha256);c.operations=JSON.parse(c.formula_json).steps.map(st=>st.use);
    }
    if(!active())throw new Error();
    view.grid=g;literalChainReady={view,report:{candidates:r.candidates}};
    beginLabLiteralExperiment(literalChainReady);
    literalChainEl("count").textContent="Вариантов: "+r.candidates.length+". Без выполнения и оценок.";
    literalChainEl("types").textContent="Два литерала: "+g.axes.map(a=>a.step+"."+a.port).join(", ");
    literalChainEl("catalog").textContent=g.plan;
    const blank=document.createElement("option");blank.value="";blank.textContent="— выбрать вариант —";literalChainChoice.replaceChildren(blank);
    for(const c of r.candidates){const o=document.createElement("option");o.value=c.id;o.textContent=c.id+" · ("+c.values.join(", ")+")";literalChainChoice.append(o);}
    literalChainChoice.value="";literalChainChoice.disabled=false;literalChainEl("result").hidden=false;
    literalChainEl("status").textContent="Сетка скомпилирована без выполнения.";
  }catch{if(owned())literalChainEl("status").textContent="Сетка отклонена или отменена; частичных вариантов нет.";}
  finally{window.clearTimeout(timer);if(literalChainRequest===controller){literalChainRequest=null;literalChainEl("run").disabled=false;literalChainEl("cancel").disabled=!literalChainReady;}}
}

// Three explicit Lab evidence stages: selection, pinned preflight, verification.
const literalExpEl = name => el("lab-literal-experiment-"+name);
const literalExpPanel=literalExpEl("panel"),literalExpCandidates=literalExpEl("candidates");
let literalExpPending=null,literalExpSelected=null,literalExpFrozen=null;
function literalExpAbort() {
  literalExpPending?.controller.abort();
  literalExpPending=null;
  for(const name of ["select","freeze","verify"])literalExpEl(name).disabled=false;
}
function literalExpUnfreeze() {
  literalExpFrozen=null;
  literalExpEl("verify-form").hidden=true;
  literalExpEl("holdout").value="";
  literalExpEl("holdout").disabled=true;
  literalExpEl("holdout-pin").textContent="";
  literalExpEl("evaluation").hidden=true;
  literalExpEl("evaluation").textContent="";
}
function clearLabLiteralExperiment(drop=false,message="") {
  literalExpAbort();
  literalExpSelected=null;
  literalExpUnfreeze();
  literalExpEl("selection").hidden=true;
  literalExpEl("freeze-form").hidden=true;
  literalExpEl("scores").replaceChildren();
  literalExpEl("selection-summary").textContent="";
  literalExpEl("artifact").textContent="";
  literalExpEl("plan").textContent="";
  literalExpEl("artifact-pin").value="";
  literalExpEl("cancel").disabled=true;
  literalExpEl("status").textContent=message;
  if(drop){
    literalExpPanel.hidden=true;
    literalExpCandidates.replaceChildren();
    for(const name of ["spec","validation","spec-pin"])literalExpEl(name).value="";
  }
}
function beginLabLiteralExperiment(owner) {
  clearLabLiteralExperiment(true);
  if(owner.report.candidates.length<2)return;
  for(const c of owner.report.candidates){
    const option=document.createElement("option");
    option.value=c.id;option.textContent=c.id+" · "+c.operations.join(" → ");
    option.selected=false;literalExpCandidates.append(option);
  }
  literalExpCandidates.selectedIndex=-1;
  literalExpPanel.hidden=false;
}
const literalExpCurrent=owner=>owner && owner===literalChainReady && literalChainCurrent(owner.view) &&
  literalExpPanel.open && !literalExpPanel.hidden;
function literalExpStart(owner) {
  if(literalExpPending||!literalExpCurrent(owner))return null;
  const controller=new AbortController();
  const task={controller,owner};literalExpPending=task;
  for(const name of ["select","freeze","verify"])literalExpEl(name).disabled=true;
  literalExpEl("cancel").disabled=false;
  task.timer=window.setTimeout(()=>{
    if(literalExpPending===task)clearLabLiteralExperiment(false,"Эксперимент отменён по времени. Результат не получен.");
  },12000);
  return task;
}
const literalExpActive=task=>literalExpPending===task&&literalExpCurrent(task.owner);
function literalExpFinish(task) {
  window.clearTimeout(task.timer);
  if(literalExpPending===task){
    literalExpPending=null;
    for(const name of ["select","freeze","verify"])literalExpEl(name).disabled=false;
    literalExpEl("cancel").disabled=false;
  }
}
function literalExpInvalid(task,message) {
  if(literalExpActive(task))literalExpEl("status").textContent=message;
}
async function literalExpPost(task,body) {
  const raw=JSON.stringify(body);
  if(new Blob([raw]).size>REQUEST_LIMIT)throw new Error();
  if(!literalExpActive(task))throw new Error();
  const response=await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},body:raw,
    credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:task.controller.signal});
  if(!literalExpActive(task)||!response.ok||response.redirected||response.url!==new URL("/api/authoring",location.href).href)throw new Error();
  const data=await readGalleryReply(response,REQUEST_LIMIT);
  if(!literalExpActive(task))throw new Error();
  return data;
}
function literalExpFile(file,max) {
  return Boolean(file?.size)&&file.size<=max;
}
function literalExpDecodeB64(b64) {
  if(typeof b64!=="string"||b64.length>4*Math.ceil(384*1024/3)||b64.length%4!==0||
      !/^[A-Za-z0-9+/]+={0,2}$/.test(b64))throw new Error();
  const raw=atob(b64),bytes=Uint8Array.from(raw,x=>x.charCodeAt(0));
  if(bytes.length>384*1024||btoa(raw)!==b64)throw new Error();
  const text=new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(bytes);
  if(servicePackBase64(text)!==b64)throw new Error();
  return text;
}
function literalExpCounts(row,n) {
  return ["correct","wrong","failed"].every(k=>Number.isSafeInteger(row[k])&&row[k]>=0&&row[k]<=n) &&
    row.correct+row.wrong+row.failed===n;
}
async function literalExpSelectionReply(data,owner,specPin,spec,candidates) {
  if(data?.schema!==1||data.goal_sha256!==owner.view.pin||data.spec_sha256!==specPin)throw new Error();
  const selection=data.selection;
  const status=selection?.status,selected=status==="selected";
  const grid=owner.view.profile==="grid";
  if(grid&&data.base_sha256!==owner.view.grid.bpin)throw new Error();
  const fields=selected?"artifact_base64,artifact_sha256,goal_sha256,schema,selection,spec_sha256":"goal_sha256,schema,selection,spec_sha256";
  const expectedFields=grid?(fields+",base_sha256").split(",").sort().join(","):fields;
  if(!galleryFields(data,expectedFields)||
    !["ambiguous","no_selection","selected"].includes(status)||
    !galleryFields(selection,selected?"cases,scores,status,winner":"cases,scores,status")||
    !Number.isSafeInteger(selection.cases)||selection.cases<2||selection.cases>64||selection.cases<spec.min_correct||
    !Array.isArray(selection.scores)||selection.scores.length!==candidates.length)throw new Error();
  const expected=[...candidates].sort((a,b)=>a.id<b.id?-1:a.id>b.id?1:0);
  for(const [i,score] of selection.scores.entries()){
    const c=expected[i];
    if(!galleryFields(score,"correct,failed,id,plan_sha256,sha256,wrong")||score.id!==c.id||
      score.sha256!==c.formula_sha256||score.plan_sha256!==c.plan_sha256||!literalExpCounts(score,selection.cases))throw new Error();
  }
  const eligible=selection.scores.filter(x=>x.failed===0&&x.correct>=spec.min_correct);
  const best=Math.max(-1,...eligible.map(x=>x.correct));
  const ties=eligible.filter(x=>x.correct===best);
  const want=ties.length===1?"selected":ties.length===0?"no_selection":"ambiguous";
  if(status!==want||selected&&selection.winner!==ties[0].id)throw new Error();
  if(!selected)return {selection,artifact:null};
  const text=literalExpDecodeB64(data.artifact_base64);
  if(!isReceiptPin(data.artifact_sha256)||await servicePackSHA(text)!==data.artifact_sha256)throw new Error();
  // Exact bytes, never reserialize the artifact or candidate integer literals.
  return {selection,artifact:{base64:data.artifact_base64,text,sha256:data.artifact_sha256,
    winner:ties[0].id,plan:ties[0].plan_sha256,holdout:spec.holdout_sha256}};
}
function literalExpRenderSelection(result) {
  literalExpEl("scores").replaceChildren();
  for(const score of result.selection.scores){
    const tr=document.createElement("tr");
    for(const value of [score.id,score.correct,score.wrong,score.failed]){
      const td=document.createElement("td");td.textContent=String(value);tr.append(td);
    }
    literalExpEl("scores").append(tr);
  }
  literalExpEl("selection-summary").textContent="Проверочных случаев: "+result.selection.cases+". "+
    (result.selection.status==="ambiguous"?"Равенство результатов. План не выбран.":result.selection.status==="no_selection"?
      "Нет подходящего плана.":"На этих проверочных данных выбран "+result.selection.winner+".");
  literalExpEl("selection").hidden=false;
  if(result.artifact){
    literalExpEl("artifact").textContent=result.artifact.sha256;
    literalExpEl("plan").textContent=result.artifact.plan;
    literalExpEl("freeze-form").hidden=false;
  }
}
for(const name of ["candidates","spec","spec-pin","validation"]){
  const field=literalExpEl(name);
  for(const event of ["input","change"])field.addEventListener(event,()=>clearLabLiteralExperiment());
}
literalExpEl("artifact-pin").addEventListener("input",()=>{
  literalExpAbort();literalExpUnfreeze();literalExpEl("status").textContent="";
});
literalExpEl("holdout").addEventListener("change",()=>{
  literalExpAbort();literalExpEl("evaluation").hidden=true;literalExpEl("evaluation").textContent="";
});
literalExpEl("cancel").addEventListener("click",()=>clearLabLiteralExperiment(false,"Эксперимент очищен."));
const literalExpDisclosure=new MutationObserver(changes=>{
  if(changes.some(x=>x.oldValue!==null))clearLabLiteralExperiment();
});
literalExpDisclosure.observe(literalExpPanel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
literalExpEl("select-form").addEventListener("submit",async event=>{
  event.preventDefault();
  const owner=literalChainReady;
  if(!literalExpCurrent(owner)||literalExpPending)return;
  clearLabLiteralExperiment();
  const ids=Array.from(literalExpCandidates.selectedOptions,x=>x.value);
  const candidates=owner.report.candidates.filter(c=>ids.includes(c.id));
  const specFile=literalExpEl("spec").files[0],validationFile=literalExpEl("validation").files[0],pin=literalExpEl("spec-pin").value;
  if(candidates.length<2||candidates.length!==ids.length||!isReceiptPin(pin)||
    !literalExpFile(specFile,32*1024)||!literalExpFile(validationFile,256*1024)){
    literalExpEl("status").textContent="Выберите минимум две гипотезы, спецификацию, её SHA-256 и проверочные данные.";return;
  }
  const task=literalExpStart(owner);if(!task)return;
  try{
    const specRaw=await exactReplayUTF8(specFile,32*1024);
    if(!literalExpActive(task))return;
    if(await servicePackSHA(specRaw)!==pin)throw new Error();
    if(!literalExpActive(task))return;
    const spec=JSON.parse(specRaw);
    if(!isReceiptPin(spec.validation_sha256)||!isReceiptPin(spec.holdout_sha256)||
      spec.validation_sha256===spec.holdout_sha256||!Number.isSafeInteger(spec.min_correct)||spec.min_correct<1||spec.min_correct>64)throw new Error();
    const validation=await exactReplayUTF8(validationFile,256*1024);
    if(!literalExpActive(task))return;
    if(await servicePackSHA(validation)!==spec.validation_sha256)throw new Error();
    if(!literalExpActive(task))return;
    literalExpEl("status").textContent="Сравниваем выбранные чистые гипотезы на проверочных данных…";
    let body={action:owner.view.profile==="expression"?"lab_literal_expression_experiment_select":"lab_literal_experiment_select",goal_base64:servicePackBase64(owner.view.goal),expected_goal:owner.view.pin,
      candidates:candidates.map(c=>({id:c.id,formula_sha256:c.formula_sha256,plan_sha256:c.plan_sha256})),
      spec_base64:servicePackBase64(specRaw),expected_spec:pin,validation_base64:servicePackBase64(validation)};
    if(owner.view.profile==="grid"){
      const g=owner.view.grid;
      if(!g)throw new Error();
      delete body.goal_base64;delete body.expected_goal;
      body={...body,action:"lab_int_grid_experiment_select",base_base64:servicePackBase64(g.base),expected_base:g.bpin,
        request_base64:servicePackBase64(g.raw),expected_request:owner.view.pin};
    }

    const result=await literalExpSelectionReply(await literalExpPost(task,body),owner,pin,spec,candidates);
    if(!literalExpActive(task))return;
    literalExpSelected={owner,...result};
    literalExpRenderSelection(result);
    literalExpEl("status").textContent="Сравнение завершено. Отложенный набор не читался.";
  }catch{literalExpInvalid(task,"Сравнение отклонено или не завершено. Итогов нет.");}
  finally{literalExpFinish(task);}
});
literalExpEl("download").addEventListener("click",()=>{
  const x=literalExpSelected;
  if(x?.artifact&&literalExpCurrent(x.owner))downloadBinaryPreview(new TextEncoder().encode(x.artifact.text),"application/json","atomloom-experiment.json");
});
literalExpEl("freeze-form").addEventListener("submit",async event=>{
  event.preventDefault();
  const x=literalExpSelected,pin=literalExpEl("artifact-pin").value;
  if(!x?.artifact||!literalExpCurrent(x.owner)||literalExpPending)return;
  literalExpUnfreeze();
  if(pin!==x.artifact.sha256){literalExpEl("status").textContent="SHA-256 артефакта не совпал. Отложенный набор недоступен.";return;}
  const task=literalExpStart(x.owner);if(!task)return;
  try{
    const id=await literalExpPost(task,{action:"lab_literal_experiment_freeze",artifact_base64:x.artifact.base64,expected_artifact:pin});
    if(!galleryFields(id,"artifact_sha256,holdout_sha256,plan_sha256,schema,status,winner")||id.schema!==1||
      id.status!=="frozen_experiment"||id.artifact_sha256!==pin||id.winner!==x.artifact.winner||
      id.plan_sha256!==x.artifact.plan||id.holdout_sha256!==x.artifact.holdout)throw new Error();
    if(!literalExpActive(task))return;
    literalExpFrozen={owner:x.owner,artifact:x.artifact,id};
    literalExpEl("holdout-pin").textContent=id.holdout_sha256;
    literalExpEl("holdout").disabled=false;literalExpEl("verify-form").hidden=false;
    literalExpEl("status").textContent="План зафиксирован. Теперь можно выбрать отложенный файл.";
  }catch{literalExpInvalid(task,"Фиксация отклонена. Отложенный набор недоступен.");}
  finally{literalExpFinish(task);}
});
literalExpEl("verify-form").addEventListener("submit",async event=>{
  event.preventDefault();
  const x=literalExpFrozen;
  if(!x||!literalExpCurrent(x.owner)||literalExpPending||literalExpEl("holdout").disabled)return;
  literalExpEl("evaluation").hidden=true;literalExpEl("evaluation").textContent="";
  const file=literalExpEl("holdout").files[0];
  if(!literalExpFile(file,256*1024)){literalExpEl("status").textContent="Выберите отдельно закреплённый отложенный файл.";return;}
  const task=literalExpStart(x.owner);if(!task)return;
  try{
    const raw=await exactReplayUTF8(file,256*1024);
    if(!literalExpActive(task))return;
    if(await servicePackSHA(raw)!==x.id.holdout_sha256)throw new Error();
    if(!literalExpActive(task))return;
    const reply=await literalExpPost(task,{action:"lab_literal_experiment_verify",artifact_base64:x.artifact.base64,
      expected_artifact:x.id.artifact_sha256,expected_plan:x.id.plan_sha256,expected_holdout:x.id.holdout_sha256,
      holdout_base64:servicePackBase64(raw)});
    const ev=reply.evaluation;
    if(!galleryFields(reply,"evaluation,schema")||reply.schema!==1||
      !galleryFields(ev,"artifact_sha256,cases,correct,failed,holdout_sha256,plan_sha256,status,winner,wrong")||
      ev.artifact_sha256!==x.id.artifact_sha256||ev.plan_sha256!==x.id.plan_sha256||ev.holdout_sha256!==x.id.holdout_sha256||
      ev.winner!==x.id.winner||!Number.isSafeInteger(ev.cases)||ev.cases<2||ev.cases>64||!literalExpCounts(ev,ev.cases)||
      ev.status!==(ev.correct===ev.cases?"passed":"not_passed"))throw new Error();
    if(!literalExpActive(task))return;
    literalExpEl("evaluation").textContent="Отложенные случаи: "+ev.cases+". Совпало: "+ev.correct+
      ". Не совпало: "+ev.wrong+". Ошибок: "+ev.failed+". "+(ev.status==="passed"?"Все заданные ответы совпали.":"Есть несовпадения.");
    literalExpEl("evaluation").hidden=false;
    literalExpEl("status").textContent="Проверен только закреплённый план. Формула не опубликована и не изменена.";
  }catch{literalExpInvalid(task,"Отложенная проверка отклонена или не завершена. Итогов нет.");}
  finally{literalExpFinish(task);}
});

// Resume an independently pinned exact-match experiment without regenerating candidates.
const labResumeEl = name => el("lab-resume-"+name);
const labResumePanel=labResumeEl("panel"),labResumeTools=el("compose-tools");
let labResumePending=null,labResumeFrozen=null;
const labResumeVisible=()=>labResumePanel.open&&labResumeTools.open&&location.hash==="#compose";
function labResumeAbort(){
  if(labResumePending){labResumePending.controller.abort();window.clearTimeout(labResumePending.timer);}
  labResumePending=null;
  labResumeEl("open").disabled=false;
  labResumeEl("verify").disabled=!labResumeFrozen;
}
function labResumeHideEvaluation(){
  labResumeEl("evaluation").hidden=true;
  labResumeEl("evaluation").textContent="";
}
function labResumeClear(message="",forget=false){
  labResumeAbort();
  labResumeFrozen=null;
  for(const name of ["winner","artifact-pin","plan-pin","holdout-pin"])labResumeEl(name).textContent="";
  labResumeEl("ready").hidden=true;
  labResumeEl("holdout").value="";
  labResumeEl("holdout").disabled=true;
  labResumeEl("verify").disabled=true;
  labResumeHideEvaluation();
  if(forget){labResumeEl("artifact").value="";labResumeEl("pin").value="";}
  labResumeEl("status").textContent=message;
}
function labResumeSame(x){
  return labResumeVisible()&&labResumeEl("artifact").files[0]===x.file&&labResumeEl("pin").value===x.pin;
}
function labResumeActive(task){
  return labResumePending===task&&!task.controller.signal.aborted&&labResumeSame(task.identity)&&
    (!task.holdout||(labResumeFrozen===task.identity&&labResumeEl("holdout").files[0]===task.holdout));
}
function labResumeStart(identity,holdout=null){
  if(labResumePending||!labResumeSame(identity))return null;
  const task={identity,holdout,controller:new AbortController()};
  labResumePending=task;
  labResumeEl("open").disabled=true;
  labResumeEl("verify").disabled=true;
  task.timer=window.setTimeout(()=>{
    if(labResumePending===task)labResumeClear("Проверка прервана по времени; новый результат не получен.");
  },12000);
  return task;
}
function labResumeFinish(task){
  window.clearTimeout(task.timer);
  if(labResumePending===task){labResumePending=null;labResumeEl("open").disabled=false;labResumeEl("verify").disabled=!labResumeFrozen;}
}
async function labResumePost(task,body){
  const wire=JSON.stringify(body);
  if(!labResumeActive(task)||new Blob([wire]).size>REQUEST_LIMIT)throw new Error();
  const response=await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},body:wire,
    credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:task.controller.signal});
  if(!labResumeActive(task)||!response.ok||response.redirected||response.url!==new URL("/api/authoring",location.href).href)throw new Error();
  const data=await readGalleryReply(response,16*1024);
  if(!labResumeActive(task))throw new Error();
  return data;
}
for(const name of ["artifact","pin"])labResumeEl(name).addEventListener(name==="artifact"?"change":"input",()=>labResumeClear());
labResumeEl("holdout").addEventListener("change",()=>{
  labResumeAbort();labResumeHideEvaluation();labResumeEl("status").textContent="";
});
labResumeEl("cancel").addEventListener("click",()=>labResumeClear("Эксперимент очищен.",true));
const labResumeDisclosure=new MutationObserver(changes=>{
  if(changes.some(change=>change.oldValue!==null))labResumeClear("",true);
});
for(const panel of [labResumePanel,labResumeTools])labResumeDisclosure.observe(panel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
window.addEventListener("hashchange",()=>labResumeClear("",true));
labResumeEl("open-form").addEventListener("submit",async event=>{
  event.preventDefault();
  if(labResumePending||!labResumeVisible())return;
  labResumeClear();
  const file=labResumeEl("artifact").files[0],pin=labResumeEl("pin").value;
  if(!literalExpFile(file,384*1024)||!isReceiptPin(pin)){
    labResumeEl("status").textContent="Выберите исходный артефакт и укажите ранее записанный SHA-256.";return;
  }
  const identity={file,pin},task=labResumeStart(identity);
  if(!task)return;
  try{
    const raw=await exactReplayUTF8(file,384*1024);
    if(!labResumeActive(task))return;
    if(await servicePackSHA(raw)!==pin)throw new Error();
    if(!labResumeActive(task))return;
    // Read only metadata for reply correlation. Exact document bytes are never
    // reserialized; native OpenExperiment validation is authoritative.
    const doc=JSON.parse(raw);
    const selected=doc?.selection?.winner,holdout=doc?.spec?.holdout_sha256;
    const scores=doc?.selection?.scores;
    if(doc?.schema!==1||doc?.type!=="formula_experiment"||doc.selection.status!=="selected"||
       typeof selected!=="string"||!selected||selected.length>128||!isReceiptPin(holdout)||
       !Array.isArray(scores)||scores.length<2||scores.length>8)throw new Error();
    const winner=scores.filter(score=>score?.id===selected);
    if(winner.length!==1||!isReceiptPin(winner[0].plan_sha256))throw new Error();
    const base64=servicePackBase64(raw);
    const id=await labResumePost(task,{action:"lab_literal_experiment_freeze",artifact_base64:base64,expected_artifact:pin});
    if(!galleryFields(id,"artifact_sha256,holdout_sha256,plan_sha256,schema,status,winner")||
       id.schema!==1||id.status!=="frozen_experiment"||id.artifact_sha256!==pin||
       id.winner!==selected||id.plan_sha256!==winner[0].plan_sha256||id.holdout_sha256!==holdout)throw new Error();
    if(!labResumeActive(task))return;
    labResumeFrozen={...identity,base64,id};
    for(const [name,value] of [["winner",id.winner],["artifact-pin",id.artifact_sha256],["plan-pin",id.plan_sha256],["holdout-pin",id.holdout_sha256]])labResumeEl(name).textContent=value;
    labResumeEl("ready").hidden=false;
    labResumeEl("holdout").disabled=false;
    labResumeEl("status").textContent="Закреплённый план проверен без запуска. Теперь выберите отдельный отложенный набор.";
  }catch{if(labResumeActive(task))labResumeEl("status").textContent="Артефакт отклонён. Отложенная проверка недоступна.";}
  finally{labResumeFinish(task);}
});
labResumeEl("verify-form").addEventListener("submit",async event=>{
  event.preventDefault();
  const x=labResumeFrozen;
  if(!x||labResumePending||!labResumeSame(x)||labResumeEl("holdout").disabled)return;
  labResumeHideEvaluation();
  const file=labResumeEl("holdout").files[0];
  if(!literalExpFile(file,256*1024)){labResumeEl("status").textContent="Выберите отдельно закреплённый отложенный набор.";return;}
  const task=labResumeStart(x,file);if(!task)return;
  try{
    const raw=await exactReplayUTF8(file,256*1024);
    if(!labResumeActive(task))return;
    if(await servicePackSHA(raw)!==x.id.holdout_sha256)throw new Error();
    if(!labResumeActive(task))return;
    const reply=await labResumePost(task,{action:"lab_literal_experiment_verify",artifact_base64:x.base64,
      expected_artifact:x.pin,expected_plan:x.id.plan_sha256,expected_holdout:x.id.holdout_sha256,holdout_base64:servicePackBase64(raw)});
    const ev=reply?.evaluation;
    if(!galleryFields(reply,"evaluation,schema")||reply.schema!==1||
      !galleryFields(ev,"artifact_sha256,cases,correct,failed,holdout_sha256,plan_sha256,status,winner,wrong")||
      ev.artifact_sha256!==x.pin||ev.plan_sha256!==x.id.plan_sha256||ev.holdout_sha256!==x.id.holdout_sha256||
      ev.winner!==x.id.winner||!Number.isSafeInteger(ev.cases)||ev.cases<2||ev.cases>64||!literalExpCounts(ev,ev.cases)||
      ev.status!==(ev.correct===ev.cases?"passed":"not_passed"))throw new Error();
    if(!labResumeActive(task))return;
    labResumeEl("evaluation").textContent="Отложенные случаи: "+ev.cases+". Совпало: "+ev.correct+". Не совпало: "+ev.wrong+". Ошибок: "+ev.failed+". "+(ev.status==="passed"?"Все заданные ответы совпали.":"Есть несовпадения.");
    labResumeEl("evaluation").hidden=false;
    labResumeEl("status").textContent="Проверен только закреплённый вариант. Формула редактора не изменилась.";
  }catch{if(labResumeActive(task))labResumeEl("status").textContent="Отложенная проверка отклонена или не завершена. Новых итогов нет.";}
  finally{labResumeFinish(task);}
});

// Unlike replaying a candidate on a test suite, this view checks that one
// stock-pure materializer reproduces a separately reviewed local suite.
const materializationEl = name => el("lab-materialization-" + name);
const materializationPanel = materializationEl("panel"), materializationForm = materializationEl("form");
const materializationTools = el("compose-tools");
const materializationInput = materializationEl("input"), materializationCases = materializationEl("cases");
const materializationPlanPin = materializationEl("plan"), materializationInputPin = materializationEl("input-pin");
const materializationCasesPin = materializationEl("cases-pin"), materializationRun = materializationEl("run");
const materializationCancel = materializationEl("cancel"), materializationStatus = materializationEl("status");
const materializationResult = materializationEl("result");
const MATERIALIZATION_FILE_LIMIT = 256*1024;
let materializationPending = null;

function clearLabMaterialization(message = "", forget = false) {
  materializationPending?.controller.abort();
  materializationPending = null;
  if (forget) materializationForm.reset();
  materializationForm.removeAttribute("aria-busy");
  materializationRun.disabled = false;
  materializationCancel.disabled = true;
  materializationResult.hidden = true;
  materializationResult.textContent = "";
  materializationStatus.textContent = message;
}

for (const field of [materializationInput,materializationCases,materializationPlanPin,materializationInputPin,materializationCasesPin]) {
  field.addEventListener(field.type === "file" ? "change" : "input", () => clearLabMaterialization());
}
materializationCancel.addEventListener("click", () => clearLabMaterialization("Проверка отменена.",true));
const materializationDisclosure = new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null)) clearLabMaterialization("",true);
});
for (const details of [materializationPanel,materializationTools]) {
  materializationDisclosure.observe(details,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
}
window.addEventListener("hashchange",event => {
  if (new URL(event.newURL).hash !== "#compose") clearLabMaterialization("",true);
});
importer.addEventListener("change",() => clearLabMaterialization());
el("builtin-example").addEventListener("change",() => clearLabMaterialization());

function materializationFileAllowed(file) {
  return Boolean(file?.size) && file.size <= MATERIALIZATION_FILE_LIMIT;
}

materializationForm.addEventListener("submit",async event => {
  event.preventDefault();
  if (materializationPending || !materializationPanel.open || !materializationTools.open || location.hash !== "#compose") return;
  clearLabMaterialization();
  const source = formula.value, sample = inputs.value, stamp = revision;
  const inputFile = materializationInput.files[0], casesFile = materializationCases.files[0];
  const expectedPlan = materializationPlanPin.value, expectedInput = materializationInputPin.value;
  const expectedCases = materializationCasesPin.value;
  if (kirovMode || !source.trim() || !source.isWellFormed() || new Blob([source]).size > FORMULA_LIMIT ||
      ![expectedPlan,expectedInput,expectedCases].every(isReceiptPin) ||
      !materializationFileAllowed(inputFile) || !materializationFileAllowed(casesFile)) {
    materializationStatus.textContent = "Нужны формула, три SHA-256 и два непустых файла до 256 КиБ каждый. Запрос не отправлен.";
    return;
  }
  const controller = new AbortController(), run = {controller};
  materializationPending = run;
  materializationForm.setAttribute("aria-busy","true");
  materializationRun.disabled = true;
  materializationCancel.disabled = false;
  materializationStatus.textContent = "Сверяем точные байты двух файлов в браузере…";
  const active = () => materializationPending === run && !kirovMode && materializationPanel.open && materializationTools.open &&
    location.hash === "#compose" && stamp === revision && formula.value === source && inputs.value === sample &&
    materializationInput.files[0] === inputFile && materializationCases.files[0] === casesFile &&
    materializationPlanPin.value === expectedPlan && materializationInputPin.value === expectedInput &&
    materializationCasesPin.value === expectedCases;
  const timeout = window.setTimeout(() => {
    if (materializationPending === run) clearLabMaterialization("Проверка остановлена по времени.",true);
  },8000);
  const digest = async raw => Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",
    new TextEncoder().encode(raw))),byte => byte.toString(16).padStart(2,"0")).join("");
  try {
    let inputText, casesText;
    try {
      [inputText,casesText] = await Promise.all([
        exactReplayUTF8(inputFile,MATERIALIZATION_FILE_LIMIT),exactReplayUTF8(casesFile,MATERIALIZATION_FILE_LIMIT)
      ]);
    } catch {
      if (active()) materializationStatus.textContent = "Нужны два файла в точном UTF-8. Запрос не отправлен.";
      return;
    }
    if (!active()) return;
    const [inputHash,casesHash] = await Promise.all([digest(inputText),digest(casesText)]);
    if (!active()) return;
    if (inputHash !== expectedInput || casesHash !== expectedCases) {
      materializationStatus.textContent = (inputHash !== expectedInput ? "SHA-256 файла входных данных не совпал." :
        "SHA-256 файла ожидаемых тестов не совпал.") + " Запрос не отправлен.";
      return;
    }
    const body = JSON.stringify({action:"lab_verify_case_materialization",formula:source,inputs:inputText,cases:casesText,
      expected_plan:expectedPlan,expected_inputs:expectedInput,expected_cases:expectedCases});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      materializationStatus.textContent = "Исходник и файлы после экранирования превышают общий лимит 1 МиБ. Запрос не отправлен.";
      return;
    }
    materializationStatus.textContent = "Запускаем чистую формулу один раз в локальном Studio…";
    const response = await fetch("/api/authoring",{method:"POST",headers:{"Content-Type":"application/json"},
      body,credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:controller.signal});
    if (!active()) return;
    if (!response.ok || response.redirected || response.url !== new URL("/api/authoring",location.href).href) {
      materializationStatus.textContent = response.status === 409 ?
        "План или воспроизведённый набор не совпал. Отчёт не сформирован." :
        "Локальная проверка отклонена. Отчёт не сформирован.";
      return;
    }
    const raw = await response.text();
    if (!active()) return;
    if (raw.length > 1024) throw new Error();
    const result = JSON.parse(raw);
    if (!galleryFields(result,"case_count,schema,status") || result.schema !== 1 || result.status !== "reproduced" ||
        !Number.isSafeInteger(result.case_count) || result.case_count < 1 || result.case_count > 64) throw new Error();
    materializationResult.textContent = "Воспроизведено тестов: " + result.case_count + ".";
    materializationResult.hidden = false;
    materializationStatus.textContent = "Набор совпал с ожидаемым. Исходник и пример входов не изменены.";
    // The report contains only a count; do not hold the sent file selections.
    materializationInput.value = "";
    materializationCases.value = "";
  } catch {
    if (active()) materializationStatus.textContent = "Не удалось завершить локальную проверку. Отчёт не сформирован.";
  } finally {
    window.clearTimeout(timeout);
    if (materializationPending === run) {
      materializationPending = null;
      materializationForm.removeAttribute("aria-busy");
      materializationRun.disabled = false;
      materializationCancel.disabled = true;
    }
  }
});

const labPairForm = el("lab-pair-form");
const labPairRunButton = el("run-lab-pair");
const labPairStatus = el("lab-pair-status");
const labPairResult = el("lab-pair-result");
const labPairFields = Object.fromEntries(["incumbent", "candidate", "contract", "cases"].map((key) => [key, el("lab-pair-" + key)]));
let labPairInFlight = null;

function clearLabPair(message) {
  labPairInFlight?.abort();
  labPairInFlight = null;
  labPairRunButton.disabled = false;
  labPairResult.replaceChildren();
  labPairResult.hidden = true;
  labPairStatus.textContent = message;
}

labPairForm.addEventListener("input", () => clearLabPair("Поля изменены. Запусти сравнение ещё раз."));
const labPairSplit = el("lab-pair-split");
const labPairDetails = el("lab-pair-details");
const labPairSplitFields = el("lab-pair-split-fields");
const labPairPin = el("lab-pair-pin");
const labPairFresh = el("lab-pair-fresh");
const labPlanPin = (value) => typeof value === "string" && /^[0-9a-f]{64}$/.test(value);

function updateLabPairMode() {
  const split = labPairSplit.checked;
  labPairSplitFields.hidden = !split;
  labPairSplitFields.disabled = !split;
  labPairDetails.disabled = split;
  if (split) labPairDetails.checked = false;
  el("lab-pair-cases-label").textContent = split ? "Регрессионные тесты (JSON)" : "Тесты: входы и ожидаемые результаты (JSON)";
}
labPairSplit.addEventListener("change", updateLabPairMode);

function loadLabPairExample(split) {
  if ([...Object.values(labPairFields), labPairFresh, labPairPin].some((field) => field.value.trim()) &&
      !window.confirm("Заменить содержимое полей Lab встроенным примером?")) return;
  try {
    const sample = JSON.parse(el(split ? "lab-split-example" : "lab-editor-example").textContent);
    if (!Object.keys(labPairFields).every((key) => typeof sample[key] === "string") ||
        (split && (typeof sample.fresh !== "string" || !labPlanPin(sample.expected_incumbent_plan)))) throw new Error();
    for (const [key, field] of Object.entries(labPairFields)) field.value = sample[key];
    labPairFresh.value = split ? sample.fresh : "";
    labPairPin.value = split ? sample.expected_incumbent_plan : "";
    labPairSplit.checked = split;
    updateLabPairMode();
    clearLabPair("Пример загружен. Ничего не запускалось.");
  } catch {
    labPairStatus.textContent = "Не удалось открыть пример Lab.";
  }
}
el("load-lab-pair").addEventListener("click", () => loadLabPairExample(false));
el("load-lab-split").addEventListener("click", () => loadLabPairExample(true));

const historicalLabPins = [
  "frozen_sha256","contract_sha256","windows_sha256","cases_sha256",
  "incumbent_source_sha256","incumbent_plan_sha256","candidate_source_sha256","candidate_plan_sha256"
];

function historicalLabIdentity(value, status, tail, pins) {
  return galleryFields(value,["schema","status",...historicalLabPins,tail].sort().join(",")) &&
    value.schema === 1 && value.status === status &&
    historicalLabPins.every(k => isReceiptPin(pins?.[k]) && value[k] === pins[k]);
}

function historicalLabPreflight(value, pins) {
  if (!historicalLabIdentity(value,"historical_draft_windows_preflight","window_cases",pins)) throw new Error();
  const counts = value.window_cases;
  if (!Array.isArray(counts) || counts.length < 2 || counts.length > 4 ||
      !counts.every(n => Number.isSafeInteger(n) && n >= 1 && n <= 32) ||
      counts.reduce((a,b) => a+b,0) > 32) throw new Error();
  return counts.slice();
}

function historicalLabReport(value, pins, counts) {
  if (!historicalLabIdentity(value,"historical_draft_windows","windows",pins) ||
      !Array.isArray(counts) || counts.length < 2 || counts.length > 4 ||
      !counts.every(n => Number.isSafeInteger(n) && n >= 1 && n <= 32) ||
      counts.reduce((a,b) => a+b,0) > 32 ||
      !Array.isArray(value.windows) || value.windows.length !== counts.length) throw new Error();
  return value.windows.map((w,i) => {
    const n = counts[i];
    const count = x => Number.isSafeInteger(x) && x >= 0 && x <= n;
    if (!galleryFields(w,"comparison,cross_counts,window") || w.window !== i+1) throw new Error();
    const c = w.comparison;
    const m = w.cross_counts;
    if (!galleryFields(c,"candidate,cases,execution_disagreements,improvements,incumbent,output_disagreements,regressions,status") ||
        c.status !== "draft_comparison" || c.cases !== n ||
        ![c.output_disagreements,c.execution_disagreements,c.regressions,c.improvements].every(count) ||
        !Array.isArray(m) || m.length !== 3 ||
        !m.every(row => Array.isArray(row) && row.length === 3 && row.every(count))) throw new Error();
    const sides = ["incumbent","candidate"].map((name,j) => {
      const s = c[name];
      if (!galleryFields(s,"correct,failed,plan_hash,static_steps,status,wrong") ||
          s.status !== "draft" || s.plan_hash !== pins[name+"_plan_sha256"] ||
          !Number.isSafeInteger(s.static_steps) || s.static_steps < 0 || s.static_steps > 1024) throw new Error();
      const v = [s.correct,s.wrong,s.failed];
      if (!v.every(count) || v.reduce((a,b) => a+b,0) !== n ||
          v.some((x,k) => x !== (j ? m[0][k]+m[1][k]+m[2][k] : m[k][0]+m[k][1]+m[k][2]))) throw new Error();
      return v;
    });
    const mixed = m[0][2]+m[1][2]+m[2][0]+m[2][1];
    const distinctOutputsMin = m[0][1]+m[1][0];
    const distinctOutputsMax = distinctOutputsMin+m[1][1];
    if (c.improvements !== m[1][0]+m[2][0] || c.regressions !== m[0][1]+m[0][2] ||
        c.output_disagreements < distinctOutputsMin || c.output_disagreements > distinctOutputsMax ||
        c.execution_disagreements < mixed || c.execution_disagreements > mixed+m[2][2]) throw new Error();
    return {window:w.window,cases:n,sides,matrix:m.map(row => row.slice()),
      improvements:c.improvements,regressions:c.regressions};
  });
}

function renderHistoricalLabPreflight(counts) {
  const list = document.createElement("ul");
  counts.forEach((n,i) => {
    const row = document.createElement("li");
    row.textContent = "Окно " + (i+1) + ": запланировано случаев — " + n + ".";
    list.append(row);
  });
  return list;
}

function renderHistoricalLabWindows(windows) {
  const fragment = document.createDocumentFragment();
  const labels = ["Верно","Неверно","Сбой"];
  const short = ["Верно","Неверно","Сбой"];
  for (const w of windows) {
    const section = document.createElement("section");
    const title = document.createElement("h4");
    title.textContent = "Окно " + w.window;
    const summary = document.createElement("p");
    const side = a => labels.map((label,i) => label.toLowerCase() + " " + a[i]).join(", ");
    summary.textContent = "Случаев: " + w.cases + ". Текущая: " + side(w.sides[0]) +
      ". Новая: " + side(w.sides[1]) + ". Улучшений: " + w.improvements + "; регрессий: " + w.regressions + ".";
    const table = document.createElement("table");
    const caption = document.createElement("caption");
    caption.textContent = "Строки: текущая формула. Столбцы: новая.";
    const head = document.createElement("thead"), h = document.createElement("tr");
    h.append(document.createElement("td"));
    for (const label of short) {
      const col = document.createElement("th");
      col.scope = "col";
      col.textContent = label;
      h.append(col);
    }
    head.append(h);
    const body = document.createElement("tbody");
    w.matrix.forEach((row,i) => {
      const tr = document.createElement("tr"), label = document.createElement("th");
      label.scope = "row";
      label.textContent = short[i];
      tr.append(label);
      for (const x of row) {
        const td = document.createElement("td");
        td.textContent = String(x);
        tr.append(td);
      }
      body.append(tr);
    });
    table.append(caption,head,body);
    section.append(title,summary,table);
    fragment.append(section);
  }
  return fragment;
}

const historicalLabEl = name => el("lab-historical-" + name);
// Hoisted guard: existing editor initialization can cancel before this panel is ready.
var historicalLabForm = historicalLabEl("form");
const historicalLabPanel = historicalLabEl("panel");
const historicalLabTools = el("compose-tools");
const historicalLabRoles = [["frozen",8],["contract",64],["windows",32],["cases",256],["incumbent",256],["candidate",256]];
let historicalLabGeneration = 0;
let historicalLabOwner = null;
let historicalLabVerified = null;

function historicalLabControls() {
  historicalLabEl("preflight").disabled = historicalLabOwner !== null;
  historicalLabEl("run").disabled = historicalLabOwner !== null || !historicalLabVerified;
  historicalLabEl("cancel").disabled = historicalLabOwner === null && !historicalLabVerified;
  if (historicalLabOwner) historicalLabForm.setAttribute("aria-busy","true");
  else historicalLabForm.removeAttribute("aria-busy");
}

function retireHistoricalLab(message = "", forget = false) {
  // This function is called from existing editor/workspace invalidations.
  if (!historicalLabForm) return;
  historicalLabGeneration++;
  historicalLabOwner?.abort();
  historicalLabOwner = null;
  historicalLabVerified = null;
  if (forget) historicalLabForm.reset();
  const result = historicalLabEl("result");
  result.hidden = true;
  result.replaceChildren();
  historicalLabEl("status").textContent = message;
  historicalLabControls();
}

function historicalLabSelection() {
  if (!historicalLabPanel.open || !historicalLabTools.open || location.hash !== "#compose" || kirovMode) return null;
  const files = {}, pins = {};
  for (const [role,cap] of historicalLabRoles) {
    const f = historicalLabEl(role).files[0];
    const pin = historicalLabEl(role+"-pin").value;
    if (!f || !f.size || f.size > cap*1024 || !isReceiptPin(pin)) return null;
    files[role] = f;
    if (role === "incumbent" || role === "candidate") {
      const plan = historicalLabEl(role+"-plan").value;
      if (!isReceiptPin(plan)) return null;
      pins[role+"_source_sha256"] = pin;
      pins[role+"_plan_sha256"] = plan;
    } else {
      pins[role+"_sha256"] = pin;
    }
  }
  return {files,pins,stamp:revision,source:formula.value,sample:inputs.value,hash:location.hash};
}

function historicalLabSame(a,b) {
  return !!a && !!b && a.stamp === b.stamp && a.source === b.source && a.sample === b.sample && a.hash === b.hash &&
    historicalLabRoles.every(([role]) => a.files[role] === b.files[role]) &&
    historicalLabPins.every(key => a.pins[key] === b.pins[key]);
}

async function runHistoricalLab(execute) {
  if (historicalLabOwner) return;
  const selection = historicalLabSelection();
  const reviewed = historicalLabVerified;
  if (!selection || execute && (!reviewed || !historicalLabSame(selection,reviewed.selection))) {
    retireHistoricalLab("Нужны шесть файлов, ожидаемые SHA-256 и проверка текущего набора перед запуском.");
    return;
  }
  retireHistoricalLab();
  const generation = historicalLabGeneration;
  const controller = new AbortController();
  historicalLabOwner = controller;
  historicalLabControls();
  const active = () => historicalLabOwner === controller && historicalLabGeneration === generation &&
    !controller.signal.aborted && historicalLabSame(selection,historicalLabSelection());
  const timeout = window.setTimeout(() => {
    if (historicalLabOwner === controller) retireHistoricalLab("Запрос остановлен по времени. Отчёт не принят.",true);
  },12000);
  const status = historicalLabEl("status"), result = historicalLabEl("result");
  status.textContent = execute ? "Сверяем шесть выбранных файлов…" : "Сверяем пять файлов. Тесты не читаются…";
  try {
    const body = {action:execute ? "lab_run_historical_windows" : "lab_preflight_historical_windows",
      cases_sha256:selection.pins.cases_sha256};
    for (const [role,cap] of historicalLabRoles) {
      if (!execute && role === "cases") continue;
      if (!active()) return;
      const text = await exactReplayUTF8(selection.files[role],cap*1024);
      if (!active()) return;
      const hash = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(text));
      if (!active()) return;
      const hex = Array.from(new Uint8Array(hash),x => x.toString(16).padStart(2,"0")).join("");
      if (role === "incumbent" || role === "candidate") {
        const expected = selection.pins[role+"_source_sha256"];
        if (hex !== expected) throw new Error();
        body[role] = {source:text,source_sha256:expected,plan_sha256:selection.pins[role+"_plan_sha256"]};
      } else {
        const key = role+"_sha256";
        if (hex !== selection.pins[key]) throw new Error();
        body[role] = text;
        body[key] = selection.pins[key];
      }
    }
    const raw = JSON.stringify(body);
    if (new TextEncoder().encode(raw).length > REQUEST_LIMIT) {
      status.textContent = "После экранирования запрос превышает 1 МиБ. Ничего не отправлено.";
      return;
    }
    if (!active()) return;
    status.textContent = execute ? "Сравниваем формулы по окнам в локальной Studio…" : "Проверяем планы и окна без запуска…";
    const response = await fetch("/api/authoring",{
      method:"POST",headers:{"Content-Type":"application/json"},body:raw,
      credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",signal:controller.signal
    });
    if (!active()) return;
    if (response.redirected || response.url !== new URL("/api/authoring",location.href).href) throw new Error();
    const reply = await readGalleryReply(response,16*1024);
    if (!active()) return;
    if (execute) {
      const windows = historicalLabReport(reply,selection.pins,reviewed.counts);
      result.replaceChildren(renderHistoricalLabWindows(windows));
      historicalLabForm.reset(); // No retained files after a successful explicit run.
      status.textContent = "Сравнение завершено. Итоги показаны отдельно по каждому окну.";
    } else {
      const counts = historicalLabPreflight(reply,selection.pins);
      historicalLabVerified = {selection,counts};
      result.replaceChildren(renderHistoricalLabPreflight(counts));
      status.textContent = "Планы и окна проверены. Файл тестов будет сверён только при запуске.";
    }
    result.hidden = false;
    if (execute) result.focus();
  } catch {
    if (active()) status.textContent = "Файлы или проверка не совпали с ожидаемыми условиями. Отчёт не принят.";
  } finally {
    window.clearTimeout(timeout);
    if (historicalLabOwner === controller) {
      historicalLabOwner = null;
      historicalLabControls();
    }
  }
}

historicalLabForm.addEventListener("submit",event => event.preventDefault());
for (const type of ["input","change"]) historicalLabForm.addEventListener(type,() => retireHistoricalLab());
historicalLabEl("preflight").addEventListener("click",() => void runHistoricalLab(false));
historicalLabEl("run").addEventListener("click",() => void runHistoricalLab(true));
historicalLabEl("cancel").addEventListener("click",() => retireHistoricalLab("Проверка отменена.",true));
const historicalLabDisclosure = new MutationObserver(changes => {
  if (changes.some(change => change.oldValue !== null)) retireHistoricalLab("",true);
});
for (const panel of [historicalLabPanel,historicalLabTools]) {
  historicalLabDisclosure.observe(panel,{attributes:true,attributeFilter:["open"],attributeOldValue:true});
}
window.addEventListener("hashchange",() => retireHistoricalLab("",true));
for (const field of [formula,inputs,importer,el("builtin-example")]) {
  field.addEventListener("input",() => retireHistoricalLab());
  field.addEventListener("change",() => retireHistoricalLab());
}
// IDs are present in this editor; resolve DOM nodes directly without depending
// on sibling controllers' initialization order.
for (const id of ["lab-materialization-form","lab-pair-form","lab-replay-form","lab-behavior-form","lab-tune-form"]) {
  el(id).addEventListener("submit",() => retireHistoricalLab(),true);
}
historicalLabControls();

function labSplitResults(report, pin) {
  if (report?.status !== "draft_split_comparison") throw new Error();
  let candidatePin;
  const section = (label, item) => {
    const n = item?.cases;
    const count = (v) => Number.isSafeInteger(v) && v >= 0 && v <= n;
    const a = item?.incumbent, b = item?.candidate;
    if (item?.status !== "draft_comparison" || !Number.isSafeInteger(n) || n < 1 || n > 64 ||
        !count(item.regressions) || !count(item.improvements) || a?.plan_hash !== pin ||
        !labPlanPin(b?.plan_hash) || (candidatePin !== undefined && candidatePin !== b.plan_hash)) throw new Error();
    candidatePin = b.plan_hash;
    for (const side of [a, b]) {
      if (side.status !== "draft" || ![side.correct, side.wrong, side.failed].every(count) ||
          side.correct + side.wrong + side.failed !== n) throw new Error();
    }
    const entry = document.createElement("li");
    const title = document.createElement("strong");
    title.textContent = label;
    const body = document.createElement("p");
    body.textContent = "Тестов: " + n + " · текущая: " + a.correct + " верно, " + a.wrong + " неверно, " + a.failed +
      " ошибок выполнения · новая: " + b.correct + " верно, " + b.wrong + " неверно, " + b.failed +
      " ошибок выполнения · исправлено: " + item.improvements + " · новых ошибок: " + item.regressions;
    entry.append(title, body);
    return entry;
  };
  const previous = section("Регрессионные тесты", report.regression);
  const fresh = section("Новые тесты", report.fresh);
  if (report.regression.cases + report.fresh.cases > 64) throw new Error();
  const plans = document.createElement("li");
  plans.append("Текущий план: ", code(pin), " · новый план: ", code(candidatePin));
  return [previous, fresh, plans];
}

function labCaseDetails(rows, count) {
  if (!Array.isArray(rows) || rows.length > count) throw new Error();
  let previous = -1;
  return rows.map((row) => {
    const i = row?.case_index;
    if (!Number.isSafeInteger(i) || i <= previous || i >= count) throw new Error();
    previous = i;
    const side = (name) => {
      const state = row[name];
      const fields = row[name + "_wrong_outputs"];
      const error = row[name + "_code"];
      if (state === "correct" && fields === undefined && error === undefined) return "верно";
      if (state === "wrong" && error === undefined && Array.isArray(fields) && fields.length > 0 &&
          fields.length <= 128 && fields.every((field) => typeof field === "string" && /^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(field))) {
        return "неверные выходы: " + fields.join(", ");
      }
      if (state === "failed" && fields === undefined &&
          ["invalid_input", "limit", "source_unavailable", "conflict", "failed"].includes(error)) {
        return "ошибка: " + error;
      }
      throw new Error();
    };
    const result = document.createElement("li");
    result.textContent = "Тест " + (i + 1) + " · текущая: " + side("incumbent") + " · новая: " + side("candidate");
    return result;
  });
}

labPairForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  clearLabPair("");
  const payload = {};
  for (const [key, editor] of Object.entries(labPairFields)) {
    const bound = key === "contract" ? 64 * 1024 : key === "cases" ? INPUT_LIMIT : FORMULA_LIMIT;
    if (!editor.value.trim() || new Blob([editor.value]).size > bound) {
      labPairStatus.textContent = "Заполни поле или сократи слишком большой документ.";
      editor.focus();
      return;
    }
    payload[key] = editor.value; // Keep int64 tokens as raw text.
  }
  const split = labPairSplit.checked;
  const detailed = !split && labPairDetails.checked;
  if (split) {
    if (!labPlanPin(labPairPin.value) || !labPairFresh.value.trim() || new Blob([labPairFresh.value]).size > INPUT_LIMIT) {
      labPairStatus.textContent = "Укажи SHA-256 текущего плана и новый набор тестов допустимого размера.";
      (labPlanPin(labPairPin.value) ? labPairFresh : labPairPin).focus();
      return;
    }
    payload.expected_incumbent_plan = labPairPin.value;
    payload.fresh = labPairFresh.value;
  } else if (detailed) payload.details = true;
  const body = JSON.stringify(payload);
  if (new Blob([body]).size > REQUEST_LIMIT) {
    labPairStatus.textContent = "Оба черновика и тесты вместе должны занимать не более 1 МиБ.";
    return;
  }
  const active = new AbortController();
  labPairInFlight = active;
  const timeout = window.setTimeout(() => active.abort(), 9000);
  labPairRunButton.disabled = true;
  labPairStatus.textContent = "Сравнение выполняется…";
  try {
    const reply = await fetch("/api/lab-compare", {
      method: "POST", body, headers: {"Content-Type": "application/json"},
      credentials: "same-origin", redirect: "error", signal: active.signal,
    });
    const data = await reply.json();
    if (labPairInFlight !== active) return;
    if (!reply.ok) {
      labPairStatus.textContent = "Lab отклонил сравнение: " + describeError(data?.error ?? {});
      return;
    }
    const r = data?.report;
    if (split) {
      if (data?.schema !== 1) throw new Error();
      labPairResult.replaceChildren(...labSplitResults(r, payload.expected_incumbent_plan));
      labPairResult.hidden = false;
      labPairStatus.textContent = "Наборы проверены раздельно. Ни одна формула не применена.";
      return;
    }
    const c = r?.comparison;
    if (data?.schema !== 1 || c?.status !== "draft_comparison" || !Number.isSafeInteger(c.cases) ||
        c.cases < 1 || c.cases > 64 ||
        [c?.improvements, c?.regressions, ...(detailed ? [] : [r?.paired_successes])].some((n) => !Number.isSafeInteger(n) || n < 0 || n > c.cases)) throw new Error();
    const show = (label, side, counters) => {
      const counts = [side?.correct, side?.wrong, side?.failed, detailed ? 0 : counters?.native_calls];
      if (counts.some((n) => !Number.isSafeInteger(n) || n < 0) ||
          counts[0] + counts[1] + counts[2] !== c.cases ||
          typeof side.plan_hash !== "string" || !/^[0-9a-f]{64}$/.test(side.plan_hash)) throw new Error();
      const node = document.createElement("li");
      node.append(label + ": " + counts[0] + " из " + c.cases + " · ошибок выполнения: " + counts[2] +
        (detailed ? "" : " · вызовов атомов: " + counts[3]) + " · план ", code(side.plan_hash));
      return node;
    };
    const changes = document.createElement("li");
    changes.textContent = "Исправлено: " + c.improvements + " · новых ошибок: " + c.regressions +
      (detailed ? "" : " · пар завершившихся расчётов: " + r.paired_successes);
    labPairResult.replaceChildren(show("Текущая формула", c.incumbent, r.incumbent_counters),
      show("Новая формула", c.candidate, r.candidate_counters), changes,
      ...(detailed ? labCaseDetails(r.differences, c.cases) : []));
    labPairResult.hidden = false;
    labPairStatus.textContent = "Сравнение завершено. Ни одна формула не применена.";
  } catch {
    if (labPairInFlight === active) labPairStatus.textContent = active.signal.aborted
      ? "Не удалось завершить сравнение вовремя." : "Не удалось прочитать результат Lab.";
  } finally {
    window.clearTimeout(timeout);
    if (labPairInFlight === active) {
      labPairInFlight = null;
      labPairRunButton.disabled = false;
    }
  }
});

(() => {
  const form = el("lab-tune-form"), run = el("lab-tune-run"), status = el("lab-tune-status");
  const rows = el("lab-tune-result"), draft = el("lab-tune-draft"), documentText = el("lab-tune-document");
  const copyStatus = el("lab-tune-copy-status");
  const fields = {
    incumbent:el("lab-tune-incumbent"), request:el("lab-tune-request"),
    expected_file:el("lab-tune-file"), expected_incumbent_plan:el("lab-tune-plan"),
  };
  let pending;
  function clear(message) {
    pending?.abort();
    pending = null;
    run.disabled = false;
    rows.hidden = draft.hidden = true;
    rows.replaceChildren();
    documentText.value = "";
    el("lab-tune-draft-plan").textContent = "";
    copyStatus.textContent = "";
    status.textContent = message;
  }
  form.addEventListener("input", () => clear("Поля изменены. Запустите проверку снова."));
  el("lab-tune-load").addEventListener("click", () => {
    if (Object.values(fields).some(field => field.value.trim()) &&
        !window.confirm("Заменить поля Lab встроенным примером?")) return;
    try {
      const example = JSON.parse(el("lab-tune-example").textContent);
      if (!Object.keys(fields).every(k => typeof example[k] === "string")) throw new Error();
      for (const [key, field] of Object.entries(fields)) field.value = example[key];
      clear("Пример загружен. Проверка не запускалась.");
    } catch {
      clear("Не удалось открыть пример порога.");
    }
  });
  el("lab-tune-copy").addEventListener("click", async () => {
    const current = documentText.value;
    if (draft.hidden || !current) return;
    try {
      await navigator.clipboard.writeText(current);
      if (!draft.hidden && documentText.value === current) copyStatus.textContent = "Черновик скопирован.";
    } catch {
      if (draft.hidden || documentText.value !== current) return;
      documentText.focus();
      documentText.select();
      copyStatus.textContent = "Текст выделен. Скопируйте его обычной командой.";
    }
  });
  const statuses = {
    review_only: "Найден черновик для проверки. Формула не заменена.",
    no_improvement: "На заданных примерах улучшения не найдено.",
    ambiguous: "Несколько вариантов дали одинаковое лучшее улучшение. Черновик не выбран.",
  };
  form.addEventListener("submit", async event => {
    event.preventDefault();
    clear("");
    const payload = {action:"lab_tune_int"};
    for (const [key,field] of Object.entries(fields)) payload[key] = field.value;
    if (!labPlanPin(payload.expected_file) || !labPlanPin(payload.expected_incumbent_plan) ||
        new Blob([payload.incumbent]).size > FORMULA_LIMIT || new Blob([payload.request]).size > INPUT_LIMIT) {
      status.textContent = "Проверьте SHA-256 и размер документов.";
      return;
    }
    const body = JSON.stringify(payload);
    if (new Blob([body]).size > REQUEST_LIMIT) {
      status.textContent = "Запрос должен занимать не более 1 МиБ.";
      return;
    }
    const active = new AbortController();
    pending = active;
    run.disabled = true;
    status.textContent = "Проверяем заданные варианты…";
    const timeout = window.setTimeout(() => active.abort(), 9000);
    try {
      const response = await fetch("/api/authoring", {method:"POST", headers:{"Content-Type":"application/json"},
        body, credentials:"same-origin", redirect:"error", signal:active.signal});
      const data = await response.json();
      if (pending !== active) return;
      if (!response.ok) {
        status.textContent = data?.error?.code === "conflict" ? "Исходник или план не совпадает с указанным SHA-256." :
          "Lab отклонил проверку: " + describeError(data?.error ?? {});
        return;
      }
      const n = data?.cases;
      const bounded = x => Number.isSafeInteger(x) && x >= 0 && x <= n;
      const validTrial = t => typeof t?.value === "string" && isSampleInt64(t.value) && labPlanPin(t.plan_hash) &&
        [t.correct,t.failed,t.regressions,t.improvements].every(bounded) && t.correct + t.failed <= n;
      if (data?.schema !== 1 || !Object.hasOwn(statuses,data.status) ||
          data.incumbent_plan !== payload.expected_incumbent_plan || !Number.isSafeInteger(n) || n < 1 || n > 64 ||
          !Array.isArray(data.trials) || data.trials.length < 1 || data.trials.length > 16 ||
          data.trial_count !== data.trials.length || !data.trials.every(validTrial) ||
          new Set(data.trials.map(t=>t.value)).size !== data.trials.length) throw new Error();
      const chosen = data.status === "review_only";
      if (chosen ? (!validTrial(data.selected) || typeof data.document !== "string" || !data.document ||
          new Blob([data.document]).size > FORMULA_LIMIT ||
          !data.trials.some(t => ["value","plan_hash","correct","failed","regressions","improvements"].every(k => t[k] === data.selected[k])))
          : (data.document !== undefined || data.selected !== undefined)) throw new Error();
      const rendered = data.trials.map(t => {
        const li = document.createElement("li");
        li.append(code(t.value), " · верно: " + t.correct + " из " + n + " · ошибок выполнения: " + t.failed +
          " · регрессий: " + t.regressions + " · улучшений: " + t.improvements +
          (chosen && data.selected.value === t.value ? " · выбран для проверки" : ""));
        return li;
      });
      rows.replaceChildren(...rendered);
      rows.hidden = false;
      if (chosen) {
        documentText.value = data.document;
        el("lab-tune-draft-plan").textContent = data.selected.plan_hash;
        draft.hidden = false;
      }
      status.textContent = statuses[data.status];
    } catch {
      if (pending === active) status.textContent = "Не удалось получить проверенный результат Lab.";
    } finally {
      window.clearTimeout(timeout);
      if (pending === active) {
        pending = null;
        run.disabled = false;
      }
    }
  });
})();

const sampleForm = el("sample-form");
const sampleFields = el("sample-fields");
const sampleBuilderStatus = el("sample-builder-status");
const sampleBuilderError = el("sample-builder-error");
const sampleSchemaGuide = el("sample-schema-guide");
const sampleSchemaPorts = el("sample-schema-ports");
const sampleTypeExamples = new Map([
  ["string", '"example"'],
  ["bool", "true"],
  ["int64", "9223372036854775807"],
  ["object", '{"id":"example"}'],
  ["array", '["example",0]'],
  ["records", '[{"id":"example"}]'],
  ["money", '{"currency":"USD","minor":0}'],
  ["null", "null"],
]);
const formSampleKinds = new Set(["string", "bool", "int64", "money"]);
let sampleFormula = null;
let sampleControls = [];
let sampleFieldRevision = 0;
sampleForm.addEventListener("input", (event) => {
  sampleFieldRevision++;
  const changed = sampleControls.find(({field}) => field === event.target);
  if (changed) changed.seedText = undefined;
});

function sampleError(message = "") {
  sampleBuilderError.textContent = message;
  sampleBuilderError.hidden = message === "";
}

function resetSampleBuilder() {
  sampleFormula = null;
  sampleControls = [];
  sampleFields.replaceChildren();
  sampleForm.hidden = true;
  sampleSchemaGuide.hidden = true;
  sampleSchemaPorts.replaceChildren();
  sampleBuilderStatus.textContent = "";
  sampleError();
}

function loadSamplePorts(ports) {
  if (sampleFormula === formula.value) return;
  resetSampleBuilder();
  sampleFormula = formula.value;
  const entries = Object.entries(ports);
  if (entries.some(([, kind]) => !formSampleKinds.has(kind))) {
    sampleBuilderStatus.textContent = "This formula has an input type the sample builder does not support. Use Sample inputs JSON to enter the complete object.";
    for (const [port, kind] of entries) {
      const row = document.createElement("div");
      const term = document.createElement("dt");
      term.textContent = port;
      const type = document.createElement("dd");
      type.append(code(kind));
      const example = sampleTypeExamples.get(kind);
      if (example !== undefined) type.append(document.createTextNode(" · Example: "), code(example));
      row.append(term, type);
      sampleSchemaPorts.append(row);
    }
    sampleSchemaGuide.hidden = false;
    return;
  }
  let hasInt = false;
  for (const [port, kind] of entries) {
    const holder = document.createElement("div");
    holder.className = "author-field";
    const label = document.createElement("label");
    let currency = null;
    const field = document.createElement(kind === "bool" ? "select" : kind === "string" ? "textarea" : "input");
    field.id = "sample-port-" + sampleControls.length;
    label.htmlFor = field.id;
    label.textContent = "Sample " + port + (kind === "money" ? " (minor units)" : " (" + kind + ")");
    if (kind === "money") {
      currency = document.createElement("input");
      currency.type = "text";
      currency.id = field.id + "-currency";
      currency.autocomplete = "off";
      currency.maxLength = 3;
      currency.spellcheck = false;
      currency.placeholder = "USD";
      const currencyLabel = document.createElement("label");
      currencyLabel.htmlFor = currency.id;
      currencyLabel.textContent = "Sample " + port + " (currency)";
      holder.append(currencyLabel, currency);
    }
    if (kind === "bool") {
      addOption(field, "false", "false");
      addOption(field, "true", "true");
    } else if (kind === "int64" || kind === "money") {
      hasInt = true;
      field.type = "text";
      field.maxLength = 20;
      field.inputMode = "text";
      field.autocomplete = "off";
      field.setAttribute("aria-describedby", "sample-int-help");
    } else {
      field.rows = 2;
      field.maxLength = INPUT_LIMIT;
    }
    field.spellcheck = false;
    holder.append(label, field);
    sampleFields.append(holder);
    sampleControls.push({port, kind, field, currency});
  }
  el("sample-int-help").hidden = !hasInt;
  sampleForm.hidden = false;
  if (entries.length === 0) sampleBuilderStatus.textContent = "This formula needs no sample values. Applying writes an empty object.";
}

el("focus-raw-sample").addEventListener("click", () => {
  if (sampleSchemaGuide.hidden || sampleFormula !== formula.value) return;
  inputs.focus();
});

function isSampleInt64(text) {
  if (text.trim() !== text || !/^(0|-?[1-9][0-9]{0,18})$/.test(text)) return false;
  const negative = text.startsWith("-");
  const magnitude = negative ? text.slice(1) : text;
  const maximum = negative ? "9223372036854775808" : "9223372036854775807";
  return magnitude.length < maximum.length || (magnitude.length === maximum.length && magnitude <= maximum);
}

function fillTypedSampleValues(values) {
  if (sampleFormula !== formula.value || sampleForm.hidden || !values ||
      typeof values !== "object" || Array.isArray(values) ||
      Object.keys(values).length !== sampleControls.length) throw new Error();
  const rows = sampleControls.map(({port, kind}) => {
    const row = Object.hasOwn(values, port) ? values[port] : null;
    if (!row || typeof row.value !== "string" ||
        Object.keys(row).length !== (kind === "money" ? 2 : 1) ||
        (kind === "bool" && row.value !== "true" && row.value !== "false") ||
        (kind === "int64" && !isSampleInt64(row.value)) ||
        (kind === "money" && (typeof row.currency !== "string" || sampleMoneyJSON(row.currency, row.value) === null))) throw new Error();
    return row;
  });
  for (const [i, control] of sampleControls.entries()) {
    control.field.value = rows[i].value;
    if (control.kind === "string") {
      // Textareas normalize carriage returns. Preserve unedited source text.
      control.seedText = rows[i].value;
      control.seedDisplay = control.field.value;
    }
    if (control.currency) control.currency.value = rows[i].currency;
  }
  sampleBuilderStatus.textContent = "Sample loaded from JSON. No steps ran.";
}

function sampleMoneyJSON(currency, minor) {
  if (currency.length !== 3 || !/^[A-Z]{3}$/.test(currency) || !isSampleInt64(minor)) return null;
  return '{"currency":' + JSON.stringify(currency) + ',"minor":' + minor + '}';
}

sampleForm.addEventListener("submit", (event) => {
  event.preventDefault();
  if (sampleForm.hidden || sampleFormula !== formula.value) return;
  sampleError();
  const lines = [];
  let size = 4;
  for (const {port, kind, field, currency, seedText, seedDisplay} of sampleControls) {
    const value = kind === "string" && seedText !== undefined && field.value === seedDisplay ? seedText : field.value;
    if ((kind === "int64" || kind === "money") && !isSampleInt64(value)) {
      sampleError("Enter a valid int64 decimal for " + port + ". Sample inputs were not changed.");
      field.focus();
      return;
    }
    if (kind === "bool" && value !== "true" && value !== "false") {
      sampleError("Choose true or false for " + port + ". Sample inputs were not changed.");
      field.focus();
      return;
    }
    let encoded = kind === "string" ? JSON.stringify(value) : value;
    if (kind === "money") {
      encoded = sampleMoneyJSON(currency.value, value);
      if (encoded === null) {
        sampleError("Enter a three-letter uppercase currency code for " + port + ". Sample inputs were not changed.");
        currency.focus();
        return;
      }
    }
    const line = "  " + JSON.stringify(port) + ": " + encoded;
    size += new Blob([line]).size + (lines.length > 0 ? 2 : 0);
    if (size > INPUT_LIMIT) {
      sampleError("The generated sample exceeds 512 KiB. Sample inputs were not changed.");
      return;
    }
    lines.push(line);
  }
  const candidate = lines.length ? "{\n" + lines.join(",\n") + "\n}" : "{}";
  cancelAuthoring();
  cancelCurrent();
  clearReceiptInspection();
  inputs.value = candidate;
  sampleBuilderStatus.textContent = "Typed sample applied.";
  status.textContent = "Sample updated. Run Preview to see the result.";
});

function clearMixedInt64() {
  mixedIntReview = null;
  mixedIntForm.hidden = true;
  mixedIntApply.disabled = true;
  mixedIntValue.disabled = true;
  mixedIntValue.value = "";
  mixedIntPort.replaceChildren();
  mixedIntStatus.textContent = "";
}

function mixedIntOnPlainSample() {
  return !kirovMode && !localDocumentStaged && !gpxFileOverlay && !epubStaged && !jpegStage &&
    !srtStage && !stereoStage && !wavMonoOverlay && !pngPairStaged && !listingJPEGOverlay && !kirovPrivateOverlay;
}

function mixedIntCurrent(review) {
  return !!review && mixedIntReview === review && inspectedPin === review.inspection &&
    currentInspectedPin(review.inspection) && mixedIntOnPlainSample() && !mixedIntForm.hidden;
}

function armMixedInt64(data,ticket,request,stamp) {
  clearMixedInt64();
  if (controller !== request || request.signal.aborted || !ticket || inspectedPin?.source !== ticket.source ||
      inspectedPin?.stamp !== stamp || !currentInspectedPin(inspectedPin) || !mixedIntOnPlainSample() ||
      !isPortMap(data.graph?.inputs) || new Blob([ticket.inputs]).size > INPUT_LIMIT) return;
  const entries = Object.entries(data.graph.inputs);
  if (entries.length > 128 || !entries.some(([,kind])=>["array","records","object","null"].includes(kind))) return;
  const ports = new Set(entries.filter(([name,kind])=>kind === "int64" && STARTER_ID.test(name)).map(([name])=>name));
  if (!ports.size) return;
  mixedIntReview = {inspection:inspectedPin,ports};
  addOption(mixedIntPort,"","Выберите поле");
  for (const name of ports) addOption(mixedIntPort,name,name);
  mixedIntForm.hidden = false;
}

function existingInt64Span(sample,name) {
  const span = exactObjectMemberSpan(sample,name,null);
  if (!isSampleInt64(sample.slice(span.start,span.end))) throw new Error();
  return span;
}

mixedIntPort.addEventListener("change", () => {
  mixedIntValue.value = "";
  mixedIntValue.disabled = true;
  mixedIntApply.disabled = true;
  mixedIntStatus.textContent = "";
  const r = mixedIntReview, name = mixedIntPort.value;
  if (!mixedIntCurrent(r) || !r.ports.has(name)) return;
  try {
    const sample = r.inspection.inputs, span = existingInt64Span(sample,name);
    mixedIntValue.value = sample.slice(span.start,span.end);
    mixedIntValue.disabled = false;
    mixedIntApply.disabled = false;
  } catch {
    mixedIntStatus.textContent = "Выбранное поле должно уже содержать одно целое int64 без дублей. JSON не изменён.";
  }
});

mixedIntForm.addEventListener("submit", event => {
  event.preventDefault();
  const r = mixedIntReview, name = mixedIntPort.value, value = mixedIntValue.value;
  if (mixedIntApply.disabled || !mixedIntCurrent(r) || !r.ports.has(name)) return;
  if (!isSampleInt64(value)) {
    mixedIntStatus.textContent = "Введите целое int64 в десятичной записи. JSON не изменён.";
    mixedIntValue.focus();
    return;
  }
  let candidate;
  try {
    const sample = r.inspection.inputs, span = existingInt64Span(sample,name);
    if (sample.slice(span.start,span.end) === value) {
      mixedIntStatus.textContent = "Число не изменилось.";
      return;
    }
    candidate = sample.slice(0,span.start) + value + sample.slice(span.end);
    if (new Blob([candidate]).size > INPUT_LIMIT) throw new Error();
  } catch {
    mixedIntStatus.textContent = "Не удалось безопасно заменить число. JSON не изменён.";
    return;
  }
  inputs.value = candidate;
  inputs.dispatchEvent(new Event("input",{bubbles:true}));
  mixedIntStatus.textContent = "Одно число заменено. Остальной JSON сохранён без изменений. Формула не запускалась.";
});
window.addEventListener("hashchange",clearMixedInt64);

const receiptInspectForm = el("receipt-inspect-form");
const receiptProfile = el("receipt-profile");
const receiptArtifactFile = el("receipt-artifact-file");
const receiptArtifactPin = el("receipt-artifact-pin");
const receiptFile = el("receipt-evidence-file");
const receiptPin = el("receipt-evidence-pin");
const receiptInspectStatus = el("receipt-inspect-status");
const receiptInspectError = el("receipt-inspect-error");
const receiptEvidence = el("receipt-evidence");
const receiptFacts = el("receipt-facts");
const receiptLoad = el("receipt-load");
const RECEIPT_DRAFT_LIMIT = 64 * 1024;
const RECEIPT_FILE_LIMIT = 4 * 1024;
const RECEIPT_PROFILES = new Map([["inspect_guarded_pair", "Guarded pair"], ["inspect_fanout", "Fanout"],
  ["inspect_expression", "Backward expression"]]);
let receiptRequest = null;
let checkedReceipt = null;

function clearReceiptInspection() {
  if (receiptRequest !== null) receiptRequest.abort();
  receiptRequest = null;
  checkedReceipt = null;
  receiptInspectForm.removeAttribute("aria-busy");
  receiptInspectStatus.textContent = "";
  receiptInspectError.textContent = "";
  receiptInspectError.hidden = true;
  receiptEvidence.hidden = true;
  receiptFacts.replaceChildren();
}

function receiptProblem(message) {
  receiptInspectStatus.textContent = "";
  receiptInspectError.textContent = message;
  receiptInspectError.hidden = false;
}

function isReceiptPin(pin) {
  return typeof pin === "string" && pin.length === 64 && /^[0-9a-f]+$/.test(pin);
}

async function encodeReceiptFile(file) {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = "";
  for (let i = 0; i < bytes.length; i += 4096) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 4096));
  }
  return btoa(binary);
}

function receiptFact(name, value) {
  const dt = document.createElement("dt");
  const dd = document.createElement("dd");
  dt.textContent = name;
  dd.append(code(value));
  receiptFacts.append(dt, dd);
}

for (const field of [receiptArtifactFile, receiptArtifactPin, receiptFile, receiptPin]) {
  field.addEventListener(field.type === "file" ? "change" : "input", clearReceiptInspection);
}

receiptProfile.addEventListener("change", clearReceiptInspection);

receiptInspectForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  clearReceiptInspection();
  const profile = receiptProfile.value;
  const profileLabel = RECEIPT_PROFILES.get(profile);
  if (!profileLabel) {
    receiptProblem("Choose a supported receipt profile.");
    return;
  }
  const draft = receiptArtifactFile.files[0];
  const receipt = receiptFile.files[0];
  const draftPin = receiptArtifactPin.value;
  const evidencePin = receiptPin.value;
  if (!draft || !receipt || !draft.size || !receipt.size ||
      draft.size > RECEIPT_DRAFT_LIMIT || receipt.size > RECEIPT_FILE_LIMIT) {
    receiptProblem("Choose a nonempty draft up to 64 KiB and a nonempty receipt up to 4 KiB.");
    return;
  }
  if (!isReceiptPin(draftPin) || !isReceiptPin(evidencePin)) {
    receiptProblem("Enter both independent SHA-256 pins as 64 lowercase hexadecimal characters.");
    return;
  }
  const formulaSource = formula.value;
  const sampleSource = inputs.value;
  const current = new AbortController();
  receiptRequest = current;
  receiptInspectForm.setAttribute("aria-busy", "true");
  receiptInspectStatus.textContent = "Checking the chosen local files…";
  const matches = () => receiptRequest === current && formula.value === formulaSource &&
    inputs.value === sampleSource && receiptProfile.value === profile &&
    receiptArtifactPin.value === draftPin && receiptPin.value === evidencePin;
  try {
    const [artifact, receiptBytes] = await Promise.all([encodeReceiptFile(draft), encodeReceiptFile(receipt)]);
    if (!matches()) return;
    const body = JSON.stringify({action: profile, artifact, artifact_sha256: draftPin,
      receipt: receiptBytes, receipt_sha256: evidencePin});
    if (new Blob([body]).size > REQUEST_LIMIT) {
      receiptProblem("The combined inspection request exceeds the local limit.");
      return;
    }
    const response = await fetch("/api/authoring", {
      method: "POST", headers: {"Content-Type": "application/json"}, body,
      credentials: "same-origin", redirect: "error", signal: current.signal,
    });
    const data = await response.json();
    if (!matches()) return;
    if (data?.error && typeof data.error.code === "string") {
      receiptProblem("Local inspection did not match: " + data.error.code + ".");
      return;
    }
    const evidence = data?.evidence;
    if (!response.ok || typeof data?.canonical !== "string" || !data.canonical ||
        new Blob([data.canonical]).size > FORMULA_LIMIT || !evidence ||
        evidence.artifact_sha256 !== draftPin || evidence.receipt_sha256 !== evidencePin ||
        !isReceiptPin(evidence.plan_sha256) || !Number.isSafeInteger(evidence.cases) ||
        evidence.cases < 2 || evidence.correct !== evidence.cases) throw new Error();
    checkedReceipt = {canonical: data.canonical, formulaSource, sampleSource, profile};
    receiptFact("Receipt profile", profileLabel);
    receiptFact("Frozen draft SHA-256", draftPin);
    receiptFact("Passing receipt SHA-256", evidencePin);
    receiptFact("Compiled plan SHA-256", evidence.plan_sha256);
    receiptFact("Cases recorded as correct", evidence.correct + " / " + evidence.cases);
    receiptEvidence.hidden = false;
    receiptInspectStatus.textContent = "Local checksums and receipt binding match. The holdout was not rerun.";
  } catch (error) {
    if (matches() && error.name !== "AbortError") receiptProblem("Could not read the files or the local inspection response.");
  } finally {
    if (receiptRequest === current) {
      receiptRequest = null;
      receiptInspectForm.removeAttribute("aria-busy");
    }
  }
});

receiptLoad.addEventListener("click", () => {
  const checked = checkedReceipt;
  if (checked === null || receiptProfile.value !== checked.profile || formula.value !== checked.formulaSource ||
      inputs.value !== checked.sampleSource) return;
  if (formula.value !== "" && !window.confirm("Replace the current formula with this checked draft? Sample inputs will stay unchanged.")) return;
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  clearReceiptInspection();
  setKirovMode(false);
  formula.value = checked.canonical;
  rememberVisualEdit(checked.formulaSource);
  receiptInspectStatus.textContent = "Formula loaded. Nothing was executed. Inspect or preview separately.";
  status.textContent = "Checked draft loaded. Sample inputs were not changed.";
});

const listingRecipeFields = [
  ["external_id", "External ID", "string"], ["title", "Title", "string"],
  ["currency", "Currency", "string"], ["price_minor", "Price in minor units", "int64"],
  ["status", "Status", "string"], ["photo_ref", "Photo reference", "string"],
  ["listing_ref", "Listing reference", "string"],
];
const listingRecipeForm = el("listing-recipe-form");
const listingRecipeStatus = el("listing-recipe-status");
const listingRecipeError = el("listing-recipe-error");
const listingRecipeReview = el("listing-recipe-review");
const listingRecipeFacts = el("listing-recipe-facts");
let listingRecipeRequest = null;
let listingRecipeCandidate = null;

function clearListingRecipeReview() {
  if (listingRecipeRequest !== null) listingRecipeRequest.abort();
  listingRecipeRequest = null;
  listingRecipeCandidate = null;
  listingRecipeForm.removeAttribute("aria-busy");
  listingRecipeStatus.textContent = "";
  listingRecipeError.textContent = "";
  listingRecipeError.hidden = true;
  listingRecipeReview.hidden = true;
  listingRecipeFacts.replaceChildren();
  el("listing-recipe-hash").textContent = "";
}

function listingRecipeProblem(message) {
  listingRecipeStatus.textContent = "";
  listingRecipeError.textContent = message;
  listingRecipeError.hidden = false;
}

function makeListingRecipeField(parent, id, caption, control) {
  const wrap = document.createElement("div");
  wrap.className = "author-field";
  const label = document.createElement("label");
  label.htmlFor = id;
  label.textContent = caption;
  control.id = id;
  control.required = true;
  wrap.append(label, control);
  parent.append(wrap);
  return control;
}

const listingRecipeHeaders = listingRecipeFields.map((_, i) => {
  const entry = document.createElement("input");
  entry.type = "text";
  entry.maxLength = 128;
  entry.autocomplete = "off";
  entry.spellcheck = false;
  return makeListingRecipeField(el("listing-recipe-headers"), "listing-header-" + (i + 1), "Header " + (i + 1), entry);
});
const listingRecipeMappings = listingRecipeFields.map(([field, label, kind]) => makeListingRecipeField(
  el("listing-recipe-mappings"), "listing-map-" + field, label + " (" + field + ", " + kind + ")", document.createElement("select"),
));

function refreshListingRecipeOptions(changedIndex = -1) {
  for (const select of listingRecipeMappings) {
    const chosen = select.value;
    select.replaceChildren();
    addOption(select, "", "Choose a source header");
    listingRecipeHeaders.forEach((header, i) => {
      if (header.value !== "") addOption(select, String(i), (i + 1) + ". " + header.value);
    });
    if (chosen !== "" && chosen !== String(changedIndex) && listingRecipeHeaders[chosen]?.value) {
      select.value = chosen;
    }
  }
}
refreshListingRecipeOptions();
listingRecipeHeaders.forEach((header, i) => header.addEventListener("input", () => {
  clearListingRecipeReview();
  refreshListingRecipeOptions(i);
}));
for (const select of listingRecipeMappings) select.addEventListener("change", clearListingRecipeReview);

listingRecipeForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  clearListingRecipeReview();
  const columns = listingRecipeHeaders.map((header) => header.value);
  const selected = listingRecipeMappings.map((select) => select.value);
  if (new Set(columns).size !== 7 || columns.some((header) => !header || header.trim() !== header ||
      new Blob([header]).size > 128) || new Set(selected).size !== 7 ||
      selected.some((index) => !/^[0-6]$/.test(index))) {
    listingRecipeProblem("Enter seven different headers without surrounding space. Map each header exactly once.");
    return;
  }
  const mapping = Object.fromEntries(listingRecipeFields.map(([field], i) => [field, columns[selected[i]]]));
  const body = JSON.stringify({action: "listing_recipe", recipe: {schema: 1, columns, mapping}});
  const formulaSource = formula.value;
  const sampleSource = inputs.value;
  const current = new AbortController();
  listingRecipeRequest = current;
  listingRecipeForm.setAttribute("aria-busy", "true");
  listingRecipeStatus.textContent = "Compiling the candidate without running it…";
  const matches = () => listingRecipeRequest === current && formula.value === formulaSource && inputs.value === sampleSource;
  try {
    const response = await fetch("/api/authoring", {
      method: "POST", headers: {"Content-Type": "application/json"}, body,
      credentials: "same-origin", redirect: "error", signal: current.signal,
    });
    const data = await response.json();
    if (!matches()) return;
    if (data?.error && typeof data.error.code === "string") {
      listingRecipeProblem("Could not build this mapping: " + data.error.code + ".");
      return;
    }
    if (!response.ok || data?.status !== "review_candidate" || data.mode !== "local_preview_only" ||
        data.coverage !== "partial_only" || !isReceiptPin(data.plan_sha256) ||
        typeof data.canonical !== "string" || !data.canonical || new Blob([data.canonical]).size > FORMULA_LIMIT ||
        !Array.isArray(data.fields) || data.fields.length !== 7 ||
        !data.fields.every((f, i) => f?.field === listingRecipeFields[i][0] &&
          f.kind === listingRecipeFields[i][2] && f.source_column === mapping[f.field])) throw new Error();
    listingRecipeCandidate = {canonical: data.canonical, formulaSource, sampleSource};
    el("listing-recipe-hash").textContent = data.plan_sha256;
    for (const [i, f] of data.fields.entries()) {
      const term = document.createElement("dt");
      const definition = document.createElement("dd");
      term.textContent = listingRecipeFields[i][1];
      definition.append(code(f.source_column + " → " + f.field + " (" + f.kind + ")"));
      listingRecipeFacts.append(term, definition);
    }
    listingRecipeReview.hidden = false;
    listingRecipeStatus.textContent = "Candidate compiled. Nothing ran or changed.";
  } catch (error) {
    if (matches() && error.name !== "AbortError") listingRecipeProblem("Could not read the local candidate response.");
  } finally {
    if (listingRecipeRequest === current) {
      listingRecipeRequest = null;
      listingRecipeForm.removeAttribute("aria-busy");
    }
  }
});

el("listing-recipe-load").addEventListener("click", () => {
  const candidate = listingRecipeCandidate;
  if (candidate === null || formula.value !== candidate.formulaSource || inputs.value !== candidate.sampleSource) return;
  if (!window.confirm("Load this local preview formula into the editor? Sample inputs will stay unchanged.")) return;
  cancelAuthoring();
  cancelCurrent();
  resetSampleBuilder();
  clearReceiptInspection();
  setKirovMode(false);
  formula.value = candidate.canonical;
  rememberVisualEdit(candidate.formulaSource);
  listingRecipeStatus.textContent = "Formula loaded. Nothing ran. Supply sample inputs and select Preview separately.";
  status.textContent = "Listing formula loaded. Sample inputs were not changed.";
});

resetStarter();
chooseExample("unicode", false);

(() => {
  const ownerForm = el("listing-sources-form");
  const avito = el("listing-sources-avito");
  const cian = el("listing-sources-cian");
  const previous = el("listing-sources-previous");
  const run = el("listing-sources-run");
  const describe = el("listing-sources-describe");
  const draft = el("listing-sources-formula");
  const checkDraft = el("listing-sources-check-draft");
  const saveDraft = el("listing-sources-download-draft");
  const draftStatus = el("listing-sources-draft-status");
  const draftGraph = el("listing-sources-draft-graph");
  let checkingDraft = false;
  let draftRevision = 0;
  const cancel = el("listing-sources-cancel");
  const message = el("listing-sources-status");
  const problem = el("listing-sources-error");
  const resultPanel = el("listing-sources-result-panel");
  const formulaPanel = el("listing-sources-formula-panel");
  const progress = el("listing-sources-progress");
  const progressSteps = el("listing-sources-progress-steps");
  const save = el("listing-sources-save");
  let current = null, nextState = "", lastAction = null;
  const captureLimit = 160 * 1024;
  const previousLimit = 256 * 1024;

  function refreshControls() {
    const busy = current !== null;
    run.disabled = busy || !avito.files[0] || !cian.files[0];
    describe.disabled = busy;
    cancel.disabled = !busy;
    ownerForm.toggleAttribute("aria-busy", busy);
  }

  function clearRun() {
    nextState = "";
    save.disabled = true;
    resultPanel.hidden = true;
    progress.hidden = true;
    progress.open = false;
    progressSteps.replaceChildren();
    el("listing-sources-result").textContent = "";
    problem.hidden = true;
    problem.textContent = "";
  }

  function failure(text) {
    problem.textContent = text;
    problem.hidden = false;
  }

  function resetInputs() {
    if (current !== null) current.abort();
    current = null;
    clearRun();
    refreshControls();
    message.textContent = run.disabled
      ? "Нет разрешённых входных данных. Выберите обе выгрузки."
      : "Оба файла выбраны. Запуск только по кнопке; файлы ещё не проверялись.";
  }

  for (const field of [avito, cian, previous]) field.addEventListener("change", resetInputs);

  async function readLocal(file, limit) {
    if (!file || file.size < 1 || file.size > limit) throw new RangeError();
    // Validate UTF-8 but pass the original JSON text; no numeric parsing.
    return new TextDecoder("utf-8", {fatal: true}).decode(await file.arrayBuffer());
  }

  // Outer metadata can be parsed for status, but this extracts the exact raw
  // member bytes for reuse. JSON.parse/stringify would round int64 state.
  function exactMember(text, key) {
    let index = text.indexOf("{") + 1;
    const ws = () => { while (" \n\r\t".includes(text[index] ?? "~")) index++; };
    function stringEnd() {
      if (text[index++] !== '"') throw new Error();
      while (index < text.length) {
        const char = text[index++];
        if (char === '"') return;
        if (char === "\\") index++;
      }
      throw new Error();
    }
    function valueEnd() {
      if (text[index] === '"') return stringEnd();
      if (text[index] !== "{" && text[index] !== "[") {
        while (index < text.length && !",}\r\n\t ".includes(text[index])) index++;
        return;
      }
      let depth = 0;
      do {
        const char = text[index];
        if (char === '"') stringEnd();
        else {
          if (char === "{" || char === "[") depth++;
          if (char === "}" || char === "]") depth--;
          index++;
        }
      } while (depth > 0 && index < text.length);
      if (depth !== 0) throw new Error();
    }
    ws();
    while (index > 0 && index < text.length && text[index] === '"') {
      const nameStart = index;
      stringEnd();
      const name = JSON.parse(text.slice(nameStart, index));
      ws();
      if (text[index++] !== ":") throw new Error();
      ws();
      const start = index;
      valueEnd();
      if (name === key) return text.slice(start, index);
      ws();
      if (text[index++] !== ",") break;
      ws();
    }
    return "";
  }

  async function collectLiveRun(res, active) {
    if (!res.ok || !res.body || res.headers.get("content-type")?.split(";")[0] !== "application/x-ndjson") {
      return {raw: await res.text()};
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder("utf-8", {fatal: true});
    const completed = new Set();
    let bytes = 0, pending = "", terminal = null, eof = false;
    function line(text) {
      if (!text || terminal !== null) throw new Error();
      const data = JSON.parse(text);
      if (data?.type === "completed" && Object.keys(data).length === 4 && data.state === "completed" &&
          typeof data.id === "string" && /^[a-zA-Z_][a-zA-Z0-9_.-]{0,127}$/.test(data.id) &&
          typeof data.output_kind === "string" && data.output_kind.length <= 32 &&
          completed.size < 128 && !completed.has(data.id)) {
        completed.add(data.id);
        const row = document.createElement("li");
        row.append(code(data.id), " · " + data.output_kind + " · завершён");
        progressSteps.append(row);
        progress.hidden = false;
        progress.open = true;
        message.textContent = "Формула выполняется. Завершено шагов верхнего уровня: " + completed.size + ".";
      } else if (data?.type === "result" && Object.keys(data).length === 3 &&
          typeof data.truncated === "boolean" && data.result?.status === "completed") {
        terminal = {raw: exactMember(text, "result"), truncated: data.truncated};
      } else if (data?.type === "error" && Object.keys(data).length === 3 &&
          typeof data.truncated === "boolean" && typeof data.code === "string") {
        terminal = {raw: JSON.stringify({error: {code: data.code}}), truncated: data.truncated};
      } else throw new Error();
    }
    try {
      for (;;) {
        const {value, done} = await reader.read();
        if (current !== active) return null;
        if (done) {
          pending += decoder.decode();
          if (pending || !terminal) throw new Error();
          eof = true;
          return terminal;
        }
        bytes += value.byteLength;
        if (bytes > REQUEST_LIMIT + 32 * 1024 + 128) throw new RangeError();
        pending += decoder.decode(value, {stream: true});
        let nl = pending.indexOf("\n");
        while (nl !== -1) {
          line(pending.slice(0, nl));
          pending = pending.slice(nl + 1);
          nl = pending.indexOf("\n");
        }
      }
    } finally {
      if (!eof) void reader.cancel().catch(() => {});
      reader.releaseLock();
    }
  }

  async function request(op) {
    if (current !== null) return;
    if (op === "run" && (!avito.files[0] || !cian.files[0])) return;
    if (op === "run") clearRun();
    else { problem.textContent = ""; problem.hidden = true; }
    const before = message.textContent;
    const active = new AbortController();
    current = active;
    lastAction = op;
    refreshControls();
    message.textContent = op === "describe" ? "Читаю проверенную локальную формулу…" : "Читаю выбранные файлы…";
    try {
      const request = {op: op === "run" ? "run_live" : op};
      if (op === "run") {
        const [a, b, p] = await Promise.all([
          readLocal(avito.files[0], captureLimit),
          readLocal(cian.files[0], captureLimit),
          previous.files[0] ? readLocal(previous.files[0], previousLimit) : "",
        ]);
        if (current !== active) return;
        request.avito = a;
        request.cian = b;
        if (p !== "") request.previous = p;
        message.textContent = "AtomLoom проверяет выгрузки и выполняет локальную формулу…";
      }
      const body = JSON.stringify(request);
      if (new Blob([body]).size > REQUEST_LIMIT) throw new RangeError();
      const res = await fetch("/api/listing-sources", {
        method: "POST", headers: {"Content-Type": "application/json"}, body,
        credentials: "same-origin", redirect: "error", signal: active.signal,
      });
      const response = op === "run" ? await collectLiveRun(res, active) : {raw: await res.text()};
      if (current !== active || response === null) return;
      const raw = response.raw;
      if (new Blob([raw]).size > REQUEST_LIMIT) throw new RangeError();
      const data = JSON.parse(raw);
      if (!res.ok || data?.error) {
        const code = typeof data?.error?.code === "string" && /^[a-z_]{1,32}$/.test(data.error.code)
          ? " (" + data.error.code + ")" : "";
        message.textContent = op === "run" ? "Запуск не завершён. Результат не получен." +
          (response.truncated ? " Часть шагов не показана." : "") : before;
        failure((op === "run" ? "Не удалось обработать выгрузки" : "Не удалось получить формулу") + code + ".");
        return;
      }
      if (op === "describe") {
        if (data?.status !== "awaiting_captures" || typeof data.scope !== "string" ||
            typeof data.formula !== "string" || !data.shape || !isReceiptPin(data.plan_sha256)) throw new Error();
        if (!draft.value) draft.value = data.formula;
        el("listing-sources-scope").textContent = data.scope + " · SHA-256 плана: " + data.plan_sha256;
        el("listing-sources-shape").textContent = JSON.stringify(data.shape, null, 2);
        formulaPanel.hidden = false;
        formulaPanel.open = true;
        message.textContent = before;
      } else {
        if (data?.status !== "completed" || !data.outputs || !data.next_state || !isReceiptPin(data.plan_sha256)) throw new Error();
        const state = exactMember(raw, "next_state");
        if (!state.startsWith("{")) throw new Error();
        nextState = state;
        save.disabled = false;
        el("listing-sources-result").textContent = raw;
        resultPanel.hidden = false;
        message.textContent = "AtomLoom завершил обе ветки. Результат ниже; реестр не записан." +
          (response.truncated ? " Часть шагов не показана." : "");
      }
    } catch (error) {
      if (current !== active || error.name === "AbortError") return;
      message.textContent = op === "run" ? "Запуск не завершён. Результат не получен." : before;
      failure(error instanceof RangeError ? "Файл пуст или превышает допустимый размер."
        : "Не удалось прочитать UTF-8 файлы или ответ локального Studio.");
    } finally {
      if (current === active) {
        current = null;
        lastAction = null;
        refreshControls();
      }
    }
  }

  draft.addEventListener("input", () => {
    draftRevision++;
    draftGraph.hidden = true;
    draftGraph.textContent = "";
    draftStatus.textContent = "Черновик изменён. Проверенный запуск не изменился.";
  });
  checkDraft.addEventListener("click", async () => {
    if (checkingDraft || !draft.value) return;
    const revision = draftRevision;
    checkingDraft = true;
    checkDraft.disabled = true;
    draftGraph.hidden = true;
    draftStatus.textContent = "Компилирую черновик без выполнения…";
    try {
      const body = JSON.stringify({op: "inspect_draft", formula: draft.value});
      if (new Blob([body]).size > REQUEST_LIMIT) throw new RangeError();
      const response = await fetch("/api/listing-sources", {
        method: "POST", headers: {"Content-Type": "application/json"}, body,
        credentials: "same-origin", redirect: "error",
      });
      const data = await response.json();
      if (revision !== draftRevision) return;
      if (!response.ok || data.status !== "compiled_not_executed" || !data.graph) {
        const code = data?.error?.code;
        throw new Error(typeof code === "string" && /^[a-z_]{1,32}$/.test(code) ? code : "");
      }
      const {inputs, steps, outputs} = data.graph;
      const ports = (list) => Object.entries(list).map(([key, kind]) => key + ": " + kind).join(", ");
      const order = steps.map((step, i) => (i + 1) + ". " + step.id + " = " + step.operation +
        (step.dependencies.length ? " ← " + step.dependencies.join(", ") : "")).join("\n");
      draftGraph.textContent = ["Входы: " + ports(inputs), "", "Шаги:", order, "", "Выходы: " + ports(outputs)].join("\n");
      draftGraph.hidden = false;
      draftStatus.textContent = "Черновик компилируется. Ни один шаг не выполнялся.";
    } catch (error) {
      if (revision === draftRevision) draftStatus.textContent = "Черновик не прошёл проверку" +
        (/^[a-z_]{1,32}$/.test(error.message) ? " (" + error.message + ")." : ".");
    } finally {
      checkingDraft = false;
      checkDraft.disabled = false;
    }
  });
  saveDraft.addEventListener("click", () => {
    if (!draft.value) return;
    const url = URL.createObjectURL(new Blob([draft.value], {type: "text/plain;charset=utf-8"}));
    const link = document.createElement("a");
    link.href = url;
    link.download = "listing-workflow-draft.loom";
    document.body.append(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  });
  ownerForm.addEventListener("submit", (event) => { event.preventDefault(); void request("run"); });
  describe.addEventListener("click", () => void request("describe"));
  cancel.addEventListener("click", () => {
    if (current === null) return;
    const op = lastAction;
    current.abort();
    current = null;
    lastAction = null;
    refreshControls();
    message.textContent = "Запрос отменён. Нового результата нет.";
    (op === "run" ? run : describe).focus();
  });
  save.addEventListener("click", () => {
    if (!nextState) return;
    const url = URL.createObjectURL(new Blob([nextState], {type: "application/json"}));
    const link = document.createElement("a");
    link.href = url;
    link.download = "atomloom-listing-state.json";
    document.body.append(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  });
})();

(() => {
  const shell = document.querySelector(".studio-shell");
  const links = [...document.querySelectorAll("[data-studio-nav]")];
  const search = el("studio-library-search");
  const theme = el("studio-library-theme");
  const clearLibrary = el("studio-library-clear");
  const libraryCount = el("studio-library-count");
  const cards = el("studio-formula-cards");
  const available = [
    ["inventory-loss","Аналитика · текст .loom","Падение запаса","Показывает, между какими наблюдениями запас снизился сильнее всего."],
    ["kirov-live", "Недвижимость · реальный запуск", "Дома в Кировской области", "M2bomber и «МирКвартир»: сверка карточек и обновление реестра."],
    ["house-kirov-prepared", "Недвижимость · подготовлен вход", "Дома: Мурыгино — Гирсово — Искра — Пагинка", "Черновой контур и две публичные карточки к проверке. Авито не получен; обновления активных объявлений нет."],
    ["house-polygon-registry", "Недвижимость · ручной запуск", "Дома внутри полигона", "Из двух предоставленных выгрузок строит один реестр. Ничего не подставляет и не собирает с сайтов."],
    ["listings-html-workflow", "Недвижимость", "Реестр объявлений", "Извлекает карточки из локального HTML и сравнивает их с прошлым снимком."],
    ["new-open-items", "Задачи", "Что открылось снова", "Сравнивает два списка задач и находит новые и вновь открытые."],
    ["address-pair-review", "Недвижимость · локальная проверка", "Совпадения адресов и координат", "Предлагает пары только при единственном совпадении в группе."],
    ["address-key-review", "Недвижимость · локальная проверка", "Ключ адреса из открытых атомов", "Показывает, как из строки получаются улица и номер без кода сайта."],
    ["sqlite-prepare-batch", "Данные · текст .loom", "Подготовить запросы SQLite", "Пакетная вставка и выборка по фильтрам. Предпросмотр не изменяет базу."],
    ["dsv-delimiter-audit", "Документы · текст .loom", "Проверить разделители табличного файла", "Проверьте табуляцию, точку с запятой и запятую по заданным столбцам и типам. Ничего не применяется автоматически."],
    ["delimited-table-transfer", "Документы · текст .loom", "Преобразовать TSV в таблицу с точкой с запятой", "Две открытые операции: чтение табличного текста и экспорт без округления целых чисел."],
    ["column-text-audit", "Качество данных · текст .loom", "Проверить качество текста в столбцах", "Найдите пустые, отсутствующие и нетипичные текстовые значения в JSON-записях."],
    ["png-contact-sheet", "Изображения · текст .loom", "Собрать сетку из PNG", "Укладывает PNG одинакового размера по порядку, без масштабирования."],
    ["png-preparation", "Изображения · текст .loom", "Повернуть, обрезать и вписать PNG", "Три атома: поворот, обрезка по новым координатам и вписывание в рамку."],
    ["png-pixel-crop", "Изображения · текст .loom", "Обрезать PNG по координатам", "Вырезает прямоугольник из исходных пикселей без изменения масштаба."],
    ["raster-pixel-resize", "Изображения · текст .loom", "Уменьшить PNG и проверить размер", "Измените рамку, получите PNG в Base64 и проверьте фактические размеры."],
    ["typed-column-aliases", "Нормализация данных · текст .loom", "Сопоставить коды без преобразования типов", "Укажите правила для текстовых кодов, чисел и null; результат записывается в новый столбец."],
    ["nested-record-projection", "Качество данных · текст .loom", "Извлечь и проверить вложенные поля", "Карта JSON Pointer и отдельные счётчики для null и отсутствующих полей."],
    ["explicit-decimal-import", "Импорт данных · текст .loom", "Прочитать десятичное число без округления", "Задайте разделители и масштаб явно; результат остаётся точным целым."],
    ["declared-api-field-diff", "Контракты · текст .loom", "Сравнить поля контракта API", "Найдите изменения типов и обязательности, не делая вывод о совместимости."],
    ["grouped-export-fill", "Обработка данных · текст .loom", "Заполнить пропуски внутри групп", "Восстановите пропущенные метки в соседних строках, не заменяя явный null."],
    ["pure-scan", "Обработка данных · текст .loom", "Показать остаток после каждой операции", "По одному точному остатку на строку журнала; результат — массив, не поток."],
    ["pure-fold", "Обработка данных · текст .loom", "Посчитать остаток по журналу операций", "Начальный остаток и каждое изменение в порядке строк; одинаковые строки не объединяются."],
    ["text-filter", "Обработка данных · текст .loom", "Отфильтровать записи по правилу", "Откройте проверку каждой строки как вложенную формулу."],
    ["kirov-observation-reconcile", "Контроль данных · текст .loom", "Сверить наблюдения о домах внутри полигона", "Сопоставляет две группы локальных записей по ID; не делает выводов о продаже."],
    ["kirov-saved-card-batch", "Контроль данных · текст .loom", "Сверить пакет сохранённых карточек", "Сверяет до восьми локальных карточек с прежним снимком в заданной границе. Не ходит на сайты и не отмечает продажи."],
    ["kirov-two-card-replay", "Контроль данных · текст .loom", "Сопоставить две учебные HTML-карточки домов", "Два отдельных локальных парсера в одной формуле; результаты сохраняют свой источник."],
    ["zip-text-bundle", "Контроль данных · текст .loom", "Собрать ZIP из текстовых записей", "Формирует ZIP из JSON-записей и проверяет его содержимое в памяти."],
    ["if-branch-report", "Проверка формул · текст .loom", "Увидеть выполненную ветвь IF", "Сложение и умножение дают одинаковый итог. Отчёт показывает реально выполненную ветвь."],
    ["calendar-utc-overlaps", "Контроль данных · текст .loom", "Найти пересечения событий в UTC", "Сопоставляет интервалы двух локальных календарей в UTC; события на весь день считает отдельно."],
    ["geojson-point-collection-filter", "Контроль данных · текст .loom", "Отобрать точки из двух файлов GeoJSON", "Локальный полигон и коллекция точек на входе, отобранная коллекция GeoJSON на выходе."],
    ["geojson-polygon-filter", "Контроль данных · текст .loom", "Отобрать записи по полигону GeoJSON", "Проверяет точки по пользовательской границе. Полигон E6 можно отдельно скачать для локальной сверки."],
    ["ini-snapshot-summary", "Контроль данных · текст .loom", "Сравнить два локальных снимка INI", "Показывает четыре счётчика по двум локальным файлам; значения в итог не попадают."],
    ["locked-mcp-studio", "Контроль данных · текст .loom", "Проверить превышение мощности", "Одна операция и точные целые числа. Локальная проверка без запуска MCP или резервирования."],
    ["release-aware-monitoring", "Контроль данных · текст .loom", "Сверка версий на момент решения", "Показывает, какая версия была доступна при каждом решении, не подставляя более поздние исправления."],
    ["calendar-export", "Контроль данных · текст .loom", "Скачать локальный календарь в ICS", "Пишет события в ICS и читает обратно для проверки; не добавляет их в календарь."],
    ["xlsx-csv-reconcile", "Контроль данных · текст .loom", "Сверить лист XLSX с учётным CSV", "Сопоставляет строки выбранного листа с учётным CSV и показывает точные отличия без записи в файлы."],
    ["libreoffice-worksheet", "Контроль данных · текст .loom", "Выбрать лист по имени из XLSX LibreOffice", "Читает ячейки выбранного листа из поддерживаемого локального экспорта LibreOffice. Без пересчёта формул."],
    ["sparse-worksheet-pivot", "Контроль данных · текст .loom", "Собрать строки из разреженных ячеек листа", "Читает выбранную XML-запись и собирает типизированные строки, не заполняя пропуски."],
    ["sparse-worksheet", "Контроль данных · текст .loom", "Прочитать ячейки одного листа из ZIP", "Читает ровно указанную XML-запись и возвращает только присутствующие ячейки."],
    ["typed-xml-export", "Контроль данных · текст .loom", "Экспортировать записи в XML", "Преобразует типизированные записи в XML с заданным порядком полей."],
    ["utf16-tsv-export", "Контроль данных · текст .loom", "Скачать TSV в UTF-16", "Экспортирует типизированные записи в TSV с явно заданным UTF-16."],
    ["utf16-tsv-import", "Контроль данных · текст .loom", "Импортировать TSV в UTF-16", "Декодирует локальный UTF-16 и читает TSV по заданной схеме."],
    ["event-sessions", "События · текст .loom", "Сгруппировать события по паузам", "Разделите события на сессии и найдите паузы длиннее порога."],
    ["invoice-total", "Расчёты · текст .loom", "Посчитать счёт с доставкой", "Задайте цену, количество и стоимость доставки. Суммы хранятся в копейках, без округления."],
    ["source-coverage", "Контроль данных · текст .loom", "Проверить дубли по источникам", "Считает наблюдения и уникальные ID в каждом потоке; входной JSON можно заменить."],
    ["lab-frontier", "Лаборатория · текст .loom", "Сравнить результаты проверок формул", "Оставляет разные компромиссы и показывает незавершённые проверки отдельно."],
    ["capacity-grid", "Планирование · текст .loom", "Подобрать мощность без дефицита", "Проверяет варианты и сортирует подходящие от минимальной мощности."],
    ["scheduled-capacity", "Планирование · текст .loom", "Загрузка при смене мощности", "Показывает дефицит во время ремонта и после усиления смены."],
    ["weighted-capacity", "Планирование", "Нагрузка по времени", "Сводит интервалы спроса и показывает превышение доступной ёмкости."],
    ["fixedwidth-audit", "Контроль данных", "Проверка строк отчёта", "Показывает проблемные строки в файле с колонками фиксированной ширины."],
    ["money", "Расчёты", "Разделить сумму без потерь", "Распределяет точную сумму по весам. Сумма долей остаётся прежней."],
    ["int64", "Расчёты", "Точный счётчик", "Увеличивает большое целое без потери точности."],
    ["unicode", "Текст", "Очистить и посчитать", "Удаляет пробелы по краям и считает символы Unicode."],
    ...MANAGED_GALLERY_CARDS,
  ].filter(([key]) => BUILTIN_EXAMPLES.has(key));

  const exampleTheme = (kind) => kind.split(" · ",1)[0];
  const themes = new Set(available.map(([,kind]) => exampleTheme(kind)));
  for (const label of [...themes].sort((a,b) => a.localeCompare(b,"ru"))) addOption(theme,label,label);

  setupFormulaOverview(available);
  function managedLink() {
    if (!pagedManagedGallery()) return "";
    const raw = location.hash.slice(1);
    if (["houses","houses-prepared"].includes(raw) ||
        (CURATED_EXAMPLE_NOTES.has(raw) && !BUILTIN_EXAMPLES.has(raw))) return "";
    return managedGalleryID(raw) && !exampleHashes.has(location.hash) &&
      !links.some((link) => link.dataset.studioNav === raw) && raw !== "listing-sources-heading" ? raw : "";
  }
  const managedPaging = pagedManagedGallery() ? setupManagedGalleryPaging({
    search, refresh:library, reserved:(id) => exampleHashes.has("#"+id) ||
      links.some((link) => link.dataset.studioNav === id) || id === "listing-sources-heading" ||
      (BUILTIN_EXAMPLES.has(id) && !BUILTIN_EXAMPLES.get(id).managedPaged),
    found(row) {
      const label = exampleTheme(row.kind);
      if (!themes.has(label)) {
        themes.add(label);
        const value = theme.value;
        theme.options.length = 1;
        for (const title of [...themes].sort((a,b) => a.localeCompare(b,"ru"))) addOption(theme,title,title);
        theme.value = value;
      }
      addManagedGalleryOption(row.id,row.label);
    },
  }) : null;

  const exampleHashes = new Map(available.map(([key]) => ["#" + key, key]));
  if (BUILTIN_EXAMPLES.has("house-polygon-registry")) exampleHashes.set("#houses", "house-polygon-registry");
  if (BUILTIN_EXAMPLES.has("house-kirov-prepared")) exampleHashes.set("#houses-prepared", "house-kirov-prepared");

  function route() {
    const raw = location.hash.slice(1);
    const managed = typeof pagedManagedGallery === "function" && pagedManagedGallery() &&
      BUILTIN_EXAMPLES.get(raw)?.managedPaged;
    const view = exampleHashes.has(location.hash) || managed ? "editor" : raw === "listing-sources-heading" ? "sources" :
      links.some((link) => link.dataset.studioNav === raw) ? raw : "catalog";
    shell.dataset.view = view;
    for (const link of links) {
      if (link.dataset.studioNav === view) link.setAttribute("aria-current", "page");
      else link.removeAttribute("aria-current");
    }
  }


  function library() {
    const query = search.value.trim().toLocaleLowerCase("ru");
    const currentTheme = theme.value;
    const match = available.filter(entry => (!currentTheme || exampleTheme(entry[1]) === currentTheme) &&
      entry.join(" ").toLocaleLowerCase("ru").includes(query));
    const countStatic = match.length;
    for (const row of managedPaging?.rows ?? []) {
      if (!currentTheme || exampleTheme(row.kind) === currentTheme) match.push([row.id,row.kind,row.label,row.description]);
    }
    cards.replaceChildren();
    for (const [key, kind, name, description] of match) {
      const card = document.createElement("article");
      card.className = "studio-card";
      const tag = document.createElement("span");
      tag.className = "kind";
      tag.textContent = kind;
      const title = document.createElement("h3");
      title.textContent = name;
      const summary = document.createElement("p");
      summary.textContent = description;
      const open = document.createElement("button");
      open.type = "button";
      open.textContent = "Открыть в редакторе";
      open.setAttribute("aria-label", open.textContent + ": " + name);
      open.addEventListener("click", async () => {
        const clean = [...BUILTIN_EXAMPLES.values()].some((entry) => (entry.formula === formula.value || entry.alternate === formula.value) && entry.inputs === inputs.value);
        if (await chooseExample(key, !clean)) {
          location.hash = key;
          route();
          formula.focus();
        }
      });
      card.append(tag, title, summary, open);
      cards.append(card);
    }
    el("studio-library-empty").hidden = match.length !== 0 || Boolean(managedPaging && !managedPaging.done);
    libraryCount.textContent = managedPaging
      ? "Готовые: " + countStatic + " из " + available.length + " · из каталога загружено: " + (match.length-countStatic)
      : "Формул: " + countStatic + " из " + available.length;
    clearLibrary.disabled = search.value === "" && currentTheme === "";
  }

  const draftKey = "atomloom.studio.drafts.v1";
  const draftMax = 96 * 1024;
  const draftName = el("studio-draft-name");
  const draftMessage = el("studio-draft-message");
  const savedCards = el("studio-saved-cards");
  function readSaved() {
    const raw = localStorage.getItem(draftKey) ?? "[]";
    if (raw.length > 12 * draftMax * 2) return [];
    const data = JSON.parse(raw);
    if (!Array.isArray(data)) return [];
    return data.slice(0, 12).filter((item) =>
      typeof item?.name === "string" && item.name.length > 0 && item.name.length <= 64 &&
      typeof item?.body === "string" && item.body.length <= draftMax);
  }
  function showSaved() {
    let records;
    try { records = readSaved(); } catch { records = []; }
    savedCards.replaceChildren();
    for (const item of records) {
      const card = document.createElement("article");
      card.className = "studio-card";
      const name = document.createElement("h3");
      name.textContent = item.name;
      const desc = document.createElement("p");
      desc.textContent = "Локальный черновик. Выбери свои входные данные и проверь перед запуском.";
      const open = document.createElement("button");
      open.type = "button";
      open.textContent = "Открыть черновик";
      open.setAttribute("aria-label", open.textContent + ": " + item.name);
      open.addEventListener("click", () => {
        if ((formula.value !== item.body || inputs.value) && !window.confirm(
          "Открыть этот черновик и очистить текущие входные данные? Проверь, что нужные изменения сохранены.")) return;
        cancelAuthoring();
        cancelCurrent();
        resetSampleBuilder();
        discardVisualUndo();
        clearReceiptInspection();
        setKirovMode(item.profile === "kirov-live");
        formula.value = item.body;
        refreshKirovFormat();
        inputs.value = item.profile === "kirov-live" ? "{}" : "";
        draftName.value = item.name;
        status.textContent = "Черновик открыт. Входные данные не подставлены, запуск не выполнялся.";
        location.hash = "editor";
        route();
        formula.focus();
      });
      card.append(name, desc, open);
      savedCards.append(card);
    }
    el("studio-saved-empty").hidden = records.length !== 0;
  }
  el("studio-save-draft").addEventListener("click", () => {
    const name = draftName.value.trim();
    if (!name || !formula.value.trim() || new Blob([formula.value]).size > draftMax) {
      draftMessage.textContent = "Введи название и текст формулы размером до 96 КБ.";
      return;
    }
    try {
      const records = readSaved();
      const edit = records.findIndex((item) => item.name === name);
      if (edit >= 0 && !window.confirm("Заменить прежний черновик с этим названием?")) return;
      if (edit < 0 && records.length >= 12) {
        draftMessage.textContent = "В браузере уже 12 черновиков. Скачай формулу или обнови существующий черновик.";
        return;
      }
      const item = {name, body: formula.value, ...(kirovMode && {profile:"kirov-live"})};
      if (edit < 0) records.push(item);
      else records[edit] = item;
      localStorage.setItem(draftKey, JSON.stringify(records));
      showSaved();
      draftMessage.textContent = "Черновик сохранён в «Каталог → Мои черновики». Формула не запускалась.";
    } catch {
      draftMessage.textContent = "Локальное хранилище недоступно. Можно скачать текст формулы.";
    }
  });
  el("studio-export-draft").addEventListener("click", () => {
    if (!formula.value) return;
    const isJSON = formula.value.trimStart().startsWith("{");
    const url = URL.createObjectURL(new Blob([formula.value], {type: isJSON ? "application/json" : "text/plain;charset=utf-8"}));
    const a = document.createElement("a");
    a.href = url;
    a.download = isJSON ? "atomloom-draft.json" : "atomloom-draft.loom";
    document.body.append(a);
    a.click();
    a.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  });
  showSaved();

  const houseFile = el("studio-house-input-file");
  const preparedHouse = el("studio-house-use-prepared");

  // Switching between untouched built-ins cannot lose a draft. Any
  // authored edit or imported input still goes through chooseExample's guard.
  function openHouseExample(key) {
    if (!BUILTIN_EXAMPLES.has(key)) return;
    const clean = [...BUILTIN_EXAMPLES.values()].some(
      (item) => item.formula === formula.value && item.inputs === inputs.value,
    );
    chooseExample(key, !clean);
    syncHouseRun();
  }
  preparedHouse.addEventListener("click", () => openHouseExample("house-kirov-prepared"));
  const houseStart = [...form.querySelectorAll("button[type=submit][value=preview], button[type=submit][value=preview-stream]")];
  function syncHouseRun() {
    const selected = !el("studio-house-input-help").hidden;
    preparedHouse.hidden = !selected || (inputs.value.trim() !== "" && el("builtin-example").value === "house-kirov-prepared");
    for (const button of houseStart) {
      if (selected && !inputs.value.trim()) button.setAttribute("title", "Подставьте готовый контур или загрузите свой входной JSON");
      else button.removeAttribute("title");
    }
  }
  form.addEventListener("submit", (event) => {
    if (el("studio-house-input-help").hidden || inputs.value.trim() ||
        event.submitter?.value === "inspect") return;
    event.preventDefault();
    event.stopImmediatePropagation();
    status.textContent = "Вход пуст. Нажмите «Подставить готовый контур и диагностику» или загрузите свой JSON.";
    preparedHouse.hidden = false;
    preparedHouse.focus();
  }, true);
  inputs.addEventListener("input", syncHouseRun);
  houseFile.addEventListener("change", async () => {
    const file = houseFile.files[0];
    if (!file) return;
    if (file.size > INPUT_LIMIT) { status.textContent = "Входной файл слишком большой."; return; }
    const before = inputs.value;
    try {
      const text = new TextDecoder("utf-8", {fatal:true}).decode(await file.arrayBuffer());
      if (houseFile.files[0] !== file || inputs.value !== before || el("studio-house-input-help").hidden) return;
      if (!text.trim()) { status.textContent = "Входной файл пуст."; return; }
      if (before && !window.confirm("Заменить текущий вход выбранным JSON-файлом?")) return;
      inputs.value = text;
      inputs.dispatchEvent(new Event("input", {bubbles:true}));
      status.textContent = "Файл загружен локально. Формула не запускалась.";
    } catch { status.textContent = "Не удалось прочитать входной UTF-8 файл."; }
  });
  async function loadExampleLink(confirmation) {
    const destination = location.hash, initialRevision = revision;
    const staticKey = exampleHashes.get(destination);
    const remote = !staticKey && typeof managedLink === "function" && managedLink();
    const key = staticKey || remote;
    const item = BUILTIN_EXAMPLES.get(key);
    if (!item && !remote) return;
    if (item && el("builtin-example").value === key && item.formula === formula.value && item.inputs === inputs.value) return;
    const pristine = [...BUILTIN_EXAMPLES.values()].some(
      (entry) => (entry.formula === formula.value || entry.alternate === formula.value) && entry.inputs === inputs.value,
    );
    if (await chooseExample(key, confirmation && !pristine)) {
      syncHouseRun();
      if (remote) route();
    } else if (!remote && confirmation && location.hash === destination && revision === initialRevision) location.replace("#editor");
  }

  window.addEventListener("hashchange", () => {
    loadExampleLink(true);
    route();
    if (typeof managedPaging !== "undefined") managedPaging?.setActive(shell.dataset.view === "catalog" && !managedLink());
  });
  search.addEventListener("input", library);
  if (managedPaging) search.addEventListener("input", () => managedPaging.query(true));
  theme.addEventListener("change", library);
  clearLibrary.addEventListener("click", () => {
    search.value = "";
    theme.value = "";
    library();
    managedPaging?.query(false);
    search.focus();
  });
  el("error-jump").addEventListener("click", () => {
    location.hash = "editor";
    route();
    if (errorLocation?.editor === "inputs") inputs.focus();
    else formula.focus();
  }, true);
  library();
  loadExampleLink(false);
  route();
  managedPaging?.setActive(shell.dataset.view === "catalog" && !managedLink());
})();

(() => {
  const form = el("studio-atom-search");
  const topic = el("studio-atom-topic");
  const textQuery = el("studio-atom-text");
  const topicTerms = new Set(Array.from(topic.options, option => option.value));
  topic.addEventListener("change", () => {
    if (topicTerms.has(topic.value)) textQuery.value = topic.value;
  });
  textQuery.addEventListener("input", () => {
    const term = textQuery.value.trim();
    topic.value = topicTerms.has(term) ? term : "";
  });
  const status = el("studio-atom-status");
  const results = el("studio-atom-results");
  const previous = el("studio-atom-previous");
  const next = el("studio-atom-next");
  let query = null;
  let cursors = [""];
  let page = 0;
  let following = "";
  let pending = null;
  function controls(waiting) {
    previous.disabled = waiting || page === 0;
    next.disabled = waiting || !following;
    form.querySelector('button[type="submit"]').disabled = waiting;
  }
  function parse() {
    const text = textQuery.value.trim();
    const output = el("studio-atom-output").value;
    const raw = el("studio-atom-input").value.trim();
    const inputs = Object.create(null);
    const kind = /^(records|object|array|string|int64|bool|money|null)$/;
    if (raw) {
      for (const item of raw.split(",")) {
        const parsed = /^([A-Za-z][A-Za-z0-9_-]{0,63})\s*:\s*([a-zA-Z0-9]+)$/.exec(item.trim());
        if (!parsed || !kind.test(parsed[2]) || Object.hasOwn(inputs,parsed[1])) throw new Error("Укажите входы так: rows:records, key:string.");
        inputs[parsed[1]] = parsed[2];
      }
    }
    return {text, inputs, limit: 24, ...(output ? {output} : {})};
  }
  const catalogDisclosure = el("studio-atom-catalog");
  const rowDetailAvailable = atom => atom?.effect === "pure" &&
    (atom.capabilities === undefined || (Array.isArray(atom.capabilities) && atom.capabilities.length === 0));
  let rowDetail = null;
  function clearRowDetail() {
    if (!rowDetail) return;
    rowDetail.request.abort();
    rowDetail.panel.replaceChildren();
    rowDetail.panel.hidden = true;
    rowDetail.button.setAttribute("aria-expanded","false");
    rowDetail = null;
  }
  window.addEventListener("hashchange", event => {
    if (new URL(event.newURL).hash !== "#catalog") clearRowDetail();
  });
  catalogDisclosure.addEventListener("toggle", () => {
    if (!catalogDisclosure.open) clearRowDetail();
  });
  const exactCatalogResponse = async (operation, signal) => {
    const response = await fetch("/api/authoring", {
      method:"POST", headers:{"Content-Type":"application/json"},
      body:JSON.stringify({action:"atom_detail",operation}),
      credentials:"same-origin", redirect:"error", signal,
    });
    const data = await response.json();
    const atom = data?.atom;
    if (!response.ok || !atom || atom.name + "@" + atom.version !== operation || !rowDetailAvailable(atom)) throw new Error();
    return data;
  };
  function addRowDetail(li, operation) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = "Подробнее об атоме";
    button.setAttribute("aria-label","Подробнее об атоме " + operation);
    button.setAttribute("aria-expanded","false");
    const panel = document.createElement("div");
    panel.role = "status";
    panel.hidden = true;
    button.addEventListener("click",async () => {
      if (!li.isConnected || !catalogDisclosure.open || location.hash !== "#catalog" || pending) return;
      const alreadyOpen = rowDetail?.button === button;
      clearRowDetail();
      if (alreadyOpen) return;
      const request = new AbortController();
      const ticket = {request,button,panel};
      rowDetail = ticket;
      panel.hidden = false;
      button.setAttribute("aria-expanded","true");
      const message = document.createElement("p");
      message.textContent = "Проверяем точную версию…";
      panel.append(message);
      const current = () => rowDetail === ticket && li.isConnected && catalogDisclosure.open && location.hash === "#catalog";
      const timeout = window.setTimeout(() => request.abort(),9000);
      try {
        const data = await exactCatalogResponse(operation,request.signal);
        if (!current() || request.signal.aborted) return;
        panel.replaceChildren();
        // Reuse the exact descriptor row without adding another button.
        const details = atomRow(data.atom, typeof data.summary === "string" ? data.summary : "");
        const list = document.createElement("ul");
        list.append(details);
        panel.append(list);
        message.textContent = "Версия есть в локальном каталоге. Это не разрешение на запуск.";
        panel.append(message);
      } catch {
        if (current()) message.textContent = "Не удалось открыть точную версию в локальном каталоге.";
      } finally {
        window.clearTimeout(timeout);
      }
    });
    li.append(button,panel);
  }
  function atomRow(atom, summary = "", canOpen = false) {
    const li = document.createElement("li");
    const key = document.createElement("code");
    key.textContent = atom.name + "@" + atom.version;
    const ports = document.createElement("span");
    const inputs = Object.entries(atom.inputs ?? {}).map(([name,type]) => name + ": " + type);
    ports.textContent = "Входы: " + (inputs.join(", ") || "нет") + " · Результат: " + atom.output;
    li.append(key, ports);
    if (summary) {
      const description = document.createElement("span");
      description.textContent = summary;
      li.append(description);
    }
    if (canOpen && rowDetailAvailable(atom)) addRowDetail(li,atom.name + "@" + atom.version);
    return li;
  }
  openExactAtomCatalog = async (operation) => {
    clearRowDetail();
    location.hash = "catalog";
    const catalog = el("studio-atom-catalog");
    catalog.open = true;
    requestAnimationFrame(() => {
      catalog.querySelector("summary").focus({preventScroll:true});
      catalog.scrollIntoView({block:"start"});
    });
    pending?.abort();
    const request = new AbortController();
    pending = request;
    const timeout = window.setTimeout(() => request.abort(), 9000);
    cursors = [""];
    page = 0;
    following = "";
    controls(true);
    results.replaceChildren();
    status.textContent = "Ищем точную версию в локальном каталоге…";
    try {
      const data = await exactCatalogResponse(operation,request.signal);
      if (pending !== request) return;
      const atom = data.atom;
      results.replaceChildren(atomRow(atom, typeof data.summary === "string" ? data.summary : ""));
      status.textContent = "Точная версия: " + operation + ". Формула не изменена.";
    } catch {
      if (pending === request) status.textContent = "Точная версия недоступна в локальном каталоге.";
    } finally {
      window.clearTimeout(timeout);
      if (pending === request) { pending = null; controls(false); }
    }
  };
  async function load(index) {
    clearRowDetail();
    pending?.abort();
    const request = new AbortController();
    pending = request;
    controls(true);
    status.textContent = "Ищем в локальном каталоге…";
    const after = cursors[index];
    try {
      const response = await fetch("/api/authoring", {
        method: "POST", headers: {"Content-Type":"application/json"},
        body: JSON.stringify({action:"atom_search", query:{...query, ...(after ? {after} : {})}}),
        credentials:"same-origin", redirect:"error", signal: request.signal,
      });
      const data = await response.json();
      if (pending !== request) return;
      const found = data.page;
      if (!response.ok || !found || !Array.isArray(found.atoms) || !Number.isSafeInteger(found.total)) {
        throw new Error("Не удалось получить страницу каталога.");
      }
      const rows = found.atoms.map(atom => atomRow(atom,"",true));
      page = index;
      following = typeof found.next === "string" ? found.next : "";
      results.replaceChildren(...rows);
      status.textContent = found.total ? `Найдено: ${found.total}. Страница ${page+1}.` : "Подходящих атомов нет.";
    } catch (error) {
      if (pending === request) status.textContent = error.message || "Локальный каталог не ответил.";
    } finally {
      if (pending === request) { pending = null; controls(false); }
    }
  }
  form.addEventListener("submit", event => {
    event.preventDefault();
    clearRowDetail();
    try { query = parse(); } catch (error) { status.textContent = error.message; return; }
    cursors = [""];
    page = 0;
    following = "";
    results.replaceChildren();
    void load(0);
  });
  previous.addEventListener("click", () => { if (page > 0) void load(page-1); });
  next.addEventListener("click", () => {
    if (!following) return;
    cursors[page+1] = following;
    void load(page+1);
  });
})();

// A read-only projection of the compiled plan. Never turn opening the
// composer into an execution, conversion, or replacement of a draft.
function setupFormulaOverview(examples) {
  const panel = el("compose-overview");
  const menu = el("compose-example");
  const tools = el("compose-tools");
  const content = el("compose-flow");
  const types = {string:"текст",bool:"да или нет",int64:"целое число",records:"таблица",
    object:"объект",array:"список",money:"денежная сумма",null:"пустое значение"};
  const fields = {text:"Текст",trimmed:"Очищенный текст",count:"Количество",rows:"Строки",now:"Текущие данные",
    timestamp:"Время обновления",document:"Снимок реестра",publication:"Результат сохранения",
    items:"Элементы",previous:"Предыдущие данные",price:"Цена",quantity:"Количество",shipping:"Доставка",
    shares:"Доли",weights:"Веса",amount:"Сумма",polygon:"Границы на карте",registry:"Реестр",total:"Итого"};
  const operations = {
    "text.trim":"Убрать пробелы по краям", "text.rune_count":"Посчитать символы Unicode",
    "text.concat":"Соединить строки", "text.regex_capture":"Извлечь часть текста по шаблону",
    "text.regex_replace_literal":"Заменить совпадения в тексте", "integer.add":"Сложить целые числа",
    "integer.parse_decimal":"Перевести текст в число", "money.allocate":"Распределить сумму по весам",
    "money.multiply":"Умножить сумму", "money.add":"Сложить суммы", "records.count":"Посчитать строки",
    "records.where_equal":"Оставить строки с заданным значением", "records.difference_by":"Найти новые строки по ключу",
    "records.concat":"Объединить списки", "records.sort_by":"Отсортировать строки", "records.unique_by":"Убрать дубли по ключу",
    "records.snapshot_diff":"Найти добавленные, изменённые и удалённые записи",
    "records.align_left_by":"Подобрать пары по ключу", "records.where_fields_differ":"Найти различия между полями",
    "geo.filter_polygon_e6":"Отобрать точки внутри контура", "geo.cross_source_pairs_e6":"Сопоставить точки из двух источников",
    "kirov.parallel_sources":"Собрать данные двух каталогов параллельно", "kirov.read_registry":"Прочитать предыдущий реестр",
    "kirov.reconcile_registry":"Сверить карточки с реестром", "kirov.prepare_registry":"Подготовить реестр и историю цен",
    "kirov.publish_registry":"Сохранить реестр", "kirov.group_addresses":"Сопоставить адреса",
    "property.combine_house_registry":"Объединить записи о домах", "property.prepare_house_polygon":"Подготовить границы поиска",
    "property.reconcile_house_capture":"Сверить собранные объявления", "metrics.max_drop_int":"Найти самое большое падение",
    "metrics.rolling_extrema_int":"Найти минимум и максимум в каждом окне",
    "image.resize_png_contain":"Уменьшить изображение с сохранением пропорций", "image.raster_header":"Прочитать размеры изображения",
    "quality.column_text_profile":"Проверить заполнение столбцов", "dsv.decode_typed":"Прочитать таблицу из текста",
    "dsv.export_typed":"Собрать текст из строк таблицы", "planning.score_capacity":"Оценить запас мощности",
    "logic.has":"Проверить наличие поля", "kirov.certify_observation":"Проверить результаты сбора",
    "kirov.observation_counts":"Подсчитать проверенные объявления", "kirov.approve_snapshot":"Проверить снимок перед записью",
    "logic.and":"Проверить все условия", "logic.or":"Проверить хотя бы одно условие", "logic.not":"Обратить условие"
  };
  const controls = {filter:"Отобрать подходящие строки",fold:"Накопить итог по строкам",scan:"Показать состояние после каждой строки",map:"Обработать каждый элемент",reduce:"Свести список к одному результату",
    if:"Выбрать действие по условию",switch:"Выбрать вариант",assert:"Проверить обязательное условие",parallel:"Выполнить ветви параллельно"};
  function label(name) {
    return Object.hasOwn(fields,name) ? fields[name] : name.replaceAll("_"," ");
  }
  const registrySteps = {
    old:"Прочитать предыдущий реестр",prior:"Взять последний снимок реестра",
    old_rows:"Получить прежние объявления",old_history:"Загрузить историю цен",old_at:"Узнать время сохранения",
    can_scan:"Проверить наличие предыдущего снимка",scan:"Если снимок есть, собрать данные двух каталогов",
    report:"Проверить результаты сбора",candidates:"Извлечь найденные объявления",
    compared:"Сопоставить объявления с реестром и границами поиска",observed:"Выбрать подтверждённые объявления",
    measured:"Посчитать проверенные объявления",prepared:"Обновить реестр и историю цен",
    draft:"Подготовить новый снимок",document:"Проверить снимок перед записью",publication:"Сохранить реестр"
  };
  function title(step) {
    if (selected()?.[0]==="kirov-live" && Object.hasOwn(registrySteps,step.id)) return registrySteps[step.id];
    const op = step.operation.split("@")[0];
    return controls[step.control] || operations[op] || (op.startsWith("object.get_") ? "Прочитать поле · "+label(step.id) :
      op.startsWith("object.set_") ? "Записать поле · "+label(step.id) : step.summary?.split(". ")[0] || op.split(".").map(label).join(" · "));
  }
  function node(tag, text, cls) {
    const item = document.createElement(tag);
    item.textContent = text;
    if (cls) item.className = cls;
    return item;
  }
  function flow(graph) {
    const steps = graph.steps;
    const numbers = new Map(steps.map((s,i)=>[s.id,i+1]));
    function ports(heading, items, outputs) {
      const box = node("section","","compose-ports");
      box.append(node("h3",heading));
      for (const [name,type] of Object.entries(items)) {
        const port = node("div","");
        const ref = outputs ? graph.output_refs?.[name] : "";
        const from = ref?.startsWith("steps.") ? numbers.get(ref.slice(6)) : null;
        port.append(node("strong",label(name)),node("small",(types[type] ?? type)+(from?" · шаг "+from:"")));
        port.title = name;
        box.append(port);
      }
      if (!Object.keys(items).length) box.append(node("small",outputs?"Нет выходных полей":"Входные данные не нужны"));
      return box;
    }
    const center = node("section","","compose-actions");
    center.append(node("h3","Что происходит · "+steps.length));
    const rows = steps.map((s,i)=>{
      const row = node("details","");
      const summary = node("summary","");
      summary.append(node("b",String(i+1).padStart(2,"0")),node("span",title(s)));
      row.append(summary);
      const sources = [...(s.direct_inputs ?? []).map(label),...(s.dependencies ?? []).map(k=>"шаг "+numbers.get(k))];
      if(sources.length) row.append(node("p","Использует · "+sources.join(", ")));
      row.append(node("p","Результат · "+label(s.id)+" ("+(types[s.output]??s.output)+")"));
      if (s.summary && s.summary!==title(s)) row.append(node("p",s.summary));
      row.append(node("code",s.operation));
      row.hidden=i>=5;
      center.append(row);
      return row;
    });
    if(!steps.length) center.append(node("small","Передать данные на выход без обработки"));
    if(steps.length>5){
      const more=visualButton("",()=>update(more.getAttribute("aria-expanded")!=="true"));
      function update(open) {
        rows.slice(5).forEach(r=>r.hidden=!open);
        more.textContent=open?"Свернуть список":"Ещё шагов · "+(steps.length-5);
        more.setAttribute("aria-expanded",String(open));
      }
      update(false);center.append(more);
    }
    content.replaceChildren(ports("Что поступает",graph.inputs,false),center,ports("Что получится",graph.outputs,true));
  }
  let request, source, profile;
  function selected() {
    const fixed = examples.find(([key])=>{
      const entry=BUILTIN_EXAMPLES.get(key);
      return entry.formula===formula.value || (entry.alternate && entry.alternate===formula.value);
    });
    if (fixed) return fixed;
    const id = el("builtin-example").value;
    const item = BUILTIN_EXAMPLES.get(id);
    if (item?.managedPaged && item.formula === formula.value) return [id,"","",item.description];
  }
  async function refresh(){
    if(location.hash!=="#compose") {request?.abort();source=undefined;return;}
    if(source===formula.value && profile===kirovMode)return;
    request?.abort();
    const current=new AbortController();
    request=current;
    source=formula.value;
    profile=kirovMode;
    const item=selected();
    menu.value=item?.[0]??"";
    el("compose-description").textContent=item?.[3]??"Схема текущего черновика. Раскройте шаг, чтобы увидеть его связи и точную версию атома.";
    content.replaceChildren();
    const state=el("compose-status");
    state.textContent="Читаю формулу…";
    const stale=()=>current.signal.aborted || source!==formula.value || profile!==kirovMode;
    try {
      const body=profile?{formula:source,op:"inspect"}:{formula:source,inputs:"",execute:false};
      const res=await fetch(profile?"/api/kirov-houses":"/api/preview",{method:"POST",credentials:"same-origin",
        redirect:"error",headers:{"Content-Type":"application/json"},body:JSON.stringify(body),signal:current.signal});
      const data=await res.json();
      if(stale())return;
      if(!res.ok || !data.graph)throw new Error();
      flow(data.graph);
      state.textContent="Схема по текущей формуле · без запуска";
    }catch{
      if(stale())return;
      state.textContent="Не удалось прочитать формулу. Проверьте исходник в редакторе.";
      source=undefined;
    }
  }
  for(const [key,,name] of examples) addOption(menu,key,name);
  let menuTicket = 0;
  menu.addEventListener("change",async()=>{
    const ticket = ++menuTicket;
    const item=selected(), previous=item && BUILTIN_EXAMPLES.get(item[0]);
    if(menu.value)await chooseExample(menu.value,!previous || previous.inputs!==inputs.value);
    if (ticket !== menuTicket) return;
    menu.value=selected()?.[0]??"";
    refresh();
  });
  el("compose-edit").addEventListener("click",()=>{
    tools.open=true;
    el("visual-loom-open").click();
    el("visual-loom-heading").scrollIntoView({block:"start"});
  });
  el("compose-new").addEventListener("click",()=>{
    tools.open=true;
    el("starter-panel").open=true;
    el("starter-name").focus();
  });
  el("visual-loom-open").addEventListener("click",()=>{tools.open=true;});
  window.addEventListener("hashchange",refresh);
  panel.addEventListener("click",()=>{if(source===undefined)void refresh();});
  // Reinspect after successful block edits, without changing the editor.
  new MutationObserver(()=>{if(!el("visual-loom-workspace").hidden)tools.open=true;refresh();})
    .observe(el("visual-loom-workspace"),{attributes:true,attributeFilter:["hidden"]});
  refresh();
}

// Paged managed metadata stays separate from the authenticated source/inputs.
// Search never invokes gallery_item_v1; only selecting an exact ID does.
function setupManagedGalleryPaging({search,refresh,reserved,found}) {
  const more = el("studio-managed-gallery-next"), status = el("studio-managed-gallery-status");
  let active = false, request, debounce, query, cursor, finished = false, rows = [], scanned = 0, failed = false;
  const utf8 = new TextEncoder();
  function readQuery() {
    let result = "", size = 0;
    for (const char of search.value.trim().replace(/[\u0000\r\n]/g,"")) {
      size += utf8.encode(char).length;
      if (size > 128) break;
      result += char;
    }
    return result.trim();
  }
  function ui() {
    more.hidden = !active || (!cursor && !failed);
    more.disabled = Boolean(request);
    more.textContent = failed ? "Повторить загрузку каталога" : "Ещё формулы";
    status.textContent = failed ? "Не удалось загрузить страницу каталога. Открытые формулы не изменились." :
      request ? "Загружаем список, формулы не запускаются…" :
      cursor ? "Есть ещё страницы каталога. Фильтр тематики применяется к загруженным страницам." : "";
    refresh();
  }
  function validate(page, q, after) {
    if (!galleryFields(page,"items,next_cursor") || !Array.isArray(page.items) || page.items.length > 16 ||
        scanned + page.items.length > MANAGED_GALLERY_LIMIT) throw new Error();
    let last = after?.id ?? "";
    for (const row of page.items) {
      if (!galleryFields(row,"description,format,id,kind,label") || !managedGalleryID(row.id) ||
          row.id <= last || !galleryText(row.label,128) || !galleryText(row.kind,96) ||
          !galleryText(row.description,320) || !MANAGED_GALLERY_FORMS.has(row.format)) throw new Error();
      const known = MANAGED_GALLERY_ROWS.get(row.id);
      if (known && ["label","kind","description","format"].some((k) => known[k] !== row[k])) throw new Error();
      last = row.id;
    }
    const next = page.next_cursor;
    if (next !== null && (!page.items.length || !galleryFields(next,"id,kind,q") ||
        next.id !== last || next.q !== q || next.kind !== "" || scanned + page.items.length >= MANAGED_GALLERY_LIMIT)) throw new Error();
  }
  async function load() {
    if (!active || request || finished) return;
    const controller = new AbortController(), scopedQuery = query, after = cursor;
    request = controller;
    failed = false;
    const timer = window.setTimeout(() => controller.abort(),9000);
    ui();
    try {
      const body = {action:"gallery_list_v1",q:scopedQuery};
      if (after) body.cursor = after;
      const response = await fetch("/api/authoring",{
        method:"POST",credentials:"same-origin",redirect:"error",headers:{"Content-Type":"application/json"},
        signal:controller.signal,body:JSON.stringify(body),
      });
      const page = await readGalleryReply(response,16*1024+1);
      if (request !== controller || !active || scopedQuery !== query) return;
      if (controller.signal.aborted) throw new Error();
      validate(page,scopedQuery,after);
      const visible = page.items.filter((row) => !reserved(row.id));
      const newCount = visible.filter((row) => !MANAGED_GALLERY_ROWS.has(row.id)).length;
      if (MANAGED_GALLERY_ROWS.size + newCount > MANAGED_GALLERY_LIMIT) throw new Error();
      for (const row of visible) {
        MANAGED_GALLERY_ROWS.set(row.id,row);
        found(row);
      }
      rows = rows.concat(visible);
      scanned += page.items.length;
      cursor = page.next_cursor;
      finished = cursor === null;
    } catch {
      if (request === controller) failed = true;
    } finally {
      window.clearTimeout(timer);
      if (request === controller) {
        request = undefined;
        ui();
      }
    }
  }
  function update(later) {
    if (!active) return;
    const next = readQuery();
    if (next === query && (finished || request || failed || cursor || debounce)) {
      ui();
      return;
    }
    request?.abort();
    request = undefined;
    window.clearTimeout(debounce);
    debounce = undefined;
    query = next;
    rows = [];
    scanned = 0;
    cursor = undefined;
    finished = false;
    failed = false;
    ui();
    if (later) debounce = window.setTimeout(() => {debounce = undefined; void load();},200);
    else void load();
  }
  more.addEventListener("click",load);
  return {
    get rows() {return rows;},
    get done() {return finished;},
    query:update,
    setActive(next) {
      if (active === next) return;
      active = next;
      if (!active) {
        request?.abort();
        request = undefined;
        window.clearTimeout(debounce);
        debounce = undefined;
        return;
      }
      update(false);
    },
  };
}
