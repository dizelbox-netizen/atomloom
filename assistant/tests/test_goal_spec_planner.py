"""GoalSpecification + Intelligent Planner (фазы 1-2 задания
2026-12-02-T2397).

Сценарии:
- create_goal строит GoalSpecification: ожидаемый результат, метрический
  критерий, ограничения, unknowns, сложность (UNDERSTAND);
- unknowns по отсутствующим scope/deadline/unit; явные success_criteria
  сохраняются; сбой реестра решений не мешает созданию цели;
- start_goal строит ExecutionPlan: режим classify_task, ресурсы,
  верификация (PLAN);
- Skill Discovery: применимый навык выбирается по тегам/названию с
  маппингом параметров; выключенный и непохожий не выбираются (не по
  одному совпадению названия);
- human_guided даёт точки согласования; текст задачи-итерации обогащён
  врезкой плана; нумерация итераций без off-by-one (фикс фаз 1-2);
- next_iteration перестраивает план; GOAL_PLANNED в durable outbox;
  spec и run.plan видны в публичном виде цели.
"""
import json

import pytest

from server import config, events, goals, plan, results, store


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    # OUTBOX — модульная константа events.py: без патча события тестов
    # попали бы в живой outbox сервера (опыт фазы 0)
    monkeypatch.setattr(events, "OUTBOX",
                        tmp_path / "meta" / "events.outbox.jsonl")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS,
              config.ARTIFACTS, config.CLAIMS, config.UNCERTAINTY,
              config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)
    return tmp_path


def _goal(**over):
    payload = dict(
        title="Аудит производительности OMS",
        direction="decrease", baseline=400.0, target=300.0, unit="ms",
        max_iterations=3, allowed_actions=["task.create"],
        risk_class="low", scope="stg", owner="owner")
    payload.update(over)
    return goals.create_goal(payload)


def _skill(name, title, tags=(), enabled=None, inputs=None,
           body="тело навыка"):
    d = config.SKILLS / name
    d.mkdir(parents=True, exist_ok=True)
    lines = ["---", "title: %s" % title]
    if tags:
        lines.append("tags: [%s]" % ", ".join(json.dumps(t) for t in tags))
    if enabled is not None:
        lines.append("enabled: %s" % enabled)
    if inputs:
        lines.append("inputs: %s" % json.dumps(inputs, ensure_ascii=False))
    lines += ["---", "", body]
    (d / "skill.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    return d


# --- Фаза 1: GoalSpecification (UNDERSTAND) -------------------------------

def test_create_goal_builds_spec(env):
    view = _goal()
    spec = view["spec"]
    assert spec["expected_result"].startswith("Аудит производительности OMS")
    assert "с 400.0 до 300.0" in spec["expected_result"]
    assert "ms" in spec["expected_result"]
    metric = [c for c in spec["success_criteria"] if c["kind"] == "metric"]
    assert len(metric) == 1 and metric[0]["criterion_id"] == "m1"
    assert "evaluate" in metric[0]["statement"]
    assert any("task.create" in c for c in spec["constraints"])
    assert spec["complexity"]["score"] >= 0


def test_spec_unknowns_and_explicit_criteria(env):
    spec = _goal(scope="",
                 success_criteria=["собрать графики p95 по шардам"])["spec"]
    kinds = [c["kind"] for c in spec["success_criteria"]]
    assert kinds == ["metric", "check"]
    assert spec["success_criteria"][1]["statement"] == \
        "собрать графики p95 по шардам"
    # scope и deadline не указаны -> честные unknowns
    assert any("scope" in u for u in spec["unknowns"])
    assert any("срок" in u for u in spec["unknowns"])
    # единица указана -> unknowns про единицу нет
    assert not any("единица" in u for u in spec["unknowns"])


def test_spec_deadline_constraint(env):
    spec = _goal(deadline="2026-12-31")["spec"]
    assert any("2026-12-31" in c for c in spec["constraints"])
    assert not any("срок достижения" in u for u in spec["unknowns"])


def test_spec_knowledge_refs(env, monkeypatch):
    from server import decisions

    def fake_search(*a, **kw):
        return [dict(id="k-1", topic="шим p95", status="approved",
                     already_decided=True)]

    monkeypatch.setattr(decisions, "search", fake_search)
    spec = _goal()["spec"]
    assert spec["knowledge_refs"][0]["id"] == "k-1"
    assert spec["knowledge_refs"][0]["already_decided"] is True


def test_spec_knowledge_failure_is_safe(env, monkeypatch):
    from server import decisions

    def boom(*a, **kw):
        raise RuntimeError("реестр недоступен")

    monkeypatch.setattr(decisions, "search", boom)
    assert _goal()["spec"]["knowledge_refs"] == []


def test_old_goal_without_spec_reads_fine(env):
    view = _goal()
    path = config.META / "goals" / (view["goal_id"] + ".json")
    doc = json.loads(path.read_text(encoding="utf-8"))
    del doc["spec"]
    path.write_text(json.dumps(doc, ensure_ascii=False), encoding="utf-8")
    assert "spec" not in goals.get_goal(view["goal_id"])


# --- Фаза 2: ExecutionPlan (PLAN) -----------------------------------------

def test_start_goal_builds_plan(env):
    view = _goal()
    started = goals.start_goal(view["goal_id"])
    p = started["run"]["plan"]
    assert p["mode"] == plan.classify_task(
        "Аудит производительности OMS\nstg")["mode"]
    assert p["mode_reasons"]
    assert p["resources"]["max_iterations"] == 3
    assert p["verification"]
    assert any("verify_result" in v for v in p["verification"])


def test_plan_selects_matching_skill(env):
    _skill("oms-audit-flow", "Аудит производительности OMS",
           tags=["oms", "аудит", "latency"],
           inputs=[dict(name="scope", default="stg"),
                   dict(name="depth", default="quick")])
    _skill("дежурство", "Дежурство OMS", tags=["дежурство"])
    started = goals.start_goal(_goal()["goal_id"])
    skills = started["run"]["plan"]["skills"]
    names = [s["name"] for s in skills]
    assert "oms-audit-flow" in names
    assert "дежурство" not in names
    top = skills[0]
    assert top["params"]["scope"] == "stg"
    assert top["params"]["depth"] == "quick"


def test_plan_skips_disabled_and_deprecated(env):
    # enabled пишется Python-литералом: парсер frontmatter использует
    # ast.literal_eval (lowercase false остаётся строкой)
    _skill("sk-off", "Аудит производительности OMS",
           tags=["oms", "аудит"], enabled=False)
    d = _skill("sk-old", "Аудит производительности OMS",
               tags=["oms", "аудит"])
    md = (d / "skill.md").read_text(encoding="utf-8")
    (d / "skill.md").write_text(
        md.replace("---\n", "---\nlifecycle: deprecated\n", 1),
        encoding="utf-8")
    started = goals.start_goal(_goal()["goal_id"])
    assert started["run"]["plan"]["skills"] == []


def test_plan_no_single_word_match(env):
    # одно совпадение (oms) — ниже порога применимости
    _skill("oms-notes", "Заметки по OMS", tags=["заметки"])
    started = goals.start_goal(_goal()["goal_id"])
    assert started["run"]["plan"]["skills"] == []
    assert any("Skill не найден" in w
               for w in started["run"]["plan"]["warnings"])


def test_plan_human_guided_approval_points(env):
    started = goals.start_goal(
        _goal(title="Аудит OMS, изменения согласовать со мной")["goal_id"])
    p = started["run"]["plan"]
    assert p["mode"] == "human_guided"
    assert p["approval_points"]
    assert any("assistant-013" in a for a in p["approval_points"])


def test_iteration_task_enriched(env):
    _skill("oms-audit-flow", "Аудит производительности OMS",
           tags=["oms", "аудит"])
    started = goals.start_goal(_goal()["goal_id"])
    task = store.read_task(started["run"]["task_ids"][0])
    assert "Планировщик цели:" in task["text"]
    assert "Режим:" in task["text"]
    assert "oms-audit-flow" in task["text"]


def test_iteration_number_no_off_by_one(env):
    goal_id = _goal()["goal_id"]
    started = goals.start_goal(goal_id)
    first_task = started["run"]["task_ids"][0]
    goals.evaluate_goal(goal_id, 350.0, ["task:" + first_task],
                        actor="owner")
    again = goals.next_iteration(goal_id, actor="owner")
    second_task = again["run"]["task_ids"][-1]
    assert "итерация 2" in store.read_task(second_task)["text"]
    # T3490: заголовок задачи-итерации без хэша цели
    assert "[Goal" not in store.read_task(second_task)["text"]


def test_next_iteration_replans(env):
    goal_id = _goal()["goal_id"]
    started = goals.start_goal(goal_id)
    first_task = started["run"]["task_ids"][0]
    goals.evaluate_goal(goal_id, 350.0, ["task:" + first_task],
                        actor="owner")
    again = goals.next_iteration(goal_id, actor="owner")
    assert again["run"]["plan"]["mode"]
    assert again["run"]["iteration"] == 2


def test_goal_planned_event_in_outbox(env):
    started = goals.start_goal(_goal()["goal_id"])
    rows = [json.loads(ln)
            for ln in events.OUTBOX.read_text(encoding="utf-8").splitlines()
            if ln.strip()]
    planned = [r for r in rows if r.get("type") == "GOAL_PLANNED"]
    assert planned
    assert planned[-1]["payload"]["goal_id"] == started["goal_id"]


def test_view_exposes_spec_and_plan(env):
    goal_id = _goal()["goal_id"]
    started = goals.start_goal(goal_id)
    assert started["spec"]["expected_result"]
    assert started["run"]["plan"]["mode"]
    fresh = goals.get_goal(goal_id)
    assert fresh["spec"]["success_criteria"]
    assert isinstance(fresh["run"]["plan"]["capabilities"], list)
