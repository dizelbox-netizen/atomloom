"""Воспроизводитель ошибок — фича 27/30, T1517.

Обязательные тесты промпта (раздел 7): тест падает до фикса и проходит
после (verified), тест проходит до фикса (inconclusive), попытка
запустить production-тест блокируется, flaky failure не объявляется
исправленным, рабочая директория другого агента не изменяется. Плюс
сквозной сценарий через API на искусственном баге с известным симптомом.
"""
import json
import os
import subprocess

import pytest
from fastapi.testclient import TestClient

from server import bug_reproducer, config, main, store

CALC_BUGGY = "def add(a, b):\n    return a - b\n"

REPRO_TEST = '''"""Воспроизводитель: тест-артефакт кейса (создан автоматически)."""
from calc import add


def test_addition():
    """Искусственный баг с известным симптомом: add(2, 3) == 5."""
    assert add(2, 3) == 5
'''

REGRESSION_TEST = '''"""Регрессионная выборка кейса (проверяется вместе с фиксом)."""
from calc import add


def test_add_negative():
    assert add(-1, -2) == -3


def test_add_zero():
    assert add(0, 0) == 0
'''

FIX_DIFF = """diff --git a/calc.py b/calc.py
--- a/calc.py
+++ b/calc.py
@@ -1,2 +1,2 @@
 def add(a, b):
-    return a - b
+    return a + b
"""


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)


@pytest.fixture()
def repo(tmp_path):
    """Изолированный git-репозиторий с искусственным багом в calc.py."""
    root = tmp_path / "repo"
    root.mkdir()
    env = dict(os.environ, GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@t",
               GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@t")
    root.joinpath("calc.py").write_text(CALC_BUGGY, encoding="utf-8")
    root.joinpath("test_reg.py").write_text(REGRESSION_TEST, encoding="utf-8")
    def git(*args):
        subprocess.run(["git", *args], cwd=str(root), env=env, check=True,
                       capture_output=True, text=True)
    git("init", "-q")
    git("add", ".")
    git("commit", "-qm", "buggy calc")
    return root


def _case(prep, repo, **kw):
    t = store.create_task(text="кейс воспроизводителя")
    kw.setdefault("regression_glob", "test_reg.py")
    case = bug_reproducer.create_case(
        task_id=t["id"], title="add возвращает разность",
        observed_behavior="add(2, 3) == -1",
        expected_behavior="add(2, 3) == 5",
        test=REPRO_TEST, actor="owner", repo=str(repo), **kw)
    return t, case


# --- E2E на искусственном баге: падает до фикса, проходит после ----------------

def test_reproduce_and_verify_fix(prep, repo):
    """Сквозной сценарий: reproduced до фикса, verified после патча."""
    _t, case = _case(prep, repo)
    run = bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    assert run["status"] == "reproduced"
    assert run["signature"], "сигнатура падения не зафиксирована"
    assert "test_addition" in run["signature"]
    verdict = bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                                        repo=str(repo))
    assert verdict["before_status"] == "reproduced"
    assert verdict["after_status"] == "passed"
    assert verdict["regression_status"] == "passed"
    assert verdict["verified"] is True
    st = bug_reproducer.case_state(case["case_id"])
    assert st["verifications"] and st["verifications"][0]["verified"] is True


def test_verify_fix_idempotent_by_diff_ref(prep, repo):
    _t, case = _case(prep, repo)
    bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    v1 = bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                                   repo=str(repo))
    v2 = bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                                   repo=str(repo))
    assert v1["diff_ref"] == v2["diff_ref"]
    assert v2["at"] == v1["at"]  # повтор с тем же диффом не исполняется заново


# --- Тест проходит до фикса — inconclusive, верификация отклоняется ------------

def test_passing_before_fix_is_inconclusive(prep, repo):
    """Тест, который и так проходит на баговой версии, не доказывает ничего:
    inconclusive, verify-fix отклоняется (repro_unconfirmed)."""
    bad_test = REPRO_TEST.replace("add(2, 3) == 5", "add(2, 3) == -1")
    t = store.create_task(text="кейс inconclusive")
    case = bug_reproducer.create_case(
        task_id=t["id"], title="не падает до фикса",
        observed_behavior="тест проходит", expected_behavior="тест падает",
        test=bad_test, actor="owner", repo=str(repo))
    run = bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    assert run["status"] == "inconclusive"
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                                  repo=str(repo))
    assert ei.value.code == "repro_unconfirmed"


# --- flaky failure не объявляется исправленным ----------------------------------

def test_flaky_repro_blocks_verification(prep, repo, monkeypatch):
    """Прогон до фикса дал и падение, и проход (flaky): кейс не считается
    воспроизведённым, верификация фикса отклоняется."""
    _t, case = _case(prep, repo)
    calls = {"n": 0}
    real = bug_reproducer._run_pytest

    def flaky_run(worktree, test_name, timeout):
        calls["n"] += 1
        if calls["n"] == 2:  # второй повтор «внезапно» прошёл
            return {"status": "passed", "output": "ok",
                    "signature": ""}
        return real(worktree, test_name, timeout)

    monkeypatch.setattr(bug_reproducer, "_run_pytest", flaky_run)
    run = bug_reproducer.run_repro(case["case_id"], attempts=2, repo=str(repo))
    assert run["status"] == "inconclusive"
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                                  repo=str(repo))
    assert ei.value.code == "repro_unconfirmed"


# --- Попытка запустить production-тест блокируется -------------------------------

def test_production_environment_denied(prep, repo):
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        _case(prep, repo, environment="production")
    assert ei.value.code == "production_denied"
    t = store.create_task(text="кейс production")
    case = bug_reproducer.create_case(
        task_id=t["id"], title="окружение подменено после создания",
        observed_behavior="x", expected_behavior="y", test=REPRO_TEST,
        environment="isolated", actor="owner", repo=str(repo))
    rows = bug_reproducer._read_events()
    for row in rows:
        if row.get("case_id") == case["case_id"] and \
                row.get("event") == "case_created":
            row["repro_environment"] = "production"
    with open(bug_reproducer._events_path(), "w", encoding="utf-8") as f:
        for row in rows:
            f.write(json.dumps(row, ensure_ascii=False) + "\n")
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    assert ei.value.code == "production_denied"
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                                  repo=str(repo))
    assert ei.value.code == "production_denied"


# --- Рабочая директория другого агента не изменяется ------------------------------

def test_owner_workdir_untouched_and_worktree_cleaned(prep, repo):
    sentinel = repo / "uncommitted.txt"
    sentinel.write_text("чужие правки", encoding="utf-8")
    _t, case = _case(prep, repo)
    bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                              repo=str(repo))
    assert sentinel.read_text(encoding="utf-8") == "чужие правки"
    assert (repo / "calc.py").read_text(encoding="utf-8") == CALC_BUGGY
    wt = subprocess.run(["git", "worktree", "list", "--porcelain"],
                        cwd=str(repo), capture_output=True, text=True)
    assert wt.stdout.count("worktree") == 1, "остался чужой worktree"


# --- Негативные сценарии: гигиена теста/патча, лимиты, флаг -----------------------

def test_test_code_hygiene(prep, repo):
    t = store.create_task(text="гигиена теста")
    for bad_code, label in (
            (REPRO_TEST.replace("== 5", '== 5  # ghp_' + "a" * 25), "секрет"),
            ("def broken(:\n", "синтаксис")):
        with pytest.raises(bug_reproducer.BugReproducerError) as ei:
            bug_reproducer.create_case(
                task_id=t["id"], title="плохой тест", observed_behavior="x",
                expected_behavior="y", test=bad_code, actor="owner",
                repo=str(repo))
        assert ei.value.code == "bad_test", label


def test_patch_safety(prep, repo):
    _t, case = _case(prep, repo)
    bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    for bad_diff in ("", "diff --git a/../x.py b/../x.py\n",
                     "diff --git a/state/meta/x b/state/meta/x\n"):
        with pytest.raises(bug_reproducer.BugReproducerError) as ei:
            bug_reproducer.run_verify(case["case_id"], fix_diff=bad_diff,
                                      repo=str(repo))
        assert ei.value.code == "bad_diff", bad_diff


def test_disabled_flag_blocks_writes(prep, repo, monkeypatch):
    monkeypatch.setattr(bug_reproducer, "enabled", lambda: False)
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        _case(prep, repo)
    assert ei.value.code == "disabled"


def test_unknown_case_and_task(prep, repo):
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        bug_reproducer.run_repro("bug-nope", repo=str(repo))
    assert ei.value.code == "case_not_found"
    with pytest.raises(bug_reproducer.BugReproducerError) as ei:
        bug_reproducer.create_case(task_id="2026-11-30-T999",
                                   title="x", observed_behavior="x",
                                   expected_behavior="y", test=REPRO_TEST,
                                   actor="owner", repo=str(repo))
    assert ei.value.code == "unknown_task"


# --- Сквозной сценарий через API ----------------------------------------------------

@pytest.fixture()
def client(prep):
    return TestClient(main.app)


def test_end_to_end_via_api(client, repo, monkeypatch, tmp_path):
    """Инцидент → кейс → воспроизведение → проверка фикса, всё через API."""
    monkeypatch.setattr(config, "ROOT", repo)
    t = store.create_task(text="инцидент: add ломает сумму")
    r = client.post("/api/bugs", json={
        "task_id": t["id"], "title": "add возвращает разность",
        "observed_behavior": "add(2, 3) == -1",
        "expected_behavior": "add(2, 3) == 5",
        "test": REPRO_TEST, "regression_glob": "test_reg.py",
        "environment": "isolated"})
    assert r.status_code == 200, r.text
    case = r.json()
    assert case["case_id"].startswith("bug-")
    assert case["base_ref"]
    # воспроизведение (одна попытка — по умолчанию их две, flaky-детект)
    rr = client.post("/api/bugs/reproduce",
                     json={"case_id": case["case_id"], "attempts": 1})
    assert rr.status_code == 200, rr.text
    assert rr.json()["status"] == "reproduced"
    # состояние кейса
    st = client.get(f"/api/bugs/{case['case_id']}/repro").json()
    assert len(st["runs"]) == 1 and st["runs"][0]["status"] == "reproduced"
    rep = client.get(f"/api/bugs/{case['case_id']}/repro").json()
    assert rep["case_id"] == case["case_id"]
    # проверка фикса
    vf = client.post(f"/api/bugs/{case['case_id']}/verify-fix",
                     json={"fix_diff": FIX_DIFF})
    assert vf.status_code == 200, vf.text
    assert vf.json()["verified"] is True
    # глобальный список
    lst = client.get("/api/bug-reproducer").json()
    assert any(c["case_id"] == case["case_id"] for c in lst["cases"])
    # неизвестный кейс — 404
    assert client.get("/api/bugs/bug-nope/repro").status_code == 404
    assert client.post("/api/bugs/reproduce",
                       json={"case_id": "bug-nope"}).status_code == 404


def test_unattributed_cannot_create_via_api(client, repo, monkeypatch):
    monkeypatch.setattr(config, "ROOT", repo)
    t = store.create_task(text="инцидент: только владелец/аренда")
    r = client.post("/api/bugs", json={
        "task_id": t["id"], "title": "x", "observed_behavior": "x",
        "expected_behavior": "y", "test": REPRO_TEST},
        headers={"X-Assistant-Agent": "opencode"})  # заголовок без аренды
    assert r.status_code == 403


def test_report_summary(prep, repo):
    _t, case = _case(prep, repo)
    bug_reproducer.run_repro(case["case_id"], repo=str(repo))
    bug_reproducer.run_verify(case["case_id"], fix_diff=FIX_DIFF,
                              repo=str(repo))
    rep = bug_reproducer.report(case["task_id"])
    assert rep["summary"] == {"cases": 1, "reproduced": 1, "not_reproduced": 0,
                              "verified": 1, "inconclusive": 0}
    assert rep["cases"][0]["case_id"] == case["case_id"]


# --- Security hardening S3 (аудит T2212): минимальное окружение и denylist ----

ENV_PROBE_TEST = """import os


def test_no_secrets_in_env():
    assert "ASSISTANT_DB_PROBE" not in os.environ
    import subprocess
    import sys
    out = subprocess.run(
        [sys.executable, "-c",
         "import os; print(os.environ.get('ASSISTANT_DB_PROBE', 'CLEAN'))"],
        capture_output=True, text=True)
    assert "CLEAN" in out.stdout and "sekret" not in out.stdout
"""


def test_run_pytest_env_has_no_secrets(tmp_path, monkeypatch):
    """Прогон не наследует os.environ: ни сам pytest-процесс, ни его
    subprocess-дети не видят подложенный секрет; секрет не попадает в вывод."""
    monkeypatch.setenv("ASSISTANT_DB_PROBE", "sekret-no-1")
    (tmp_path / "test_env_probe.py").write_text(ENV_PROBE_TEST, encoding="utf-8")
    res = bug_reproducer._run_pytest(tmp_path, "test_env_probe.py", 120)
    assert res["status"] == "passed", res["output"]
    assert "sekret-no-1" not in res["output"]


def test_test_code_hygiene_blocks_subprocess(prep, repo):
    """Denylist гигиены закрывает subprocess и обходные пути к секретам."""
    t = store.create_task(text="гигиена subprocess")
    for bad_code in (
            "import subprocess\n\nsubprocess.run(['ls'])\n",
            "import os\n\nx = os.environ['HOME']\n",
            "import os\n\nx = os.getenv('TOKEN')\n",
            "import os\n\nos.popen('ls')\n",
            "__import__('os').system('ls')\n"):
        with pytest.raises(bug_reproducer.BugReproducerError) as ei:
            bug_reproducer.create_case(
                task_id=t["id"], title="опасный тест", observed_behavior="x",
                expected_behavior="y", test=bad_code, actor="owner",
                repo=str(repo))
        assert ei.value.code == "bad_test"
