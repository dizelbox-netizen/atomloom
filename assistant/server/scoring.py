from datetime import date, datetime, timedelta, timezone


_IMPORTANCE = {"low": 0.2, "normal": 0.5, "high": 1.0, "unknown": 0.35}
_PUSH_TAGS = {"чатзон", "ответ", "срочно", "верх", "важное", "жду", "email", "jit"}


def _deadline(task: dict) -> tuple[float, list[str]]:
    urgency = task.get("urgency") or ""
    if urgency == "soon":
        return 0.5, ["скоро"]
    if urgency.startswith("due:"):
        raw = urgency.split(":", 1)[1].strip()
        try:
            due = date.fromisoformat(raw[:10])
        except ValueError:
            return 0.3, ["дедлайн"]
        days = (due - date.today()).days
        if days < 0:
            return 1.0, ["дедлайн прошёл"]
        if days == 0:
            return 1.0, ["дедлайн сегодня"]
        if days == 1:
            return 0.95, ["дедлайн завтра"]
        if days <= 3:
            return 0.7, [f"дедлайн через {days} дн"]
        if days <= 7:
            return 0.5, [f"дедлайн через {days} дн"]
        return 0.3, ["дедлайн"]
    return 0.0, []


def _importance(task: dict) -> tuple[float, list[str]]:
    key = (task.get("importance") or "unknown").lower()
    if key in _IMPORTANCE and key != "unknown":
        note = {"high": "важно", "normal": "средне", "low": ""}[key]
        return _IMPORTANCE[key], [note]
    return _IMPORTANCE["unknown"], []


def _age(task: dict) -> float:
    raw = task.get("created")
    if not raw:
        return 0.0
    try:
        created = datetime.fromisoformat(str(raw))
    except ValueError:
        return 0.0
    if created.tzinfo is None:
        created = created.replace(tzinfo=timezone.utc)
    days = (datetime.now(timezone.utc) - created).total_seconds() / 86400
    return min(1.0, max(0.0, days / 14))


def _push(task: dict) -> tuple[float, list[str]]:
    tags = set(task.get("tags") or [])
    matched = tags & _PUSH_TAGS
    score = 0.15 + 0.25 * (1 if matched else 0)
    notes = list(matched)
    if task.get("blocked_by"):
        score -= 0.3
        notes.append("ждёт другие задачи")
    if task.get("blocks"):
        score += 0.2
        notes.append("блокирует другие")
    return max(0.0, score), notes


def compute_score(task: dict) -> tuple[float, str]:
    d, d_notes = _deadline(task)
    i, i_notes = _importance(task)
    a = _age(task)
    p, p_notes = _push(task)
    priority = round((0.4 * d + 0.25 * i + 0.15 * a + 0.2 * p) * 5, 2)
    parts = [n for n in (*d_notes, *i_notes, *p_notes) if n]
    reason = "; ".join(parts) if parts else "обычная задача"
    return priority, reason
