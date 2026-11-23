import pytest
from fastapi.testclient import TestClient

from server import execution, leases, llm, main, runner, store
from server.tools import registry
from tests.test_execution_recovery import isolated as isolated


def task_with_budget(budget):
    task = store.create_task(text="Read data and prepare a draft")
    store.update_task(task["id"], execution_budget=budget,
                      intent={"goal": "Prepare a draft", "constraints": ["No external publication"]})
    lease = leases.claim(task["id"], "engine")
    return task["id"], lease["run_id"]


def response(name="log", args=None, usage=None):
    return llm.LLMResponse(calls=[llm.ToolCall(name, args or {"line": "working"})], usage=usage)


def test_model_call_budget_stops_loop_and_preserves_handoff(monkeypatch):
    tid, run_id = task_with_budget({"max_llm_calls": 2})
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: response())
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["error"] == "budget_limit"
    task = store.read_task(tid)
    assert task["status"] == "blocked"
    assert task["handoff"]["constraints"] == ["No external publication"]
    assert "Продолжить" in task["handoff"]["next_step"]
    usage = execution.status(tid)
    assert usage["totals"]["model_calls"] == 2
    assert usage["totals"]["unknown_model_calls"] == 2
    assert usage["usage_known"] is False


def test_tool_budget_prevents_second_side_effect(monkeypatch):
    tid, run_id = task_with_budget({"max_tool_calls": 1})
    calls = []
    monkeypatch.setitem(registry.TOOLS, "effect", registry.Tool("effect", "test", {}, [],
                        lambda args, ctx: calls.append("effect")))
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: response("effect", {}))
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["error"] == "budget_limit"
    assert calls == ["effect"]


def test_repeated_unchanged_calls_stop_before_fourth_execution(monkeypatch):
    tid, run_id = task_with_budget({})
    calls = []
    monkeypatch.setitem(registry.TOOLS, "read_test", registry.Tool("read_test", "test", {}, [],
                        lambda args, ctx: calls.append("read") or "same result"))
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: response("read_test", {}))
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["error"] == "budget_limit"
    assert len(calls) == 3
    assert execution.status(tid)["totals"]["blocked_repeats"] == 1


def test_repeated_read_with_new_results_is_progress(monkeypatch):
    tid, run_id = task_with_budget({})
    calls = []
    monkeypatch.setitem(registry.TOOLS, "read_test", registry.Tool("read_test", "test", {}, [],
                        lambda args, ctx: calls.append("read") or len(calls)))
    responses = iter([response("read_test", {}) for _ in range(5)] + [
        response("finish", {"ok": True, "result": "read all five updates"})])
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: next(responses))
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["ok"] is True
    assert len(calls) == 5


def test_unknown_usage_is_not_zero_for_token_budget(monkeypatch):
    tid, run_id = task_with_budget({"max_tokens": 100})
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: response())
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["error"] == "budget_limit"
    assert "usage" in store.read_task(tid)["result"]
    assert execution.status(tid)["totals"]["model_calls"] == 1


def test_finish_can_save_result_at_token_limit(monkeypatch):
    tid, run_id = task_with_budget({"max_tokens": 2})
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: response(
        "finish", {"ok": True, "result": "done"}, {"prompt_tokens": 1, "completion_tokens": 1}))
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["ok"] is True
    assert execution.status(tid)["usage_known"] is True


def test_usage_supports_cache_and_errors_without_storing_prompt():
    tid, run_id = task_with_budget({})
    budget = execution.RunBudget(store.read_task(tid), run_id)
    budget.before_model()
    budget.after_model({"input_tokens": 10, "output_tokens": 2,
                        "cache_read_input_tokens": 30, "cache_creation_input_tokens": 5}, 0.5, ok=True)
    budget.before_model()
    budget.after_model(None, 0.2, ok=False)
    data = execution.status(tid)
    assert data["totals"]["input"] == 45
    assert data["totals"]["cache_read"] == 30
    assert data["totals"]["model_errors"] == 1
    assert data["totals"]["unknown_model_calls"] == 1
    assert data["usage_known"] is False
    assert "last_signature" not in data["runs"][0]
    assert "last_result" not in data["runs"][0]


def test_limit_survives_runner_recreation_in_same_attempt():
    tid, run_id = task_with_budget({"max_llm_calls": 1})
    first = execution.RunBudget(store.read_task(tid), run_id)
    first.before_model()
    first.after_model(None, 0.1, ok=True)
    resumed = execution.RunBudget(store.read_task(tid), run_id)
    with pytest.raises(execution.BudgetExceeded):
        resumed.before_model()


def test_api_budget_is_validated_and_not_changed_mid_attempt():
    tid, run_id = task_with_budget({})
    client = TestClient(main.app)
    url = "/api/tasks/" + tid + "/execution-budget"
    assert client.put(url, json={"max_llm_calls": 2}).status_code == 409
    leases.release(tid, "engine", run_id=run_id)
    store.update_task(tid, status="open")
    for invalid in ({"max_llm_calls": True}, {"max_llm_calls": -1}, {"unknown": 5}):
        assert client.put(url, json=invalid).status_code == 400
    result = client.put(url, json={"max_llm_calls": 2, "max_tool_calls": 4})
    assert result.status_code == 200
    assert result.json()["budget_scope"] == "engine"
    assert client.get("/api/tasks/" + tid + "/execution").json()["budget"] == result.json()["budget"]


@pytest.mark.parametrize("damage", ["missing", "json", "optional", "inconsistent"])
def test_damaged_usage_never_resets_budget(damage):
    import json
    tid, run_id = task_with_budget({"max_llm_calls": 1})
    first = execution.RunBudget(store.read_task(tid), run_id)
    first.before_model()
    first.after_model({"input_tokens": 2, "output_tokens": 1}, 0.1, ok=True)
    if damage == "missing":
        first.path.unlink()
    elif damage == "json":
        first.path.write_text("{unfinished")
    else:
        row = dict(first.data)
        row["cache_read" if damage == "optional" else "model_inflight"] = "broken" if damage == "optional" else 3
        first.path.write_text(json.dumps(row))
    with pytest.raises(execution.BudgetExceeded):
        execution.RunBudget(store.read_task(tid), run_id)
    status = execution.status(tid)
    assert status["usage_known"] is False
    assert status["errors"]


def test_legacy_unaccounted_call_and_interrupted_model_are_unknown():
    import json
    tid, run_id = task_with_budget({"max_tokens": 100})
    first = execution.RunBudget(store.read_task(tid), run_id)
    first.before_model()
    assert execution.status(tid)["usage_known"] is False
    row = dict(first.data)
    row.pop("model_inflight")
    first.path.write_text(json.dumps(row))
    assert execution.status(tid)["totals"]["unknown_model_calls"] == 1
    resumed = execution.RunBudget(store.read_task(tid), run_id)
    with pytest.raises(execution.BudgetExceeded, match="usage"):
        resumed.before_model()


def test_telemetry_write_failure_preserves_finished_result(monkeypatch):
    tid, run_id = task_with_budget({})
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: response(
        "finish", {"ok": True, "result": "saved draft"}))
    def fail_finish(*args):
        raise OSError("disk unavailable")
    monkeypatch.setattr(execution.RunBudget, "finish", fail_finish)
    result = runner.Runner(tid, run_id=run_id).run()
    assert result["ok"] is True
    assert result["execution_save_error"] == "disk unavailable"
    assert store.read_task(tid)["status"] == "done"
    assert store.read_task(tid)["result"] == "saved draft"


@pytest.mark.parametrize("extra", [{"cache_read_input_tokens": "oops"},
    {"cache_creation_input_tokens": -1}, {"prompt_tokens_details": []},
    {"prompt_tokens_details": {"cached_tokens": True}}])
def test_malformed_provider_cache_usage_is_unknown(extra):
    tid, run_id = task_with_budget({"max_tokens": 100})
    budget = execution.RunBudget(store.read_task(tid), run_id)
    budget.before_model()
    budget.after_model({"input_tokens": 1, "output_tokens": 1, **extra}, .2, ok=True)
    assert execution.status(tid)["usage_known"] is False
    assert budget.data["unknown_model_calls"] == 1
    with pytest.raises(execution.BudgetExceeded):
        budget.before_model()
