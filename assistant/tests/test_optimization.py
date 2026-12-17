"""Ревизор ненужной работы (промпт 29/30, T1515): WasteFinding,
классификаторы, механизм исключений (dismiss -> revisit_if), preview и API.

Обязательные сценарии промпта (раздел 7):
- два похожих Task с разными владельцами не объединяются автоматически;
- исторический скрипт с активным запуском не предлагается к удалению
  (предупреждение, keep);
- отклонённая рекомендация подавляется до revisit_if и возвращается после;
- при архивировании preview показывает affected + rollback и не меняет файлы
  (восстановимость);
- smoke: повторный analyze не создаёт дублей, API-валидация.
"""
from datetime import datetime, timedelta, timezone
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, main, optimization, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "TASKS", tmp_path / "state" / "tasks")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "state" / "skills")
    monkeypatch.setattr(config, "OPTIMIZATION",
                        tmp_path / "state" / "optimization")
    monkeypatch.setattr(config, "META", tmp_path / "state" / "meta")
    for d in (config.TASKS, config.SKILLS, config.OPTIMIZATION):
        d.mkdir(parents=True, exist_ok=True)


def _write_task(task_id: str, status="open", created="2026-11-01T10:00:00",
                updated="2026-11-01T10:00:00", owner="", text="Задача",
                tags=()) -> Path:
    lines = ["---", "id: %s" % task_id, "status: %s" % status,
             "created: %s" % created, "updated: %s" % updated]
    if owner:
        lines.append("owner: %s" % owner)
    if tags:
        lines.append("tags: [%s]" % ", ".join("\"%s\"" % t for t in tags))
    lines += ["---", "", "## Что нужно сделать", "", text]
    p = config.TASKS / ("%s.md" % task_id)
    p.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return p


def _skill(name: str, title: str, tags=(), run_mode="manual",
           schedule="") -> Path:
    d = config.SKILLS / name
    (d / "scripts").mkdir(parents=True, exist_ok=True)
    lines = ["---", "title: %s" % title]
    if tags:
        lines.append("tags: [%s]" % ", ".join("\"%s\"" % t for t in tags))
    lines.append("run_mode: %s" % run_mode)
    if schedule:
        lines.append("schedule: %s" % schedule)
    lines += ["---", "", "тело навыка"]
    (d / "skill.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    return d


def _by_refs(findings, *refs):
    wanted = set(refs)
    return [f for f in findings if set(f["object_refs"]) == wanted]


# --- обязательный сценарий 1: дубли разных владельцев ------------------------

def test_duplicate_tasks_different_owners_not_merged(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _write_task("dup-a", owner="alice",
                text="Починить виджет планировщика очереди задач",
                tags=["планировщик"])
    _write_task("dup-b", owner="bob",
                text="Починить виджет планировщика очереди задач срочно",
                tags=["планировщик"])
    res = optimization.analyze()
    assert res["by_kind"]["duplicate-task"] == 1
    f = _by_refs(opt := optimization.load_findings(), "dup-a", "dup-b")[0]
    # объединение НЕ выполняется автоматически: только review для владельца
    assert f["proposed_action"] == "review"
    assert f["status"] == "proposed"
    assert f["risk"] == "high"
    assert "владельц" in f["reason"]
    # файлов задач никто не менял
    a = store.read_task("dup-a")
    b = store.read_task("dup-b")
    assert a["status"] == "open" and b["status"] == "open"


def test_duplicate_tasks_same_owner_proposed_review(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _write_task("dup-c", owner="alice",
                text="Починить виджет планировщика очереди задач")
    _write_task("dup-d", owner="alice",
                text="Починить виджет планировщика очереди задач повторно")
    optimization.analyze()
    f = _by_refs(optimization.load_findings(), "dup-c", "dup-d")[0]
    assert f["proposed_action"] == "review"
    assert f["status"] == "proposed"


# --- обязательный сценарий 2: активный скрипт не предлагается к удалению ----

def test_script_with_active_run_kept_with_warning(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("исторический", "Исторический скилл")
    (config.SKILLS / "исторический" / "scripts" / "legacy_fix.sh").write_text(
        "#!/bin/sh\necho legacy\n", encoding="utf-8")
    # активная задача использует скрипт прямо сейчас
    _write_task("run-1", status="in_progress",
                text="Прогон: bash state/skills/исторический/scripts/legacy_fix.sh")
    res = optimization.analyze()
    findings = optimization.load_findings()
    cand = [f for f in findings if f["kind"] == "unused-script"
            and f["object_refs"] == [str(config.SKILLS / "исторический"
                                               / "scripts" / "legacy_fix.sh")]]
    assert cand, "находка по скрипту должна быть с предупреждением"
    f = cand[0]
    assert f["proposed_action"] == "keep"
    assert f["risk"] == "high"
    assert "не предлагается" in f["reason"]
    assert f["dependencies"], "активная ссылка должна быть в зависимостях"


def test_unused_script_proposed_disable(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("сирота", "Скилл без запусков")
    (config.SKILLS / "сирота" / "scripts" / "orphan.sh").write_text(
        "#!/bin/sh\n", encoding="utf-8")
    res = optimization.analyze()
    findings = optimization.load_findings()
    cand = [f for f in findings if f["kind"] == "unused-script"]
    assert len(cand) == 1
    assert cand[0]["proposed_action"] == "disable"
    # честная неопределённость динамических ссылок
    assert any("неопределённость" in e for e in cand[0]["evidence"])


# --- обязательный сценарий 3: подавление отклонённого до revisit_if ----------

def test_dismissed_suppressed_until_revisit(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _write_task("old-1", created="2026-01-01T10:00:00",
                updated="2026-01-01T10:00:00")
    now = datetime.now(timezone.utc)
    optimization.analyze(now=now)
    f = [x for x in optimization.load_findings()
         if x["kind"] == "stale-task"][0]
    assert f["id"].startswith("wf-")
    # владелец отклоняет с revisit через 30 дней
    revisit = (now + timedelta(days=30)).strftime("%Y-%m-%dT%H:%M:%S")
    d = optimization.decide(f["id"], "dismiss", actor="owner",
                            reason="разберём позже", revisit_if=revisit)
    assert d["status"] == "dismissed" and d["revisit_if"] == revisit
    # история решений записана
    hist = optimization.list_decisions(f["id"])
    assert len(hist) == 1 and hist[0]["decision"] == "dismiss"
    assert hist[0]["actor"] == "owner" and hist[0]["reason"] == "разберём позже"
    # до revisit: подавляется, не пересоздаётся
    res = optimization.analyze(now=now + timedelta(days=1))
    assert res["suppressed"] >= 1
    assert optimization.list_findings(status="proposed") == []
    # после revisit: снова предлагается (findings сохраняется, revisit снят)
    optimization.analyze(now=now + timedelta(days=31))
    alive = [x for x in optimization.load_findings() if x["id"] == f["id"]]
    assert alive and alive[0]["status"] == "proposed"


# --- обязательный сценарий 4: архив сохраняет восстановимость ----------------

def test_archive_preview_dry_run_rollback(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _write_task("stale-x", created="2026-01-01T10:00:00",
                updated="2026-01-01T10:00:00")
    optimization.analyze()
    f = [x for x in optimization.load_findings()
         if x["kind"] == "stale-task" and x["object_refs"] == ["stale-x"]][0]
    before = (config.TASKS / "stale-x.md").read_text(encoding="utf-8")
    pv = optimization.preview(f["id"])
    # dry run: affected + rollback, ничего не изменено
    assert pv["proposed_action"] == "archive"
    assert pv["executable"] is False
    assert dict(ref="stale-x", kind="task") in [
        dict(ref=a["ref"], kind=a["kind"]) for a in pv["affected"]]
    steps = " ".join(r["step"] for r in pv["rollback"])
    assert "status=open" in steps and "archived_from" in steps
    after = (config.TASKS / "stale-x.md").read_text(encoding="utf-8")
    assert before == after, "preview НЕ должен менять файлы"
    # восстановимость: store возвращает прежний статус при повторном open
    store.update_task("stale-x", status="archived")
    assert store.read_task("stale-x")["archived_from"] == "open"
    store.update_task("stale-x", status="open")
    assert store.read_task("stale-x")["status"] == "open"


# --- обязательный сценарий 4: repeated-failing-check -------------------------

def test_repeated_failing_detected(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    p = _write_task("fail-1", text="Никогда не решается")
    p.write_text(p.read_text(encoding="utf-8").replace(
        "---\n", "---\nattempts: 5\n", 1), encoding="utf-8")
    optimization.analyze()
    f = [x for x in optimization.load_findings()
         if x["kind"] == "repeated-failing-check"][0]
    assert f["object_refs"] == ["fail-1"]
    assert f["proposed_action"] == "review"


# --- обязательный сценарий 5: redundant-skill --------------------------------

def test_redundant_skills_same_schedule(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill("ежедневный-а", "Отчёт по дежурству", run_mode="schedule",
           schedule="0 9 * * *", tags=["дежурство"])
    _skill("ежедневный-б", "Дневной отчёт дежурства", run_mode="schedule",
           schedule="0 9 * * *", tags=["дежурство"])
    optimization.analyze()
    f = [x for x in optimization.load_findings()
         if x["kind"] == "redundant-skill"]
    assert f, "дубль расписания должен обнаруживаться"
    assert f[0]["proposed_action"] == "merge"
    # скиллы не выключены анализом
    assert store.read_skill("ежедневный-а")["enabled"] is not False


# --- smoke: идемпотентность analyze + валидация ------------------------------

def test_analyze_idempotent_and_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _write_task("t-1")
    r1 = optimization.analyze()
    r2 = optimization.analyze()
    assert r2["created"] == 0, "повторный analyze не должен создавать дубли"
    assert r2["total"] == r1["total"]
    # фильтры валидируются
    with pytest.raises(ValueError):
        optimization.list_findings(kind="not-a-kind")
    with pytest.raises(ValueError):
        optimization.list_findings(status="bogus")
    with pytest.raises(ValueError):
        optimization.decide("wf-unknown", "destroy")
    with pytest.raises(ValueError):
        optimization.decide("wf-x", "dismiss", revisit_if="не дата")
    with pytest.raises(KeyError):
        optimization.decide("wf-unknown", "dismiss")
    with pytest.raises(KeyError):
        optimization.preview("wf-unknown")


# --- API ----------------------------------------------------------------------

def test_api_findings_analyze_decision_preview(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    _write_task("api-1", created="2026-01-01T10:00:00",
                updated="2026-01-01T10:00:00")
    # analyze read-only, идемпотентен
    r = client.post("/api/optimization/analyze")
    assert r.status_code == 200
    n = r.json()["total"]
    assert n >= 1
    assert client.post("/api/optimization/analyze").json()["total"] == n
    # findings с фильтрами
    r = client.get("/api/optimization/findings")
    assert r.status_code == 200
    fid = r.json()[0]["id"]
    assert client.get("/api/optimization/findings?kind=bogus"
                      ).status_code == 400
    assert client.get("/api/optimization/findings?status=bogus"
                      ).status_code == 400
    # decision: валидация, 404, успех
    assert client.post("/api/optimization/findings/%s/decision" % fid,
                       json=dict(decision="destroy")).status_code == 400
    assert client.post("/api/optimization/findings/wf-unknown/decision",
                       json=dict(decision="dismiss")).status_code == 404
    r = client.post("/api/optimization/findings/%s/decision" % fid,
                    json=dict(decision="dismiss", reason="не сейчас",
                              revisit_if="2027-01-01T00:00:00", by="owner"))
    assert r.status_code == 200
    assert r.json()["status"] == "dismissed"
    # suppressed в analyze не пересоздаёт
    assert client.post("/api/optimization/analyze").json()["suppressed"] >= 1
    # preview: dry run, файлы не меняются
    before = (config.TASKS / "api-1.md").read_text(encoding="utf-8")
    r = client.post("/api/optimization/findings/wf-unknown/preview")
    assert r.status_code == 404
    fid2 = [x for x in optimization.load_findings()
            if x["kind"] == "stale-task"][0]["id"]
    r = client.post("/api/optimization/findings/%s/preview" % fid2)
    assert r.status_code == 200
    assert r.json()["executable"] is False
    assert (config.TASKS / "api-1.md").read_text(encoding="utf-8") == before


def test_live_queue_detects_new_and_resolved_without_full_scan(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = _write_task("a", text="Проверить планирование очереди уведомлений")
    _write_task("b", text="Проверить планирование очереди уведомлений")
    fresh = optimization.list_findings(kind="duplicate-task", status="proposed", live=True)
    assert len(fresh) == 1 and optimization.load_findings() == []
    assert optimization.preview(fresh[0]["id"])["executable"] is False
    optimization.decide(fresh[0]["id"], "dismiss")
    assert not optimization.list_findings(kind="duplicate-task", status="proposed", live=True)
    optimization.analyze()
    a.write_text(a.read_text().replace("status: open", "status: done"))
    live = optimization.list_findings(status="proposed", live=True)
    assert not any("a" in f["object_refs"] for f in live)


def test_one_failure_is_not_a_repeated_failure():
    assert optimization._find_repeated_failures([
        dict(id="a", status="open", attempts=1, agent_fail_at={"codex": "2026-01-01"})]) == []
