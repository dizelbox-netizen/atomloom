"""Ревизор ненужной работы (промпт 29/30, задача T1515).

Read-only анализ очереди, скиллов и скриптов: дубли задач, устаревшие
задачи, избыточные скиллы, повторные неудачные проверки, неиспользуемые
скрипты. Каждый кандидат — WasteFinding со статусом "proposed"; НИЧЕГО не
удаляется и не объединяется автоматически (решение за владельцем через
OptimizationDecision, dry run — preview без мутаций файлов).

Хранилище — state/optimization/ (findings.json + decisions.jsonl).
Параллельного источника истины нет: реестры строятся на лету из
store.list_tasks()/store.list_skills() и файловой системы; дедуп находок —
по key (kind + refs), как _add_or_bump в improve.py.

Классификаторы (WASTE_KINDS):
- duplicate-task         — похожие открытые задачи (Jaccard по словам);
- stale-task             — открытая задача без обновлений дольше STALE_DAYS;
- redundant-skill        — похожие скиллы или дубль расписания;
- repeated-failing-check — много неудачных попыток (attempts/agent_fail_at);
- unused-script          — скрипт без статических ссылок (динамические
                           ссылки — неопределённость, честно в evidence);
- excess-tool-calls, oversized-context — вне MVP (нет телеметрии прогона).

Механизм исключений: отклонённое предложение (dismiss/merge_later)
подавляется до revisit_if — повторный analyze его не пересоздаёт,
после revisit_if предлагается снова.
"""
from __future__ import annotations

import functools
import hashlib
import json
import os
import re
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"

WASTE_KINDS = ("duplicate-task", "stale-task", "redundant-skill",
               "repeated-failing-check", "unused-script",
               "excess-tool-calls", "oversized-context")
ACTIONS = ("keep", "merge", "archive", "disable", "review")
RISKS = ("low", "medium", "high")
STATUSES = ("proposed", "dismissed", "approved", "stale")
DECISIONS = ("keep", "merge_later", "dismiss", "approve")

STALE_DAYS = 30
FAIL_ATTEMPTS = 5
SIMILAR_THRESHOLD = 0.6
# подавление отклонённого предложения: на сколько дней спрятать revisit_if
DEFAULT_REVISIT_DAYS = {"dismiss": 90, "merge_later": 30}
_RISK_ORDER = {"high": 0, "medium": 1, "low": 2}

_MAX_EVIDENCE = 10
_ACTIVE_STATUSES = ("open", "in_progress")

_LOCK = threading.RLock()

# каталоги ссылочного анализа: под ROOT и под state
_ROOT_REF_DIRS = ("docs", "tests", "server", "web/src")
_STATE_REF_DIRS = ("tasks", "skills", "knowledge")
_REF_SUFFIXES = (".md", ".py", ".ts", ".tsx", ".sh", ".json", ".yml",
                 ".yaml", ".txt", ".toml", ".cfg", ".html", ".css")


def _now() -> datetime:
    return datetime.now(timezone.utc)


def _iso(dt: datetime) -> str:
    return store.fmt_dt(dt)


def _parse_dt(value):
    if not value:
        return None
    try:
        return store.parse_dt(str(value))
    except (ValueError, TypeError):
        return None


def _locked(func):
    @functools.wraps(func)
    def wrapped(*args, **kwargs):
        with _LOCK:
            return func(*args, **kwargs)
    return wrapped


# --- сходство ----------------------------------------------------------------

_WORD_RE = re.compile(r"[a-zа-яё0-9]+")


def _tokens(text) -> set:
    """Нормализованные слова текста (длина > 2) для сравнения."""
    return set(w for w in _WORD_RE.findall(str(text or "").lower()) if len(w) > 2)


def _jaccard(a: set, b: set) -> float:
    if not a or not b:
        return 0.0
    inter = len(a & b)
    if not inter:
        return 0.0
    return inter / len(a | b)


# токены, встречающиеся в большинстве задач (общие шаблоны постановок —
# «СТОП-УСЛОВИЕ», промпт-болванки), не могут быть признаком дублирования
_COMMON_SHARE = 0.5


def _common_tokens(tasks: list) -> set:
    df: dict = {}
    for t in tasks:
        for w in _tokens((t.get("title") or "") + " "
                         + str(t.get("text") or "")[:500]):
            df[w] = df.get(w, 0) + 1
    # фильтр осмыслен только на заметной выборке: на 2-3 задачах общие
    # слова вычтут и реальные признаки сходства (тесты, малые инсталляции)
    if len(tasks) < 10:
        return set()
    share = _COMMON_SHARE * len(tasks)
    return set(w for w, c in df.items() if c > share)


def _task_similarity(a: dict, b: dict, common: set | None = None) -> float:
    stop = common or set()
    ta = (_tokens(a.get("title") or "")
          | _tokens(" ".join(a.get("tags") or []))
          | _tokens(str(a.get("text") or "")[:500])) - stop
    tb = (_tokens(b.get("title") or "")
          | _tokens(" ".join(b.get("tags") or []))
          | _tokens(str(b.get("text") or "")[:500])) - stop
    return _jaccard(ta, tb)


def _skill_similarity(a: dict, b: dict) -> float:
    ta = _tokens(a.get("title") or "") | _tokens(" ".join(a.get("tags") or []))
    tb = _tokens(b.get("title") or "") | _tokens(" ".join(b.get("tags") or []))
    return _jaccard(ta, tb)


# --- реестры -----------------------------------------------------------------

def build_registry() -> dict:
    """Реестр активных объектов БЕЗ записи состояния: задачи, скиллы,
    плановые повторы, скрипты."""
    tasks = store.list_tasks()
    active = [t for t in tasks if t.get("status") in _ACTIVE_STATUSES]
    skills = store.list_skills()
    scheduled = [s for s in skills
                 if s.get("run_mode") == "schedule" and s.get("schedule")
                 and s.get("enabled") is not False]
    return dict(tasks=tasks, active_tasks=active, skills=skills,
                scheduled=scheduled, scripts=_list_scripts())


# исполняемые расширения: кандидаты в «скрипты» (данные .json/.pdf/.csv
# и т.п. скриптами не считаются — иначе шум в unused-script)
_EXEC_SUFFIXES = (".sh", ".py", ".js", ".mjs", ".cjs", ".ts", ".rb", ".pl",
                  ".scpt", ".command", ".zsh", ".bash", ".ksh")


def _is_script_file(p: Path) -> bool:
    if p.suffix in _EXEC_SUFFIXES:
        return True
    return p.suffix == "" and os.access(str(p), os.X_OK)


def _list_scripts() -> list:
    """Скрипты: state/skills/<имя>/scripts/ и репозиторный scripts/.
    Каталоги node_modules/__pycache__ не индексируются; данные (json/pdf)
    и не-исполняемые файлы пропускаются."""
    out: list = []
    roots = []
    if config.SKILLS.exists():
        for d in sorted(config.SKILLS.iterdir()):
            sd = d / "scripts"
            if sd.is_dir():
                roots.append(sd)
    root_scripts = config.ROOT / "scripts"
    if root_scripts.is_dir():
        roots.append(root_scripts)
    for root in roots:
        for p in sorted(root.rglob("*")):
            if (p.is_file() and _is_script_file(p)
                    and "__pycache__" not in p.parts
                    and "node_modules" not in p.parts):
                out.append(p)
    return out


def _ref_label(p: Path) -> str:
    s = str(p)
    if s.startswith(str(config.ROOT)):
        return "repo:" + str(p.relative_to(config.ROOT))
    return "state:" + p.name


def scan_references(registry: dict) -> list:
    """Статический индекс ссылок: список {where, ref, path, active}.
    active=True — упоминание в файле задачи in_progress (живой прогон).
    Динамические ссылки (launchd/cron) вне репо: их отсутствие в индексе
    не доказывает неиспользование — помечается неопределённостью."""
    script_names = set(p.name for p in registry["scripts"])
    active_ids = set(t.get("id") for t in registry["active_tasks"]
                     if t.get("status") == "in_progress")
    tasks_dir = (config.STATE / "tasks").resolve()
    refs: list = []
    roots = [config.ROOT / d for d in _ROOT_REF_DIRS]
    roots += [config.STATE / d for d in _STATE_REF_DIRS]
    for root in roots:
        if not root.exists():
            continue
        root_label = ("repo:" + str(root.relative_to(config.ROOT))
                      if config.ROOT in root.parents or root == config.ROOT
                      else "state")

        for p in root.rglob("*"):
            if (not p.is_file() or p.suffix not in _REF_SUFFIXES
                    or "__pycache__" in p.parts or "node_modules" in p.parts):
                continue
            if p in registry["scripts"]:
                continue  # сам файл скрипта — не ссылка на него
            try:
                text = p.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            hits = sorted(n for n in script_names if n in text)
            if not hits:
                continue
            is_active = p.resolve().parent == tasks_dir and p.stem in active_ids
            rel = root_label + ":" + str(p.relative_to(root))
            for n in hits:
                refs.append(dict(where=rel, ref=n, path=str(p),
                                 active=bool(is_active)))
    return refs


# --- находки -----------------------------------------------------------------

def _finding(kind: str, object_refs: list, evidence: list, proposed_action: str,
             risk: str, reason: str, expected_gain_basis: str,
             similar_refs=None, usage=None, last_execution="",
             dependencies=None) -> dict:
    """Свежая находка: стабильные id/key выводятся из kind + refs."""
    refs = sorted(str(r) for r in object_refs if str(r))
    digest = hashlib.sha1((kind + "|" + ",".join(refs)).encode("utf-8")).hexdigest()
    return dict(
        schema_version=SCHEMA_VERSION, id="wf-" + digest[:10],
        key=digest[:12], kind=kind, object_refs=refs,
        similar_refs=[str(r) for r in (similar_refs or [])],
        evidence=[str(e) for e in evidence if str(e)][:_MAX_EVIDENCE],
        usage=usage or {}, last_execution=str(last_execution or ""),
        dependencies=[str(d) for d in (dependencies or [])],
        risk=risk, proposed_action=proposed_action, status="proposed",
        reason=reason, expected_gain_basis=expected_gain_basis,
        revisit_if=None, created_at=_iso(_now()), updated_at=_iso(_now()),
        actor="system",
    )


def _find_duplicate_tasks(tasks: list) -> list:
    out = []
    common = _common_tokens(tasks)
    for i in range(len(tasks)):
        for j in range(i + 1, len(tasks)):
            a, b = tasks[i], tasks[j]
            # Общий шаблон постановки или требования ревью не делают
            # задачи дублями, если они посвящены разным объектам.
            titles = [_tokens(t.get("title")) for t in (a, b)]
            if all(titles) and _jaccard(*titles) < 0.25:
                continue
            sim = _task_similarity(a, b, common)
            if sim < SIMILAR_THRESHOLD:
                continue
            owners = set(str(x.get("owner") or "") for x in (a, b)) - {""}
            if len(owners) > 1:
                # разные владельцы: объединение ТОЛЬКО вручную, никогда не авто
                action, risk = "review", "high"
                reason = ("похожие задачи разных владельцев — "
                          "автообъединение запрещено, решение за владельцем")
            else:
                action, risk = "review", "medium"
                reason = "похожие открытые задачи — кандидат на объединение"
            out.append(_finding(
                "duplicate-task", [a["id"], b["id"]],
                evidence=["сходство %.2f (порог %s)" % (sim, SIMILAR_THRESHOLD),
                          "%s: %s" % (a["id"], a.get("title") or a["id"]),
                          "%s: %s" % (b["id"], b.get("title") or b["id"])],
                proposed_action=action, risk=risk, reason=reason,
                expected_gain_basis="2 похожие активные задачи — одна может быть закрыта или объединена",
                similar_refs=[a["id"], b["id"]],
                usage=dict(owners=sorted(owners)),
                dependencies=["автообъединение отсутствует: ссылки на задачи не проверяются анализом"]))
    return out


def _find_stale_tasks(tasks: list, now: datetime) -> list:
    out = []
    horizon = now - timedelta(days=STALE_DAYS)
    for t in tasks:
        if t.get("status") != "open":
            continue
        upd = _parse_dt(t.get("updated") or t.get("created"))
        if not upd or upd > horizon:
            continue
        days = (now - upd).days
        out.append(_finding(
            "stale-task", [t["id"]],
            evidence=["статус open, без обновлений %d дн." % days,
                      "создана: %s" % (t.get("created") or "?"),
                      "обновлена: %s" % (t.get("updated") or "?")],
            proposed_action="archive", risk="low",
            reason="открытая задача без обновлений дольше %d дней" % STALE_DAYS,
            expected_gain_basis="задача не двигается %d дн. — чистка списка очереди" % days,
            usage=dict(status=t.get("status"), attempts=t.get("attempts")),
            last_execution=t.get("updated") or ""))
    return out


def _find_repeated_failures(tasks: list) -> list:
    out = []
    for t in tasks:
        if t.get("status") not in _ACTIVE_STATUSES:
            continue
        attempts = int(t.get("attempts") or 0)
        fails = t.get("agent_fail_at") or {}
        if attempts < FAIL_ATTEMPTS:
            continue
        agents = ", ".join(sorted(fails)) or "?"
        out.append(_finding(
            "repeated-failing-check", [t["id"]],
            evidence=["запусков: %d (порог %d)" % (attempts, FAIL_ATTEMPTS),
                      "агенты с провалами: %s" % agents],
            proposed_action="review", risk="medium",
            reason="задача всё ещё открыта после нескольких запусков",
            expected_gain_basis="Сверьте ошибки последних запусков перед следующим повтором.",
            usage=dict(attempts=attempts, status=t.get("status"))))
    return out


def _find_redundant_skills(skills: list) -> list:
    out = []
    for i in range(len(skills)):
        for j in range(i + 1, len(skills)):
            a, b = skills[i], skills[j]
            sim = _skill_similarity(a, b)
            same_schedule = (a.get("run_mode") == "schedule"
                             and b.get("run_mode") == "schedule"
                             and a.get("schedule")
                             and a.get("schedule") == b.get("schedule"))
            if sim < SIMILAR_THRESHOLD and not same_schedule:
                continue
            signal = ("одинаковое расписание: %s" % a.get("schedule")
                      if same_schedule and sim < SIMILAR_THRESHOLD
                      else "сходство %.2f" % sim)
            out.append(_finding(
                "redundant-skill", [a["name"], b["name"]],
                evidence=[signal,
                          "%s: запусков %s" % (a["name"], a.get("runs", 0)),
                          "%s: запусков %s" % (b["name"], b.get("runs", 0))],
                proposed_action="merge", risk="medium",
                reason="два скилла покрывают одну область или дублируют расписание",
                expected_gain_basis="один из двух скиллов можно объединить или выключить",
                similar_refs=[a["name"], b["name"]],
                usage=dict(runs_a=a.get("runs", 0), runs_b=b.get("runs", 0)),
                last_execution=a.get("last") or b.get("last") or ""))
    return out


def _find_unused_scripts(registry: dict, refs: list) -> list:
    out = []
    hits_by_name: dict = {}
    for r in refs:
        hits_by_name.setdefault(r["ref"], []).append(r)
    for p in registry["scripts"]:
        name = p.name
        hits = hits_by_name.get(name, [])
        active_hits = [h for h in hits if h.get("active")]
        in_skill = config.SKILLS in p.parents
        zone = "skill" if in_skill else "repo"
        # архив одноразовых скриптов прошлых задач: исторические артефакты
        # инцидентов — к удалению не предлагаются без решения владельца
        in_archive = "archive" in p.parts
        if in_archive:
            zone = "archive"
        if active_hits:
            # активный запуск: НЕ предлагается к удалению — предупреждение
            out.append(_finding(
                "unused-script", [str(p)],
                evidence=["упомянут в активной задаче: %s" % active_hits[0]["where"],
                          "динамические ссылки (launchd/cron) вне репо — неопределённость"],
                proposed_action="keep", risk="high",
                reason="скрипт с активным запуском — к удалению не предлагается (предупреждение)",
                expected_gain_basis="нет: скрипт используется",
                usage=dict(zone=zone, active_refs=len(active_hits), total_refs=len(hits)),
                dependencies=[h["where"] for h in active_hits[:5]]))
            continue
        if hits:
            continue  # есть статические ссылки — не неиспользуемый
        out.append(_finding(
            "unused-script", [str(p)],
            evidence=["нет статических ссылок в задачах, скиллах, docs, tests, server, web/src",
                      "динамические ссылки (launchd/cron) вне репо — неопределённость, проверить перед удалением"],
            proposed_action=("review" if zone != "skill" else "disable"),
            risk="medium",
            reason=("скрипт из архива одноразовых задач без ссылок — "
                    "исторический артефакт; решение за владельцем"
                    if zone == "archive"
                    else "скрипт без найденных ссылок — кандидат на вывод из работы"),
            expected_gain_basis="мертвый файл: поддержка и чтение без использования",
            usage=dict(zone=zone, active_refs=0, total_refs=0),
            dependencies=[]))
    return out


# --- хранилище ---------------------------------------------------------------

def _findings_path() -> Path:
    config.OPTIMIZATION.mkdir(parents=True, exist_ok=True)
    return config.OPTIMIZATION / "findings.json"


def _decisions_path() -> Path:
    config.OPTIMIZATION.mkdir(parents=True, exist_ok=True)
    return config.OPTIMIZATION / "decisions.jsonl"


def load_findings() -> list:
    p = _findings_path()
    if not p.exists():
        return []
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
        return data if isinstance(data, list) else []
    except (json.JSONDecodeError, OSError):
        return []


def _save_findings(items: list) -> None:
    p = _findings_path()
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(items, ensure_ascii=False, indent=1) + "\n",
                   encoding="utf-8")
    tmp.replace(p)


def _append_decision(decision: dict) -> None:
    with _decisions_path().open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(decision, ensure_ascii=False) + "\n")


def list_decisions(finding_id: str) -> list:
    """История решений по находке (OptimizationDecision)."""
    out = []
    p = _decisions_path()
    if not p.exists():
        return out
    for line in p.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            d = json.loads(line)
        except json.JSONDecodeError:
            continue
        if d.get("finding_id") == finding_id:
            out.append(d)
    return out


_QUEUE_KINDS = {"duplicate-task", "stale-task", "repeated-failing-check"}


def _queue_findings(tasks: list, now: datetime) -> list:
    active = [t for t in tasks if t.get("status") in _ACTIVE_STATUSES]
    fresh = (_find_duplicate_tasks(active) + _find_stale_tasks(active, now)
             + _find_repeated_failures(active))
    names = {t["id"]: str(t.get("title") or t.get("text") or "").split("\n")[0][:150]
             for t in active}
    for item in fresh:
        item["usage"]["titles"] = {tid: names[tid] for tid in item["object_refs"]}
    return fresh


def _live_findings(saved: list) -> list:
    """Пересчитать очередь без записи. История решений сохраняет приоритет."""
    now = _now()
    fresh = _queue_findings(store.list_tasks(queue_order=False), now)
    current = {item["id"]: item for item in fresh}
    out = []
    for old in saved:
        if old["kind"] not in _QUEUE_KINDS:
            out.append(old)
            continue
        item = current.pop(old["id"], None)
        revisit = _parse_dt(old.get("revisit_if"))
        if old["status"] == "approved" or (old["status"] == "dismissed" and revisit and revisit > now):
            out.append(old)
        elif item:
            out.append(dict(item, created_at=old["created_at"]))
        else:
            out.append(dict(old, status="stale"))
    return out + list(current.values())


def list_findings(kind=None, status=None, *, live=False) -> list:
    if kind and kind not in WASTE_KINDS:
        raise ValueError("неизвестный kind: %r" % (kind,))
    if status and status not in STATUSES:
        raise ValueError("неизвестный status: %r" % (status,))
    items = load_findings()
    if live:
        items = _live_findings(items)
    if kind:
        items = [f for f in items if f.get("kind") == kind]
    if status:
        items = [f for f in items if f.get("status") == status]
    items.sort(key=lambda f: (_RISK_ORDER.get(f.get("risk"), 9),
                              f.get("kind") or "", f.get("id") or ""))
    return items


# --- analyze / decision / preview --------------------------------------------

_REFRESH_FIELDS = ("evidence", "usage", "last_execution", "risk", "reason",
                   "expected_gain_basis", "similar_refs")


@_locked
def analyze(now=None, actor: str = "system") -> dict:
    """Read-only прогон: реестр + классификаторы, upsert находок по key.
    Отклонённое (dismissed) до revisit_if подавляется, после — возвращается.
    Состояние задач/скиллов/скриптов не меняет."""
    now = now or _now()
    registry = build_registry()
    refs = scan_references(registry)
    fresh = _queue_findings(registry["tasks"], now)
    fresh += _find_redundant_skills(registry["skills"])
    fresh += _find_unused_scripts(registry, refs)
    existing = load_findings()
    by_key = dict((f["key"], f) for f in existing)
    out = list(existing)
    created = updated = suppressed = 0
    fresh_keys = set()
    for f in fresh:
        fresh_keys.add(f["key"])
    # сигнал исчез (объект удалён/починен/изменился): proposed-находка
    # помечается stale — в UI не висит мёртвым кандидатом
    for ex in out:
        if (ex.get("status") == "proposed"
                and ex.get("key") not in fresh_keys):
            ex["status"] = "stale"
            ex["updated_at"] = _iso(now)
    for f in fresh:
        ex = by_key.get(f["key"])
        if ex:
            if ex.get("status") == "stale":
                ex["status"] = "proposed"
            if ex.get("status") == "dismissed":
                rv = _parse_dt(ex.get("revisit_if"))
                if rv and now < rv:
                    suppressed += 1
                    continue
                # срок revisit истёк — предложение возвращается владельцу
                ex["status"] = "proposed"
                ex["revisit_if"] = None
            for k in _REFRESH_FIELDS:
                if f.get(k):
                    ex[k] = f[k]
            ex["updated_at"] = _iso(now)
            updated += 1
        else:
            out.append(f)
            by_key[f["key"]] = f
            created += 1
    _save_findings(out)
    by_kind: dict = {}
    for f in fresh:
        by_kind[f["kind"]] = by_kind.get(f["kind"], 0) + 1
    return dict(schema_version=SCHEMA_VERSION, at=_iso(now), actor=actor,
                created=created, updated=updated, suppressed=suppressed,
                by_kind=by_kind, total=len(out))


@_locked
def decide(finding_id: str, decision: str, actor: str = "owner",
           reason: str = "", revisit_if=None) -> dict:
    """Решение владельца по находке. Автоисполнения нет: меняется только
    статус находки и пишется OptimizationDecision в историю."""
    if decision not in DECISIONS:
        raise ValueError("неизвестное решение: %r (допустимо: %s)"
                         % (decision, ", ".join(DECISIONS)))
    if revisit_if and not _parse_dt(revisit_if):
        raise ValueError("некорректный revisit_if: %r" % (revisit_if,))
    findings = load_findings()
    # Новые предложения текущей очереди существуют до решения только в памяти.
    current = next((i for i in _live_findings(findings) if i["id"] == finding_id), None)
    if current is None or current["status"] == "stale":
        raise KeyError(finding_id)
    findings = [f for f in findings if f["id"] != finding_id] + [current]
    for f in findings:
        if f.get("id") != finding_id:
            continue
        now = _now()
        approved_action = str(f.get("proposed_action") or "review")
        if decision == "keep":
            f["status"] = "approved"
            approved_action = "keep"
            f["revisit_if"] = None
        elif decision == "merge_later":
            f["status"] = "dismissed"
            approved_action = "merge"
            f["revisit_if"] = revisit_if or _iso(
                now + timedelta(days=DEFAULT_REVISIT_DAYS["merge_later"]))
        elif decision == "dismiss":
            f["status"] = "dismissed"
            f["revisit_if"] = revisit_if or _iso(
                now + timedelta(days=DEFAULT_REVISIT_DAYS["dismiss"]))
        else:  # approve
            f["status"] = "approved"
            f["revisit_if"] = None
        f["actor"] = actor
        f["updated_at"] = _iso(now)
        _append_decision(dict(finding_id=finding_id, actor=actor,
                              reason=str(reason or ""),
                              approved_action=approved_action,
                              at=_iso(now), decision=decision))
        _save_findings(findings)
        return dict(f)
    raise KeyError(finding_id)


def _object_kind(ref: str) -> str:
    s = str(ref)
    if "/" not in s and s.endswith(".md"):
        return "skill"
    if "/" in s and s.endswith((".sh", ".py")):
        return "script"
    return "task"


def preview(finding_id: str) -> dict:
    """Dry run: affected resources + план отката. ФАЙЛЫ И СОСТОЯНИЕ НЕ МЕНЯЕТ.
    Применение в MVP не автоматизировано (assistant-013: мутации — по явному
    решению владельца); preview описывает план и откат."""
    findings = _live_findings(load_findings())
    f = next((x for x in findings if x.get("id") == finding_id), None)
    if not f:
        raise KeyError(finding_id)
    action = str(f.get("proposed_action") or "review")
    affected, rollback = [], []
    for ref in f.get("object_refs") or []:
        kind = _object_kind(ref)
        affected.append(dict(ref=str(ref), kind=kind))
        if kind == "task" and action == "archive":
            rollback.append(dict(
                ref=str(ref),
                step="вернуть задачу: PATCH /api/tasks/<id> status=open — "
                     "store сам вернёт прежний статус из archived_from"))
        elif kind == "skill":
            rollback.append(dict(
                ref=str(ref),
                step="вернуть навык: PATCH /api/skills/<имя> enabled=true"))
        else:
            rollback.append(dict(
                ref=str(ref),
                step="объект не изменяется анализом; при применении — "
                     "восстановление из git/журнала задачи"))
    return dict(schema_version=SCHEMA_VERSION, finding_id=finding_id,
                proposed_action=action, affected=affected, rollback=rollback,
                warnings=list(f.get("evidence") or []), executable=False,
                note="dry run: ничего не изменено; применение — отдельным "
                     "решением владельца (assistant-013)")
