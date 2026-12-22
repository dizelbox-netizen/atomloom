# tradertip — онлайн-советник по акциям российского рынка

На этом Mac торговая панель, карта и графики TraderTip открываются на 18080. Карта группирует акции по отраслям и считает рост и падение по тем же котировкам, которыми окрашивает плитки. Клик по плитке открывает график этой акции. [Карта рынка](http://127.0.0.1:18080/#mapSec) · [ИИ-модуль](http://127.0.0.1:18080/ai-strategy?ticker=FESH) · [ИИ-прогноз](http://127.0.0.1:18080/ai-forecast?ticker=FESH)

Чтобы открыть песочницу на этом Mac, дважды щёлкните [Панель песочницы.command](Панель%20песочницы.command). Ярлык проверит выпуск, режим SANDBOX и счёт брокера. [Состояние выпуска](RESUME.md)

Чтобы проверить проактивную защиту, откройте [Проверка защиты.command](Проверка%20защиты.command). Она читает работающую песочницу на порту 18080, показывает режим торговли, позиции и заявки, предупреждает о расхождениях в учёте. Если исход заявки неизвестен, предупреждение появится даже при пустом портфеле. Команда не отправляет заявок. В терминале доступен вывод JSON через `./Проверка\ защиты.command --json`.

Сводка песочницы обновляется после каждого наблюдения в файле `data/sandbox-tests/SFB1/pilot-20261118/observations/ГГГГ-ММ-ДД/summary.md`. Там указаны последний подтверждённый баланс, число позиций, ограничения на вход и число сигналов, предложений и попыток отправки в наблюдаемом цикле. [Сводка 18 ноября](data/sandbox-tests/SFB1/pilot-20261118/observations/2026-11-18/summary.md)

Состояние цикла показывает блок «Заявки и автоторговля». Дневной бюджет и причину ограничения входа показывает раздел «Проактивная». ИИ-прогноз показывает доступные свечи, в том числе до 10:00 МСК. Прогноз текущего дня обновляется каждые 15 секунд. Ползунок закрепляет выбранную минуту. Для сегодняшней даты кнопка «Показать» возвращает автоматическое обновление прогноза. [Заявки](http://127.0.0.1:18080/#ordersSec) · [Дневной бюджет](http://127.0.0.1:18080/proactive) · [ИИ-прогноз](http://127.0.0.1:18080/ai-forecast?ticker=FESH)

## Как запустить песочницу на этом Mac

Откройте [TraderTip](http://127.0.0.1:18080/). Служба `org.tradertip.watchlist-sandbox` запускается при входе в macOS. Панель, [Лаборатория](http://127.0.0.1:18080/research) и API используют один порт `18080`.

Чтобы проверить сервер из каталога `tradertip` без запуска службы и браузера, выполните `./Панель\ песочницы.command --check`.

Если сервер остановлен, ярлык запустит зарегистрированную службу. В терминале для этого есть команда

```sh
launchctl kickstart "gui/$(id -u)/org.tradertip.watchlist-sandbox"
```

В [статусе](http://127.0.0.1:18080/api/execution/status) поле `environment` должно показывать `SANDBOX`. При `PRECHECK_REQUIRED` движок проверяет условия перед каждой заявкой. При `BLOCKED` ярлык выводит причину и область ограничения. Тикер означает паузу по конкретной бумаге, «Весь счёт» означает общее ограничение. Если известен срок, ярлык покажет его по Москве. [Проверить ограничения по OZON](http://127.0.0.1:18080/api/execution/status?ticker=OZON).

Не запускайте второй экземпляр поверх службы. [Сведения о выпуске и восстановлении](RESUME.md)

Десятилетний опыт на минутных свечах SBER, GAZP и LKOH охватывает ноябрь 2016 — октябрь 2026 года. После обновления симулятора его результаты можно повторно проверить командой `/private/tmp/tradertip-hna1-venv/bin/python -I -B research/continuous-decade-2026-11-16/verify_archived.py`. Команда использует версии кода и данные сохранённого опыта. [Таблица десяти расчётов](research/continuous-decade-2026-11-16/ALL-EXPERIMENTS.csv) · [Итог исследования](research/continuous-decade-2026-11-16/FINAL-REPORT.md)

### Версии профиля в песочнице

В «Автонастройке» можно выбрать отдельную свечную стратегию для расширенного подбора. API запуска также принимает список свечных стратегий в поле `strategies`. Выбор действует на один запуск и сохраняется в отчёте вместе с исходными настройками. Повтор прерванного запуска использует этот снимок. В подписанном пакете для явно выбранного набора должен быть тот же `--strategy`.

В «Истории запусков» можно сохранить кандидата из завершённого отчёта, прошедшего условия подбора. При сохранении панель передаёт пару `runId` и `reportSha256`, чтобы новый запуск или прерванный пересчёт не подменили выбранный отчёт. Сохранённый кандидат поступает на независимую проверку.

После сохранения результата подбора команда `tradertip --portfolio-release --action candidate --data <каталог> --proposal <ID>` выводит параметры кандидата, версию и контрольную сумму отчёта, даты использованных выборок и нижнюю границу `minDevelopmentEnd`. Начало независимой проверки должно быть позже этой границы и учитывать данные, использованные вне отчёта. Идентификатор кандидата доступен в разделе «Автонастройка».

Поле `presetDraft` содержит параметры кандидата, которые можно перенести в стартовый пресет, с точностью исходного отчёта. Поле `candidate` содержит все параметры расчёта. Экспорт также показывает начальный капитал и сохранённые лимиты Sandbox. Проверка подписанного пакета сверяет с исходным отчётом лимиты, издержки и параметры из `presetDraft`, включая значения, полученные из настроек запуска по умолчанию.

Для ORB результат независимого расчёта экспортирует `python3 -B research/prospective_orb_review.py --repo .`. Команда возвращает код 0 и JSON кандидата, если выбор и денежные итоги сошлись с сохранёнными расчётами. Пока идёт проверка или кандидат отклонён, она возвращает код 2 и причину. Сохранённый JSON принимает `tradertip --portfolio-release --action register-orb --data <каталог> --orb-candidate <файл>`. По полученному `proposalID` команда `candidate` показывает вариант входа, минутный интервал, сверенные результаты и лимиты Sandbox. Для выбора профиля нужен подписанный пакет с отдельной брокерской сверкой. [Протокол ORB](research/orb-confirmation-sandbox-2026-11-27/REPORT.md)

Команда `tradertip --portfolio-release --data <каталог>` показывает выбранную версию, предыдущую версию и `selectionID`. Для выбора проверенного пакета добавьте `--action activate --expected <selectionID> --package <файл> --account <счёт> --trusted-public-key <ключ>`. Для отката укажите `--action rollback`, текущий `selectionID`, счёт и ключ. Пакет для отката уже лежит в хранилище. Его подпись, срок и привязка к бинарнику и счёту проверяются заново.

Команда `tradertip --portfolio-release --action verify-package --data <каталог> --package <файл> --account <счёт> --trusted-public-key <ключ>` проверяет пакет и сохранённый результат кандидата по тем же правилам, что и при активации. В ответе указаны версия профиля, исходный кандидат и пересчитанные финансовые показатели. Команда работает в режиме чтения.

Перед подписанием отчёт можно пересчитать командой `tradertip --portfolio-release --action evaluate --evaluation <файл>`. Для допуска нужны сверенные исполнения и комиссии, архив исходных ответов стакана и оценки всего капитала за период независимой проверки. Каждая оценка сходится с деньгами и стоимостью открытых позиций по последним полученным bid. Подпись закрепляет SHA-256 архива. Панель показывает результат за период, годовой пересчёт, просадку и худшие день и месяц. Старые финансовые отчёты открываются для анализа. Для активации или отката нужен подписанный пакет текущего формата. [Формат и проверка](research/portfolio-evaluation-2026-11-19/REPORT.md#привязка-к-сохранённому-стакану)

Команда `tradertip --portfolio-release --action build-evaluation --ledger <журнал.json> --market-tape <стакан.json.gz> --definition-sha256 <SHA-256 профиля> --data-sha256 <SHA-256 выборки> --entry-orders <заявки.json>` собирает отчёт. При включённой дневной квоте входов нужен полный архив принятых покупок. Передайте JSON-массив записей с `kind`, `request`, `response`, `requestedAt` и `receivedAt`. Сохраните исходные запросы и конечные ответы `GetSandboxOrderState` для биржевых идентификаторов, включая отмены без исполнения. Запросы делают по завершении периода проверки. Ответы должны поступить не позднее начала действия допуска. Независимый подписант удостоверяет источник и полноту архива. Несколько исполнений одной заявки занимают один слот в день её принятия по Москве. `evaluate` показывает итог в `acceptedEntriesByDay`.

Команда `tradertip --collect-entry-orders --ledger <журнал.json> --submissions <engine_state.json.submissions.jsonl> --token-file <файл-токена> --output <заявки.json>` запрашивает конечные состояния покупок, зафиксированных в журнале отправки движка. Она использует счёт из денежного журнала и только методы чтения Sandbox. При незавершённой сверке, ошибке брокера или несовпадении с денежным журналом команда завершается без выходного файла. Если на счёте могли подавать заявки вне движка, независимый проверяющий сопоставляет архив с остальными источниками по счёту. Успешный сбор подтверждает обработку заявок из переданного журнала.

Выбор действует при следующем запуске песочницы с `--portfolio-profile --portfolio-profile-key <ключ>` и явным счётом. Штатный запускатель `start_dashboard.py` принимает `--portfolio-profile-key <ключ>` и загружает выбранный пакет для закреплённого счёта. Движок сверяет эффективные параметры и замороженные модели до запуска торгового цикла и перед новым входом. Фактические значения настроек риска владельца входят в подписанный профиль. Ожидающее предложение на вход привязано к поколению выбора и требует нового расчёта после переключения. [Формат допуска](internal/portfoliorelease/package.go) · [Проверки выпуска и отката](portfolio_release_test.go)

Если срок ранее выбранного профиля истёк, песочница загружает его подписанные параметры для восстановления. Доступны сверка счёта, отмена незавершённых входов и сокращение открытых позиций. Новые входы закрыты. «Автонастройка» показывает причину. [Проверки восстановления](research/early-sandbox-2026-11-18/dashboard-r144-deployment.json)

При первом выборе, активации новой версии или откате запущенный движок песочницы в этом каталоге прекращает отправлять заявки, увеличивающие позицию, пока не загрузит выбранный профиль при перезапуске. Сокращения доступны при действующих проверках риска и счёта. Если CLI сообщает о конкурирующей отправке, обновите `selectionID` после её завершения и повторите переключение. Панель показывает причину остановки новых входов. [Проверки переключения](portfolio_release_test.go)

Для разбора качества исполнения есть отдельная исследовательская команда
`research/decision_benchmarks.py measure`. Она связывает решение, объём заявки,
учтённые исполнения и цену остатка через пять минут. В проверенном архивном часе
публичные котировки ISS отставали примерно на 15 минут. Команды воспроизведения,
правила учёта пропусков и тестовый пример приведены в [отчёте](research/decision-benchmark-2026-11-17/REPORT.md).

При запуске с `--trade` движок читает расписание TQBR из `session-schedule.json` в рабочем каталоге.
Другой путь задаёт `--session-schedule`. Для входа нужны действующая проверенная публикация
и допуск конкретной акции. При отсутствии публикации движок закрывает новые входы,
продолжает сверять портфель и обслуживать сокращения позиций. Порядок подготовки файла
и ограничения источника описаны в [инструкции](research/runtime-session-parity-2026-11-17/implementation/REPORT.md).

При запуске r6 движок запоминает последнюю принятую версию в каталоге счёта. При откате публикации он закрывает новые входы и сохраняет известные границы защитного выхода. [Проверка на холодном старте](research/schedule-restart-2026-11-18/REPORT.md)

Событийный бэктестер поддерживает `session_allocation` в исследовательском протоколе.
Режим `after_loss` уменьшает базу для новых входов после убыточной сессии и
возвращает обычные лимиты после прибыльной. Долю задаёт `fraction`.
Настройка действует со следующей сессии, а доходность считается на весь счёт.
В первом опыте на M0 доля 1/50 снизила убыток, но преимущество переключения
не подтвердилось. [Конфигурация, сравнение контролей и команды](research/session-capital-2026-11-18/REPORT.md)

Уточнение владельца: прежняя торговля выполнялась в песочнице брокера;
отдельная offline-копия не нужна. В [SIP1](research/sandbox-inplace-2026-11-13/REPORT.md)
штатный reader уже проверил существующий checkpoint на месте, без записи и
копирования данных аккаунта. Он читается новым кодом, но требует сверки с
брокером; это не установка кандидата и не обновление работающего процесса.
Прежнее ожидание пути к копии снято. Средства переноса остаются необязательными.

[RAL1](research/runtime-account-lease-2026-11-13/REPORT.md) исправляет подтверждённый
конкурирующий запуск одного счёта: ownership ОС берётся до журнала и SDK,
включая broker-backed web без автоторговли. Целевые process-death и race tests
прошли; полная приёмка нового исходного набора отмечается отдельно. Старый
работающий бинарник этот protocol не приобретает, поэтому параллельный запуск
новой версии на том же счёте не разрешается автоматически.

## Настройки риска

Текущие значения вынесены в [risk_config.json](risk_config.json) и автоматически
читаются новым кодом при старте. Их можно менять в файле: риск на сделку 0,8%,
лимит по бумаге 5%, дневной предел потерь 2%, до 50 входов за день.
Явные CLI-параметры имеют приоритет над `--profile`, профиль — над файлом риска.
Посмотреть итоговые настройки без брокера и торговли можно командой `python3.13 -IB tools/clean_build.py -- go run . --show-risk-config`.
Правки применяются при следующем запуске. Нулевые незаданные ограничения не
разрешают LIVE. [Описание и проверки](research/risk-config-2026-11-12/REPORT.md).
Работающий trader в этой задаче не перезапускался.
В [RMT1](research/risk-config-transfer-2026-11-12/REPORT.md) добавлен явный
перенос файла риска: plan v2, общий read-only Go decoder, сохранение проверенных
байтов и привязка к `runtime/risk_config.json`. Старый неполный план больше
не пропускает найденный файл молча. Текущие лимиты сохранены.
[Предыдущий проверенный пакет RMT1](research/risk-config-transfer-2026-11-12/DELIVERY.md).

В [EC1](research/execution-controls-2026-11-13/REPORT.md) устранено неявное
изменение режима исполнения через GET, пустой или неоднозначный JSON.
Переключатели принимают только POST с явным boolean; браузерные управляющие
запросы с чужого origin отклоняются до обработчиков. Текущие лимиты сохранены.
Полный Go race/short, vet/build, 184 browser checks и 42 extracted checks
прошли; skips раскрыты. [Предыдущий проверенный кандидат EC1](research/execution-controls-2026-11-13/DELIVERY.md)
не установлен, действующий trader не перезапускался, внешняя Sandbox-приёмка NOT_RUN.

В [MC1](research/manual-control-2026-11-13/REPORT.md) ручное подтверждение
сохраняется в checkpoint до ответа HTTP 200 и восстанавливается при запуске.
Автоматическая заявка повторно проверяет режим перед отправкой. Сохранённый
manual не снимается значением auto из defaults или профиля. Для явного
переключения используется прежний `--execute=auto|manual` или owner POST.
3 758 Go-тестов, 184 browser checks, 14 проверок совместимости состояния
и 43 проверки извлечённого архива прошли; 89 skips раскрыты.
[Предыдущий проверенный кандидат MC1](research/manual-control-2026-11-13/DELIVERY.md)
не установлен. Все 18 текущих параметров риска сохранены; работающий процесс
не менялся. Старый EC1 reader отвергает новый checkpoint: удалять поле режима
или понижать версию состояния ради отката нельзя.

В [CO1](research/control-observability-2026-11-13/REPORT.md) исправлен ответ
об отмене переключения режима и добавлена запись результатов управления в
существующий журнал решений песочницы. Запись выполняется после освобождения
блокировок движка: зависший audit writer не мешает ручному запрету автоматики.
Новый read-only `--execution-control-audit-check` проверяет externally pinned
sealed журнал до запуска брокера. Полная прежняя история режима не заявляется.
3 770 Go-тестовых функций, 184 browser checks, 28 compiled проверок совместимости
и 45 проверок извлечённого архива прошли; 89 skips раскрыты. Ошибка временной
границы старого fixture подтверждена диагностикой и исправлена с сохранением
строгого production reader; 500 повторов исправленного сценария прошли.
[Предыдущий проверенный кандидат CO1](research/control-observability-2026-11-13/DELIVERY.md)
не установлен. Все 18 текущих значений риска и работающий trader сохранены;
внешняя Sandbox-приёмка NOT_RUN, VALIDATED_OOS=false.

В [CU1](research/control-ui-2026-11-13/REPORT.md) переключатели исполнения
получили явные состояния ожидания и сверки. Опрос не подменяет значение
команды; ошибки и потеря ответа не вызывают повтор POST. Управление при
неизвестном, устаревшем или неполном состоянии отключено. 108 целевых Go-тестов,
207 browser checks и 47 проверок извлечённого архива прошли. Текущий полный
Go-набор не повторялся: все существующие Go-файлы и зависимости совпадают с
полностью проверенным CO1; gate архива проверяет эту область отдельно.
[Последний проверенный кандидат CU1](research/control-ui-2026-11-13/DELIVERY.md)
не установлен. Риск-конфиг и работающий trader сохранены; внешняя Sandbox-приёмка
и независимая экономика остаются незавершёнными.

Для отдельного наблюдения песочницы добавлена утилита
[`sandboxcheck`](cmd/sandboxcheck/main.go). Она проверяет существующий счёт,
портфель, активные заявки и до трёх инструментов через разрешённые GET RPC.
Торговый движок не запускается; успешное наблюдение сохраняет `NO_TRADE`.
[Проверки, ограничения и внешний запуск](research/sandbox-health-2026-11-13/REPORT.md).
Реальная проверка подключения к песочнице этим инструментом ещё не выполнялась.

## Текущее состояние на 13 ноября 2026 года

Актуальная [проверка полного ТЗ](research/completion-audit-2026-11-13/REPORT.md)
содержит 34 требования с раздельными статусами реализации, программной проверки,
экономических доказательств и внешней приёмки. Перепроверены 64 pins CU1,
сохранённый полный Go-прогон CO1 и прежний ledger. Эти проверки артефактов не
выдаются за новые запуски всех тестов или новые финансовые эксперименты.
Все 18 текущих параметров риска уже взяты из конфига; повторно назначать их
владельцу не требуется. **Кандидат не установлен, внешний sandbox NOT_RUN,
VALIDATED_OOS=false.** ORB-CF1 нельзя оценивать раньше 24.12.2026 00:00 МСК.

Добавлен [CC1 — отчёт покрытия календарём](research/calendar-coverage-2026-11-13/REPORT.md)
в существующем `calendarcheck`: он отдельно считает декларацию, доступную в
начале свечи и при её завершении. Двадцать package tests с race, vet и сборка
прошли в изоляции. Независимый reader сверил 19 956 старых минут FD1: 7 800
покрыты прежним гипотетическим окном, 7 329 лежат вне него, у 4 827 нет даты в
декларации. Это конкретизация пробела данных, а не доказательство реального
расписания, пропущенных свечей или торгового преимущества. Новый инструмент
собран отдельно; прежний архив CU1 и работающий trader не заменены.

[FS1](research/fd1-session-sources-2026-11-13/REPORT.md) затем сохранил официальные
планы торгов 04/07/08.11.2026 и изменение основной сессии с 23.03.2026.
Шесть raw responses и PDF-таблица проверены; исторический допуск конкретных
бумаг и actual halts остаются неизвестными. Декларация и результаты старого
пилота не переписывались, нового расчёта доходности нет.

[FE1](research/fd1-eligibility-2026-11-13/REPORT.md) отдельно сверил уже сохранённые
суточные допуски SBER/GAZP/LKOH: на восьми датах у всех трёх бумаг сообщены
Y/Y/Y для morning/evening/weekend. Семь новых Python-тестов и отдельный raw
reader прошли; 19 956 clocks связаны с 24 дневными наблюдениями без переноса
дат и выдачи торгового допуска. Проверка официального news-index сохранила
конкретный непокрытый интервал; отсутствие остановок не заявляется.

[FN1](research/fd1-news-continuation-2026-11-13/REPORT.md) закрыл этот интервал
в наблюдаемой последовательности ISS: 300 уникальных заголовков, 206 внутри
FD1, три новых original notices сопоставлены по code/ISIN. Исправлен дефект
короткой промежуточной страницы, все 15 текущих Python-тестов прошли; BEFORE
и отдельный raw replay сохранены. Это подтверждение целостности ограниченного
набора sources, без заявления о полном actual halt state. Рабочий trader,
календарь, риск и прежний CU1 archive не менялись.

[LAT1](research/advisor-transport-2026-11-13/REPORT.md) исправил два подтверждённых
дефекта optional local advisor: переход на другой endpoint при HTTP redirect
и незакрытый error response. Окончательные 13 advisor/daily и 4 quality
compatibility Python-теста прошли; BEFORE failures сохранены. Patch проверен
в обе стороны. Старые запечатанные jobs и CU1 archive им не обновлены;
это отдельная исследовательская поправка для следующего контролируемого выпуска.
Параметры риска сохранены в конфиге, actual Ollama и брокер не вызывались.

В [ER1](research/runtime-restore-2026-11-12/REPORT.md) исправлен подтверждённый
P0 startup defect: provider hold создавался до назначения account journal path,
поздняя привязка корректно считалась unknown source и блокировала сокращение.
Обе ветки main теперь используют owned-path bootstrap до module attachment;
independent guard и risk limits не ослаблены. Full platform/layout → реальный
engine/provider/risk/API пройден в 20 synthetic сценариях без skips. Before
source воспроизводит оба отказа, AFTER сокращает известную позицию с удержанием
новых entry. 54 Go packages race/short, vet/build,
176 browser checks, 59 startup guards и 34 extracted checks
PASS. Initial failures и AST-adapter correction сохранены.
[Кандидат](research/runtime-restore-2026-11-12/package08/tradertip-candidate.tar.gz)
не установлен; actual state и working services не менялись. Полный аудит
оставшихся требований выполнен по ссылке выше; owner inputs, actual sandbox
и independent economics pending. Goal ACTIVE, новых financial experiments нет.

В [SL1](research/runtime-layout-2026-11-12/REPORT.md) реализована подготовка
отдельного runtime layout из pinned SG1 copy: financial/account/shared/model/
AI2/research/custom bytes сохраняются, model/execution IDs и holds не меняются.
Native aiconfig переносит только storage.path с раздельными old/new identities;
source encoding сохраняет empty lists. Verify восстанавливает read-only SG1
view через hardlinks без original roots/input bundle и отклоняет stale absolute
selectors после перемещения layout. Startup/training/restoration не разрешены.
54 Go packages race/short, vet/build,
176 browser checks, 17 Python tests,
25 runtime CLI cases,
13 aiconfig cases,
59 startup refusals и 34 extracted checks PASS.
[Кандидат](research/runtime-layout-2026-11-12/package08/tradertip-candidate.tar.gz)
не установлен; actual state и working services не менялись. Keyless engine
restoration rehearsal, owner inputs, external sandbox и independent economics
остаются; goal ACTIVE. Новых financial experiments или проверки 200–300% нет.

В [SG1](research/platform-transfer-2026-11-12/REPORT.md) подготовлен единый
bounded offline copier: financial recovery + exact model-store closure + явно
выбранные policies/behavior/account-model/advisory/raw/research archives.
Native readers read-only, external pins и exact inventory; bytes/IDs/holds и
отклонённые исследования сохранены. Owner-only profile проверяется до output,
source mutation не копирует новые непроверенные profile bytes. Полное
восстановление, original configuration и source quiescence не аттестованы.
53 Go packages race/short, vet/build,
176 browser checks, 21 Python tests,
15 transfer CLI cases,
59 startup refusals и 29 extracted checks PASS.
[Кандидат](research/platform-transfer-2026-11-12/package09/tradertip-candidate.tar.gz)
не установлен; working trader/consoles/actual state не менялись. Runtime-copy
preparation, owner limits, external sandbox и independent economics pending.
Общий goal ACTIVE; новых financial experiments и проверки 200–300% нет.

В [BS1](research/behavior-startup-2026-11-12/REPORT.md) подключение поведения
унифицировано: один strict owned source до broker/model I/O, одинаковый Apply
в web/non-web после recovery. Enabled missing/invalid даёт persistent entry
hold с сохранением сокращений; disabled не читает файл и не снимает старые
holds. Read-only `--behavior-source-check` и main UI показывают frozen source
provenance без торгового допуска. 53 Go test
packages race/short, vet/build, 176 browser checks, 14 source-check cases,
6 study CLI cases, 59 startup guards, 14 modelcopy cases, 13 aiconfig cases и
25 extracted checks PASS. Пропуски и before failures сохранены.
[Кандидат](research/behavior-startup-2026-11-12/package10/tradertip-candidate.tar.gz)
не установлен; trader/consoles/actual models/source не менялись. Full platform
transfer, owner limits и external sandbox pending; OOS/LIVE не разрешены.
Общая цель ACTIVE, новых financial experiments или проверки 200–300% нет.

В [BE1](research/behavior-research-isolation-2026-11-12/REPORT.md) исследование
поведения отделено от active rules: immutable drafts, input/policy IDs,
проверяемая сводка и selected data/raw roots. Future/bad cache не становится
кандидатом. UI различает research/legacy, очищает stale metrics и не отменяет
pending запрос каждым автоматическим опросом. 53
Go test packages race/short, vet/build, 163 browser checks, 6 actual study CLI
cases, 59 startup guards, 14 modelcopy cases, 13 aiconfig cases и 24 extracted
checks PASS. Пропуски и неудачный первый browser run сохранены.
[Кандидат](research/behavior-research-isolation-2026-11-12/package10/tradertip-candidate.tar.gz)
не установлен; trader/consoles/actual models не менялись. Startup behavior
parity, full platform migration и broker sandbox ещё не завершены. Общая цель
ACTIVE; новых financial experiments, OOS/LIVE-допуска и подтверждения 200–300% нет.

В [MG1](research/model-store-transfer-2026-11-12/REPORT.md) устранён тихий
возврат training-store к legacy данным после потери активированного head.
Новый offline `modelcopy` сохраняет и проверяет точные training/forecast
versions, retained closure, веса/калибровки и activation в новой папке.
53 Go test packages race/short, vet/build,
151 browser checks, 14 modelcopy cases, 59 main startup cases, 13 aiconfig cases
и 24 extracted checks PASS. Skips и неудачные попытки сохранены.
[Кандидат](research/model-store-transfer-2026-11-12/package10/tradertip-candidate.tar.gz)
не установлен; trader/consoles/actual models не менялись. Это model-store
transfer, не полная миграция платформы. Broker sandbox, owner limits и
независимая экономическая проверка остаются pending. Общая цель ACTIVE.

В [AI-C1](research/ai-config-2026-11-12/REPORT.md) исправлена конфигурация ИИ:
read-only strict atomic overlay, explicit missing/error без partial cfg,
один startup snapshot до broker/key/account/model I/O и запрет ночного
research fallback при invalid cfg. Новый offline `aiconfig` создаёт только
NEW defaults или читает provenance, без моделей/брокера/активации.
53 Go test packages race/short, vet/build,
151 browser checks, 59 compiled startup cases, 13 standalone-tool cases
и 22 extracted checks PASS; skips/неудачные попытки раскрыты.
[Кандидат](research/ai-config-2026-11-12/package07/tradertip-candidate.tar.gz)
не установлен; trader/console/models не менялись. Full model/forecast graph
transfer, broker sandbox и independent economic admission остаются pending.
Общая цель ACTIVE; новых financial runs или OOS/LIVE-допуска нет.

В [PC1](research/proactive-config-2026-11-12/REPORT.md) майнинг отделён от
active config: immutable research-only drafts сохраняют также rejected reports.
Main и A/B используют один strict partial-overlay decoder; invalid settings
отказывают до broker/key/account I/O. UI различает файл/runtime, показывает
source hashes и очищает все шесть panels при недоступности. 53
Go test packages race/short, vet/build, 151 browser checks, 46 compiled startup
controls и 21 extracted checks PASS; skips и неудачные попытки раскрыты.
[Кандидат](research/proactive-config-2026-11-12/package08/tradertip-candidate.tar.gz)
не установлен, trader/console не менялись. [Карта 25 артефактов](research/proactive-config-2026-11-12/SOURCE-INVENTORY.md)
source-only; полный перенос моделей/прогнозов и sandbox остаются NOT_RUN.
Общая цель ACTIVE; экономического/OOS/LIVE-допуска нет.

В [PW1](research/registry-writer-2026-11-12/REPORT.md) исправлена молчаливая
потеря proactive outcomes: checked append, durable pending intent, sticky
диагностика, unknown totals при сбое, сохранение pending в offline copy.
Финансовый close проверен отдельно: net 97.90 ₽ учитывается один раз при
отказе analytics writer. 53 Go packages race/short,
vet/build, 17 Python tests, 147 browser checks, 34 compiled negative cases
и 21 extracted smoke checks PASS; skips раскрыты. [Кандидат](research/registry-writer-2026-11-12/package07/tradertip-candidate.tar.gz)
подготовлен, не установлен; рабочие trader/console не менялись.
Общая задача ACTIVE, broker sandbox/OOS NOT_RUN; 200–300% не подтверждены.

В [PH1](research/proactive-history-2026-11-12/REPORT.md) исправлена история
проактивного модуля: источник controller/выбранного счёта вместо общего
реестра, strict JSONL, раздельные направления, unknown вместо ложных нулей,
deadline и защита от запоздалых ответов. Legacy outcomes не импортируются
в текущие plan counters, budget или обучение. Offline copier сохраняет
branches.jsonl; два реальных synthetic relocate+RestoreState проверены.
53 Go packages race/short, vet/build, 16 Python tests, 146 browser checks,
34 compiled negative cases и 20 extracted smoke checks PASS; 89 skips
раскрыты. Source difference full/current — только дополнительная test
function, production и binary совпадают. [Архив](research/proactive-history-2026-11-12/package11/tradertip-candidate.tar.gz)
и [передача](research/proactive-history-2026-11-12/DELIVERY.md) сохранены.
Пакет не установлен; рабочие trader/console не менялись. Общая цель ACTIVE,
внешняя sandbox-приёмка и независимый economic допуск остаются NOT_RUN.

В [PQ1](research/prospective-quality-2026-11-12/REPORT.md) добавлен независимый
наблюдатель качества завершённых зарегистрированных дат: source hashes,
минутные пропуски, preopen lot/tick и причины data review. Он установлен
отдельной службой каждые пять минут; следующий scheduled pass подтверждён.
Исправлены потеря cached day, переполнение job counters и мобильный перенос
хеша. 53 Go test packages с race/short, vet/build,
15 Python tests, 134 browser checks, 34 compiled negative
startup cases и 17 extracted smoke checks PASS; skips раскрыты.
На этом этапе консоль PQ1 работала отдельно в режиме просмотра без брокера.
Сейчас исследования открываются в [Лаборатории](http://127.0.0.1:18080/research).
[Архив кандидата](research/prospective-quality-2026-11-12/package30/tradertip-candidate.tar.gz)
и [инструкция передачи](research/prospective-quality-2026-11-12/DELIVERY.md)
сохранены. Торговая сборка не установлена, sandbox NOT_RUN; owner limits
ожидаются. Экономический период ORB-CF1 закрыт до 24.12.2026 00:00 МСК,
200–300% годовых не подтверждены. Общая цель ACTIVE.

В [CFG-R1](research/startup-profile-2026-11-12/REPORT.md) закрыт обход
owner-only CLI через JSON-пресет: режим/разрешение LIVE, account, credentials
и пути состояния больше не берутся из preset; обязательные LIVE-лимиты
требуют исходных явных CLI владельца. Profile полностью проверяется до
применения; ошибочный отклоняется без частичных изменений. Исправлено
настоящее имя portfolio cache в offline copier.
53 Go test packages с race/short, 3614 функций, vet/build и 122 browser checks
прошли; 89 test skips и 9 packages без tests явно раскрыты. Compiled startup:
34 ожидаемых отказа PASS. [Новый кандидат](research/startup-profile-2026-11-12/package09/tradertip-candidate.tar.gz)
прошёл 14 проверок после распаковки; [состав и ограничения](research/startup-profile-2026-11-12/DELIVERY.md).
Пакет не установлен; рабочие службы и настоящий account state не менялись.
Недостающие owner limits запрошены, но не подставлены из defaults.
Broker sandbox NOT_RUN, LIVE/OOS не одобрены, общая цель ACTIVE.

В [MIG-R1](research/state-migration-2026-11-12/REPORT.md) реализована
offline-копия финансового recovery набора и проверен настоящий RestoreState
после переноса: partial fills, комиссии, стоп, submissions, outbox, риск,
holds и старые adaptive epochs. 15 Python tests, 63 Go functions / 140 с
subtests и vet PASS; девять synthetic relocations и 18 compiled schema cases.
Настоящий account state не читался, работающие службы не менялись;
фактическая миграция и broker sandbox остаются NOT_RUN. Это не полный
перенос моделей/shared policies и не торговый допуск.

В [RL1](research/run-ledger-2026-11-12/REPORT.md) добавлен единый реестр в
лаборатории: 656 сохранённых результатов, 3 ошибки, 7 незапущенных задач;
все 523 опубликованные строки связаны с исходными результатами. Поиск,
фильтры, пагинация, детали и проверенный CSV работают. 14 Python tests,
24 Go functions с race/short, 122 browser checks, vet/build PASS;
независимо сверены 941 input file и область исторического учёта.
[Новый кандидат RL1](research/run-ledger-2026-11-12/package12/tradertip-candidate.tar.gz)
прошёл 12 проверок после распаковки; [состав и ограничения](research/run-ledger-2026-11-12/DELIVERY.md).
Он не установлен, действующий trader/console не обновлялись, broker sandbox
NOT_RUN. 200–300% годовых и OOS-допуск не подтверждены; общая задача ACTIVE.

Подготовлен [единый пакет REL-R1](research/product-release-2026-11-12/REPORT.md):
текущий Go/UI binary, согласованные V8 publisher/worker и безопасный preview.
28 проверок checkpoint и 10 проверок распакованного продукта прошли;
первая новая ежедневная публикация фактически проверена, 523 прежних
результата сохранены. [Архив кандидата](research/product-release-2026-11-12/package07/tradertip-candidate.tar.gz).
Пакет не установлен, broker sandbox NOT_RUN, торгового/OOS-допуска нет.

В [PROD-A1 — приёмка продукта](research/product-acceptance-audit-2026-11-12/REPORT.md)
проверены восемь исходных разделов и лаборатория. Исправлено зависание
обновления исследовательского отчёта: тайм-аут, очистка старых показателей,
защита от поздних ответов и сохранение фильтров. Полный Go race/short, vet/build
прошли; финальные browser workflows — 107 checks PASS. Сборка подготовлена,
не установлена; внешняя broker sandbox-приёмка и экономический допуск ещё
не получены. Общая задача ACTIVE. [Карта готовности](research/product-acceptance-audit-2026-11-12/MODULE-MATRIX.md).

В [HC2](research/READINESS-2026-11-12-HC2.md) private broker evidence привязана
к Engine-владельцу и native RunID. Чужой контекст не может принять её при
совпавших numeric epochs или изменить owner's receipt. Versioned current
cycle/preflight/guards связаны с closing checkpoint; legacy identity не
придумывается. 9 новых функций; 53 Go packages race/short, vet/build,
8 Chromium checks и 200 CLI cases PASS. Полная prior epoch history ещё gap.
Сборка не установлена в trader; весь продукт ещё не завершён.

В [HC1](research/READINESS-2026-11-12-HC1.md) native checkpoint version 3
фиксирует minimum original hold prefix и локальный position snapshot.
Исчезнувший/чужой prefix блокирует потенциально повторную reduction, original
file сохраняется. Origin обязателен, writer не допускает downgrade/cache bypass;
старые версии 0–2 читаются. 7 новых функций; 53 Go packages race/short,
vet/build, 8 Chromium checks и 184 CLI cases PASS. Полная prior epoch history
остаётся gap. Торговая сборка не установлена; весь продукт ещё не завершён.

В [HB1](research/READINESS-2026-11-12-HB1.md) независимые final guards связаны
общим checker с заявкой, исходной версией позиции и original hold prefixes.
Закрыты четыре coherent gaps: Action, Held, пропуск/перестановка stages.
9 новых функций; 53 Go packages race/short, vet/build, 8 Chromium checks и
164 CLI cases PASS. Пропуск adapter guard сохраняет fill и блокирует новые
входы. Checkpoint/epoch history остаётся gap; legacy не получает выдуманную
provenance. Сборка не установлена, трейдер не менялся; продукт ещё не завершён.

В [HJ1](research/READINESS-2026-11-12-HJ1.md) исправлено разрешение
потенциально повторного reduction при неизвестном hold source. Строгий
reader сохраняет повреждённый файл и uncertainty; новые события связаны
prefix chain. Actual final guards сохраняют прочитанные restrictions/ref.
11 новых функций, 53 Go packages race/short, vet/build, 8 Chromium checks и
128 CLI cases PASS. Common runtime hold join и checkpoint/epoch lineage
ещё не завершены. Сборка не установлена, трейдер не менялся.

В [AH1](research/READINESS-2026-11-12-AH1.md) исправлена потеря independent
holds после успешного checkpoint при отказе/потере основного journal.
Versioned backup Issues/Uncertain восстанавливается только объединением;
writer не удаляет сохранённые ограничения даже через cache shortcut.
11 новых функций, 46 целевых, 53 Go packages race/short, vet/build,
8 Chromium checks и 101 CLI case PASS. Старые checkpoints читаются, старая
сборка отказывается читать новый раздел: downgrade не бесшовный. Полная
hold/epoch lineage ещё не доказана. Сборка в trader не установлена.

В [AC1](research/READINESS-2026-11-12-AC1.md) фактически потреблённые
blocking/sizing/final reads связаны со своими original journal prefixes.
Новый opt-in runtime checker повторяет переходы и сверяет точный snapshot;
поздние изменения не заменяют исходные inputs. 53 Go packages race/short,
vet/build, 8 Chromium checks, 20 новых и 49 прежних CLI cases PASS.
Checkpoint/epoch и independent hold lineage остаются gap; общий admission
blocker сохранён. Торговая сборка не установлена, trader не менялся.

В [AE1](research/READINESS-2026-11-12-AE1.md) исправлен ложный conflict
одинаковых сохранённых сделок. Original journal записывает configuration,
outcome/rebuild, day/reset и checkpoint consumption, включая rejected inputs;
readonly CLI воспроизводит captured prefix текущим детерминированным кодом.
53 Go packages race/short, vet/build, 8 Chromium checks, 10 новых и 49 прежних
CLI cases PASS. Полный admission provenance остаётся false: consumed runtime
bindings и checkpoint/epoch lineage ещё не завершены. Сборка не установлена.

В [OA1](research/READINESS-2026-11-12-OA1.md) закрытая сделка проходит
финансовый intake до подтверждения outbox, включая recovery. Прежний startup
мог потерять второй подтверждённый убыток и оставить полный размер входа
вместо настроенного уменьшения. Финансовые запреты теперь сохраняются
независимо от включённости адаптации; защитные сокращения доступны.
10 новых функций, 44 целевые проверки, 53 Go packages race/short, vet/build,
8 browser checks и 49 CLI cases PASS. Торговая сборка не устанавливалась;
полное происхождение всех admission/hold событий остаётся отдельным gap.

В [HC1 — восстановление адаптации](research/adaptive-hold-recovery-2026-11-12/REPORT.md) исправлена потеря сохранённого
запрета новых входов при startup после загрузки свежей истории и при повторной
пересборке окна. Актуальная история сохраняется, protective exits доступны.
Пять новых функций, 33 целевые проверки, 53 Go packages race/short, vet/build
и восемь браузерных проверок прошли. Торговая сборка не установлена.

В [DP1](research/READINESS-2026-11-12-DP1.md) восстановлены исследовательские
роли после обновления SQLite: проверка старого автора теперь учитывает точный
набор файлов каждого вида диагностики и независимо пересчитывает результат.
102 Python tests прошли без ошибок, пропусков и незакрытых ресурсов.
В изолированной копии первый запуск выполнил шесть ролей, повторный — ноль.
Установленный worker снова показывает `OBSERVING`; 523 опубликованных
результата и лимиты сохранены. Ежедневный публикатор обновлён с прежним
расписанием 09:10; его новая фактическая публикация ещё ожидается.

Предшествующий [AP2](research/READINESS-2026-11-12-AP2.md) исправил расхождение
online/reload admission, блокировку при неизвестной комиссии и сохранение
защитных выходов. Учёт денежных потоков после partial exits исправлен в
[AF1](research/READINESS-2026-11-12-AF1.md). Торговая сборка в работающий
процесс не устанавливалась; фактическая приёмка в песочнице брокера не
выполнена. Исследование ORB-CF1 ожидает заранее объявленный период до
24 декабря. `VALIDATED_OOS=false`, `LIVE_APPROVED=false`; доходность
200–300% не подтверждена. Весь продукт ещё не принят, общая задача ACTIVE.

## История этапов — состояние на момент соответствующей проверки

В [IR1](research/READINESS-2026-11-11-IR1.md):
исправлен R после докупок и partial exits; исходный nominal risk сохраняется
по original order sizing и каждому entered fill, отдельно от текущей защиты.
Checkpoint/restart и повторные fills не переписывают denominator. Legacy
R не получает выдуманный источник; текущий Kelly требует проверяемый risk basis.
20 новых функций; 153 целевые по выбранным пакетам; 52 Go packages race/short,
vet/build; 124 browser checks; 48 прежних и 241 внешний CLI case PASS.
Независимая сверка с raw fills нашла следующий P0: средние цены и процент
закрытой сделки после partial exit/addition не соответствуют полным cash flows.
Он ещё не исправлен. Historical outcome lineage и оставшийся выпуск также
не завершены. Сборка не установлена; trader не перезапускался; broker sandbox
acceptance NOT_RUN; новых финансовых экспериментов 0. Весь продукт пока не завершён.

В [KF2](research/READINESS-2026-11-11-KF2.md)
исходная история и фактические финальные Kelly-проверки записываются в preflight
v3 и независимо воспроизводятся до adapter_guard. Новое чтение не заменяет
старое; legacy не получает покрытие задним числом. Пропущенный обязательный
callback удерживает новые входы с сохранением полученного fill.
12 новых функций; 122 целевые по выбранным пакетам; 52 Go packages race/short,
vet/build; 124 browser checks, 48 прежних и 227 внешних CLI cases PASS.
Native Cycle связывает пять final checks, сохраняя full sizing=false.
Источник начального риска R и остальные release gaps ещё не завершены.
Сборка не установлена; trader не перезапускался; broker sandbox-приёмка NOT_RUN;
новых финансовых экспериментов 0. Весь продукт пока не завершён.

В [KF1](research/READINESS-2026-11-11-KF1.md)
прямые новые входы и отправка после adapter wait независимо проверяют
Kelly-лимиты капитала и номинального stop risk. Изменение истории, pending
outbox, restore и смена риска отзывают private calibration. В финальном guard
нет чтения истории или Store.mu; защитные выходы сохранены.
17 новых тестовых функций, 110 целевых по выбранным пакетам; 52 Go packages
race/short, vet/build; 124 browser checks, 48 прежних и 193 внешних CLI cases PASS.
На момент KF1 оригинальная final Kelly receipt/replay и provenance initial
risk R ещё не были завершены. Сборка не установлена; trader не перезапускался; фактическая broker
sandbox-приёмка NOT_RUN; новых финансовых экспериментов 0. Весь продукт пока
не завершён.

В [KL1](research/READINESS-2026-11-11-KL1.md)
исправлены допуск сырых исходов в Kelly, полный множитель при ошибке чтения
и обход cap через NaN. Native sizing сохраняет исходную историю и admission;
common replay связывает Kelly с исходными множителями адаптации/модели.
11 новых тестовых функций; 51 целевая, 52 Go packages race/short, vet/build,
124 browser checks, 48 прежних и 183 внешних CLI cases PASS. На момент KL1
источник знаменателя R и independent final guard ещё не были завершены. Сборка не
установлена; trader не перезапускался; broker sandbox-приёмка NOT_RUN;
новых финансовых экспериментов 0.

В [EB1](research/READINESS-2026-11-11-EB1.md)
исправлены два panic при nil Action, потеря заданного минимума после
сокращения по деньгам и обход того же минимума прямым входом. Финальные
вычисления риска/денег выделены в детерминированные функции; защитные выходы
сохранены. 9 новых функций; 61 целевая root function, 52 Go packages race/short,
vet/build, 124 browser checks, 48 прежних и 156 внешних CLI cases PASS.
Сборка не установлена; trader не перезапускался; broker sandbox-приёмка NOT_RUN;
новых финансовых экспериментов 0. Полный sizing и весь продукт ещё не завершены.

В [SZ1](research/READINESS-2026-11-11-SZ1.md)
исходное адаптивное умножение количества акций записывается в точке sizing
и проверяется общим runtime chain отдельно от позднего cap. 8 новых функций;
62 целевые root functions, 52 Go packages race/short, vet/build, 124 browser
checks, 48 прежних и 142 внешних CLI cases PASS. Полный sizing ещё не
подтверждён. Сборка не установлена, trader не перезапускался; фактическая
broker sandbox-приёмка NOT_RUN; новых финансовых экспериментов 0.

В [AC1](research/READINESS-2026-11-11-AC1.md)
исправлен обход меньшего position limit при адаптивном ограничении капитала.
Original cap checks связаны с v2 preflight и runtime chain; позднее снижение
cap запрещает отправку. 7 новых функций; 52 Go packages race/short,
vet/build, 124 browser checks, 48 прежних и 115 внешних CLI cases PASS.
Регрессия воспроизведена на точном старом архиве. Исходное применение scale
при sizing ещё требует завершения. Сборка не установлена, trader не
перезапускался; broker sandbox-приёмка NOT_RUN; новых финансовых запусков 0.

В [AB1](research/READINESS-2026-11-11-AB1.md)
исходные блокировки адаптации и snapshot связаны с Cycle и составным профилем.
11 новых функций; 52 Go packages race/short, vet/build, 124 browser checks,
48 прежних CLI и 86 внешних CLI cases retained binary PASS. before02 выявил
ошибку нового checker на auxiliary quarantine; она исправлена, full04 PASS.
Actual sizing/capital inputs остаются отдельным gap. Сборка не установлена,
broker sandbox-приёмка NOT_RUN; новых финансовых экспериментов 0.

В [EC1](research/READINESS-2026-11-11-EC1.md)
исходные inputs и модель опыта связаны с Cycle audit и общим профилем.
10 новых функций; 52 Go packages race/short, vet/build, 124 browser checks,
48 прежних CLI и 64 внешних CLI cases retained binary PASS. before07 выявил
пробел общего профиля; он исправлен, итоговый full10 PASS. Сборка не установлена,
broker sandbox-приёмка NOT_RUN; новых финансовых экспериментов 0.
Далее — original consumption адаптации, behavior и proactive, независимый выпуск.

В [MR1](research/READINESS-2026-11-11-MR1.md)
добавлено offline-воспроизведение модели опыта из сохранённых весов и
режимной статистики. 7 новых функций; 71 model test и 29 engine guards
race/short, model vet PASS. Исходные runtime и risk файлы UC1 не изменены.
Связь с original consumption в Cycle ещё не завершена. Сборка не установлена,
песочница брокера не принята; новых финансовых запусков 0.

В [UC1](research/READINESS-2026-11-11-UC1.md) выполнена
общая сверка записанной цепочки решения, средств/риска, запроса, исполнения,
комиссий, checkpoint и следующего наблюдения счёта. Чужие сессии и смена
лимитов между решением и preflight отклоняются. Пройдены 13 новых функций,
52 Go packages race/short, vet/build, 124 browser checks, 48 прежних и
40 новых CLI cases на 7 synthetic fixtures. Новая сборка **не установлена**.
Original consumption остальных runtime modules, независимый выпуск и
фактическая broker sandbox-приёмка ещё не завершены. Новых финансовых
запусков 0; VALIDATED_OOS=false, LIVE_APPROVED=false.

Предыдущий проверенный этап — [BF1](research/READINESS-2026-11-11-BF1.md):
отложенный прогноз хранит исходные параметры, данные и результат, переживает
restart и проверяется по журналу решения. Исправлено восстановление плана
другой акции под ключом SBER. Пройдены 12 новых функций, 52 Go packages
race/short, vet/build, 124 browser checks, 48 прежних и 16 новых CLI cases.
Промежуточный full05 выявил ошибку копирования; она исправлена, full07 PASS.
Сборка **подготовлена и проверена, не установлена**. Действующий трейдер не
перезапускался. Остались общий runtime profile, независимый выпуск и
фактическая broker sandbox-приёмка. Новых финансовых запусков 0;
VALIDATED_OOS=false, LIVE_APPROVED=false. [Критерии готовности](research/forecast-buffer-origin-2026-11-11/REMAINING.md).

Ниже сохранены результаты предшествующих этапов.

В [AS1](research/READINESS-2026-11-11-AS1.md) воспроизведены и исправлены
устаревший BUY обычного/audit provider, принятие null/invalid accuracy,
panic Merge и затирание повреждённого файла после ошибки чтения.
Latched integrity status блокирует AI inputs и parameter capture до
проверенного восстановления; Load/Save сериализованы, запись durable/atomic.
Actual HTTP/Chromium показывает NO_TRADE и ошибку accuracy. Защитное сокращение
позиции сохранено. Свежий synthetic BUY прошёл actual keyless Cycle и offline
replay; независимый Decimal control отклонил 6 подмен. Пройдены 13 новых функций,
52 Go packages race/short, vet/build, 124 browser checks, 48 прежних и 70 новых
CLI cases. Пять regression functions действительно упали на frozen pre-fix коде.
Новый binary **не установлен**; далее — original buffered forecast evidence,
полный runtime release и фактическая sandbox-приёмка. Новых финансовых запусков 0.

В [AT1](research/READINESS-2026-11-11-AT1.md) исправлен обход порога качества
при известных 0% и достаточной выборке, включая отображение в подготовке
заявок. Размер байпасного входа использует accuracy исходной котировки;
изменяемая статистика после decide больше не читается. Strong BUY, цель и
accuracy фиксируются до корректировки моделью опыта и связаны с original
classifier receipt в журнале. Пройдены 9 новых тестовых функций, 52 Go packages
race/short, vet/build, 109 основных и 10 budget browser checks, 48 прежних CLI,
34 auxiliary и 17 forecast внешних CLI cases. Проверены provider+auxiliary,
auxiliary-only и отсутствие рекомендации. Новый binary **не установлен**.
Выявленные AT1 вопросы freshness и загрузки accuracy files исправлены в AS1.
Происхождение buffered task, полный runtime release и broker sandbox-приёмка
ещё требуют завершения.
Новых финансовых запусков 0; VALIDATED_OOS=false, LIVE_APPROVED=false.

В [FC1](research/READINESS-2026-11-11-FC1.md) исправлено подключение буфера
ИИ-прогноза: провайдер захватывал nil до его создания, а режим без web не
подключал buffer и AI2 store к Engine. В sandbox audit прогноз теперь
рассчитывается из одного сохранённого immutable parameter snapshot и input;
chart cache не подменяет исходные данные провайдера. Два ticker receipts,
один parameter artifact и frozen definition связаны через actual keyless Cycle
и существующий offline verifier. Пройдены 11 новых тестовых функций,
52 Go packages race/short, vet/build, 109 основных browser checks и 10 budget
checks, 48 прежних CLI и 17 новых внешних CLI-сценариев. Три дефекта
воспроизведены на frozen pre-fix коде; финансовый вклад не установлен.
Новый binary подготовлен и проверен, **не установлен**. Вспомогательные
AI reads, происхождение buffered task, полный runtime profile, independent
release и фактическая broker sandbox-приёмка ещё требуют завершения.
Новых финансовых запусков 0; VALIDATED_OOS=false, LIVE_APPROVED=false.

В AI1C рекомендация ИИ-модуля сохраняет использованный классификатор,
закрытый BarRecord, конфигурацию и результат. Исходное свидетельство проходит
через provider/Quote в sealed Cycle audit; существующий CLI сверяет score,
fired, slot признаков, сроки и optional frozen definition. Для двух тикеров
проверен один дедуплицированный model artifact. Неверные/истёкшие свидетельства
не получают допуска. Пройдены 8 новых тестовых функций, 52 Go packages
race/short, vet/build, 109 основных browser checks и 10 budget checks,
48 прежних CLI, 18 новых audit CLI и 10 startup CLI. Независимый контроль
арифметики отклонил 7 подмен. Новый binary подготовлен, **не установлен**.
На этапе AI1C проверен только provider ИИ-модуля; проверка forecast provider
продолжена в FC1. Остальные чтения AI в Cycle и full runtime equality ещё
требуют завершения.

В NP1 устранено ограничение композиции штатных ИИ-провайдеров: новые
версионированные декларации связывают ИИ-модуль, прямой/буферный прогноз
и парный ИИ2 с захваченными компонентами. Произвольный callback остаётся
неподдерживаемым; замена снимает декларацию. В keyless Engine fixture
успешно собран профиль с AI, AI2 и forecastBuffer. Пройдены 7 новых тестовых
функций, 52 Go packages race/short, vet/build, 109 основных browser checks,
10 проверок двух сценариев бюджета, 48 прежних CLI и 10 новых профильных CLI.
Новый binary воспроизводимо собран и проверен ещё 10 startup CLI-сценариями.
Декларации не подтверждают фактически потреблённые ответы моделей:
independent evaluation, runtime equality и controlled publisher остаются
незавершёнными. Выпуск **подготовлен, не установлен**.

В CB1 добавлена единая read-only проверка сохранённой сборки и замороженного
определения стратегий, настроек и компонентов. `candidateSHA256` связывает
исходники, binary, build receipt и definition. Пройдены 52 Go packages
race/short, vet/build, две новые тестовые функции и 13 внешних CLI-сценариев.
Включены настоящие компиляции и проверка существующего торгового кандидата;
его параметры в приёмке получены из keyless Engine fixture, а не действующего
процесса. Независимая оценка и controlled admission **ещё не завершены**.
Торговый выпуск не устанавливался, broker sandbox-приёмка остаётся NOT_RUN.

Установлен AP1 producer ежедневных исследований. Исправлено окно, в котором
snapshot появлялся раньше подтверждающего receipt; добавлено восстановление
sealed публикации без повторного исследования. Пройдены 109 уникальных
Python tests и приёмка с 523 сохранёнными финансовыми строками, старым worker
и старой Go-консолью. По 11 browser checks выполнены до и после установки.
Новых финансовых запусков 0; торговый процесс не обновлялся.

В GW1 исправлено принятие противоречивого типа заявки в ACK брокера.
Локальный generated gRPC стенд проверяет partial fill, резерв остатка,
отмену, закрытие, поиск по UUID и запрет повторов после неизвестного результата.
Независимый Decimal audit сошёлся с ручными суммами и отклонил 8 подмен.
Пройдены 52 Go packages race/short, vet/build, 109 browser checks, 58 CLI cases.
Обновлённый общий кандидат связывает 47 артефактов, **не установлен**.
Эти синтетические проверки не являются фактической broker sandbox-приёмкой.

Подготовлен новый общий Go/UI выпуск SS1. Исправлены два дефекта выбора
стратегий при запуске: опечатка больше не включает весь набор, исключение
применяется и к явному списку включения. Пройдены 52 Go packages race/short,
vet/build, 109 browser checks, 48 прежних и 10 новых CLI cases. Binary
воспроизводимо собран; пакет связывает 44 торговых и исследовательских
артефакта. Общий кандидат **не установлен** действующему трейдеру;
фактическая broker sandbox-приёмка остаётся NOT_RUN.

Установленный исследовательский worker выполнил первый зарегистрированный
native-пилот на публичных ценах FD1. Исправлен дефект execution clock.
Четыре BACKTEST и отдельная денежная сверка завершены. На двух днях разработки
SET получил −1 593,81 ₽, ORB −220,97 ₽ при капитале каждого 1 млн ₽.
Оба кандидата отклонены по заранее заданному критерию. Использовано пять
native-попыток из восьми, включая сохранённый технический отказ.

В исследовательскую службу установлен исправленный код фабрики. Старый
технический отказ сохраняет собственный hold, вопросы из независимо
проверенных завершённых планов доступны. Пройдены 45 программных тестов
и проверка установленной версии.

Установлены когортные бюджеты и обновлённая лабораторная панель. Цикл C2
имеет восемь доступных попыток, первый цикл сохраняет пять использованных
и три закрытых неиспользованных слота. Пройдены 59 Python tests, 51 Go package
race/short, vet/build, 109 browser checks и 48 CLI cases. Подключение
автоматического каталога завершено в PC1 ниже; архив журнала остаётся в работе.

Установлен отдельный публичный коллектор ISS MOEX для bid/ask, source clocks
и lot/tick. Подтверждены 18 tests и автоматический проход через пять минут.
В установленной v2 исправлена подмена хеша ответа в status хешами исходников;
raw/normalized captures сохранены без изменений.
Ночные снимки сохраняют пустые bid/ask и пропуски. Дневные наблюдения ещё
требуются для оценки спреда и задержки источника.

Котировки подключены к установленной исследовательской панели. Независимый
Go reader сверяет исходный ответ и раздельную свежесть сборщика/котировки.
Пустой ответ и ошибка не подменяются нулями или старыми ценами.
Пройдены 52 пакета race/short, vet/build, 119 browser checks и 48 CLI cases;
ещё по 14 проверок нового блока прошли до и после установки на 8091.
Общий торговый выпуск в действующую борду пока не установлен.

Подготовлено ORB-CF1: обычный пробой сравнивается с задержкой на одну свечу
и подтверждением удержания цены при той же задержке. Новые варианты прошли
полный набор проверок; native binary сохранён отдельно. До кода зафиксированы
20 будущих дат разработки и 10 дат проверки, максимум шесть попыток.
Установлены ограниченный сбор этих дат и worker V8: независимая проверка
исходных страниц и метаданных, атомарная подготовка каталога, привязка
регистрации к текущей когорте. На панели 8091 показан статус ожидания периода.
Пройдены 72 Python tests, 52 Go packages race/short, vet/build, 109 browser
checks, 48 CLI cases и по 11 новых проверок панели до и после установки.
Финансовых запусков нового опыта ноль; первые данные относятся к 12 ноября,
полный зарегистрированный период завершается 23 декабря 2026.

Расчёты используют сценарные допущения исторического календаря и времени
знания метаданных. VALIDATED_OOS=false. Известно 654 финансовых запуска.
В локальной истории разобраны 1 124 сделки, численно проверены 19 956
новых минутных свечей. Остаются автоматическая генерация следующих планов,
новые независимые данные, общий выпуск и фактическая broker sandbox-приёмка.
Задача ACTIVE, целевая доходность требует подтверждения.

[Актуальный статус](research/READINESS-2026-11-11-AI1C.md) ·
[Оригинальная рекомендация в журнале решений](research/recommendation-consumption-2026-11-11/REPORT.md) ·
[Штатные ИИ-адаптеры в профиле](research/native-provider-profile-2026-11-11/REPORT.md) ·
[Связка торгового кандидата](research/candidate-binding-2026-11-11/REPORT.md) ·
[Надёжная публикация исследований](research/atomic-publication-2026-11-11/REPORT.md) ·
[Брокерский протокол](research/broker-wire-lifecycle-2026-11-11/REPORT.md) ·
[Общий кандидат выпуска](research/startup-selection-2026-11-11/REPORT.md) ·
[Автоматическая подготовка опыта](research/prospective-catalog-2026-11-11/REPORT.md) ·
[Уточнение счётчика проверок](research/prospective-catalog-2026-11-11/ERRATUM-BROWSER-COUNT.json) ·
[Новая гипотеза ORB](research/orb-confirmation-2026-11-11/REPORT.md) ·
[Котировки в панели](research/quote-console-2026-11-11/REPORT.md) ·
[Публичные котировки](research/quote-feasibility-2026-11-11/REPORT.md) ·
[Когортные бюджеты](research/cohort-budgets-2026-11-11/REPORT.md) ·
[Исправление фабрики](research/native-factory-isolation-2026-11-11/REPORT.md) ·
[Выполненный пилот](research/fd1-native-pilot-2026-11-11/REPORT.md) ·
[Подключение очереди](research/native-worker-activation-2026-11-11/REPORT.md) ·
[Диагностика сделок](research/account-trade-diagnostics-2026-11-11/REPORT.md)

## История этапов

Последний этап: [SC1 — совместимость и восстановление состояния](research/state-compatibility-2026-11-10/REPORT.md).
Исправлена молчаливая потеря будущих/неоднозначных финансовых полей checkpoint.
Известный формат не менялся; неизвестный сохраняется с блокировкой операций.
Native lifecycle и независимая Decimal-проверка прошли; 110 targeted функций,
50 Go packages race/short, vet/build, 102 Chromium checks и 48 CLI PASS.
Новый binary воспроизводимо собран; согласованные компоненты **не установлены**.
[Общий статус ACTIVE](research/READINESS-2026-11-10-SC1.md),
[условия обновления](research/state-compatibility-2026-11-10/RELEASE.md).


Последний этап: [RMP1 — память, публикация и интерфейс исследований](research/reversal-memory-publication-2026-11-10/REPORT.md).
Все 491 прежняя строка сохранены, 16 RC1 добавлены; новая публикация содержит
507 строк. Проверенное отклонение ED-H1 subset передаётся пяти ролям, исходные
диагностики сохранены. Прошли 121 уникальный Python test method, 50 Go packages
race/short, vet/build, 102 Chromium checks, 40 native CLI и девять публикационных
сценариев. Воспроизводимый binary и согласованные research-компоненты
**подготовлены, не установлены**. Новых финансовых прогонов и OOS-наблюдений 0.
[Общий статус ACTIVE](research/READINESS-2026-11-10-RMP1.md),
[согласованные компоненты](research/reversal-memory-publication-2026-11-10/release-pack.json).


Последний этап: [RC1 — проверка подтверждения разворотного выхода](research/reversal-confirmation-2026-11-10/REPORT.md).
Реализованы два BACKTEST режима и независимая проверка. Выполнены 14 основных
портфельных прогонов и 2 повтора: новый выход не дал положительного net,
ветвь отклонена без дальнейшего подбора. Известно 634 финансовых запуска,
раскрытая верхняя граница множественности 644. Прошли 50 Go packages race/short,
vet/build, 94 browser checks и 40 CLI. Новый binary дважды собран идентично,
**не установлен и не запущен**. [Общий статус](research/READINESS-2026-11-10-RC1.md).

Предыдущий аудит данных: [EI3 — входы 511 прежних Python-запусков](research/python-exposure-2026-11-10/REPORT.md).
34 теста и полный temporal scan прошли; независимый stdlib reader подтвердил
все 511 сохранённых результатов. Вместе с EI2 восстановлены переданные входы
618 известных финансовых попыток. Это проверка воспроизводимости, не новые
финансовые прогоны и не VALIDATED_OOS. [Общий статус](research/READINESS-2026-11-10-EI3.md).

Последний кандидат платформы: [DPUB1 — согласованный выпуск](research/daily-diagnostic-publication-2026-11-10/REPORT.md).
Daily publication v6 и frozen roles v2 сохраняют сбор и подключают проверенную
диагностическую память. Исправлены три дефекта фонового перебора: гонка фазы,
повторное создание job и навсегда занятый слот после завершения.
Прошли 112 уникальных Python tests, 50 Go packages race/short, vet/build,
94 browser checks и 55 CLI-сценариев двух контуров. Go/UI и два research-компонента
подготовлены, **не установлены**. [Порядок выпуска](research/daily-diagnostic-publication-2026-11-10/RELEASE.md).
Общая задача ACTIVE, прибыльность/OOS и фактическая sandbox-приёмка не подтверждены.

Актуальная карта всего продукта: [36 требований и оставшиеся работы](research/platform-completion-audit-2026-11-10/REPORT.md),
[приоритеты завершения](research/platform-completion-audit-2026-11-10/BACKLOG.md).
Статус общей задачи **ACTIVE**: проверенный кандидат ещё не установлен в
работающую борду, длительная брокерская sandbox-приёмка и подтверждённое
торговое преимущество остаются незавершёнными. Локальный PAPER удалён;
песочница брокера сохранена, LIVE не включён.
Новый [аудит исторических входов EI2](research/input-exposure-2026-11-10/REPORT.md)
различает точные переданные свечи, прогрев и календарные метки прежних запусков.

Предыдущий этап: [EX1b — исходные финансовые проверки перед входом](research/entry-preflight-witness-2026-11-10/REPORT.md).
Original account/ledger/orders/quotes/risk/reservations/cash сохраняются с
durable request; записаны фактические финансовые rechecks после ожиданий.
Строго отвергаются повторные денежные JSON-ключи, legacy uncertainty сохраняется.
В лаборатории видны состояние и повреждение расчётов перед входом.
Прошли 95 targeted функций (16 новых), 50 пакетов race/short, vet/build,
94 Chromium checks и 40 CLI; отдельный reader пересчитал три native эпизода.
Полный кандидат build16 дважды собран с пустыми разными кешами, bytes совпали;
**BUILT_NOT_STARTED**, не установлен. [Текущий статус](research/READINESS-2026-11-10-EX1B.md):
задача ACTIVE, полное исполнение и весь продукт ещё не допущены.
SourceID: `76b9e64709806dcb4bda9ff462e6d22b77ea74dbe7de3b6d2a8b3e54ba4a4e00`.
Рабочие процессы не менялись; новых финансовых прогонов/OOS нет.

Предыдущий этап: [EX1a — заявки, восстановление и происхождение исполнения](research/execution-chain-witness-2026-11-10/REPORT.md).
Исправлены потеря предложений при рестарте, падения читателей pending, обрывы
API при неверных числах и потеря cycle/action при ручном подтверждении.
Прошли 109 целевых функций (11 новых), 50 пакетов race/short, vet/build,
88 Chromium checks и 32 CLI-сценария. Независимый reader проверил три настоящих
Cycle с fake broker и связь decision → request → fill → checkpoint.
Кандидат build24 дважды собран с пустыми разными кешами, bytes совпали;
**BUILT_NOT_STARTED**, не установлен. [Статус на этапе EX1a](research/READINESS-2026-11-10-EX1.md):
задача ACTIVE; остаются original final preflight witness, общий выпуск и
длительная sandbox-приёмка. Рабочие процессы не менялись. SourceID EX1a:
`b592a4e72d7dcb1f024842500fc394e2caf3c076172c449d6b9244809d5488cd`.
Финансовых попыток остаётся 618, activity-записей 23; новых рыночных прогонов
на этапе нет. Синтетические проверки не дают торговый допуск или OOS.

Предыдущий этап: [MR1 — фактические счёт, резервы и риск](research/market-risk-witness-2026-11-10/REPORT.md).
Оригинальные account/ledger/reservation observations и атомарные risk update/
CanEnter inputs связаны с решением через envelope v5 и sidecar v3. Отдельный
reader пересчитал четыре эпизода и ручной пример cash/reserve. Шесть видов
повреждённых pending rows теперь дают постоянный entry hold и конечный ответ
API вместо panic/недостоверного резерва. Прошли 15 новых функций, 72 целевых
PASS, 50 пакетов race/short, vet/build, 82 Chromium checks и 32 CLI-сценария.
Полный кандидат build15 собран дважды с пустыми разными кешами: bytes совпали;
**BUILT_NOT_STARTED**, в рабочую службу не установлен.
[Статус на этапе MR1](research/READINESS-2026-11-10-MR1.md): задача ACTIVE. Оставались
post-decision risk sizing, final broker preflight, submission/fills witness,
общий выпуск и длительная sandbox-приёмка. Рабочие база/supervisor/борда/трейдер
не менялись. SourceID MR1
`4dc6d8a9da30e98e1a65427210228cbfba915de493ce4b72de95ab7e8312acde`.
Локальных activity-записей 23, финансовых попыток 618; новых финансовых
запусков в MR1 нет. Predecision evidence не даёт торговый допуск.

[CA1 — исходный AI2 runtime](research/consumed-ai2-witness-2026-11-10/REPORT.md)
сохранил same-read observations; MR1 проверяет AI2 на фактическое capture time,
оставляя argument clock отдельно. Это не повторный запрос модели.

[DR1 — диагностическая память в daily-release v5](research/diagnostic-release-2026-11-10/REPORT.md)
подготовлен и проверен отдельно в REVIEW_ONLY, без установки постоянному worker.
ED2/ED3/ED4 сохраняются отдельно от финансовых таблиц; старый день не переписывается.

Предыдущий этап: [ED4 — исходные предложения и отбор](research/signal-cohort-2026-11-10/REPORT.md),
[RI2 — предложения и отказы в панели](research/signal-cohort-integration-2026-11-10/REPORT.md).
На 22 502 прежних предложениях движение через 15 минут от сигнала A +0,15/B −0,59 б.п.,
контроль +2,11/+1,58; положительного excess в шести фиксированных группах не получено.
Прошли 21 Python test, отдельная проверка всех меток/7200 bins/двух интервалов и replay;
50 пакетов Go race/short, vet/build, 14 целевых функций без SKIP, 29 browser checks,
9 CLI-сценариев. Локально 22 записи, 618 известных финансовых прогонов сохранены.
Новая временная консоль без брокера проверена и завершена; постоянные службы не обновлены.
[EI1](research/exposure-inventory-2026-11-10/REPORT.md) выявил 89 пропусков периода в
индексе 600 прежних попыток; 2025/2026 уже встречаются в результатах.
[Общий статус](research/READINESS-2026-11-10-RI2.md): задача ACTIVE, аналитическая
память диагностик, полный runtime witness, профильный выпуск/OOS/песочница ещё нужны.

Предыдущий этап: [ED3 — сигнал и цена исполнения](research/entry-stage-attribution-2026-11-10/REPORT.md),
[RI1 — ценовая диагностика в панели](research/entry-diagnostics-integration-2026-11-10/REPORT.md).
На 715 прежних входах движение от сигнала до контрольной цены A +1,25/B −0,32 б.п.,
модельная покупка выше сигнала на 13,08/13,49 б.п. Это диагностика, не доходность.
Прошли 19 Python tests, отдельный пересчёт 7150 метрик, точный replay;
50 пакетов Go race/short, vet/build, 14 browser checks и 6 CLI-сценариев.
ED2/ED3 и проверки RI1 опубликованы локально: 20 записей, 618 известных финансовых прогонов
сохранены. Временная broker-free консоль проверена и завершена; постоянные
борда и трейдер не перезапускались. [Общий статус](research/READINESS-2026-11-10-RI1.md):
вся задача ACTIVE, полный выпуск/OOS/длительная песочница ещё необходимы.

Предыдущая исследовательская диагностика: [ED2 — движение цены после 715 прежних входов, 10.11.2026](research/entry-markout-2026-11-10/REPORT.md).
На основном горизонте 15 минут среднее движение после входа: A +2,00 б.п.,
B −0,13; matched control +4,17/+3,97. Это не портфельная доходность или OOS.
13 unit tests, независимая проверка 2860 меток/28 344 bins и точный cold replay
прошли. [Общий статус](research/READINESS-2026-11-10-ED2.md): требуется новый
причинный отбор входов после расходов; 618 прежних портфельных попыток сохранены,
новых финансовых прогонов 0. Торговый процесс и лимиты не менялись.

Последний проверенный этап: [AP1 — одно наблюдение для двух ИИ2-признаков, 10.11.2026](research/ai2-pair-2026-11-10/REPORT.md).
Устранено смешение двух чтений AI2 в одном ticker evaluation: main подключает
модуль и прогноз одной парой. Следующая оценка заново замечает отзыв источника.
Прошли 50 пакетов race/short, vet/build, 45 целевых функций без SKIP,
16 CLI-сценариев и 82 проверки Chromium. Release04 всей программы дважды
собран с пустыми кэшами, байты совпали; кандидат не запускался.
[Общий статус](research/READINESS-2026-11-10-AP1.md): полный runtime/market/broker
профиль, независимая оценка и длительная песочница остаются необходимыми.
Работающий трейдер и борда не обновлялись; OOS и LIVE не разрешены.

Ранее проверенный этап: [PA1 — исходные параметры из торгового цикла, 10.11.2026](research/parameter-audit-2026-11-10/REPORT.md).
Опциональный sandbox-аудит сохраняет отдельный исходный профиль параметров и
потреблённую policy с привязкой к session/cycle/decision. Офлайн-проверка отклоняет
подмену, пропуски и ошибки хранения. Прошли 50 пакетов race/short, vet/build,
22 целевые функции без SKIP, 16 CLI-сценариев и 82 проверки Chromium.
Release06 всей программы дважды собран с пустыми кэшами, байты совпали;
кандидат не запускался. [Общий статус](research/READINESS-2026-11-10-PA1.md):
полный выпуск, независимая проверка стратегии и длительная песочница ещё нужны.
Действующая борда не обновлялась; OOS и LIVE не разрешены.

Ранее проверенный этап: [DP1 — связь параметров профиля с решением, 10.11.2026](research/decision-parameters-2026-11-10/REPORT.md).
Офлайн-проверка сверяет все 138 постоянных параметров, переключатель владельца,
пороги tuning и расчёт издержек. Прошли 50 пакетов race/short, vet/build,
82 проверки Chromium и восемь реальных CLI-сценариев. Из того же кода дважды
с пустыми кэшами собран побайтово одинаковый кандидат всей программы; он не запущен.
[Общий статус](research/READINESS-2026-11-10-DP1.md): полный выпуск и приёмка ещё
не завершены; работающая борда не обновлялась, OOS и LIVE не разрешены.

Ранее проверенный этап: [CI1 — изоляция циклов и восстановления, 10.11.2026](research/cycle-isolation-2026-11-10/REPORT.md).
Устранены одновременный вход двух Cycle, замена статуса владельца и восстановление
состояния во время цикла. Диагностика занятого движка возвращает явную недоступность.
Прошли 50 пакетов race/short, vet/build, 236 целевых функций без SKIP и 82 проверки
Chromium. [Общий статус](research/READINESS-2026-11-10-CI1.md): работа продолжается;
полный профиль, независимая финансовая проверка и длительная песочница ещё необходимы.
Действующий трейдер не обновлялся; OOS и LIVE не разрешены.

Ранее проверенный этап: [ME1 — связь оценки риска с отправляемой заявкой, 10.11.2026](research/mc-execution-2026-11-10/REPORT.md).
Устранён обход включённого MC при прямом размещении. Оценка связана с точной
ценой, количеством, стопом и исходным решением; повторно проверяется перед
отправкой. Ссылка сохраняется в намерении, заявке, checkpoint и исполнениях.
Проверены 50 пакетов race/short, vet/build, 218 целевых функций без SKIP,
82 проверки Chromium, включая подтверждение MC-заявки через dashboard,
и независимая сверка журналов. [Общий статус](research/READINESS-2026-11-10-ME1.md):
работа продолжается; действующий трейдер не обновлялся, OOS и LIVE не разрешены.

Ранее проверенный этап: [PM1 — причинная и воспроизводимая оценка MC, 10.11.2026](research/proactive-mc-2026-11-10/REPORT.md).
Исправлены использование будущих данных, молчаливый допуск при недостаточной
истории и обход проверки при отрицательной настройке. Runtime и бэктест
используют общую подготовку данных, ATR-барьеры и воспроизводимый расчёт.
Проверены 50 пакетов race/short, vet/build, 176 целевых функций без SKIP,
63 проверки Chromium и независимые 896 синтетических MC-траекторий.
[Общий статус](research/READINESS-2026-11-10-PM1.md): работа продолжается;
действующий трейдер не обновлялся, OOS и LIVE не разрешены.

Ранее проверенный этап: [PE1 — исходные правила выхода позиции, 10.11.2026](research/proactive-exitplan-2026-11-10/REPORT.md).
Правила, ATR, медианный объём и таймфрейм сохраняются от решения через заявку
и исполнения до позиции и перезапуска. Текущий план больше их не подменяет.
Проверены 50 пакетов race/short, vet/build, 123 целевые функции без SKIP,
58 браузерных проверок, 12 независимых правил выхода и пять денежных сверок.
[Общий статус](research/READINESS-2026-11-10-PE1.md): работа продолжается;
действующий трейдер не обновлялся, OOS и LIVE не разрешены.

Ранее проверенный этап: [PB1 — денежный бюджет исполнений и восстановление, 10.11.2026](research/proactive-budget-2026-11-10/REPORT.md).
Устранены двойной учёт результата, потеря комиссий/частичных реализаций,
сброс бюджета при перезапуске и повреждение контекста входа при частичном выходе.
Проверены 50 пакетов race/short, vet/build, 98 целевых функций без SKIP,
58 браузерных проверок и 5 независимых Decimal-сверок.
[Общий статус](research/READINESS-2026-11-10-PB1.md): работа продолжается;
новая сборка не установлена в действующий трейдер, OOS и LIVE не разрешены.

Ранее проверенный этап: [сетевая калибровка NC1, 10.11.2026](research/network-calibration-2026-11-10/REPORT.md).
Связаны данные, модели каждого блока, ошибки и поправка; запрещены чужие
пары и применение будущих целей. Прошли 96 адресных функций, 46 пакетов
race/short, vet/build, 50 браузерных сценариев и по пять CLI-сценариев двух
калибровок. [Команды NC1](research/network-calibration-2026-11-10/COMMANDS.md).
[ED1](research/exit-loss-diagnosis-2026-11-10/REPORT.md) разобрал 4351 циклов
16 прежних VW4-вариантов без новых бэктестов: удержание, выходы и расходы.
[Текущая проверка оставшихся требований](research/current-readiness-2026-11-10/READINESS.md)
фиксирует неподдержанные компоненты полного профиля и разрыв актуальности
каталога исследований. Вся платформа ещё не объявлена завершённой.

Предыдущий этап: [shape-калибровка и причинность прогноза, 10.11.2026](research/shape-calibration-lineage-2026-11-10/REPORT.md).
Исправлены использование будущих целей калибровки, потеря HOLD при отказе
источника и границы блоков на разреженной истории. Добавлена офлайн-проверка
данных, моделей и ошибок через `cmd/profilecheck --shape-calibration`.
Прошли 46 пакетов race/short, vet/build, 50 браузерных сценариев и пять
CLI-сценариев. [Воспроизведение](research/shape-calibration-lineage-2026-11-10/COMMANDS.md).
Изменения не установлены в работающий процесс; общая приёмка платформы,
независимая экономическая проверка и длительная песочница ещё необходимы.

Основной торговый интерфейс: [сквозная проверка заявок и портфеля](research/trading-dashboard-integration-2026-11-06/REPORT.md)
и [критерии готовности всей платформы](research/ai-status-integration-2026-11-06/PLATFORM-ACCEPTANCE.md).
Проверены ручной и автоматический путь на тестовом брокере, включённые
исследовательские модули, обучение и сохранение моделей, отображение отказов
и восстановление после повреждения модели. Последний изолированный
[выпуск интерфейса и статусов ИИ](research/ai-status-integration-2026-11-06/REPORT.md):
44 пакета под race detector, 64 браузерные группы и пять CLI-сценариев;
[машинный результат](research/ai-status-integration-2026-11-06/test-summary.json).
Изменения собраны отдельно, действующий трейдер не перезапускался.
Независимый выпуск полного торгового профиля, проверка стратегий на пригодных
рыночных данных и длительная песочница брокера остаются обязательными этапами.
Состояние `TESTED` не означает `VALIDATED_OOS` или разрешение LIVE.

[Целостность кандидата перед независимым выпуском](research/profile-integrity-2026-11-06/REPORT.md):
причина недоступности adaptive сохраняется при повторном разборе, неизвестный
`null` в состоянии зависимости или защитного latch отклоняется. Проверены
Engine/API, CLI и пакет, общий regression 44 пакетов под race, vet и сборка.
[Оставшиеся требования к выпуску](research/profile-integrity-2026-11-06/NEXT-RELEASE.md)
не снимаются наличием этого исправления.

[Воспроизводимая сборка кандидата](research/build-candidate-2026-11-06/REPORT.md):
новая команда `cmd/buildcandidate` проверяет Go/UI-архив, дважды компилирует
TraderTip в разных папках с отдельными пустыми кэшами и сравнивает байты.
Реальный бинарник совпал; 46 пакетов race, vet и сборка прошли. `--inspect`
проверяет сохранённые артефакты без запуска программы. Полный торговый профиль
и разрешение исполнения этим не выдаются.

Архивы `research/` отделены собственным `go.mod`: исторические фрагменты
не являются пакетами приложения и сохраняются для воспроизведения исследований.
[Проверка границы сборки](research/build-boundary-2026-11-06/REPORT.md)
подтвердила regression под race, vet и сборку всех команд в отдельной папке
без торговых ключей, включая обычный временный путь macOS.

Последний проверенный этап — [BR1: бары → контекст → prior → записанное решение](research/behavior-runtime-2026-11-10/REPORT.md). Исправлен реальный отказ replay между тестовой и обычной сборкой, введён `decision-envelope-v3`. Прошли 48 пакетов race, vet/build, 119 целевых тестов, 9 CLI-сценариев и независимый пересчёт контекста. [Текущий статус](research/READINESS-2026-11-10-BR1.md) сохраняет оставшиеся работы и ограничения. В журнале шесть результатов; действующие трейдер и постоянная консоль не перезапускались. Это IMPLEMENTED/TESTED, не подтверждение прибыльности или разрешение торговли.

Раздел [TraderTip Lab](http://127.0.0.1:18080/research) работает в основной панели.
Отдельная консоль описана в [архивной инструкции от 6 ноября](research/product-release-2026-11-06/PRODUCT.md).
Фоновые исследования и сбор данных имеют отдельные службы ОС; результаты
проверки стратегий и допуск к торговле показаны раздельно.

Консольное приложение на Go (модуль `tradertip`), которое в реальном времени рассчитывает
рекомендации по торговле акциями российского рынка на основе технических индикаторов и
показывает их в консоли, на web-дашборде или в графической оболочке. Опционально исполняет
заявки через API Т-Инвестиций в песочнице или отдельно разрешённом LIVE. Программа
самообучается на исходах собственных сделок (модель сделок и новостной сети), учитывает
фоновые новости, ограничивает риски и содержит ИИ-модуль с градиентным бустингом деревьев на Go и отдельной сетью прогноза.

Данные берутся из бесплатного публичного API Московской биржи (MOEX ISS) — без регистрации и
платных ключей. Исполнение — только через Т-Инвестиции (`tinkoff`), по умолчанию в песочнице. Локальный PAPER удалён; BACKTEST сохранён.

> Инструмент носит **образовательный/справочный характер** и не является инвестиционной
> рекомендацией (не ИИР). Торговля связана с риском потери капитала.

Последние изменения: [проверка 15-минутного масштаба сигнала](research/scale-cycle3-2026-11-03/report/REPORT.md), [статус модернизации](research/PLATFORM-MODERNIZATION-2026-11-03.md), [сбор операций и снимков счёта](research/BROKER-EVIDENCE-2026-11-03.md). Новая проверка `cmd/evidencecheck` работает офлайн; результаты исследований не включают LIVE автоматически.

Актуальный этап: [профиль Go-исследований и постоянный лимит просадки](research/BASKET-CONTRACT-2026-11-04.md),
[общий статус](research/OVERALL-STATUS-2026-11-04.md). При включённом `--model`
новые входы на брокерском счёте приостановлены до независимого выпуска полного
профиля. Обучение и ручная пересборка не дают торгового допуска. Ограниченные
сокращения позиций сохранены; работающий трейдер в ходе разработки не перезапускался.

ИИ анализирует только закрытые полные свечи; сбой источника заменяет прежний сигнал на HOLD.
Replay блокирует неизвестное или будущее происхождение обучения. Входы legacy Basket
ожидают собственного следующего Open и повторяют проверки риска, денег и лота.
Выходы по закрытому наблюдению также ждут следующего Open, трейлинг действует со следующего бара,
незавершённые позиции и пропуски выхода видимы. Грид остаётся диагностикой:
финансовая запись полной позиции и обратная связь проверены отдельно; ликвидность,
биржевые метаданные, точные деньги и независимая оценка ещё требуют доработки.
Исследовательский proactive изолирован от реестра; недоступный ИИ не даёт направления продажи.
Дубликаты, нарушенный порядок, противоречивые интервалы/OHLCV, неизвестный лот и
некорректные расходы теперь отклоняются до стратегии. Причины сохраняются отдельно,
финансовые метрики отклонённого опыта — null. Неподтверждённые метаданные и условия
исполнения не превращаются в экономический допуск.
Кэш связан с точной историей, объявленными параметрами встроенных стратегий,
окном и всеми значениями сигналов. Несовпадение отклоняет эксперимент; согласованность
хешей не заменяет независимую аттестацию исходников и моделей. Проверенный публичный
ответ дневной истории ISS не предоставил исторические лоты/тики; текущие значения
справочника в прошлые сделки не подставляются.
`cmd/marketmeta` сохраняет отдельные текущие наблюдения без торговых ключей и
инспектирует точные артефакты офлайн. Наблюдение не получает выдуманный период
действия. Объявленные исследовательские периоды проверяются по времени, лоту и
сетке исходных цен, сохраняя отсутствие независимой аттестации и торгового допуска.
Подстановка отсутствующего лота в 1 убрана из сетевого и кэшированного загрузчиков Basket.
Решение движка также запрещает новые входы и докупки при неизвестном лоте;
ребаланс использует одно наблюдение лота на тикер. Подготовка заявок показывает
причину отказа. Лимитный SDK-запрос округляет BUY вниз, SELL вверх и требует
известный представимый тик; проверка капитала использует итоговую цену запроса.
Защитные намерения сохранены, независимые запреты отправки не ослаблены.
Basket с объявленными метаданными рассчитывает штрафы цены десятично и округляет
модельный BUY вверх, SELL вниз по тику фактической свечи исполнения. Проверки
размера/денег повторяются по итоговой цене; журнал хранит модель, исходную цену,
ID/тик и отказ. Без метаданных legacy-арифметика остаётся явно непроверенной.
Историческое происхождение правил, ликвидность, задержки и очередь этим не подтверждены.
Отдельный исследовательский `intraday_measurement` v3 формирует запросы и общие
резервы на Open, а результат исполнения по конечному объёму узнаёт на Close.
Журнал различает запрос, окно исполнения, IOC-остаток и предварительное
ограничение размера. Старые результаты v2 сохраняются со своими исходниками;
новая модель не аттестует стакан и не исправляет ликвидность Go Basket автоматически.

Снимок параметров отделяет настройки от рыночного состояния и учитывает закрытые
флаги активации правил. Это ещё не полный торговый выпуск: веса всех моделей,
версии данных и независимую оценку необходимо связать отдельно. Панель
«Параметры исполнения» показывает готовность снимка и недостающие условия.

Поведенческий контекст получает предыдущие дневные бары отдельными ограниченными
запросами, сохраняя исходные времена и отделяя сегодняшнюю частичную сессию.
Холодный кэш, ошибка или нехватка истории блокируют контекст; полнота сессий
этим не подтверждается. Рабочий процесс в ходе разработки не обновлялся.

Общий итог комиссии не переносит старую расчётную комиссию в новое исполнение
как подтверждённый возврат. Неизвестные расходы сохраняют явную оценку и требуют
сверки; фактические исполнения и поздние наблюдения сохраняются отдельно.

`cmd/reconcile` умеет сравнивать экспорт с сохранёнными исходными страницами и
копией нативного журнала через `--capture`, `--bindings`, `--fills`. Арифметика,
происхождение операций и локальные накопленные значения показаны отдельно.
Инструмент не исправляет финансовые записи и не снимает торговые блокировки.

## Оглавление

1. [Быстрый старт](#быстрый-старт)
2. [Запуск консоли](#запуск-консоли-одиночный-тикер)
3. [Web-дашборд и API](#web-дашборд--карта-рынка)
4. [Автоторговля и шорты](#автоторговля)
5. [Стратегия и валидация](#стратегия)
6. [Фильтры и риски](#управление-качеством-входов-и-выходов)
7. [Самообучение и хранилище](#самообучение-и-фон)
8. [Торговый ИИ-Модуль](#торговый-ии-модуль)
9. [Структура проекта](#структура-проекта)
10. [Полные алгоритмы](#алгоритмы)

## Быстрый старт

Для установленной песочницы используйте [службу macOS](#как-запустить-песочницу-на-этом-mac). Команды ниже предназначены для разработки в полном дереве исходников при свободном порте.

### Сборка с автоматической очисткой

Запускайте команды из каталога `tradertip`. [Обёртка](tools/clean_build.py) создаёт отдельный кэш Go и удаляет его вместе с временными файлами при завершении команды, в том числе после ошибки. При `go run` очистка произойдёт после остановки программы. Общий кэш и файлы соседних сборок сохраняются.

Готовый файл, который нужен после сборки, укажите через `go build -o` за пределами `TT_BUILD_DIR`. Временные копии и тестовые программы размещайте внутри `TT_BUILD_DIR`. [Правило уборки](../AGENTS.md) действует для всех проектов в `soft`.

```bash
python3.13 -IB tools/clean_build.py -- go build ./...
python3.13 -IB tools/clean_build.py -- go vet ./...
python3.13 -IB tools/clean_build.py -- go test -short ./...
```

Для запуска из исходников выберите одну из команд.

```bash
python3.13 -IB tools/clean_build.py -- go run . --account main --web --interval 60 --history 5
python3.13 -IB tools/clean_build.py -- go run -tags gui . --account main --gui
```

Для исторических расчётов используйте [зарегистрированный запуск](#бэктест-свип-аудит).

По умолчанию программа опрашивает **весь рабочий список из 112 наиболее ликвидных акций**
(сток-список сверен со списком активных эмитентов TradingView «Маркет-муверы России»).
Список можно заменить своим через `--config config.json` (JSON-массив записей
`Ticker/Name/Sector/Tinkoff`).

## Запуск консоли (одиночный тикер)

```bash
python3.13 -IB tools/clean_build.py -- go run . --account main --ticker SBER --interval 5 --refresh 5 --once
```

- `--ticker` — тикер на MOEX (например `SBER`, `GAZP`, `LKOH`, `VTBR`). По умолчанию `SBER`.
- `--interval` — интервал свечи в минутах: `1–10` (внутридневной, «реальное время»), `60`
  (часовой), `1440` (дневной). По умолчанию `5`. MOEX нативно отдаёт 1/10/60/1440; прочие
  внутридневные (5, 15, 30, …) синтезируются агрегацией из 1-минутных.
- `--refresh` — период опроса в секундах. По умолчанию `5`.
- `--history` — за сколько дней назад загружать свечи. По умолчанию `1`.
- `--once` — выполнить один цикл и выйти (для проверок и скриптов).
- `--debug` — подробный лог: сигнал, балл, бюджет, количество, попытки заявок.

## Web-дашборд — «карта рынка»

```bash
python3.13 -IB tools/clean_build.py -- go run . --account main --web --interval 60 --history 5
# открыть http://127.0.0.1:18080
```

HTTP-сервер со **светлым** интерфейсом (фронтенд `webui/index.html`, без сборки). Бумаги
показаны в виде **карты рынка**: прямоугольники сгруппированы по отраслям; площадь
пропорциональна рекомендуемой сумме покупки, цвет — зелёный (покупать) / красный (продавать) /
серый (не торговать). При смене сигнала проигрывается разный звук покупки/продажи (WebAudio).

Страницы и API:

| Страница / маршрут | Назначение |
|---|---|
| `/` | карта рынка, портфель, заявки, риски, модель, ИИ, новости |
| `/analytics` | аналитика: Equity-кривая, выигрышность по периодам, группировка по признакам, фильтр по тикеру/периоду |
| `/docs` | документация |
| `/api/quotes` | котировки и рекомендации по всем бумагам |
| `/api/portfolio` | портфель: депозит, свободный капитал, позиции |
| `/api/history` | свечи/сигнал/балл по тикеру на нескольких горизонтах |
| `/api/deposit`, `/api/buy`, `/api/sell`, `/api/sell/quick` | задать депозит, купить, продать, быстро продать |
| `/api/orders*` | список, подтверждение, отмена, очистка заявок |
| `/api/mode`, `/api/short` | переключение авто/ручного исполнения и шортов в рантайме |
| `/api/risk` | состояние рисков: дневной лимит просадки, размер позиции и пр. |
| `/api/market` | широта рынка, общий фон по отраслям |
| `/api/model`, `/api/model/learn` | самообучаемая модель сделок: состояние/принудительное дообучение |
| `/api/execution/configuration` | только чтение: ID снимка параметров и недостающие условия полного выпуска; без сырого артефакта и разрешения заявок |
| `/api/behavior/runtime` | только чтение: контекст поведенческих правил, глубина истории, причины блокировки и срок действия; не выдаёт торговый допуск |
| `/api/news` | новостной фон и смещение рекомендаций |
| `/api/ai`, `/api/ai/train` | Торговый ИИ-Модуль: статус/рекомендации и обучение |
| `/api/analytics`, `/api/analytics/trades` | данные аналитики (фильтруются вместе с блоком «Группировка») |
| `/api/broker` | состояние брокера/автоторговли |
| `/api/stream` | real-time обновления (SSE) |
| `/metrics` | метрики сессии (P/L и пр.) |

### Автоторговля

Включение — флаг `--trade`. Заявки по сигналам выставляются **автоматически**
(`--execute auto` — режим по умолчанию): движок размещает на счёте рекомендованную заявку и
отслеживает её в секции «Заявки и автоторговля». Ручной режим (`--execute manual` или
переключатель в UI) предлагает заявки и ждёт подтверждения.

- Единственный брокер — `tinkoff`, по умолчанию песочница. `--broker paper` отклоняется без переключения на LIVE.
- По умолчанию Tinkoff работает с **песочницей** (`--sandbox`), за реальные заявки отвечает
  `--live`, но боевой режим дополнительно требует `--live-confirm` и конечного положительного `--live-capital-limit`. В текущих работах LIVE не запускается.
  Токен — `--token`/`--token-file`/`TINKOFF_TOKEN`.
- Источник рыночных данных (свечей для индикаторов и дашборда) выбирается через
  `--data-source moex | tinkoff | auto`: `moex` — публичный API MOEX ISS; `tinkoff` — история
  свечей Т-Инвестиций (нужен токен и `--broker tinkoff`); `auto` (по умолчанию) — при торговле
  на реальном счёте Т-Инвестиций (`--live`) используются Т-Инвестиции, во всех остальных
  случаях (песочница, бэктест) — бесплатный MOEX ISS.
  `--rps` (по умолчанию 10) ограничивает частоту запросов к источнику и применим к обоим:
  он защищает и от «Resource Exhausted» Т-Инвестиций при параллельной загрузке свечей всех бумаг
  списка (можно подобрать ниже при живом токене).
- При выставлении заявки движок может дотаскивать лимитную цену до живой биржевой котировки
  (best ask/bid, `--live-price`, по умолч. вкл).
- Если брокер N раз подряд ошибся при размещении заявки (`--max-order-errors`, по умолч. 3) —
  новые входы временно приостанавливаются (защитные выходы/стопы не блокируются).

### Маржинальная торговля / шорты

`--short` (плечо `--short-leverage`, по умолч. 1.0; выключено по умолчанию): по сильной
рекомендации «продавать» (отрицательный балл, нисходящий тренд) без бумаги в портфеле движок
открывает короткую позицию, покрывает её по сигналу покупки; стоп/тейк инвертированы; к
закрытию дня шорты принудительно закрываются (внутридневной режим). Включается стартовым флагом
и переключателем «шорты/маржа» в UI (в рантайме, при `--trade`). Для Tinkoff шорт — обычный
`Sell` без позиции при разрешении брокера и риск-контура. Шорты поддерживаются и в
`--backtest`/`--backtest-basket`.

## Стратегия

Производственный сигнал строится из **Composite** и **Set профильных стратегий**.

- **Composite** усредняет 14 индикаторов с равными весами: 6 ценовых (тренд/положение
  относительно SMA, RSI, MACD, моментум, диапазон, полосы Боллинджера) и 8 свечных
  (StochRSI, CCI, ADX/DMI, Supertrend, Donchian, Parabolic SAR, Ichimoku, RSI(2)).
- **Set** добавляет профильные стратегии: пробой-ретест, отскок-уровень, ложный пробой,
  канал, паттерны, объёмы, Fibonacci, Pivot и отскок-тренд.
- Каждый балл нормируется в `[-1,1]`; композитный `Score` определяет сигнал и размер.
- Дополнительно работают кворум, вето и фильтры качества входа (см. [ALGORITHMS.md](ALGORITHMS.md)).

## Валидация

Последние прогоны на MOEX-истории за разные интервалы и наборы бумаг описаны в
[VALIDATION.md](VALIDATION.md). На момент последнего обновления дефолтная конфигурация
не прошла walk-forward, а rolling walk-forward подбор параметров (`--sweep-wf`) тоже
не дал устойчиво положительных OOS-окон: включать боевой автотрейдер нельзя. Режим
следует рассматривать как рабочую среду для проверки и оптимизации правил.

## Walk-forward валидация

Для `--walk-forward` обязательны `--basket-research-profile` и `--basket-research-session`.
Режим делит историю на последовательные окна по общей шкале времени всех бумаг.
Каждое окно получает прогрев индикаторов из предыдущих баров, но новые входы в прогреве
запрещены. Итог показывает доходность каждого окна, число прибыльных окон, худшее окно,
компаунд-оценку и вердикт. Окна, по которым сравнивали и выбирали параметры, относятся к
разработке. Для независимой оценки нужен отдельный, заранее закрытый период.

## Подбор параметров

`--sweep --sweep-wf` запускает rolling walk-forward подбор: каждый фолд делится на
train-префикс и OOS-окно. Оценка кандидата — худший и средний риск-скорректированный
результат по OOS (`Calmar`, затем доходность). Если худшее OOS отрицательное, выводится
вердикт «включать автоторговлю нельзя». Старый `--sweep` остался для совместимости и
использует два статических OOS-окна.

## Управление качеством входов и выходов

Большинство флагов ниже по умолчанию **выключены** и включаются явно (текущее поведение не
меняется).

- **Контроль прибыли** (`--manage-winners`, с `--takeprofit`): дойдя до цели, движок не
  продаёт поспешно, а берёт позицию на контроль и ведёт по скользящему пику, пока бумага
  растёт; продаёт на откате от пика на `--manage-win-pct` (допустимые колебания; 0 → 2×
  волатильности). Прибыль растущего тренда не срезается на цели; нижняя граница — стоп/
  внутридневной выход.
- **Страж «падающего ножа»** (`--knife-pct`, доля, по умолч. 0.05): не открывать новый лонг,
  если цена резко упала за последние ~10 свечей больше этой доли (шорт — на резкий рост на ту
  же долю). Существующим позициям и защитным выходам не мешает; `0` — выключен.
- **Трендовый фильтр** (`--trend-filter N`, по умолч. 20): лонг только при цене выше SMA(N),
  шорт — при цене ниже; `0` — выключен. Избегает «падения ножа».
- **Кап волатильности** (`--max-vol`, доля, по умолч. 0.2): не открывать НОВЫЙ лонг/шорт, если
  волатильность бумаги выше порога (защита от «взвинченных» тикеров и разрыва стопа); `0` —
  выключен.
- **Пауза после убытка** (`--after-loss-cooldown`, по умолч. 60m): после убыточного закрытия
  тикера (обычно стоп-лосс) повторный вход в него блокируется на этот срок — защита от
  «покупки падающего ножа»; `0` — выключен.
- **Режим-фильтр «боковика»**: в боковом рынке (нет тренда) ходы не направленные, и входы там
  статистически убыточны. `--avoid-sideways` (по умолч. выкл) вообще не открывает новые
  лонг/шорт в «боковике»; если входы там разрешены (`--avoid-sideways=false`), мягкий фильтр
  `--range-guard` (по умолч. выкл) режет размер входа в `--range-factor` раз (0.4 = 40%; `0` — не
  входить вовсе) и требует балл композита не ниже `--range-min-score` (по умолч. 0.65). Хорошо
  работало на живых данных: «волатильность» +1202 ₽ vs «боковик» −6557 ₽ за неделю.
- **Кворум индикаторов** (`--agree-min N`, `--agree-thr`, `--veto <имя>`; по умолчанию N=5): композитный сигнал
  засчитывается, только если согласны минимум `N` компонентов; `--veto` добавляет обязательный
  индикатор, обязан согласоваться с направлением. Меньше ложных срабатываний.
- **Топ-N ротация + ребаланс** (`--max-positions N`, `--rebalance`, `--trim-thresh`):
  ограничение одновременных длинных позиций и подрезание перевесов к целевому весу.
- **RVOL-подтверждение** (`--rvol <мин>`, по умолч. 1.2): вход при повышенном относительном
  объёме (сумма объёма последних 5 свечей к предыдущим 5).
- **Старший таймфрейм** (`--htf-filter N`): новые лонги — только при восходящем тренде дневного
  SMA(N), шорты — при нисходящем (multi-timeframe).
- **Минимальный балл входа** (`--min-score`, по умолч. 0.6): слабые сигналы отсеиваются.
- **Инверсия по волатильности / риск-парити** (`--inverse-vol`): распределение капитала
  обратно пропорционально волатильности; работает и в риск-размере автоторговли, и в
  корзинном бэктесте.

**Защита выходов** (`--guard-exit-profit`, по умолч. вкл): по разворотному сигналу движок
выходит из сделки, только если она уже в прибыли после издержек — убыточная позиция доживает
до стопа. Первый тейк при `--scale-out` (по умолч. вкл) фиксирует только `--scale-first`
(по умолч. 0.5) позиции, остаток «едет» дальше по скользящему стопу (каскадное частичное
закрытие, как в StockHero).

**Защитная лимитная продажа после покупки** (`--protect-take`, по умолч. вкл; надбавка
`--protect-pct`, по умолч. 0.015 = +1.5%): сразу после успешной покупки на реальном счёте
Т-Инвестиций движок выставляет лимитную заявку на продажу по цене входа + `--protect-pct`,
чтобы при скачке цены бумага мгновенно ушла в прибыль. Такая заявка «лежит» в стакане и
**НЕ снимается движком по времени** (в отличие от обычных лимиток) — её отменяют только при
выходе из позиции (прежде всего по стоп-лоссу), чтобы она не сработала по закрытой позиции.
Работает и в песочнице Т-Инвестиций; локальный имитатор исполнения удалён из приложения.

**Приоритет «голубых фишек»** (признак `priority` у бумаги): при создании заявок движок
обрабатывает/выставляет их **в первую очередь голубым фишкам** (крупнейшие ликвидные эмитенты:
Сбер, Газпром, Лукойл, Норникель, Яндекс, Мосбиржа и др.), затем — всем остальным акциям.
Это важно, когда лимиты ограничивают входы (слот «одна покупка за интервал» или расходование
свободного капитала): первыми его получают голубые фишки. Признак проставляется автоматически
по справочнику `blueChips` и может быть переопределён в `config.json` явным полем `"priority"`.

**Forward-метрики сигналов** (Tickeron): каждый вход фиксируется как «сигнал» и проверяется на
горизонте `--signal-horizon` (по умолч. 6ч): цена, дошедшая до `--signal-tp` (+2%), даёт «хит»,
ушедшая к `--signal-sl` (−2%) или истёкшая — «мисс». По накопленным сигналам считаются точность
и средние выигрыш/проигрыш; выводятся в карточке «Риски» и пишутся в
`data/<аккаунт>/signals.json`.

## Управление рисками

- Стоп/тейк на каждую сделку (по умолчанию из волатильности, `--risk-use-vol-stop`; иначе
  фиксированные `--risk-stop-pct`/`--risk-take-pct`).
- Лимит размера позиции (`--risk-max-pos-share`, по умолч. 5% депозита), отдельный лимит номинала шорта (`--risk-max-short-share`, по умолч. 5%) и риск на сделку
  (`--risk-per-trade`, по умолч. 0.8%).
- Дневной circuit breaker (`--risk-max-daily-loss`, по умолч. 2% просадки) — остановка робота.
- Запрет входов на «чёрных» датах (`--blackout-dates`) и вне торговых часов.
- Внутридневной режим (`--intraday`, по умолч. вкл): новые входы прекращаются за 30 минут
  до рабочего закрытия (22:15 МСК), прибыльные позиции фиксируются с 22:25, а в 22:40
  начинается жёсткий выход. Тикеры из `--intraday-hold` можно держать через ночь.
  Торговое время — фиксированный пояс МСК; рабочий цикл программы заканчивается в 22:45.

Издержки исполнения (`--commission`/`--spread`/`--slippage`, по умолч. по 0.05%) учитываются и в
рекомендациях, и в бэктесте (худший случай цены лимитной заявки).

## Самообучение и фон

- **Модель сделок** (по умолч. вкл, `--model`): карточка доступна и в web-режиме без
  `--trade`; статистика и MLP исследуют пригодные закрытые сделки выбранного счёта.
  Фоновая пересборка идёт после уведомления о закрытии и каждые 5 минут.
  Обработчик исполнения не обучает модель и не сохраняет её веса.
  Признаки **исходного решения**: 14 индикаторов, режим, волатильность, день недели
  по МСК, направление, фильтры входа и 15 компонентов стратегий. Изменяемая
  статистика исходов не подмешивается в сохранённый входной вектор.
  Для исторических расчётов используется отдельный неизменяемый снимок весов
  и режимного опыта с хешем, временем доступности исходов и затуханием по времени.
  `Learn`, фоновая пересборка и кнопка обучения не меняют закреплённый снимок.
  Брокерские входы при подключённой модели требуют независимого выпуска полного
  профиля; издатель ещё не завершён. Хеш снимка не является разрешением торговли.
- **Параметры исполнения:** движок владеет копиями переданных коллекций,
  внутридневных исключений и проактивных правил. ИИ-конфигурация возвращает
  отдельные копии порядка признаков и массивов прогноза. Редактирование
  исходного объекта или результата getter больше не меняет подключённые настройки.
- **Поведение:** контекст пересчитывается по закрытым доступным свечам;
  нейтральный результат заменяет прежний prior, ошибка данных не прекращает
  повторные попытки до конца дня. Для гэпа нужны два дневных наблюдения, для
  определения серии — пять, для двадцатидневной просадки — 21. При нехватке
  истории, повреждённом или будущем паспорте новые входы блокируются явно.
  Контекст имеет фиксированный срок, сохраняется в исходном решении и не
  восстанавливает разрешение входа из старой заявки. Подключённые исследовательские
  правила требуют независимого полного выпуска для новых брокерских входов;
  сокращения позиций сохранены. Внутридневный ряд не гарантирует полноту сессий,
  а статистика дневных исходов сама по себе не доказывает внутридневное преимущество.
- **Новостной фон** (по умолч. вкл, `--news`): индексатор собирает RSS-агрегаторы РФ/СНГ/мир
  (веса 80/10/10), офлайн-сентимент, маппинг на бумаги/отрасли/рынок; отдельная нейросеть
  новостного фона обучается на исходах сделок и добавляет своё смещение.
- **Адаптивная обратная связь** (`--adaptive`): после серии убытков входы урезаются, устойчиво
  убыточные тикеры блокируются.

## Хранилище данных — `data/<аккаунт>/`

Все локальные данные аккаунта лежат в едином каталоге `data/<аккаунт>/` (аккаунт = значение
`--account`, пустое → `_`):

| Файл | Содержимое |
|---|---|
| `broker_portfolio.json` | кэш подтверждённого брокерского портфеля (`--portfolio`); без локальных денег и исполнения |
| `figi_cache.json` | кэш тикер→FIGI/лот/шаг цены для Tinkoff (`--figi-cache`) |
| `journal.json` | журнал автоторговли (JSON-lines, `--journal`) |
| `snapshot.json` | снапшот дашборда (переживает рестарт; при восстановлении карта строится под актуальный список) |
| `engine_state.json` | состояние движка: позиции, скользящие стопы, cooldown, дневное состояние рисков, адаптация |
| `signals.json` | forward-метрики сигналов |
| `ГГГГ/ММ/ДД.json` | закрытые сделки аккаунта (хранилище trades) |

Исследовательская модель счёта — `data/<аккаунт>/model.json`, новости — `newsdata/`, ИИ-данные и модели — `ai_strategy_data/` (путь задаётся конфигурацией). Пустые `--portfolio`/`--figi-cache`/
`--journal` подставляют путь в `data/<аккаунт>/`; явный флаг имеет приоритет. Токены и всё
локальное состояние не коммитятся (см. `.gitignore`).

## Бэктест, свип, аудит

Для расчёта по заранее подготовленным историческим данным используйте отдельный каталог
с `task.json`, `stocks.json`, `source-manifest.json` и `source.tar.gz`.
Возьмите ожидаемый SHA-256 файла задачи из её регистрации.

```bash
./tradertip --research-basket-task --root /path/to/task \
  --expected-task-sha256 "$registered_task_sha256" --check-only
```

Уберите `--check-only` для расчёта и записи результата в `native/`. Команда работает
с объявленным периодом и сохранёнными данными без подключения к брокеру.
Предварительная проверка только читает входные данные. Повторный расчёт в каталоге
с существующей попыткой отклоняется.

Флаги `--backtest`, `--backtest-basket`, `--walk-forward` и `--sweep` требуют
`--basket-research-profile` с параметрами исторического исполнения и метаданными,
а также `--basket-research-session` с реестром и архивом исходников.

- `--backtest` — одиночный расчёт через корзинный симулятор. Отчёт содержит доходность,
  сделки, максимальную просадку, Sharpe и Profit Factor.
- `--backtest-basket` — прогон по правилам движка на целой корзине бумаг списка: риск-размер,
  trailing, тейк/каскадная фиксация, полоса разворотного выхода, cooldown, комиссии и
  дневной circuit breaker. `--bt-trend` по умолчанию совпадает с live-фильтром (20).
- `--sweep` — подбор гиперпараметров свипом по историческим данным (`--sweep-stocks`,
  `--sweep-oos`): поиск устойчиво прибыльной конфигурации (см. память: устойчивой не найдено).
- `--audit` — прогон всех блоков на реальных котировках за `--audit-days` с отчётом в
  `--audit-report` (пример — `AUDIT.md`).

## Структура проекта

Тонкий оркестратор и web-слой в корне пакета `main` разбиты на логические файлы:

```
main.go             — CLI-флаги, сборка блоков, main()-оркестрация, консольный цикл
main_auth.go        — токен (флаг→файл→окружение), sanitizeAccount
main_backtest.go    — загрузка корзины, печать отчёта, описания стоп/тейк
main_loops.go       — фоновые циклы: обучение модели, новости (learnLoop/newsLoop/...)
main_ai.go          — торговый ИИ-модуль: сбор снимков, обучение, рекомендации
engine.go           — типы Engine/Config/Action/PendingOrder, сеттеры
engine_state.go     — персистентность состояния (снапшоты движка)
engine_decide.go    — чистое решение decide(): сигналы → действия
engine_cycle.go     — основной шаг Cycle, скользящие стопы, EOD-выход, риск-размер
engine_orders.go    — заявки и режимы: dedupe, replace, confirm/cancel, sync, manual
engine_ledger.go    — позиции, применение сделок, признаки входа, запись в trades
paper_fixture_test.go — имитатор исключительно для регрессионных тестов, не входит в бинарник
web.go              — роутинг дашборда, embed, handler(), runWeb
web_quotes.go       — живой цикл и чтение данных (quotes/portfolio/history)
web_trade.go        — ручные сделки (deposit/buy/sell/quick-sell)
web_orders.go       — заявки: список/подтверждение/отмена/очистка, режим/шорты
web_market.go       — риски, широта рынка, карта рынка
web_model.go        — модель сделок и новостей
web_analytics.go    — аналитика: акции, Equity, группировка
web_realtime.go     — SSE-поток real-time
gui.go / gui_stub.go— графическая оболочка (--gui, сборка с -tags gui)
audit.go            — режим --audit
signals.go          — forward-метрики сигналов
persist.go          — атомарная запись снапшотов/состояния
stocks.go           — рабочий список 112 акций + загрузка config.json
portfolio.go        — локальное хранилище депозита и позиций
analyze.go          — анализ бумаги: балл, сигнал, цены заявок, аллокация
webui/index.html    — фронтенд дашборда
data/<аккаунт>/…    — локальные данные аккаунта (см. выше; в .gitignore)
ai_strategy_data/…  — сырые/размеченные бары и модели ИИ-модуля (локальное состояние)

internal/moex       — клиент MOEX ISS (котировки, свечи, пагинация >500, ресамплинг)
internal/strategy   — индикаторы (SMA, EMA, RSI, MACD, ADX, ATR, CCI, StochRSI,
                      полосы Боллинджера, Supertrend, Donchian, PSAR, Ichimoku, ...) и Composite
internal/risk       — стоп/тейк, лимиты позиции, circuit breaker, торговые часы МСК
internal/execution  — модель издержек исполнения
internal/regime     — режим рынка (тренд/боковик/волатильность)
internal/intraday   — внутридневной режим: запрет входов, принудительный выход
internal/broker     — интерфейс Broker + Tinkoff (SDK, FIGI) + Journal
internal/datacenter — retry/backoff, RateLimiter, источник котировок Feed
internal/backtest   — прогон по истории, метрики, OOS, Monte Carlo
internal/model      — самообучаемая модель сделок (нейросеть MLP + статистика)
internal/news       — анализатор новостного фона и его нейросеть
internal/aistrat    — Go GBM-классификатор, разметка, отдельная сеть прогноза
internal/adaptation — неизменяемые снимки адаптивной обратной связи
internal/trades     — хранилище закрытых сделок (Trade + показатели входа)
```

## Тесты

```bash
python3.13 -IB tools/clean_build.py -- go test ./...
python3.13 -IB tools/clean_build.py -- go test ./internal/strategy/
python3.13 -IB tools/clean_build.py -- go test -run TestDecide -v .
```

Тесты не ходят в сеть. Тесты движка разбиты по областям:
`engine_test.go` (фикстуры), `engine_decide_test.go`, `engine_cycle_test.go`,
`engine_ledger_test.go`, `engine_orders_test.go`; отдельно `web_test.go`, `persist_test.go`,
`portfolio_test.go`, `signals_test.go`, `stocks_test.go`.

## Важно

Инструмент носит **образовательный/справочный характер** и не является инвестиционной
рекомендацией (не ИИР). Торговля связана с риском потери капитала.

## Торговый ИИ-модуль

Основной модуль — `internal/aistrat`: два бустера деревьев для BUY/SELL,
нейтральный HOLD и температурная калибровка. Это **Go GBM**, а не BiLSTM.
Отдельная нейросеть `forecast_net` строит прогнозный путь; ИИ2 — отдельный
Python-ансамбль в `trading_system/`. Его результаты не заменяют независимый допуск.

Сбор закрытых баров → расчёт признаков → исследовательская разметка →
обучение на прошлом → классификация на отдельной выборке → независимый
бэктест исполнений. Разметка использует будущий исход как целевую переменную;
её экстремумы и `GainPct` нельзя считать ценами исполнения или доходностью.

`Evaluate` оценивает одну неизменяемую версию классификатора и не подбирает
калибровку по собственной проверочной выборке. `EvaluateNet` сохраняет только
число сигналов: финансовые поля в JSON равны `null`, причина —
`execution_outcomes_missing`. F1 не является оценкой торгового преимущества.

Схема `dense_observation_v2` связывает признаки с предыдущим наблюдаемым
баром до отбора меток; обучение и прогноз используют один расчёт. Числа
сохраняются без потери точности, метки — с NO_BUY и временем доступности.
Временное разделение исключает пересечение будущего исхода с validation.
Старые строки и веса остаются доступными для диагностики, но не получают
схему v2 автоматически: нужна изолированная переразметка из плотной истории.

Снимок `TradingModel.Snapshot` фиксирует параметры, порядок стратегий,
деревья, базовые значения, калибровку и версию признаков. Scope
`classifier_core_only` исключает полный прогнозный контур и торговый допуск.
Совместимость признаков не является независимой оценкой прибыльности.

Действующие параметры запуска — `--ai-strategy`, `--ai-config`,
`--ai-refresh`, `--ai-interval`; проверены по `main.go`. Исследовательский
инструмент `cmd/aibackfill` имеет отдельные параметры, включая
`--retrain-only` и `--raw-retrain`. Его нельзя направлять на данные
работающего процесса. В рамках этой модернизации трейдер не запускается.

Данные находятся в настроенном корне `storage.path`:
`raw/`, `labeled/`, `models/model.json`, `models/forecast_net.json`.
Сырые и обучающие данные не следует объединять с допуском стратегии.

## Алгоритмы

В проекте применяются:

- **Данные**: MOEX ISS или Tinkoff, пагинация, retry/backoff, rate limiter, раздельные клиенты
  для основного цикла и ИИ, только закрытые свечи.
- **Сигнал**: Composite из 14 индикаторов + Set из 10 профильных стратегий, кворум, вето и
  фильтры качества входа.
- **Риски**: риск-сайт от полного капитала, лимит позиции, шорт-маржа, обратная волатильность,
  дневной circuit breaker, торговые часы и «чёрные» даты.
- **Позиции**: стоп/тейк из волатильности, trailing stop, каскадный тейк, контроль победителя,
  guard-exit-profit, внутридневной выход.
- **Модели**: MLP сделок, новостная сеть, офлайн-сентимент, адаптивная обратная связь.
- **Go GBM**: классификация BUY/SELL/HOLD; согласованные снимки весов и метрик.
  Полный независимый торговый выпуск и выравнивание признаков ещё не завершены.

Формулы, признаки, правила защиты от lookahead и операционные ограничения описаны в
[ALGORITHMS.md](ALGORITHMS.md).

Инструмент носит **образовательный/справочный характер** и не является инвестиционной
рекомендацией (не ИИР). Торговля связана с риском потери капитала.
