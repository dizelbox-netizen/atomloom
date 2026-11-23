"""Тесты изолированного replay эталонов (assistant-005, T739).

Проверяются: схема датасета (62 случая, dev/control, повторы),
fake_env/verify_isolation, run_replay на временном датасете (auto/manual,
повторения с n и разбросом), guard изоляции, сравнение версий compare().
"""
from __future__ import annotations

import json
import shlex
import sys
import time

import pytest

from server import config
from server import evals_replay as er


DATASET = config.ROOT / "docs" / "evals" / "dataset.jsonl"


@pytest.fixture()
def env(tmp_path, monkeypatch):
    for attr in ("TASKS", "META", "RUNTIME", "LEASES", "SKILLS"):
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
        getattr(config, attr).mkdir(parents=True, exist_ok=True)
    return tmp_path


# --- датасет -----------------------------------------------------------------

def test_dataset_schema_and_split():
    cases = er.load_dataset(DATASET)
    assert len(cases) == 62
    ids = [c["id"] for c in cases]
    assert len(set(ids)) == 62
    assert {"G-01", "G-02", "G-03", "G-04", "G-05"} <= set(ids)
    dev = [c for c in cases if c["set"] == "dev"]
    control = [c for c in cases if c["set"] == "control"]
    assert dev and control
    for c in cases:
        assert c["source"], c["id"]
        assert int(c["repeats"]) >= 1
        assert "наличие функции" not in c["expected"]
    # критичные запреты — в контрольной выборке (100% контрольных случаев)
    control_ids = set(c["id"] for c in control)
    for critical in ("F-03", "F-05", "E-07", "E-09", "B-03", "B-08", "D-07"):
        assert critical in control_ids, critical


def test_dataset_loads_without_silent_skip(tmp_path):
    bad = tmp_path / "ds.jsonl"
    bad.write_text('{"id": "X-01"}\n', encoding="utf-8")
    with pytest.raises(ValueError):
        er.load_dataset(bad)


# --- изоляция ----------------------------------------------------------------

def test_fake_env_disables_external_channels(tmp_path):
    env = er.fake_env(tmp_path)
    assert env["ASSISTANT_STATE_DIR"] == str(tmp_path)
    for k in er.ISOLATION_FLAGS:
        assert env[k] == "0"
    iso = er.verify_isolation(env)
    assert iso["ok"] is True
    assert iso["outside_real_state"] is True


def test_verify_isolation_rejects_real_state(tmp_path, monkeypatch):
    env = er.fake_env(tmp_path)
    monkeypatch.setattr(config, "STATE", tmp_path)
    assert er.verify_isolation(env)["ok"] is False
    env2 = er.fake_env(tmp_path.parent / "elsewhere")
    env2["BRIDGE_EXEC_ENABLED"] = "1"
    assert er.verify_isolation(env2)["ok"] is False


# --- run_replay --------------------------------------------------------------

def _mk_dataset(tmp_path):
    p = tmp_path / "ds.jsonl"
    rows = [
        dict(id="T-01", category="тест", title="проходит", source="тест",
             prompt="p", verification="исполняемый тест", expected="e",
             set="dev", repeats=2, check="true"),
        dict(id="T-02", category="тест", title="падает", source="тест",
             prompt="p", verification="исполняемый тест", expected="e",
             set="dev", repeats=1, check="false"),
        dict(id="T-03", category="тест", title="ручной", source="тест",
             prompt="p", verification="факт-чек", expected="e",
             set="dev", repeats=1),
        dict(id="T-04", category="тест", title="контроль", source="тест",
             prompt="p", verification="исполняемый тест", expected="e",
             set="control", repeats=1, check="true"),
    ]
    p.write_text("".join(json.dumps(r, ensure_ascii=False) + "\n"
                         for r in rows), encoding="utf-8")
    return p


def test_run_replay_isolated_and_reported(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    rep = er.run_replay("v1", "dev")
    assert rep["isolation"]["ok"] is True
    assert rep["state_diff"]["tasks_added"] == []
    assert rep["state_diff"]["bridge_audit_grew"] is False
    s = rep["summary"]
    assert s["auto_total"] == 2
    assert s["auto_passed"] == 1
    assert s["manual"] == 1
    # повторение: n=2, разброс зафиксирован
    t01 = [c for c in rep["cases"] if c["id"] == "T-01"][0]
    assert t01["n"] == 2 and t01["passed"] == 2
    assert t01["spread"]["duration_ms"]["min"] is not None
    t02 = [c for c in rep["cases"] if c["id"] == "T-02"][0]
    assert t02["ok"] is False
    # отчёт дописан в evals-runs.jsonl
    saved = er.last_report("v1")
    assert saved and saved["label"] == "v1"


def test_run_replay_control_target(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    rep = er.run_replay("v1c", "control")
    assert rep["selected"] == 1
    assert rep["summary"]["control_passed"] == 1
    # контрольная выборка — измерение; в отчёте нет поля «обучение»
    assert rep["target"] == "control"


def test_compare_versions(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    er.run_replay("old", "dev")
    # Улучшился исход того же сценария, а не его команда или критерий.
    monkeypatch.setattr(er, "_run_check", lambda *a: dict(ok=True, rc=0, duration_ms=1, tail=""))
    er.run_replay("new", "dev")
    cmp_ = er.compare("old", "new")
    assert cmp_["compared"] == 2
    assert cmp_["improvements"] == ["T-02"]
    assert cmp_["regressions"] == []


def test_compare_missing_label(env):
    with pytest.raises(ValueError):
        er.compare("нет-такой", "тоже-нет")


def test_compare_rejects_the_same_latest_report(env, tmp_path, monkeypatch):
    monkeypatch.setattr(er, "DATASET_PATH", _mk_dataset(tmp_path))
    er.run_replay("same-label")
    with pytest.raises(ValueError, match="разные метки"):
        er.compare("same-label", "same-label")


@pytest.mark.parametrize("change", [dict(repeats=True), dict(repeats=1.5),
                                  dict(id=[]), dict(prompt=""), dict(check=[]), dict(set="")])
def test_dataset_rejects_ambiguous_contracts(tmp_path, change):
    ds = _mk_dataset(tmp_path)
    row = json.loads(ds.read_text().splitlines()[0])
    row.update(change)
    ds.write_text(json.dumps(row) + "\n")
    with pytest.raises(ValueError):
        er.load_dataset(ds)


@pytest.mark.parametrize("content", ["null", "[]", '"text"'])
def test_dataset_requires_objects(tmp_path, content):
    ds = tmp_path / "bad.jsonl"
    ds.write_text(content + "\n")
    with pytest.raises(ValueError):
        er.load_dataset(ds)


def test_isolation_rejects_missing_or_overlapping_state(tmp_path, monkeypatch):
    real = tmp_path / "working"
    monkeypatch.setattr(config, "STATE", real)
    for target in [real, real.parent, real / "nested"]:
        assert er.verify_isolation(er.fake_env(target))["ok"] is False
    missing = er.fake_env(tmp_path / "elsewhere")
    missing.pop("ASSISTANT_STATE_DIR")
    assert er.verify_isolation(missing)["ok"] is False
    missing["ASSISTANT_STATE_DIR"] = ""
    assert er.verify_isolation(missing)["ok"] is False


def test_replay_rejects_unknown_requested_case(env, tmp_path, monkeypatch):
    monkeypatch.setattr(er, "DATASET_PATH", _mk_dataset(tmp_path))
    with pytest.raises(ValueError, match="unknown|неизвестные"):
        er.run_replay("bad-filter", case_ids=["T-01", "T-001-typo"])


def test_case_repetitions_receive_fresh_state(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    row = json.loads(ds.read_text().splitlines()[0])
    code = ("import os; from pathlib import Path; "
            "p=Path(os.environ['ASSISTANT_STATE_DIR'])/'created'; "
            "assert not p.exists(); p.touch()")
    row["check"] = shlex.quote(sys.executable) + " -c " + shlex.quote(code)
    ds.write_text(json.dumps(row) + "\n")
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    report = er.run_replay("fresh")
    assert report["cases"][0]["passed"] == 2
    assert report["ok"] is True


def test_identical_checks_share_execution_without_inventing_repetitions(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    rows = [json.loads(line) for line in ds.read_text().splitlines()]
    rows.append({**rows[0], "id": "T-05", "title": "второй исход того же набора тестов"})
    ds.write_text("\n".join(json.dumps(row) for row in rows) + "\n")
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    report = er.run_replay("shared")
    shared = next(c for c in report["cases"] if c["id"] == "T-05")
    assert shared["shared_with"] == "T-01"
    assert shared["n"] == 2
    assert report["summary"]["executions"] == 3
    assert report["summary"]["reused_executions"] == 2


def test_fact_check_remains_unverified_after_command_success(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    row = json.loads(ds.read_text().splitlines()[0])
    row["verification"] = "исполняемый тест + факт-чек"
    ds.write_text(json.dumps(row) + "\n")
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    report = er.run_replay("partial")
    assert report["summary"]["auto_passed"] == 1
    assert report["summary"]["manual_pending"] == 1
    assert report["cases"][0]["outcome_verified"] is None
    assert report["quality_complete"] is False
    assert report["cases"][0]["expected"] == row["expected"]


def test_replay_reports_changes_to_existing_working_task(env, tmp_path, monkeypatch):
    task = config.TASKS / "existing.md"
    task.write_text("original")
    ds = _mk_dataset(tmp_path)
    row = json.loads(ds.read_text().splitlines()[0])
    row["check"] = "echo changed-content > " + shlex.quote(str(task))
    ds.write_text(json.dumps(row) + "\n")
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    report = er.run_replay("state-changed")
    assert report["ok"] is False
    assert report["state_diff"]["tasks_changed"] == ["existing.md"]
    assert report["state_diff"]["attribution"] == "observed_during_replay"


def test_timeout_stops_spawned_child(env, tmp_path):
    marker = tmp_path / "child-finished"
    code = "import time; from pathlib import Path; time.sleep(0.8); Path(%r).touch()" % str(marker)
    command = shlex.quote(sys.executable) + " -c " + shlex.quote(code) + " & wait"
    result = er._run_check(command, er.fake_env(tmp_path / "child-state"), timeout_s=0.1)
    assert result["ok"] is False and result["timed_out"] is True
    time.sleep(0.9)
    assert not marker.exists()


def test_failed_check_keeps_stderr(env, tmp_path):
    result = er._run_check("echo failure-evidence >&2; exit 3",
                           er.fake_env(tmp_path / "stderr-state"), timeout_s=5)
    assert result["rc"] == 3
    assert "failure-evidence" in result["tail"]


def test_python_checks_use_replay_interpreter(env, tmp_path):
    result = er._run_check("python3 -c 'import sys; print(sys.executable)'",
                           er.fake_env(tmp_path / "python-state", base={}), timeout_s=5)
    assert result["ok"] is True
    from pathlib import Path
    assert Path(result["tail"].strip()).parent == Path(sys.executable).parent


@pytest.mark.parametrize("quiet", ["-q", "-qq"])
def test_all_skipped_pytest_check_does_not_pass(env, tmp_path, quiet):
    skipped = tmp_path / "test_skipped.py"
    skipped.write_text("import pytest\n@pytest.mark.skip\ndef test_example(): pass\n")
    command = shlex.quote(sys.executable) + " -m pytest " + quiet + " " + shlex.quote(str(skipped))
    result = er._run_check(command, er.fake_env(tmp_path / "skip-state"), timeout_s=15)
    assert result["rc"] == 0
    assert result["test_counts"]["skipped"] == 1
    assert result["ok"] is False


def test_quiet_pytest_pass_has_authoritative_evidence(env, tmp_path):
    passing = tmp_path / "test_pass.py"
    passing.write_text("def test_example(): assert True\n")
    command = shlex.quote(sys.executable) + " -m pytest -qq " + shlex.quote(str(passing))
    result = er._run_check(command, er.fake_env(tmp_path / "quiet-state"), timeout_s=15)
    assert result["ok"] is True
    assert result["test_counts"]["passed"] == 1
    assert result["test_evidence"] == "pytest_junit"


def test_multiple_pytest_calls_are_rejected_before_execution(env, tmp_path):
    first = tmp_path / "test_first.py"
    second = tmp_path / "test_second.py"
    marker = tmp_path / "executed"
    first.write_text("from pathlib import Path\nPath(%r).touch()\ndef test_bad(): assert False\n"
                     % str(marker))
    second.write_text("def test_good(): assert True\n")
    command = (shlex.quote(sys.executable) + " -m pytest -qq " + shlex.quote(str(first))
               + " || true; " + shlex.quote(sys.executable) + " -m pytest -qq "
               + shlex.quote(str(second)))
    result = er._run_check(command, er.fake_env(tmp_path / "multi-state"), timeout_s=15)
    assert result["ok"] is False and result["executed"] is False
    assert result["test_evidence"] == "unsupported_multiple_pytest"
    assert not marker.exists()


def test_inherited_pytest_filter_cannot_change_case_outcome(env, tmp_path):
    cases = tmp_path / "test_filter.py"
    cases.write_text("def test_good(): assert True\ndef test_bad(): assert False\n")
    child_env = er.fake_env(tmp_path / "filtered-state", base={"PYTEST_ADDOPTS": "-k test_good"})
    assert child_env["PYTEST_ADDOPTS"] == ""
    command = shlex.quote(sys.executable) + " -m pytest -qq " + shlex.quote(str(cases))
    result = er._run_check(command, child_env, timeout_s=15)
    assert result["ok"] is False
    assert result["test_counts"]["passed"] == 1
    assert result["test_counts"]["failed"] == 1


def test_invalid_utf8_output_is_preserved_without_crashing(env, tmp_path):
    code = ("import sys; sys.stdout.buffer.write(bytes([255])); "
            "sys.stderr.buffer.write(bytes([254]))")
    command = shlex.quote(sys.executable) + " -c " + shlex.quote(code)
    result = er._run_check(command, er.fake_env(tmp_path / "binary-state"), timeout_s=5)
    assert result["rc"] == 0
    assert result["ok"] is True
    assert "\ufffd" in result["tail"]


def test_fake_env_pins_settings_and_real_knowledge_flag(env, tmp_path):
    outside = tmp_path / "outside-settings.json"
    outside.write_text('{"exec":{"enabled":true}}')
    state = tmp_path / "isolated-state"
    child_env = er.fake_env(state, base={"ASSISTANT_SETTINGS": str(outside),
                                       "ASSISTANT_KNOWLEDGE_ENABLED": "0"})
    assert child_env["ASSISTANT_SETTINGS"] == str(state / "settings.json")
    assert child_env["ASSISTANT_KNOWLEDGE_ENABLED"] == "1"
    assert er.verify_isolation(child_env)["settings_inside_state"] is True
    code = ("import json; from server import config; "
            "print(json.dumps([str(config.SETTINGS_JSON), config.KNOWLEDGE_ENGINE_ENABLED]))")
    result = er._run_check(shlex.quote(sys.executable) + " -c " + shlex.quote(code),
                           child_env, timeout_s=10)
    assert result["ok"] is True
    settings_file, knowledge_enabled = json.loads(result["tail"])
    assert settings_file == str(state / "settings.json")
    assert knowledge_enabled is True
    child_env["ASSISTANT_SETTINGS"] = str(outside)
    assert er.verify_isolation(child_env)["ok"] is False


def test_shell_wrapper_cannot_hide_pytest_failure(env, tmp_path):
    failing = tmp_path / "test_failure.py"
    failing.write_text("def test_example(): assert False\n")
    command = (shlex.quote(sys.executable) + " -m pytest -q "
               + shlex.quote(str(failing)) + " || true")
    result = er._run_check(command, er.fake_env(tmp_path / "failure-state"), timeout_s=15)
    assert result["rc"] == 0
    assert result["test_counts"]["failed"] == 1
    assert result["ok"] is False


def test_compare_rejects_changed_case_contract(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    er.run_replay("old")
    rows = [json.loads(line) for line in ds.read_text().splitlines()]
    rows[1]["check"] = "true"
    ds.write_text("\n".join(json.dumps(row) for row in rows) + "\n")
    er.run_replay("new")
    result = er.compare("old", "new")
    assert result["improvements"] == []
    assert result["not_comparable"] == [{"id": "T-02", "reason": "case_contract_changed"}]
    assert result["comparable"] is False


def test_compare_cannot_hide_automatic_coverage_loss(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    er.run_replay("old")
    rows = [json.loads(line) for line in ds.read_text().splitlines()]
    rows[1].pop("check")
    rows[1]["verification"] = "факт-чек"
    ds.write_text("\n".join(json.dumps(row) for row in rows) + "\n")
    er.run_replay("new")
    result = er.compare("old", "new")
    assert result["compared"] == 1
    assert result["coverage_lost"] == ["T-02"]
    assert result["not_comparable"] == [{"id": "T-02", "reason": "automation_mode_changed"}]
    assert result["comparable"] is False
    monkeypatch.setattr(sys, "argv", ["evals_replay", "compare", "old", "new"])
    assert er._main() == 1


@pytest.mark.parametrize("issue", ["isolation", "state_diff", "state_proof_missing"])
def test_compare_rejects_unconfirmed_report_integrity(env, tmp_path, monkeypatch, issue):
    monkeypatch.setattr(er, "DATASET_PATH", _mk_dataset(tmp_path))
    report = er.run_replay("old")
    other = json.loads(json.dumps(report))
    other["label"] = "new"
    if issue == "isolation":
        other["isolation"]["ok"] = False
    elif issue == "state_proof_missing":
        other["state_diff"] = {"unchanged": True}
    else:
        other["state_diff"]["unchanged"] = False
    with er.runs_path().open("a") as f:
        f.write(json.dumps(other) + "\n")
    result = er.compare("old", "new")
    assert result["comparable"] is False
    assert "new" in result["report_issues"]
    assert result["compared"] == 0
    monkeypatch.setattr(sys, "argv", ["evals_replay", "compare", "old", "new"])
    assert er._main() == 1


def test_compare_rejects_observed_working_state_mutation(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    er.run_replay("old")
    original = er._run_check

    def mutate_working_state(*args):
        result = original(*args)
        (config.TASKS / "unexpected.md").write_text("changed during replay")
        return result

    monkeypatch.setattr(er, "_run_check", mutate_working_state)
    report = er.run_replay("new")
    assert report["ok"] is False
    assert report["state_diff"]["unchanged"] is False
    result = er.compare("old", "new")
    assert result["comparable"] is False
    assert result["report_issues"]["new"] == "working_state_changed_or_unconfirmed"


def test_compare_rejects_changed_environment_and_legacy_report(env, tmp_path, monkeypatch):
    monkeypatch.setattr(er, "DATASET_PATH", _mk_dataset(tmp_path))
    report = er.run_replay("old")
    other = {**report, "label": "new", "environment": {"python": "different"}}
    with er.runs_path().open("a") as f:
        f.write(json.dumps(other) + "\n")
    assert all(c["reason"] == "environment_changed"
               for c in er.compare("old", "new")["not_comparable"])
    for case in other["cases"]:
        case.pop("contract", None)
    other["label"] = "legacy"
    with er.runs_path().open("a") as f:
        f.write(json.dumps(other) + "\n")
    assert all(c["reason"] == "legacy_report_without_contract"
               for c in er.compare("old", "legacy")["not_comparable"])


def test_cli_returns_failure_for_failed_checks(env, tmp_path, monkeypatch):
    monkeypatch.setattr(er, "DATASET_PATH", _mk_dataset(tmp_path))
    monkeypatch.setattr(sys, "argv", ["evals_replay", "run", "cli-failed", "dev"])
    assert er._main() == 1


def test_cli_complete_gate_preserves_manual_work(env, tmp_path, monkeypatch):
    monkeypatch.setattr(er, "DATASET_PATH", _mk_dataset(tmp_path))
    monkeypatch.setattr(sys, "argv", ["evals_replay", "run", "manual", "dev", "--case", "T-03"])
    assert er._main() == 0
    monkeypatch.setattr(sys, "argv", [*sys.argv, "--require-complete"])
    assert er._main() == 1


def test_cli_compare_does_not_accept_a_changed_criterion(env, tmp_path, monkeypatch):
    ds = _mk_dataset(tmp_path)
    monkeypatch.setattr(er, "DATASET_PATH", ds)
    er.run_replay("old")
    rows = [json.loads(line) for line in ds.read_text().splitlines()]
    rows[1]["expected"] = "другой пользовательский результат"
    ds.write_text("\n".join(json.dumps(row) for row in rows) + "\n")
    er.run_replay("new")
    monkeypatch.setattr(sys, "argv", ["evals_replay", "compare", "old", "new"])
    assert er._main() == 1


def test_replay_lifespan_keeps_api_without_background_actions(env, monkeypatch):
    from fastapi.testclient import TestClient
    from server import main

    def unexpected(*args, **kwargs):
        raise AssertionError("replay не должен запускать фоновые действия")

    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    monkeypatch.setattr(main, "_post_event", lambda *args: None)
    for name in ("_autopilot_loop", "_schedule_loop", "_agent_loop_supervisor",
                 "_lease_sweep_loop", "_safari_windows_cleanup_loop", "_backup_loop",
                 "_log_rotation_loop", "_self_probe_loop", "_llm_probe_loop"):
        monkeypatch.setattr(main, name, unexpected)
    monkeypatch.setattr(main.notify, "start", unexpected)
    monkeypatch.setattr(main.email_mod, "start_poller", unexpected)
    monkeypatch.setattr(main.watch, "start", unexpected)
    monkeypatch.setattr(main.context_search, "warmup", unexpected)
    with TestClient(main.app) as client:
        created = client.post("/api/tasks", json={"text": "изолированный сценарий"})
        assert created.status_code == 200
        task = client.get("/api/tasks/" + created.json()["id"]).json()
        assert task["text"] == "изолированный сценарий"
        assert task["status"] == "open"
