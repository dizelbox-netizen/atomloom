from datetime import datetime

import pytest

from server.schedule import (
    cron_expr_valid,
    human_schedule,
    next_cron,
    next_run,
    parse_cron,
    parse_human_schedule,
    parse_schedule,
)


def test_next_cron_minute_interval():
    f = parse_cron("*/15 * * * *")
    after = datetime(2026, 10, 16, 10, 7)
    assert next_cron(f, after) == datetime(2026, 10, 16, 10, 15)


def test_next_cron_daily_at_9():
    f = parse_cron("0 9 * * *")
    after = datetime(2026, 10, 16, 9, 30)
    assert next_cron(f, after) == datetime(2026, 10, 17, 9, 0)


def test_next_cron_weekday():
    # пн-пт (1-5 в cron = понедельник-пятница). 2026-10-16 — пятница.
    f = parse_cron("30 8 * * 1-5")
    after = datetime(2026, 10, 16, 8, 30)
    assert next_cron(f, after) == datetime(2026, 10, 19, 8, 30)


def test_next_run_interval_seconds():
    after = datetime(2026, 10, 16, 10, 0, 15)
    assert next_run("3600", after) == datetime(2026, 10, 16, 11, 0, 15)


def test_valid_and_invalid_cron():
    assert cron_expr_valid("*/5 * * * *")
    assert not cron_expr_valid("не cron")


def test_human_schedule_interval():
    assert "5 мин" in human_schedule("300")
    assert "1 ч" in human_schedule("3600")


def test_human_schedule_cron():
    s = human_schedule("0 9 * * *")
    assert "час: 9" in s and "мин: 0" in s


# --- T030: человекочитаемые расписания (свободный ввод) ----------------------


def test_human_schedule_daily_at():
    assert parse_human_schedule("каждый день в 10:00") == "0 10 * * *"
    assert parse_human_schedule("ежедневно в 09:30") == "30 9 * * *"


def test_human_schedule_time_only():
    assert parse_human_schedule("в 18:00") == "0 18 * * *"
    assert parse_human_schedule("в 9") == "0 9 * * *"


def test_human_schedule_daily_default():
    assert parse_human_schedule("каждый день") == "0 0 * * *"


def test_human_schedule_intervals():
    assert parse_human_schedule("каждый час") == "3600"
    assert parse_human_schedule("каждые 2 часа") == "7200"
    assert parse_human_schedule("раз в 30 минут") == "1800"
    assert parse_human_schedule("каждые 15 минут") == "900"
    assert parse_human_schedule("раз в 45 сек") == "45"
    assert parse_human_schedule("каждые 3 дня") == "259200"


def test_human_schedule_weekdays():
    assert parse_human_schedule("по будням в 09:30") == "30 9 * * 1-5"
    assert parse_human_schedule("в будни в 08:00") == "0 8 * * 1-5"
    assert parse_human_schedule("по выходным в 12:00") == "0 12 * * 0,6"


def test_human_schedule_named_days():
    assert parse_human_schedule("в понедельник в 18:00") == "0 18 * * 1"
    assert parse_human_schedule("пн, ср, пт в 18:30") == "30 18 * * 1,3,5"
    assert parse_human_schedule("в воскресенье в 10:00") == "0 10 * * 0"


def test_human_schedule_weekly():
    assert parse_human_schedule("раз в неделю") == "0 0 * * 0"
    assert parse_human_schedule("раз в неделю в субботу 11:00") == "0 11 * * 6"


def test_human_schedule_unknown():
    assert parse_human_schedule("абвгд") is None
    assert parse_human_schedule("") is None


def test_parse_schedule_canon():
    # cron остаётся cron
    assert parse_schedule("0 10 * * *") == "0 10 * * *"
    # интервал в секундах остаётся
    assert parse_schedule("3600") == "3600"
    # словами -> cron
    assert parse_schedule("каждый день в 10:00") == "0 10 * * *"
    # неразборчивое -> None
    assert parse_schedule("опять двадцать пять") is None
