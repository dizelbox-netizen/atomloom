"""Тесты разметки обратной связи (assistant-005, T739)."""
from __future__ import annotations

from server import feedback as fb


def test_status_question_not_error():
    assert fb.classify_note("что там?")["category"] == "status_question"
    assert fb.classify_note("Как успехи?")["category"] == "status_question"
    assert fb.classify_note("какой статус по задаче")["category"] == "status_question"


def test_cancel_and_decision():
    assert fb.classify_note("закрой задачу")["category"] == "cancel"
    assert fb.classify_note("Отмени задачу")["category"] == "cancel"
    assert fb.classify_note("да")["category"] == "decision"
    assert fb.classify_note("вариант 2")["category"] == "decision"


def test_error_fix_new_scope_preference_new_fact():
    assert fb.classify_note("тут ошибка, цифры не те")["category"] == "error_fix"
    assert fb.classify_note("неверный вывод, перепроверь")["category"] == "error_fix"
    assert fb.classify_note("добавь ещё таблицу")["category"] == "new_scope"
    assert fb.classify_note("в следующий раз пиши короче")["category"] == "preference"
    assert fb.classify_note("кстати, версия изменилась")["category"] == "new_fact"


def test_other_on_doubt_and_empty():
    assert fb.classify_note("привет")["category"] == "other"
    assert fb.classify_note("")["category"] == "other"
    assert fb.classify_note(None)["category"] == "other"


def test_owner_notes_filter_agent():
    notes = ["уточнение владельца", "[агент] T739: шаг сделан"]
    own = fb.owner_notes(notes)
    assert len(own) == 1
    assert "[агент]" not in own[0]


def test_feedback_profile_counts():
    prof = fb.feedback_profile([
        "что там?", "добавь ещё", "[агент] шаг", "неверно"])
    assert prof["total"] == 3
    assert prof["counts"]["status_question"] == 1
    assert prof["counts"]["new_scope"] == 1
    assert prof["counts"]["error_fix"] == 1


def test_full_stored_note_keeps_decision_after_timestamp():
    assert fb.classify_note("2026-11-17T10:00:00: да")["category"] == "decision"
    assert fb.classify_note("2026-11-17T10:00:00: [решение] Нет, сначала покажи дифф")["category"] == "decision"
    assert fb.classify_note("2026-11-17T10:00:00: [объём] Что там? Добавь таблицу")["category"] == "new_scope"


def test_status_prefix_does_not_hide_added_requirement():
    assert fb.classify_note("Что там? Добавь проверку ссылок")["category"] == "new_scope"
    assert fb.classify_note("Отмени отправку, но продолжи анализ")["category"] != "cancel"


def test_explicit_system_authors_are_not_owner_feedback():
    profile = fb.feedback_profile([
        "2026-11-17T10:00:00: [агент] Всё сделано",
        "2026-11-17T10:01:00: [rework] Адресная доработка",
        "2026-11-17T10:02:00: [registry:final-answer] Итог",
        "2026-11-17T10:03:00: да",
    ])
    assert profile["total"] == 1
    assert profile["counts"]["decision"] == 1
