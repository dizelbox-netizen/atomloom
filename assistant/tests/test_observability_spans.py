"""Сквозная трассировка (T520): спаны observability.

Покрытие: контракт событий (emit -> спан с correlation_id), вложенность
через contextvars, конкурентная запись (потоки), fault injection (недоступный
путь журнала не роняет сервер), спан ModelCall с токенами, API /api/traces/recent.
"""
import json
import threading

import pytest
from fastapi.testclient import TestClient

from server import config, events, llm, main, observability


@pytest.fixture(autouse=True)
def _isolated_traces(tmp_path, monkeypatch):
    """Журнал трасс — в tmp_path (не писать в продовый state/meta)."""
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    observability._STATE.clear()
    yield


# --- контракт: start/finish пишут корректную строку JSONL ---

def test_span_lifecycle_writes_jsonl():
    sp = observability.start_span("task.create", level="task",
                                  trace_id="T-root", task_id="2026-11-06-T520")
    assert sp["status"] == "running"
    assert sp["trace_id"] == "T-root"
    observability.finish_span(sp, result="ok-id")
    rows = observability.trace_tail()
    assert len(rows) == 1
    row = rows[0]
    assert row["kind"] == "span"
    assert row["name"] == "task.create"
    assert row["level"] == "task"
    assert row["trace_id"] == "T-root"
    assert row["status"] == "ok"
    assert row["result"] == "ok-id"
    assert row["duration_ms"] >= 0
    assert row["parent_span_id"] is None


def test_span_error_status():
    sp = observability.start_span("tool_call", level="tool_call")
    observability.finish_span(sp, error="connection refused")
    row = observability.trace_tail()[0]
    assert row["status"] == "error"
    assert "connection refused" in row["error"]


def test_finish_none_span_is_noop():
    assert observability.finish_span(None) is None


# --- вложенность: contextvars связывает родителя и ребёнка ---

def test_nested_spans_chain_parent_and_trace():
    with observability.span("agent_run", level="agent_run",
                            trace_id="root-1", task_id="t-1") as parent:
        with observability.span("model_call", level="model_call") as child:
            with observability.span("tool_call", level="tool_call") as grand:
                assert grand["parent_span_id"] == child["span_id"]
        assert child["parent_span_id"] == parent["span_id"]
        assert child["trace_id"] == "root-1"
        assert child["task_id"] == "t-1"
    rows = observability.trace_tail()
    assert [r["name"] for r in rows] == ["tool_call", "model_call", "agent_run"]
    assert all(r["status"] == "ok" for r in rows)


def test_exception_inside_span_marks_error():
    with pytest.raises(ValueError):
        with observability.span("quality_check", level="quality_check"):
            raise ValueError("gate failed")
    row = observability.trace_tail()[0]
    assert row["status"] == "error"
    assert "gate failed" in row["error"]
    # контекст восстановлен: следующий спан — без родителя
    sp = observability.start_span("after")
    assert sp["parent_span_id"] is None


# --- контракт событий: emit -> спан с correlation_id ---

def test_events_emit_writes_trace_span(tmp_path, monkeypatch):
    # outbox events — тоже изолируем (events.OUTBOX вычислен на импорте)
    monkeypatch.setattr(events, "OUTBOX", tmp_path / "events.outbox.jsonl")
    ev = events.emit("TASK_CREATED", task_id="2026-11-06-T520",
                     payload=dict(action="test"), correlation_id="root-9")
    rows = [r for r in observability.trace_tail() if r["level"] == "event"]
    assert len(rows) == 1
    row = rows[0]
    assert row["name"] == "TASK_CREATED"
    assert row["trace_id"] == "root-9"
    assert row["task_id"] == "2026-11-06-T520"
    assert row["result"] == ev["id"]
    assert row["attrs"] == dict(typed=True)


# --- спан ModelCall: токены пишутся, тексты сообщений — нет ---

def test_llm_chat_records_model_call_span(tmp_path, monkeypatch):
    @llm.register_provider("span-test")
    def _provider(model, messages, *, system=None, tools=None, temperature=None):
        return llm.LLMResponse(text="hi", usage=dict(
            prompt_tokens=10, completion_tokens=5, total_tokens=15))

    resp = llm.chat("m", [dict(role="user", content="secret prompt")],
                    provider="span-test")
    assert resp.text == "hi"
    rows = [r for r in observability.trace_tail() if r["level"] == "model_call"]
    assert len(rows) == 1
    row = rows[0]
    assert row["name"] == "model_call"
    assert row["status"] == "ok"
    assert row["attrs"]["tokens"]["total_tokens"] == 15
    # секретное правило: текст промпта в трассу не попадает
    assert "secret prompt" not in json.dumps(rows)


def test_llm_chat_failure_records_error_span(tmp_path, monkeypatch):
    @llm.register_provider("span-fail")
    def _provider(model, messages, **kwargs):
        raise RuntimeError("boom")

    with pytest.raises(RuntimeError):
        llm.chat("m", [], provider="span-fail")
    row = [r for r in observability.trace_tail() if r["level"] == "model_call"][0]
    assert row["status"] == "error"
    assert "boom" in row["error"]


# --- concurrency: параллельные спаны не теряются и не путаются ---

def test_concurrent_spans_isolated_by_context():
    def worker(i):
        with observability.span("agent_run", level="agent_run",
                                trace_id="trace-%d" % i) as sp:
            with observability.span("model_call", level="model_call"):
                pass
            assert sp["span_id"]

    threads = [threading.Thread(target=worker, args=(i,)) for i in range(8)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    rows = observability.trace_tail()
    assert len(rows) == 16
    runs = [r for r in rows if r["name"] == "agent_run"]
    calls = [r for r in rows if r["name"] == "model_call"]
    assert len(runs) == 8 and len(calls) == 8
    traces = sorted(r["trace_id"] for r in runs)
    assert traces == sorted("trace-%d" % i for i in range(8))
    # каждый model_call — ребёнок своего agent_run
    parents = dict((r["span_id"], r["trace_id"]) for r in runs)
    for c in calls:
        assert parents[c["parent_span_id"]] == c["trace_id"]


# --- fault injection: недоступный путь журнала не роняет вызов ---

def test_tail_lines_returns_last_n(tmp_path):
    """assistant-014 (аудит 12.11): tail_lines читает с конца и возвращает
    ровно последние N строк, включая первую строку файла без \n."""
    f = tmp_path / "x.jsonl"
    f.write_text("\n".join("row-%d" % i for i in range(100)), encoding="utf-8")
    rows = observability.tail_lines(f, 5)
    assert rows == ["row-%d" % i for i in range(95, 100)]


def test_trace_tail_bounded_by_traces_max_lines(tmp_path):
    """trace_tail не сканирует файл целиком: фильтры применяются в окне
    последних TRACES_MAX_LINES строк (файл из 6000 строк читается быстро,
    результат корректен)."""
    path = observability._traces_path()  # autouse-фикстура уводит META в tmp
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", encoding="utf-8") as f:
        for i in range(observability.TRACES_MAX_LINES + 1000):
            f.write(json.dumps(dict(span_id=str(i), level="step")) + "\n")
    rows = observability.trace_tail(limit=1000)
    assert len(rows) == 1000
    assert rows[-1]["span_id"] == str(observability.TRACES_MAX_LINES + 999)
    rows_f = observability.trace_tail(limit=10, level="step")
    assert len(rows_f) == 10


def test_outbox_append_and_rotation(tmp_path, monkeypatch):
    """assistant-014 (аудит 12.11): outbox_append дописывает O(1) без
    перечитывания файла; при превышении OUTBOX_MAX_BYTES ротация оставляет
    последнюю половину, replay-семантика прежняя, битые строки не роняют."""
    ob = tmp_path / "events.outbox.jsonl"
    monkeypatch.setattr(events, "OUTBOX", ob)
    monkeypatch.setattr(events, "OUTBOX_MAX_BYTES", 1000)

    def ev(i):
        return dict(id=str(i), type="TASK_CREATED")

    for i in range(10):
        events.outbox_append(ev(i))
    assert events.tail(3) == [ev(7), ev(8), ev(9)]
    for i in range(10, 60):  # файл перерастает 1000 байт — ротация
        events.outbox_append(ev(i))
    ids = [e["id"] for e in events.tail(500)]
    assert ids[-1] == "59"
    assert len(ids) < 60            # старая половина отброшена ротацией
    assert "59" in ids and "0" not in ids
    # битая строка (обрыв записи при сбое, T408) tail() не роняет
    broken = chr(123) + '"id": "broken"'
    with ob.open("a", encoding="utf-8") as f:
        f.write(broken + "\n")
    assert events.tail(1) == [ev(59)]


def test_unwritable_traces_file_does_not_raise(tmp_path, monkeypatch):
    # путь-файл вместо каталога: open() упадёт с OSError/NotADirectoryError
    blocker = tmp_path / "blocker"
    blocker.write_text("not a dir", encoding="utf-8")
    monkeypatch.setattr(observability, "_traces_path",
                        lambda: blocker / "traces.jsonl")
    sp = observability.start_span("task", level="task")
    observability.finish_span(sp)  # не должно бросать
    with observability.span("tool_call", level="tool_call"):
        pass


# --- API: /api/traces/recent с фильтрами ---

def test_api_traces_recent(tmp_path, monkeypatch):
    observability.finish_span(
        observability.start_span("task.a", level="task", trace_id="tr-1",
                                 task_id="t-a"))
    observability.finish_span(
        observability.start_span("task.b", level="task", trace_id="tr-2",
                                 task_id="t-b"))
    with TestClient(main.app) as c:
        r = c.get("/api/traces/recent")
        assert r.status_code == 200
        names = [s["name"] for s in r.json()["spans"]]
        assert "task.a" in names and "task.b" in names

        r = c.get("/api/traces/recent", params=dict(trace_id="tr-1"))
        spans = r.json()["spans"]
        assert spans and all(s["trace_id"] == "tr-1" for s in spans)

        r = c.get("/api/traces/recent", params=dict(task_id="t-b", limit=10))
        spans = r.json()["spans"]
        assert spans and all(s["task_id"] == "t-b" for s in spans)
