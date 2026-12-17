"""Снимок прибыли за месяц. Прогноз, тест и поступления никогда не суммируются."""
from __future__ import annotations

from datetime import datetime, timedelta, timezone
from decimal import Decimal, InvalidOperation

from server import goals


def amount(value, *, minimum=0) -> Decimal:
    try:
        number = Decimal(str(value))
        if (not number.is_finite() or not Decimal(str(minimum)) <= number <= 10**12
                or number.quantize(Decimal("0.01")) != number):
            raise ValueError
        return number
    except (InvalidOperation, ValueError):
        raise goals.GoalError("Нужна конечная сумма с точностью до копеек", "bad_amount")


def closed_month() -> str:
    return (datetime.now(timezone.utc).replace(day=1) - timedelta(days=1)).strftime("%Y-%m")


def evaluate(data, refs: list[str]) -> dict | None:
    if data is None:
        return None
    if not isinstance(data, dict) or data.get("basis") not in ("actual", "sandbox", "backtest"):
        raise goals.GoalError("Укажите тип измерения прибыли", "bad_economics")
    try:
        month = datetime.strptime(data["month"], "%Y-%m").replace(tzinfo=timezone.utc)
    except (KeyError, TypeError, ValueError):
        raise goals.GoalError("Месяц нужен в формате ГГГГ-ММ", "bad_economics")
    if month.strftime("%Y-%m") != data["month"] or month > datetime.now(timezone.utc):
        raise goals.GoalError("Месяц измерения некорректен", "bad_economics")
    if data["basis"] == "actual" and data["month"] >= datetime.now(timezone.utc).strftime("%Y-%m"):
        raise goals.GoalError("Для фактической прибыли нужен закрытый месяц", "bad_economics")
    source = data.get("ref")
    if source not in refs or source.startswith("task:"):
        raise goals.GoalError("Нужен источник финансового результата", "evidence_required")
    revenue, costs = amount(data.get("revenue")), amount(data.get("costs"))
    return dict(basis=data["basis"], month=data["month"], ref=source,
                revenue=float(revenue), costs=float(costs), net=float(revenue - costs))


def latest(history: list[dict]) -> dict:
    """Последняя сверка за один и тот же месяц заменяет предыдущую."""
    latest_by_basis = {}
    for e in history:
        row = e.get("economics")
        if row and row["month"] >= latest_by_basis.get(row["basis"], {}).get("month", ""):
            latest_by_basis[row["basis"]] = row
    return latest_by_basis
