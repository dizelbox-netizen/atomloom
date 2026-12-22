"""CLI startup must preserve resume constraints and stop on untrusted state."""
import copy
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import time

import pytest


ROOT = Path(__file__).resolve().parents[1]
HELPER = ROOT / "scripts" / "resume_context.py"
LOCK_HELPER = ROOT / "scripts" / "agent-loop-lock.py"
compact_resume = runpy.run_path(str(HELPER))["compact_resume"]


@pytest.mark.parametrize(
    "agent, checkout, shared_root",
    [
        ("codex", "oms/go/soft/assistant", "oms/go"),
        ("codex", "standalone/assistant", None),
        ("claude", "oms/go/soft/assistant", None),
    ],
)
def test_loop_cli_workspace(tmp_path, agent, checkout, shared_root):
    checkout_root = tmp_path / "with spaces" / checkout
    script = checkout_root / "scripts" / "agent-loop.sh"
    script.parent.mkdir(parents=True)
    source = (ROOT / "scripts" / "agent-loop.sh").read_text()
    setup, _ = source.split("\nlog() {", 1)
    script.write_text(setup + '\nprintf "%s\\0" "${CLI[@]}"\n')

    result = subprocess.run(
        ["bash", str(script), agent], text=True, capture_output=True, check=True, timeout=8
    )
    args = result.stdout.rstrip("\0").split("\0")

    if shared_root:
        assert args[-2:] == [
            "--add-dir", str((tmp_path / "with spaces" / shared_root).resolve())
        ]
    else:
        assert "--add-dir" not in args


def test_duplicate_loop_start_does_not_stop_current_owner(tmp_path):
    loop = tmp_path / "agent-loop.sh"
    lock = tmp_path / "codex.lock"
    stop = tmp_path / "stop"
    loop.write_text(
        'set -eu\n"$2" "$3" claim "$4" "$$" "$1" || exit $?\n'
        'while [ ! -f "$5" ]; do sleep 0.05; done\n'
        '"$2" "$3" release "$4" "$$" "$1"\n',
        encoding="utf-8",
    )
    command = ["bash", str(loop), "codex", sys.executable, str(LOCK_HELPER), str(lock), str(stop)]
    runners = [subprocess.Popen(command) for _ in range(8)]
    try:
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline and sum(runner.poll() is None for runner in runners) != 1:
            time.sleep(0.02)
        [winner] = [runner for runner in runners if runner.poll() is None]
        assert (lock / "pid").read_text().strip() == str(winner.pid)
        assert all(runner.returncode == 1 for runner in runners if runner.pid != winner.pid)
        duplicate = subprocess.run(command, timeout=3)
        assert duplicate.returncode == 1
        assert winner.poll() is None
    finally:
        stop.touch()
        for runner in runners:
            runner.wait(timeout=5)


def context():
    return {"task_id": "T-QA", "run_id": "run-QA", "goal": "Подготовить текст",
            "constraints": ["Не публиковать", "Не пушить"],
            "next_step": "Сверить исход действия: письмо",
            "handoff": {"constraints": ["Не публиковать"], "done": ["Черновик"]},
            "owner_updates": [], "remaining_plan": ["Прочитать черновик"],
            "actions": {"pending": [], "verified": [], "retryable": [],
                        "pending_count": 0, "verified_count": 0, "retryable_count": 0,
                        "first_pending": None},
            "execution": {"source": "engine", "runs": [], "run_count": 0,
                          "totals": {}, "errors": [], "usage_known": False}}


def test_resume_keeps_all_constraints_first_pending_and_truncation_counts():
    data = context()
    data["constraints"] += ["Условие " + ("дословно " * 800)]
    actions = [dict(action="письмо-" + str(i), key=str(i), state="needs_verification",
                    response="proof" * 600) for i in range(30)]
    data["actions"].update(pending=actions[-20:], pending_count=30, first_pending=actions[0])
    data["owner_updates"] = [{"text": str(i), "kind": "clarify"} for i in range(8)]
    original = copy.deepcopy(data)
    result = compact_resume(data, "T-QA", "run-QA")
    assert result["constraints"] == data["constraints"]
    assert result["handoff"]["constraints"] == data["handoff"]["constraints"]
    assert result["next_step"] == data["next_step"]
    assert result["actions"]["first_pending"]["key"] == "0"
    assert result["actions"]["first_pending"]["response"]["omitted_chars"] == 1800
    assert result["omitted"]["pending_actions"] == 25
    assert result["omitted"]["owner_updates"] == 3
    assert data == original


def test_long_decision_keeps_its_identity_and_final_condition():
    data = context()
    text = "Собери отчёт. " + "Описание. " * 200 + "Не публикуй."
    data["owner_updates"] = [{"index": 7, "kind": "decision", "text": text}]
    row, = compact_resume(data, "T-QA", "run-QA")["owner_updates"]
    assert row["index"] == 7 and row["kind"] == "decision"
    assert row["text"].startswith("Собери отчёт.") and row["text"].endswith("Не публикуй.")
    assert row["omitted_chars"] == len(text) - 1200
    assert data["owner_updates"][0]["text"] == text


@pytest.mark.parametrize("damage", [
    lambda data: data.update(task_id="other"),
    lambda data: data.update(run_id="stale"),
    lambda data: data.pop("constraints"),
    lambda data: data.update(constraints="Не публиковать"),
    lambda data: data.update(actions={}),
    lambda data: data["actions"].update(pending_count=1),
    lambda data: data["execution"].update(errors=[{"error": "invalid_usage"}]),
    lambda data: data.update(execution={}),
])
def test_corrupt_or_stale_resume_cannot_be_used(damage):
    data = context()
    damage(data)
    with pytest.raises(ValueError):
        compact_resume(data, "T-QA", "run-QA")


def test_invalid_json_cli_does_not_emit_context():
    result = subprocess.run([sys.executable, str(HELPER), "--task-id", "T-QA",
                             "--run-id", "run-QA"], input="{unfinished",
                            capture_output=True, text=True, timeout=5)
    assert result.returncode != 0
    assert result.stdout == ""


def test_previous_api_is_accepted_only_when_first_pending_is_known():
    data = context()
    data["actions"].pop("retryable_count")
    data["actions"].pop("first_pending")
    pending = dict(action="письмо", key="old-api", state="needs_verification")
    data["actions"].update(pending=[pending], pending_count=1)
    result = compact_resume(data, "T-QA", "run-QA")
    assert result["actions"]["first_pending"] == pending
    data["actions"]["pending_count"] = 30
    with pytest.raises(ValueError):
        compact_resume(data, "T-QA", "run-QA")


def test_formatter_accepts_current_resume_api_contract(tmp_path, monkeypatch):
    from server import checkpoints, config, events, leases, store

    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = config.STATE / name.lower()
        path.mkdir(parents=True, exist_ok=True)
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")
    task = store.create_task(text="Проверить исход без повторной отправки")
    run_id = leases.claim(task["id"], "codex")["run_id"]
    checkpoints.record(task["id"], run_id, "письмо", phase="before", idempotency_key="qa")
    result = compact_resume(checkpoints.resume_context(task["id"]), task["id"], run_id)
    assert result["actions"]["first_pending"]["action"] == "письмо"
    assert result["actions"]["pending_count"] == 1


@pytest.mark.parametrize("http_rc,payload,valid", [
    (0, json.dumps(context()), True),
    (22, json.dumps(context()), False),
    (0, "{unfinished", False),
    (0, '{"detail":{"code":"checkpoint_state_corrupt"}}', False),
    (0, "", False),
])
def test_spawn_agent_fail_closed_without_changing_child_pid_flow(tmp_path, http_rc, payload, valid):
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    shutil.copy2(HELPER, scripts / HELPER.name)
    (scripts / "LOOP_PROMPT.md").write_text("ORDINARY_SOLVING {{TASK_ID}}")
    runtime = tmp_path / "state" / "runtime"
    runtime.mkdir(parents=True)
    (runtime.parent / "logs").mkdir()
    (runtime.parent / "logs/T-QA.log").touch()
    response = tmp_path / "response.json"
    response.write_text(payload)
    capture = tmp_path / "prompt.txt"
    source = (ROOT / "scripts" / "agent-loop.sh").read_text()
    function = "spawn_agent() {" + source.split("spawn_agent() {", 1)[1].split(
        "\n}\n\n# Путь задачи", 1)[0] + "\n}\n"
    harness = r'''
set -euo pipefail
TASK_ID=T-QA AGENT=codex AGENT_ID=codex RUN_ID=run-QA CAPS=bash,files
BASE=http://unused.invalid LEASE_S=1800 MAX_TASK_MIN=1 AGENT_LOOP_THOUGHTS=0
LOG=state/logs/loop.log PIDFILE=state/runtime/loop.pid
CLI=(/bin/sh -c 'printf "%s" "$1" > "$CAPTURED"' capture)
curl() { cat "$RESPONSE"; return "$HTTP_RC"; }
log() { printf '%s\n' "$*" >> "$LOG"; }
'''
    result = subprocess.run(["bash", "-c", harness + function + r'''
spawn_agent 'EXTRA_CONTINUE_NORMAL_WORK'
wait "$AG_PID"
printf '%s\n' "$AG_PID"
'''], cwd=tmp_path, env={**os.environ, "CAPTURED": str(capture), "RESPONSE": str(response),
                          "HTTP_RC": str(http_rc)}, text=True, capture_output=True, timeout=8)
    assert result.returncode == 0, result.stderr
    assert int(result.stdout.strip()) > 0
    prompt = capture.read_text()
    if valid:
        assert "ORDINARY_SOLVING" in prompt
        assert "EXTRA_CONTINUE_NORMAL_WORK" in prompt
        assert "Не публиковать" in prompt
    else:
        assert "ORDINARY_SOLVING" not in prompt
        assert "EXTRA_CONTINUE_NORMAL_WORK" not in prompt
        assert "только чтение" in prompt
        assert '"status":"blocked"' in prompt
        assert '"run_id":"run-QA"' in prompt
        assert "не меняй другую попытку" in prompt
