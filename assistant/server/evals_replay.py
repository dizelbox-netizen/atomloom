"""Изолированный replay эталонов (assistant-005, T739).

Регрессионный прогон эталонного набора (docs/evals/dataset.jsonl) БЕЗ
реальных задач и внешних действий:

- каждый dev-эталон с полем `check` (исполняемая команда) запускается
  в изолированной среде: отдельный ASSISTANT_STATE_DIR (временный каталог),
  отключённые bridge exec/mcp, оркестратор и фоновые движки, пустое
  состояние (нет settings.json — нет почтовых аккаунтов, внешние отправки
  невозможны);
- фиктивные внешние системы: проверки исполняют юнит-тесты на tmp-каталогах;
  реальные интеграционные прогоны — отдельное решение владельца с заданным
  бюджетом;
- guard изоляции: перед прогоном фиксируется отпечаток рабочего состояния
  (задачи, bridge-audit); дифф после прогона пишется в отчёт — env-флаги
  гарантируют запрет внешних действий кодом, а не договорённостью;
- отчёт (JSON) дописывается в state/meta/evals-runs.jsonl; compare()
  сопоставляет два прогона пофайлово — регрессии видны по сценарию.

Ограничение методики: replay проверяет автоматизируемую часть эталонов
(исполняемые тесты). Факт-чек и экспертная оценка в автоматический прогон
не попадают — в отчёте помечены manual. Недетерминированные сценарии
(repeats > 1) прогоняются повторно, в отчёте n и разброс; выбор варианта
по одному удачному прогону запрещён (assistant-005, шаг 5).
"""

from __future__ import annotations

import hashlib
import json
import os
import platform
import re
import shlex
import signal
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
from datetime import datetime, timezone
from pathlib import Path

from server import config

DATASET_PATH = config.ROOT / "docs" / "evals" / "dataset.jsonl"
REQUIRED_FIELDS = ("id", "category", "title", "source", "prompt",
                   "verification", "expected", "set", "repeats")
KNOWN_SETS = ("dev", "control")
DEFAULT_TIMEOUT_S = 600
# env-флаги, обязательные для изоляции (см. fake_env)
ISOLATION_FLAGS = ("BRIDGE_EXEC_ENABLED", "BRIDGE_MCP_ENABLED",
                   "ASSISTANT_EVALS_ENABLED")
DOMAIN_FLAGS = ("ASSISTANT_WORKFLOW_ENABLED", "ASSISTANT_IMPROVE_ENABLED",
                "ASSISTANT_REVIEW_ENABLED", "ASSISTANT_KNOWLEDGE_ENABLED",
                "ASSISTANT_QUALITY_ENABLED", "ASSISTANT_ORCHESTRATOR",
                "ASSISTANT_AGENT_AUTOSCALE")


def _now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def runs_path():
    return config.META / "evals-runs.jsonl"


def load_dataset(path: Path | None = None) -> list[dict]:
    """Загрузить и провалидировать датасет. Битая строка — ошибка:
    эталонный набор это контракт, тихий пропуск скрывает регресс."""
    p = Path(path or DATASET_PATH)
    if not p.exists():
        return []
    cases = []
    seen = set()
    for i, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
        line = line.strip()
        if not line:
            continue
        try:
            c = json.loads(line)
        except json.JSONDecodeError as e:
            raise ValueError("датасет, строка %d: не JSON (%s)" % (i, e)) from e
        if not isinstance(c, dict):
            raise ValueError("датасет, строка %d: ожидался объект" % i)
        for k in REQUIRED_FIELDS:
            if k not in c:
                raise ValueError("датасет, строка %d: нет поля %s" % (i, k))
            if k != "repeats" and (not isinstance(c[k], str) or not c[k].strip()):
                raise ValueError("датасет, строка %d: %s — непустая строка" % (i, k))
        if c["set"] not in KNOWN_SETS:
            raise ValueError("датасет, строка %d: set=%r (ожидалось dev|control)"
                             % (i, c["set"]))
        if type(c["repeats"]) is not int or c["repeats"] < 1:
            raise ValueError("датасет, строка %d: repeats — целое число >= 1" % i)
        if c.get("check") is not None and not isinstance(c["check"], str):
            raise ValueError("датасет, строка %d: check — строка" % i)
        if c["id"] in seen:
            raise ValueError("датасет, строка %d: дубли id %s" % (i, c["id"]))
        seen.add(c["id"])
        cases.append(c)
    return cases


def fake_env(state_dir: Path | str, base: dict | None = None) -> dict:
    """Env изолированного прогона: временный STATE_DIR и выключенные
    внешние/фоновые подсистемы. Запрет отправок и живых изменений
    обеспечивают env-флаги — код, а не промпт."""
    env = dict(base if base is not None else os.environ)
    env["ASSISTANT_STATE_DIR"] = str(state_dir)
    env["ASSISTANT_SETTINGS"] = str(Path(state_dir) / "settings.json")
    env["PYTEST_ADDOPTS"] = ""
    for flag in ISOLATION_FLAGS:
        env[flag] = "0"
    for flag in DOMAIN_FLAGS:
        env[flag] = "1"
    env["ASSISTANT_AGENT_LOOP_AGENTS"] = "opencode,claude,codex"
    env["ASSISTANT_AUTOPILOT_POLL_S"] = "0"
    env["ASSISTANT_SCHEDULER_POLL_S"] = "3600"
    env["ASSISTANT_AGENT_LOOP_SUPERVISE_S"] = "0"
    env["ASSISTANT_EVAL_REPLAY"] = "1"
    env["LLM_PROBE_INTERVAL_S"] = "0"
    env["PATH"] = str(Path(sys.executable).parent) + os.pathsep + env.get("PATH", "")
    return env


def verify_isolation(env: dict) -> dict:
    """Guard: среда прогона изолирована от рабочего состояния."""
    raw = str(env.get("ASSISTANT_STATE_DIR") or "").strip()
    state_dir = Path(raw).resolve() if raw else None
    real = config.STATE.resolve()
    outside = (state_dir is not None and state_dir != real
               and state_dir not in real.parents and real not in state_dir.parents)
    flags_off = (all(env.get(k) == "0" for k in ISOLATION_FLAGS)
                 and env.get("ASSISTANT_EVAL_REPLAY") == "1")
    settings_raw = str(env.get("ASSISTANT_SETTINGS") or "").strip()
    settings_file = (Path(settings_raw).resolve() if settings_raw
                     else state_dir / "settings.json" if state_dir else None)
    settings_inside = (state_dir is not None and settings_file is not None
                       and settings_file != state_dir
                       and state_dir in settings_file.parents)
    return dict(ok=bool(outside and flags_off and settings_inside),
                state_dir=str(state_dir) if state_dir else "",
                outside_real_state=bool(outside),
                settings_inside_state=bool(settings_inside),
                external_channels_disabled=flags_off)


def _state_fingerprint() -> dict:
    tasks = []
    versions = {}
    if config.TASKS.exists():
        for p in config.TASKS.rglob("*.md"):
            try:
                stat = p.stat()
            except OSError:
                continue
            tasks.append(p.stem)
            versions[str(p.relative_to(config.TASKS))] = [stat.st_mtime_ns, stat.st_size]
        tasks.sort()
    ba = config.AUDIT / "bridge-audit.jsonl"
    return dict(tasks=tasks, task_versions=versions,
                bridge_audit_bytes=(ba.stat().st_size if ba.exists() else 0))


def _pytest_counts(path: Path) -> dict | None:
    try:
        cases = list(ET.parse(path).getroot().iter("testcase"))
    except (ET.ParseError, OSError):
        return None
    counts = dict(passed=0, failed=0, errors=0, skipped=0, xfailed=0)
    for case in cases:
        if case.find("failure") is not None:
            counts["failed"] += 1
        elif case.find("error") is not None:
            counts["errors"] += 1
        elif case.find("skipped") is not None:
            skipped = case.find("skipped")
            key = "xfailed" if "xfail" in skipped.get("type", "") else "skipped"
            counts[key] += 1
        else:
            counts["passed"] += 1
    return counts


def _run_check(cmd: str, env: dict, timeout_s: int) -> dict:
    t0 = time.monotonic()
    timed_out = False
    pytest_calls = re.findall(r"(?:\s-m\s+pytest\b|(?:^|\s)\S*pytest(?:\s|$))", cmd)
    is_pytest = bool(pytest_calls)
    if len(pytest_calls) > 1:
        return dict(ok=False, rc=None, duration_ms=0, executed=False, timed_out=False,
                    test_counts={}, test_evidence="unsupported_multiple_pytest",
                    tail="несколько запусков pytest в одной check не поддерживаются; "
                         "объедините модули в один запуск pytest")
    with tempfile.TemporaryDirectory(prefix="assistant-pytest-") as report_dir:
        report = Path(report_dir) / "results.xml"
        child_env = dict(env)
        child_env["PYTEST_ADDOPTS"] = (env.get("PYTEST_ADDOPTS", "") + " "
                                      + shlex.quote("--junitxml=" + str(report))).strip()
        proc = subprocess.Popen(cmd, shell=True, env=child_env, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, text=True, encoding="utf-8",
                                errors="replace", start_new_session=True, cwd=str(config.ROOT))
        try:
            stdout, stderr = proc.communicate(timeout=timeout_s)
        except subprocess.TimeoutExpired:
            timed_out = True
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            stdout, stderr = proc.communicate()
        output = "\n".join(part for part in (stdout, stderr) if part)
        ok = proc.returncode == 0 and not timed_out
        counts = _pytest_counts(report)
        evidence = "command_exit"
        if is_pytest or report.exists():
            evidence = "pytest_junit" if counts is not None else "unconfirmed"
            ok = bool(ok and counts is not None and counts.get("passed", 0)
                      and not counts.get("failed", 0) and not counts.get("errors", 0))
            if not ok and proc.returncode == 0:
                output += "\nпроверка не подтверждена: нет полного успешного результата pytest"
            if re.search(r"\b[1-9]\d* (failed|errors?)\b", output):
                ok = False
    tail = ("timeout %ss\n" % timeout_s if timed_out else "") + output[-1200:]
    return dict(ok=ok, rc=None if timed_out else proc.returncode,
                duration_ms=int((time.monotonic() - t0) * 1000), tail=tail,
                timed_out=timed_out, executed=True, test_counts=counts or {},
                test_evidence=evidence)


def _case_contract(case: dict) -> str:
    fields = {k: case.get(k) for k in (*REQUIRED_FIELDS, "check")}
    raw = json.dumps(fields, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def run_replay(label: str, target: str = "dev", case_ids=None,
               timeout_s: int = DEFAULT_TIMEOUT_S) -> dict:
    """Прогон эталонов в изолированной среде; отчёт дописывается в
    evals-runs.jsonl. target: dev | control | all. Control — измерение,
    НЕ обучение: варианты и версии по контрольной выборке не подбираются
    (ограничение assistant-005)."""
    if target not in ("dev", "control", "all"):
        raise ValueError("target: dev | control | all")
    if not isinstance(label, str) or not label.strip():
        raise ValueError("label обязателен")
    if type(timeout_s) is not int or timeout_s < 1:
        raise ValueError("timeout_s — целое число >= 1")
    cases = load_dataset()
    want = set(str(c).strip() for c in (case_ids or []) if str(c).strip())
    unknown = want - {c["id"] for c in cases}
    if unknown:
        raise ValueError("неизвестные эталоны: %s" % ", ".join(sorted(unknown)))
    selected = [c for c in cases
                if (target == "all" or c["set"] == target)
                and (not want or c["id"] in want)]
    if not selected:
        raise ValueError("под фильтр не попал ни один эталон")

    before = _state_fingerprint()
    started = time.monotonic()
    results = []
    checks = {}
    executions = 0
    reused_executions = 0
    with tempfile.TemporaryDirectory(prefix="assistant-evals-") as tmp:
        env = fake_env(tmp)
        isolation = verify_isolation(env)
        if not isolation["ok"]:
            raise RuntimeError("изоляция среды не подтверждена: %r" % isolation)
        for c in selected:
            check = str(c.get("check") or "").strip()
            requires_manual = (not check or "факт-чек" in c["verification"].lower()
                               or "эксперт" in c["verification"].lower())
            metadata = {k: c[k] for k in ("title", "source", "prompt", "verification", "expected")}
            metadata.update(contract=_case_contract(c), requires_manual=requires_manual)
            if not check:
                results.append(dict(id=c["id"], set=c["set"],
                                    mode="manual", ok=None, n=0,
                                    repeats_expected=c["repeats"],
                                    outcome_verified=None, **metadata))
                continue
            key = (check, c["repeats"], timeout_s)
            shared_with = None
            if key in checks:
                shared_with, runs = checks[key]
                reused_executions += sum(1 for r in runs if r.get("executed", True))
            else:
                runs = []
                for _ in range(c["repeats"]):
                    with tempfile.TemporaryDirectory(prefix="case-", dir=tmp) as case_tmp:
                        (Path(case_tmp) / "meta").mkdir()
                        r = _run_check(check, fake_env(case_tmp), timeout_s)
                    runs.append(r)
                    executions += int(r.get("executed", True))
                checks[key] = (c["id"], runs)
            passed = sum(1 for r in runs if r["ok"])
            durations = [r["duration_ms"] for r in runs]
            nondet = int(c["repeats"]) > 1
            # разброс повторений (assistant-005, шаг 5): бинарный исход
            # и длительность; отчёт показывает n и разброс — вариант
            # выбирается не по одному удачному прогону
            spread = None
            if nondet:
                spread = dict(
                    ok_variants=sorted(set(r["ok"] for r in runs)),
                    duration_ms=dict(min=min(durations) if durations else None,
                                     max=max(durations) if durations else None))
            results.append(dict(
                id=c["id"], set=c["set"], mode="auto", check=check,
                ok=passed == len(runs),
                outcome_verified=(False if passed != len(runs)
                                  else None if requires_manual else True),
                n=sum(1 for r in runs if r.get("executed", True)),
                attempted=len(runs),
                passed=passed,
                repeats_expected=int(c["repeats"]),
                nondeterministic=nondet,
                spread=spread,
                shared_with=shared_with,
                duration_ms=sum(durations), runs=runs, **metadata))
    after = _state_fingerprint()
    added = [t for t in after["tasks"] if t not in set(before["tasks"])]
    removed = sorted(set(before["tasks"]) - set(after["tasks"]))
    changed = sorted(p for p in before["task_versions"].keys() & after["task_versions"].keys()
                     if before["task_versions"][p] != after["task_versions"][p])
    audit_changed = after["bridge_audit_bytes"] != before["bridge_audit_bytes"]
    unchanged = not (added or removed or changed or audit_changed)
    failed = sum(1 for r in results if r["mode"] == "auto" and not r["ok"])
    manual_pending = sum(1 for r in results if r["requires_manual"])
    environment = dict(python=sys.executable, python_version=platform.python_version(),
                       isolation_flags={k: env[k] for k in
                                        (*ISOLATION_FLAGS, "ASSISTANT_EVAL_REPLAY")},
                       feature_flags={k: env[k] for k in DOMAIN_FLAGS},
                       settings_scope="isolated_state",
                       pytest_addopts=env["PYTEST_ADDOPTS"],
                       loop_agents=env["ASSISTANT_AGENT_LOOP_AGENTS"],
                       background={k: env[k] for k in
                                   ("ASSISTANT_AUTOPILOT_POLL_S", "ASSISTANT_SCHEDULER_POLL_S",
                                    "ASSISTANT_AGENT_LOOP_SUPERVISE_S", "LLM_PROBE_INTERVAL_S")})
    report = dict(
        schema=2, label=label, at=_now_iso(), target=target,
        ok=failed == 0 and unchanged,
        quality_complete=manual_pending == 0 and failed == 0 and unchanged,
        environment=environment,
        duration_ms=int((time.monotonic() - started) * 1000),
        dataset=dict(dev=sum(1 for c in cases if c["set"] == "dev"),
                     control=sum(1 for c in cases if c["set"] == "control")),
        selected=len(selected),
        summary=dict(
            auto_total=sum(1 for r in results if r["mode"] == "auto"),
            auto_passed=sum(1 for r in results
                            if r["mode"] == "auto" and r["ok"]),
            auto_failed=failed,
            manual=sum(1 for r in results if r["mode"] == "manual"),
            manual_pending=manual_pending,
            outcomes_verified=sum(1 for r in results if r.get("outcome_verified") is True),
            executions=executions, reused_executions=reused_executions,
            control_cases=sum(1 for r in results if r["set"] == "control"),
            control_passed=sum(1 for r in results if r["set"] == "control"
                               and r["mode"] == "auto" and r["ok"])),
        isolation=isolation,
        state_diff=dict(tasks_added=added,
                        tasks_removed=removed, tasks_changed=changed,
                        unchanged=unchanged,
                        bridge_audit_grew=(after["bridge_audit_bytes"]
                                           > before["bridge_audit_bytes"]),
                        attribution="observed_during_replay"),
        cases=results)
    p = runs_path()
    p.parent.mkdir(parents=True, exist_ok=True)
    with p.open("a", encoding="utf-8") as f:
        f.write(json.dumps(report, ensure_ascii=False) + "\n")
    return report


def last_report(label: str) -> dict | None:
    p = runs_path()
    if not p.exists():
        return None
    found = None
    for line in p.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            r = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(r, dict) and r.get("label") == label:
            found = r
    return found


def compare(label_a: str, label_b: str) -> dict:
    """Сравнить два прогона по одинаковым авто-сценариям (assistant-005:
    отчёт сравнивает одинаковые сценарии и версии, а не суммарные числа)."""
    if label_a == label_b:
        raise ValueError("для сравнения нужны разные метки прогонов")
    a, b = last_report(label_a), last_report(label_b)
    if not a:
        raise ValueError("нет прогона с label=%r" % label_a)
    if not b:
        raise ValueError("нет прогона с label=%r" % label_b)
    by_id_a = dict((c["id"], c) for c in a.get("cases", []))
    by_id_b = dict((c["id"], c) for c in b.get("cases", []))
    rows = []
    excluded = []
    coverage_lost = []
    coverage_gained = []
    report_issues = {}
    for name, report in (("old", a), ("new", b)):
        isolation = report.get("isolation") or {}
        diff = report.get("state_diff") or {}
        isolation = isolation if isinstance(isolation, dict) else {}
        diff = diff if isinstance(diff, dict) else {}
        if not all(isolation.get(k) is True for k in
                   ("ok", "outside_real_state", "settings_inside_state",
                    "external_channels_disabled")):
            report_issues[name] = "isolation_not_confirmed"
        elif (diff.get("unchanged") is not True
              or any(not isinstance(diff.get(k), list) or diff[k]
                     for k in ("tasks_added", "tasks_removed", "tasks_changed"))
              or diff.get("bridge_audit_grew") is not False):
            report_issues[name] = "working_state_changed_or_unconfirmed"
    for cid in sorted(set(by_id_a) & set(by_id_b)):
        ca, cb = by_id_a[cid], by_id_b[cid]
        reason = ""
        if ca.get("mode") != cb.get("mode"):
            reason = "automation_mode_changed"
            if ca.get("mode") == "auto":
                coverage_lost.append(cid)
            if cb.get("mode") == "auto":
                coverage_gained.append(cid)
        elif not ca.get("contract") or not cb.get("contract"):
            reason = "legacy_report_without_contract"
        elif ca["contract"] != cb["contract"]:
            reason = "case_contract_changed"
        elif a.get("environment") != b.get("environment"):
            reason = "environment_changed"
        elif report_issues:
            reason = "report_integrity_not_confirmed"
        if reason:
            excluded.append(dict(id=cid, reason=reason))
            continue
        if ca.get("mode") != "auto":
            continue
        if ca.get("ok") and not cb.get("ok"):
            verdict = "regressed"
        elif not ca.get("ok") and cb.get("ok"):
            verdict = "improved"
        else:
            verdict = "same"
        old_ms, new_ms = ca.get("duration_ms"), cb.get("duration_ms")
        rows.append(dict(id=cid, old=ca.get("ok"), new=cb.get("ok"), verdict=verdict,
                         old_duration_ms=old_ms, new_duration_ms=new_ms,
                         duration_delta_ms=(new_ms - old_ms if old_ms is not None
                                            and new_ms is not None else None)))
    return dict(schema=2, old=label_a, new=label_b, at=_now_iso(),
                compared=len(rows),
                comparable=bool(rows) and not excluded and not report_issues,
                not_comparable=excluded,
                report_issues=report_issues,
                coverage_lost=coverage_lost, coverage_gained=coverage_gained,
                added=sorted(set(by_id_b) - set(by_id_a)),
                removed=sorted(set(by_id_a) - set(by_id_b)),
                manual_pending=dict(old=a.get("summary", {}).get("manual_pending"),
                                    new=b.get("summary", {}).get("manual_pending")),
                regressions=[r["id"] for r in rows if r["verdict"] == "regressed"],
                improvements=[r["id"] for r in rows if r["verdict"] == "improved"],
                cases=rows)


def _main() -> int:
    import argparse
    ap = argparse.ArgumentParser(
        description="Изолированный регресс-прогон эталонов (assistant-005)")
    sub = ap.add_subparsers(dest="cmd", required=True)
    p_run = sub.add_parser("run", help="прогон эталонов")
    p_run.add_argument("label", help="метка версии, напр. v43")
    p_run.add_argument("target", nargs="?", default="dev",
                       choices=["dev", "control", "all"])
    p_run.add_argument("--case", action="append", default=[],
                       help="ограничить конкретными id (можно повторять)")
    p_run.add_argument("--timeout", type=int, default=DEFAULT_TIMEOUT_S)
    p_run.add_argument("--require-complete", action="store_true",
                       help="считать незавершённую ручную оценку ошибкой")
    p_cmp = sub.add_parser("compare", help="сравнить две версии пофайлово")
    p_cmp.add_argument("old")
    p_cmp.add_argument("new")
    p_show = sub.add_parser("show", help="последний отчёт по label")
    p_show.add_argument("label")
    args = ap.parse_args()
    if args.cmd == "run":
        rep = run_replay(args.label, args.target,
                         case_ids=args.case or None,
                         timeout_s=args.timeout)
        print(json.dumps(dict(label=rep["label"], target=rep["target"],
                              ok=rep["ok"], quality_complete=rep["quality_complete"],
                              summary=rep["summary"],
                              isolation=rep["isolation"],
                              state_diff=rep["state_diff"]),
                         ensure_ascii=False, indent=2))
        return 0 if rep["ok"] and (not args.require_complete or rep["quality_complete"]) else 1
    elif args.cmd == "compare":
        comparison = compare(args.old, args.new)
        print(json.dumps(comparison, ensure_ascii=False, indent=2))
        return 0 if (comparison["comparable"] and not comparison["regressions"]
                     and not comparison["removed"]) else 1
    else:
        print(json.dumps(last_report(args.label), ensure_ascii=False)[:2000])
    return 0


if __name__ == "__main__":
    raise SystemExit(_main())
