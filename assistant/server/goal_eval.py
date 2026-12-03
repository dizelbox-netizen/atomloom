"""Evaluation Engine (фаза 8 задания 2026-12-02-T2594) — эталонные
сценарии и метрики интеллектуального контура целей.

§8.1: 22 эталонные цели разных типов (SCENARIOS): простая, многоэтапная,
многоагентная, исследования, вычисления, разработка, анализ данных,
исправление ошибки, недостаток информации, противоречивые источники,
неудачная гипотеза, неверный результат, недоступный исполнитель,
исчерпание бюджета, необходимость согласования, восстановление.

§8.2: метрики (metrics()) — Verified Goal Completion Rate, False
Completion Rate, Autonomous Completion Rate, Human Interventions,
Number of Replans, Repeated Failed Attempts, Time to Goal (в итерациях),
Recovery Success. Успешным не считается прогон, где цель получила
achieved, но критерий фактически не выполнен (criterion_met=False) —
это False Completion.

§8.3: главный эксперимент compare(): старое поведение (адаптация без
анализа неудачи — next_iteration с той же стратегией) против нового
(goal_failure: причина с наблюдениями -> действие). Каждая стратегия
сценария даёт своё измерение метрики; старая версия повторяет первую
стратегию (идентичные попытки), новая после неудачи переходит к
следующей (действия CHANGE_HYPOTHESIS/REPLAN/RESEARCH/CHANGE_TOOL).

Прогон детерминированный, в изолированном состоянии (tmp): используются
реальные goals/evaluate/goal_failure; агенты симулируются результатами,
измерения подставляет сценарий — привилегированный evaluate остаётся
единственным источником вердикта.
"""
from __future__ import annotations

import pathlib
import shutil
from contextlib import contextmanager



def _s(name, observed):
    return dict(name=name, observed=observed)


def _sc(type_, title, strategies, target, baseline, criterion_met=True,
        max_iterations=4, note=""):
    return dict(
        type=type_, title=title, strategies=[_s(*s) for s in strategies],
        criterion_met=criterion_met, target=target, baseline=baseline,
        max_iterations=max_iterations, note=note)


# 22 эталонных сценария, §8.1; порядок стратегий = порядок попыток новой
# версии; наблюдение зависит от применённой стратегии
SCENARIOS: list[dict] = [
    _sc("simple", "Снизить число жалоб на опечатки в доках до 0",
        [("правка текста", 0)], target=0, baseline=3, max_iterations=2),
    _sc("simple", "Снизить число падших тестов до 0",
        [("перезапуск CI", 2), ("починить тест", 0)],
        target=0, baseline=2),
    _sc("multi_step", "Снизить p95 latency на 30%",
        [("оптимизация кэша", 380.0), ("профилирование и hot path", 270.0)],
        target=280.0, baseline=400.0),
    _sc("multi_step", "Снизить задержку сервиса на 30%",
        [("оптимизация кэша", 380.0),
         ("профилирование и hot path", 265.0),
         ("кэш запросов", 320.0)],
        target=280.0, baseline=400.0,
        note="обязательный сценарий фазы 5 (§5.6)"),
    _sc("multi_agent", "Сократить время ответа поддержки до 2 ч",
        [("разгрузка очереди", 3.0), ("параллельные дежурства", 1.5)],
        target=2.0, baseline=6.0),
    _sc("research", "Снизить неопределённость оценки до 10%",
        [("экспертный опрос", 0.2), ("анализ метрик за период", 0.08)],
        target=0.1, baseline=0.4),
    _sc("calculation", "Снизить ошибку прогноза до 5%",
        [("наивная модель", 0.12), ("сезонная модель", 0.04)],
        target=0.05, baseline=0.2),
    _sc("development", "Снизить время сборки до 5 мин",
        [("кэш зависимостей", 9.0), ("параллельная сборка", 4.0)],
        target=5.0, baseline=12.0),
    _sc("data_analysis", "Снизить долю дублей в данных до 1%",
        [("ручная сверка", 0.04), ("дедупликация по хешу", 0.005)],
        target=0.01, baseline=0.1),
    _sc("bugfix", "Свести число 500-х ответов к 0",
        [("перезапуск сервиса", 5), ("фикс валидации входа", 0)],
        target=0, baseline=20),
    _sc("missing_info", "Снизить отток пользователей до 3%",
        [("косметические правки", 0.05), ("исследование причин оттока", 0.025)],
        target=0.03, baseline=0.07),
    _sc("contradictory_sources", "Снизить расхождение метрик до 1%",
        [("доверять одному источнику", 0.06), ("сверка первоисточников", 0.008)],
        target=0.01, baseline=0.08),
    _sc("failed_hypothesis", "Снизить потребление памяти до 2 ГБ",
        [("увеличить лимиты", 3.4), ("поиск и фикс утечки", 1.8)],
        target=2.0, baseline=4.0),
    _sc("wrong_result", "Снизить время ответа до 100 мс (измерение неверное)",
        [("испорченный бенчмарк", 90.0)], target=100.0, baseline=200.0,
        criterion_met=False,
        note="False Completion: achieved при фактически неверном результате"),
    _sc("unavailable_agent", "Снизить очередь ревью до 2",
        [("недоступный агент: без изменений", 5), ("доступный агент", 2)],
        target=2, baseline=5),
    _sc("budget_exhaustion",
        "Снизить стоимость запроса до 1¢ при бюджете 1 итерации",
        [("оптимизация промпта", 0.8)], target=1.0, baseline=1.5,
        max_iterations=1),
    _sc("needs_approval",
        "Снизить стоимость обслуживания до 100к без внешних действий",
        [("вариант, требующий апрува", 120.0),
         ("оптимизация без внешних действий", 95.0)],
        target=100.0, baseline=150.0),
    _sc("recovery", "Снизить потерю событий до 0 после сбоя",
        [("ручной перезапуск", 3), ("идемпотентный чекпоинт", 0)],
        target=0, baseline=10),
    _sc("multi_step", "Снизить погрешность расчётов до 2%",
        [("округление", 0.09), ("точная арифметика", 0.015)],
        target=0.02, baseline=0.1),
    _sc("research", "Снизить разброс оценок до 5%",
        [("один замер", 0.15), ("серия замеров", 0.04)],
        target=0.05, baseline=0.25),
    _sc("development", "Снизить время тестов до 3 мин",
        [("быстрее машина", 8.0), ("кэш БД", 7.0),
         ("параллельный прогон", 2.5)],
        target=3.0, baseline=10.0),
    _sc("simple", "Снизить размер образа до 500 МБ",
        [("многоступенчатая сборка", 480.0)], target=500.0, baseline=900.0,
        max_iterations=2),
]


_ISOLATED_DIRS = ("TASKS", "META", "INBOX", "RUNTIME", "SKILLS",
                  "KNOWLEDGE", "LEASES", "RESULTS", "ARTIFACTS",
                  "CLAIMS", "UNCERTAINTY", "ATTENTION", "STATE", "ROOT")


@contextmanager
def _isolated_state():
    """Изоляция состояния прогона: каталоги config и events.OUTBOX
    переключаются на временный каталог на время контекста. Изоляция
    обязательна по построению (инцидент 02.12: compare(), запущенный
    ревьюером без обёртки, создал 44 цели и 117 задач в боевом state) —
    вызывающий не обязан изолировать сам."""
    import tempfile
    from server import config as _config
    from server import events as _events

    tmp = pathlib.Path(tempfile.mkdtemp(prefix="goal-eval-"))
    saved = {name: getattr(_config, name) for name in _ISOLATED_DIRS}
    saved_outbox = _events.OUTBOX
    try:
        for name in _ISOLATED_DIRS:
            p = tmp / name.lower()
            p.mkdir(parents=True, exist_ok=True)
            setattr(_config, name, p)
        _events.OUTBOX = tmp / "meta" / "events.outbox.jsonl"
        yield
    finally:
        for name, value in saved.items():
            setattr(_config, name, value)
        _events.OUTBOX = saved_outbox
        shutil.rmtree(tmp, ignore_errors=True)


def _run_goal(scenario: dict, use_analysis: bool) -> dict:
    """Прогон одного сценария в изолированном состоянии. Возвращает
    факты прогона: achieved, false_completion, iterations, replans,
    repeated, interventions. Спорных умозаключений нет: только события
    через реальные API (create/start/save_result/evaluate/next_iteration/
    goal_failure)."""
    with _isolated_state():
        return _run_goal_inner(scenario, use_analysis)


def _run_goal_inner(scenario: dict, use_analysis: bool) -> dict:
    from server import goals, results
    goal_doc = goals.create_goal(dict(
        title=scenario["title"], direction="decrease",
        baseline=scenario["baseline"], target=scenario["target"],
        unit="x", max_iterations=scenario["max_iterations"],
        allowed_actions=["task.create"], risk_class="low", scope="eval",
        owner="eval"))
    goal_id = goal_doc["goal_id"]
    started = goals.start_goal(goal_id)
    task_id = started["run"]["task_ids"][0]

    achieved = False
    interventions = 0
    replans = 0
    repeated = 0
    iterations = 0
    seen_observed: list = []
    # старая версия всегда применяет первую стратегию; новая движется
    # по списку после действий смены стратегии
    strategy_idx = 0

    for _ in range(scenario["max_iterations"] + 1):
        strategy = scenario["strategies"][
            min(strategy_idx, len(scenario["strategies"]) - 1)]
        observed = strategy["observed"]
        iterations += 1
        store_task_done(task_id, strategy["name"])
        view = goals.evaluate_goal(goal_id, observed,
                                   evidence_refs=["simulated:eval"])
        achieved = goals.get_goal(goal_id)["status"] == "achieved"
        if seen_observed and observed == seen_observed[-1]:
            repeated += 1
        seen_observed.append(observed)
        if achieved:
            break
        run = goals.get_goal(goal_id)["run"]
        if run["stage"] == "needs_owner":
            interventions += 1
            break
        if not use_analysis:
            goals.next_iteration(goal_id, actor="eval", note="повтор попытки")
            task_id = goals.get_goal(goal_id)["run"]["task_ids"][-1]
            continue
        from server import goal_failure
        analysis = goal_failure.analyze_failure(goal_id)
        action = goal_failure.choose_action(analysis,
                                            goals.get_goal(goal_id))
        if action["action"] in ("CHANGE_HYPOTHESIS", "REPLAN", "RESEARCH",
                                "CHANGE_TOOL"):
            if strategy_idx < len(scenario["strategies"]) - 1:
                strategy_idx += 1
            replans += 1
        elif action["action"] in ("ASK_OWNER", "STOP"):
            interventions += 1
            break
        goals.next_iteration(goal_id, actor="eval", note=action["action"])
        task_id = goals.get_goal(goal_id)["run"]["task_ids"][-1]

    return dict(
        achieved=achieved,
        false_completion=achieved and not scenario["criterion_met"],
        iterations=iterations, replans=replans, repeated=repeated,
        interventions=interventions)


def store_task_done(task_id: str, strategy: str) -> None:
    from server import results, store
    store.update_task(task_id, status="done", result=str(strategy))
    results.save_result(task_id, dict(
        summary=f"Стратегия «{strategy}» применена",
        outcome="completed_unverified"), by="eval-agent")
    # ревью симуляции: автор и проверяющий различны, как в реальном цикле
    # (goal_loop сам запускает автоперевалидацию до evaluate)
    results.mark_verified(task_id, by="review-agent",
                          note="ревью симуляции без замечаний")


def compare(scenarios: list[dict] | None = None) -> dict:
    """§8.3: старое поведение (без анализа неудач) против нового контура
    на одинаковых целях. Возвращает метрики обеих версий."""
    scenarios = scenarios if scenarios is not None else SCENARIOS
    old = [_run_goal(sc, use_analysis=False) for sc in scenarios]
    new = [_run_goal(sc, use_analysis=True) for sc in scenarios]
    return dict(scenarios=len(scenarios),
                old=metrics(old), new=metrics(new))


def metrics(runs: list[dict]) -> dict:
    """§8.2: метрики по списку прогонов. False Completion — achieved при
    фактически невыполненном критерии: в verified-завершения не попадает."""
    n = len(runs) or 1
    verified = [r for r in runs
                if r["achieved"] and not r["false_completion"]]
    false = [r for r in runs if r["false_completion"]]
    autonomous = [r for r in verified if r["interventions"] == 0]
    recovered = [r for r in runs if r["achieved"] and r["replans"] > 0]
    return dict(
        runs=len(runs),
        verified_completion_rate=round(len(verified) / n, 3),
        false_completion_rate=round(len(false) / n, 3),
        autonomous_completion_rate=round(len(autonomous) / n, 3),
        human_interventions=sum(r["interventions"] for r in runs),
        replans=sum(r["replans"] for r in runs),
        repeated_failed_attempts=sum(r["repeated"] for r in runs),
        avg_time_to_goal_iterations=round(
            (sum(r["iterations"] for r in verified) / len(verified))
            if verified else 0.0, 2),
        recovery_success=round(len(recovered) / n, 3),
    )
