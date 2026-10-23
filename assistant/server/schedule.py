"""Расписания задач: cron-подобное и интервал.

Форматы:
- расписание (повторяющаяся задача): cron-строка из 5 полей
  `min hour dom month dow` — поддерживаются `*`, `*/n`, `a,b`, `a-b` и числа.
- фоновый процесс: интервал в секундах (integer).
"""

from __future__ import annotations

from dataclasses import dataclass
from datetime import datetime, timedelta, timezone


@dataclass(frozen=True)
class Fields:
    minute: set[int]
    hour: set[int]
    day: set[int]
    month: set[int]
    weekday: set[int]


def _parse_field(spec: str, lo: int, hi: int) -> set[int]:
    values: set[int] = set()
    for part in spec.split(","):
        part = part.strip()
        if not part:
            continue
        if part == "*":
            values.update(range(lo, hi + 1))
            continue
        if part.startswith("*/"):
            step = int(part[2:])
            values.update(range(lo, hi + 1, step))
            continue
        if "-" in part:
            a, b = (int(x) for x in part.split("-", 1))
            values.update(range(a, b + 1))
            continue
        values.add(int(part))
    return {v for v in values if lo <= v <= hi}


def parse_cron(expr: str) -> Fields:
    parts = [p.strip() for p in expr.split()]
    if len(parts) != 5:
        raise ValueError(f"cron должен состоять из 5 полей: {expr!r}")
    minute, hour, day, month, weekday = parts
    # день недели: 0 = воскресенье
    return Fields(
        minute=_parse_field(minute, 0, 59),
        hour=_parse_field(hour, 0, 23),
        day=_parse_field(day, 1, 31),
        month=_parse_field(month, 1, 12),
        weekday=_parse_field(weekday, 0, 6),
    )


def _matches(f: Fields, dt: datetime) -> bool:
    dow = dt.weekday() + 1  # 1 = понедельник … 7 = воскресенье
    cron_dow = dow % 7  # 0 = воскресенье (как в cron)
    return (
        dt.minute in f.minute
        and dt.hour in f.hour
        and dt.day in f.day
        and dt.month in f.month
        and cron_dow in f.weekday
    )


def next_cron(f: Fields, after: datetime) -> datetime:
    """Ближайший момент после `after`, когда cron-выражение истинно
    (поиск перебором на глубину до 5 лет)."""
    cur = after.replace(second=0, microsecond=0) + timedelta(minutes=1)
    limit = after + timedelta(days=365 * 5)
    while cur <= limit:
        if _matches(f, cur):
            return cur
        cur += timedelta(minutes=1)
    raise ValueError("cron: ближайшее срабатывание за 5 лет не найдено")


def cron_expr_valid(expr: str) -> bool:
    try:
        parse_cron(expr)
        return True
    except ValueError:
        return False


# --- Человекочитаемые расписания (T030) --------------------------------------
# «каждый день в 10:00», «по будням в 09:30», «каждые 2 часа» и т.п. ->
# канонический формат (cron из 5 полей или интервал в секундах).

_DAYS_RU = {
    "пн": 1, "понедельник": 1, "понедельникам": 1,
    "вт": 2, "вторник": 2, "вторникам": 2,
    "ср": 3, "среда": 3, "средам": 3,
    "чт": 4, "четверг": 4, "четвергам": 4,
    "пт": 5, "пятница": 5, "пятницам": 5,
    "сб": 6, "суббота": 6, "субботу": 6, "субботам": 6,
    "вс": 7, "воскресенье": 7, "воскресеньям": 7,
}
_WEEKDAYS = {1, 2, 3, 4, 5}
_WEEKEND = {6, 7}


def _fmt_dow(days: set[int]) -> str:
    """Список дней недели -> cron dow (0=воскресенье): «по будням» -> 1-5,
    выходные -> 0,6, иначе «1,3,5»."""
    if days == _WEEKDAYS:
        return "1-5"
    if days == _WEEKEND:
        return "0,6"
    return ",".join(str(x) for x in sorted(days))


def _parse_hm(s: str) -> tuple[int, int] | None:
    """«10:00», «09:30», «10» (только час) -> (час, минута); иначе None."""
    s = s.strip().rstrip(".").lower()
    if ":" in s:
        h, m = s.split(":", 1)
        try:
            hh, mm = int(h), int(m)
        except ValueError:
            return None
        return (hh, mm) if 0 <= hh <= 23 and 0 <= mm <= 59 else None
    try:
        hh = int(s)
    except ValueError:
        return None
    return (hh, 0) if 0 <= hh <= 23 else None


def _grab_int(groups: tuple[str, ...]) -> int | None:
    for g in groups:
        if g:
            try:
                return int(g)
            except ValueError:
                return None
    return None


_INTERVAL_PATTERNS = [
    # (regex на строку целиком, множитель в секундах, default N)
    (r"раз\s+в\s+(\d+)\s*(сек|секунд)", 1, 1),
    (r"каждые?\s+(\d+)\s*(сек|секунд)", 1, 1),
    (r"раз\s+в\s+(\d+)\s*(мин|минут)", 60, 1),
    (r"каждые?\s+(\d+)\s*(мин|минут)", 60, 1),
    (r"раз\s+в\s+(\d+)\s*(час|часа|часов)", 3600, 1),
    (r"каждые?\s+(\d+)\s*(час|часа|часов)", 3600, 1),
    (r"^каждый\s+час$", 3600, 1),
    (r"^каждую?\s+минуту$", 60, 1),
    (r"раз\s+в\s+(\d+)\s*(день|дня|дней)", 86400, 1),
    (r"каждые?\s+(\d+)\s*(день|дня|дней)", 86400, 1),
]


def parse_human_schedule(text: str) -> str | None:
    """Расписание словами -> cron (5 полей) или интервал в секундах строкой.

    Понимает: «каждый день в 10:00», «ежедневно в 10:00», «в 10:00»,
    «каждый день», «каждые/раз в N часов|минут|секунд», «каждый час»,
    «по будням/в будни в 09:30», «по выходным в 12:00», «в пн/ср/пт в 18:00»
    (русские названия дней). Если не распознано — None."""
    import re as _re

    t = text.strip().lower()
    if not t:
        return None

    # Интервалы: каждые/раз в N секунд|минут|часов|дней
    for pat, mult, default in _INTERVAL_PATTERNS:
        m = _re.match(pat if not pat.startswith("^") else pat, t)
        if m:
            n = _grab_int(m.groups()) or default
            return str(n * mult) if n > 0 else None

    # Дни недели словами
    days: set[int] = set()
    for word, num in _DAYS_RU.items():
        if _re.search(rf"\b{word}\b", t):
            days.add(0 if num == 7 else num)
    if "будн" in t:
        days |= _WEEKDAYS
    if "выходн" in t:
        days |= _WEEKEND

    # Время: «в 10:00», «в 10», или просто «10:00», «09:30»
    hm = None
    mtime = _re.search(r"\bв\s+(\d{1,2}(?::\d{2})?)\b", t)
    if mtime:
        hm = _parse_hm(mtime.group(1))
    if hm is None:
        mtime2 = _re.search(r"\b(\d{1,2}:\d{2})\b", t)
        if mtime2:
            hm = _parse_hm(mtime2.group(1))

    # «каждый день» / «ежедневно»
    if _re.search(r"каждый\s+день|ежедневно|раз\s+в\s+день", t):
        return f"{hm[1] if hm else 0} {hm[0] if hm else 0} * * *"

    # «раз в неделю» (N не задано) — с днями или временем, иначе воскресенье
    if _re.search(r"раз\s+в\s+недел", t):
        dow = _fmt_dow(days) if days else ("0" if not hm else "*")
        return f"{hm[1] if hm else 0} {hm[0] if hm else 0} * * {dow}"

    if days:
        if hm:
            return f"{hm[1]} {hm[0]} * * {_fmt_dow(days)}"
        # «по будням» без времени — каждый день в 9:00 как разумное умолчание
        return "0 9 * * " + _fmt_dow(days)

    if hm:
        # «в 10:00» — каждый день в это время
        return f"{hm[1]} {hm[0]} * * *"

    return None


def parse_schedule(text: str) -> str | None:
    """Любой ввод расписания -> каноническое (cron 5 полей или секунды).

    Приоритет: готовый cron (5 полей) -> интервал в секундах (число) ->
    человекочитаемое словами. None — не распознано."""
    stxt = str(text or "").strip()
    if not stxt:
        return None
    if cron_expr_valid(stxt):
        return stxt
    if stxt.isdigit() and int(stxt) > 0:
        return stxt
    return parse_human_schedule(stxt)


def next_run(spec: str, after: datetime) -> datetime:
    """next_run по спецификации: либо cron-строка, либо интервал в секундах.

    Cron всегда означает локальное «настенное» время. Внутри ассистента время
    хранится в UTC, поэтому перед расчётом cron переводим его в локальную зону,
    а результат возвращаем обратно в UTC.
    """
    spec = spec.strip()
    if spec.isdigit() and int(spec) > 0:
        return after + timedelta(seconds=int(spec))
    local_after = after.astimezone()
    local_next = next_cron(parse_cron(spec), local_after)
    return local_next.astimezone(after.tzinfo or timezone.utc)


def human_schedule(spec: str) -> str:
    spec = spec.strip()
    if spec.isdigit() and int(spec) > 0:
        s = int(spec)
        if s % 3600 == 0:
            return f"каждые {s // 3600} ч"
        if s % 60 == 0:
            return f"каждые {s // 60} мин"
        return f"каждые {s} с"
    try:
        fields = parse_cron(spec)
        parts = []
        mins = sorted(fields.minute)
        hrs = sorted(fields.hour)
        if len(mins) <= 5:
            parts.append(f"мин: {','.join(map(str, mins))}")
        else:
            parts.append("каждая минута")
        if len(hrs) < 8 and hrs:
            parts.append(f"час: {','.join(map(str, hrs))}")
        elif hrs:
            parts.append("каждый час")
        if fields.day != set(range(1, 32)):
            parts.append(f"день: {sorted(fields.day)}")
        if fields.month != set(range(1, 13)):
            parts.append(f"мес: {sorted(fields.month)}")
        if fields.weekday != set(range(7)):
            parts.append(f"день-нед: {sorted(fields.weekday)}")
        return "cron(" + ", ".join(parts) + ")"
    except ValueError:
        return spec
