"""assistant-009 (12.11): консолидация опыта, рецепты, индикаторы зрелости
навыка и сигнал рецепта в Self-Improvement."""
import json

import pytest

from server import config, improve, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.KNOWLEDGE):
        d.mkdir(parents=True)
    monkeypatch.setattr(config, "IMPROVE_ENABLED", True)
    monkeypatch.setattr(config, "EVALS_ENABLED", True)
    monkeypatch.setattr(config, "KNOWLEDGE_ENGINE_ENABLED", True)


def _instance(name: str, status: str = "done", result: str = "ок") -> dict:
    t = store.create_task(text="экземпляр %s %s\n\nНавык: %s"
                          % (name, store.now_iso(), name),
                          kind="skill", skill=name, allow_duplicate=True)
    t = store.update_task(t["id"], status=status, result=result)
    runs = config.SKILLS / name / "runs.jsonl"
    with runs.open("a", encoding="utf-8") as f:
        f.write(json.dumps(dict(task_id=t["id"], at=store.now_iso())) + "\n")
    return t


# --- Виды опыта (шаг 1) -------------------------------------------------------

def test_experience_kinds_technique_and_decision(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k1", context="тело")
    store.append_experience("k1", "t1", "приём стабилен", kind="technique")
    store.append_experience("k1", "t2", "владелец решил: делать X",
                            kind="decision")
    with pytest.raises(ValueError):
        store.append_experience("k1", "t3", "x", kind="чудо")
    raw = (config.SKILLS / "k1" / "experience.md").read_text("utf-8")
    kinds = [e["kind"] for e in store.parse_experience_entries(raw)]
    assert kinds == ["technique", "decision"]


def test_distill_ignores_decision(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k2", context="тело")
    store.append_experience("k2", "t1", "Факт один. Хорошо")
    store.append_experience("k2", "t2", "Решение владельца: правило",
                            kind="decision")
    res = store.distill_experience("k2", min_runs=1)
    assert res.get("distilled")
    md = (config.SKILLS / "k2" / "skill.md").read_text("utf-8")
    assert "Факт один" in md
    assert "Решение владельца" not in md  # решение не тиражируется автоматикой


# --- Консолидация (шаг 3) ----------------------------------------------------

def test_consolidate_dedup_archive_preserves_sources(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k3", context="тело")
    store.append_experience("k3", "t1", "Шаг А сделан")
    store.append_experience("k3", "t2", "Шаг А сделан")
    store.append_experience("k3", "t3", "Шаг Б сделан")
    store.append_experience("k3", "t4", "Приём: делать Б через кэш",
                            kind="technique")
    r = store.consolidate_experience("k3", keep_recent=1)
    assert r["consolidated"] and r["merged"] == 1
    exp = (config.SKILLS / "k3" / "experience.md").read_text("utf-8")
    # из фактов остался последний уникальный; protected-запись на месте
    assert "(t3) [fact]: Шаг Б сделан" in exp
    assert "[technique]" in exp
    arch_p = config.SKILLS / "k3" / "experience-archive.md"
    assert arch_p.exists()                      # архив создан
    atext = arch_p.read_text("utf-8")
    # дубликат схлопнут с обоими источниками — ничего не потеряно
    assert "(t1,t2) [fact]: Шаг А сделан" in atext
    r2 = store.consolidate_experience("k3", keep_recent=1)
    assert not r2["consolidated"]               # повторно дедуплицировать нечего


def test_consolidate_never_touches_decision_and_validated(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k4", context="тело")
    for i in range(15):
        store.append_experience("k4", "t%d" % i, "Факт %d" % i)
    store.append_experience("k4", "tx", "Решение владельца: X", kind="decision")
    store.append_experience("k4", "ty", "Проверенный приём Y", kind="validated")
    r = store.consolidate_experience("k4", keep_recent=2)
    assert r["consolidated"] and r["archived"] >= 10
    exp = (config.SKILLS / "k4" / "experience.md").read_text("utf-8")
    assert "[decision]: Решение владельца: X" in exp
    assert "[validated]: Проверенный приём Y" in exp
    atext = (config.SKILLS / "k4" / "experience-archive.md").read_text("utf-8")
    assert "Решение владельца" not in atext
    assert "Проверенный приём" not in atext


# --- Рецепт (шаги 2 и 3) -----------------------------------------------------

def test_build_recipe_sections_and_sources(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k5", context="тело")
    store.update_skill("k5", success_criteria=["есть отчёт"])
    store.append_experience("k5", "t0", "Плохой результат без проверки",
                            kind="rejected")
    _instance("k5", status="done", result="готово")
    _instance("k5", status="blocked", result="нет доступа к БД")
    store.append_experience("k5", "t1", "Сначала прогреть кэш. Потом собрать",
                            kind="validated")
    built = store.build_recipe("k5")
    assert built and built["ok_ids"] and built["fail_ids"]
    r = built["recipe"]
    assert "## Входы" in r and "## Проверяемый результат" in r
    assert "- есть отчёт" in r                  # критерии из шаблона
    assert "Сначала прогреть кэш" in r          # приёмы из опыта
    assert "нет доступа к БД" in r              # типичные отказы из blocked
    assert "(отказ в запуске" in r              # ссылка на неудачный прогон
    assert "Плохой результат" not in r          # rejected не попадает в рецепт
    assert "удачные: " in r and "неудачные: " in r


def test_recipe_saved_and_injected_into_instance(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k6", context="тело задачи")
    built = store.build_recipe("k6")
    assert built is None                        # нет прогонов — нет рецепта
    _instance("k6", status="done")
    _instance("k6", status="done")
    store.save_recipe("k6", store.build_recipe("k6")["recipe"])
    assert store.read_recipe("k6")
    pv = store.preview_skill("k6")
    assert "## Рецепт навыка (актуальный)" in pv["text"]


# --- Индикаторы (шаг 5) ------------------------------------------------------

def test_indicators_fields(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k7", context="тело")
    store.update_skill("k7", applies_to="очередь задач",
                       limitations=["только stg"])
    _instance("k7", status="done")
    _instance("k7", status="blocked", result="сбой")
    store.append_experience("k7", "t9", "Приём Z", kind="technique")
    ind = store.skill_indicators("k7")
    assert ind["runs_total"] == 2 and ind["runs_ok"] == 1
    assert ind["success_rate"] == 0.5
    assert ind["applies_to"] == "очередь задач"
    assert ind["limitations"] == ["только stg"]
    assert ind["last_checked_at"] and ind["last_success_at"]
    sk = store.read_skill("k7")
    assert sk["applies_to"] == "очередь задач" and sk["limitations"] == ["только stg"]
    ind2 = store.skill_indicators("нет-такого-навыка")
    assert ind2 == dict()


# --- Сигнал рецепта в improve (шаги 2 и 4) -----------------------------------

def test_recipe_signal_and_no_reinclusion(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k8", context="тело")
    t1 = _instance("k8", status="done")
    improve.analyze("k8")
    proposals = improve.list_proposals("k8")
    assert not [p for p in proposals if p["kind"] == "recipe"]  # 1 прогон — рано
    t2 = _instance("k8", status="done")
    improve.analyze("k8")
    prop = next(p for p in improve.list_proposals("k8")
                if p["kind"] == "recipe")
    assert prop["status"] == "proposed"
    assert prop["occurrences"] == 1
    # тот же экземпляр повторно — счётчик не накручивается
    improve.analyze("k8")
    prop2 = next(p for p in improve.list_proposals("k8")
                 if p["kind"] == "recipe")
    assert prop2["occurrences"] == 1
    # reject: рецепт уже есть / не нужен
    improve.decide("k8", prop2["id"], "reject", comment="рано")
    # новый удачный прогон — occurrence растёт, но повторного включения
    # (возврата в proposed) без владельца не происходит
    _instance("k8", status="done")
    improve.analyze("k8")
    prop3 = next(p for p in improve.list_proposals("k8")
                 if p["kind"] == "recipe")
    assert prop3["status"] == "rejected"
    assert prop3["occurrences"] == 2


def test_recipe_apply_and_baseline_rollback(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("k9", context="тело")
    _instance("k9", status="done")
    # baseline: рецепта ещё нет
    exp = dict(id="exp-1", baseline=dict(workflow=None,
                                         published_version=None,
                                         recipe=None))
    change = dict(type="recipe", recipe="# Рецепт\n\n- шаг 1\n")
    applied = improve._apply_change("k9", dict(id="imp-1", change=change))
    assert applied["type"] == "recipe" and applied["saved"]
    assert store.read_recipe("k9") and "шаг 1" in store.read_recipe("k9")
    # откат к baseline: рецепта не было — файл удаляется
    improve._restore_baseline("k9", exp)
    assert store.read_recipe("k9") is None
    # baseline с рецептом: восстановление старого текста
    exp2 = dict(id="exp-2", baseline=dict(workflow=None,
                                          published_version=None,
                                          recipe="# Старый\n"))
    store.save_recipe("k9", "# Новый\n")
    improve._restore_baseline("k9", exp2)
    assert store.read_recipe("k9").strip() == "# Старый"
    # область: recipe входит в разрешённые через skill_instructions
    assert improve.change_area(change) == "skill_instructions"
    assert improve.assert_change_allowed(change) == "skill_instructions"
