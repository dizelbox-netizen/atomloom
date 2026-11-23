"""Тесты learning.py: holdout-оценка, калибровка, shadow-модель (Этап 05, T517).

Проверяются: мягкие метки по качеству (shadow отличает техническое
завершение от фактического успеха), журнал событий, holdout-оценка
(accuracy/brier/AUC/калибровка), промоут shadow только явным решением.
"""
import json

import pytest

from server import config, learning


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "LEARNING_DB", tmp_path / "meta" / "learning.json")
    config.META.mkdir(parents=True, exist_ok=True)
    learning.reset()


def test_record_outcome_blocked_is_neutral(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = {"id": "x", "text": "что-то"}
    learning.record_outcome(t, "a1", "blocked")
    assert learning.stats()["events"] == 0  # нейтральный исход не учит


def test_quality_soft_labels_shadow(tmp_path, monkeypatch):
    """done с quality=0.95 vs 0.05: основная модель видит оба как «успех»
    (техническое завершение), shadow — различает фактическую пользу."""
    _prep(tmp_path, monkeypatch)
    t = {"id": "q1", "text": "задача про билд и деплой сервиса"}
    for i in range(10):
        learning.record_outcome(t, "good", "done", quality=0.95)
    for i in range(10):
        learning.record_outcome(t, "bad", "done", quality=0.05)
    # основная (техническое завершение): оба done — разницы почти нет
    p_main_good = learning.predict_success(t, "good")
    p_main_bad = learning.predict_success(t, "bad")
    assert abs(p_main_good - p_main_bad) < 0.2
    # shadow (фактический успех): различает агентов
    p_good = learning.predict_success_shadow(t, "good")
    p_bad = learning.predict_success_shadow(t, "bad")
    assert p_good > p_bad
    st = learning.stats()
    assert st["shadow"]["events"] == 20
    # журнал событий: качество записано
    ev = json.loads((config.META / "learning-events.jsonl")
                    .read_text(encoding="utf-8").splitlines()[-1])
    assert ev["quality"] == 0.05


def test_evaluate_holdout(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # разделимые данные: agent good всегда done, bad всегда failed
    for i in range(15):
        learning.record_outcome({"id": f"g{i}", "text": "задача один"},
                                "good", "done")
        learning.record_outcome({"id": f"b{i}", "text": "задача один"},
                                "bad", "failed")
    res = learning.evaluate(holdout_frac=0.3)
    assert res["sufficient"] is True
    assert res["holdout"] > 0
    assert res["accuracy"] >= 0.9
    assert res["brier"] <= 0.25
    assert res["calibration"]["gap"] < 0.3


def test_evaluate_insufficient_data(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    res = learning.evaluate()
    assert res["sufficient"] is False


def test_promote_shadow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        learning.promote_shadow()  # пустая shadow — промоутить нечего
    t = {"id": "p", "text": "накопим веса для shadow-модели"}
    for _ in range(5):
        learning.record_outcome(t, "agentx", "done", quality=0.9)
    st = learning.promote_shadow()
    assert st["promoted_at"]
    assert st["shadow"]["events"] == 0
    # после промоута основная модель предсказывает высоко (обучена на успехе)
    assert learning.predict_success(t, "agentx") > 0.6
