from datetime import date, timedelta
from server import scoring


def _mk(**kw):
    base = {"urgency": "", "importance": "normal", "tags": [], "created": None,
            "status": "open", "blocked_by": [], "blocks": []}
    base.update(kw)
    return base


def test_due_soon_high_importance_scores_high():
    tomorrow = (date.today() + timedelta(days=1)).isoformat()
    score, reason = scoring.compute_score(
        _mk(urgency=f"due:{tomorrow}", importance="high", tags=["чатзон"]))
    assert score >= 3.5
    assert "дедлайн" in reason


def test_no_urgency_low_importance_scores_low():
    score, reason = scoring.compute_score(_mk(importance="low"))
    assert score < 2.0


def test_blocked_by_reduces():
    a = scoring.compute_score(_mk(importance="high"))[0]
    b = scoring.compute_score(_mk(importance="high", blocked_by=["X"]))[0]
    assert b < a


def test_score_unknown_fields_do_not_crash():
    score, reason = scoring.compute_score({"urgency": "", "importance": "weird",
                                           "tags": None})
    assert isinstance(score, float) and isinstance(reason, str)
