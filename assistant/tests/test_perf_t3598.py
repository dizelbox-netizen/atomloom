"""Оптимизация производительности (T3598, 11.12): ротация traces.jsonl и
инвалидация unit-кэша контекста по (kind, id).

Покрытие: traces.jsonl ротируется по размеру (прежде append рос безгранично —
322 МБ за сутки), unit-кэш держит одну версию юнита задачи (прежде каждая
запись задачи создавала новую запись кэша — утечка памяти).
"""
from server import config, context, observability


def test_traces_rotated_when_file_exceeds_limit(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    observability._STATE.clear()
    p = observability._traces_path()
    p.parent.mkdir(parents=True, exist_ok=True)
    for i in range(30):  # ~12 КБ спанов — заведомо больше лимита ниже
        observability.finish_span(observability.start_span("old-%d" % i))
    monkeypatch.setattr(observability, "TRACES_MAX_BYTES", 2000)
    monkeypatch.setattr(observability, "TRACES_MAX_LINES", 20)
    observability.finish_span(observability.start_span("probe"))
    assert p.stat().st_size < observability.TRACES_MAX_BYTES * 4
    tail = observability.trace_tail()
    assert tail and tail[-1]["name"] == "probe"


def test_unit_cache_keeps_single_version_per_task():
    old_key = ("task", "2026-12-11-T3598", "2026-12-11T10:00:00", 1, "h1")
    new_key = ("task", "2026-12-11-T3598", "2026-12-11T11:00:00", 2, "h2")
    other_key = ("knowledge", "notes.md", "fp", 0, "h3")
    try:
        context._unit_cache_put(old_key, ("old-unit",))
        context._unit_cache_put(new_key, ("new-unit",))
        assert old_key not in context._UNIT_CACHE
        assert context._UNIT_CACHE[new_key] == ("new-unit",)
        assert other_key not in context._UNIT_CACHE
    finally:
        for k in (old_key, new_key, other_key):
            context._UNIT_CACHE.pop(k, None)
