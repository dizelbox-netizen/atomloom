"""Read-only import of TraderTip experiments. No trading or eligibility labels."""
from __future__ import annotations

import hashlib
import json
import math
import re
import sqlite3
from contextlib import closing
from datetime import datetime, timezone
from pathlib import Path

from server import config

SOURCE = "2026-12-05-baseline/lab-trials.sqlite3"
BATCH = 64


def source_path():
    return config.ROOT.parent / "tradertip" / "research" / SOURCE


def path():
    return config.DATABASES / "experiments" / "experiments.sqlite3"


def _open():
    path().parent.mkdir(parents=True, exist_ok=True)
    db = sqlite3.connect(path(), timeout=5)
    db.executescript("""
        CREATE TABLE IF NOT EXISTS screens (
          rownum INTEGER PRIMARY KEY, trial TEXT UNIQUE, idea TEXT, version TEXT,
          ticker TEXT, at TEXT, status TEXT, digest TEXT, quality TEXT,
          sessions INTEGER, trades INTEGER, base REAL, drawdown REAL, stress REAL
        );
        CREATE INDEX IF NOT EXISTS by_version ON screens(version,at);
        CREATE TABLE IF NOT EXISTS rejections (
          trial TEXT PRIMARY KEY, specification TEXT, reasons TEXT, at TEXT
        );
        CREATE TABLE IF NOT EXISTS progress (id INTEGER PRIMARY KEY, origin TEXT, cursor INTEGER);
    """)
    return db


def _hash(data):
    return hashlib.sha256(data if isinstance(data, bytes) else data.encode()).hexdigest()


def _measure(r):
    stamp = datetime.fromisoformat(r["recorded_at"].replace("Z", "+00:00"))
    if stamp.tzinfo is None or not r["version"] or not r["idea"]:
        return "invalid",
    if r["status"] not in ("INSUFFICIENT_DATA", "REJECTED"):
        return "unsettled",
    if (_hash(r["receipt"]) != r["sha256"] or r["sha256"] != r["result_sha256"]
            or _hash(r["document"]) != r["protocol"]):
        return "invalid",
    a, b = json.loads(r["receipt"]), json.loads(r["document"])
    if (a["schema"] != ("tradertip-formula-minute-screen-v1" if r["ticker"] else
                        "tradertip-formula-minute-portfolio-v1")
            or b["schema"] != "tradertip-registered-minute-screen-v1"
            or any(d["executionAuthorized"] is not False or d["validatedOOS"] is not False
                   or d["ideaID"] != r["idea"] or d["strategyVersionSHA256"] != r["version"]
                   or d.get("ticker", "") != r["ticker"] for d in (a, b))
            or a["trialID"] != r["trial"] or b["id"] != r["specification"]
            or b["implementationSHA256"] != r["implementation_sha256"]
            or a["protocolSHA256"] != r["protocol"]
            or b["policy"]["dataKind"] != "PREVIOUSLY_VIEWED_HISTORY"):
        return "invalid",
    days = [d["day"] for d in a["days"]]
    if not days or days != b["policy"]["days"] or days != sorted(set(days)):
        return "incomplete",
    values = []
    for scenario in ("base", "double-cost-delay"):
        summary = a["totals"][scenario]["formula"]
        if summary["completeSessions"] != len(days) or summary.get("markedSessions"):
            return "incomplete",
        if not summary["closed"]:
            return "no_trades",
        pnl = peak = drawdown = closed = 0
        for day in a["days"]:
            item = day["scenarios"][scenario]["formula"]
            if item["state"] != "COMPLETE" or item["residualShares"] != 0:
                return "incomplete",
            if type(item["closed"]) is not int or item["closed"] < 0:
                return "invalid",
            closed += item["closed"]
            pnl += float(item["netRub"])
            peak = max(peak, pnl)
            drawdown = max(drawdown, peak - pnl)
        if (not math.isfinite(pnl) or closed != summary["closed"]
                or not math.isclose(pnl, float(summary["observedNetRub"]), abs_tol=.01)):
            return "invalid",
        values.append((closed, pnl, drawdown))
    return ("complete", len(days), *values[0], values[1][1])


def _row(r):
    try:
        result = _measure(r)
    except (TypeError, KeyError, ValueError, OverflowError, AttributeError):
        result = ("invalid",)
    return (*tuple(r)[:8], *result, *([None] * (6 - len(result))))


def sync(source: Path | None = None, *, rebuild=False, batches=None):
    """Commit cursor with each batch. Never hold a source snapshot during parsing."""
    source = source or source_path()
    if not source.is_file() or source.is_symlink():
        raise FileNotFoundError("Архив TraderTip недоступен")
    stat = source.stat()
    origin = f"{stat.st_dev}:{stat.st_ino}"
    with closing(sqlite3.connect(source.resolve().as_uri() + "?mode=ro", uri=True,
                                 timeout=2)) as src, closing(_open()) as db:
        src.row_factory = sqlite3.Row
        src.execute("PRAGMA query_only=ON")
        end = src.execute("SELECT coalesce(max(rowid),0) FROM factory_minute_screen").fetchone()[0]
        progress = db.execute("SELECT origin,cursor FROM progress WHERE id=1").fetchone()
        cursor = progress[1] if progress else 0
        if rebuild or (progress and (progress[0] != origin or cursor > end)):
            with db:
                db.execute("DELETE FROM screens")
                db.execute("DELETE FROM progress")
                db.execute("DELETE FROM rejections")
            cursor = 0
        count = 0
        # A trial can finish after its receipt first becomes visible.
        pending = [r[0] for r in db.execute(
            "SELECT rownum FROM screens WHERE quality='unsettled' ORDER BY rownum")]
        while (cursor < end or pending) and (batches is None or count < batches):
            sql = """
                SELECT m.rowid,m.trial,m.idea,m.version,m.ticker,t.recorded_at,
                       t.status,m.sha256,m.receipt,t.result_sha256,t.specification,
                       t.implementation_sha256,s.sha256 AS protocol,s.document
                FROM factory_minute_screen m LEFT JOIN trial t ON t.id=m.trial
                LEFT JOIN specification s ON s.id=t.specification
            """
            if cursor < end:
                rows = src.execute(sql + " WHERE m.rowid>? AND m.rowid<=? ORDER BY m.rowid LIMIT ?",
                                   (cursor, end, BATCH)).fetchall()
                cursor = rows[-1][0] if rows else end
            else:
                ids = pending[:BATCH]
                del pending[:BATCH]
                rows = src.execute(sql + " WHERE m.rowid IN (" + ",".join("?" for _ in ids) + ")",
                                   ids).fetchall()
            parsed = [_row(r) for r in rows]
            with db:
                db.executemany("INSERT OR REPLACE INTO screens VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                               parsed)
                db.execute("INSERT OR REPLACE INTO progress VALUES(1,?,?)", (origin, cursor))
            count += 1
        rejected = src.execute("""
            SELECT id,specification,reasons,recorded_at FROM trial WHERE status='REJECTED'
        """).fetchall()
        with db:
            db.execute("DELETE FROM rejections")
            db.executemany("INSERT INTO rejections VALUES (?,?,?,?)", rejected)
        return dict(imported=cursor, total=end, done=cursor == end and not pending)


def _features(row):
    # No stress-scenario outcome, trial status or decision enters the prediction.
    return [1., math.log1p(row["sessions"]) / 6, math.log1p(row["trades"]) / 5,
            math.tanh(row["base"] / 10000), math.tanh(row["drawdown"] / 10000),
            math.tanh(row["base"] / row["trades"] / 1000), float(not row["ticker"])]


def dataset():
    """Keep only the earliest complete observation for each version and idea."""
    with closing(_open()) as db:
        db.row_factory = sqlite3.Row
        rows = db.execute("""SELECT at,trial,idea,version,ticker,sessions,trades,base,drawdown,stress
            FROM screens WHERE quality='complete' ORDER BY julianday(at),rownum""")
        versions, seen, portfolios, observations = set(), set(), {}, []
        for row in rows:
            if not row["ticker"]:
                portfolios[row["version"]] = dict(row)
            if row["version"] in versions or row["idea"] in seen:
                continue
            versions.add(row["version"])
            seen.add(row["idea"])
            at = datetime.fromisoformat(row["at"].replace("Z", "+00:00")).astimezone(timezone.utc)
            observations.append((at.isoformat(), _features(row), int(row["stress"] > 0)))
        counts = dict(db.execute("SELECT quality,count(*) FROM screens GROUP BY quality"))
        ideas = db.execute("SELECT count(DISTINCT idea) FROM screens").fetchone()[0]
        failures = db.execute("SELECT count(*) FROM rejections").fetchone()[0]
        reasons = db.execute("""SELECT reasons,count(*) AS n FROM rejections
            GROUP BY reasons ORDER BY n DESC LIMIT 3""").fetchall()
    candidates = [r for r in portfolios.values() if r["base"] > 0 and r["stress"] > 0]
    candidates.sort(key=lambda r: (r["trades"], r["stress"]), reverse=True)
    return observations, dict(
        source=SOURCE, screens=sum(counts.values()), ideas=ideas, counts=counts, rejected=failures,
        reasons=[dict(text=row[0][:350], count=row[1]) for row in reasons],
        portfolios=len(portfolios), candidates=candidates[:5],
        updated=datetime.now(timezone.utc).isoformat())


def _title(idea):
    if not re.fullmatch(r"IDEA-[0-9a-f]{64}", idea):
        return ""
    p = source_path().parents[1] / "lab-work" / "strategy-ideas" / (idea + ".json")
    try:
        if p.is_symlink() or p.stat().st_size > 500_000:
            return ""
        doc = json.loads(p.read_text(encoding="utf-8"))
        if doc.get("id") == idea and isinstance(doc.get("title"), str):
            return re.sub(r"^\[\d+\]\s*", "", " ".join(doc["title"].split()))[:160]
    except (OSError, ValueError, AttributeError):
        pass
    return ""


def train():
    from server import research_models
    progress = sync()
    data, archive = dataset()
    model = research_models.fit("stress", data)
    for row in archive["candidates"]:
        row["title"] = _title(row["idea"])
        row["estimate"] = research_models.predict(model, _features(row))
    archive["progress"] = progress
    research_models.publish("tradertip", {"stress": model}, archive=archive)
    return archive
