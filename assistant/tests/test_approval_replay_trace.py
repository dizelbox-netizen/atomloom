"""Оффлайн-реплей одобрения (server/approval_replay.py): синтетические квитанции
и трасса example_trace на фейковом LocalEngine — без AtomLoom и сети.
"""
import pytest

from server import approval_replay, approval_skill
from server.loom_client import LoomError, LocalEngine

CASE = approval_skill.template_v4()
DOCUMENT = CASE["document"]
INPUTS = CASE["sample"]
TOTAL = len(DOCUMENT["steps"])


def _first():
    # request в expected уже указывает на первый шаг (inspect_post)
    return dict(outputs=dict(CASE["expected"]), hash="h" * 64)


def _patch_engine(monkeypatch, order, *, break_at=None):
    state = dict(k=0)

    def fake(self, action, **fields):
        assert action == "simulate"
        k = state["k"]
        state["k"] += 1
        if break_at is not None and k == break_at:
            return dict(status="failed", total=TOTAL, completed=k)
        # ответ с шагом order[k+1] придёт на СЛЕДУЮЩЕЙ итерации цикла
        if k + 1 >= len(order):
            outputs = dict(request=dict(), confirmed=True, reacted=True, resolved=True)
        else:
            outputs = dict(request=dict(step=order[k + 1]), confirmed=True,
                           reacted=True, resolved=True)
        return dict(status="succeeded", total=TOTAL, completed=TOTAL, outputs=outputs)

    monkeypatch.setattr(LocalEngine, "call", fake)
    return state


def test_example_receipts_are_synthetic():
    receipts = approval_replay.example_receipts(INPUTS)
    assert list(receipts) == ["inspect_post", "open_mr", "find_approve", "click_approve",
                              "read_mr", "list_reactions", "react_approved",
                              "verify_reaction", "resolve_inbox"]
    reaction = receipts["verify_reaction"]["reactions"][0]
    assert reaction["emoji_name"] == "approved"
    assert reaction["user_id"] == INPUTS["policy"]["owner_id"]
    assert reaction["post_id"] == INPUTS["event"]["id"]
    assert all(dict(verified=True, reactions=[reaction]) is not None for _ in [0])


def test_example_trace_full_pass(monkeypatch):
    order = list(approval_replay.example_receipts(INPUTS))
    _patch_engine(monkeypatch, order)
    trace = approval_replay.example_trace(DOCUMENT, INPUTS, _first())
    assert trace is not None
    assert [e["step"] for e in trace["exchanges"]] == order
    assert trace["outputs"]["confirmed"] is True
    assert trace["outputs"]["reacted"] is True and trace["outputs"]["resolved"] is True
    assert trace["exchanges"][0]["request"]["step"] == "inspect_post"
    assert trace["exchanges"][2]["response"]["target"]["button"] == "ready"


def test_example_trace_rejects_foreign_document():
    assert approval_replay.example_trace(dict(name="other"), INPUTS, _first()) is None
    doc = dict(DOCUMENT)
    inputs = dict(INPUTS)
    del inputs["observations"]
    assert approval_replay.example_trace(doc, inputs, _first()) is None


def test_example_trace_rejects_mismatched_case(monkeypatch):
    _patch_engine(monkeypatch, [])
    other = approval_skill.template_v2()
    assert approval_replay.example_trace(DOCUMENT, other["sample"], _first()) is None
    assert approval_replay.example_trace(
        DOCUMENT, INPUTS, dict(outputs=dict(CASE["expected"], request=dict(step="x")),
                               hash="h" * 64)) is None


def test_example_trace_rejects_wrong_first_step(monkeypatch):
    # несовпадение expected с эталоном v4 => None ещё до цикла квитанций
    order = list(approval_replay.example_receipts(INPUTS))
    _patch_engine(monkeypatch, order)
    bad = _first()
    bad["outputs"] = dict(bad["outputs"], request=dict(step="open_mr"))
    assert approval_replay.example_trace(DOCUMENT, INPUTS, bad) is None


def test_example_trace_rejects_failed_engine(monkeypatch):
    order = list(approval_replay.example_receipts(INPUTS))
    _patch_engine(monkeypatch, order, break_at=3)
    with pytest.raises(LoomError):
        approval_replay.example_trace(DOCUMENT, INPUTS, _first())


def test_example_trace_rejects_engine_step_drift(monkeypatch):
    # движок на середине вернул request чужого шага -> verification_failed
    order = list(approval_replay.example_receipts(INPUTS))
    state = dict(k=0)

    def drift(self, action, **fields):
        k = state["k"]
        state["k"] += 1
        if k == 1:
            return dict(status="succeeded", total=TOTAL, completed=TOTAL,
                        outputs=dict(request=dict(step="чужой-шаг")))
        if k + 1 >= len(order):
            outputs = dict(request=dict(), confirmed=True, reacted=True, resolved=True)
        else:
            outputs = dict(request=dict(step=order[k + 1]))
        return dict(status="succeeded", total=TOTAL, completed=TOTAL, outputs=outputs)

    monkeypatch.setattr(LocalEngine, "call", drift)
    with pytest.raises(LoomError):
        approval_replay.example_trace(DOCUMENT, INPUTS, _first())


def test_example_trace_rejects_unconfirmed_finale(monkeypatch):
    # финальные outputs без подтверждения -> verification_failed
    order = list(approval_replay.example_receipts(INPUTS))
    state = dict(k=0)

    def no_confirm(self, action, **fields):
        k = state["k"]
        state["k"] += 1
        if k + 1 >= len(order):
            return dict(status="succeeded", total=TOTAL, completed=TOTAL,
                        outputs=dict(request=dict(), confirmed=False,
                                     reacted=True, resolved=True))
        return dict(status="succeeded", total=TOTAL, completed=TOTAL,
                    outputs=dict(request=dict(step=order[k + 1])))

    monkeypatch.setattr(LocalEngine, "call", no_confirm)
    with pytest.raises(LoomError):
        approval_replay.example_trace(DOCUMENT, INPUTS, _first())
