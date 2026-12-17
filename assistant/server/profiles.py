"""Agent Profiles (Фаза 4, T384): роли исполнителей поверх физических агентов.

Профиль описывает РОЛЬ (Analyst/Architect/Reviewer/...) и её требования:
нужные caps, предпочтительные harness-агенты, инструменты, ограничения и
требования безопасности. Физический агент (claude/codex/opencode/engine/
fastpath) НЕ привязывается к роли навсегда: профиль участвует в выборе
исполнителя как бонус при ранжировании, а требуемые caps уходят в needs
задачи (несовместимые агенты такую задачу просто не получат).

Хранение: state/meta/agent-profiles.json — оверрайды поверх встроенных
дефолтов. Отсутствующее поле оверрайда наследуется от дефолта.
"""
from __future__ import annotations

import json
import threading
from pathlib import Path

from server import agents, config, orchestrator

KNOWN_CAPS = ("bash", "web", "files", "mcp")
ADAPTERS = ("claude", "codex", "opencode", "engine", "fastpath")

_LOCK = threading.RLock()


def _profile(title, description, caps, preferred_agents=(), tools=(),
             constraints=(), prompt_hints="", approval_required=False):
    return dict(
        title=title,
        description=description,
        caps=list(caps),
        preferred_agents=list(preferred_agents),
        tools=list(tools),
        constraints=list(constraints),
        prompt_hints=prompt_hints,
        safety=dict(approval_required=bool(approval_required)),
    )


DEFAULT_PROFILES = dict(
    analyst=_profile(
        "System Analyst", "Анализ требований, декомпозиция, критерии приёмки",
        ("bash", "web", "files"),
        ("claude", "codex", "opencode"),
        prompt_hints="Формулируй требования структурированно: цель, "
                     "неопределённости, ограничения, критерии приёмки.",
    ),
    architect=_profile(
        "Architect", "Технический дизайн, компоненты, риски, план реализации",
        ("bash", "web", "files"),
        ("claude", "codex"),
        prompt_hints="Проектируй в терминах существующей архитектуры; "
                     "разделяй факты аудита и проектные решения.",
    ),
    developer=_profile(
        "Developer", "Реализация кода, тесты, миграции",
        ("bash", "web", "files", "mcp"),
        ("claude", "codex", "opencode"),
        prompt_hints="Работай эволюционно: не ломай обратную совместимость, "
                     "добавляй тесты вместе с кодом.",
    ),
    reviewer=_profile(
        "Code Reviewer", "Независимое ревью изменений и архитектуры",
        ("bash", "web", "files"),
        ("codex", "opencode", "claude"),
        prompt_hints="Ревью независимое: проверяй по коду и фактам, "
                     "не соглашайся с выводами автора без проверки.",
    ),
    tester=_profile(
        "Test Engineer", "Планирование и исполнение тестов, отчёт о дефектах",
        ("bash", "files"),
        ("codex", "opencode", "claude"),
        prompt_hints="Каждый дефект — с шагами воспроизведения и evidence.",
    ),
    security_reviewer=_profile(
        "Security Reviewer", "Анализ безопасности: секреты, права, инъекции",
        ("bash", "web", "files"),
        ("claude", "codex"),
        approval_required=True,
        prompt_hints="Особое внимание: секреты, внешние вызовы, обход "
                     "проверок безопасности. Опасные находки — владельцу.",
    ),
    incident_analyst=_profile(
        "Incident Analyst", "Расследование инцидентов: логи, метрики, RCA",
        ("bash", "web", "files", "mcp"),
        ("claude", "codex"),
        prompt_hints="Гипотезы сопоставляй с доказательствами (логи/метрики); "
                     "production не изменять без отдельной процедуры.",
    ),
    knowledge_curator=_profile(
        "Knowledge Curator", "Ведение знаний: подтверждение, актуализация",
        ("bash", "files", "web"),
        ("claude",),
        prompt_hints="Проверяй знания по первоисточникам; устаревшее помечай "
                     "stale, не удаляй без следов.",
    ),
)

_FIELDS = ("title", "description", "caps", "preferred_agents", "tools",
           "constraints", "prompt_hints", "safety")


def _path() -> Path:
    return config.META / "agent-profiles.json"


def _read_file() -> dict:
    try:
        data = json.loads(_path().read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return dict()
    return data.get("profiles") if isinstance(data, dict) else dict()


def read_all() -> dict:
    """Все профили: дефолты, поверх — оверрайды (по-полевое наследование)."""
    with _LOCK:
        merged = dict()
        for name, base in DEFAULT_PROFILES.items():
            merged[name] = dict(base)
        for name, over in _read_file().items():
            if not isinstance(over, dict):
                continue
            cur = merged.get(str(name)) or dict(_profile("", "", []))
            for f in _FIELDS:
                if f in over and over[f] is not None:
                    cur[f] = over[f]
            merged[str(name)] = cur
        return merged


def get(name) -> dict | None:
    if not str(name or "").strip():
        return None
    return read_all().get(str(name).strip())


def preferred(name) -> list:
    prof = get(name)
    if not prof:
        return []
    return [str(a) for a in (prof.get("preferred_agents") or [])]


def needs_for(name) -> list:
    """caps профиля как needs задачи (несовместимый агент не возьмёт)."""
    prof = get(name)
    if not prof:
        return []
    return [c for c in (prof.get("caps") or []) if c in KNOWN_CAPS]


def validate(name, prof) -> list:
    errors: list = []
    name = str(name or "").strip()
    if not name:
        errors.append("имя профиля не может быть пустым")
    elif name.lower() != name or any(ch.isspace() for ch in name):
        errors.append("имя профиля: нижний регистр, без пробелов")
    if not isinstance(prof, dict):
        return errors + ["профиль должен быть JSON-объектом"]
    for f in ("caps", "preferred_agents", "tools", "constraints"):
        if f in prof and not isinstance(prof[f], (list, tuple)):
            errors.append("%s: список" % f)
    for c in (prof.get("caps") or []):
        if c not in KNOWN_CAPS:
            errors.append("caps: неизвестная возможность %r (разрешены: %s)"
                          % (c, ", ".join(KNOWN_CAPS)))
    for a in (prof.get("preferred_agents") or []):
        if a not in ADAPTERS:
            errors.append("preferred_agents: неизвестный адаптер %r (есть: %s)"
                          % (a, ", ".join(ADAPTERS)))
    if "safety" in prof and not isinstance(prof["safety"], dict):
        errors.append("safety: объект (сейчас: approval_required: bool)")
    if "prompt_hints" in prof and not isinstance(prof["prompt_hints"], str):
        errors.append("prompt_hints: строка")
    return errors


def save(name, prof) -> dict:
    name = str(name or "").strip()
    errs = validate(name, prof)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        path = _path()
        path.parent.mkdir(parents=True, exist_ok=True)
        data = dict(profiles=dict())
        try:
            loaded = json.loads(path.read_text(encoding="utf-8"))
            if isinstance(loaded, dict) and isinstance(loaded.get("profiles"), dict):
                data = loaded
        except (OSError, ValueError):
            pass
        # кортежи JSON не умеет — нормализуем списки при сохранении
        clean = dict()
        for f in _FIELDS:
            if f in prof and prof[f] is not None:
                v = prof[f]
                clean[f] = list(v) if isinstance(v, tuple) else v
        data["profiles"][name] = clean
        tmp = path.with_suffix(".tmp")
        tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2,
                                  sort_keys=True), encoding="utf-8")
        tmp.replace(path)
    return read_all().get(name) or dict()


def delete(name) -> bool:
    name = str(name or "").strip()
    with _LOCK:
        path = _path()
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            return False
        overs = data.get("profiles")
        if not isinstance(overs, dict) or name not in overs:
            return False
        del overs[name]
        tmp = path.with_suffix(".tmp")
        tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2,
                                  sort_keys=True), encoding="utf-8")
        tmp.replace(path)
        return True


def pick_agent(name, exclude_disabled=True) -> str | None:
    """Подходящий физический агент под профиль: первый из preferred_agents,
    кто включён владельцем и покрывает caps профиля. None = ограничений нет
    (задача пойдёт в общую очередь с needs от профиля)."""
    prof = get(name)
    if not prof:
        return None
    need = set(prof.get("caps") or [])
    for a in preferred(name):
        if a not in ADAPTERS[:3]:
            continue  # engine/fastpath — не агенты очереди (первые три — claude/codex/opencode)
        if exclude_disabled and not agents.is_enabled(a):
            continue
        if need and not need <= orchestrator.caps_for(a):
            continue
        return a
    return None
