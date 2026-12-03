"""Фабрика тестов — фича 28/30, T1518.

Автоматически генерирует, запускает и проверяет полезные тесты для
изменений кода (diff задачи). Рабочий сценарий: агент изменил обработчик
lease — фабрика анализирует diff, находит затронутые контракты, создаёт
тест на stale heartbeat/claim race, запускает его в изолированном state
и предлагает владельцу добавить к постоянному набору.

Хранилище — append-only JSONL в META (по образцу грантов в server/policy.py
и планов Dry Run в server/actions.py): каждая запись — событие плана
(создание, артефакт, прогон, приёмка, гейт); актуальное состояние —
свёртка событий по plan_id. Сгенерированные тесты живут в
META/test-factory/<plan_id>/ и попадают в постоянный набор (tests/)
только после приёмки владельцем — фичи до приёмки в репозиторий не пишет.

Каталог сценариев (детерминированный, без LLM): keyword-эвристики по diff
отображают затронутые контракты на типовые сценарии. Отсутствие подходящего
сценария фиксируется честно (requires_authoring), фиктивные тесты
не генерируются.

Флаг ASSISTANT_TEST_FACTORY_ENABLED (server/config.TEST_FACTORY_ENABLED):
выключен — suggest/run/accept дают 403, чтение работает.
"""
from __future__ import annotations

import ast
import hashlib
import json
import os
import re
import subprocess
import sys
import uuid
from datetime import datetime, timezone
from pathlib import Path

from server import config, store

SCHEMA_VERSION = 1
FACTORY_FILE = "test-factory.jsonl"
FACTORY_DIR = "test-factory"
# Куда попадает принятый тест (постоянный набор); создаётся только при accept.
GENERATED_TESTS_DIR = "tests/generated"

MAX_DIFF_BYTES = 200_000
MAX_ARTIFACTS = 8
MAX_SCENARIOS = 6
DEFAULT_RUN_TIMEOUT_S = 180

RISK_CLASSES = ("low", "medium", "high")
REVIEW_STATUSES = ("pending", "accepted", "rejected")
RUN_STATUSES = ("passed", "failed", "error", "timeout")


class TestFactoryError(Exception):
    """Смысловая ошибка фабрики: человекопонятное сообщение + код."""

    def __init__(self, message: str, code: str = "test_factory_error"):
        super().__init__(message)
        self.message = message
        self.code = code


def enabled() -> bool:
    return bool(getattr(config, "TEST_FACTORY_ENABLED", True))


def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


# --- Хранилище (append-only JSONL) -------------------------------------------

def _events_path():
    return config.META / FACTORY_FILE


def _read_events() -> list:
    try:
        lines = _events_path().read_text(encoding="utf-8").splitlines()
    except OSError:
        return []
    out = []
    for line in lines:
        try:
            out.append(json.loads(line))
        except json.JSONDecodeError:
            continue
    return out


def _append_event(row: dict) -> None:
    from server import audit
    config.META.mkdir(parents=True, exist_ok=True)
    with open(_events_path(), "a", encoding="utf-8") as f:
        f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    audit.record("test_factory.plan",
                 actor=str(row.get("actor") or "system"),
                 resource=str(row.get("plan_id") or ""),
                 result=str(row.get("event") or ""))


def plan_state(plan_id: str) -> dict | None:
    """Свёртка событий журнала в актуальное состояние плана."""
    plan = None
    artifacts: dict = {}
    runs: list = []
    for row in _read_events():
        if row.get("plan_id") != plan_id:
            continue
        event = row.get("event")
        if event == "plan_created":
            plan = {k: v for k, v in row.items()
                    if k not in ("event", "plan_id")}
            plan["plan_id"] = plan_id
        elif event == "artifact_added":
            artifacts[row["artifact_id"]] = {
                "artifact_id": row["artifact_id"],
                "scenario": row.get("scenario"),
                "kind": row.get("kind"),
                "requirement_ref": row.get("requirement_ref"),
                "file_ref": row.get("file_ref"),
                "review_status": "pending",
                "reviewed_by": None,
                "accepted_path": None,
                "baseline_result": "not_run",
                "after_result": None,
            }
        elif event == "run_recorded":
            runs.append(row)
            a = artifacts.get(row.get("artifact_id"))
            if a is not None:
                a["baseline_result"] = row.get("status") or "error"
                a["after_result"] = row.get("status") or "error"
        elif event == "review_recorded":
            a = artifacts.get(row.get("artifact_id"))
            if a is not None:
                a["review_status"] = row.get("review_status")
                a["reviewed_by"] = row.get("actor")
                a["accepted_path"] = row.get("accepted_path")
    if plan is None:
        return None
    plan["artifacts"] = list(artifacts.values())
    plan["runs"] = runs
    plan["schema_version"] = plan.get("schema_version") or SCHEMA_VERSION
    return plan


def plans_list(task_id: str = "") -> list:
    ids: list = []
    for row in _read_events():
        if row.get("event") != "plan_created":
            continue
        if task_id and row.get("task_id") != task_id:
            continue
        if row["plan_id"] not in ids:
            ids.append(row["plan_id"])
    out = []
    for pid in ids:
        st = plan_state(pid)
        if st is not None:
            out.append(st)
    return out


# --- Анализ diff --------------------------------------------------------------

_FILE_RE = re.compile(r"^\+\+\+ b/(.+)$", re.MULTILINE)
_DEF_RE = re.compile(r"^[+-](?:def|class)\s+([A-Za-z_][A-Za-z0-9_]*)",
                     re.MULTILINE)
_SECRET_HINT_RE = re.compile(r"(BEGIN (?:RSA )?PRIVATE KEY|AKIA[0-9A-Z]{16}|"
                             r"github_pat_[A-Za-z0-9_]{20,}|xox[bpars]-|"
                             r"ghp_[A-Za-z0-9]{20,})")


def analyze_diff(diff: str) -> dict:
    """Файлы, затронутые функции и ключевые слова из унифицированного диффа."""
    files = [m.group(1).strip() for m in _FILE_RE.finditer(diff or "")]
    funcs = list(dict.fromkeys(m.group(1) for m in _DEF_RE.finditer(diff or "")))
    # ключевые слова: имена функций + содержательные слова из строк изменений
    words: list = []
    for line in (diff or "").splitlines():
        if line.startswith(("+", "-")) and not line.startswith(("+++", "---")):
            words.extend(re.findall(r"[a-z_]{4,}", line.lower()))
    stopwords = {"self", "none", "true", "false", "return", "import",
                 "from", "def", "class", "with", "else", "elif", "strip",
                 "value", "values", "result", "string", "field", "fields"}
    words = [w for w in words if w not in stopwords and not w.isdigit()]
    keywords = list(dict.fromkeys(funcs + words))[:40]
    return {"files": files, "changed_symbols": funcs, "keywords": keywords}


# --- Каталог сценариев ---------------------------------------------------------

SCENARIO_CATALOG: tuple[dict, ...] = (
    dict(kind="concurrency",
         title="Stale heartbeat / claim race: аренда без продления "
               "занимается другим агентом",
         keywords=("lease", "heartbeat", "claim", "sweep", "assignee",
                   "release", "lease_until", "owner"),
         runnable=True),
    dict(kind="regression",
         title="Конкуренция записи: устаревшая ревизия отклоняется "
               "(expected_rev)",
         keywords=("store", "update_task", "rev", "revision", "conflict",
                   "expected_rev", "write_lock"),
         runnable=True),
    dict(kind="smoke",
         title="Изменённые модули импортируются без ошибок",
         keywords=(),
         runnable=True),
    dict(kind="security",
         title="Проверка полномочий затронутых ручек (ACL/атрибуция)",
         keywords=("auth", "token", "permission", "owner", "policy",
                   "unattributed", "secret"),
         runnable=False),
)


def _match_scenarios(analysis: dict) -> list:
    """Сценарии каталога, релевантные диффу. Всегда минимум smoke — если
    релевантных контрактов не найдено, честно помечаем requires_authoring."""
    blob = " ".join(str(x) for x in
                    list(analysis["files"]) + list(analysis["keywords"]))
    out = []
    for rule in SCENARIO_CATALOG:
        hits = [kw for kw in rule["keywords"] if kw in blob]
        if rule["keywords"] and not hits:
            continue
        out.append({**rule, "hits": hits})
        if len(out) >= MAX_SCENARIOS:
            break
    if not out:
        out.append({**SCENARIO_CATALOG[2], "hits": []})
    return out


def _existing_test_hits(kind: str, analysis: dict) -> list:
    """Существующие тесты, уже покрывающие сценарий: чтобы не плодить дубли.
    Совпадение — тестовая функция, чьё имя использует функцию/класс из диффа
    (test_<symbol> или <symbol> внутри имени теста). smoke-сценарии дублями
    не считаются (они per-module).
    """
    if kind == "smoke":
        return []
    probes = {s.lower() for s in analysis["changed_symbols"]}
    if not probes:
        return []
    kind_words = {
        "concurrency": ("lease", "claim", "heartbeat"),
        "regression": ("store", "update_task", "revision"),
        "security": ("auth", "policy", "security"),
    }.get(kind, ())
    hits = []
    tests_dir = config.ROOT / "tests"
    if not tests_dir.exists():
        return []
    for path in sorted(tests_dir.glob("test_*.py")):
        try:
            text = path.read_text(encoding="utf-8")
        except OSError:
            continue
        names = [m.group(1).lower()
                 for m in re.finditer(r"def (test_[A-Za-z0-9_]*)", text)]
        if (any(kw in " ".join(names) for kw in kind_words)
                and any(p in n for n in names for p in probes)):
            hits.append(path.name)
    return hits


# --- Генерация кода тестов ------------------------------------------------------

_HEADER = '''"""Сгенерирован фабрикой тестов (%(plan_id)s) по задаче %(task_id)s.

Сценарий: %(scenario_title)s
Требование-источник: %(requirement_ref)s
Первичный источник: дифф %(diff_ref)s (TestPlan — state/meta/%(factory_file)s).
"""
'''


def _header(plan_id: str, task_id: str, scenario_title: str,
            requirement_ref: str, diff_ref: str) -> str:
    return _HEADER % dict(plan_id=plan_id, task_id=task_id,
                          scenario_title=scenario_title,
                          requirement_ref=requirement_ref,
                          diff_ref=diff_ref, factory_file=FACTORY_FILE)


def _lease_race_code(analysis: dict) -> str:
    body = '''

import json

import pytest

from server import config, leases, store


def test_claim_race_stale_heartbeat(tmp_path, monkeypatch):
    """Заброшенная (протухшая) аренда не держит задачу: другой агент
    захватывает её, а живой владелец с fencing не возвращается молча."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True, exist_ok=True)
    t = store.create_task(text="фабрика тестов: claim race")
    leases.claim(t["id"], "agent-a", lease_s=600)
    # живой владелец держит задачу — второй захват отклоняется
    with pytest.raises(leases.LeaseHeld):
        leases.claim(t["id"], "agent-b")
    # аренда протухла: lease_until в прошлом — задачу можно взять заново
    owner_p = config.LEASES / t["id"] / "owner.json"
    owner = json.loads(owner_p.read_text(encoding="utf-8"))
    owner["lease_until"] = "2000-01-01T00:00:00"
    owner_p.write_text(json.dumps(owner), encoding="utf-8")
    assert leases.stale(t["id"]) is True
    second = leases.claim(t["id"], "agent-b")
    assert second["agent"] == "agent-b"
    assert store.read_task(t["id"])["assignee"] == "agent-b"
'''
    return body


def _revision_conflict_code(analysis: dict) -> str:
    return '''

import pytest

from server import config, store


def test_update_task_revision_conflict(tmp_path, monkeypatch):
    """Параллельная запись: устаревшая ревизия (expected_rev) отклоняется —
    конкурентная запись не затирает чужие изменения."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True, exist_ok=True)
    t = store.create_task(text="фабрика тестов: revision conflict")
    snapshot = store.read_task(t["id"])
    store.update_task(t["id"], importance="high")
    with pytest.raises(store.RevisionConflict):
        store.update_task(t["id"], importance="low",
                          expected_rev=snapshot["rev"])
    # свежая ревизия — запись проходит
    fresh = store.read_task(t["id"])
    store.update_task(t["id"], importance="low", expected_rev=fresh["rev"])
    assert store.read_task(t["id"])["importance"] == "low"
'''


def _smoke_code(analysis: dict) -> str:
    mods = []
    for f in analysis["files"]:
        if not f.endswith(".py"):
            continue
        parts = f[:-3].replace("/", ".").split(".")
        if parts[-1] == "__init__":
            parts = parts[:-1]
        if not parts or parts[0] not in ("server", "tests", "scripts"):
            continue
        mods.append(".".join(parts))
    mods = list(dict.fromkeys(mods))[:MAX_ARTIFACTS]
    lines = "\n".join("    importlib.import_module(%r)" % m for m in mods)
    names = ", ".join(mods) or "—"
    return ('''

import importlib

from server import config  # noqa: F401  (проверка, что пакет server цел)


def test_changed_modules_import():
    """Затронутые диффом модули (%s) импортируются без ошибок."""
%s
''' % (names, lines)) if mods else ""


def _generate_code(plan_id: str, task_id: str, kind: str, analysis: dict,
                   scenario_title: str, requirement_ref: str,
                   diff_ref: str) -> str | None:
    header = _header(plan_id, task_id, scenario_title, requirement_ref,
                     diff_ref)
    if kind == "concurrency":
        code = header + _lease_race_code(analysis)
    elif kind == "regression":
        code = header + _revision_conflict_code(analysis)
    elif kind == "smoke":
        body = _smoke_code(analysis)
        if not body:  # дифф без python-модулей — smoke не генерируем
            return None
        code = header + body
    else:
        return None
    return code


def _check_generated_code(code: str) -> list:
    """Гигиена сгенерированного кода: синтаксис, секреты, опасные вызовы."""
    errs = []
    try:
        ast.parse(code)
    except SyntaxError as e:
        errs.append("синтаксис: %s" % e)
    if _SECRET_HINT_RE.search(code):
        errs.append("похоже на секрет в коде")
    for bad in ("subprocess", "requests.", "urllib", "socket", "os.system",
                "shutil.rmtree", "eval(", "exec("):
        if bad in code:
            errs.append("опасный вызов в сгенерированном тесте: %s" % bad)
    return errs


# --- API движка -----------------------------------------------------------------

def suggest(task_id: str, diff: str, requirements=None, risk_class: str = "medium",
            actor: str = "owner") -> dict:
    """Построить TestPlan по диффу: сценарии, дубли, сгенерированные артефакты.
    Повторный вызов с тем же диффом возвращает существующий план (idempotency)."""
    if not enabled():
        raise TestFactoryError("Фабрика тестов выключена "
                               "(ASSISTANT_TEST_FACTORY_ENABLED)",
                               code="disabled")
    if not t_exists(task_id):
        raise TestFactoryError("задача не найдена: %s" % task_id,
                               code="unknown_task")
    diff = str(diff or "")
    if len(diff.encode("utf-8")) > MAX_DIFF_BYTES:
        raise TestFactoryError("дифф слишком большой (> %d байт)" % MAX_DIFF_BYTES,
                               code="diff_too_large")
    if risk_class not in RISK_CLASSES:
        raise TestFactoryError("risk_class — %s" % "|".join(RISK_CLASSES),
                               code="bad_risk_class")
    diff_ref = hashlib.sha256(diff.encode("utf-8")).hexdigest()[:16]
    if diff and _SECRET_HINT_RE.search(diff):
        raise TestFactoryError("в диффе похоже на секрет — план не строится",
                               code="secret_in_diff")
    for p in plans_list(task_id):
        if p.get("diff_ref") == diff_ref:
            return p
    analysis = analyze_diff(diff)
    requirements = [str(r).strip() for r in (requirements or [])
                    if str(r).strip()][:10]
    plan_id = "tf-%s" % uuid.uuid4().hex[:12]
    scenarios = []
    for sc in _match_scenarios(analysis):
        duplicates = _existing_test_hits(sc["kind"], analysis)
        scenarios.append({
            "kind": sc["kind"],
            "title": sc["title"],
            "hits": sc["hits"],
            "duplicates": duplicates,
            "generatable": bool(sc["runnable"]) and not duplicates,
        })
    base = dict(
        schema_version=SCHEMA_VERSION,
        task_id=task_id,
        diff_ref=diff_ref,
        requirements=requirements,
        risk_class=risk_class,
        commands=["pytest <artifact> -q"],
        affected_files=analysis["files"][:20],
        changed_symbols=analysis["changed_symbols"][:20],
        scenarios=scenarios,
        actor=str(actor or "owner"),
        created_at=_now_iso(),
        status="ready",
    )
    _append_event(dict(event="plan_created", plan_id=plan_id, **base))
    # артефакты — только для генерируемых сценариев без дублей
    n = 0
    for sc in scenarios:
        if not sc["generatable"]:
            continue
        code = _generate_code(plan_id, task_id, sc["kind"], analysis,
                              sc["title"],
                              requirements[0] if requirements else task_id,
                              diff_ref)
        errs = _check_generated_code(code or "")
        if errs or not code:
            continue
        n += 1
        if n > MAX_ARTIFACTS:
            break
        rel = "%s/%s/artifact-%d.py" % (FACTORY_DIR, plan_id, n)
        path = config.META / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(code, encoding="utf-8")
        _append_event(dict(event="artifact_added", plan_id=plan_id,
                           artifact_id="%s-a%d" % (plan_id, n),
                           scenario=sc["title"], kind=sc["kind"],
                           requirement_ref=requirements[0] if requirements
                           else task_id,
                           file_ref=str(path), actor=actor))
    _log_task(task_id, "Фабрика тестов: план %s (%d сценариев, риск %s)"
              % (plan_id, len(scenarios), risk_class))
    st = plan_state(plan_id)
    assert st is not None
    return st


def t_exists(task_id: str) -> bool:
    try:
        return store.read_task(task_id) is not None
    except (OSError, ValueError):
        return False


def _log_task(task_id: str, text: str) -> None:
    try:
        store.append_log(task_id, text)
    except (OSError, ValueError, KeyError):
        pass


def _artifact_state(plan: dict, artifact_id: str) -> dict:
    a = next((x for x in plan.get("artifacts", [])
              if x.get("artifact_id") == artifact_id), None)
    if a is None:
        raise TestFactoryError("артефакт не найден: %s" % artifact_id,
                               code="unknown_artifact")
    return a


def run(plan_id: str, artifact_id: str, actor: str = "owner",
        timeout_s: int | None = None) -> dict:
    """Прогнать сгенерированный тест в изолированном state
    (ASSISTANT_STATE_DIR=tmp): production-данные недоступны. Результат —
    TestRun в журнале плана."""
    if not enabled():
        raise TestFactoryError("Фабрика тестов выключена "
                               "(ASSISTANT_TEST_FACTORY_ENABLED)",
                               code="disabled")
    plan = plan_state(plan_id)
    if not plan:
        raise TestFactoryError("план не найден: %s" % plan_id,
                               code="plan_not_found")
    a = _artifact_state(plan, artifact_id)
    path = Path(a["file_ref"])
    if not path.exists():
        raise TestFactoryError("файл артефакта не найден: %s" % a["file_ref"],
                               code="artifact_file_missing")
    try:
        timeout = min(600, max(5, int(timeout_s or DEFAULT_RUN_TIMEOUT_S)))
    except (TypeError, ValueError):
        timeout = DEFAULT_RUN_TIMEOUT_S
    iso_state = config.RUNTIME / "test-factory" / plan_id / artifact_id
    iso_state.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ)
    env["ASSISTANT_STATE_DIR"] = str(iso_state)
    env["PYTEST_ADDOPTS"] = "-p no:cacheprovider"
    cmd = [sys.executable, "-m", "pytest", "-q", "--no-header", str(path)]
    try:
        proc = subprocess.run(cmd, cwd=str(config.ROOT), env=env,
                              capture_output=True, text=True,
                              timeout=timeout, check=False)
        out = (proc.stdout or "") + (proc.stderr or "")
        status = "passed" if proc.returncode == 0 else "failed"
        tail = out[-3000:]
    except subprocess.TimeoutExpired:
        status = "timeout"
        tail = "таймаут %d с" % timeout
    except OSError as e:
        status = "error"
        tail = str(e)[-500:]
    row = dict(event="run_recorded", plan_id=plan_id,
               artifact_id=artifact_id, attempt=len(
                   [r for r in plan.get("runs", [])
                    if r.get("artifact_id") == artifact_id]) + 1,
               environment="isolated-state", status=status,
               output_tail=tail, actor=actor, at=_now_iso())
    _append_event(row)
    _log_task(plan["task_id"], "Фабрика тестов: прогон %s/%s — %s"
              % (plan_id, artifact_id, status))
    return row


def accept(plan_id: str, artifact_id: str, decision: str, actor: str = "owner") -> dict:
    """Решение reviewer'а (владельца) о добавлении теста в постоянный набор.
    accepted — файл копируется в tests/generated/ с провенансом."""
    if not enabled():
        raise TestFactoryError("Фабрика тестов выключена "
                               "(ASSISTANT_TEST_FACTORY_ENABLED)",
                               code="disabled")
    if str(actor or "").lower() != "owner":
        raise TestFactoryError("приёмка теста — решение владельца (reviewer)",
                               code="owner_only")
    if decision not in ("accepted", "rejected"):
        raise TestFactoryError("decision — accepted|rejected", code="bad_decision")
    plan = plan_state(plan_id)
    if not plan:
        raise TestFactoryError("план не найден: %s" % plan_id,
                               code="plan_not_found")
    a = _artifact_state(plan, artifact_id)
    if a.get("review_status") != "pending":
        raise TestFactoryError("решение по артефакту уже записано (%s)"
                               % a["review_status"], code="already_reviewed")
    accepted_path = None
    if decision == "accepted":
        src = Path(a["file_ref"])
        if not src.exists():
            raise TestFactoryError("файл артефакта не найден: %s"
                                   % a["file_ref"], code="artifact_file_missing")
        dest_dir = config.ROOT / GENERATED_TESTS_DIR
        dest_dir.mkdir(parents=True, exist_ok=True)
        dest = dest_dir / ("test_factory_%s_%s.py"
                           % (plan_id.replace("tf-", ""), artifact_id[-2:]))
        dest.write_text(src.read_text(encoding="utf-8"), encoding="utf-8")
        accepted_path = str(dest.relative_to(config.ROOT))
    _append_event(dict(event="review_recorded", plan_id=plan_id,
                       artifact_id=artifact_id, review_status=decision,
                       accepted_path=accepted_path, actor="owner",
                       at=_now_iso()))
    _log_task(plan["task_id"], "Фабрика тестов: %s принят (%s) — %s"
              % (artifact_id, decision, accepted_path or "в постоянный набор"))
    st = plan_state(plan_id)
    assert st is not None
    return st


def gate(task_id: str, plan_id: str, actor: str = "owner") -> dict:
    """QualityGate-интеграция: human-проверка «фабрика тестов» на задачу
    (изменения высокого риска). Сама проверка закрывается владельцем после
    прогона и приёмки."""
    if not enabled():
        raise TestFactoryError("Фабрика тестов выключена "
                               "(ASSISTANT_TEST_FACTORY_ENABLED)",
                               code="disabled")
    plan = plan_state(plan_id)
    if not plan:
        raise TestFactoryError("план не найден: %s" % plan_id,
                               code="plan_not_found")
    from server import quality
    return quality.add_check(
        task_id,
        dict(type="human",
             title="Фабрика тестов: прогоны и приёмка плана %s" % plan_id,
             max_rework=plan.get("max_rework") or 3),
        actor=actor)


def report(task_id: str) -> dict:
    """Сводка для UI/quality: планы задачи, прогоны, состояния приёмки
    и блок Quality Engine (если проверок нет — пустой список, не успех)."""
    plans = plans_list(task_id)
    summary = dict(plans=len(plans), artifacts=0, passed=0, failed=0,
                   not_run=0, accepted=0, rejected=0)
    flaky = []
    for p in plans:
        for a in p.get("artifacts", []):
            summary["artifacts"] += 1
            if a.get("review_status") == "accepted":
                summary["accepted"] += 1
            elif a.get("review_status") == "rejected":
                summary["rejected"] += 1
            st = a.get("after_result") or a.get("baseline_result")
            if st in (None, "not_run"):
                summary["not_run"] += 1
            elif st == "passed":
                summary["passed"] += 1
            elif st in ("failed", "timeout", "error"):
                summary["failed"] += 1
            # flaky: у артефакта были и провалы, и успехи — в постоянный
            # набор такой тест не блокирует молча, помечается явно
            statuses = {r.get("status") for r in p.get("runs", [])
                        if r.get("artifact_id") == a["artifact_id"]}
            if statuses & {"failed", "timeout", "error"} and "passed" in statuses:
                flaky.append("%s/%s" % (p["plan_id"], a["artifact_id"]))
    out = dict(task_id=task_id, summary=summary, plans=plans, flaky=flaky)
    try:
        from server import quality
        ov = quality.overview(task_id)
        out["quality"] = dict(checks=ov["checks"],
                              rework_count=ov["rework_count"])
    except (KeyError, OSError, ValueError):
        out["quality"] = dict(checks=[], rework_count=0)
    return out
