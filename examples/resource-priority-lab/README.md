# Resource priority laboratory / Лаборатория приоритетов ресурсов

**RU.** Исследовательский стенд для задачи планирования исследований, вычислительного оборудования, тестовых стендов и людей. Например, длинная лабораторная работа может занять два соседних интервала, вытеснив две короткие задачи. На одинаковых исходных данных можно проверить, какая явно заданная очередность запуска оставит больше выполненных заявок. Это изолированная модель, а не бронирование, реальная очередь или оптимизатор всех возможных вариантов.

## Запуск в Studio

1. В редакторе Studio откройте **Перенести формулу вместе со входами** и импортируйте `AtomLoom-Resource-Priority-Lab-Workspace.json`. Импорт не запускает формулу.
2. Нажмите Inspect/проверку плана: исходный текст включает три прозрачных вложенных определения и общий entry. Можно редактировать атомы, параметры и входной JSON. Передайте те же заявки в двух очередностях.
3. Запустите чистый Preview вручную. В выводе есть допустимые интервалы, расписание каждой очереди, вложенные списки списаний, независимая проверка all-or-none, таблица использования/остатка каждой ячейки, суммы мощности и нагрузки по каждому ресурсу, число размещённых и неразмещённых задач, решение.

Поля входа:

- `slots`: записи `{resource,tick,capacity}`, уникальная пара ресурс/такт. Неявно доступной мощности нет.
- `probe_needs`: записи `{resource,amount}`, требуемые единицы каждого ресурса в один такт для поиска непрерывных исходных окон.
- `priority_a`, `priority_b`: **одни и те же полные заявки**, в разном порядке. Каждая — `{id,earliest,latest,duration,needs}`, где `earliest/latest` — крайние включительные такты всей работы, `duration` — число смежных тактов, `needs` — ресурсы на каждый такт. Сортировка по ID и сравнение записей не позволяют «улучшать» одну очередь подменой заявок.

Сначала вычисляются допустимые совместные окна. Затем stock-атом планирования жадно размещает каждую заявку в самом раннем доступном интервале либо полностью отказывает; исходная мощность не изменяется. Прозрачные JOIN/TRANSFORM/PROJECT шаги разворачивают выбранный интервал в точные списания ресурсных ячеек. Stock-атом admission повторно проверяет, что каждый сформированный набор проходит целиком. Таблица slack и агрегация дают точную дробь использования `used_ticks/capacity_ticks` отдельно для каждого ресурса (при нулевом знаменателе использование не определено; разные единицы не суммируются).

**Результат учебного сценария:** приоритет A размещает 2 заявки из 5, B — 3 из 5. Обе очереди используют 3/3 такта лаборатории и 3/4 такта аналитика. B допускает больше заявок при одинаковой нагрузке; выбирается B. Это именно критерий **числа размещённых задач**, не стоимость, прибыль, справедливость или гарантия оптимума. При равенстве возвращается `abstain`. Если нужна оптимизация ценности/веса/сроков, задайте иную явную целевую метрику, а не переименовывайте этот результат.

**EN.** This research lab compares two caller-supplied orders of exactly the same rigid multi-resource requests over a finite inventory of explicit resource/tick capacities. Typical use: compare priorities for experiments competing for instruments and analysts, compute jobs competing for CPU/RAM, or test rigs and their operators. All models are pure: no reservation, task dispatch, external services, or simulated result passed off as live data. A request must be wholly placeable in consecutive inclusive ticks; a missing slot is not available. The stock greedy planning atom chooses the earliest feasible run, then the visible local formula reconstructs selected interval usage, verifies all-or-none admission independently, and builds a cell-level capacity ledger. Per-resource `used_ticks/capacity_ticks` is an exact utilization pair, not a percentage rounded in JS; zero denominator is undefined. Different resource units are never combined. Signed-64 aggregate overflow refuses the whole result.

The synthetic saved fixture deliberately distinguishes a decision by count (A places 2, B places 3, both with identical utilization). Equal placement counts abstain. This is a reproducible policy comparison, not stochastic evidence or a guarantee of an optimal schedule. Import the Workspace into Studio to review, edit and explicitly run; alternatively use the local stock CLI. No browser test is claimed by this example.

## Verified CLI replay

```sh
atomloom check-workspace AtomLoom-Resource-Priority-Lab-Workspace.json --expect-workspace 30edd38d7ff6e563ac47239075dd8b76218cddffcac0083e3ef57feb0f154700
atomloom run-workspace AtomLoom-Resource-Priority-Lab-Workspace.json --expect-plan 8b255a3063d1dc8af51c100f6542ed1abd265b1de9cc41d46e0e5efa9f7b0f30 --expect-workspace 30edd38d7ff6e563ac47239075dd8b76218cddffcac0083e3ef57feb0f154700
atomloom run-text flow.loom --input input.json
atomloom run flow.loom.json --input input.json
```

The pins above describe this exact reviewed fixture; after editing inspect the new plan and review/pin new bytes. `expected.json` is independently computed by Python's direct finite scheduling oracle, not captured from AtomLoom. Run `python check.py /path/to/atomloom CLI_SHA256` to verify source/portable identity and 18 exact/7 refusal cases in both DSL forms, including reversed winner, ties, missing capacities, signed extreme ticks, malformed duplicates, mismatched requests and aggregate overflow. The pinned Workspace proof also verifies bytes and wrong-pin refusal.
