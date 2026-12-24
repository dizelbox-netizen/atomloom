# Лаборатория: изменение API-контракта и повторная проверка ответов

Импортируйте **workspace.json** в Studio. В **Inspect** видны компиляция двух
сохранённых OpenAPI-схем, направленная проверка включения и TRANSFORM
`evidence`. Откройте вложенную формулу `local.audit_saved_contract_case`,
чтобы увидеть все отдельные атомы и типизированные связи. **Preview** запускает
проверку только локальных данных. Формула также доступна как редактируемый
`flow.loom` и переносимый `flow.loom.json`; `input.json` можно менять.

Вход: два точных сохранённых OpenAPI JSON, один путь GET и до 64 сохранённых
ответов с уникальными метками `case`, явной отметкой версии
`observed_revision` (before/after), статусом, значениями Content-Type и
Content-Length и исходным UTF-8 JSON телом. Рассматривается только
контракт ответа 200 application/json с закрытым объектом и простыми
полями string, boolean, int64 или null. Ссылки на внешние схемы не загружаются.

Сначала компилируются правила обеих версий и сравниваются в обоих
направлениях. Затем каждый сохранённый ответ проверяется против обеих
версий: статус 200, объявленный media type, длина конкретных байтов UTF-8,
диагностика схемы по пути поля. Поэтому даже корректное тело с неверной
длиной или типом ответа не проходит. Нужны несжатые исходные UTF-8 данные
без перекодирования; длина сравнивается с этими байтами, не с неизвестной
передачей по сети. Классы: before_only, after_only, both, neither. Для
каждого случая видно, проходит ли он версию, с которой его связал человек.
В результатах нет содержимого тел, только метки, признаки, имена полей,
типы и причины. Неизвестная отметка версии, конфликт case, неразбираемый
JSON или неподдерживаемая схема останавливают вычисление целиком.

В синтетическом примере ни один язык схемы не является подмножеством другого:
было legacy и числовое quality, стало unit и булево quality. Среди восьми
ответов один проходит только старую версию, один только новую, один обе,
пять ни одну (неподходящие тип/поле/длина/media/status). Все пять также
не проходят указанную для них версию. Решение manual_review, не автоматическая
миграция. Если правила эквивалентны и нет отклонённых примеров, но отсутствует
хотя бы одна версия — insufficient_revision_evidence. Даже при наличии обеих
версий no_conflict_in_supplied_evidence не доказывает совместимость реальной
системы за пределами проверенного контракта и отдельной выборки.

## English summary

This offline Lab analyzes contract-language inclusion and cross-replays
caller-supplied saved response bodies against both closed scalar OpenAPI
response specs. Exact body-byte length, HTTP status/media and per-field
diagnostics stay distinct. Finite sample outcomes do not prove deployed
behavior; recommendation is manual review, never automatic rollout.
The supplied observations are synthetic, not real API captures.

## Independent replay

Run with an explicitly trusted pinned local CLI:

```sh
python3 -B check.py /absolute/path/to/atomloom --expected-cli-sha256 <CLI-SHA256>
```

The checker compares the entire independent Python oracle against both DSL
outputs and the exact pinned Workspace, plus swapped revisions, equivalent
contract, incomplete phase evidence, permutation, UTF‑8 and full refusals.
No network request or native build is performed by the checker.
