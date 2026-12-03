"""Автоматический воспроизводитель ошибок — фича 27/30, T1517.

Превращает описание бага/инцидента в безопасный воспроизводимый тест и
проверяет исправление против исходной ошибки. Рабочий сценарий: приходит
инцидент, агент создаёт BugCase с тестом-артефактом; воспроизводитель
поднимает изолированный git-worktree на базовом коммите (base_ref),
запускает тест — он обязан упасть (reproduced, фиксируется сигнатура
падения); после исправления (unified-diff патч) тот же тест в worktree
с патчем — проходит; регрессионная выборка — зелёная. Только тогда
FixVerification.verified=true: отсутствие падения без подтверждённого
воспроизведения не считается доказательством исправления.

Хранилище — append-only JSONL в META (по образцу грантов server/policy.py,
планов Dry Run server/actions.py и фабрики тестов server/test_factory.py):
каждая запись — событие кейса (создание, прогон, верификация); актуальное
состояние — свёртка событий по case_id. Тест-артефакт живёт в
META/bug-reproducer/<case_id>/; в репозиторий воспроизводитель не пишет.

Изоляция: прогоны — в git-worktree (git worktree add --detach <ref>),
cwd=worktree, ASSISTANT_STATE_DIR=tmp, PYTEST_ADDOPTS=-p no:cacheprovider,
таймаут; worktree удаляется после прогона — чужая рабочая директория
не изменяется. environment=production запрещён (400): production-сценарии
на реальном окружении не воспроизводятся.

Флаг ASSISTANT_BUG_REPRODUCER_ENABLED (server/config.BUG_REPRODUCER_ENABLED):
выключен — create/reproduce/verify дают 403, чтение работает.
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
STORE_FILE = "bug-reproducer.jsonl"
CASES_DIR = "bug-reproducer"

MAX_TEST_BYTES = 100_000
MAX_DIFF_BYTES = 200_000
MAX_RUNS_PER_CASE = 12
DEFAULT_RUN_TIMEOUT_S = 180
REPRO_ATTEMPTS = 2  # flaky-детект: повтор до фикса
VERIFY_ATTEMPTS = 2

RUN_STATUSES = ("reproduced", "passed", "failed", "inconclusive", "error",
                "timeout")
ENVIRONMENTS = ("isolated", "local")
_PROD_RE = re.compile(r"prod", re.IGNORECASE)
_SECRET_HINT_RE = re.compile(r"(BEGIN (?:RSA )?PRIVATE KEY|AKIA[0-9A-Z]{16}|"
                             r"github_pat_[A-Za-z0-9_]{20,}|xox[bpars]-|"
                             r"ghp_[A-Za-z0-9]{20,})")
_SIGNATURE_RE = re.compile(r"^(?:E\s{2,}.+|FAILED .+)$", re.MULTILINE)
_PATCH_FILE_RE = re.compile(r"^(?:---|\+\+\+) (?:a/)?(\S+)", re.MULTILINE)


class BugReproducerError(Exception):
    """Смысловая ошибка воспроизводителя: человекопонятное сообщение + код."""

    def __init__(self, message: str, code: str = "bug_reproducer_error"):
        super().__init__(message)
        self.message = message
        self.code = code


def enabled() -> bool:
    return bool(getattr(config, "BUG_REPRODUCER_ENABLED", True))


def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


# --- Хранилище (append-only JSONL) -------------------------------------------

def _events_path():
    return config.META / STORE_FILE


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
    audit.record("bug_reproducer.case",
                 actor=str(row.get("actor") or "system"),
                 resource=str(row.get("case_id") or ""),
                 result=str(row.get("event") or ""))


def case_state(case_id: str) -> dict | None:
    """Свёртка событий журнала в актуальное состояние кейса."""
    case = None
    runs: list = []
    verifications: dict = {}
    for row in _read_events():
        if row.get("case_id") != case_id:
            continue
        event = row.get("event")
        if event == "case_created":
            case = {k: v for k, v in row.items()
                    if k not in ("event", "case_id", "test")}
            case["case_id"] = case_id
        elif event == "run_recorded":
            runs.append(row)
        elif event == "verification_recorded":
            verifications[row["diff_ref"]] = row
    if case is None:
        return None
    case["runs"] = runs
    case["verifications"] = list(verifications.values())
    case["schema_version"] = case.get("schema_version") or SCHEMA_VERSION
    return case


def cases_list(task_id: str = "") -> list:
    ids: list = []
    for row in _read_events():
        if row.get("event") != "case_created":
            continue
        if task_id and row.get("task_id") != task_id:
            continue
        if row["case_id"] not in ids:
            ids.append(row["case_id"])
    out = []
    for cid in ids:
        st = case_state(cid)
        if st is not None:
            out.append(st)
    return out


# --- Гигиена теста и патча ------------------------------------------------------

def _check_test_code(code: str) -> list:
    """Гигиена теста-артефакта: синтаксис, секреты, опасные вызовы."""
    errs = []
    try:
        ast.parse(code)
    except SyntaxError as e:
        errs.append("синтаксис: %s" % e)
    if _SECRET_HINT_RE.search(code):
        errs.append("похоже на секрет в коде")
    for bad in ("requests.", "urllib", "socket", "os.system",
                "shutil.rmtree", "eval(", "exec(",
                # S3 (аудит T2212): denylist не пропускал subprocess и
                # обходные пути к окружению/секретам
                "subprocess", "os.popen", "os.environ", "os.getenv",
                "putenv", "__import__", "multiprocessing", "pty."):
        if bad in code:
            errs.append("опасный вызов в тесте: %s" % bad)
    return errs


def _check_patch(diff: str) -> list:
    """Патч фикса: только относительные пути внутри репозитория."""
    errs = []
    files = [m.group(1) for m in _PATCH_FILE_RE.finditer(diff or "")]
    if not files:
        errs.append("в диффе не найдено путей файлов")
    for f in files:
        if f.startswith(("/", "~")) or ".." in Path(f).parts:
            errs.append("путь вне репозитория: %s" % f)
        if f.startswith(("state/", ".env", "assistant/.env")):
            errs.append("путь в состояние/секреты: %s" % f)
    if _SECRET_HINT_RE.search(diff or ""):
        errs.append("похоже на секрет в диффе")
    return errs


def _failure_signature(output: str) -> str:
    """Короткая сигнатура падения: строки E …/FAILED … из вывода pytest."""
    hits = _SIGNATURE_RE.findall(output or "")
    return " | ".join(h.strip()[-300:] for h in hits[:5])


# --- Прогоны в изолированном worktree -------------------------------------------

def _repo_root(repo: str | None) -> Path:
    root = Path(repo or config.ROOT)
    try:
        p = subprocess.run(["git", "rev-parse", "--show-toplevel"], cwd=str(root),
                           capture_output=True, text=True, timeout=15)
    except (OSError, subprocess.SubprocessError):
        raise BugReproducerError("нет доступа к git-репозиторию", code="git_error")
    if p.returncode != 0:
        raise BugReproducerError("каталог не git-репозиторий", code="git_error")
    return Path(p.stdout.strip())


def _git(args: list, cwd: Path, timeout: int = 60) -> tuple[int, str]:
    p = subprocess.run(["git", *args], cwd=str(cwd), capture_output=True,
                       text=True, timeout=timeout, check=False)
    return p.returncode, (p.stdout or "") + (p.stderr or "")


def _make_worktree(repo: Path, ref: str, dest: Path) -> None:
    code, out = _git(["worktree", "add", "--detach", str(dest), ref], cwd=repo)
    if code != 0:
        raise BugReproducerError("git worktree add не удался: %s"
                                 % out.strip()[-300:], code="git_error")


def _drop_worktree(repo: Path, dest: Path) -> None:
    try:
        _git(["worktree", "remove", "--force", str(dest)], cwd=repo)
    except (OSError, subprocess.SubprocessError):
        pass


# S3 (аудит T2212): тест-артефакт не наследует os.environ сервера — иначе
# секреты (токены, DSN из .env) попадают в окружение pytest и через вывод
# и артефакты утекают вызывающему. Разрешены только системные переменные.
_RUN_ENV_KEEP = ("PATH", "HOME", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL",
                 "SYSTEMROOT", "SYSTEMDRIVE", "COMSPEC", "PATHEXT", "WINDIR",
                 "PYTHONUTF8", "PYTHONIOENCODING")


def _minimal_env(state_dir: str) -> dict:
    """Минимальное окружение прогона (allowlist, не os.environ)."""
    env = {k: os.environ[k] for k in _RUN_ENV_KEEP if k in os.environ}
    env["ASSISTANT_STATE_DIR"] = state_dir
    env["PYTEST_ADDOPTS"] = "-p no:cacheprovider"
    env["PYTHONDONTWRITEBYTECODE"] = "1"
    return env


def _run_pytest(worktree: Path, test_name: str, timeout: int) -> dict:
    """pytest одного файла в worktree с изолированным state и минимальным
    окружением: секреты сервера в процесс теста не передаются (S3)."""
    iso_state = worktree.parent / (worktree.name + "-state")
    iso_state.mkdir(parents=True, exist_ok=True)
    env = _minimal_env(str(iso_state))
    cmd = [sys.executable, "-m", "pytest", "-q", "--no-header", test_name]
    try:
        proc = subprocess.run(cmd, cwd=str(worktree), env=env,
                              capture_output=True, text=True, timeout=timeout,
                              check=False)
        out = ((proc.stdout or "") + (proc.stderr or ""))[-5000:]
        if proc.returncode == 0:
            status = "passed"
        elif proc.returncode == 1:
            status = "failed"
        else:
            status = "error"
    except subprocess.TimeoutExpired:
        status, out = "timeout", "таймаут %d с" % timeout
    except OSError as e:
        status, out = "error", str(e)[-500:]
    return {"status": status, "output": out,
            "signature": _failure_signature(out)}


def _resolve_ref(repo: Path, ref: str) -> str:
    code, out = _git(["rev-parse", "--verify", ref + "^{commit}"], cwd=repo)
    if code != 0:
        raise BugReproducerError("не удалось разрешить ref %s" % ref,
                                 code="bad_ref")
    return out.strip().splitlines()[0]


def run_repro(case_id: str, actor: str = "owner", attempts: int = REPRO_ATTEMPTS,
              timeout_s: int | None = None, repo: str | None = None) -> dict:
    """Прогон теста кейса на базовом коммите (worktree): тест обязан упасть.
    Если хоть один из повторов прошёл — inconclusive (flaky/не воспроизводится),
    верификация фикса по такому кейсу запрещена."""
    if not enabled():
        raise BugReproducerError("Воспроизводитель выключен "
                                 "(ASSISTANT_BUG_REPRODUCER_ENABLED)",
                                 code="disabled")
    case = case_state(case_id)
    if not case:
        raise BugReproducerError("кейс не найден: %s" % case_id,
                                 code="case_not_found")
    src = Path(case["test_file"])
    if not src.exists():
        raise BugReproducerError("файл теста не найден: %s" % case["test_file"],
                                 code="test_file_missing")
    if _PROD_RE.search(str(case.get("repro_environment") or "")):
        raise BugReproducerError("воспроизведение на production запрещено",
                                 code="production_denied")
    runs_before = len(case.get("runs", []))
    if runs_before >= MAX_RUNS_PER_CASE:
        raise BugReproducerError("лимит прогонов кейса исчерпан (%d)"
                                 % MAX_RUNS_PER_CASE, code="runs_limit")
    try:
        attempts = min(3, max(1, int(attempts)))
        timeout = min(600, max(5, int(timeout_s or DEFAULT_RUN_TIMEOUT_S)))
    except (TypeError, ValueError):
        attempts, timeout = REPRO_ATTEMPTS, DEFAULT_RUN_TIMEOUT_S
    repo_root = _repo_root(repo)
    base_ref = _resolve_ref(repo_root, str(case["base_ref"]))
    last = None
    for i in range(1, attempts + 1):
        dest = (config.RUNTIME / CASES_DIR / case_id /
                ("repro-%d-%s" % (runs_before + i, uuid.uuid4().hex[:6])))
        dest.parent.mkdir(parents=True, exist_ok=True)
        try:
            _make_worktree(repo_root, base_ref, dest)
            dest.joinpath(Path(src).name).write_text(
                Path(src).read_text(encoding="utf-8"), encoding="utf-8")
            res = _run_pytest(dest, Path(src).name, timeout)
        finally:
            _drop_worktree(repo_root, dest)
        status = res["status"]
        if status == "failed":
            status = "reproduced"
        elif status == "passed":
            status = "inconclusive"
        last = dict(event="run_recorded", case_id=case_id, phase="repro",
                    run_id="%s-r%d" % (case_id, runs_before + i), ref=base_ref[:12],
                    status=status, signature=res["signature"],
                    output_tail=res["output"][-3000:], attempt=i,
                    actor=actor, at=_now_iso())
        _append_event(last)
    _log_task(case["task_id"], "Воспроизводитель: прогон кейса %s — %s"
              % (case_id, last["status"]))
    return last


def run_verify(case_id: str, fix_diff: str, actor: str = "owner",
               timeout_s: int | None = None, repo: str | None = None,
               force: bool = False) -> dict:
    """Проверка исправления: тот же тест на base_ref + fix-патч (должен
    пройти) + регрессионная выборка (заданный glob тестов, если есть).
    verified=true только при подтверждённом воспроизведении до фикса."""
    if not enabled():
        raise BugReproducerError("Воспроизводитель выключен "
                                 "(ASSISTANT_BUG_REPRODUCER_ENABLED)",
                                 code="disabled")
    case = case_state(case_id)
    if not case:
        raise BugReproducerError("кейс не найден: %s" % case_id,
                                 code="case_not_found")
    if _PROD_RE.search(str(case.get("repro_environment") or "")):
        raise BugReproducerError("проверка фикса на production запрещена",
                                 code="production_denied")
    fix_diff = str(fix_diff or "")
    if len(fix_diff.encode("utf-8")) > MAX_DIFF_BYTES:
        raise BugReproducerError("дифф слишком большой (> %d байт)"
                                 % MAX_DIFF_BYTES, code="diff_too_large")
    errs = _check_patch(fix_diff)
    if errs:
        raise BugReproducerError("; ".join(errs), code="bad_diff")
    diff_ref = hashlib.sha256(fix_diff.encode("utf-8")).hexdigest()[:16]
    if not force:
        for v in case.get("verifications", []):
            if v.get("diff_ref") == diff_ref:
                return v
    # верифицируем только поверх подтверждённого воспроизведения
    repro = [r for r in case.get("runs", []) if r.get("phase") == "repro"]
    if not repro:
        raise BugReproducerError("воспроизведение ещё не запускалось — "
                                 "сначала POST /api/bugs/reproduce",
                                 code="not_reproduced_yet")
    if any(r.get("status") == "inconclusive" for r in repro) or \
            not any(r.get("status") == "reproduced" for r in repro):
        raise BugReproducerError(
            "падение до фикса не подтверждено (inconclusive/flaky) — "
            "исправление не верифицируется", code="repro_unconfirmed")
    src = Path(case["test_file"])
    if not src.exists():
        raise BugReproducerError("файл теста не найден: %s" % case["test_file"],
                                 code="test_file_missing")
    try:
        timeout = min(600, max(5, int(timeout_s or DEFAULT_RUN_TIMEOUT_S)))
    except (TypeError, ValueError):
        timeout = DEFAULT_RUN_TIMEOUT_S
    repo_root = _repo_root(repo)
    base_ref = _resolve_ref(repo_root, str(case["base_ref"]))
    runs_before = len(case.get("runs", []))
    rows = []
    phases = [("verify", REPRO_ATTEMPTS)]
    if str(case.get("regression_glob") or "").strip():
        phases.append(("regression", 1))
    for phase, attempts in phases:
        for i in range(1, attempts + 1):
            dest = (config.RUNTIME / CASES_DIR / case_id /
                    ("%s-%d-%s" % (phase, runs_before + len(rows) + i,
                                   uuid.uuid4().hex[:6])))
            dest.parent.mkdir(parents=True, exist_ok=True)
            try:
                _make_worktree(repo_root, base_ref, dest)
                dest.joinpath(Path(src).name).write_text(
                    Path(src).read_text(encoding="utf-8"), encoding="utf-8")
                patch = dest / ".fix.patch"
                patch.write_text(fix_diff, encoding="utf-8")
                code, out = _git(["apply", "--whitespace=nowarn",
                                  str(patch.relative_to(dest))], cwd=dest)
                if code != 0:
                    status, sig, tail = "error", "", out.strip()[-500:]
                else:
                    if phase == "regression":
                        res = _run_pytest(dest, str(case["regression_glob"]),
                                          timeout)
                    else:
                        res = _run_pytest(dest, Path(src).name, timeout)
                    status, sig, tail = res["status"], res["signature"], \
                        res["output"]
            finally:
                _drop_worktree(repo_root, dest)
            row = dict(event="run_recorded", case_id=case_id, phase=phase,
                       run_id="%s-%s%d" % (case_id, phase[0], i),
                       ref=base_ref[:12], diff_ref=diff_ref, status=status,
                       signature=sig, output_tail=tail[-3000:], attempt=i,
                       actor=actor, at=_now_iso())
            _append_event(row)
            rows.append(row)
    verify_runs = [r for r in rows if r["phase"] == "verify"]
    reg_runs = [r for r in rows if r["phase"] == "regression"]
    verified = (all(r["status"] == "passed" for r in verify_runs)
                and all(r["status"] == "passed" for r in reg_runs))
    flaky = any(r["status"] not in ("passed", "reproduced") for r in rows)
    verdict = dict(event="verification_recorded", case_id=case_id,
                   diff_ref=diff_ref, before_status="reproduced",
                   after_status=(verify_runs[0]["status"] if verify_runs
                                 else "error"),
                   regression_status=(reg_runs[0]["status"] if reg_runs
                                      else None),
                   flaky=flaky, verified=verified, actor=actor,
                   at=_now_iso())
    _append_event(verdict)
    _log_task(case["task_id"],
              "Воспроизводитель: фикс %s — %s" %
              (diff_ref, "исправление подтверждено" if verified
               else "не подтверждено"))
    return verdict


# --- Создание кейса ---------------------------------------------------------------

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


def create_case(task_id: str, title: str, observed_behavior: str,
                expected_behavior: str, test: str,
                regression_glob: str = "", environment: str = "isolated",
                affected_version: str = "", code_refs=None,
                safety_constraints=None, actor: str = "owner",
                repo: str | None = None) -> dict:
    """Создать BugCase: описание бага + тест-артефакт; base_ref — HEAD
    репозитория на момент создания. Production-окружение отклоняется."""
    if not enabled():
        raise BugReproducerError("Воспроизводитель выключен "
                                 "(ASSISTANT_BUG_REPRODUCER_ENABLED)",
                                 code="disabled")
    if not t_exists(task_id):
        raise BugReproducerError("задача не найдена: %s" % task_id,
                                 code="unknown_task")
    title = str(title or "").strip()
    if not title:
        raise BugReproducerError("заголовок кейса обязателен", code="bad_title")
    if not str(test or "").strip():
        raise BugReproducerError("тест-артефакт обязателен", code="bad_test")
    test = str(test)
    if len(test.encode("utf-8")) > MAX_TEST_BYTES:
        raise BugReproducerError("тест слишком большой (> %d байт)"
                                 % MAX_TEST_BYTES, code="test_too_large")
    errs = _check_test_code(test)
    if errs:
        raise BugReproducerError("; ".join(errs), code="bad_test")
    environment = str(environment or "isolated").strip().lower()
    if _PROD_RE.search(environment):
        raise BugReproducerError("воспроизведение на production запрещено",
                                 code="production_denied")
    if environment not in ENVIRONMENTS:
        raise BugReproducerError("environment — %s" % "|".join(ENVIRONMENTS),
                                 code="bad_environment")
    repo_root = _repo_root(repo)
    head = _git(["rev-parse", "HEAD"], cwd=repo_root)
    if head[0] != 0:
        raise BugReproducerError("не удалось определить HEAD репозитория",
                                 code="git_error")
    case_id = "bug-%s" % uuid.uuid4().hex[:12]
    case_dir = config.META / CASES_DIR / case_id
    case_dir.mkdir(parents=True, exist_ok=True)
    test_path = case_dir / "test_repro.py"
    test_path.write_text(test, encoding="utf-8")
    row = dict(event="case_created", case_id=case_id,
               schema_version=SCHEMA_VERSION,
               task_id=str(task_id), title=title,
               observed_behavior=str(observed_behavior or "")[:2000],
               expected_behavior=str(expected_behavior or "")[:2000],
               repro_environment=environment,
               affected_version=str(affected_version or "")[:100],
               code_refs=[str(x) for x in (code_refs or [])][:10],
               safety_constraints=[str(x) for x in (safety_constraints or [])][:10],
               regression_glob=str(regression_glob or "").strip()[:300],
               test_file=str(test_path), base_ref=head[1].strip()[:40],
               actor=str(actor or "owner"), created_at=_now_iso(),
               status="created")
    _append_event(row)
    _log_task(task_id, "Воспроизводитель: создан кейс %s — %s" % (case_id, title))
    st = case_state(case_id)
    assert st is not None
    return st


def report(task_id: str) -> dict:
    """Сводка для UI: кейсы задачи, прогоны, верификации."""
    cases = cases_list(task_id)
    summary = dict(cases=len(cases), reproduced=0, not_reproduced=0,
                   verified=0, inconclusive=0)
    for c in cases:
        repro = [r for r in c.get("runs", []) if r.get("phase") == "repro"]
        if any(r.get("status") == "reproduced" for r in repro):
            summary["reproduced"] += 1
        elif any(r.get("status") == "inconclusive" for r in repro):
            summary["inconclusive"] += 1
        else:
            summary["not_reproduced"] += 1
        if any(v.get("verified") for v in c.get("verifications", [])):
            summary["verified"] += 1
    return dict(task_id=task_id, summary=summary, cases=cases)
