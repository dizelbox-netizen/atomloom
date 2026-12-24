# Thirteen composable research labs / Тринадцать составных лабораторий

These are runnable, editable formulas, not mock previews. Each has an
explicit typed input contract, authored Loom text, portable JSON, a
ready-to-import Studio Workspace and independent expected results. The
included data are deliberately synthetic. Replace them with appropriately
approved observations for a real study; these examples do not acquire data,
operate a browser, deploy a service, make purchases, or perform external
actions.

## Open and run in Studio / Как открыть в Studio

1. Откройте Studio на компьютере, где она запущена, например
   `http://127.0.0.1:7071/`. Не меняйте порт действующего экземпляра.
2. В редакторе выберите **Перенести формулу вместе со входами → Открыть файл
   формулы и входов**. Загрузите один из файлов Workspace ниже. Это только
   заполняет редактор; ничего не выполняется.
3. Нажмите **Инспектировать формулу**. Смотрите типы входов/выходов,
   зависимости, атомы и тела вложенных формул в исходнике. Инспекция
   проверяет план без запуска.
4. Нажмите **Preview with live progress** для явного чистого запуска. Панель
   показывает завершения верхнеуровневых шагов; это не доказательство
   параллельности. Выберите обычный нативный шаг для просмотра его данных
   согласно [руководству Studio](studio-quickstart-ru.md). Сравните итоговый
   JSON с `expected.json`.
5. Измените параметры во входном JSON (или откройте второй Workspace),
   снова инспектируйте и запускайте. Видимые правила в `flow.loom` можно
   изменять по атомам. Не переносите реальные секреты в учебные файлы.

## Choose a laboratory / Что исследовать

| Laboratory | Ready-to-open workspace | Reproducible observation |
| --- | --- | --- |
| [Project capacity investment](../examples/project-capacity-investment-lab/README.md) / Ресурсный план | [Base](../examples/project-capacity-investment-lab/workspace.json), [Deadline 4](../examples/project-capacity-investment-lab/workspace-accelerate.json), [Abstain](../examples/project-capacity-investment-lab/workspace-no-option.json) | Frontier costs/ticks: 210/9, 310/7, 410/6, 510/4. Budget/deadline changes shortlist; infeasible and dominated alternatives stay explicit. |
| [Paired alert decision](../examples/paired-alert-decision-lab/README.md) / Сравнение моделей | [Base](../examples/paired-alert-decision-lab/workspace.json), [Swapped scores](../examples/paired-alert-decision-lab/workspace-shift.json), [Ties](../examples/paired-alert-decision-lab/workspace-ties.json) | Full AUC and partial AUC disagree; net benefit reverses at different thresholds. No automatic winning model. |
| [Sampled-state monitoring](../examples/sampled-state-monitoring-research/README.md) / Мониторинг реестра | [Base](../examples/sampled-state-monitoring-research/workspace.json) | Seven observations: 3 observed change brackets, 2 sampling-gap reviews, 4 uncertain cutoffs and 4 empty windows. No inferred continuous state or sale/absence. |
| [JSON:API ingestion triage](../examples/jsonapi-ingestion-triage-lab/README.md) / Проверка источников | [Base](../examples/jsonapi-ingestion-triage-lab/workspace.json) | Seven saved synthetic sources: 2 accepted, 4 review, 1 refused under the displayed policy; malformed evidence refuses the entire run. No actual ingestion or full schema validation. |
| [Saved document transfer consistency](../examples/saved-document-transfer-lab/README.md) / Согласованность передачи документа | [Base](../examples/saved-document-transfer-lab/workspace.json), [Duplicate](../examples/saved-document-transfer-lab/workspace-duplicate.json), [Wrong digest](../examples/saved-document-transfer-lab/workspace-wrong-digest.json), [Text mode](../examples/saved-document-transfer-lab/workspace-text-mode.json) | Exact name, media type, digest and binary manifest agreement vs review on ambiguity, wrong digest and text-mode-only match. No file read/transfer or authenticity claim. |
| [Longitudinal multi-source registry](../examples/longitudinal-source-registry-research/README.md) / Сопоставление источников во времени | [Base](../examples/longitudinal-source-registry-research/workspace.json) | Eleven saved observations: two entity/source-pair summaries, three agreed captures, one disagreement, one left-only and one right-only capture, two observed reversals, one unpaired entity. Overlapping brackets do not establish exact transition time. |
| [Battery dispatch tradeoffs](../examples/battery-dispatch-tradeoff-lab/README.md) / Анализ накопителя энергии | [Base](../examples/battery-dispatch-tradeoff-lab/workspace.json), [Tight budget](../examples/battery-dispatch-tradeoff-lab/workspace-tight.json), [Abstain](../examples/battery-dispatch-tradeoff-lab/workspace-abstain.json), [Endpoint](../examples/battery-dispatch-tradeoff-lab/workspace-endpoint.json), [Signed prices](../examples/battery-dispatch-tradeoff-lab/workspace-signed.json) | Synthetic fixed/operating costs 0/31, 4/23, 12/15, 15/15, 8/23; shortlist changes with budget and total cap. No actual energy savings or control action. |
| [Markov degradation burden](../examples/markov-degradation-burden-lab/README.md) / Риск длительной деградации | [Base](../examples/markov-degradation-burden-lab/workspace.json), [Identical models](../examples/markov-degradation-burden-lab/workspace-identical.json), [Shift](../examples/markov-degradation-burden-lab/workspace-shift.json), [Zero transitions](../examples/markov-degradation-burden-lab/workspace-zero.json) | Both model means equal four degraded observations, but all-eight burden probability is 4782969/20000000 vs 1/20000000. Exact supplied transition assumptions only, no reliability forecast or automatic winner. |
| [Saved client release triage](../examples/saved-client-release-triage-lab/README.md) / Проверка клиентской интеграции | [Base](../examples/saved-client-release-triage-lab/workspace.json), [Review](../examples/saved-client-release-triage-lab/workspace-review.json), [Policy refusal](../examples/saved-client-release-triage-lab/workspace-policy-refusal.json) | Eight saved synthetic release evidence rows: 2 accepted, 3 review, 3 refused under explicit rules. No actual browser execution or release. |
| [Survey joint-design sensitivity](../examples/survey-joint-design-sensitivity-lab/README.md) / Чувствительность выборочного исследования | [Base](../examples/survey-joint-design-sensitivity-lab/workspace.json), [Independent](../examples/survey-joint-design-sensitivity-lab/workspace-independent.json), [Negative](../examples/survey-joint-design-sensitivity-lab/workspace-negative.json), [Signed](../examples/survey-joint-design-sensitivity-lab/workspace-signed.json) | Same estimated total 12 but exact variance estimates 4 vs52 and independent benchmark36; negative estimates flagged rather than clipped. No confidence interval or significance claim. |
| [Workforce queue tradeoffs](../examples/workforce-queue-tradeoff-lab/README.md) / Планирование очереди исполнителей | [Base](../examples/workforce-queue-tradeoff-lab/workspace.json), [Tight budget](../examples/workforce-queue-tradeoff-lab/workspace-tight.json), [Abstain](../examples/workforce-queue-tradeoff-lab/workspace-abstain.json), [All stress blocked](../examples/workforce-queue-tradeoff-lab/workspace-stress-blocked.json), [Signed cost](../examples/workforce-queue-tradeoff-lab/workspace-signed.json) | Both steady and flexible alternatives survive the base fixed/worst-cost frontier. Lean stress-infeasible remains explicit, tight budget narrows shortlist and total cap 14 abstains. Separate scenario rosters are modeled recourse, not guaranteed real staffing. |
| [Provider field admission review](../examples/provider-field-admission-review/README.md) / Качество данных поставщиков | [Base](../examples/provider-field-admission-review/workspace.json) | Quarantine all duplicate copies and malformed shape; explicit field provider priorities, source provenance, missing/null and disagreement review. No automatic admission or identity conclusion. |
| [Fleet route capacity](../examples/fleet-route-capacity-lab/README.md) / Маршруты и вместимость парка | [Base](../examples/fleet-route-capacity-lab/workspace.json), [Tight fixed cost](../examples/fleet-route-capacity-lab/workspace-tight-fixed.json), [Route limit](../examples/fleet-route-capacity-lab/workspace-route-limit.json), [Abstain](../examples/fleet-route-capacity-lab/workspace-abstain.json), [Unserved](../examples/fleet-route-capacity-lab/workspace-unserved.json), [Asymmetric costs](../examples/fleet-route-capacity-lab/workspace-asymmetric.json) | Modeled fixed/route/total costs 15/28/43 truck and 7/42/49 vans, both shortlisted in base; fixed or route constraint changes choice, total42 abstains, unserved cases preserved. No actual reservation or dispatch. |

The [Lab Cookbook verifier](lab-cookbook-verifier.md) also lists, inspects and explicitly runs all 41 pinned synthetic presets without a UI.

The same entry interface can be called from a trusted local CLI and its
dependency-free Python SDK. To inspect and run an example from the repository
root with a prebuilt compatible stock CLI:

```sh
atomloom check-workspace examples/project-capacity-investment-lab/workspace.json
atomloom run-text examples/project-capacity-investment-lab/flow.loom --input examples/project-capacity-investment-lab/input.json
```

Use the reviewed `plan_hash` returned from `check-workspace` for a separately
pinned run, as described in
[workspace integrity checks](studio.md).
A plan hash pins the compiled formula, not sample data; review and pin the
workspace bytes separately when that distinction matters.

Through the SDK, the two actions are deliberately separate:

```python
from atomloom import Engine

engine = Engine("/absolute/path/to/atomloom")
path = "examples/project-capacity-investment-lab/workspace.json"
contract = engine.check_workspace(path)  # no execution
# Explicit run after reviewing the formula, inputs and contract.
outputs = engine.run_workspace(path, expect_plan=contract["plan_hash"])
print(outputs["decision"], outputs["shortlist"])
```

A local synthetic proof establishes only that the formula behaves as specified
on the supplied inputs. It does not establish market returns, causal effects,
source authority, production model quality, actual resource availability or
a real external action. See each laboratory's independent checker and
documented scope.
