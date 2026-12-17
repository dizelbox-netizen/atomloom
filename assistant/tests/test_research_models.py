import json
import sqlite3
from contextlib import closing

import pytest

from server import goal_learning, opportunity_finder, research_archive as archive, research_models as ml


def _source(db):
    db.executescript("""
        create table trial (id text primary key, status text, recorded_at text, specification text,
            result_sha256 text, implementation_sha256 text, reasons text);
        create table specification (id text primary key, sha256 text, document blob);
        create table factory_minute_screen (trial text, idea text, version text, ticker text,
            sha256 text, receipt blob);
    """)


def _add(db, trial, version, *, broken=False, trades=5, net=30, state="COMPLETE", status="INSUFFICIENT_DATA"):
    d = "2025-01-01"
    base = dict(ideaID="idea-" + version, strategyVersionSHA256=version,
                executionAuthorized=False, validatedOOS=False)
    protocol = json.dumps(dict(base, schema="tradertip-registered-minute-screen-v1",
                               id=trial, implementationSHA256="impl", ticker="",
                               policy=dict(dataKind="PREVIOUSLY_VIEWED_HISTORY", days=[d]))).encode()
    digest = archive._hash(protocol)
    days, totals = {}, {}
    for name, measured in (("base", 50), ("double-cost-delay", net)):
        days[name] = dict(formula=dict(state=state, closed=trades, residualShares=0, netRub=measured))
        totals[name] = dict(formula=dict(closed=trades, completeSessions=1, observedNetRub=measured))
    receipt = json.dumps(dict(base, schema="tradertip-formula-minute-portfolio-v1", trialID=trial,
                              protocolSHA256=digest, days=[dict(day=d, scenarios=days)], totals=totals)).encode()
    sha = archive._hash(receipt)
    db.execute("insert into trial values(?,?,?,?,?,?,?)",
               (trial, status, d + "T12:30:00Z", trial, sha, "impl", '["rejected"]'))
    db.execute("insert into specification values(?,?,?)", (trial, digest, protocol))
    db.execute("insert into factory_minute_screen values(?,?,?,?,?,?)",
               (trial, base["ideaID"], version, "", sha, receipt + b" " if broken else receipt))


def test_import_resumes_deduplicates_and_rejects_bad_proofs(monkeypatch):
    with closing(sqlite3.connect(archive.source_path())) as db:
        _source(db)
        _add(db, "a", "v1")
        _add(db, "b", "v1")
        _add(db, "c", "v2", broken=True)
        _add(db, "d", "v3", state="MISSING_DATA")
        _add(db, "e", "v4", trades=0)
        _add(db, "f", "v5", net=-100)
        _add(db, "g", "v6", status="RUNNING")
        db.commit()
    before = archive.source_path().read_bytes()
    monkeypatch.setattr(archive, "BATCH", 2)
    assert archive.sync(batches=1) == dict(imported=2, total=7, done=False)
    assert archive.sync()["done"]
    assert archive.sync()["done"]
    data, meta = archive.dataset()
    assert meta["counts"] == dict(complete=3, invalid=1, incomplete=1, no_trades=1, unsettled=1)
    assert len(data) == 2 and data[0][1] == data[1][1] and data[0][2] != data[1][2]
    assert len(meta["candidates"]) == 1
    archive.train()
    assert archive.source_path().read_bytes() == before
    snap = goal_learning.snapshot(dict(goal_id="g-12345678", title="TraderTip"))
    assert snap["archive"]["screens"] == 7 and not snap["applied"]
    assert len(snap["models"]) == 10
    other = goal_learning.snapshot(dict(goal_id="g-12345678", title="Другая цель"))
    assert len(other["models"]) == 9 and not other["archive"]


def test_only_verified_separate_monthly_actuals_label_profit_and_loss():
    item = dict(kind="research", risk="low", title="direction", ref="metrics:1")
    row = dict(at="2025-01-01", verified_by="reviewer", review_task_id="rt", candidate=item,
               method="research", verdict="supported", progress_kind="finding",
               economics=dict(month="2024-11", basis="actual", net=20000))
    history = [row, dict(row, verified_by=None, advance=True),
               dict(row, candidate_economics=dict(month="2024-12", basis="backtest", net=900))]
    data = ml.research_data(history)
    assert not any(data[k] for k in ("profit", "loss", "opportunity", "source"))
    for net in (200, -50):
        history.append(dict(row, advance=True,
                            candidate_economics=dict(month="2024-12", basis="actual", net=net),
                            source_checks=[dict(source="https://example.com", ref="metrics:1", confirmed=False)]))
    data = ml.research_data(history)
    assert [r[2] for r in data["profit"]] == [-50] and [r[2] for r in data["loss"]] == [1]
    assert len(data["opportunity"]) == 2 and len(data["source"]) == 1
    assert "example.com" not in str(data)


@pytest.mark.parametrize("target", list(ml.TARGETS))
def test_models_use_later_outcomes_and_quarantine_regressions(target):
    rows = [(i, [1., float(i % 2)], i % 2) for i in range(120)]
    assert ml.fit(target, rows[:99])["state"] == "waiting"
    active = ml.fit(target, rows[::-1])
    assert active["validation"] == 24 and active["state"] == "active"
    assert 0 < ml.predict(active, [1., 1.])
    changed = rows[:96] + [(i, x, 1-y) for i, x, y in rows[96:]]
    quarantine = ml.fit(target, changed)
    assert quarantine["state"] == "quarantined" and ml.predict(quarantine, [1., 1.]) is None
    assert ml.fit(target, [(0, x, y) for _, x, y in rows])["state"] == "diversity"


def test_model_adjustments_are_bounded_and_do_not_bypass_permissions():
    idea = dict(title="Тест", kind="algorithm", risk="low", ref="metrics:1", gain=500,
                hours=1, rejected=False)
    history = [dict(verdict="supported", hypothesis="Поиск", method="discovery",
                    opportunities=[idea, dict(idea, title="Продажи", kind="sales")])]
    x = opportunity_finder._features(idea)
    model = dict(schema=ml.VERSION, state="active", weights=[1.] * len(x), numeric=False)
    normal = opportunity_finder.rank(history, [])[0]
    ranked = opportunity_finder.rank(history, [], models={"hypothesis": model})[0]
    assert len(ranked) == 1 and normal[0]["score"] < ranked[0]["score"] <= 1.3 * normal[0]["score"]
    task = dict(tags=["goal-program"], text="x")
    ml.publish("routing", {"agent": dict(model, weights=[1.] * len(ml.task_features(task, "codex")))})
    assert 0 < ml.task_bonus(task, "codex") <= .1
    assert ml.task_bonus(dict(task, runner="claude"), "codex") == 0
    assert ml.task_bonus(dict(task, review_of="T1"), "codex") == 0
    assert ml.task_bonus(dict(task, tags=[]), "codex") == 0


def test_trial_finishing_after_cursor_is_revisited():
    with closing(sqlite3.connect(archive.source_path())) as db:
        _source(db)
        _add(db, "new", "one", status="RUNNING")
        db.commit()
        archive.sync()
        assert archive.dataset()[1]["counts"] == {"unsettled": 1}
        db.execute("update trial set status='INSUFFICIENT_DATA'")
        db.commit()
        archive.sync()
        assert archive.dataset()[1]["counts"] == {"complete": 1}


def test_no_bad_weights_on_disk_are_applied():
    ml.publish("routing", {"agent": {"state": "active", "schema": ml.VERSION,
                                    "numeric": False, "weights": []}})
    assert ml.task_bonus({"tags": ["goal-program"]}, "codex") == 0
    (ml.directory() / "routing.json").write_text("bad json")
    assert not ml.load("routing")


def test_candidate_title_requires_matching_local_idea_and_valid_id(tmp_path):
    idea = "IDEA-" + "e" * 64
    # The test source is a single file in tmp_path, so keep the whole fixture
    # below a private research directory as well.
    from unittest.mock import patch
    root = tmp_path / "research"
    folder = root / "lab-work/strategy-ideas"
    folder.mkdir(parents=True)
    p = folder / (idea + ".json")
    with patch.object(archive, "source_path", return_value=root / "source/db.sqlite3"):
        p.write_text(json.dumps(dict(id="other", title="Другой вариант")))
        assert not archive._title(idea)
        p.write_text(json.dumps(dict(id=idea, title="[17] Проверка на новых данных")))
        assert archive._title(idea) == "Проверка на новых данных"
        assert not archive._title("../x")
